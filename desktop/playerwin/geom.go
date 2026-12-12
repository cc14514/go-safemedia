//go:build windows

package playerwin

import "math"

// Rect 是物理像素矩形，坐标相对父窗口客户区，原点左上（Win32 语义）。
type Rect struct {
	X, Y, W, H int
}

// ScaleCSS 把 CSS（逻辑像素、左上原点）矩形换成物理像素（004 / §3.5、T3.1）。
//
// Windows 不做 Cocoa 的 y' = vh - y - h 翻转：y=0 就是客户区顶部。
// dpi 是父窗口的每英寸点数（96 = 100%，144 = 150%）；非法值按 96 处理。
func ScaleCSS(x, y, w, h float64, dpi int) Rect {
	if dpi <= 0 {
		dpi = 96
	}
	s := float64(dpi) / 96
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return Rect{
		X: int(math.Round(x * s)),
		Y: int(math.Round(y * s)),
		W: int(math.Round(w * s)),
		H: int(math.Round(h * s)),
	}
}

// Letterbox 计算把 srcW×srcH 等比放进 dstW×dstH 后的目标矩形（居中）。
// 这是 GDI 出帧的位置，供测试断言，不依赖窗口。
func Letterbox(srcW, srcH, dstW, dstH int) Rect {
	if srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 {
		return Rect{}
	}
	scale := math.Min(float64(dstW)/float64(srcW), float64(dstH)/float64(srcH))
	w := int(math.Round(float64(srcW) * scale))
	h := int(math.Round(float64(srcH) * scale))
	return Rect{X: (dstW - w) / 2, Y: (dstH - h) / 2, W: w, H: h}
}
