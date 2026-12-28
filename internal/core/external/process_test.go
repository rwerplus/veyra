//go:build windows || linux

package external

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"
)

// Only the simulated core owns the connected socket. The test terminates
// its immediate parent without calling Stop or running deferred cleanup.
func TestCoreDiesWithParent(t *testing.T) {
	const addrKey = "VEYRA_TEST_CORE_ADDRESS"
	const roleKey = "VEYRA_TEST_PROCESS_ROLE"
	command := func(role string) *exec.Cmd {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCoreDiesWithParent$")
		cmd.Env = append(os.Environ(), roleKey+"="+role)
		cmd.Stderr = os.Stderr
		return cmd
	}
	switch os.Getenv(roleKey) {
	case "core":
		conn, err := net.DialTimeout("tcp", os.Getenv(addrKey), 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		_, _ = conn.Read(make([]byte, 1))
		return
	case "daemon":
		if err := runCoreCommand(command("core"), nil); err != nil {
			t.Fatal(err)
		}
		return
	}

	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	parent := command("daemon")
	parent.Env = append(parent.Env, addrKey+"="+listener.Addr().String())
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = parent.Process.Kill()
		_ = parent.Wait()
	}()
	_ = listener.SetDeadline(time.Now().Add(10 * time.Second))
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := parent.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("core connection survived daemon death: %v", err)
	}
}
