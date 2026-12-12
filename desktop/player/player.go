//go:build darwin

// Package player 把解码好的帧/音频交给系统合成（AVFoundation），
// 并把播放控制（播放/暂停/跳转/音量/位置）暴露成 Go 方法。
//
// 画面走 AVSampleBufferDisplayLayer，声音走 AVSampleBufferAudioRenderer，
// 两者挂在同一个 AVSampleBufferRenderSynchronizer 上 —— 音画同步由系统时钟保证，
// 不需要我们自己算漂移。
package player

/*
#cgo CFLAGS: -I${SRCDIR}
#cgo LDFLAGS: -framework AppKit -framework AVFoundation -framework CoreMedia -framework CoreVideo -framework CoreFoundation

#include <stdlib.h>
#include "player.h"
*/
import "C"

import (
	"errors"
	"io"
	"sync"
	"time"
	"unsafe"

	"github.com/cc14514/go-safemedia/desktop/media"
)

// 状态字符串（会原样出现在页面里，用英文常量便于断言）。
const (
	StatePlaying = "playing"
	StatePaused  = "paused"
	StateEnded   = "ended"
	StateError   = "error"
)

// ErrNoIndex 透传「没有索引」的语义，让上层能给出准确提示。
var ErrNoIndex = media.ErrNoIndex

// Player 是一次播放会话。
type Player struct {
	h    C.SMPlayerHandle
	dec  *media.Decoder
	done chan struct{}
	// loopDone 在解码循环真正退出后关闭。Close 必须等它，否则会把
	// 正在 dec.Next() 里的解码器释放掉（真崩过：SIGSEGV in ffmpeg）。
	loopDone chan struct{}

	mu       sync.Mutex
	state    string
	err      error
	paused   bool
	seekTo   float64
	seekTgt  bool
	volume   float64
	position float64
	seekable bool
	closed   bool

	// pending 是「已经取出来但显示层还不收」的那一帧。
	pendingVideo *media.VideoFrame
	pendingAudio *media.AudioChunk
	videoBuf     []byte
	audioBuf     []byte
}

// New 创建一个覆盖指定矩形（Cocoa 坐标，单位 point）的播放视图，并挂到主窗口上。
func New(x, y, w, h float64) (*Player, error) {
	handle := C.sm_player_new(C.double(x), C.double(y), C.double(w), C.double(h))
	if handle == 0 {
		return nil, errors.New("player: 无法创建播放视图")
	}
	p := &Player{h: handle, state: StatePaused, volume: 1,
		done: make(chan struct{}), loopDone: make(chan struct{})}
	if C.sm_player_attach(handle) == 0 {
		C.sm_player_close(handle)
		return nil, errors.New("player: 找不到可挂载的窗口")
	}
	return p, nil
}

// Open 在给定的解密流上打开一个视频（会在后台开始喂帧）。
func (p *Player) Open(r io.ReaderAt, size int64) (media.Info, error) {
	dec, err := media.Open(r, size)
	if err != nil {
		return media.Info{}, err
	}
	// 打开时就把「能不能拖动进度」问清楚，页面第一次轮询就拿到准确值。
	// 注意：探测用一次性解码器，失败不会污染正在播放的这个。
	p.seekable = media.ProbeSeekableFile(r, size)
	p.mu.Lock()
	p.dec = dec
	p.mu.Unlock()
	go p.loop()
	return dec.Info(), nil
}

// Seekable 表示这个文件能不能拖动进度（没有索引的容器不能）。
func (p *Player) Seekable() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.seekable
}

// State 返回当前状态。
func (p *Player) State() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

// Err 返回导致 error 状态的原因。
func (p *Player) Err() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err == nil {
		return ""
	}
	return p.err.Error()
}

// Position 是当前播放位置（秒）。
func (p *Player) Position() float64 {
	p.mu.Lock()
	pos := p.position
	p.mu.Unlock()
	if p.h != 0 {
		if s := float64(C.sm_player_position(p.h)); s >= 0 {
			return s
		}
	}
	return pos
}

// Duration 是总时长（秒）。
func (p *Player) Duration() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dec == nil {
		return 0
	}
	return p.dec.Info().Duration
}

// Stats 返回机器可读的运行状态（供自动化验证与排障）：
// 「视频状态,音频状态,时钟秒,是否可继续收帧,是否有错误」。
func (p *Player) Stats() string {
	if p.h == 0 {
		return "closed"
	}
	var buf [128]C.char
	C.sm_player_stats(p.h, &buf[0], C.int(len(buf)))
	return C.GoString(&buf[0])
}

// SetFrame 更新视图位置（Cocoa 坐标，单位 point）。
func (p *Player) SetFrame(x, y, w, h float64) {
	if p.h == 0 {
		return
	}
	C.sm_player_set_frame(p.h, C.double(x), C.double(y), C.double(w), C.double(h))
}

// SetHidden 隐藏/显示画面（页面切走时用）。
func (p *Player) SetHidden(hidden bool) {
	if p.h == 0 {
		return
	}
	v := C.int(0)
	if hidden {
		v = 1
	}
	C.sm_player_set_hidden(p.h, v)
}

// SetVolume 设置音量（0..1）。
func (p *Player) SetVolume(v float64) {
	p.mu.Lock()
	p.volume = v
	p.mu.Unlock()
	if p.h != 0 {
		C.sm_player_set_volume(p.h, C.double(v))
	}
}

// Play 继续播放。
func (p *Player) Play() {
	p.mu.Lock()
	if p.state == StateEnded {
		p.seekTo, p.seekTgt = 0, true
	}
	p.paused = false
	if p.state != StateError {
		p.state = StatePlaying
	}
	p.mu.Unlock()
	if p.h != 0 {
		C.sm_player_start_clock(p.h, C.double(p.Position()))
	}
}

// Pause 暂停。
func (p *Player) Pause() {
	p.mu.Lock()
	p.paused = true
	if p.state == StatePlaying {
		p.state = StatePaused
	}
	p.mu.Unlock()
	if p.h != 0 {
		C.sm_player_pause_clock(p.h)
	}
}

// Seek 跳转到 sec 秒。没有索引的文件返回 ErrNoIndex。
func (p *Player) Seek(sec float64) error {
	p.mu.Lock()
	dec := p.dec
	wasPlaying := !p.paused
	p.seekTo, p.seekTgt = sec, true
	p.pendingVideo, p.pendingAudio = nil, nil
	p.mu.Unlock()

	if dec == nil {
		return errors.New("player: 尚未打开视频")
	}
	if p.h != 0 {
		C.sm_player_pause_clock(p.h)
		C.sm_player_flush(p.h)
	}
	if err := dec.Seek(sec); err != nil {
		p.mu.Lock()
		p.seekTgt = false
		p.mu.Unlock()
		if wasPlaying && p.h != 0 {
			C.sm_player_start_clock(p.h, C.double(p.Position()))
		}
		if errors.Is(err, ErrNoIndex) {
			return ErrNoIndex
		}
		return err
	}
	// 跳转成功：把播出时钟挪到目标位置（播放中继续走，暂停则停在目标处）。
	p.mu.Lock()
	p.position = sec
	p.mu.Unlock()
	if p.h != 0 {
		if wasPlaying {
			C.sm_player_start_clock(p.h, C.double(sec))
		} else {
			C.sm_player_set_clock(p.h, C.double(sec))
		}
	}
	return nil
}

// Close 结束播放并释放资源。
func (p *Player) Close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	dec := p.dec
	p.dec = nil
	h := p.h
	p.h = 0
	p.mu.Unlock()

	// 先在「还没释放」时叫停，再等解码循环退出，最后才释放解码器与视图。
	// 顺序反了就是 use-after-free：解码线程可能正停在 dec.Next() 里。
	close(p.done)
	if dec != nil {
		<-p.loopDone
		dec.Close()
	}
	if h != 0 {
		C.sm_player_close(h)
	}
}

func (p *Player) loop() {
	defer close(p.loopDone)
	for {
		select {
		case <-p.done:
			return
		default:
		}

		p.mu.Lock()
		dec := p.dec
		closed := p.closed
		errState := p.err != nil
		isPaused := p.paused
		p.mu.Unlock()
		if closed || dec == nil || errState {
			return
		}

		// 暂停时不做解码推进（保持位置不动，省电）。
		if isPaused {
			time.Sleep(20 * time.Millisecond)
			continue
		}

		// 两条轨道必须各自独立推进：任意一路「满了」都不能把另一路饿死。
		// 曾经这里是 `视频没被接受就 continue`，结果音频喂不进去 → 时钟（由音频设备
		// 驱动）走成 0.2 倍速、画面跟着变慢。现在两路都先尝试，只有都腾不出空间才等。
		//
		// pending 与 Seek 共享（Seek 会清空它并 flush），所以读写都要持锁。
		p.mu.Lock()
		v, a := p.pendingVideo, p.pendingAudio
		p.mu.Unlock()

		accepted := false
		if v != nil && p.pushVideo(v) {
			p.mu.Lock()
			if p.pendingVideo == v {
				p.pendingVideo = nil
			}
			p.mu.Unlock()
			accepted = true
		}
		if a != nil && p.pushAudio(a) {
			p.mu.Lock()
			if p.pendingAudio == a {
				p.pendingAudio = nil
			}
			p.mu.Unlock()
			accepted = true
		}
		if p.hasPending() {
			if !accepted {
				time.Sleep(2 * time.Millisecond)
			}
			continue
		}

		pkt, err := dec.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				p.finish()
				return
			}
			p.fail(err)
			return
		}
		if pkt.Video != nil {
			f := *pkt.Video
			// 解码器复用缓冲区，交给显示层前必须拷贝。
			if cap(p.videoBuf) < len(f.Data) {
				p.videoBuf = make([]byte, len(f.Data))
			}
			buf := p.videoBuf[:len(f.Data)]
			copy(buf, f.Data)
			f.Data = buf
			p.mu.Lock()
			if p.seekTgt {
				p.seekTgt = false
				p.position = f.PTS
				if p.h != 0 {
					C.sm_player_start_clock(p.h, C.double(f.PTS))
				}
			}
			p.pendingVideo = &f
			p.mu.Unlock()
		}
		if pkt.Audio != nil {
			a := *pkt.Audio
			if cap(p.audioBuf) < len(a.Data) {
				p.audioBuf = make([]byte, len(a.Data))
			}
			buf := p.audioBuf[:len(a.Data)]
			copy(buf, a.Data)
			a.Data = buf
			p.mu.Lock()
			p.pendingAudio = &a
			p.mu.Unlock()
		}
	}
}

// pushVideo 交一帧。持锁调用 C：Close 也要拿同一把锁才能释放视图，
// 这样「正在交帧」与「关闭视图」不会重叠（重叠就是 use-after-free）。
func (p *Player) pushVideo(f *media.VideoFrame) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.h == 0 || len(f.Data) == 0 {
		return true
	}
	ok := C.sm_player_enqueue_video(p.h,
		(*C.uint8_t)(unsafe.Pointer(&f.Data[0])),
		C.int(f.W), C.int(f.H), C.int(f.Stride),
		C.double(f.PTS), C.double(f.Dur))
	if ok == 0 {
		if C.sm_player_video_failed(p.h) != 0 {
			// fail 会自己加锁，这里不能再拿。
			p.mu.Unlock()
			p.fail(errors.New("player: 显示层拒绝渲染"))
			p.mu.Lock()
			return true
		}
		return false
	}
	p.position = f.PTS
	return true
}

// pushAudio 交一段声音，同样持锁（见 pushVideo）。
func (p *Player) pushAudio(a *media.AudioChunk) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.h == 0 || len(a.Data) == 0 {
		return true
	}
	ok := C.sm_player_enqueue_audio(p.h,
		(*C.uint8_t)(unsafe.Pointer(&a.Data[0])),
		C.int(a.Frames), C.double(a.PTS))
	return ok != 0
}

// hasPending 报告是否还有一帧/一段没交出去。
func (p *Player) hasPending() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pendingVideo != nil || p.pendingAudio != nil
}

func (p *Player) finish() {
	p.mu.Lock()
	if p.err == nil {
		p.state = StateEnded
	}
	p.mu.Unlock()
	if p.h != 0 {
		C.sm_player_pause_clock(p.h)
	}
}

func (p *Player) fail(err error) {
	p.mu.Lock()
	p.err = err
	p.state = StateError
	p.mu.Unlock()
	if p.h != 0 {
		C.sm_player_pause_clock(p.h)
	}
}
