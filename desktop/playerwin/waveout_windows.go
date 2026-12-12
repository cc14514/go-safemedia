//go:build windows && cgo

package playerwin

/*
#cgo LDFLAGS: -lwinmm
#include <stdlib.h>
#include "waveout.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"sync"
	"unicode/utf16"
	"unsafe"
)

// waveOutDev 是 audioOut 的真实实现（waveOut + CALLBACK_NULL + WHDR_DONE 轮询）。
type waveOutDev struct {
	mu    sync.Mutex
	h     unsafe.Pointer
	bytes int
}

// waveOutDeviceCount 报告系统里的 waveOut 设备数（测试用来决定是否跳过）。
func waveOutDeviceCount() int { return int(C.smwo_devices()) }

// openWaveOut 打开默认输出设备（48 kHz / 2ch / S16LE）。失败给中文原因（设备不可用
// 时播放器降级为静音 + QPC 主时钟，不中断视频，AC5.2 / T5.6）。
func openWaveOut(buffers, bytesPerBuffer int) (*waveOutDev, error) {
	var h unsafe.Pointer
	var cerr *C.wchar_t
	rc := C.smwo_open(C.int(buffers), C.int(bytesPerBuffer), &h, &cerr)
	if rc != 0 {
		msg := "音频设备不可用"
		if cerr != nil {
			msg = utf16z(unsafe.Pointer(cerr))
		}
		return nil, fmt.Errorf("%s（错误码 %d）", msg, int(rc))
	}
	return &waveOutDev{h: h, bytes: bytesPerBuffer}, nil
}

func utf16z(p unsafe.Pointer) string {
	var u []uint16
	for i := uintptr(0); ; i++ {
		c := *(*uint16)(unsafe.Pointer(uintptr(p) + i*2))
		if c == 0 {
			break
		}
		u = append(u, c)
		if len(u) > 4096 {
			break
		}
	}
	return string(utf16.Decode(u))
}

func (d *waveOutDev) bufferBytes() int { return d.bytes }

func (d *waveOutDev) free() int { return d.poll() }

func (d *waveOutDev) poll() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.h == nil {
		return 0
	}
	return int(C.smwo_poll(d.h))
}

func (d *waveOutDev) write(buf []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.h == nil {
		return errors.New("音频设备已关闭")
	}
	var raw *C.uchar
	var idx C.int
	if C.smwo_acquire(d.h, &raw, &idx) == 0 {
		return errors.New("音频缓冲已满")
	}
	dst := unsafe.Slice((*byte)(unsafe.Pointer(raw)), d.bytes)
	copy(dst, buf)
	if rc := C.smwo_submit(d.h, idx, C.int(d.bytes)); rc != 0 {
		return fmt.Errorf("音频写入失败（错误码 %d）", int(rc))
	}
	return nil
}

func (d *waveOutDev) position() float64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.h == nil {
		return 0
	}
	var bytes C.uint64_t
	if rc := C.smwo_position(d.h, &bytes); rc != 0 {
		return 0
	}
	return float64(bytes) / float64(AudioBytesPerSec)
}

func (d *waveOutDev) pause() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.h == nil {
		return nil
	}
	if rc := C.smwo_pause(d.h); rc != 0 {
		return fmt.Errorf("音频暂停失败（错误码 %d）", int(rc))
	}
	return nil
}

func (d *waveOutDev) resume() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.h == nil {
		return nil
	}
	if rc := C.smwo_restart(d.h); rc != 0 {
		return fmt.Errorf("音频恢复失败（错误码 %d）", int(rc))
	}
	return nil
}

func (d *waveOutDev) reset() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.h == nil {
		return nil
	}
	if rc := C.smwo_reset(d.h); rc != 0 {
		return fmt.Errorf("音频复位失败（错误码 %d）", int(rc))
	}
	return nil
}

func (d *waveOutDev) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.h == nil {
		return
	}
	C.smwo_close(d.h)
	d.h = nil
}
