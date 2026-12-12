//go:build !darwin

package main

import "testing"

// Windows 桌面外壳 v0 不移植原生播放面：stub 必须返回 nil，
// 让引擎按既有逻辑走浏览器 <video> 与环回流，并隐藏原生播放控件。
func TestNativePlayerStubKeepsBrowserPlayback(t *testing.T) {
	if np := newNativePlayer(); np != nil {
		t.Fatalf("非 darwin 平台不应注入原生播放器，得到 %T", np)
	}
}
