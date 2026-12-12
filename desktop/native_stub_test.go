//go:build !darwin && !windows

package main

import "testing"

// 没有原生播放实现的平台（如 Linux 构建）：stub 必须返回 nil，
// 让引擎按既有逻辑走浏览器 <video> 与环回流，并隐藏原生播放控件。
func TestNativePlayerStubKeepsBrowserPlayback(t *testing.T) {
	if np := newNativePlayer(); np != nil {
		t.Fatalf("没有原生实现的平台不应注入原生播放器，得到 %T", np)
	}
}
