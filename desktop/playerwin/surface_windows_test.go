//go:build windows && cgo

package playerwin

import (
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// testHost 是测试用的顶层窗口：创建、泵消息与销毁都在同一个锁定线程上
// （Win32 不允许跨线程 DestroyWindow）。
type testHost struct {
	hwnd uintptr
	quit chan struct{}
	done chan struct{}
}

var hostSeq struct {
	sync.Mutex
	n int
}

func startTestHost(t *testing.T, w, h int) *testHost {
	t.Helper()
	hostSeq.Lock()
	hostSeq.n++
	cls := strings.Join([]string{"SmPlayerTestHost", itoa(hostSeq.n)}, "_")
	hostSeq.Unlock()

	host := &testHost{quit: make(chan struct{}), done: make(chan struct{})}
	ready := make(chan uintptr, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		hwnd := createTopWindow(cls, "playerwin test host", w, h)
		ready <- uintptr(hwnd)
		for {
			select {
			case <-host.quit:
				destroyWindow(hwnd)
				close(host.done)
				return
			default:
			}
			pumpMessages()
			time.Sleep(2 * time.Millisecond)
		}
	}()
	host.hwnd = <-ready
	if host.hwnd == 0 {
		t.Fatal("创建测试窗口失败")
	}
	t.Cleanup(host.close)
	return host
}

func (h *testHost) close() {
	if h.quit == nil {
		return
	}
	close(h.quit)
	<-h.done
	h.quit = nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// T3.3 顶层 HWND 发现：按类名找到窗口；找不到时给中文原因。
func TestFindHostWindow(t *testing.T) {
	hostSeq.Lock()
	hostSeq.n++
	cls := "SmFindHostTest_" + itoa(hostSeq.n)
	hostSeq.Unlock()

	got, err := FindHostWindow(cls)
	if err == nil {
		t.Fatalf("窗口不存在却找到了：%#x", got)
	}
	if !strings.Contains(err.Error(), "找不到桌面主窗口") {
		t.Fatalf("失败原因不是中文提示：%v", err)
	}

	// 用同名类注册一个顶层窗口再找。
	ready := make(chan uintptr, 1)
	quit := make(chan struct{})
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		h := createTopWindow(cls, "find host", 200, 150)
		ready <- uintptr(h)
		for {
			select {
			case <-quit:
				destroyWindow(h)
				close(done)
				return
			default:
			}
			pumpMessages()
			time.Sleep(2 * time.Millisecond)
		}
	}()
	hwnd := <-ready
	defer func() { close(quit); <-done }()
	got, err = FindHostWindow(cls)
	if err != nil {
		t.Fatalf("按类名找不到刚创建的窗口：%v", err)
	}
	if got != hwnd {
		t.Fatalf("FindHostWindow = %#x，期望 %#x", got, hwnd)
	}
}

// T3.2 子窗口状态机：create/show/hide/resize/close；关闭后再操作不 panic。
func TestSurfaceLifecycle(t *testing.T) {
	host := startTestHost(t, 640, 400)
	s, err := newSurface(host.hwnd)
	if err != nil {
		t.Fatalf("创建子窗口失败：%v", err)
	}
	setVisibleAndWait(t, s, true)
	s.SetRect(Rect{X: 10, Y: 20, W: 320, H: 180}, true)
	w, h := s.ClientSize()
	if w != 320 || h != 180 {
		t.Fatalf("客户区 = %dx%d，期望 320x180", w, h)
	}
	s.SetRect(Rect{X: 0, Y: 0, W: 200, H: 100}, true)
	if w, h := s.ClientSize(); w != 200 || h != 100 {
		t.Fatalf("resize 后客户区 = %dx%d", w, h)
	}
	s.SetVisible(false)
	if s.Visible() {
		t.Fatal("隐藏后仍报告可见")
	}
	s.SetVisible(true)
	if !s.Visible() {
		t.Fatal("显示后仍报告隐藏")
	}
	hwnd := s.HWND()
	s.Close()
	if isWindow(hwnd) {
		t.Fatal("Close 后子窗口仍然存在")
	}
	// 关闭后任何调用都必须安全。
	// 隐藏状态下 present 不接手帧，必须原样返回（调用方要还回缓冲池）。
	hidden := &videoFrame{data: []byte{1, 2, 3, 4}, w: 1, h: 1, stride: 4}
	if got := s.present(hidden); got != hidden {
		t.Fatalf("隐藏/关闭状态下 present 应原样返回帧，实际 %p", got)
	}
	s.SetRect(Rect{X: 1, Y: 2, W: 3, H: 4}, true)
	s.SetVisible(true)
	s.SetVisible(false)
	s.Close()
	s.present(&videoFrame{data: []byte{1, 2, 3, 4}, w: 1, h: 1, stride: 4})
	if _, _, _, err := s.Capture(); err == nil {
		t.Fatal("关闭后 Capture 应报错")
	}
}

func setVisibleAndWait(t *testing.T, s *surface, v bool) {
	t.Helper()
	s.SetVisible(v)
	deadline := time.Now().Add(2 * time.Second)
	for s.Visible() != v && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if s.Visible() != v {
		t.Fatalf("SetVisible(%v) 没有生效", v)
	}
}

// T4.4 GDI 出帧：合成一帧纯色图，截屏后中心是颜色、letterbox 黑边存在。
func TestSurfacePresentsSyntheticFrame(t *testing.T) {
	host := startTestHost(t, 640, 400)
	s, err := newSurface(host.hwnd)
	if err != nil {
		t.Fatalf("创建子窗口失败：%v", err)
	}
	defer s.Close()
	s.SetRect(Rect{X: 0, Y: 0, W: 320, H: 200}, true)
	s.SetVisible(true)

	// 64x36 的绿帧放进 320x200：上下应有黑边（宽刚好铺满）。
	f := &videoFrame{data: make([]byte, 64*36*4), w: 64, h: 36, stride: 64 * 4}
	for i := 0; i < len(f.data); i += 4 {
		f.data[i] = 0     // B
		f.data[i+1] = 200 // G
		f.data[i+2] = 0   // R
		f.data[i+3] = 255
	}
	s.present(f)
	img, w, h, err := s.Capture()
	if err != nil {
		t.Fatalf("截屏失败：%v", err)
	}
	if w != 320 || h != 200 {
		t.Fatalf("截屏尺寸 = %dx%d", w, h)
	}
	px := func(x, y int) (byte, byte, byte) {
		i := (y*w + x) * 4
		return img[i+2], img[i+1], img[i]
	}
	r, g, b := px(w/2, h/2)
	if g < 150 || r > 60 || b > 60 {
		t.Fatalf("中心像素 RGB=(%d,%d,%d)，期望绿色", r, g, b)
	}
	if r, g, b := px(w/2, 5); r > 20 || g > 20 || b > 20 {
		t.Fatalf("顶部应是黑边，实际 RGB=(%d,%d,%d)", r, g, b)
	}

	// 36x64（竖幅）→ 宽 112、高 200，左右有黑边。
	v := &videoFrame{data: make([]byte, 36*64*4), w: 36, h: 64, stride: 36 * 4}
	for i := 0; i < len(v.data); i += 4 {
		v.data[i+1] = 200
		v.data[i+3] = 255
	}
	s.present(v)
	img2, _, _, err := s.Capture()
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b := img2[2], img2[1], img2[0]; r > 20 || g > 20 || b > 20 {
		t.Fatalf("竖幅左侧应是黑边，实际 RGB=(%d,%d,%d)", r, g, b)
	}
}

// DPI 上报至少要是合理的（100% 或 150% 等）；几何换算本身由 geom_test 覆盖。
func TestSurfaceDPI(t *testing.T) {
	host := startTestHost(t, 200, 200)
	s, err := newSurface(host.hwnd)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	dpi := s.DPI()
	if dpi < 96 || dpi > 480 {
		t.Fatalf("DPI = %d，不合理", dpi)
	}
	t.Logf("当前显示器 DPI=%d（%.0f%%）", dpi, float64(dpi)/96*100)
}

// T6.1 / T6.2：引擎给的是 CSS 左上原点坐标，Windows 直接按 DPI 缩放定位，
// 绝不能出现 Cocoa 的 y' = vh - y - h 翻转（y=0 必须贴客户区顶部）。
func TestSetFrameKeepsCSSTopLeftOrigin(t *testing.T) {
	host := startTestHost(t, 900, 700)
	p, err := New(host.hwnd)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	want := ScaleCSS(10, 0, 320, 180, p.surface.DPI())
	p.SetFrame(10, 0, 320, 180, 700)
	got, ok := p.surface.Frame()
	if !ok {
		t.Fatal("取不到子窗口矩形")
	}
	if got != want {
		t.Fatalf("y=0 的矩形 = %+v，期望 %+v", got, want)
	}
	if got.Y != 0 {
		t.Fatalf("y=0 应贴顶部（Windows 不翻转），实际 Y=%d", got.Y)
	}

	want2 := ScaleCSS(10, 100, 320, 180, p.surface.DPI())
	p.SetFrame(10, 100, 320, 180, 700)
	got2, _ := p.surface.Frame()
	if got2 != want2 {
		t.Fatalf("y=100 的矩形 = %+v，期望 %+v", got2, want2)
	}
}
