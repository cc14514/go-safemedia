// Win32 子窗口实现（004 / M3）：WS_CHILD | WS_VISIBLE、WS_EX_NOACTIVATE、
// HWND_TOP；WM_ERASEBKGND 返回 1 防闪烁，WM_PAINT 交给 Go 重画最后一帧。
#define _WIN32_WINNT 0x0A00
#define WIN32_LEAN_AND_MEAN
#define UNICODE
#define _UNICODE
#include <windows.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

#include "surface.h"

static LRESULT CALLBACK sm_wndproc(HWND h, UINT m, WPARAM wp, LPARAM lp) {
	switch (m) {
	case WM_ERASEBKGND:
		return 1;
	case WM_PAINT: {
		PAINTSTRUCT ps;
		HDC dc = BeginPaint(h, &ps);
		if (dc) {
			smwin_on_paint((uintptr_t)h, (uintptr_t)dc);
		}
		EndPaint(h, &ps);
		return 0;
	}
	case WM_NCHITTEST:
		// 点击穿透到下面的 WebView2：控制条/键盘焦点不被视频面抢走（AC3.4）。
		return HTTRANSPARENT;
	case WM_GETDLGCODE:
		return DLGC_WANTARROWS;
	default:
		return DefWindowProcW(h, m, wp, lp);
	}
}

int smwin_register(const wchar_t *cls) {
	WNDCLASSEXW wc;
	memset(&wc, 0, sizeof(wc));
	wc.cbSize = sizeof(wc);
	wc.lpfnWndProc = sm_wndproc;
	wc.hInstance = GetModuleHandleW(NULL);
	wc.hCursor = LoadCursorW(NULL, IDC_ARROW);
	// 背景不刷：WM_ERASEBKGND 自己处理，避免闪黑。
	wc.hbrBackground = NULL;
	wc.lpszClassName = cls;
	if (RegisterClassExW(&wc)) return 1;
	return GetLastError() == ERROR_CLASS_ALREADY_EXISTS ? 1 : 0;
}

uintptr_t smwin_create_child(uintptr_t parent, const wchar_t *cls) {
	HWND h = CreateWindowExW(
		WS_EX_NOACTIVATE, cls, L"",
		WS_CHILD | WS_VISIBLE | WS_CLIPSIBLINGS,
		0, 0, 1, 1, (HWND)parent, NULL, GetModuleHandleW(NULL), NULL);
	return (uintptr_t)h;
}

uintptr_t smwin_create_top(const wchar_t *cls, const wchar_t *title, int w, int h) {
	if (!smwin_register(cls)) return 0;
	return (uintptr_t)CreateWindowExW(WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE, cls, title,
		WS_POPUP | WS_VISIBLE | WS_CLIPSIBLINGS, 40, 40, w, h, NULL, NULL,
		GetModuleHandleW(NULL), NULL);
}

void smwin_move(uintptr_t hwnd, int x, int y, int w, int h) {
	if (!hwnd) return;
	// HWND_TOP：盖在 WebView2 之上；SWP_NOACTIVATE 不抢焦点。
	SetWindowPos((HWND)hwnd, HWND_TOP, x, y, w, h,
		SWP_NOACTIVATE | SWP_SHOWWINDOW);
}

void smwin_show(uintptr_t hwnd, int visible) {
	if (!hwnd) return;
	ShowWindow((HWND)hwnd, visible ? SW_SHOWNA : SW_HIDE);
}

void smwin_destroy(uintptr_t hwnd) {
	if (!hwnd) return;
	DestroyWindow((HWND)hwnd);
}

void smwin_pump(void) {
	MSG msg;
	while (PeekMessageW(&msg, NULL, 0, 0, PM_REMOVE)) {
		TranslateMessage(&msg);
		DispatchMessageW(&msg);
	}
}

unsigned int smwin_dpi(uintptr_t hwnd) {
	if (!hwnd) return 96;
	UINT d = GetDpiForWindow((HWND)hwnd);
	return d == 0 ? 96 : d;
}

int smwin_client_size(uintptr_t hwnd, int *w, int *h) {
	RECT r;
	if (!hwnd || !GetClientRect((HWND)hwnd, &r)) return 0;
	*w = r.right - r.left;
	*h = r.bottom - r.top;
	return 1;
}

int smwin_frame(uintptr_t hwnd, int *x, int *y, int *w, int *h) {
	HWND hw = (HWND)hwnd;
	RECT r;
	if (!hw || !GetWindowRect(hw, &r)) return 0;
	HWND parent = GetParent(hw);
	POINT tl, br;
	tl.x = r.left;
	tl.y = r.top;
	br.x = r.right;
	br.y = r.bottom;
	if (parent) {
		MapWindowPoints(HWND_DESKTOP, parent, &tl, 1);
		MapWindowPoints(HWND_DESKTOP, parent, &br, 1);
	}
	*x = tl.x;
	*y = tl.y;
	*w = br.x - tl.x;
	*h = br.y - tl.y;
	return 1;
}

int smwin_draw(uintptr_t hwnd, const uint8_t *bgra, int w, int h, int stride, int dx, int dy, int dw, int dh) {
	if (!hwnd || !bgra || w <= 0 || h <= 0) return 0;
	HWND hw = (HWND)hwnd;
	HDC dc = GetDC(hw);
	if (!dc) return 0;
	RECT cr;
	GetClientRect(hw, &cr);
	int ok = smwin_draw_hdc((uintptr_t)dc, bgra, w, h, stride, cr.right - cr.left, cr.bottom - cr.top, dx, dy, dw, dh);
	ReleaseDC(hw, dc);
	return ok;
}

int smwin_draw_hdc(uintptr_t hdc, const uint8_t *bgra, int w, int h, int stride, int cw, int ch, int dx, int dy, int dw, int dh) {
	if (!hdc || !bgra || w <= 0 || h <= 0) return 0;
	HDC dc = (HDC)hdc;
	RECT cr;
	cr.left = 0; cr.top = 0; cr.right = cw; cr.bottom = ch;
	// letterbox 黑边
	FillRect(dc, &cr, (HBRUSH)GetStockObject(BLACK_BRUSH));
	BITMAPINFO bi;
	memset(&bi, 0, sizeof(bi));
	bi.bmiHeader.biSize = sizeof(BITMAPINFOHEADER);
	bi.bmiHeader.biWidth = w;
	bi.bmiHeader.biHeight = -h; // top-down
	bi.bmiHeader.biPlanes = 1;
	bi.bmiHeader.biBitCount = 32;
	bi.bmiHeader.biCompression = BI_RGB;
	SetStretchBltMode(dc, COLORONCOLOR);
	return StretchDIBits(dc, dx, dy, dw, dh, 0, 0, w, h, bgra, &bi, DIB_RGB_COLORS, SRCCOPY) > 0 ? 1 : 0;
}

uintptr_t smwin_find(const wchar_t *cls) {
	return (uintptr_t)FindWindowW(cls, NULL);
}

int smwin_is_window(uintptr_t hwnd) {
	return hwnd && IsWindow((HWND)hwnd) ? 1 : 0;
}

int smwin_capture(uintptr_t hwnd, uint8_t **out, int *w, int *h) {
	if (!hwnd || !out || !w || !h) return 0;
	HWND hw = (HWND)hwnd;
	RECT r;
	if (!GetClientRect(hw, &r)) return 0;
	int cw = r.right - r.left, ch = r.bottom - r.top;
	if (cw <= 0 || ch <= 0) return 0;
	HDC wdc = GetDC(hw);
	HDC mdc = CreateCompatibleDC(wdc);
	HBITMAP bmp = CreateCompatibleBitmap(wdc, cw, ch);
	HGDIOBJ old = SelectObject(mdc, bmp);
	BitBlt(mdc, 0, 0, cw, ch, wdc, 0, 0, SRCCOPY);
	BITMAPINFO bi;
	memset(&bi, 0, sizeof(bi));
	bi.bmiHeader.biSize = sizeof(BITMAPINFOHEADER);
	bi.bmiHeader.biWidth = cw;
	bi.bmiHeader.biHeight = -ch;
	bi.bmiHeader.biPlanes = 1;
	bi.bmiHeader.biBitCount = 32;
	bi.bmiHeader.biCompression = BI_RGB;
	uint8_t *buf = (uint8_t *)malloc((size_t)cw * (size_t)ch * 4);
	int ok = buf && GetDIBits(mdc, bmp, 0, ch, buf, &bi, DIB_RGB_COLORS) == ch;
	SelectObject(mdc, old);
	DeleteObject(bmp);
	DeleteDC(mdc);
	ReleaseDC(hw, wdc);
	if (!ok) {
		free(buf);
		return 0;
	}
	*out = buf;
	*w = cw;
	*h = ch;
	return 1;
}

void smwin_free(void *p) { free(p); }

double smwin_now(void) {
	LARGE_INTEGER c, f;
	QueryPerformanceFrequency(&f);
	QueryPerformanceCounter(&c);
	return (double)c.QuadPart / (double)f.QuadPart;
}
