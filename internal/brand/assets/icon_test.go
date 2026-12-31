package assets

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"testing"
)

func decodeICOFrames(t *testing.T, data []byte, wantSizes []int) map[int]image.Image {
	t.Helper()
	le := binary.LittleEndian
	if len(data) < 6 || le.Uint16(data[2:]) != 1 || int(le.Uint16(data[4:])) != len(wantSizes) {
		t.Fatalf("invalid icon header: len=%d", len(data))
	}
	frames := make(map[int]image.Image, len(wantSizes))
	for i, size := range wantSizes {
		entry := data[6+16*i:]
		off, length := le.Uint32(entry[12:]), le.Uint32(entry[8:])
		if entry[0] != byte(size) || entry[1] != byte(size) || int(off+length) > len(data) {
			t.Fatalf("invalid directory at %dpx", size)
		}
		frame, err := png.Decode(bytes.NewReader(data[off : off+length]))
		if err != nil || frame.Bounds().Dx() != size || frame.Bounds().Dy() != size {
			t.Fatalf("invalid %dpx PNG: %v", size, err)
		}
		frames[size] = frame
	}
	return frames
}

func minLuminance(img image.Image, x0, y0, x1, y1 int) float64 {
	best := 255.0
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			lum := 0.299*float64(r)/257 + 0.587*float64(g)/257 + 0.114*float64(b)/257
			if lum < best {
				best = lum
			}
		}
	}
	return best
}

func TestAppICOFrames(t *testing.T) {
	allStates := []string{"disconnected", "connecting", "fast", "normal", "slow", "error"}
	for _, state := range allStates {
		data, err := AppICO(state)
		if err != nil {
			t.Fatalf("AppICO(%s): %v", state, err)
		}
		frames := decodeICOFrames(t, data, appSizes)
		for _, size := range appSizes {
			frame := frames[size]
			if _, _, _, alpha := frame.At(size/24, size/24).RGBA(); alpha != 0 {
				t.Fatalf("%s lost rounded corners at %dpx", state, size)
			}
			// Ensure saturated gradient tile (top-left differs from bottom-right).
			if size >= 64 {
				tlR, tlG, tlB, tlA := frame.At(size/4, size/8).RGBA()
				brR, brG, brB, brA := frame.At(size*3/4, size*7/8).RGBA()
				if tlA != 65535 || brA != 65535 {
					t.Fatalf("%s tile not opaque at %dpx", state, size)
				}
				if tlR == brR && tlG == brG && tlB == brB {
					t.Fatalf("%s tile rendered flat instead of gradient at %dpx", state, size)
				}
				if tlR>>8 == 0x18 && tlG>>8 == 0x18 && tlB>>8 == 0x18 {
					t.Fatalf("%s tile unexpectedly flat #181818 at %dpx", state, size)
				}
			}
			// Verify crisp dark facial strokes at small taskbar sizes.
			if state == "fast" && (size == 24 || size == 32) {
				lum := minLuminance(frame, 52*size/128, 42*size/128, 88*size/128, 62*size/128)
				limit := 90.0
				if size == 24 {
					limit = 130.0
				}
				if lum >= limit {
					t.Fatalf("fast %dpx eye region washed out: min lum=%.1f (want < %.0f)", size, lum, limit)
				}
			}
		}
	}
}

func TestTrayICOFrames(t *testing.T) {
	allStates := []string{"disconnected", "connecting", "fast", "normal", "slow", "error"}
	for _, state := range allStates {
		for _, dark := range []bool{false, true} {
			for _, colorful := range []bool{false, true} {
				data, err := TrayICO(state, dark, colorful)
				if err != nil {
					t.Fatalf("TrayICO(%s, dark=%t, colorful=%t): %v", state, dark, colorful, err)
				}
				frames := decodeICOFrames(t, data, traySizes)
				for _, size := range traySizes {
					frame := frames[size]
					// Frameless: corners and outer edge midpoints must be transparent.
					for _, pt := range [][2]int{{0, 0}, {size - 1, 0}, {0, size - 1}, {size - 1, size - 1}, {size / 2, 0}, {0, size / 2}} {
						if _, _, _, a := frame.At(pt[0], pt[1]).RGBA(); a != 0 {
							t.Fatalf("%s dark=%t color=%t %dpx has opaque border at %v (alpha=%d)", state, dark, colorful, size, pt, a)
						}
					}
					if size >= 32 {
						// Body center pixel (around SVG 64, 78 -> viewBox 15,16,102,102).
						bx := int((64.0 - 15.0) / 102.0 * float64(size))
						by := int((78.0 - 16.0) / 102.0 * float64(size))
						r, g, b, a := frame.At(bx, by).RGBA()
						if a < 60000 {
							t.Fatalf("%s dark=%t %dpx body not opaque at (%d,%d): a=%d", state, dark, size, bx, by, a)
						}
						lum := (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(b)) / 257
						if dark && lum < 200 {
							t.Fatalf("%s dark tray %dpx expected light cat, got lum=%.1f", state, size, lum)
						}
						if !dark && lum > 80 {
							t.Fatalf("%s light tray %dpx expected dark cat, got lum=%.1f", state, size, lum)
						}
					}
					if size == 48 && colorful {
						if want, ok := badgeColor(state); ok {
							cx := int((96.0 - 15.0) / 102.0 * float64(size))
							cy := int((92.0 - 16.0) / 102.0 * float64(size))
							r, g, b, a := frame.At(cx, cy).RGBA()
							if a < 60000 {
								t.Fatalf("%s %dpx badge center not opaque: a=%d", state, size, a)
							}
							dr := absDiff(int(r>>8), int(want.R))
							dg := absDiff(int(g>>8), int(want.G))
							db := absDiff(int(b>>8), int(want.B))
							if dr > 12 || dg > 12 || db > 12 {
								t.Fatalf("%s %dpx badge color got (%d,%d,%d), want (%d,%d,%d)", state, size, r>>8, g>>8, b>>8, want.R, want.G, want.B)
							}
							// Check transparent cutout ring pixel just outside the dot (r ~ 16.5 in SVG units).
							gx := int((96.0 - 15.0 - 16.5) / 102.0 * float64(size))
							gy := int((92.0 - 16.0) / 102.0 * float64(size))
							if _, _, _, ga := frame.At(gx, gy).RGBA(); ga != 0 {
								t.Fatalf("%s %dpx cutout gap not transparent at (%d,%d): a=%d", state, size, gx, gy, ga)
							}
						}
					}
				}
			}
		}
	}
}

func absDiff(a, b int) int {
	if a < b {
		return b - a
	}
	return a - b
}
