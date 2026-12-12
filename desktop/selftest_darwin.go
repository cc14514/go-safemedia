//go:build darwin

package main

import (
	"fmt"
	"os"

	"github.com/cc14514/go-safemedia/desktop/media"
	"github.com/cc14514/go-safemedia/internal/version"
)

// selfTest 是打包后的启动自检：只验证「包内的 @rpath 动态库能被 dyld 加载」，
// 不开窗口、不碰账户与密档。用法：SAFEMEDIA_SELFTEST=1 safemedia.app/Contents/MacOS/safemedia
//
// 存在的理由：dyld 的搜索路径只有在真跑包里那个可执行文件时才算被验证过，
// 而开窗口的人工冒烟会闪一下屏幕、也没法进自动化。
func selfTest() int {
	v := media.Version()
	if v == "" {
		fmt.Fprintln(os.Stderr, "[selftest] ✗ 内嵌解码器加载失败")
		return 1
	}
	fmt.Printf("[selftest] OK 内嵌解码器 %s；版本 %s\n", v, version.String())
	return 0
}
