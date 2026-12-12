//go:build windows && cgo

package main

import (
	"fmt"
	"os"

	"github.com/cc14514/go-safemedia/desktop/media"
)

// selfTest 是 Windows 发行包的启动自检（004 / T7.3）：
//   - 进程能起来就说明 Windows 加载器已经找到同目录的 5 个 ffmpeg DLL；
//   - media.Version() 证明 libavutil 真的被调用到（不是只找到文件）；
//   - engineSelfTest 再验证引擎以锁定态起步、登录页 200。
//
// 用法：$env:SAFEMEDIA_SELFTEST=1; .\safemedia.exe（GUI 子系统无控制台，看退出码）
func selfTest() int {
	if v := media.Version(); v == "" {
		fmt.Fprintln(os.Stderr, "[selftest] ✗ 内嵌解码器加载失败（同目录是否有 5 个 DLL？）")
		return 1
	}
	fmt.Printf("[selftest] OK 内嵌解码器 %s（DLL 已从包内加载）\n", media.Version())
	return engineSelfTest()
}
