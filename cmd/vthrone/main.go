package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"vthrone/internal/api"
	vapp "vthrone/internal/app"
	"vthrone/internal/ctl"
	"vthrone/internal/daemon"
)

const version = "0.1.0-m1"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "vthrone: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) > 0 {
		switch strings.ToLower(strings.TrimSpace(args[0])) {
		case "-h", "--help", "help":
			printHelp()
			return nil
		case "-v", "--version", "version":
			fmt.Printf("vthrone %s (pure-go viva + sing-box)\n", version)
			return nil
		case "daemon":
			return runDaemon()
		case "ctl":
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			return ctl.Run(ctx, args[1:], os.Stdout)
		}
	}
	return runDesktop()
}

func printHelp() {
	fmt.Println(`VThrone — Pure-Go GPU-Native Sing-Box Desktop Workstation

Usage:
  vthrone              Launch the GPU-native desktop GUI (auto-starts isolated Core Daemon)
  vthrone daemon       Run the isolated Core Daemon (sing-box + SQLite + authenticated local IPC)
  vthrone ctl <cmd>    Control the running Core Daemon from CLI:
                         status | list | start <id> | stop | import <uri|file> | proxy <on|off>
  vthrone version      Print version information
  vthrone --help       Show this help message`)
}

func runDaemon() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ep := api.DefaultEndpoint("")
	d, err := daemon.New(ctx, daemon.Options{
		Endpoint: ep,
	})
	if err != nil {
		return err
	}
	if err := d.Start(ctx); err != nil {
		return err
	}

	<-ctx.Done()

	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return d.Shutdown(shutCtx)
}

func runDesktop() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ep := api.DefaultEndpoint("")
	client, childCmd, err := ensureDaemonClient(ctx, ep)
	if err != nil {
		return err
	}
	defer client.Close()
	defer stopOwnedDaemon(childCmd)

	return vapp.RunGUI(ctx, client)
}

// ensureDaemonClient connects to an existing VThrone Core Daemon over local IPC,
// or spawns an isolated `vthrone daemon` child process if none is running.
func ensureDaemonClient(ctx context.Context, ep api.Endpoint) (*api.Client, *exec.Cmd, error) {
	if c, ok := tryConnectDaemon(ctx, ep); ok {
		return c, nil, nil
	}

	exe, err := os.Executable()
	if err != nil {
		return nil, nil, fmt.Errorf("resolve executable path: %w", err)
	}
	cmd := exec.Command(exe, "daemon")
	cmd.Stdout = nil
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("spawn isolated vthrone daemon: %w", err)
	}

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			stopOwnedDaemon(cmd)
			return nil, nil, ctx.Err()
		}
		if c, ok := tryConnectDaemon(ctx, ep); ok {
			return c, cmd, nil
		}
		time.Sleep(120 * time.Millisecond)
	}

	stopOwnedDaemon(cmd)
	return nil, nil, errors.New("timed out waiting for isolated vthrone daemon IPC readiness")
}

func tryConnectDaemon(ctx context.Context, ep api.Endpoint) (*api.Client, bool) {
	token, err := api.ReadToken(ep.TokenPath)
	if err != nil || token == "" {
		return nil, false
	}
	client := api.NewClient(ep.Address, token)
	pingCtx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()
	if _, err := client.GetStatus(pingCtx); err != nil {
		client.Close()
		return nil, false
	}
	return client, true
}

func stopOwnedDaemon(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(os.Interrupt)
	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
}
