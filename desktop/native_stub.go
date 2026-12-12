//go:build !darwin

package main

import "github.com/cc14514/go-safemedia/internal/play"

// newNativePlayer 在非 macOS 平台返回 nil：引擎据此走浏览器 <video> 路径
// （127.0.0.1 环回流 + WebView2/Chromium 解码），页面自动隐藏原生播放控件。
//
// Windows 桌面外壳 v0 不移植 ffmpeg/AVFoundation 原生播放面，因此 mp4/mov/webm
// 可直接播，mkv/avi/flv 需要命令行配合 mpv 或未来的原生解码器。
func newNativePlayer() play.NativePlayer { return nil }
