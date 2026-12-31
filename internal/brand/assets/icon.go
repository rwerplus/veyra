// Package assets renders the existing Proxy Cat vectors for Windows.
// App icons preserve the brand gradient with optical sizing per shell size;
// tray icons use the frameless artwork with a transparent-cutout status dot.
package assets

import (
	"bytes"
	"embed"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"regexp"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

//go:embed app-*.svg tray-*.svg
var logos embed.FS

var (
	appSizes    = []int{16, 20, 24, 28, 30, 32, 36, 40, 48, 64, 96, 128, 256}
	traySizes   = []int{16, 20, 24, 28, 32, 40, 48, 56, 64}
	badgeCircle = regexp.MustCompile(`<circle\s+cx="96"\s+cy="92"[^>]*/>`)
)

// AppICO renders the gradient Proxy Cat app icon across all Windows shell sizes
// including 30px (125% DPI) and 36px (150% DPI) with optical stroke sizing.
func AppICO(state string) ([]byte, error) {
	raw, err := logos.ReadFile("app-" + state + ".svg")
	if err != nil {
		return nil, err
	}
	// SVG defaults a missing ry to rx; oksvg requires both radii for rounded corners.
	base := strings.ReplaceAll(string(raw), `rx="34"`, `rx="34" ry="34"`)
	return buildICO(appSizes, func(size int) (*image.RGBA, error) {
		strokeBoost, eyeR := 1.0, `r="2.95"`
		switch {
		case size <= 24:
			strokeBoost, eyeR = 1.8, `r="3.8"`
		case size <= 36:
			strokeBoost, eyeR = 1.6, `r="3.6"`
		case size <= 48:
			strokeBoost, eyeR = 1.3, `r="3.3"`
		}
		svg := strings.ReplaceAll(base, `r="2.95"`, eyeR)
		return renderSVG(svg, size, 0, 0, 128, strokeBoost, nil)
	})
}

func badgeColor(state string) (color.NRGBA, bool) {
	switch state {
	case "fast":
		return color.NRGBA{R: 0x10, G: 0xB9, B: 0x81, A: 0xFF}, true
	case "normal":
		return color.NRGBA{R: 0x0E, G: 0xA5, B: 0xE9, A: 0xFF}, true
	case "slow":
		return color.NRGBA{R: 0xF5, G: 0x9E, B: 0x0B, A: 0xFF}, true
	case "error":
		return color.NRGBA{R: 0xEF, G: 0x44, B: 0x44, A: 0xFF}, true
	default:
		return color.NRGBA{}, false
	}
}

// TrayICO renders the frameless Proxy Cat tray icon sized tightly to the
// notification area slot. Connected states add a transparent-cutout status dot
// when colorful is enabled.
func TrayICO(state string, dark, colorful bool) ([]byte, error) {
	theme := "light"
	if dark {
		theme = "dark"
	}
	raw, err := logos.ReadFile("tray-" + state + "-" + theme + ".svg")
	if err != nil {
		return nil, err
	}
	// Strip the baked opaque ring so we can carve a true transparent cutout halo.
	// Keep viewBox="0 0 128 128" in SVG and apply the tight crop matrix directly
	// to work around oksvg's SetTarget bug with non-zero viewBox origins.
	base := badgeCircle.ReplaceAllString(string(raw), "")
	var dot *color.NRGBA
	if colorful {
		if c, ok := badgeColor(state); ok {
			dot = &c
		}
	}
	return buildICO(traySizes, func(size int) (*image.RGBA, error) {
		strokeBoost, eyeR := 1.3, `r="3.6"`
		if size <= 24 {
			strokeBoost, eyeR = 1.55, `r="4.0"`
		}
		svg := strings.ReplaceAll(base, `r="2.95"`, eyeR)
		return renderSVG(svg, size, 15, 16, 102, strokeBoost, func(hi *image.RGBA) {
			if dot != nil {
				compositeBadge(hi, *dot)
			}
		})
	})
}

func renderSVG(svg string, size int, cropX, cropY, cropW, strokeBoost float64, post func(*image.RGBA)) (*image.RGBA, error) {
	icon, err := oksvg.ReadIconStream(strings.NewReader(svg), oksvg.StrictErrorMode)
	if err != nil {
		return nil, err
	}
	const oversample = 4
	native := size * oversample
	hi := image.NewRGBA(image.Rect(0, 0, native, native))
	geomScale := float64(native) / cropW
	transform := rasterx.Identity.Scale(geomScale, geomScale).Translate(-cropX, -cropY)
	scanner := rasterx.NewScannerGV(native, native, hi, hi.Bounds())
	dasher := rasterx.NewDasher(native, native, scanner)
	strokeScale := geomScale * strokeBoost
	// oksvg transforms paths but rasterx takes absolute stroke widths.
	// Work on a copy so widths stay scaled consistently.
	for _, path := range icon.SVGPaths {
		path.LineWidth *= strokeScale
		path.DrawTransformed(dasher, 1, transform)
	}
	if post != nil {
		post(hi)
	}
	return downsampleBox(hi, size), nil
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func compositeBadge(img *image.RGBA, badge color.NRGBA) {
	native := float64(img.Bounds().Dx())
	cx := (96.0 - 15.0) / 102.0 * native
	cy := (92.0 - 16.0) / 102.0 * native
	rCut := 19.0 / 102.0 * native
	rDot := 14.0 / 102.0 * native
	minX := max(0, int(math.Floor(cx-rCut-2)))
	maxX := min(img.Bounds().Max.X-1, int(math.Ceil(cx+rCut+2)))
	minY := max(0, int(math.Floor(cy-rCut-2)))
	maxY := min(img.Bounds().Max.Y-1, int(math.Ceil(cy+rCut+2)))
	br, bg, bb := float64(badge.R), float64(badge.G), float64(badge.B)
	for y := minY; y <= maxY; y++ {
		dy := float64(y) + 0.5 - cy
		for x := minX; x <= maxX; x++ {
			dx := float64(x) + 0.5 - cx
			d := math.Hypot(dx, dy)
			if d > rCut+1.0 {
				continue
			}
			i := img.PixOffset(x, y)
			cut := clamp01((d - (rCut - 0.75)) / 1.5)
			oldR := float64(img.Pix[i]) * cut
			oldG := float64(img.Pix[i+1]) * cut
			oldB := float64(img.Pix[i+2]) * cut
			oldA := float64(img.Pix[i+3]) * cut

			cov := clamp01(((rDot + 0.75) - d) / 1.5)
			inv := 1 - cov
			outA := 255*cov + oldA*inv
			outR := br*cov + oldR*inv
			outG := bg*cov + oldG*inv
			outB := bb*cov + oldB*inv
			a := uint8(math.Round(clamp01(outA/255) * 255))
			img.Pix[i] = min(a, uint8(math.Round(max(0, min(255, outR)))))
			img.Pix[i+1] = min(a, uint8(math.Round(max(0, min(255, outG)))))
			img.Pix[i+2] = min(a, uint8(math.Round(max(0, min(255, outB)))))
			img.Pix[i+3] = a
		}
	}
}

// downsampleBox performs an exact 4x4 premultiplied-alpha box filter to avoid
// negative-lobe ringing on high-contrast rounded corners and thin strokes.
func downsampleBox(hi *image.RGBA, size int) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	const factor = 4
	const samples = factor * factor
	for y := range size {
		for x := range size {
			var r, g, b, a uint32
			baseY := y * factor
			baseX := x * factor
			for dy := range factor {
				row := (baseY+dy)*hi.Stride + baseX*4
				for dx := range factor {
					i := row + dx*4
					r += uint32(hi.Pix[i])
					g += uint32(hi.Pix[i+1])
					b += uint32(hi.Pix[i+2])
					a += uint32(hi.Pix[i+3])
				}
			}
			pa := uint8((a + samples/2) / samples)
			pr := min(pa, uint8((r+samples/2)/samples))
			pg := min(pa, uint8((g+samples/2)/samples))
			pb := min(pa, uint8((b+samples/2)/samples))
			o := out.PixOffset(x, y)
			out.Pix[o] = pr
			out.Pix[o+1] = pg
			out.Pix[o+2] = pb
			out.Pix[o+3] = pa
		}
	}
	return out
}

func buildICO(sizes []int, render func(int) (*image.RGBA, error)) ([]byte, error) {
	data := make([]byte, 6+16*len(sizes))
	binary.LittleEndian.PutUint16(data[2:], 1)
	binary.LittleEndian.PutUint16(data[4:], uint16(len(sizes)))
	for n, size := range sizes {
		img, err := render(size)
		if err != nil {
			return nil, err
		}
		var out bytes.Buffer
		if err := png.Encode(&out, img); err != nil {
			return nil, err
		}
		entry := data[6+16*n:]
		entry[0], entry[1] = byte(size), byte(size)
		binary.LittleEndian.PutUint16(entry[4:], 1)
		binary.LittleEndian.PutUint16(entry[6:], 32)
		binary.LittleEndian.PutUint32(entry[8:], uint32(out.Len()))
		binary.LittleEndian.PutUint32(entry[12:], uint32(len(data)))
		data = append(data, out.Bytes()...)
	}
	return data, nil
}
