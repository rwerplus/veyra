package brand

import (
	"bytes"
	"testing"
)

func TestEmbeddedArtworkAndTrayState(t *testing.T) {
	a := AppIcon()
	if a.Size != 512 || len(a.RGBA) != 512*512*4 {
		t.Fatalf("invalid app icon: %d/%d", a.Size, len(a.RGBA))
	}
	b := Sidebar()
	if b.Width != 128 || b.Height != 128 || b.Stride != 128*4 || len(b.Pix) != b.Stride*b.Height {
		t.Fatal("invalid sidebar bitmap")
	}
	for _, st := range []State{Disconnected, Connecting, Fast, Normal, Slow, Error} {
		for _, dark := range []bool{false, true} {
			v := TrayIcon(st, dark)
			color := TrayIconFor(st, dark, true)
			if color.Size != 64 || len(color.RGBA) != 64*64*4 || bytes.Equal(v.RGBA, color.RGBA) {
				t.Fatalf("colorful tray variant missing: %s", st)
			}
			if v.Size != 64 || len(v.RGBA) != 64*64*4 || v.Template {
				t.Fatalf("invalid tray %s dark=%v", st, dark)
			}
		}
	}
	for _, tc := range []struct {
		running bool
		latency int
		want    State
	}{{false, 10, Disconnected}, {true, -1, Normal}, {true, 0, Normal}, {true, 119, Fast}, {true, 120, Normal}, {true, 259, Normal}, {true, 260, Slow}} {
		if got := FromConnection(tc.running, tc.latency); got != tc.want {
			t.Fatalf("state %+v got %s", tc, got)
		}
	}
}

func TestColorfulLogoChangesBothRenderers(t *testing.T) {
	for _, st := range states {
		color, gray := AppIconFor(st, true), AppIconFor(st, false)
		if bytes.Equal(color.RGBA, gray.RGBA) {
			t.Fatalf("no change for %s", st)
		}
		for i := 0; i < len(gray.RGBA); i += 4 {
			if gray.RGBA[i] != gray.RGBA[i+1] || gray.RGBA[i] != gray.RGBA[i+2] || gray.RGBA[i+3] != color.RGBA[i+3] {
				t.Fatalf("incorrect grayscale or alpha %s", st)
			}
		}
		a, b := SidebarFor(st, true), SidebarFor(st, false)
		if a.ID == b.ID || bytes.Equal(a.Pix, b.Pix) {
			t.Fatalf("sidebar renderer identity unchanged: %s", st)
		}
	}
}
