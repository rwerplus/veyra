package assets

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"testing"
)

func TestWindowsIconFrames(t *testing.T) {
	sizes := []int{16, 20, 24, 28, 32, 40, 48, 64, 96, 128, 256}
	for _, inverse := range []bool{false, true} {
		data, err := ICO("fast", inverse)
		if err != nil {
			t.Fatal(err)
		}
		le := binary.LittleEndian
		if le.Uint16(data[2:]) != 1 || int(le.Uint16(data[4:])) != len(sizes) {
			t.Fatal("invalid icon header")
		}
		for i, size := range sizes {
			entry := data[6+16*i:]
			off, length := le.Uint32(entry[12:]), le.Uint32(entry[8:])
			if entry[0] != byte(size) || entry[1] != byte(size) || int(off+length) > len(data) {
				t.Fatalf("invalid directory at %dpx", size)
			}
			frame, err := png.Decode(bytes.NewReader(data[off : off+length]))
			if err != nil || frame.Bounds().Dx() != size || frame.Bounds().Dy() != size {
				t.Fatalf("invalid %dpx PNG: %v", size, err)
			}
			if _, _, _, alpha := frame.At(size/24, size/24).RGBA(); alpha != 0 {
				t.Fatalf("lost rounded corners at %dpx", size)
			}
			r, _, _, a := frame.At(size/2, size/8).RGBA()
			if a != 65535 || (r > 32768) != inverse {
				t.Fatalf("wrong tile color at %dpx, inverse=%t", size, inverse)
			}
		}
	}
}

func TestAllExpressions(t *testing.T) {
	for _, state := range []string{"connecting", "disconnected", "normal", "slow", "error"} {
		if _, err := ICO(state, false); err != nil {
			t.Fatalf("%s: %v", state, err)
		}
	}
}
