//go:build windows

package playerwin

/*
#include <stdlib.h>
#include "surface.h"
*/
import "C"

import (
	"runtime"
	"syscall"
	"unsafe"
)

// 这几个是测试/离屏夹具用的顶层窗口原语：cgo 不允许出现在 _test.go 里，
// 所以放在包里；生产路径只用 newSurface / FindHostWindow。

func createTopWindow(class, title string, w, h int) uintptr {
	ccls, err := syscall.UTF16FromString(class)
	if err != nil {
		return 0
	}
	ctitle, err := syscall.UTF16FromString(title)
	if err != nil {
		return 0
	}
	hwnd := C.smwin_create_top(
		(*C.wchar_t)(unsafe.Pointer(&ccls[0])),
		(*C.wchar_t)(unsafe.Pointer(&ctitle[0])),
		C.int(w), C.int(h))
	runtime.KeepAlive(ccls)
	runtime.KeepAlive(ctitle)
	return uintptr(hwnd)
}

func destroyWindow(hwnd uintptr) { C.smwin_destroy(C.uintptr_t(hwnd)) }

func pumpMessages() { C.smwin_pump() }
