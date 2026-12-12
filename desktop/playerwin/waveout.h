// waveOut 胶水（004 / M5）：48 kHz / 立体声 / S16LE，CALLBACK_NULL + WHDR_DONE 轮询。
// 缓冲全部由 C 侧分配：cgo 不允许把 Go 内存交给驱动在返回后继续持有。
#ifndef SM_PLAYERWIN_WAVEOUT_H
#define SM_PLAYERWIN_WAVEOUT_H

#include <stdint.h>

// 打开默认输出设备。buffers 个定长缓冲（bytes_per_buffer 字节）。
// 成功返回 0；失败返回 MMRESULT（非 0），*err 给中文原因（静态串，不需要释放）。
int smwo_open(int buffers, int bytes_per_buffer, void **out, const wchar_t **err);
void smwo_close(void *h);

// 取一块空闲缓冲；没有空闲时返回 0。拿到后调用方填满再 smwo_submit。
int smwo_acquire(void *h, unsigned char **buf, int *index);
// 提交一块已填好的缓冲；bytes 必须等于打开时的 bytes_per_buffer。
int smwo_submit(void *h, int index, int bytes);

// 回收所有已播放完的缓冲，返回当前空闲缓冲数。
int smwo_poll(void *h);

// 自 open/reset 起已播放的字节数（64 位，内部处理 32 位回绕）。
int smwo_position(void *h, uint64_t *bytes);

int smwo_pause(void *h);
int smwo_restart(void *h);
// 清空队列并让位置归零（seek/切档用）。
int smwo_reset(void *h);

// 系统里的 waveOut 设备数（0 表示没有可用的声音设备）。
int smwo_devices(void);

#endif
