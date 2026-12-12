//go:build windows

package main

import (
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

// HostWindowClass 是 Wails 顶层窗口的类名。main.go 用 windows.Options.WindowClassName
// 固定它，playerwin.FindHostWindow 据此拿到父窗口（T3.3 / T6.4）。
const HostWindowClass = "SafemediaMainWindow"

// applyWindowsOptions 固定 Wails 顶层窗口的类名：playerwin.FindHostWindow 靠它拿父窗口。
// Wails 默认用随机类名（wails-<id>），不固定就无法稳定定位（T3.3 / T6.4）。
func applyWindowsOptions(app *options.App) {
	app.Windows = &windows.Options{WindowClassName: HostWindowClass}
}
