//go:build windows && cgo

// Command winsoak 是 Windows 原生播放面的音频主时钟实跑夹具（004 / M5 证据）。
// 它在一个屏幕外的宿主窗口里用真实 waveOut 连续播放样本，按周期 seek 回 0
// 直到累计播放时长达到 -seconds（默认 600 s），逐秒记录帧数与位置，最后输出
// 「媒体时间 vs 墙钟」的漂移统计。日志写在 -log（默认 %TEMP%/safemedia-soak）。
//
// 用法（先确保 .sdk/ffmpeg-win/bin 在 PATH 且 CGO 可用）：
//
//	go run ./tools/winsoak -file desktop/media/testdata/avi.avi
package main

/*
#cgo LDFLAGS: -luser32
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <stdint.h>

// soak_host 造一个屏幕外、可见的顶层宿主窗口：可见是为了让 GDI 真的出帧
// （隐藏窗口的 DC 绘制不计入展示），坐标放到 -32000 保证不打扰用户。
static uintptr_t soak_host(void) {
	HWND h = CreateWindowExW(WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE, L"STATIC", L"",
		WS_POPUP | WS_VISIBLE, -32000, -32000, 640, 360, NULL, NULL,
		GetModuleHandleW(NULL), NULL);
	if (!h) return 0;
	SetWindowPos(h, HWND_BOTTOM, -32000, -32000, 640, 360, SWP_NOACTIVATE | SWP_SHOWWINDOW);
	return (uintptr_t)h;
}

static void soak_destroy(uintptr_t hwnd) {
	if (hwnd) DestroyWindow((HWND)hwnd);
}
*/
import "C"

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cc14514/go-safemedia/desktop/playerwin"
)

func main() {
	file := flag.String("file", filepath.Join("desktop", "media", "testdata", "avi.avi"), "要播放的样本")
	seconds := flag.Float64("seconds", 600, "累计播放时长（秒）")
	volume := flag.Float64("volume", 0, "软件音量 0..1（0 = 静音跑时钟）")
	logPath := flag.String("log", filepath.Join(os.TempDir(), "safemedia-soak", "soak.log"), "日志文件")
	flag.Parse()

	if err := run(*file, *seconds, *volume, *logPath); err != nil {
		fmt.Fprintln(os.Stderr, "失败："+err.Error())
		os.Exit(1)
	}
}

func run(file string, seconds, volume float64, logPath string) error {
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return err
	}
	logFile, err := os.Create(logPath)
	if err != nil {
		return err
	}
	defer logFile.Close()
	logf := func(format string, args ...any) {
		line := time.Now().Format("15:04:05.000") + " " + fmt.Sprintf(format, args...)
		fmt.Fprintln(logFile, line)
		fmt.Println(line)
		_ = logFile.Sync()
	}
	logf("开始：样本 %s", file)

	fh, err := os.Open(file)
	if err != nil {
		return fmt.Errorf("打开样本：%w", err)
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil {
		return err
	}

	host := uintptr(C.soak_host())
	if host == 0 {
		return fmt.Errorf("创建宿主窗口失败")
	}
	defer C.soak_destroy(C.uintptr_t(host))

	p, err := playerwin.New(host)
	if err != nil {
		return fmt.Errorf("创建播放面：%w", err)
	}
	logf("播放面已创建（宿主窗口 0x%x）", host)
	defer p.Close()
	p.SetFrame(0, 0, 640, 360, 360)
	p.SetVolume(volume)

	info, err := p.Open(fh, st.Size())
	if err != nil {
		return fmt.Errorf("打开媒体：%w", err)
	}
	logf("样本 %s：时长 %.2f s，音轨=%v（%s），可跳=%v", filepath.Base(file), info.Duration, info.HasAudio, info.AudioCodec, p.Seekable())
	if msg := p.Err(); msg != "" {
		logf("注意：%s", msg)
	}
	if info.Duration <= 0 {
		return fmt.Errorf("样本没有可用时长")
	}

	p.Play()
	// 等音频时钟真正走起来再开始计时（设备打开 + 首批缓冲填充需要几十毫秒）。
	deadline := time.Now().Add(3 * time.Second)
	for p.Position() <= 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if p.Position() <= 0 {
		return fmt.Errorf("播放没有开始：%s", p.State())
	}

	var (
		totalMedia  float64
		totalWall   float64
		maxCycleErr float64
		cycles      int
		baseShown   int64
		baseDropped int64
	)
	baseShown, baseDropped, _ = p.Stats()
	startWall := time.Now()

	for totalMedia < seconds {
		// seek 后首批缓冲要几十毫秒才真正出声；先等音频时钟走起来再计量，
		// 否则每周期的启动延迟会被算成「媒体比墙钟慢」。
		warmDeadline := time.Now().Add(2 * time.Second)
		for p.Position() < 0.3 && time.Now().Before(warmDeadline) {
			time.Sleep(10 * time.Millisecond)
		}
		cycleStartWall := time.Now()
		cycleStartPos := p.Position()
		cycle := cycles + 1
		lastShown, lastDropped, _ := p.Stats()
		lastSample := cycleStartWall
		for {
			state := p.State()
			pos := p.Position()
			if state == "ended" || state == "error" || pos >= info.Duration-0.25 {
				break
			}
			if time.Since(lastSample) >= time.Second {
				shown, dropped, _ := p.Stats()
				logf("  周期 %d：位置 %.2f s，本秒展示 %d 帧、丢 %d 帧，状态 %s", cycle, pos, shown-lastShown, dropped-lastDropped, state)
				lastShown, lastDropped = shown, dropped
				lastSample = time.Now()
			}
			time.Sleep(20 * time.Millisecond)
		}
		cycleEndPos := p.Position()
		cycleWall := time.Since(cycleStartWall).Seconds()
		if p.State() == "error" {
			return fmt.Errorf("播放出错：%s", p.Err())
		}
		mediaAdv := cycleEndPos - cycleStartPos
		if mediaAdv < 0 {
			mediaAdv = 0
		}
		drift := mediaAdv - cycleWall
		if abs(drift) > maxCycleErr {
			maxCycleErr = abs(drift)
		}
		totalMedia += mediaAdv
		totalWall += cycleWall
		cycles++
		shown, dropped, _ := p.Stats()
		logf("周期 %d 完成：媒体 %.2f s / 墙钟 %.3f s（偏差 %+.3f s），累计 %.1f s，帧 +%d 丢 +%d", cycle, mediaAdv, cycleWall, drift, totalMedia, shown-lastShown, dropped-lastDropped)
		if totalMedia >= seconds {
			break
		}
		if err := p.Seek(0); err != nil {
			return fmt.Errorf("第 %d 周期 seek 回 0 失败：%w", cycle, err)
		}
		p.Play()
		time.Sleep(120 * time.Millisecond) // 让 seek 后的重锚稳定再计时
	}

	// 只累计「真正在播」的窗口，不把 seek 与预热的时间算进偏差；整段耗时另记。
	wall := totalWall
	elapsed := time.Since(startWall).Seconds()
	shown, dropped, pos := p.Stats()
	logf("汇总：%d 个周期，累计媒体 %.2f s，播放心跳 %.2f s，累计偏差 %+.3f s，单周期最大偏差 %.3f s（整段耗时 %.1f s）", cycles, totalMedia, wall, totalMedia-wall, maxCycleErr, elapsed)
	logf("帧统计：展示 %d、丢 %d（起点 %d/%d），结束位置 %.2f s，状态 %s", shown-baseShown, dropped-baseDropped, baseShown, baseDropped, pos, p.State())
	if msg := p.Err(); msg != "" {
		logf("结束前错误：%s", msg)
	}
	if abs(totalMedia-wall) > 2.0 {
		return fmt.Errorf("累计偏差 %.2f s 超过 2 s，时钟或设备有问题", totalMedia-wall)
	}
	if strings.Contains(strings.ToLower(p.State()), "error") {
		return fmt.Errorf("结束时状态 %s：%s", p.State(), p.Err())
	}
	logf("通过：音频主时钟在 %.0f s 实播里与墙钟保持同步", totalMedia)
	return nil
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
