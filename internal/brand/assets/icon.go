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
		img := image.NewRGBA(image.Rect(0, 0, size, size))
		icon.SetTarget(0, 0, float64(size), float64(size))
		scanner := rasterx.NewScannerGV(size, size, img, img.Bounds())
		icon.Draw(rasterx.NewDasher(size, size, scanner), 1)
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
