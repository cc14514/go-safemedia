#ifndef SM_PLAYERTEST_WINDOW_H
#define SM_PLAYERTEST_WINDOW_H

// 测试专用：准备一个 NSApplication + 屏幕外的窗口，让播放视图有地方挂。
// 屏幕外是为了跑测试时不闪窗。返回 1 表示成功。
int sm_test_window_open(double w, double h);

// 驱动主线程 run loop ms 毫秒（派发到主队列的任务需要它才会执行）。
void sm_test_pump(int ms);

// 关闭并释放测试窗口。
void sm_test_window_close(void);

#endif