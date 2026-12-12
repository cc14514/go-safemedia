//go:build windows && cgo

package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/cc14514/go-safemedia/desktop/playerwin"
	"github.com/cc14514/go-safemedia/internal/play"
)

// T6.3：Windows 必须注入真正的原生播放器（不再是 stub）。
func TestNativePlayerInjectedOnWindows(t *testing.T) {
	np := newNativePlayer()
	if np == nil {
		t.Fatal("Windows 应注入原生播放器")
	}
	// 没有 Wails 主窗口时，打开必须给中文原因而不是 panic（T6.5）。
	_, err := np.Open("x.svid", nil, 0)
	if err == nil {
		t.Fatal("没有宿主窗口时不应打开成功")
	}
	if !strings.Contains(err.Error(), "找不到桌面主窗口") {
		t.Fatalf("错误不是中文的窗口定位原因：%v", err)
	}
}

// T6.4：窗口类名必须与 Wails 配置一致（改了一边就会找不到父窗口）。
func TestHostWindowClassIsWired(t *testing.T) {
	if HostWindowClass == "" {
		t.Fatal("HostWindowClass 为空")
	}
	if !strings.HasPrefix(HostWindowClass, "Safemedia") {
		t.Fatalf("窗口类名 = %q，期望固定的 Safemedia* 前缀", HostWindowClass)
	}
	if v := nativeVersion(); !strings.Contains(v, "ffmpeg") {
		t.Fatalf("启动自检版本 = %q，期望包含 ffmpeg", v)
	}
}

// T5.6 / T6.5：没有索引的容器必须翻译成引擎认识的 play.ErrNoIndex。
func TestTranslateNoIndex(t *testing.T) {
	if err := translatePlayerError(playerwin.ErrNoIndex); !errors.Is(err, play.ErrNoIndex) {
		t.Fatalf("翻译后 = %v，期望 play.ErrNoIndex", err)
	}
	other := errors.New("别的错误")
	if err := translatePlayerError(other); err != other {
		t.Fatal("其它错误不应被改写")
	}
}
