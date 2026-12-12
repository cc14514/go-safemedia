//go:build windows && !cgo

package main

// 纯 Go 构建（CGO_ENABLED=0）没有 ffmpeg/Win32 播放面：与其它无原生实现的平台一致，
// 引擎走浏览器 <video> + 环回流。cgo 构建走 native_windows.go。
import "github.com/cc14514/go-safemedia/internal/play"

func newNativePlayer() play.NativePlayer { return nil }

func nativeVersion() string { return "" }
