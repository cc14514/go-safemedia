//go:build windows && cgo

package playerwin

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/cc14514/go-safemedia/desktop/media"
)

// 状态字符串与 macOS 实现保持一致（页面按这些值判断）。
const (
	StatePlaying = "playing"
	StatePaused  = "paused"
	StateEnded   = "ended"
	StateError   = "error"
)

// ErrNoIndex 透传「没有索引」的语义。
var ErrNoIndex = media.ErrNoIndex

const frameSlots = 3 // 最多 3 个 1080p 帧缓冲（T4.3）

type seekReq struct {
	sec  float64
	done chan error
}

// Player 是一次 Windows 原生播放会话：Win32 子窗口 + GDI 出帧 + 主时钟。
// 有音轨时用 waveOut 的播放位置当主时钟，没有音轨（或设备不可用）时退回 QPC；
// 所有导出方法都可被 HTTP handler 并发调用。
type Player struct {
	surface *surface
	dec     *media.Decoder
	ring    *frameRing
	// audio 是 waveOut 队列与音频主时钟（M5）；没有音轨或设备打不开时为 nil。
	audio *audioSink
	// disableAudio 只给测试用：让含音轨的样本也走 QPC 假时钟，保持确定性。
	disableAudio bool
	// newAudio 可被测试替换，用来覆盖「设备打不开」的降级路径；生产用 waveOut。
	newAudio func() (audioOut, error)

	// now 是墙钟（秒）。测试注入假时钟来驱动帧调度。
	now func() float64

	seekCh chan seekReq
	done   chan struct{}

	mu       sync.Mutex
	pacer    pacer
	state    string
	err      error
	seekable bool
	volume   float64
	hidden   bool
	closed   bool
	eof      bool
	duration float64
	shown    int64
	dropped  int64
	// audioErr 是「设备打不开」的中文原因：视频继续静音播放，页面通过 Err()
	// 显示原因（AC5.2 / T5.6）。
	audioErr error
	// audioFallback 表示音频已播完、主时钟已切回 QPC 并从音频末尾续上。
	audioFallback bool
	// started 表示解码线程已经启动（Open 成功后才为真）。Close 只能对已启动的
	// 线程等 loopDone；没 Open 过就 Close 时等它会永久阻塞。
	started bool

	loopDone chan struct{}
}

// New 在给定的父窗口句柄里创建播放面。Production 侧由外壳用
// FindHostWindow 取 Wails 顶层 HWND 后传入；测试传自己的测试窗口。
func New(parent uintptr) (*Player, error) {
	s, err := newSurface(parent)
	if err != nil {
		return nil, err
	}
	p := &Player{
		surface:  s,
		now:      func() float64 { return float64(qpcNow()) },
		newAudio: func() (audioOut, error) { return openWaveOut(audioBuffers, audioBufBytes) },
		seekCh:   make(chan seekReq, 1),
		done:     make(chan struct{}),
		state:    StatePaused,
		volume:   1,
		loopDone: make(chan struct{}),
	}
	p.ring = newFrameRing(frameSlots)
	s.setTick(p.Tick)
	// 默认可见：引擎页面只上报 /player/rect，从不调用 SetHidden（与 macOS 视图一致）；
	// 拿到真实矩形前尺寸是 0×0，所以不会闪一块黑。
	s.SetVisible(true)
	return p, nil
}

func qpcNow() float64 {
	// 单独包一层，避免在测试里调用 C（测试会替换 Player.now）。
	return nowSeconds()
}

// Open 在给定的解密流（一般是 vault.Reader）上打开视频并启动解码线程。
func (p *Player) Open(r io.ReaderAt, size int64) (media.Info, error) {
	dec, err := media.Open(r, size)
	if err != nil {
		return media.Info{}, err
	}
	// 打开时把「能不能拖进度」问清楚；探测用一次性解码器，不扰动播放中的这个。
	seekable := media.ProbeSeekableFile(r, size)
	info := dec.Info()
	var sink *audioSink
	var audioErr error
	if info.HasAudio && !p.disableAudio {
		dev, aerr := p.newAudio()
		if aerr != nil {
			audioErr = fmt.Errorf("音频设备不可用，已改为静音播放：%w", aerr)
			fmt.Fprintf(os.Stderr, "[playerwin] %s\n", audioErr)
		} else {
			sink = newAudioSink(dev)
		}
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		if sink != nil {
			sink.close()
		}
		dec.Close()
		return media.Info{}, errors.New("playerwin: 会话已关闭")
	}
	p.dec = dec
	p.seekable = seekable
	p.duration = info.Duration
	p.audio = sink
	p.audioErr = audioErr
	p.started = true
	p.mu.Unlock()
	go p.decodeLoop()
	return info, nil
}

// Play 继续播放。
func (p *Player) Play() {
	p.mu.Lock()
	if p.closed || p.state == StateError {
		p.mu.Unlock()
		return
	}
	ended := p.state == StateEnded
	p.mu.Unlock()
	if ended {
		// 播完之后再点播放：从 0 重新开始（解码线程已退出，必须真正 seek 重建）。
		_ = p.Seek(0)
	}
	p.mu.Lock()
	p.pacer.play(p.now())
	p.state = StatePlaying
	a := p.audio
	p.mu.Unlock()
	if a != nil {
		a.resume()
	}
}

// Pause 暂停（时钟停在当前位置）。
func (p *Player) Pause() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.pacer.pause(p.now())
	if p.state == StatePlaying {
		p.state = StatePaused
	}
	a := p.audio
	p.mu.Unlock()
	if a != nil {
		a.pause()
	}
}

// Seek 跳到 sec 秒。真正的 dec.Seek 在解码线程里执行（解码器非并发安全）。
func (p *Player) Seek(sec float64) error {
	p.mu.Lock()
	if p.closed || p.dec == nil {
		p.mu.Unlock()
		return errors.New("playerwin: 尚未打开视频")
	}
	wasPlaying := p.state == StatePlaying
	p.mu.Unlock()

	req := seekReq{sec: sec, done: make(chan error, 1)}
	select {
	case p.seekCh <- req:
	case <-p.done:
		return errors.New("playerwin: 会话已关闭")
	case <-time.After(2 * time.Second):
		return errors.New("playerwin: 跳转请求超时")
	}
	var err error
	select {
	case err = <-req.done:
	case <-p.done:
		return errors.New("playerwin: 会话已关闭")
	case <-time.After(10 * time.Second):
		return errors.New("playerwin: 跳转超时")
	}
	if err != nil {
		return err
	}
	p.mu.Lock()
	if wasPlaying {
		p.pacer.anchor(sec, p.now())
		p.state = StatePlaying
	} else {
		p.pacer.anchor(sec, p.now())
		p.state = StatePaused
	}
	a := p.audio
	p.mu.Unlock()
	if a != nil {
		// 解码线程已经 resetTo(sec) 并重锚了音频时钟；这里只同步暂停态。
		if wasPlaying {
			a.resume()
		} else {
			a.pause()
		}
	}
	return nil
}

// SetVolume 设置软件音量（乘增益，不调用 waveOutSetVolume，避免改系统音量）。
func (p *Player) SetVolume(v float64) {
	if v < 0 {
		v = 0
	}
	if v > 1 {
		v = 1
	}
	p.mu.Lock()
	p.volume = v
	a := p.audio
	p.mu.Unlock()
	if a != nil {
		a.setVolume(v)
	}
}

// Position 是当前媒体时间（秒）。
func (p *Player) Position() float64 {
	return p.masterPosition()
}

// Duration 是总时长（秒）。
func (p *Player) Duration() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.duration
}

// State 返回 playing | paused | ended | error。
func (p *Player) State() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

// Seekable 表示这个文件能否拖动进度。
func (p *Player) Seekable() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.seekable
}

// Err 返回导致 error 状态的中文原因。
func (p *Player) Err() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err == nil {
		if p.audioErr != nil {
			return p.audioErr.Error()
		}
		if p.audio != nil {
			return p.audio.errText()
		}
		return ""
	}
	return p.err.Error()
}

// SetFrame 接收引擎转交的 CSS 视口坐标（左上原点、逻辑像素，004 / §3.5）：
// Windows 后端按父窗口 DPI 换算成物理像素，**不做** Cocoa 的 y 翻转；
// vh 是 CSS 视口高度，只在 macOS 后端用于翻转，这里用不上。
func (p *Player) SetFrame(x, y, w, h, vh float64) {
	_ = vh
	if p.isClosed() {
		return
	}
	r := ScaleCSS(x, y, w, h, p.surface.DPI())
	p.surface.SetRect(r, true)
}

// SetHidden 隐藏/显示视频面（导航、锁定、切档）。
func (p *Player) SetHidden(hidden bool) {
	p.mu.Lock()
	p.hidden = hidden
	p.mu.Unlock()
	p.surface.SetVisible(!hidden)
}

func (p *Player) isClosed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

// Tick 是显示调度的一步：按主时钟取一帧上屏，落后 >100 ms 的中间帧丢掉。
// 窗口线程每轮消息循环调用；测试用假时钟直接调用。
func (p *Player) Tick() {
	p.mu.Lock()
	if p.closed || p.state != StatePlaying || p.hidden {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	pos := p.masterPosition()

	f, dropped := p.ring.nextDue(pos)
	if f != nil {
		// present 返回被替换下来的旧帧；若窗口不可见会原样返回 f（没有接手），
		// 两种情况都要把缓冲区还给 ring，否则 4 个缓冲用完后解码线程会永远等空间。
		if old := p.surface.present(f); old != nil {
			p.ring.recycle(old)
		}
		p.mu.Lock()
		p.shown++
		p.dropped += int64(dropped)
		p.mu.Unlock()
		return
	}
	p.mu.Lock()
	eof := p.eof
	ended := p.state == StateEnded
	dur := p.duration
	last := pos
	p.mu.Unlock()
	if eof && !ended && p.ring.len() == 0 && (dur <= 0 || last >= dur-0.05) {
		p.mu.Lock()
		if p.state == StatePlaying {
			p.state = StateEnded
		}
		p.mu.Unlock()
	}
}

// Stats 返回「已显示帧数,丢帧数,位置」供测试与排障。
func (p *Player) Stats() (shown, dropped int64, pos float64) {
	pos = p.masterPosition()
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.shown, p.dropped, pos
}

// Close 的顺序（与 macOS 的 use-after-free 教训一致）：
// 先停解码循环并等它退出 → 再释放解码器 → 最后销毁窗口。
func (p *Player) Close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	dec := p.dec
	p.dec = nil
	started := p.started
	p.mu.Unlock()

	close(p.done)
	if a := p.audio; a != nil {
		a.pause() // 先停声，再等解码线程退出
	}
	p.ring.close()
	if started {
		<-p.loopDone
	}
	if p.audio != nil {
		p.audio.close()
	}
	if dec != nil {
		dec.Close()
	}
	p.surface.Close()
}

func (p *Player) decodeLoop() {
	defer close(p.loopDone)
	for {
		select {
		case <-p.done:
			return
		default:
		}
		select {
		case req := <-p.seekCh:
			p.applySeek(req)
			continue
		default:
		}

		p.mu.Lock()
		dec := p.dec
		p.mu.Unlock()
		if dec == nil {
			return
		}
		pkt, err := dec.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				p.mu.Lock()
				p.eof = true
				a := p.audio
				p.mu.Unlock()
				if a != nil {
					// 把最后不足一块的尾巴补静音写出去，再等设备放完（有上限，
					// 期间响应 Close：p.done 一关就退出）。
					a.finish()
					a.tick()
					deadline := time.Now().Add(500 * time.Millisecond)
					for !a.ended() && time.Now().Before(deadline) {
						select {
						case <-p.done:
							return
						default:
						}
						a.tick()
						time.Sleep(5 * time.Millisecond)
					}
				}
				return
			}
			p.fail(err)
			return
		}
		if pkt.Video == nil {
			if pkt.Audio != nil && p.audio != nil {
				if !p.pushAudio(pkt.Audio) {
					return
				}
				continue
			}
			if p.audio != nil {
				p.audio.tick()
			}
			continue
		}
		v := pkt.Video
		f := videoFrame{data: v.Data, w: v.W, h: v.H, stride: v.Stride, pts: v.PTS, dur: v.Dur}
		if !p.pushFrame(f) {
			return
		}
		if p.audio != nil {
			p.audio.tick()
		}
	}
}

// pushAudio 把一段音频送进 waveOut 队列；队列满时等一会儿，期间照样处理 seek/close。
func (p *Player) pushAudio(a *media.AudioChunk) bool {
	for {
		if p.audio.push(a.Data, a.PTS) {
			p.audio.tick()
			return true
		}
		select {
		case <-p.done:
			return false
		case req := <-p.seekCh:
			p.applySeek(req)
			return true
		case <-time.After(5 * time.Millisecond):
		}
		p.audio.tick()
	}
}

// pushFrame 把帧送进 ring；满了就等 5 ms 再看一眼 seek/close。
// 等的时候解码器没有推进，f.data 仍然有效。
func (p *Player) pushFrame(f videoFrame) bool {
	for {
		if p.ring.tryPush(f) {
			return true
		}
		select {
		case <-p.done:
			return false
		case req := <-p.seekCh:
			p.applySeek(req)
			return true
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// applySeek 在解码线程内执行（只有它碰 dec），成功后清队列并重锚时钟。
func (p *Player) applySeek(req seekReq) {
	p.mu.Lock()
	dec := p.dec
	p.mu.Unlock()
	if dec == nil {
		req.done <- errors.New("playerwin: 尚未打开视频")
		return
	}
	if err := dec.Seek(req.sec); err != nil {
		if errors.Is(err, media.ErrNoIndex) {
			err = ErrNoIndex
		}
		req.done <- err
		return
	}
	p.ring.clear()
	if p.audio != nil {
		p.audio.resetTo(req.sec)
	}
	p.mu.Lock()
	p.eof = false
	p.audioFallback = false
	if p.state == StateEnded {
		p.state = StatePaused
	}
	p.mu.Unlock()
	req.done <- nil
}

// masterPosition 给出调度用的媒体时间：有音频且没播完时用 waveOut 的播放位置，
// 否则用 QPC 节拍器（无音轨，或音频比视频短，从音频末尾续上）。
func (p *Player) masterPosition() float64 {
	p.mu.Lock()
	a := p.audio
	dur := p.duration
	p.mu.Unlock()
	if a != nil && !a.ended() {
		return clampToDuration(a.mediaTime(), dur)
	}
	p.mu.Lock()
	if a != nil && !p.audioFallback {
		p.pacer.anchor(a.mediaTime(), p.now())
		p.audioFallback = true
	}
	pos := p.pacer.position(p.now())
	p.mu.Unlock()
	return clampToDuration(pos, dur)
}

func clampToDuration(pos, dur float64) float64 {
	if pos < 0 {
		return 0
	}
	if dur > 0 && pos > dur {
		return dur
	}
	return pos
}

func (p *Player) fail(err error) {
	p.mu.Lock()
	if p.err == nil {
		p.err = err
	}
	p.state = StateError
	p.mu.Unlock()
}

// String 便于日志：状态与位置。
func (p *Player) String() string {
	return fmt.Sprintf("playerwin %s %.2fs", p.State(), p.Position())
}
