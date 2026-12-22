//go:build windows

package reactshell

import (
	"errors"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// LOGFONTW layout, followed by additional metadata in ENUMLOGFONTEXW.
// Only the documented face-name field is read.
type logfont struct {
	Height, Width, Escapement, Orientation, Weight                                              int32
	Italic, Underline, StrikeOut, CharSet, OutPrecision, ClipPrecision, Quality, PitchAndFamily byte
	FaceName                                                                                    [32]uint16
}

var (
	fontEnumerationMu sync.Mutex
	enumerated        []string
	gdi32             = windows.NewLazySystemDLL("gdi32.dll")
	fontUser32        = windows.NewLazySystemDLL("user32.dll")
	fontEnum          = gdi32.NewProc("EnumFontFamiliesExW")
	getFontDC         = fontUser32.NewProc("GetDC")
	releaseFontDC     = fontUser32.NewProc("ReleaseDC")
	fontCallback      = windows.NewCallback(func(lp *logfont, metric, kind, param uintptr) uintptr {
		if lp != nil {
			enumerated = append(enumerated, windows.UTF16ToString(lp.FaceName[:]))
		}
		return 1
	})
)

func platformFontFamilies() ([]string, error) {
	fontEnumerationMu.Lock()
	defer fontEnumerationMu.Unlock()
	if err := fontEnum.Find(); err != nil {
		return nil, errors.New("Windows 字体枚举不可用")
	}
	dc, _, _ := getFontDC.Call(0)
	if dc == 0 {
		return nil, errors.New("Windows 字体设备上下文不可用")
	}
	defer releaseFontDC.Call(0, dc)
	enumerated = nil
	query := logfont{CharSet: 1} // DEFAULT_CHARSET, enumerate all families
	// Synchronous callback, all mutable enumeration state is protected by mu.
	fontEnum.Call(dc, uintptr(unsafe.Pointer(&query)), fontCallback, 0, 0)
	out := append([]string{}, enumerated...)
	enumerated = nil
	if len(out) == 0 {
		return nil, errors.New("Windows 未返回字体族")
	}
	return out, nil
}
