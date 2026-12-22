package api

import (
	"context"
	"net/http"
)

type BackupEntry struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
}
type BackupCounts struct {
	Groups          int      `json:"groups"`
	Nodes           int      `json:"nodes"`
	RoutingProfiles int      `json:"routing_profiles"`
	Rules           int      `json:"rules"`
	IPLists         int      `json:"ip_lists"`
	PolicyGroups    int      `json:"policy_groups"`
	PolicyRules     int      `json:"policy_rules"`
	NativeKinds     []string `json:"native_kinds"`
}
type BackupListResp struct {
	Directory string        `json:"directory"`
	Items     []BackupEntry `json:"items"`
}
type BackupRequest struct {
	Name         string `json:"name,omitempty"`
	Passphrase   string `json:"passphrase"`
	BackupDigest string `json:"backup_digest,omitempty"`
	StateDigest  string `json:"state_digest,omitempty"`
}
type BackupPreviewResp struct {
	Name         string       `json:"name"`
	CreatedAt    int64        `json:"created_at"`
	Backup       BackupCounts `json:"backup"`
	Current      BackupCounts `json:"current"`
	BackupDigest string       `json:"backup_digest"`
	StateDigest  string       `json:"state_digest"`
	Stopped      bool         `json:"stopped"`
}
type BackupRestoreResp struct {
	RollbackName string `json:"rollback_name"`
}

func (c *Client) ListBackups(ctx context.Context) (BackupListResp, error) {
	var r BackupListResp
	e := c.doJSON(ctx, http.MethodGet, "/v1/backup/list", nil, &r)
	return r, e
}
func (c *Client) CreateBackup(ctx context.Context, passphrase string) (BackupEntry, error) {
	var r BackupEntry
	e := c.doJSON(ctx, http.MethodPost, "/v1/backup/create", BackupRequest{Passphrase: passphrase}, &r)
	return r, e
}
func (c *Client) PreviewBackup(ctx context.Context, req BackupRequest) (BackupPreviewResp, error) {
	var r BackupPreviewResp
	e := c.doJSON(ctx, http.MethodPost, "/v1/backup/preview", req, &r)
	return r, e
}
func (c *Client) RestoreBackup(ctx context.Context, req BackupRequest) (BackupRestoreResp, error) {
	var r BackupRestoreResp
	e := c.doJSON(ctx, http.MethodPost, "/v1/backup/restore", req, &r)
	return r, e
}
