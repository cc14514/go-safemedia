//go:build windows && cgo

package playerwin

import (
	"sync"
	"testing"
	"time"
)

func mkFrame(pts float64, w, h int) videoFrame {
	return videoFrame{data: make([]byte, w*h*4), w: w, h: h, stride: w * 4, pts: pts, dur: 1.0 / 30}
}

// T4.1 帧槽轮转：PTS 未到不取，到了按序取。
func TestFrameRingRotation(t *testing.T) {
	r := newFrameRing(3)
	defer r.close()
	for i := 0; i < 3; i++ {
		if !r.push(mkFrame(float64(i)*0.04, 4, 4)) {
			t.Fatal("push 失败")
		}
	}
	if f, _ := r.nextDue(-1); f != nil {
		t.Fatalf("PTS 未到却取出了帧 %v", f.pts)
	}
	for i := 0; i < 3; i++ {
		f, dropped := r.nextDue(float64(i) * 0.04)
		if f == nil {
			t.Fatalf("第 %d 帧到点了却没有取出", i)
		}
		if f.pts != float64(i)*0.04 {
			t.Fatalf("取帧顺序错了：%v，期望 %v", f.pts, float64(i)*0.04)
		}
		if dropped != 0 {
			t.Fatalf("不该丢帧，实际丢 %d", dropped)
		}
	}
	if r.len() != 0 {
		t.Fatalf("队列应为空，实际 %d", r.len())
	}
}

// T4.1 落后超过 100 ms 的帧要丢，而不是一帧一帧追。
func TestFrameRingDropsLateFrames(t *testing.T) {
	r := newFrameRing(4)
	defer r.close()
	for i := 0; i < 4; i++ {
		r.push(mkFrame(float64(i)*0.04, 4, 4))
	}
	f, dropped := r.nextDue(0.5)
	if f == nil {
		t.Fatal("没有取到最新可显示帧")
	}
	if f.pts != 0.12 {
		t.Fatalf("显示帧 PTS = %v，期望 0.12（丢掉 0/0.04/0.08）", f.pts)
	}
	if dropped != 3 {
		t.Fatalf("丢帧数 = %d，期望 3", dropped)
	}
}

// T4.1 暂停/恢复与 seek 重锚（假时钟）。
func TestPacerPauseResumeSeek(t *testing.T) {
	var p pacer
	if got := p.position(100); got != 0 {
		t.Fatalf("初始位置 = %v", got)
	}
	p.play(100)
	if got := p.position(112.5); got != 12.5 {
		t.Fatalf("播放 12.5 s 后位置 = %v", got)
	}
	p.pause(112.5)
	if got := p.position(500); got != 12.5 {
		t.Fatalf("暂停后位置 = %v，应停在 12.5", got)
	}
	p.play(500)
	if got := p.position(501); got != 13.5 {
		t.Fatalf("恢复后位置 = %v，应从 12.5 继续", got)
	}
	p.anchor(30, 501)
	if got := p.position(501); got != 30 {
		t.Fatalf("seek 后位置 = %v，期望 30", got)
	}
	if got := p.position(502); got != 31 {
		t.Fatalf("seek 后继续播放位置 = %v，期望 31", got)
	}
	p.pause(502)
	p.anchor(-5, 502)
	if got := p.position(502); got != 0 {
		t.Fatalf("负锚点应归零，实际 %v", got)
	}
}

// T4.2 队列满时 push 阻塞；close 必须把它放出来（Close 先停解码的前提）。
func TestFrameRingCloseUnblocksPush(t *testing.T) {
	r := newFrameRing(1)
	if !r.push(mkFrame(0, 2, 2)) {
		t.Fatal("第一次 push 失败")
	}
	done := make(chan bool, 1)
	go func() { done <- r.push(mkFrame(0.04, 2, 2)) }()
	select {
	case <-done:
		t.Fatal("队列满时 push 不应返回")
	case <-time.After(100 * time.Millisecond):
	}
	r.close()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("close 之后 push 应返回 false")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("close 没有唤醒阻塞的 push")
	}
}

func TestFrameRingConcurrent(t *testing.T) {
	r := newFrameRing(3)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 300; i++ {
			if !r.push(mkFrame(float64(i)*0.01, 2, 2)) {
				return
			}
		}
	}()
	gots := 0
	deadline := time.Now().Add(5 * time.Second)
	for gots < 300 && time.Now().Before(deadline) {
		if f, _ := r.nextDue(float64(gots) * 0.01); f != nil {
			gots++
			// 显示层用完要归还缓冲区，否则池子会被耗尽（与 Player.Tick 一致）。
			r.recycle(f)
		}
	}
	r.close()
	wg.Wait()
	if gots != 300 {
		t.Fatalf("收到 %d 帧，期望 300", gots)
	}
}
