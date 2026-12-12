//go:build !windows

package main

import "github.com/wailsapp/wails/v2/pkg/options"

// applyWindowsOptions 在非 Windows 平台没有意义（Wails 会忽略该字段）。
func applyWindowsOptions(*options.App) {}

// nativeVersion 只有 Windows 原生播放面需要打印；其它平台启动自检不输出。
func nativeVersion() string { return "" }
