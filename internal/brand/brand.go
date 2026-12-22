// Package brand embeds static artwork extracted from the owner's Proxy Cat
// SVG design kit. No HTML or JavaScript from the source is executed.
package brand

import (
	"embed"
	"fmt"
	"sync"

	vivaapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/app/iconpng"
	"github.com/vivaui/viva/gfx"
)

//go:embed assets/*.png
var images embed.FS

func icon(name string, limit int) (vivaapp.WindowIcon, error) {
	raw, err := images.ReadFile("assets/" + name + ".png")
	if err != nil {
		return vivaapp.WindowIcon{}, err
	}
	return iconpng.DecodeFit(raw, limit)
}

var appIcon = sync.OnceValue(func() vivaapp.WindowIcon {
	v, err := icon("app-512", 512)
	if err != nil {
		panic(fmt.Sprintf("invalid embedded application icon: %v", err))
	}
	return v
})

func AppIcon() vivaapp.WindowIcon { return appIcon() }

var sidebar = sync.OnceValue(func() gfx.Bitmap {
	v, err := icon("app-512", 128)
	if err != nil {
		panic(fmt.Sprintf("invalid embedded sidebar icon: %v", err))
	}
	// Viva's Bitmap uses premultiplied BGRA, unlike WindowIcon's straight RGBA.
	pix := make([]byte, len(v.RGBA))
	for i := 0; i < len(pix); i += 4 {
		a := uint16(v.RGBA[i+3])
		pix[i] = byte((uint16(v.RGBA[i+2])*a + 127) / 255)
		pix[i+1] = byte((uint16(v.RGBA[i+1])*a + 127) / 255)
		pix[i+2] = byte((uint16(v.RGBA[i])*a + 127) / 255)
		pix[i+3] = byte(a)
	}
	return gfx.Bitmap{Pix: pix, Width: v.Size, Height: v.Size, Stride: v.Size * 4, ID: 0x5645595241, Version: 1}
})

func Sidebar() gfx.Bitmap { return sidebar() }

type State string

const (
	Disconnected State = "disconnected"
	Connecting   State = "connecting"
	Fast         State = "fast"
	Normal       State = "normal"
	Slow         State = "slow"
	Error        State = "error"
)

// FromConnection derives the currently observable states. No latency sample
// is treated as an ordinary running connection, never as a verified fast one;
// unknown/transient errors are not used to falsely imply network failure.
func FromConnection(running bool, latencyMS int) State {
	if !running {
		return Disconnected
	}
	if latencyMS <= 0 {
		return Normal
	}
	if latencyMS < 120 {
		return Fast
	}
	if latencyMS >= 260 {
		return Slow
	}
	return Normal
}

var trayIcons = sync.OnceValue(func() map[string]vivaapp.StatusIcon {
	r := make(map[string]vivaapp.StatusIcon)
	for _, st := range []State{Disconnected, Connecting, Fast, Normal, Slow, Error} {
		for _, variant := range []string{"dark", "light"} {
			name := "tray-" + string(st) + "-" + variant
			v, err := icon(name, 64)
			if err != nil {
				panic(fmt.Sprintf("invalid embedded tray icon %s: %v", name, err))
			}
			r[name] = vivaapp.StatusIcon{Size: v.Size, RGBA: v.RGBA, Template: false}
		}
	}
	return r
})

func TrayIcon(st State, darkBar bool) vivaapp.StatusIcon {
	variant := "light"
	if darkBar {
		variant = "dark"
	}
	r := trayIcons()
	if v, ok := r["tray-"+string(st)+"-"+variant]; ok {
		return v
	}
	return r["tray-disconnected-"+variant]
}
