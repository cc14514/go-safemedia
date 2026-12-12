//go:build windows && cgo

package playerwin

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeAudio 是 audioOut 的假设备：位置由测试推进，写进来的数据全部留存，
// 用来覆盖队列状态机 / 音量 / 时钟，不需要真实声卡。
type fakeAudio struct {
	mu     sync.Mutex
	size   int
	played float64
	freeN  int
	paused bool
	resets int
	writes [][]byte
	closed bool
}

func newFakeAudio(size int) *fakeAudio {
	return &fakeAudio{size: size, freeN: audioBuffers}
}

func (f *fakeAudio) bufferBytes() int { return f.size }

func (f *fakeAudio) write(buf []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := make([]byte, len(buf))
	copy(cp, buf)
	f.writes = append(f.writes, cp)
	if f.freeN > 0 {
		f.freeN--
	}
	return nil
}

func (f *fakeAudio) free() int { return f.poll() }
func (f *fakeAudio) poll() int { f.mu.Lock(); defer f.mu.Unlock(); return f.freeN }
func (f *fakeAudio) position() float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.played
}
func (f *fakeAudio) pause() error  { f.mu.Lock(); f.paused = true; f.mu.Unlock(); return nil }
func (f *fakeAudio) resume() error { f.mu.Lock(); f.paused = false; f.mu.Unlock(); return nil }
func (f *fakeAudio) reset() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.played = 0
	f.freeN = audioBuffers
	f.resets++
	return nil
}
func (f *fakeAudio) close() { f.mu.Lock(); f.closed = true; f.mu.Unlock() }

// advance 模拟设备播了 dt 秒：位置前进，所有缓冲都视为播完（可再写）。
func (f *fakeAudio) advance(dt float64) {
	f.mu.Lock()
	f.played += dt
	f.freeN = audioBuffers
	f.mu.Unlock()
}

func (f *fakeAudio) writeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.writes)
}

func testChunk(frames int, sample int16) []byte {
	b := make([]byte, frames*AudioChannels*2)
	for i := 0; i+1 < len(b); i += 2 {
		b[i] = byte(sample)
		b[i+1] = byte(sample >> 8)
	}
	return b
}

// T5.1 队列状态机：一次最多写 4 块；设备播完后继续写；跨块数据不丢。
func TestAudioQueueFillsBuffersAndReuses(t *testing.T) {
	dev := newFakeAudio(audioBufBytes)
	s := newAudioSink(dev)
	defer s.close()
	s.resetTo(0)

	for i := 0; i < 6; i++ {
		if !s.push(testChunk(audioFramesPerBuf, 100), float64(i)*0.02) {
			t.Fatalf("第 %d 块推不进去", i)
		}
	}
	s.tick()
	if got := dev.writeCount(); got != audioBuffers {
		t.Fatalf("一次 tick 写了 %d 块，期望 %d", got, audioBuffers)
	}
	dev.advance(0.08)
	s.tick()
	if got := dev.writeCount(); got != 6 {
		t.Fatalf("播完后共写 %d 块，期望 6", got)
	}
	if got := s.queuedBytes; got != 0 {
		t.Fatalf("队列还剩 %d 字节", got)
	}
}

// T5.1 不足一块时不写半块；到结尾才补静音。
func TestAudioQueueWaitsForFullBuffer(t *testing.T) {
	dev := newFakeAudio(audioBufBytes)
	s := newAudioSink(dev)
	defer s.close()
	s.resetTo(0)
	s.push(testChunk(audioFramesPerBuf/2, 100), 0)
	s.tick()
	if n := dev.writeCount(); n != 0 {
		t.Fatalf("只有半块却写了 %d 块", n)
	}
	s.finish()
	s.tick()
	if n := dev.writeCount(); n != 1 {
		t.Fatalf("结尾补静音后写了 %d 块，期望 1", n)
	}
}

// T5.3 音量是软件增益：0.5 时样本减半，且源码里不许出现 waveOutSetVolume。
func TestAudioVolumeIsSoftwareGain(t *testing.T) {
	dev := newFakeAudio(audioBufBytes)
	s := newAudioSink(dev)
	defer s.close()
	s.resetTo(0)
	s.setVolume(0.5)
	s.push(testChunk(audioFramesPerBuf, 1000), 0)
	s.tick()
	if dev.writeCount() != 1 {
		t.Fatal("没有写出缓冲")
	}
	got := int16(uint16(dev.writes[0][0]) | uint16(dev.writes[0][1])<<8)
	if got < 495 || got > 505 {
		t.Fatalf("音量 0.5 后样本 = %d，期望 500", got)
	}
	src, err := os.ReadFile("waveout.c")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "waveOutSetVolume") {
		t.Fatal("waveout.c 不应调用 waveOutSetVolume（会改系统音量）")
	}
	if !strings.Contains(string(src), "48000") || !strings.Contains(string(src), "nChannels = 2") {
		t.Fatal("waveout.c 没有钉住 48 kHz / 2ch 输出格式")
	}
}

// T5.1 暂停后不再写，恢复后继续。
func TestAudioPauseStopsWriting(t *testing.T) {
	dev := newFakeAudio(audioBufBytes)
	s := newAudioSink(dev)
	defer s.close()
	s.resetTo(0)
	s.push(testChunk(audioFramesPerBuf, 10), 0)
	s.pause()
	s.tick()
	if n := dev.writeCount(); n != 0 {
		t.Fatalf("暂停时写了 %d 块", n)
	}
	s.resume()
	s.tick()
	if n := dev.writeCount(); n != 1 {
		t.Fatalf("恢复后写了 %d 块，期望 1", n)
	}
}

// T5.2 音频主时钟：resetTo 重锚；位置单调；seek 后从新位置继续。
func TestAudioClockRebasesOnReset(t *testing.T) {
	dev := newFakeAudio(audioBufBytes)
	s := newAudioSink(dev)
	defer s.close()
	s.resetTo(0)
	s.push(testChunk(audioFramesPerBuf, 0), 0)
	s.tick()
	dev.advance(0.02)
	if got := s.mediaTime(); got < 0.019 || got > 0.021 {
		t.Fatalf("mediaTime = %.4f，期望 0.02", got)
	}
	s.resetTo(30)
	if got := s.mediaTime(); got != 30 {
		t.Fatalf("resetTo(30) 后 mediaTime = %.4f", got)
	}
	dev.advance(0.5)
	if got := s.mediaTime(); got < 30.49 || got > 30.51 {
		t.Fatalf("seek 后 mediaTime = %.4f，期望 30.5", got)
	}
}

// T5.6 10 分钟漂移：每 20 ms 一块、设备按实际时间前进，主时钟误差不累积。
func TestAudioClockDriftTenMinutes(t *testing.T) {
	dev := newFakeAudio(audioBufBytes)
	s := newAudioSink(dev)
	defer s.close()
	s.resetTo(0)
	const chunkSec = 0.02
	const n = int(600 / chunkSec) // 10 分钟
	chunk := testChunk(audioFramesPerBuf, 0)
	var maxErr float64
	for i := 0; i < n; i++ {
		for !s.push(chunk, float64(i)*chunkSec) {
			dev.advance(chunkSec)
			s.tick()
		}
		s.tick()
		dev.advance(chunkSec)
		want := float64(i+1) * chunkSec
		if e := absF(s.mediaTime() - want); e > maxErr {
			maxErr = e
		}
	}
	if maxErr > 0.005 {
		t.Fatalf("10 分钟里主时钟最大偏差 %.4f s", maxErr)
	}
	if got := s.mediaTime(); got < 599.9 || got > 600.1 {
		t.Fatalf("10 分钟后 mediaTime = %.3f，期望 600", got)
	}
}

func absF(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// T5.4 真实 waveOut：设备存在时才跑；验证格式可打开、缓冲能播、暂停停住位置、
// reset 归零。没有声卡的机器自动跳过（go test -v 会看到原因）。
func TestWaveOutDevice(t *testing.T) {
	if waveOutDeviceCount() == 0 {
		t.Skip("本机没有 waveOut 设备")
	}
	dev, err := openWaveOut(audioBuffers, audioBufBytes)
	if err != nil {
		t.Skipf("waveOutOpen 失败（按设备不可用降级路径处理）：%v", err)
	}
	defer dev.close()
	silence := make([]byte, audioBufBytes)
	for i := 0; i < audioBuffers; i++ {
		if err := dev.write(silence); err != nil {
			t.Fatalf("写第 %d 块失败：%v", i, err)
		}
	}
	// 观察 waveOutGetPosition 的语义（是否包含排队未播的字节）：日志留证据。
	t.Logf("刚写满 %d 块后 position = %.4f s（缓冲总长 %.2f s）", audioBuffers, dev.position(), float64(audioBuffers)*audioFramesPerBuf/float64(AudioSampleRate))

	deadline := time.Now().Add(2 * time.Second)
	for dev.position() < 0.03 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	pos := dev.position()
	if pos < 0.03 {
		t.Fatalf("播放位置没有前进：%.4f s", pos)
	}
	if err := dev.pause(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	p1 := dev.position()
	time.Sleep(60 * time.Millisecond)
	p2 := dev.position()
	if d := p2 - p1; d > 0.02 {
		t.Fatalf("暂停后位置仍在走：%.4f → %.4f", p1, p2)
	}
	if err := dev.resume(); err != nil {
		t.Fatal(err)
	}
	if err := dev.reset(); err != nil {
		t.Fatal(err)
	}
	if got := dev.position(); got > 0.02 {
		t.Fatalf("reset 后位置 = %.4f，期望 0", got)
	}
}

// T5.6 / T6.5 设备不可用：播放器必须降级成静音 + QPC，不进入 error 状态，
// 但要在 Err() 里给出中文原因（页面会显示）。
func TestAudioUnavailableFallsBackToQPC(t *testing.T) {
	host := startTestHost(t, 700, 420)
	p, err := New(host.hwnd)
	if err != nil {
		t.Fatal(err)
	}
	p.newAudio = func() (audioOut, error) { return nil, errors.New("没有可用的声音设备（测试注入）") }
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
		t.Fatal("样本没有音轨，前提不成立")
	}
	defer p.Close()
	if p.audio != nil {
		t.Fatal("设备打不开时不应留下音频队列")
	}
	if msg := p.Err(); !strings.Contains(msg, "音频设备不可用") {
		t.Fatalf("Err() = %q，期望中文的静音降级原因", msg)
	}
	clock := &fakeClock{}
	p.now = clock.seconds
	p.surface.setTick(nil)
	p.SetFrame(0, 0, 640, 360, 0)
	p.SetHidden(false)
	p.Play()
	tickUntil(t, p, clock, 10, 300)
	if st := p.State(); st == StateError {
		t.Fatalf("设备不可用不应进入 error：%s", p.Err())
	}
}
