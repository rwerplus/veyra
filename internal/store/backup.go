package store

import (
	"context"
	"errors"

	"veyra/internal/api"
)

type backupBackend interface {
	ListBackups(context.Context) (api.BackupListResp, error)
	CreateBackup(context.Context, string) (api.BackupEntry, error)
	PreviewBackup(context.Context, api.BackupRequest) (api.BackupPreviewResp, error)
	RestoreBackup(context.Context, api.BackupRequest) (api.BackupRestoreResp, error)
}

func (s *Store) ListBackups(ctx context.Context) (api.BackupListResp, error) {
	if b, ok := s.backend.(backupBackend); ok {
		return b.ListBackups(ctx)
	}
	return api.BackupListResp{}, errors.New("当前服务不提供本地备份")
}
func (s *Store) CreateBackup(ctx context.Context, pass string) (api.BackupEntry, error) {
	if b, ok := s.backend.(backupBackend); ok {
		return b.CreateBackup(ctx, pass)
	}
	return api.BackupEntry{}, errors.New("当前服务不提供本地备份")
}
func (s *Store) PreviewBackup(ctx context.Context, req api.BackupRequest) (api.BackupPreviewResp, error) {
	if b, ok := s.backend.(backupBackend); ok {
		return b.PreviewBackup(ctx, req)
	}
	return api.BackupPreviewResp{}, errors.New("当前服务不提供本地备份")
}
func (s *Store) RestoreBackup(ctx context.Context, req api.BackupRequest) (api.BackupRestoreResp, error) {
	if b, ok := s.backend.(backupBackend); ok {
		result, e := b.RestoreBackup(ctx, req)
		if e != nil {
			return result, e
		}
		if e = s.RefreshAll(ctx); e != nil {
			return result, errors.New("配置已恢复，但界面重新读取失败")
		}
		return result, nil
	}
	return api.BackupRestoreResp{}, errors.New("当前服务不提供本地备份")
}
