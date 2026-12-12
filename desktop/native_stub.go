//go:build !darwin && !windows

package main

import "github.com/cc14514/go-safemedia/internal/play"

// newNativePlayer 在没有原生实现的平台（如 Linux 构建）返回 nil：引擎据此走
// 浏览器 <video> 路径，页面自动隐藏原生播放控件。Windows 与 macOS 各有实现
// （desktop/native_windows.go 与 desktop/native.go）。
func newNativePlayer() play.NativePlayer { return nil }
