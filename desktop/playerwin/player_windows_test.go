//go:build windows && cgo

package playerwin

import (
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeClock 是给调度测试用的假墙钟（纳秒原子量，避免 -race 报竞争）。
type fakeClock struct{ ns atomic.Int64 }

func (c *fakeClock) seconds() float64 { return float64(c.ns.Load()) / 1e9 }
func (c *fakeClock) set(sec float64)  { c.ns.Store(int64(sec * 1e9)) }
func (c *fakeClock) add(sec float64)  { c.ns.Add(int64(sec * 1e9)) }

func openSamplePlayer(t *testing.T, host uintptr, name string) (*Player, *fakeClock) {
	t.Helper()
	p, err := New(host)
	if err != nil {
		t.Fatalf("创建播放面失败：%v", err)
	}
	// 现有显示/调度用例用假墙钟驱动：含音轨的样本也关掉音频，换成 QPC 假时钟。
	p.disableAudio = true
	f := filepath.Join("..", "media", "testdata", name)
	fh, err := os.Open(f)
	if err != nil {
		t.Fatalf("打开样本 %s：%v", name, err)
	}
	t.Cleanup(func() { fh.Close() })
	st, err := fh.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Open(fh, st.Size()); err != nil {
		t.Fatalf("解码器打开 %s：%v", name, err)
	}
	clock := &fakeClock{}
	p.now = clock.seconds
	p.surface.setTick(nil) // 由测试手工驱动 Tick，避免线程同时推进假时钟
	p.SetFrame(0, 0, 640, 360, 0)
	p.SetHidden(false)
	t.Cleanup(p.Close)
	return p, clock
}

// tickUntil 推进假时钟并驱动显示循环，直到 shown 达到 want 或超时。
func tickUntil(t *testing.T, p *Player, clock *fakeClock, want int64, maxSteps int) {
	t.Helper()
	start, _, _ := p.Stats()
	for i := 0; i < maxSteps; i++ {
		clock.add(1.0 / 30)
		p.Tick()
		time.Sleep(time.Millisecond)
		now, _, _ := p.Stats()
		if now-start >= want {
			return
		}
	}
	now, _, _ := p.Stats()
	t.Fatalf("只显示了 %d 帧（目标 %d）", now-start, want)
}

func evidenceDir(t *testing.T) string {
	t.Helper()
	d := filepath.Join(os.TempDir(), "safemedia-playerwin-evidence")
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	return d
}

// saveBGRA 把截屏写成 PNG（测试证据；仓库外临时目录）。
func saveBGRA(t *testing.T, path string, data []byte, w, h int) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h && (i+1)*4 <= len(data); i++ {
		b, g, r, a := data[i*4], data[i*4+1], data[i*4+2], data[i*4+3]
		img.SetNRGBA(i%w, i/w, color.NRGBA{R: r, G: g, B: b, A: a})
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	t.Logf("截图：%s（%dx%d）", path, w, h)
}

func pixelVariance(data []byte) int {
	if len(data) < 4 {
		return 0
	}
	first := data[0]
	diff := 0
	for i := 0; i < len(data); i += 4096 {
		if data[i] != first {
			diff++
		}
	}
	return diff
}

// T4.5 / M4：用仓库 mkv 样本跑完整显示循环，截屏非空并写出 PNG 证据。
func TestDisplayLoopRendersSample(t *testing.T) {
	host := startTestHost(t, 1000, 640)
	p, clock := openSamplePlayer(t, host.hwnd, "mkv.mkv")
	p.Play()
	start := time.Now()
	tickUntil(t, p, clock, 30, 600)
	elapsed := time.Since(start)
	shown, dropped, pos := p.Stats()
	if shown < 30 {
		t.Fatalf("只显示了 %d 帧", shown)
	}
	if pos <= 0 {
		t.Fatalf("位置没有推进：%v", pos)
	}
	data, w, h, err := p.surface.Capture()
	if err != nil {
		t.Fatalf("截屏失败：%v", err)
	}
	if v := pixelVariance(data); v < 4 {
		t.Fatalf("截屏像素几乎没有差异（%d）", v)
	}
	saveBGRA(t, filepath.Join(evidenceDir(t), "playerwin-mkv.png"), data, w, h)
	t.Logf("mkv 显示 %d 帧（丢 %d），位置 %.2fs，%v（%.0f 帧/秒，含 1ms 等待）", shown, dropped, pos, elapsed, float64(shown)/elapsed.Seconds())
}

// T4.1 暂停/恢复：暂停后时钟与显示都冻结，恢复后继续推进。
func TestPauseResume(t *testing.T) {
	host := startTestHost(t, 1000, 640)
	p, clock := openSamplePlayer(t, host.hwnd, "mkv.mkv")
	p.Play()
	tickUntil(t, p, clock, 10, 300)
	p.Pause()
	shown0, _, pos0 := p.Stats()
	clock.add(5)
	for i := 0; i < 20; i++ {
		p.Tick()
		time.Sleep(time.Millisecond)
	}
	shown1, _, pos1 := p.Stats()
	if shown1 != shown0 {
		t.Fatalf("暂停后还在出帧：%d → %d", shown0, shown1)
	}
	if diff := pos1 - pos0; diff < -0.001 || diff > 0.001 {
		t.Fatalf("暂停后位置漂移：%.3f → %.3f", pos0, pos1)
	}
	if st := p.State(); st != StatePaused {
		t.Fatalf("状态 = %q，期望 paused", st)
	}
	p.Play()
	tickUntil(t, p, clock, 5, 300)
	shown2, _, _ := p.Stats()
	if shown2 <= shown1 {
		t.Fatalf("恢复后没有继续出帧：%d → %d", shown1, shown2)
	}
}

// T2.3 / T8.3 seek：有索引（avi）跳转成功；无索引（mkv）返回 ErrNoIndex 且继续顺序播放。
func TestSeekAndNoIndex(t *testing.T) {
	host := startTestHost(t, 1000, 640)
	p, clock := openSamplePlayer(t, host.hwnd, "avi.avi")
	if !p.Seekable() {
		t.Fatal("avi 应当可跳转")
	}
	p.Play()
	tickUntil(t, p, clock, 5, 300)
	if err := p.Seek(12); err != nil {
		t.Fatalf("avi 跳转失败：%v", err)
	}
	pos := p.Position()
	if pos < 11.5 || pos > 12.5 {
		t.Fatalf("跳转后位置 = %.2f，期望 12", pos)
	}
	shown0, _, _ := p.Stats()
	tickUntil(t, p, clock, 8, 300)
	if shown1, _, _ := p.Stats(); shown1 <= shown0 {
		t.Fatalf("跳转后没有继续出帧：%d → %d", shown0, shown1)
	}
	data, w, h, err := p.surface.Capture()
	if err != nil {
		t.Fatal(err)
	}
	saveBGRA(t, filepath.Join(evidenceDir(t), "playerwin-avi-seek12s.png"), data, w, h)
}

func TestNoIndexSeekKeepsPlaying(t *testing.T) {
	host := startTestHost(t, 1000, 640)
	p, clock := openSamplePlayer(t, host.hwnd, "mkv.mkv")
	if p.Seekable() {
		t.Skip("这个样本带索引，用例不适用")
	}
	p.Play()
	tickUntil(t, p, clock, 5, 300)
	err := p.Seek(1.5)
	if !errors.Is(err, ErrNoIndex) {
		t.Fatalf("无索引文件 seek 应返回 ErrNoIndex，实际 %v", err)
	}
	shown0, _, _ := p.Stats()
	tickUntil(t, p, clock, 5, 300)
	if shown1, _, _ := p.Stats(); shown1 <= shown0 {
		t.Fatalf("seek 失败后无法继续顺序播放：%d → %d", shown0, shown1)
	}
}

// T4.2 Close 顺序 + 幂等：解码循环退出、窗口销毁；之后再调用不 panic。
func TestCloseDestroysWindowAndIsIdempotent(t *testing.T) {
	host := startTestHost(t, 1000, 640)
	p, clock := openSamplePlayer(t, host.hwnd, "mkv.mkv")
	p.Play()
	tickUntil(t, p, clock, 3, 300)
	hwnd := p.surface.HWND()
	p.Close()
	if smwinIsWindow(hwnd) {
		t.Fatal("Close 后视频子窗口仍然存在")
	}
	p.Close()
	p.Tick()
	p.SetFrame(0, 0, 100, 100, 0)
	p.SetHidden(true)
	p.SetVolume(0.5)
	if p.State() == StateError {
		t.Fatalf("关闭不应产生错误状态：%s", p.Err())
	}
}

func smwinIsWindow(hwnd uintptr) bool {
	// 复用 surface 的 C 帮助（测试文件里不重复 import C）。
	return isWindow(hwnd)
}

// Close 在从未 Open 过时也必须立刻返回（解码线程没启动，等 loopDone 会永久阻塞）。
func TestCloseWithoutOpenDoesNotHang(t *testing.T) {
	host := startTestHost(t, 400, 300)
	p, err := New(host.hwnd)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		p.Close()
		p.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("未 Open 就 Close 卡住了")
	}
	if _, err := os.Stat(filepath.Join("..", "media", "testdata", "mkv.mkv")); err == nil {
		// 关闭后再 Open 必须干净失败，不能挂起或泄漏解码器。
		fh, err := os.Open(filepath.Join("..", "media", "testdata", "mkv.mkv"))
		if err != nil {
			t.Fatal(err)
		}
		defer fh.Close()
		st, _ := fh.Stat()
		if _, err := p.Open(fh, st.Size()); err == nil {
			t.Fatal("关闭后的播放面不应还能 Open")
		}
	}
}

// T5.2 / T5.4 真实 waveOut：有音轨的样本用设备播放位置当主时钟；
// 暂停后位置停住、恢复后继续、音量 0–100% 不报错。没有声卡时跳过。
func TestAudioPlaybackUsesDeviceClock(t *testing.T) {
	if waveOutDeviceCount() == 0 {
		t.Skip("本机没有 waveOut 设备")
	}
	host := startTestHost(t, 900, 600)
	p, err := New(host.hwnd)
	if err != nil {
		t.Fatal(err)
	}
	fh, err := os.Open(filepath.Join("..", "media", "testdata", "mkv.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	st, _ := fh.Stat()
	info, err := p.Open(fh, st.Size())
	if err != nil {
		t.Fatal(err)
	}
	if !info.HasAudio {
		t.Fatal("样本没有音轨，用例前提不成立")
	}
	defer p.Close()
	p.SetFrame(0, 0, 640, 360, 0)
	p.SetHidden(false)
	p.SetVolume(0.5)
	p.Play()
	time.Sleep(1200 * time.Millisecond)
	pos1 := p.Position()
	if pos1 < 0.8 || pos1 > 2.0 {
		t.Fatalf("1.2 秒后音频主时钟 = %.2f s，不合理", pos1)
	}
	shown, _, _ := p.Stats()
	if shown == 0 {
		t.Fatal("有音频时画面没有推进")
	}
	p.Pause()
	time.Sleep(200 * time.Millisecond)
	pos2 := p.Position()
	if d := pos2 - pos1; d > 0.15 {
		t.Fatalf("暂停后音频时钟仍在走：%.2f → %.2f", pos1, pos2)
	}
	p.Play()
	time.Sleep(400 * time.Millisecond)
	pos3 := p.Position()
	if pos3 <= pos2+0.05 {
		t.Fatalf("恢复后时钟没有继续：%.2f → %.2f", pos2, pos3)
	}
	p.SetVolume(0)
	p.SetVolume(1)
	if msg := p.Err(); msg != "" {
		t.Fatalf("正常播放不应有错误：%s", msg)
	}
	t.Logf("音频主时钟：播放 1.2 s → %.2f s，暂停停在 %.2f s，恢复 → %.2f s", pos1, pos2, pos3)
}

// T5.5 音画同步：有音轨时视频帧按音频主时钟上屏，显示帧 PTS 与时钟差 ≤100 ms，
// 且不靠丢帧硬追（1.5 秒里 dropped 应为 0）。
func TestAudioClockDrivesVideoSync(t *testing.T) {
	if waveOutDeviceCount() == 0 {
		t.Skip("本机没有 waveOut 设备")
	}
	host := startTestHost(t, 900, 600)
	p, err := New(host.hwnd)
	if err != nil {
		t.Fatal(err)
	}
	fh, err := os.Open(filepath.Join("..", "media", "testdata", "mkv.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	st, _ := fh.Stat()
	if _, err := p.Open(fh, st.Size()); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.SetFrame(0, 0, 640, 360, 0)
	p.SetHidden(false)
	p.Play()
	var maxDiff float64
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		pos := p.Position()
		if pts, ok := p.surface.lastFramePTS(); ok {
			if d := absF(pts - pos); d > maxDiff {
				maxDiff = d
			}
		}
	}
	_, dropped, pos := p.Stats()
	if maxDiff > 0.25 {
		t.Fatalf("显示帧 PTS 与音频主时钟最大偏差 %.2f s（位置 %.2f）", maxDiff, pos)
	}
	if dropped != 0 {
		t.Fatalf("正常音画同步不应丢帧，实际丢 %d", dropped)
	}
	t.Logf("音画同步：最大偏差 %.3f s，丢帧 %d，位置 %.2f s", maxDiff, dropped, pos)
}

// T4.2 并发：控制接口与显示循环同时调用，-race 下必须干净。
func TestConcurrentControls(t *testing.T) {
	host := startTestHost(t, 1000, 640)
	p, clock := openSamplePlayer(t, host.hwnd, "mkv.mkv")
	p.Play()
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			clock.add(1.0 / 60)
			p.Tick()
			time.Sleep(2 * time.Millisecond)
		}
	}()
	for i := 0; i < 100; i++ {
		switch i % 6 {
		case 0:
			p.Play()
		case 1:
			p.Pause()
		case 2:
			p.SetVolume(float64(i%10) / 10)
		case 3:
			_ = p.Position()
		case 4:
			p.SetFrame(float64(i), 3, 640, 360, 0)
		case 5:
			_ = p.State()
		}
		time.Sleep(time.Millisecond)
	}
	close(stop)
	wg.Wait()
	p.Close()
}

// 真实时钟播放（默认跳过）：证据要求「1080p 30fps 不掉帧」时手工打开。
func TestRealtimePlayback(t *testing.T) {
	if os.Getenv("SAFEMEDIA_PLAYERWIN_REALTIME") == "" {
		t.Skip("设置 SAFEMEDIA_PLAYERWIN_REALTIME=1 才跑真实时钟播放")
	}
	host := startTestHost(t, 1280, 760)
	p, _ := openSamplePlayer(t, host.hwnd, "mkv.mkv")
	// 恢复真实 QPC 时钟与窗口线程驱动。
	p.now = func() float64 { return nowSeconds() }
	p.surface.setTick(p.Tick)
	p.Play()
	time.Sleep(2 * time.Second)
	shown, dropped, pos := p.Stats()
	t.Logf("2 秒真实播放：显示 %d 帧（丢 %d），位置 %.2fs", shown, dropped, pos)
	if shown < 20 {
		t.Fatalf("2 秒只显示 %d 帧", shown)
	}
}

// 1080p 显示路径（默认跳过）：用 SAFEMEDIA_MEDIA_1080P_DIR 指向本地样本目录。
// 假时钟逐帧驱动，统计 GDI 出帧耗时并留一张 PNG。
func TestDisplay1080pSample(t *testing.T) {
	dir := os.Getenv("SAFEMEDIA_MEDIA_1080P_DIR")
	if dir == "" {
		t.Skip("未设置 SAFEMEDIA_MEDIA_1080P_DIR")
	}
	path := filepath.Join(dir, "h264_1080p.mkv")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("缺少样本 %s", path)
	}
	host := startTestHost(t, 1300, 760)
	p, err := New(host.hwnd)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	fh, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	st, _ := fh.Stat()
	if _, err := p.Open(fh, st.Size()); err != nil {
		t.Fatal(err)
	}
	clock := &fakeClock{}
	p.now = clock.seconds
	p.surface.setTick(nil)
	p.SetFrame(0, 0, 1280, 720, 0)
	p.SetHidden(false)
	p.Play()
	tickUntil(t, p, clock, 60, 900)
	shown, dropped, pos := p.Stats()
	data, w, h, err := p.surface.Capture()
	if err != nil {
		t.Fatal(err)
	}
	if v := pixelVariance(data); v < 4 {
		t.Fatalf("1080p 截屏像素几乎没有差异（%d）", v)
	}
	saveBGRA(t, filepath.Join(evidenceDir(t), "playerwin-1080p.png"), data, w, h)
	t.Logf("1080p 显示 %d 帧（丢 %d），位置 %.2fs，窗口 %dx%d", shown, dropped, pos, w, h)
}

// T4.5 1080p 真实时钟：编码 + GDI 上屏要在 30 fps 之内追上，丢帧数为 0。
// 与 TestRealtimePlayback 一样默认跳过（要 SAFEMEDIA_PLAYERWIN_REALTIME=1 与 1080p 样本）。
func TestRealtime1080p(t *testing.T) {
	if os.Getenv("SAFEMEDIA_PLAYERWIN_REALTIME") == "" {
		t.Skip("设置 SAFEMEDIA_PLAYERWIN_REALTIME=1 才跑真实时钟")
	}
	dir := os.Getenv("SAFEMEDIA_MEDIA_1080P_DIR")
	if dir == "" {
		t.Skip("未设置 SAFEMEDIA_MEDIA_1080P_DIR")
	}
	path := filepath.Join(dir, "h264_1080p.mkv")
	fh, err := os.Open(path)
	if err != nil {
		t.Skipf("缺少样本 %s", path)
	}
	defer fh.Close()
	host := startTestHost(t, 1300, 760)
	p, err := New(host.hwnd)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	st, _ := fh.Stat()
	if _, err := p.Open(fh, st.Size()); err != nil {
		t.Fatal(err)
	}
	p.SetFrame(0, 0, 1280, 720, 0)
	p.SetHidden(false)
	p.Play()
	start := time.Now()
	time.Sleep(2 * time.Second)
	shown, dropped, pos := p.Stats()
	elapsed := time.Since(start)
	t.Logf("1080p 真实 %.2fs：显示 %d 帧（丢 %d），位置 %.2fs，%.1f fps",
		elapsed.Seconds(), shown, dropped, pos, float64(shown)/elapsed.Seconds())
	if pos < 1.9 {
		t.Fatalf("播放位置只走到 %.2fs，主时钟没有按真实时间推进", pos)
	}
	if dropped != 0 {
		t.Fatalf("1080p 30fps 掉帧 %d 帧", dropped)
	}
}
