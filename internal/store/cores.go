package store

import (
	"context"
	"errors"

	"veyra/internal/api"
)

type managedBackend interface {
	ManagedCoreCatalog(context.Context) (api.ManagedCoreCatalog, error)
	CheckCoreRelease(context.Context, string) (api.ManagedCoreRelease, error)
	InstallCore(context.Context, api.ManagedCoreRequest) (api.ManagedCoreVersion, error)
	NativeCoreConfig(context.Context, string) (api.ManagedCoreConfig, error)
	SaveNativeCoreConfig(context.Context, api.ManagedCoreRequest) error
	StartNativeCore(context.Context, api.ManagedCoreRequest) (*api.RuntimeStatus, error)
	SetNativeCoreMode(context.Context, string) (*api.RuntimeStatus, error)
}

func (s *Store) managed() (managedBackend, error) {
	b, ok := s.backend.(managedBackend)
	if !ok {
		return nil, errors.New("当前守护进程不支持独立内核管理")
	}
	return b, nil
}
func (s *Store) ManagedCoreCatalog(ctx context.Context) (api.ManagedCoreCatalog, error) {
	b, e := s.managed()
	if e != nil {
		return api.ManagedCoreCatalog{}, e
	}
	return b.ManagedCoreCatalog(ctx)
}
func (s *Store) CheckCoreRelease(ctx context.Context, k string) (api.ManagedCoreRelease, error) {
	b, e := s.managed()
	if e != nil {
		return api.ManagedCoreRelease{}, e
	}
	return b.CheckCoreRelease(ctx, k)
}
func (s *Store) InstallCore(ctx context.Context, r api.ManagedCoreRequest) (api.ManagedCoreVersion, error) {
	b, e := s.managed()
	if e != nil {
		return api.ManagedCoreVersion{}, e
	}
	return b.InstallCore(ctx, r)
}
func (s *Store) NativeCoreConfig(ctx context.Context, k string) (api.ManagedCoreConfig, error) {
	b, e := s.managed()
	if e != nil {
		return api.ManagedCoreConfig{}, e
	}
	return b.NativeCoreConfig(ctx, k)
}
func (s *Store) SaveNativeCoreConfig(ctx context.Context, r api.ManagedCoreRequest) error {
	b, e := s.managed()
	if e != nil {
		return e
	}
	return b.SaveNativeCoreConfig(ctx, r)
}
func (s *Store) StartNativeCore(ctx context.Context, r api.ManagedCoreRequest) error {
	b, e := s.managed()
	if e != nil {
		return e
	}
	st, e := b.StartNativeCore(ctx, r)
	if e != nil {
		s.setError(e)
		return e
	}
	s.applyNativeStatus(st)
	return nil
}
func (s *Store) SetNativeCoreMode(ctx context.Context, m string) error {
	b, e := s.managed()
	if e != nil {
		return e
	}
	st, e := b.SetNativeCoreMode(ctx, m)
	if e != nil {
		s.setError(e)
		return e
	}
	s.applyNativeStatus(st)
	return nil
}
func (s *Store) applyNativeStatus(st *api.RuntimeStatus) {
	if st != nil {
		s.mu.Lock()
		s.status = *st
		s.connections = nil
		s.lastErr = ""
		s.mu.Unlock()
		s.notify()
	}
}

func (s *Store) NativeRuleTargets(ctx context.Context) (api.NativeRuleTargets, error) {
	b, ok := s.backend.(interface {
		NativeRuleTargets(context.Context) (api.NativeRuleTargets, error)
	})
	if !ok {
		return api.NativeRuleTargets{}, errors.New("当前守护进程没有接入原生分流")
	}
	return b.NativeRuleTargets(ctx)
}
func (s *Store) AssignNativeRule(ctx context.Context, req api.NativeRuleRequest) error {
	b, ok := s.backend.(interface {
		AssignNativeRule(context.Context, api.NativeRuleRequest) (*api.RuntimeStatus, error)
	})
	if !ok {
		return errors.New("当前守护进程没有接入原生分流")
	}
	st, e := b.AssignNativeRule(ctx, req)
	if e != nil {
		s.setError(e)
		return e
	}
	s.applyNativeStatus(st)
	return nil
}
