//go:build windows && cgo

package main

// Windows 原生播放面（004 / M6.3）：把引擎的 NativePlayer 接口接到
// desktop/playerwin（ffmpeg 解码 + Win32 子窗口 + waveOut）。
//
// 引擎（internal/play）只定义接口，不 import 任何 cgo/桌面包；
// 这里与 macOS 的 native.go 是同一位置的两种实现，语义与 /player/* 完全对齐。

import (
	"errors"
	"io"
	"sync"

	"github.com/cc14514/go-safemedia/desktop/media"
	"github.com/cc14514/go-safemedia/desktop/playerwin"
	"github.com/cc14514/go-safemedia/internal/play"
)

// nativeVersion 供启动自检打印内嵌 ffmpeg 版本（T6.4 / T7.3 的雏形）。
func nativeVersion() string { return "ffmpeg " + media.Version() }

// nativePlayer 实现 play.NativePlayer：每次打开新建一个 playerwin 会话，
// 并持有「当前会话」以便关窗/锁定时统一释放。
type nativePlayer struct {
	mu  sync.Mutex
	cur play.NativeSession
}

func newNativePlayer() play.NativePlayer { return &nativePlayer{} }

func (n *nativePlayer) Open(name string, r io.ReaderAt, size int64) (play.NativeSession, error) {
	host, err := playerwin.FindHostWindow(HostWindowClass)
	if err != nil {
		return nil, err
	}
	p, err := playerwin.New(host)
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

// nativeSession 只做错误类型翻译：/player/* 要靠 sentinel 区分「没有索引」。
type nativeSession struct {
	*playerwin.Player
}

func (s nativeSession) Seek(sec float64) error {
	return translatePlayerError(s.Player.Seek(sec))
}

func translatePlayerError(err error) error {
	if errors.Is(err, playerwin.ErrNoIndex) {
		return play.ErrNoIndex
	}
	return err
}
