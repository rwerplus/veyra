// Package assets renders the existing Proxy Cat vectors for Windows.
// Only the paint varies, so the viewBox, paths and padding match the sidebar.
package assets

import (
	"bytes"
	"embed"
	"encoding/binary"
	"image"
	"image/png"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	"golang.org/x/image/draw"
)

//go:embed app-*.svg
var logos embed.FS

// ICO renders the original expression at each Windows shell size.
func ICO(state string, inverse bool) ([]byte, error) {
	raw, err := logos.ReadFile("app-" + state + ".svg")
	if err != nil {
		return nil, err
	}
	ink, paper := "#181818", "#FFFFFF"
	if inverse {
		ink, paper = paper, ink
	}
	// SVG defaults a missing ry to rx. The Windows build's renderer
	// requires both radii to produce the same corners as the browser.
	theme := strings.NewReplacer("url(#gradient)", ink, "#1E293B", ink, "#FFFFFF", paper, `rx="34"`, `rx="34" ry="34"`)
	icon, err := oksvg.ReadIconStream(strings.NewReader(theme.Replace(string(raw))), oksvg.StrictErrorMode)
	if err != nil {
		return nil, err
	}
	sizes := []int{16, 20, 24, 28, 32, 40, 48, 64, 96, 128, 256}
	data := make([]byte, 6+16*len(sizes))
	binary.LittleEndian.PutUint16(data[2:], 1)
	binary.LittleEndian.PutUint16(data[4:], uint16(len(sizes)))
	for n, size := range sizes {
		// Sample the curves and thin strokes before reducing in premultiplied
		// alpha. This keeps the rounded edge smooth on light and dark taskbars.
		const oversample = 4
		native := size * oversample
		hi := image.NewRGBA(image.Rect(0, 0, native, native))
		icon.SetTarget(0, 0, float64(native), float64(native))
		scanner := rasterx.NewScannerGV(native, native, hi, hi.Bounds())
		dasher := rasterx.NewDasher(native, native, scanner)
		// oksvg transforms paths but rasterx takes absolute stroke widths.
		// Work on a copy so successive frames never accumulate the scale.
		for _, path := range icon.SVGPaths {
			path.LineWidth *= float64(native) / icon.ViewBox.W
			path.DrawTransformed(dasher, 1, icon.Transform)
		}
		img := image.NewRGBA(image.Rect(0, 0, size, size))
		draw.CatmullRom.Scale(img, img.Bounds(), hi, hi.Bounds(), draw.Src, nil)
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
