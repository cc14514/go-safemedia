//go:build !cgo

// Package media 需要 cgo：ffmpeg 以动态库方式链接（003 / 004）。
// CGO_ENABLED=0 时这个包没有实现，本文件只是占位，让 `go test ./desktop/...`
// 在纯 Go 配置下仍是完整可遍历的包集合。引擎 internal/ 不 import 本包。
package media
