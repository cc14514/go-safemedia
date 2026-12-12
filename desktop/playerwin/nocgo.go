//go:build windows && !cgo

// Package playerwin 是 Windows 原生播放面，依赖 cgo（ffmpeg + Win32 胶水）。
// CGO_ENABLED=0 时没有实现；本文件只是占位。
package playerwin
