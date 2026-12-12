//go:build darwin

// Package playertest 只给测试用：准备一个离开屏幕的 NSWindow，
// 让播放视图能挂上去，并在测试里驱动主线程 run loop。
//
// 它不进入 .app（只有测试 import 它）。
package playertest

/*
#cgo CFLAGS: -I${SRCDIR}
#cgo LDFLAGS: -framework AppKit -framework Foundation
#include "window.h"
*/
import "C"

// Open 创建（或复用）测试窗口，返回 1 表示成功。
func Open(w, h float64) bool {
	return C.sm_test_window_open(C.double(w), C.double(h)) == 1
}

// Pump 让主线程 run loop 跑 ms 毫秒。
func Pump(ms int) { C.sm_test_pump(C.int(ms)) }

// Close 释放测试窗口。
func Close() { C.sm_test_window_close() }
