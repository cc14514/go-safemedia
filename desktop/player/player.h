#ifndef SM_PLAYER_H
#define SM_PLAYER_H

#include <stdint.h>

// 一次播放会话的句柄（0 表示无效）。
typedef int64_t SMPlayerHandle;

// 生命周期
SMPlayerHandle sm_player_new(double x, double y, double w, double h);
int sm_player_attach(SMPlayerHandle h);
void sm_player_set_frame(SMPlayerHandle h, double x, double y, double w, double d);
void sm_player_set_hidden(SMPlayerHandle h, int hidden);
void sm_player_close(SMPlayerHandle h);

// 出帧 / 出声音（返回 0 表示当前不接受更多数据，调用方稍后重试）
int sm_player_enqueue_video(SMPlayerHandle h, const uint8_t *bgra, int w, int hh,
                            int stride, double pts, double dur);
int sm_player_enqueue_audio(SMPlayerHandle h, const uint8_t *pcm, int frames, double pts);

// 时钟与状态
void sm_player_start_clock(SMPlayerHandle h, double atSeconds);
void sm_player_pause_clock(SMPlayerHandle h);
// 把播出时钟挪到指定秒数（保持当前速率）：跳转后必须调用，
// 否则时钟还停在旧位置，进度条会显示错误的时间。
void sm_player_set_clock(SMPlayerHandle h, double atSeconds);
double sm_player_position(SMPlayerHandle h);
void sm_player_flush(SMPlayerHandle h);
void sm_player_set_volume(SMPlayerHandle h, double v);
int sm_player_video_failed(SMPlayerHandle h);

// sm_player_stats 输出机器可读的状态：「视频状态,音频状态,时钟秒,是否可继续收帧,丢帧数」。
// 供自动化验证「帧真的被系统接受、时钟真的在走」。
void sm_player_stats(SMPlayerHandle h, char *buf, int n);

#endif