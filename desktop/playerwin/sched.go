//go:build windows

package playerwin

import "sync"

// maxLate 是显示门槛：主时钟比帧 PTS 晚这么多就丢帧（004 / T4.1）。
const maxLate = 0.100

// videoFrame 是一帧 BGRA。ring 里的每帧都有独立缓冲，解码器复用内存的那一帧
// 在 push 时就被拷进来，所以 ring 可以安全跨线程。
type videoFrame struct {
	data   []byte
	w, h   int
	stride int
	pts    float64
	dur    float64
}

// frameRing 是最多 n 帧的队列：解码线程 push（满了就等），窗口线程 nextDue 取。
// 固定槽位、每槽只扩容一次，运行中不按帧分配（T4.3）。
type frameRing struct {
	mu       sync.Mutex
	notFull  *sync.Cond
	notEmpty *sync.Cond
	slots    []*videoFrame
	head     int
	tail     int
	count    int
	closed   bool
	dropped  int
	// free 是「已出队、显示层用完后归还」的缓冲区池。所有权在出队时转移：
	// 解码线程不会碰已弹出的帧，显示层也不必每帧拷贝（T4.3）。
	free   []*videoFrame
	alloc  int
	maxBuf int
}

func newFrameRing(n int) *frameRing {
	if n <= 0 {
		n = 1
	}
	r := &frameRing{slots: make([]*videoFrame, n), maxBuf: n + 1}
	r.notFull = sync.NewCond(&r.mu)
	r.notEmpty = sync.NewCond(&r.mu)
	return r
}

// push 把一帧拷进队尾；队列满时阻塞。close 后返回 false。
func (r *frameRing) push(f videoFrame) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for r.count == len(r.slots) && !r.closed {
		r.notFull.Wait()
	}
	if r.closed {
		return false
	}
	slot := r.takeBufLocked()
	if slot == nil {
		return false
	}
	copyFrame(slot, f)
	r.slots[r.tail] = slot
	r.tail = (r.tail + 1) % len(r.slots)
	r.count++
	r.notEmpty.Signal()
	return true
}

// tryPush 是非阻塞版本：队列满返回 false，调用方自己决定等多久、
// 这样解码循环在等空间时还能处理 seek/close（不会卡死在 push 里）。
func (r *frameRing) tryPush(f videoFrame) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.count == len(r.slots) {
		return false
	}
	slot := r.takeBufLocked()
	if slot == nil {
		return false
	}
	copyFrame(slot, f)
	r.slots[r.tail] = slot
	r.tail = (r.tail + 1) % len(r.slots)
	r.count++
	r.notEmpty.Signal()
	return true
}

// nextDue 返回「该上屏」的那一帧：先丢掉落后超过 maxLate 的旧帧，
// 再取队头（PTS 已到）。没有到点的帧返回 nil。
func (r *frameRing) nextDue(now float64) (*videoFrame, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	dropped := 0
	for r.count > 1 && r.slots[r.head].pts <= now-maxLate {
		r.popLocked()
		dropped++
	}
	if r.count > 0 && r.slots[r.head].pts <= now {
		f := r.slots[r.head]
		r.popLocked()
		return f, dropped
	}
	return nil, dropped
}

func (r *frameRing) popLocked() {
	r.slots[r.head] = nil
	r.head = (r.head + 1) % len(r.slots)
	r.count--
	r.notFull.Signal()
}

// clear 丢弃所有排队帧（seek 时用）。
func (r *frameRing) clear() {
	r.mu.Lock()
	for r.count > 0 {
		f := r.slots[r.head]
		r.popLocked()
		if f != nil {
			r.free = append(r.free, f)
		}
	}
	r.mu.Unlock()
}

// recycle 把显示层用完的缓冲区还回池子；最多保留 maxBuf 个，避免无限持有。
func (r *frameRing) recycle(f *videoFrame) {
	if f == nil {
		return
	}
	r.mu.Lock()
	if !r.closed && len(r.free) < r.maxBuf {
		r.free = append(r.free, f)
	}
	r.mu.Unlock()
}

func (r *frameRing) takeBufLocked() *videoFrame {
	if n := len(r.free); n > 0 {
		f := r.free[n-1]
		r.free = r.free[:n-1]
		return f
	}
	if r.alloc < r.maxBuf {
		r.alloc++
		return &videoFrame{}
	}
	return nil
}

func copyFrame(dst *videoFrame, src videoFrame) {
	if cap(dst.data) < len(src.data) {
		dst.data = make([]byte, len(src.data))
	}
	dst.data = dst.data[:len(src.data)]
	copy(dst.data, src.data)
	dst.w, dst.h, dst.stride = src.w, src.h, src.stride
	dst.pts, dst.dur = src.pts, src.dur
}

func (r *frameRing) close() {
	r.mu.Lock()
	r.closed = true
	r.head, r.tail, r.count = 0, 0, 0
	r.notFull.Broadcast()
	r.notEmpty.Broadcast()
	r.mu.Unlock()
}

func (r *frameRing) len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.count
}

func (r *frameRing) pendingPTS() (float64, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.count == 0 {
		return 0, false
	}
	return r.slots[r.head].pts, true
}

// pacer 把墙钟（秒）映射成媒体时间。暂停时停在原处，恢复不跳；
// seek 用 anchor 重新锚定，丢帧/等待都由 nextDue 按 PTS 决定。
// 这里不读真实时钟，测试用假时钟即可覆盖状态机（T4.1）。
type pacer struct {
	anchorMedia float64
	anchorWall  float64
	playing     bool
}

func (p *pacer) position(wall float64) float64 {
	if !p.playing {
		return p.anchorMedia
	}
	pos := p.anchorMedia + (wall - p.anchorWall)
	if pos < 0 {
		return 0
	}
	return pos
}

func (p *pacer) play(wall float64) {
	if p.playing {
		return
	}
	p.anchorWall = wall
	p.playing = true
}

func (p *pacer) pause(wall float64) {
	if !p.playing {
		return
	}
	p.anchorMedia = p.position(wall)
	p.anchorWall = wall
	p.playing = false
}

func (p *pacer) anchor(media, wall float64) {
	if media < 0 {
		media = 0
	}
	p.anchorMedia = media
	p.anchorWall = wall
}
