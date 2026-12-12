//go:build darwin

package media

// 平台相关的 cgo 参数（003）：头文件来自 .sdk/ffmpeg，dylib 用 @rpath 由
// bundle.sh 改写；这里保持 003 的原样，行为与测试不得变化。

/*
#cgo CFLAGS: -I${SRCDIR}/../../.sdk/ffmpeg/include
#cgo LDFLAGS: -L${SRCDIR}/../../.sdk/ffmpeg/lib -lavformat -lavcodec -lavutil -lswresample -lswscale -Wl,-rpath,${SRCDIR}/../../.sdk/ffmpeg/lib
*/
import "C"
