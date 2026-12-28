package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"veyra/internal/api"
	"veyra/internal/core/overlayjs"
	"veyra/internal/ctl"
	"veyra/internal/daemon"
)

var version = "0.1.0-m1"

func main() {
	if len(os.Args) == 2 && os.Args[1] == overlayjs.WorkerArg {
		os.Exit(overlayjs.ServeWorker(os.Stdin, os.Stdout))
	}
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "velora: %v\n", err)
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
			fmt.Printf("velora %s (%s + embedded sing-box %s)\n", version, guiDescription, daemon.EmbeddedVersion())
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
	fmt.Println(`Velora — Desktop Proxy Workstation

Usage:
  velora              Launch the desktop GUI (auto-starts isolated Core Daemon)
  velora daemon       Run the isolated Core Daemon (sing-box + SQLite + authenticated local IPC)
  velora ctl <cmd>    Control the running Core Daemon from CLI:
                         status | list | start <id> | stop | import <uri|file> | proxy <on|off>
  velora version      Print version information
  velora --help       Show this help message`)
}

func runDaemon() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ep := api.DefaultEndpoint("")
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	d, err := daemon.New(ctx, daemon.Options{
		Endpoint:      ep,
		RuleDirectory: filepath.Join(filepath.Dir(exe), "rulesets", "loyalsoldier"),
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
	guiErr := runGUI(ctx, client, version, ep.DataDir)
	if childCmd == nil {
		return guiErr
	}
	// An owned daemon must restore the system proxy over authenticated IPC
	// before we can terminate it. Windows does not support sending Interrupt
	// to a process in the same way as Unix; forced kill cannot restore settings.
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err := client.StopCore(cleanupCtx); err != nil {
		// Leave the daemon running instead of intentionally stranding the
		// machine's proxy configuration. The next launch can reconnect.
		return errors.Join(guiErr, fmt.Errorf("系统代理恢复未确认，守护进程保留供重试: %w", err))
	}
	stopOwnedDaemon(childCmd)
	return guiErr
}

// ensureDaemonClient connects to an existing Veyra Core Daemon over local IPC,
// or spawns an isolated `velora daemon` child process if none is running.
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
		return nil, nil, fmt.Errorf("spawn isolated velora daemon: %w", err)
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
	return nil, nil, errors.New("timed out waiting for isolated velora daemon IPC readiness")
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
