//go:build windows && cgo

package playerwin

import "testing"

// T3.1 CSS→物理像素换算表：100% / 150% 与顶部矩形（不能被翻转）。
func TestScaleCSS(t *testing.T) {
	cases := []struct {
		name         string
		x, y, w, h   float64
		dpi          int
		wantX, wantY int
		wantW, wantH int
	}{
		{"100% 铺满", 0, 0, 1280, 720, 96, 0, 0, 1280, 720},
		{"150% 铺满", 0, 0, 1280, 720, 144, 0, 0, 1920, 1080},
		{"150% 顶部矩形不翻转", 10, 0, 640, 360, 144, 15, 0, 960, 540},
		{"150% 中段矩形", 10, 100, 640, 360, 144, 15, 150, 960, 540},
		{"200%", 12, 34, 100, 50, 192, 24, 68, 200, 100},
		{"小数四舍五入", 10.5, 1.25, 3.5, 2.5, 144, 16, 2, 5, 4},
		{"负宽高归零", 0, 0, -5, 10, 96, 0, 0, 0, 10},
		{"非法 DPI 按 96", 1, 2, 3, 4, 0, 1, 2, 3, 4},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ScaleCSS(c.x, c.y, c.w, c.h, c.dpi)
			want := Rect{c.wantX, c.wantY, c.wantW, c.wantH}
			if got != want {
				t.Fatalf("ScaleCSS(%v,%v,%v,%v,%d) = %+v，期望 %+v", c.x, c.y, c.w, c.h, c.dpi, got, want)
			}
		})
	}
}

// 顶部矩形在 150% 下仍贴着顶端：曾担心把 Cocoa 的翻转带进 Windows。
func TestTopRectStaysAtTop(t *testing.T) {
	for _, dpi := range []int{96, 120, 144, 168, 192} {
		if r := ScaleCSS(0, 0, 100, 100, dpi); r.Y != 0 {
			t.Fatalf("dpi=%d 时 y=0 变成了 %d", dpi, r.Y)
		}
		if r := ScaleCSS(0, 10, 100, 100, dpi); r.Y != int(float64(dpi)/96*10+0.5) {
			t.Fatalf("dpi=%d 时 y=10 → %d", dpi, r.Y)
		}
	}
}

func TestLetterbox(t *testing.T) {
	cases := []struct {
		srcW, srcH, dstW, dstH int
		want                   Rect
	}{
		{1920, 1080, 1280, 720, Rect{0, 0, 1280, 720}},
		{1920, 1080, 1000, 1000, Rect{0, 218, 1000, 563}},
		{320, 240, 1280, 720, Rect{160, 0, 960, 720}},
		{0, 1080, 100, 100, Rect{}},
	}
	for _, c := range cases {
		if got := Letterbox(c.srcW, c.srcH, c.dstW, c.dstH); got != c.want {
			t.Fatalf("Letterbox(%d,%d→%dx%d) = %+v，期望 %+v", c.srcW, c.srcH, c.dstW, c.dstH, got, c.want)
		}
	}
}
