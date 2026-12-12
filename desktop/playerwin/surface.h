// Win32 子窗口胶水（004 / M3）。所有函数都只碰 HWND 与 GDI，不认识解码器。
#ifndef SM_PLAYERWIN_SURFACE_H
#define SM_PLAYERWIN_SURFACE_H

#include <stdint.h>

// 注册子窗口类（重复注册视为成功）。返回 0 表示失败。
int smwin_register(const wchar_t *cls);

// 在 parent 客户区内建一个无激活的子窗口；失败返回 NULL。
uintptr_t smwin_create_child(uintptr_t parent, const wchar_t *cls);

// 建一个顶层窗口（测试/离屏夹具用）。
uintptr_t smwin_create_top(const wchar_t *cls, const wchar_t *title, int w, int h);

void smwin_move(uintptr_t hwnd, int x, int y, int w, int h);
void smwin_show(uintptr_t hwnd, int visible);
void smwin_destroy(uintptr_t hwnd);
void smwin_pump(void);

// 父窗口 DPI（96 = 100%）。
unsigned int smwin_dpi(uintptr_t hwnd);

int smwin_client_size(uintptr_t hwnd, int *w, int *h);

// 子窗口在父窗口客户区里的矩形（像素），供几何测试断言「不翻转」。
int smwin_frame(uintptr_t hwnd, int *x, int *y, int *w, int *h);

// 画一帧到 dst 矩形（已由 Go 侧算好 letterbox），dst 之外填黑。
int smwin_draw(uintptr_t hwnd, const uint8_t *bgra, int w, int h, int stride, int dx, int dy, int dw, int dh);

// 同上，但画到给定的 HDC（WM_PAINT 的 BeginPaint DC）；cw/ch 是客户区尺寸（填黑边用）。
int smwin_draw_hdc(uintptr_t hdc, const uint8_t *bgra, int w, int h, int stride, int cw, int ch, int dx, int dy, int dw, int dh);

// 按窗口类名找顶层窗口；找不到返回 NULL。
uintptr_t smwin_find(const wchar_t *cls);

// 窗口句柄是否仍然有效（测试断言销毁顺序用）。
int smwin_is_window(uintptr_t hwnd);

// 截取客户区为 top-down BGRA；成功返回 1，调用方用 smwin_free 释放。
int smwin_capture(uintptr_t hwnd, uint8_t **out, int *w, int *h);
void smwin_free(void *p);

// 单调时钟（秒）。
double smwin_now(void);

// 由 C 侧 WndProc 调用的 Go 回调。
int smwin_on_paint(uintptr_t hwnd, uintptr_t hdc);

#endif
