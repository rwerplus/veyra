//go:build darwin && cgo

package reactshell

/*
#cgo LDFLAGS: -framework CoreText -framework CoreFoundation
#include <CoreText/CoreText.h>
#include <CoreFoundation/CoreFoundation.h>
#include <stdlib.h>
static CFArrayRef veyraFontNames() {
    return CTFontManagerCopyAvailableFontFamilyNames();
}
static char *veyraFontName(CFArrayRef list, CFIndex index) {
    CFStringRef name = (CFStringRef)CFArrayGetValueAtIndex(list, index);
    CFIndex size = CFStringGetMaximumSizeForEncoding(CFStringGetLength(name), kCFStringEncodingUTF8) + 1;
    if (size <= 0 || size > 16384) return NULL;
    char *out = (char *)malloc((size_t)size);
    if (!out) return NULL;
    if (!CFStringGetCString(name, out, size, kCFStringEncodingUTF8)) {
        free(out); return NULL;
    }
    return out;
}
static void veyraReleaseFontNames(CFArrayRef list) { CFRelease(list); }
*/
import "C"
import (
	"errors"
	"unsafe"
)

func platformFontFamilies() ([]string, error) {
	list := C.veyraFontNames()
	if list == 0 {
		return nil, errors.New("macOS CoreText 字体枚举失败")
	}
	defer C.veyraReleaseFontNames(list)
	count := C.CFArrayGetCount(list)
	out := make([]string, 0, int(count))
	for i := C.CFIndex(0); i < count; i++ {
		ptr := C.veyraFontName(list, i)
		if ptr == nil {
			continue
		}
		out = append(out, C.GoString(ptr))
		C.free(unsafe.Pointer(ptr))
	}
	return out, nil
}
