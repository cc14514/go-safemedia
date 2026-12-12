//go:build !darwin && !(windows && cgo)

package main

// selfTest 在没有内嵌解码器的平台上只做引擎自检（Linux 构建、Windows 的 CGO=0 构建）。
func selfTest() int { return engineSelfTest() }
