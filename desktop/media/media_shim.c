#include "media.h"

#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>

// 这两个函数由 Go 侧 //export 提供（见 media.go）。
extern int sm_read(void *opaque, uint8_t *buf, int size);
extern int64_t sm_seek(void *opaque, int64_t off, int whence);

AVIOContext *sm_avio_new(void *opaque, int *err) {
	const int bufsize = 1 << 16;
	unsigned char *buf = av_malloc(bufsize);
	if (!buf) {
		*err = AVERROR(ENOMEM);
		return NULL;
	}
	AVIOContext *pb = avio_alloc_context(buf, bufsize, 0, opaque, sm_read, NULL, sm_seek);
	if (!pb) {
		av_free(buf);
		*err = AVERROR(ENOMEM);
		return NULL;
	}
	*err = 0;
	return pb;
}

void sm_avio_release(AVIOContext *pb) {
	if (!pb) return;
	av_freep(&pb->buffer);
	avio_context_free(&pb);
}

int sm_averror_eof(void) { return AVERROR_EOF; }
int sm_averror_io(void) { return AVERROR(EIO); }
int sm_is_eof(int ret) { return ret == AVERROR_EOF; }
int sm_is_eagain(int ret) { return ret == AVERROR(EAGAIN); }

void *sm_handle(int64_t h) { return (void *)(intptr_t)h; }

void sm_strerror(int code, char *buf, int n) {
	if (n <= 0) return;
	if (av_strerror(code, buf, (size_t)n) < 0) {
		snprintf(buf, (size_t)n, "错误码 %d", code);
	}
}