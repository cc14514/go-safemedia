//go:build windows && cgo

package playerwin

import (
	"sync"

	"github.com/cc14514/go-safemedia/desktop/media"
)

// 音频输出参数（004 / M5）：与 desktop/media 的重采样输出一致，48 kHz / 立体声 / S16LE。
const (
	AudioSampleRate    = media.OutSampleRate
	AudioChannels      = media.OutChannels
	AudioBytesPerSec   = AudioSampleRate * media.OutBytesPerFr // 192000
	audioBuffers       = 4
	audioFramesPerBuf  = AudioSampleRate / 50 // 20 ms
	audioBufBytes      = audioFramesPerBuf * media.OutBytesPerFr
	audioMaxQueuedByte = audioBufBytes * (audioBuffers * 3) // 最多预排 240 ms
)

// audioOut 是「系统声音输出」的最小面：定长缓冲 + 设备时钟 + 暂停/复位。
// 真实实现是 waveOut（waveout_windows.go）；测试用假设备驱动队列状态机。
type audioOut interface {
	free() int
	// write 把 buf（长度必须等于 bufferBytes）写进设备的一个空闲缓冲；内部拷贝。
	write(buf []byte) error
	poll() int
	// position 返回当前 epoch（自 open/reset）已播放的秒数。
	position() float64
	pause() error
	resume() error
	reset() error
	close()
	bufferBytes() int
}

type audioChunk struct {
	data []byte
	pts  float64
}

// audioSink 是解码线程与 waveOut 之间的队列 + 主时钟。
//
// 线程模型：push/tick/finish/resetTo 只由解码线程调用（解码器非并发安全），
// 队列因此不加锁；base/paused/volume/closed/err 被 HTTP 线程与 Tick 读，
// 用小锁保护。设备调用一律拿 devMu，避免和 pause() 互等。
type audioSink struct {
	dev     audioOut
	bufSize int
	scratch []byte

	queue       []audioChunk
	queuedBytes int
	anchorNext  bool // 下一块要写的数据用它的 PTS 作为 epoch 起点
	eof         bool // 解码器已到结尾：最后一块补静音后不再等数据
	freeNow     int

	devMu sync.Mutex

	mu      sync.Mutex
	base    float64
	volume  float64
	paused  bool
	closed  bool
	lastPos float64
	err     error
}

func newAudioSink(dev audioOut) *audioSink {
	return &audioSink{
		dev:     dev,
		bufSize: dev.bufferBytes(),
		scratch: make([]byte, dev.bufferBytes()),
		volume:  1,
		freeNow: audioBuffers,
	}
}

// push 把一段 S16LE 数据排进队列；队列已满时返回 false（调用方等一会儿再来）。
func (a *audioSink) push(data []byte, pts float64) bool {
	a.mu.Lock()
	closed := a.closed
	a.mu.Unlock()
	if closed || len(data) == 0 {
		return true
	}
	if a.queuedBytes >= audioMaxQueuedByte {
		return false
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	a.queue = append(a.queue, audioChunk{data: cp, pts: pts})
	a.queuedBytes += len(data)
	return true
}

// tick 尽可能填满设备缓冲；解码线程每处理一个包就调一次。
func (a *audioSink) tick() {
	a.mu.Lock()
	if a.closed || a.paused {
		a.mu.Unlock()
		return
	}
	a.mu.Unlock()

	a.devMu.Lock()
	free := a.dev.poll()
	a.devMu.Unlock()
	for free > 0 {
		if a.queuedBytes < a.bufSize && !a.eof {
			break // 不足一块（且还没到结尾）：等下一包，避免把半块写出去
		}
		if a.queuedBytes == 0 {
			break
		}
		if a.anchorNext {
			a.mu.Lock()
			a.base = a.queue[0].pts
			a.lastPos = a.base
			a.mu.Unlock()
			a.anchorNext = false
		}
		n := a.fill(a.scratch)
		if n == 0 {
			break
		}
		if n < len(a.scratch) {
			for i := n; i < len(a.scratch); i++ {
				a.scratch[i] = 0
			}
		}
		a.applyVolume(a.scratch)
		a.devMu.Lock()
		err := a.dev.write(a.scratch)
		free = a.dev.poll()
		a.devMu.Unlock()
		if err != nil {
			a.setErr(err)
			break
		}
	}
	a.mu.Lock()
	a.freeNow = free
	a.mu.Unlock()
}

// fill 从队列取出最多 len(buf) 字节；返回实际字节数。
func (a *audioSink) fill(buf []byte) int {
	n := 0
	for n < len(buf) && len(a.queue) > 0 {
		c := &a.queue[0]
		k := copy(buf[n:], c.data)
		n += k
		if k == len(c.data) {
			a.queue = a.queue[1:]
		} else {
			c.data = c.data[k:]
		}
	}
	a.queuedBytes -= n
	return n
}

// applyVolume 在软件侧乘增益（不调用 waveOutSetVolume，避免改系统音量）。
func (a *audioSink) applyVolume(buf []byte) {
	a.mu.Lock()
	g := a.volume
	a.mu.Unlock()
	if g >= 1 {
		return
	}
	for i := 0; i+1 < len(buf); i += 2 {
		s := int16(uint16(buf[i]) | uint16(buf[i+1])<<8)
		v := int32(float64(s) * g)
		if v > 32767 {
			v = 32767
		}
		if v < -32768 {
			v = -32768
		}
		buf[i] = byte(v)
		buf[i+1] = byte(v >> 8)
	}
}

func (a *audioSink) pause() {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return
	}
	a.paused = true
	a.mu.Unlock()
	a.devMu.Lock()
	_ = a.dev.pause()
	a.devMu.Unlock()
}

func (a *audioSink) resume() {
	a.mu.Lock()
	if a.closed || !a.paused {
		a.mu.Unlock()
		return
	}
	a.paused = false
	a.mu.Unlock()
	a.devMu.Lock()
	_ = a.dev.resume()
	a.devMu.Unlock()
}

// resetTo 清空队列、复位设备并把主时钟重锚到 sec（seek/换 epoch）。
func (a *audioSink) resetTo(sec float64) {
	a.queue = nil
	a.queuedBytes = 0
	a.eof = false
	a.anchorNext = true
	a.devMu.Lock()
	_ = a.dev.reset()
	paused := false
	a.mu.Lock()
	paused = a.paused
	a.base = sec
	a.lastPos = sec
	a.mu.Unlock()
	if paused {
		_ = a.dev.pause()
	}
	a.devMu.Unlock()
}

func (a *audioSink) setVolume(v float64) {
	if v < 0 {
		v = 0
	}
	if v > 1 {
		v = 1
	}
	a.mu.Lock()
	a.volume = v
	a.mu.Unlock()
}

func (a *audioSink) finish() { a.eof = true }

// mediaTime 是音频主时钟（媒体秒）。同 epoch 内单调，暂停时设备时钟停住。
func (a *audioSink) mediaTime() float64 {
	a.devMu.Lock()
	pos := a.dev.position()
	a.devMu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	t := a.base + pos
	if t < a.lastPos {
		t = a.lastPos
	}
	a.lastPos = t
	return t
}

// ended 报告「数据放完了、设备也播完了」——播放器据此把主时钟切回 QPC。
func (a *audioSink) ended() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.eof && a.queuedBytes == 0 && a.freeNow >= audioBuffers
}

func (a *audioSink) errText() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err == nil {
		return ""
	}
	return a.err.Error()
}

func (a *audioSink) setErr(err error) {
	a.mu.Lock()
	if a.err == nil {
		a.err = err
	}
	a.mu.Unlock()
}

func (a *audioSink) close() {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return
	}
	a.closed = true
	a.mu.Unlock()
	a.devMu.Lock()
	a.dev.close()
	a.devMu.Unlock()
}
