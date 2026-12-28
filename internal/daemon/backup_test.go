package daemon

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"veyra/internal/api"
	"veyra/internal/backup"
	"veyra/internal/platform/sysproxy"
)

func TestBackupThroughAuthenticatedIPC(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "private")
	ep := api.DefaultEndpoint(dir)
	if runtime.GOOS == "windows" {
		ep.Address = fmt.Sprintf(`\\.\pipe\backup-test-%d-%d`, os.Getpid(), time.Now().UnixNano())
	} else if runtime.GOOS == "darwin" {
		short, e := os.MkdirTemp("/tmp", "backup-ipc-")
		if e != nil {
			t.Fatal(e)
		}
		defer os.RemoveAll(short)
		ep.Address = filepath.Join(short, "test.sock")
	}
	proxy := sysproxy.NewMemoryManager()
	d, e := New(ctx, Options{Endpoint: ep, DBPath: filepath.Join(dir, "test.db"), SysProxy: proxy})
	if e != nil {
		t.Fatal(e)
	}
	if e = d.Start(ctx); e != nil {
		t.Fatal(e)
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = d.Shutdown(c)
	}()
	client := api.NewClient(d.Address(), d.Token())
	defer client.Close()
	raw := `{"outbounds":[{"protocol":"freedom"}]}`
	if e = d.writeNativeConfig("xray", raw); e != nil {
		t.Fatal(e)
	}
	const pass = "synthetic-backup-secret"
	on := true
	if _, e = client.SetProxyMode(ctx, api.ProxyModeReq{TUNOnConnect: &on}); e != nil {
		t.Fatal(e)
	}
	entry, e := client.CreateBackup(ctx, pass)
	if e != nil {
		t.Fatal(e)
	}
	list, e := client.ListBackups(ctx)
	if e != nil || len(list.Items) != 1 {
		t.Fatal("backup list missing")
	}
	if _, e = client.PreviewBackup(ctx, api.BackupRequest{Name: entry.Name, Passphrase: "wrong-synthetic-password"}); e == nil {
		t.Fatal("wrong password accepted")
	}
	// Alter current config, then preview the real replacement.
	imp, e := client.ImportContent(ctx, api.ImportReq{Content: "socks5://127.0.0.1:1080#Synthetic", GroupID: 1})
	if e != nil || len(imp.Imported) != 1 {
		t.Fatal("synthetic node setup failed")
	}
	if e = d.writeNativeConfig("xray", ""); e != nil {
		t.Fatal(e)
	}
	req := api.BackupRequest{Name: entry.Name, Passphrase: pass}
	if _, e = client.RestoreBackup(ctx, req); e == nil {
		t.Fatal("restore without preview accepted")
	}
	preview, e := client.PreviewBackup(ctx, req)
	if e != nil || preview.Backup.Nodes != 0 || preview.Current.Nodes != 1 || !preview.Stopped {
		t.Fatalf("preview mismatch: %v", e)
	}
	req.BackupDigest = preview.BackupDigest
	req.StateDigest = preview.StateDigest
	if e = proxy.Apply(sysproxy.Config{Enabled: true, Host: "127.0.0.1", Port: 2080}); e != nil {
		t.Fatal(e)
	}
	if _, e = client.RestoreBackup(ctx, req); e == nil {
		t.Fatal("restore while OS proxy active accepted")
	}
	_ = proxy.Restore()
	result, e := client.RestoreBackup(ctx, req)
	if e != nil || result.RollbackName == "" {
		t.Fatalf("confirmed restore failed: %v", e)
	}
	v, e := client.ListProfiles(ctx, 0)
	if e != nil || len(v) != 0 {
		t.Fatal("DB failed restore")
	}
	if got, e := d.readNativeConfig("xray"); e != nil || got != raw {
		t.Fatal("native config restore failed")
	}
	current, e := client.GetStatus(ctx)
	if e != nil || current.Running || current.SystemProxy || current.TUNEnabled || current.TUNOnConnect {
		t.Fatal("runtime unexpectedly activated")
	}
	if j, e := backup.ReadJournal(d.backupDir()); e != nil || j != nil {
		t.Fatal("restore journal not finalized")
	}
}
