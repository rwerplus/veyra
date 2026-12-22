//go:build !windows

package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

type lockedListener struct {
	net.Listener
	lock *os.File
	once sync.Once
}

func (l *lockedListener) Close() error {
	err := l.Listener.Close()
	l.once.Do(func() { _ = syscall.Flock(int(l.lock.Fd()), syscall.LOCK_UN); _ = l.lock.Close() })
	return err
}
func Listen(address string) (net.Listener, error) {
	if err := PreparePrivateDir(filepath.Dir(address)); err != nil {
		return nil, fmt.Errorf("create private socket dir: %w", err)
	}
	// Hold a persistent advisory lock until UnixListener.Close has unlinked
	// the socket. This protects against two concurrent daemon starts.
	fd, err := syscall.Open(address+".lock", syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
	if err != nil {
		return nil, fmt.Errorf("open IPC lock: %w", err)
	}
	lock := os.NewFile(uintptr(fd), address+".lock")
	success := false
	defer func() {
		if !success {
			_ = lock.Close()
		}
	}()
	if err := checkPrivateRegular(address + ".lock"); err != nil {
		return nil, err
	}
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, fmt.Errorf("IPC endpoint already owned: %w", err)
	}
	st, err := os.Lstat(address)
	if err == nil {
		if st.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("IPC endpoint exists and is not a socket")
		}
		// Never unlink a still-running pre-lock daemon.
		conn, dialErr := net.DialTimeout("unix", address, 250*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			return nil, fmt.Errorf("IPC endpoint already listening")
		}
		// Refuse removal when the failure isn't a positively stale socket.
		if !errors.Is(dialErr, syscall.ECONNREFUSED) {
			return nil, fmt.Errorf("cannot establish whether IPC endpoint is stale: %w", dialErr)
		}
		if err := os.Remove(address); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	ln, err := net.Listen("unix", address)
	if err != nil {
		return nil, fmt.Errorf("listen unix: %w", err)
	}
	if err := os.Chmod(address, 0600); err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("set private IPC socket permissions: %w", err)
	}
	success = true
	return &lockedListener{Listener: ln, lock: lock}, nil
}
func DialContext(ctx context.Context, address string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", address)
}
