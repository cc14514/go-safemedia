//go:build windows

package media

// Windows 的 cgo 参数（004 / M2）：头文件与 .dll.a 来自 .sdk/ffmpeg-win。
//
// 链接用显式文件名（-l:libav*.dll.a）：Zig/部分 mingw 组合对裸 -lavformat 只找
// avformat.lib，找不到自建 mingw 的 libavformat.dll.a。运行期 DLL 与 exe 同目录
// （Windows 加载器优先搜索 exe 目录），不做 SetDllDirectory，保留用户可替换 DLL。

/*
#cgo CFLAGS: -I${SRCDIR}/../../.sdk/ffmpeg-win/include
#cgo LDFLAGS: -L${SRCDIR}/../../.sdk/ffmpeg-win/lib -l:libavformat.dll.a -l:libavcodec.dll.a -l:libavutil.dll.a -l:libswresample.dll.a -l:libswscale.dll.a
*/
import "C"
