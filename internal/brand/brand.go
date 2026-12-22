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

type State string

const (
	Disconnected State = "disconnected"
	Connecting   State = "connecting"
	Fast         State = "fast"
	Normal       State = "normal"
	Slow         State = "slow"
	Error        State = "error"
)

var states = []State{Disconnected, Connecting, Fast, Normal, Slow, Error}

func icon(name string, limit int) (vivaapp.WindowIcon, error) {
	raw, err := images.ReadFile("assets/" + name + ".png")
	if err != nil {
		return vivaapp.WindowIcon{}, err
	}
	return iconpng.DecodeFit(raw, limit)
}

func mustIcon(name string, limit int) vivaapp.WindowIcon {
	v, err := icon(name, limit)
	if err != nil {
		panic(fmt.Sprintf("invalid embedded icon %s: %v", name, err))
	}
	return v
}

func appName(st State) string {
	if st == Fast {
		return "app-512"
	}
	return "app-" + string(st)
}

func mono(v vivaapp.WindowIcon) vivaapp.WindowIcon {
	v.RGBA = append([]byte(nil), v.RGBA...)
	for i := 0; i < len(v.RGBA); i += 4 {
		// Perceptual luminance, with the original alpha and face geometry.
		gray := byte((299*uint32(v.RGBA[i]) + 587*uint32(v.RGBA[i+1]) + 114*uint32(v.RGBA[i+2]) + 500) / 1000)
		v.RGBA[i], v.RGBA[i+1], v.RGBA[i+2] = gray, gray, gray
	}
	return v
}

type variant struct {
	state    State
	colorful bool
}

var windowIcons = sync.OnceValue(func() map[variant]vivaapp.WindowIcon {
	m := make(map[variant]vivaapp.WindowIcon)
	for _, st := range states {
		v := mustIcon(appName(st), 512)
		m[variant{st, true}] = v
		m[variant{st, false}] = mono(v)
	}
	return m
})

// AppIcon is the fixed identity artwork for platform packaging.
func AppIcon() vivaapp.WindowIcon { return AppIconFor(Fast, true) }

func AppIconFor(st State, colorful bool) vivaapp.WindowIcon {
	m := windowIcons()
	if v, ok := m[variant{st, colorful}]; ok {
		return v
	}
	return m[variant{Disconnected, colorful}]
}

var sidebar = sync.OnceValue(func() map[variant]gfx.Bitmap {
	m := make(map[variant]gfx.Bitmap)
	for j, st := range states {
		for n, colorful := range []bool{false, true} {
			v := mustIcon(appName(st), 128)
			if !colorful {
				v = mono(v)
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
			m[variant{st, colorful}] = gfx.Bitmap{Pix: pix, Width: v.Size, Height: v.Size, Stride: v.Size * 4, ID: 0x5645595241 + uint64(j*2+n), Version: 1}
		}
	}
	return m
})

func Sidebar() gfx.Bitmap { return SidebarFor(Fast, true) }

func SidebarFor(st State, colorful bool) gfx.Bitmap {
	m := sidebar()
	if v, ok := m[variant{st, colorful}]; ok {
		return v
	}
	return m[variant{Disconnected, colorful}]
}

// FromConnection derives currently observable states. No latency sample is
// treated as an ordinary running connection, never a verified fast one.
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
	m := make(map[string]vivaapp.StatusIcon)
	for _, st := range states {
		for _, theme := range []string{"dark", "light"} {
			name := "tray-" + string(st) + "-" + theme
			v := mustIcon(name, 64)
			m[name] = vivaapp.StatusIcon{Size: v.Size, RGBA: v.RGBA, Template: false}
		}
		v := mustIcon(appName(st), 64)
		m["color-"+string(st)] = vivaapp.StatusIcon{Size: v.Size, RGBA: v.RGBA, Template: false}
	}
	return m
})

func TrayIcon(st State, darkBar bool) vivaapp.StatusIcon { return TrayIconFor(st, darkBar, false) }

func TrayIconFor(st State, darkBar, colorful bool) vivaapp.StatusIcon {
	theme := "light"
	if darkBar {
		theme = "dark"
	}
	key := "tray-" + string(st) + "-" + theme
	fallback := "tray-disconnected-" + theme
	if colorful {
		key = "color-" + string(st)
		fallback = "color-disconnected"
	}
	m := trayIcons()
	if v, ok := m[key]; ok {
		return v
	}
	return m[fallback]
}
