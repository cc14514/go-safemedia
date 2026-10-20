// C 侧胶水：把 Go 的 io.ReaderAt 接到 ffmpeg 的自定义 AVIO 上，
// 并把 cgo 不便直接使用的宏/内联函数包成真实函数。
//
// 密档的明文**只经内存**（vault.Reader → 这两个回调），不落盘、不过环回。
#ifndef SM_MEDIA_H
#define SM_MEDIA_H

#include <libavformat/avio.h>
#include <libavutil/error.h>
#include <libavutil/mem.h>

// sm_avio_new 创建一个读回调指向 Go 的 AVIOContext。
// opaque 是 Go 侧交给 C 的不透明句柄（这里是一个 int64 注册号）。
AVIOContext *sm_avio_new(void *opaque, int *err);

// sm_avio_release 释放 AVIO 及其缓冲区（不走 avformat_close_input 时用）。
void sm_avio_release(AVIOContext *pb);

// 以下把 ffmpeg 的宏包成函数，避免 cgo 处理 AVERROR_* 宏时的坑。
int sm_averror_eof(void);
int sm_averror_io(void);
int sm_is_eof(int ret);
int sm_is_eagain(int ret);

// sm_strerror 把 ffmpeg 错误码写成可读文案。
void sm_strerror(int code, char *buf, int n);

// sm_handle 把 Go 侧的整数句柄包成不透明指针（避免在 Go 里做 uintptr→Pointer 转换）。
void *sm_handle(int64_t h);

#endif