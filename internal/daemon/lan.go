package daemon

import (
	"context"

	"veyra/internal/core/singbox"
	"veyra/internal/storage"
)

// Called only with policyMu held. Do not leave a listener of unverified
// authentication running after rollback; a failed recovery is surfaced.
func (d *Daemon) restoreEmbeddedWithLAN(raw []byte, s storage.GlobalSettings) error {
	if e := d.engine.Reload(context.Background(), raw); e != nil {
		return e
	}
	if e := singbox.VerifyLANListener(context.Background(), s); e != nil {
		_ = d.engine.Stop()
		return e
	}
	d.mu.Lock()
	d.lanVerified = s.AllowLAN
	d.mu.Unlock()
	return nil
}
