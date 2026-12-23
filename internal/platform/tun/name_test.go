package tun

import (
	"net"
	"testing"
)

func TestNameCollision(t *testing.T) {
	adapters := []net.Interface{{Name: "Office-1"}}
	if checkName(adapters, "windows", "office-1") == nil || checkName(adapters, "linux", "Office-1") == nil {
		t.Fatal("missed adapter collision")
	}
	if checkName(adapters, "linux", "office-1") != nil || checkName(adapters, "windows", "velora-tun") != nil {
		t.Fatal("unrelated name rejected")
	}
}
