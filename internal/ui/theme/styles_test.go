package theme

import (
	"math"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func lum(c gfx.Color) float64 {
	// Viva v0.7.1 gfx.RGBA divides its display RGB bytes by 255. It
	// does not apply the sRGB transfer function, despite Color's comment.
	// WCAG relative luminance requires actual linear-light values.
	return 0.2126*srgbLinear(c.Red) + 0.7152*srgbLinear(c.Green) + 0.0722*srgbLinear(c.Blue)
}
func srgbLinear(channel float32) float64 {
	v := float64(channel)
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}
func contrast(a, b gfx.Color) float64 {
	return luminanceContrast(lum(a), lum(b))
}
func luminanceContrast(aa, bb float64) float64 {
	return (math.Max(aa, bb) + 0.05) / (math.Min(aa, bb) + 0.05)
}
func composite(fg, bg gfx.Color) gfx.Color {
	return fg.Over(bg)
}

func TestContrastKnownSRGBReferences(t *testing.T) {
	white, black := gfx.RGB(255, 255, 255), gfx.RGB(0, 0, 0)
	if got := contrast(white, black); math.Abs(got-21) > 0.001 {
		t.Fatalf("black/white contrast %f", got)
	}
	// #767676 on white meets WCAG AA normal text; #777777 does not.
	if got := contrast(white, gfx.RGB(118, 118, 118)); got < 4.5 || got > 4.55 {
		t.Fatalf("#767676 contrast %f", got)
	}
	if got := contrast(white, gfx.RGB(119, 119, 119)); got >= 4.5 || got < 4.45 {
		t.Fatalf("#777777 contrast %f", got)
	}
}

func TestStyledThemesKeepAccentAndDenseSurfacesIndependent(t *testing.T) {
	for _, mode := range []string{"dark", "light"} {
		_, classic := ResolveStyled(mode, "cyan", "classic", true, false, false)
		_, glass := ResolveStyled(mode, "cyan", "glass", true, false, false)
		_, modern := ResolveStyled(mode, "cyan", "modern", true, false, false)
		if classic.Accent != glass.Accent || modern.Accent != classic.Accent {
			t.Fatal("material changed the user's accent")
		}
		if classic.CardRadius == glass.CardRadius || glass.CardRadius == modern.CardRadius ||
			classic.SidebarInset == glass.SidebarInset || glass.SidebarInset == modern.SidebarInset ||
			classic.BgCanvas == glass.BgCanvas || glass.BgCanvas == modern.BgCanvas {
			t.Fatal("material style is not structurally distinct")
		}
		for _, v := range []Tokens{glass, modern} {
			if v.BgRoot.Alpha != 1 || v.BgSidebar.Alpha != 1 || v.MaterialActive {
				t.Fatal("unsupported material produced accidental transparency")
			}
			for _, surface := range []gfx.Color{v.BgCanvas, v.BgCard, v.BgCardElevated, v.BgInput} {
				if surface.Alpha != 1 || contrast(v.TextPrimary, surface) < 4.5 || contrast(v.TextSecondary, surface) < 4.5 || contrast(v.TextMuted, surface) < 4.5 {
					t.Fatalf("unreadable dense surface in %s %s", mode, v.Style)
				}
			}
		}
	}
}
func TestNativeMaterialOnlyMakesChromeTransparentAfterActivation(t *testing.T) {
	for _, mode := range []string{"dark", "light"} {
		for _, style := range []string{"glass", "modern"} {
			_, v := ResolveStyled(mode, "violet", style, true, true, false)
			if !v.MaterialActive || v.BgRoot.Alpha != 0 || v.BgSidebar.Alpha >= 1 || v.BgTopBar.Alpha >= 1 {
				t.Fatalf("native material inactive in chrome %s %s", mode, style)
			}
			if v.BgCanvas.Alpha != 1 || v.BgCard.Alpha != 1 || v.BgInput.Alpha != 1 {
				t.Fatal("content or dense tables exposed the native backdrop")
			}
			// Guard contrast even if the OS material unexpectedly varies
			// between black and white behind the application tint.
			for _, bg := range []gfx.Color{gfx.RGB(0, 0, 0), gfx.RGB(255, 255, 255)} {
				for _, text := range []gfx.Color{v.TextPrimary, v.TextSecondary, v.TextMuted} {
					// Check the pinned renderer's normalized channel blend and
					// a linear-light compositor, including glass's subtle sheen.
					painted := composite(v.BgSidebar, bg)
					linear := lum(v.BgSidebar)*float64(v.BgSidebar.Alpha) + lum(bg)*(1-float64(v.BgSidebar.Alpha))
					if style == "glass" {
						sheen := v.EdgeHighlight.WithAlpha(0.08)
						sheened := composite(sheen, painted)
						linearSheen := lum(sheen)*float64(sheen.Alpha) + linear*(1-float64(sheen.Alpha))
						if c := math.Min(contrast(text, sheened), luminanceContrast(lum(text), linearSheen)); c < 4.5 {
							t.Fatalf("insufficient glass sheen contrast: %s %f", mode, c)
						}
					}
					if c := math.Min(contrast(text, painted), luminanceContrast(lum(text), linear)); c < 4.5 {
						t.Fatalf("insufficient sidebar contrast: %s %s %f", mode, style, c)
					}
				}
			}
		}
	}
	_, classic := ResolveStyled("light", "cyan", "classic", false, true, false)
	if classic.MaterialActive || classic.BgRoot.Alpha != 1 {
		t.Fatal("classic accepted stale backdrop state")
	}
}
func TestNativeBackdropMappingAndReduceMotion(t *testing.T) {
	for _, row := range []struct {
		style string
		want  app.BackdropKind
	}{
		{"classic", app.BackdropNone}, {"glass", app.BackdropAcrylic}, {"frosted", app.BackdropAcrylic}, {"modern", app.BackdropMicaAlt}, {"unknown", app.BackdropNone},
	} {
		got := BackdropForStyle(row.style, true)
		if got.Kind != row.want || !got.Dark {
			t.Fatalf("wrong native backdrop: %s %+v", row.style, got)
		}
	}
	if NativeBackdrop("mica", false).Kind != app.BackdropMica {
		t.Fatal("Mica API mapping missing")
	}
	_, reduced := ResolveStyled("dark", "cyan", "glass", true, true, true)
	if reduced.HoverMotion().Duration != 0 || reduced.SpringMotion().Duration != 0 {
		t.Fatal("motion enabled under reduce motion")
	}
	_, normal := ResolveStyled("dark", "cyan", "glass", true, true, false)
	if normal.HoverMotion().Duration <= 0 || normal.SpringMotion().Duration <= 0 {
		t.Fatal("normal style has no motion")
	}
}
