//go:build windows

// Package playerwin 是 Windows 原生播放面（004）：Wails 主窗口里的 Win32 子窗口 +
// GDI 出帧 + QPC 时钟。解码复用 desktop/media；本包不 import 引擎，只提供
// NativeSession 形状的类型，由外壳（M6）注入。
package playerwin

/*
#cgo LDFLAGS: -lgdi32
#include <stdlib.h>
#include "surface.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// SurfaceClass 是视频子窗口的类名（顶层 Wails 窗口的类名在 M6 由 main.go 设置）。
const SurfaceClass = "SmVideoSurface"

// liveSurfaces 让 C 侧 WndProc 的 WM_PAINT 回调找到对应的 Go 状态。
// 只在窗口创建后、销毁前存在；不用 GWLP_USERDATA 传 Go 指针（cgo 禁止）。
var liveSurfaces sync.Map // uintptr -> *surface

type surface struct {
	parent uintptr
	hwnd   uintptr

	mu      sync.Mutex
	last    *videoFrame
	visible atomic.Bool
	closed  atomic.Bool
	tick    atomic.Pointer[func()]

	ready    chan error
	quit     chan struct{}
	quitOnce sync.Once
	loopDone chan struct{}
}

// FindHostWindow 按窗口类名找 Wails 顶层窗口（004 / T3.3）。
// Wails v2 没有公开 WindowGetHWND，外壳用 windows.Options.WindowClassName 固定类名
// 后由这里 FindWindowW 取回；找不到时给中文原因（页面要显示它）。
func FindHostWindow(class string) (uintptr, error) {
	if class == "" {
		return 0, errors.New("playerwin: 主窗口类名为空，无法定位窗口")
	}
	u, err := syscall.UTF16FromString(class)
	if err != nil {
		return 0, fmt.Errorf("playerwin: 窗口类名 %q 无法转换成 UTF-16：%v", class, err)
	}
	h := C.smwin_find((*C.wchar_t)(unsafe.Pointer(&u[0])))
	runtime.KeepAlive(u)
	if h == 0 {
		return 0, fmt.Errorf("找不到桌面主窗口（窗口类名 %q）：窗口尚未创建或类名不匹配", class)
	}
	return uintptr(h), nil
}

// newSurface 在固定 OS 线程上创建子窗口并开始消息循环。
func newSurface(parent uintptr) (*surface, error) {
	if parent == 0 {
		return nil, errors.New("playerwin: 缺少父窗口句柄")
	}
	s := &surface{
		parent:   parent,
		ready:    make(chan error, 1),
		quit:     make(chan struct{}),
		loopDone: make(chan struct{}),
	}
	go s.loop()
	if err := <-s.ready; err != nil {
		return nil, err
	}
	return s, nil
}

func (s *surface) loop() {
	// AppKit 的教训同样适用于 Win32：窗口的创建、消息循环与销毁必须在同一线程。
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	cls, err := syscall.UTF16FromString(SurfaceClass)
	if err != nil {
		s.ready <- errors.New("playerwin: 视频子窗口类名非法")
		close(s.loopDone)
		return
	}
	classPtr := (*C.wchar_t)(unsafe.Pointer(&cls[0]))
	if C.smwin_register(classPtr) == 0 {
		s.ready <- errors.New("playerwin: 注册视频子窗口类失败")
		close(s.loopDone)
		return
	}
	h := C.smwin_create_child(C.uintptr_t(s.parent), classPtr)
	runtime.KeepAlive(cls)
	if h == 0 {
		s.ready <- errors.New("playerwin: 创建视频子窗口失败")
		close(s.loopDone)
		return
	}
	s.hwnd = uintptr(h)
	liveSurfaces.Store(s.hwnd, s)
	s.ready <- nil

	for {
		select {
		case <-s.quit:
			C.smwin_destroy(C.uintptr_t(s.hwnd))
			liveSurfaces.Delete(s.hwnd)
			close(s.loopDone)
			return
		default:
		}
		C.smwin_pump()
		if fn := s.tick.Load(); fn != nil {
			if f := *fn; f != nil {
				f()
			}
		}
		time.Sleep(4 * time.Millisecond)
	}
}

// setTick 注册「每轮消息循环之后」的回调（播放器的调度函数）。
func (s *surface) setTick(fn func()) {
	if fn == nil {
		s.tick.Store(nil)
		return
	}
	s.tick.Store(&fn)
}

// HWND 返回子窗口句柄（测试用）。
func (s *surface) HWND() uintptr { return s.hwnd }

// DPI 返回父窗口的每英寸点数（96/120/144/…）。
func (s *surface) DPI() int {
	if s.closed.Load() {
		return 96
	}
	return int(C.smwin_dpi(C.uintptr_t(s.parent)))
}

// SetRect 按物理像素移动子窗口；top=true 时置顶（HWND_TOP）。
func (s *surface) SetRect(r Rect, top bool) {
	if s.closed.Load() {
		return
	}
	if r.W < 0 {
		r.W = 0
	}
	if r.H < 0 {
		r.H = 0
	}
	C.smwin_move(C.uintptr_t(s.hwnd), C.int(r.X), C.int(r.Y), C.int(r.W), C.int(r.H))
}

// SetVisible 显示/隐藏（导航、锁定、切档时调用）。
func (s *surface) SetVisible(v bool) {
	if s.closed.Load() {
		return
	}
	s.visible.Store(v)
	if v {
		C.smwin_show(C.uintptr_t(s.hwnd), 1)
		// 重新可见时把最后一帧画回来，否则会是一块黑。
		s.paint(0)
		return
	}
	C.smwin_show(C.uintptr_t(s.hwnd), 0)
}

// Visible 报告当前是否显示。
func (s *surface) Visible() bool { return s.visible.Load() && !s.closed.Load() }

// present 更新最后一帧并立即上屏（由窗口线程调用）。
// 返回被替换下来的旧帧：调用方负责还给 frameRing（所有权转移，不拷贝）。
func (s *surface) present(f *videoFrame) (old *videoFrame) {
	if f == nil {
		return nil
	}
	if s.closed.Load() || !s.visible.Load() {
		return f
	}
	s.mu.Lock()
	old = s.last
	s.last = f
	s.mu.Unlock()
	s.paint(0)
	return old
}

func (s *surface) paint(hdc uintptr) {
	s.mu.Lock()
	f := s.last
	s.mu.Unlock()
	if f == nil || len(f.data) == 0 || s.closed.Load() {
		return
	}
	var cw, ch C.int
	if C.smwin_client_size(C.uintptr_t(s.hwnd), &cw, &ch) == 0 {
		return
	}
	dst := Letterbox(f.w, f.h, int(cw), int(ch))
	if dst.W <= 0 || dst.H <= 0 {
		return
	}
	data := (*C.uint8_t)(unsafe.Pointer(&f.data[0]))
	if hdc != 0 {
		C.smwin_draw_hdc(C.uintptr_t(hdc), data, C.int(f.w), C.int(f.h), C.int(f.stride),
			cw, ch, C.int(dst.X), C.int(dst.Y), C.int(dst.W), C.int(dst.H))
		return
	}
	C.smwin_draw(C.uintptr_t(s.hwnd), data, C.int(f.w), C.int(f.h), C.int(f.stride),
		C.int(dst.X), C.int(dst.Y), C.int(dst.W), C.int(dst.H))
}

// lastFramePTS 是当前显示帧的 PTS（测试断言音画同步用）。
func (s *surface) lastFramePTS() (float64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil {
		return 0, false
	}
	return s.last.pts, true
}

// Capture 把客户区截成 top-down BGRA（测试/证据用，不写盘）。
func (s *surface) Capture() ([]byte, int, int, error) {
	if s.closed.Load() {
		return nil, 0, 0, errors.New("playerwin: 窗口已关闭")
	}
	var p *C.uint8_t
	var w, h C.int
	if C.smwin_capture(C.uintptr_t(s.hwnd), &p, &w, &h) == 0 {
		return nil, 0, 0, errors.New("playerwin: 截取视频窗口失败")
	}
	defer C.smwin_free(unsafe.Pointer(p))
	n := int(w) * int(h) * 4
	b := C.GoBytes(unsafe.Pointer(p), C.int(n))
	return b, int(w), int(h), nil
}

// ClientSize 返回客户区像素尺寸。
func (s *surface) ClientSize() (int, int) {
	if s.closed.Load() {
		return 0, 0
	}
	var w, h C.int
	if C.smwin_client_size(C.uintptr_t(s.hwnd), &w, &h) == 0 {
		return 0, 0
	}
	return int(w), int(h)
}

// Frame 返回子窗口在父窗口客户区里的矩形（像素，左上原点）。
func (s *surface) Frame() (Rect, bool) {
	if s.closed.Load() {
		return Rect{}, false
	}
	var x, y, w, h C.int
	if C.smwin_frame(C.uintptr_t(s.hwnd), &x, &y, &w, &h) == 0 {
		return Rect{}, false
	}
	return Rect{X: int(x), Y: int(y), W: int(w), H: int(h)}, true
}

// Close 停消息循环并销毁子窗口；幂等，关闭后其它方法都是空操作。
func (s *surface) Close() {
	if s.closed.Swap(true) {
		return
	}
	s.quitOnce.Do(func() { close(s.quit) })
	<-s.loopDone
}

//export smwin_on_paint
func smwin_on_paint(hwnd C.uintptr_t, hdc C.uintptr_t) C.int {
	v, ok := liveSurfaces.Load(uintptr(hwnd))
	if !ok {
		return 0
	}
	v.(*surface).paint(uintptr(hdc))
	return 0
}

// nowSeconds 是 QueryPerformanceCounter 秒（单调）。
func nowSeconds() float64 { return float64(C.smwin_now()) }

// isWindow 报告句柄是否仍是有效窗口（测试断言销毁用）。
func isWindow(hwnd uintptr) bool { return C.smwin_is_window(C.uintptr_t(hwnd)) != 0 }

// IsWindow 是 isWindow 的导出版本（E2E 工具断言窗口存活用）。
func IsWindow(hwnd uintptr) bool { return isWindow(hwnd) }

// CaptureWindow 截取任意窗口的客户区为 top-down BGRA（E2E 证据/测试用）。
func CaptureWindow(hwnd uintptr) ([]byte, int, int, error) {
	var p *C.uint8_t
	var w, h C.int
	if C.smwin_capture(C.uintptr_t(hwnd), &p, &w, &h) == 0 {
		return nil, 0, 0, errors.New("playerwin: 截取窗口失败")
	}
	defer C.smwin_free(unsafe.Pointer(p))
	n := int(w) * int(h) * 4
	return C.GoBytes(unsafe.Pointer(p), C.int(n)), int(w), int(h), nil
}
