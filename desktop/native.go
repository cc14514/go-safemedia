//go:build darwin

package main

// 原生播放面（US12）：把引擎的 NativePlayer 接口接到内嵌 ffmpeg + AVFoundation 上。
//
// 位置：桌面外壳里。internal/play 只定义接口，不 import 任何解码器；
// CLI 形态不注入它，于是仍然走浏览器 <video>。

import (
	"errors"
	"io"
	"sync"

	"github.com/cc14514/go-safemedia/desktop/player"
	"github.com/cc14514/go-safemedia/internal/play"
)

// nativePlayer 实现 play.NativePlayer：每次打开创建一个播放会话。
type nativePlayer struct {
	mu  sync.Mutex
	cur play.NativeSession
}

func newNativePlayer() *nativePlayer { return &nativePlayer{} }

// Open 在给定的解密流上开始一次播放。
func (n *nativePlayer) Open(name string, r io.ReaderAt, size int64) (play.NativeSession, error) {
	// 视图先以 0 尺寸创建：页面加载后会用 /player/rect 报告真实区域。
	p, err := player.New(0, 0, 1, 1)
	if err != nil {
		return nil, err
	}
	if _, err := p.Open(r, size); err != nil {
		p.Close()
		return nil, translatePlayerError(err)
	}

	sess := nativeSession{Player: p}
	n.mu.Lock()
	old := n.cur
	n.cur = sess
	n.mu.Unlock()
	if old != nil {
		old.Close()
	}
	return sess, nil
}

// nativeSession 把 player 的哨兵错误翻译成引擎认识的类型。
type nativeSession struct {
	*player.Player
}

// Seekable 透传导航能力：没有索引的容器（如无 Cues 的 mkv）不能拖动进度。
func (s nativeSession) Seekable() bool { return s.Player.Seekable() }

// SetFrame 把引擎给的 CSS 视口坐标（左上原点）换成 Cocoa 的左下原点。
// 这是 003 行为唯一的换算点，Windows 后端不再经过这里（004 / §3.5）。
func (s nativeSession) SetFrame(x, y, w, h, vh float64) {
	s.Player.SetFrame(x, vh-y-h, w, h)
}

func (s nativeSession) Seek(sec float64) error {
	return translatePlayerError(s.Player.Seek(sec))
}

// translatePlayerError 把解码层的哨兵错误换成引擎认识的类型，
// 这样 /player/seek 才能区分「没有索引」与「真的出错」。
func translatePlayerError(err error) error {
	if errors.Is(err, player.ErrNoIndex) {
		return play.ErrNoIndex
	}
	return err
}
