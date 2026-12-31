package ctl

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"veyra/internal/api"
)

func Run(ctx context.Context, args []string, stdout io.Writer, expectedBuild string) error {
	if len(args) == 0 {
		printUsage(stdout)
		return nil
	}

	ep := api.DefaultEndpoint("")
	token, err := api.ReadToken(ep.TokenPath)
	if err != nil {
		return fmt.Errorf("cannot read daemon IPC token (%s): %w (is `velora daemon` running?)", ep.TokenPath, err)
	}
	client := api.NewClient(ep.Address, token)
	defer client.Close()
	if err := client.CheckBuild(ctx, expectedBuild); err != nil {
		return err
	}

	switch strings.ToLower(args[0]) {
	case "status":
		st, err := client.GetStatus(ctx)
		if err != nil {
			return err
		}
		b, _ := json.MarshalIndent(st, "", "  ")
		_, _ = fmt.Fprintln(stdout, string(b))
		return nil
	case "list":
		profiles, err := client.ListProfiles(ctx, 0)
		if err != nil {
			return err
		}
		for _, p := range profiles {
			_, _ = fmt.Fprintf(stdout, "#%-4d %-8s %-28s %s:%d\n", p.ID, strings.ToUpper(p.Protocol), p.Name, p.Address, p.Port)
		}
		return nil
	case "start":
		if len(args) < 2 {
			return fmt.Errorf("usage: velora ctl start <profile_id>")
		}
		id, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil || id <= 0 {
			return fmt.Errorf("invalid profile id %q", args[1])
		}
		st, err := client.StartProfile(ctx, api.StartProfileReq{ProfileID: id})
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(stdout, "Connected: %s (%s) on 127.0.0.1:%d\n", st.ActiveName, st.ActiveProtocol, st.MixedPort)
		return nil
	case "stop":
		if err := client.StopCore(ctx); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(stdout, "Stopped Velora core and restored system proxy.")
		return nil
	case "import":
		if len(args) < 2 {
			return fmt.Errorf("usage: velora ctl import <uri-or-file>")
		}
		raw := strings.Join(args[1:], "\n")
		if info, err := os.Stat(args[1]); err == nil && !info.IsDir() {
			if data, err := os.ReadFile(args[1]); err == nil {
				raw = string(data)
			}
		}
		res, err := client.ImportContent(ctx, api.ImportReq{GroupID: 1, Content: raw})
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(stdout, "Imported %d profile(s) (%d warnings)\n", len(res.Imported), len(res.Errors))
		for _, p := range res.Imported {
			_, _ = fmt.Fprintf(stdout, "  + #%d %s (%s %s:%d)\n", p.ID, p.Name, p.Protocol, p.Address, p.Port)
		}
		return nil
	case "proxy":
		if len(args) < 2 {
			return fmt.Errorf("usage: velora ctl proxy <on|off>")
		}
		on := strings.EqualFold(args[1], "on") || args[1] == "1" || strings.EqualFold(args[1], "true")
		st, err := client.SetProxyMode(ctx, api.ProxyModeReq{SystemProxy: &on})
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(stdout, "System proxy: %v\n", st.SystemProxy)
		return nil
	default:
		printUsage(stdout)
		return fmt.Errorf("unknown ctl command %q", args[0])
	}
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage: velora ctl <status|list|start <id>|stop|import <uri|file>|proxy <on|off>>")
}
