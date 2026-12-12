//go:build darwin

package player_test

// 真解码 + 真系统显示层的自动化验证（L1 里最硬的一条）。
//
// 断言的是「系统真的接受了帧」而不是「我们以为交了帧」：
//   - AVQueuedSampleBufferRenderingStatus == rendering（1）
//   - 播出时钟在走（clock > 0）
//   - 位置随时间推进，seek 后落到目标附近
//
// 窗口放在屏幕外，跑测试时不会闪窗。

import (
	"crypto/ecdsa"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cc14514/go-safemedia/desktop/player"
	"github.com/cc14514/go-safemedia/desktop/player/playertest"
	"github.com/cc14514/go-safemedia/internal/account"
	"github.com/cc14514/go-safemedia/internal/vault"
)

// TestMain 把整个测试固定在一个 OS 线程上，并只在那里创建/销毁窗口。
// AppKit 的对象必须始终从同一个线程访问；否则 -race 下会在窗口释放时炸掉。
func TestMain(m *testing.M) {
	runtime.LockOSThread()
	guiReady = playertest.Open(640, 360)
	code := m.Run()
	runtime.UnlockOSThread()
	os.Exit(code)
}

// guiReady 由 TestMain 决定：没有图形会话（例如纯 ssh）就跳过真播放测试。
var guiReady bool

func requireGUI(t *testing.T) {
	t.Helper()
	if !guiReady {
		t.Skip("没有可用的图形会话（无法创建窗口）")
	}
}

// stats 解析 sm_player_stats 的输出：「视频状态,音频状态,时钟秒,可否收帧,错误」。
func stats(t *testing.T, p *player.Player) (video int, clock float64, ready bool) {
	t.Helper()
	s := p.Stats()
	parts := strings.Split(s, ",")
	if len(parts) != 5 {
		t.Fatalf("状态格式异常：%q", s)
	}
	var err error
	if video, err = strconv.Atoi(parts[0]); err != nil {
		t.Fatalf("视频状态解析失败：%q", s)
	}
	if clock, err = strconv.ParseFloat(parts[2], 64); err != nil {
		t.Fatalf("时钟解析失败：%q", s)
	}
	ready = parts[3] == "1"
	return video, clock, ready
}

// pump 驱动主线程 run loop，直到条件成立或超时。
//
// 注意：runMode:beforeDate: 一有输入就立刻返回，并不会等满 ms；
// 所以这里以真实时间为准反复驱动，不能一次调用就当睡了 ms。
func pump(t *testing.T, ms int, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(time.Duration(ms) * time.Millisecond)
	for {
		playertest.Pump(5)
		if cond != nil && cond() {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func openSample(t *testing.T, name string) (*player.Player, *os.File, int64) {
	t.Helper()
	path := filepath.Join("..", "media", "testdata", name)
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("打不开样本 %s：%v", name, err)
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	p, err := player.New(0, 0, 640, 360)
	if err != nil {
		f.Close()
		t.Fatalf("创建播放视图失败：%v", err)
	}
	if _, err := p.Open(f, st.Size()); err != nil {
		p.Close()
		f.Close()
		t.Fatalf("%s 打开失败：%v", name, err)
	}
	return p, f, st.Size()
}

func TestRealPlaybackRendersEveryContainer(t *testing.T) {
	requireGUI(t)

	// mkv / avi / flv 是「浏览器都不解码」的三种内层编码，必须全部出画。
	for _, name := range []string{"mkv.mkv", "avi.avi", "flv.flv", "mkv_cues.mkv"} {
		name := name
		t.Run(name, func(t *testing.T) {
			p, f, _ := openSample(t, name)
			defer func() { p.Close(); f.Close() }()

			p.Play()
			// 等到「系统显示层真的在渲染」+ 位置推进，两个条件都要满足：
			// 不同容器的首帧延迟不同（flv 的音频先到，画面约晚 60ms 起）。
			var video int
			var clock float64
			ok := pump(t, 6000, func() bool {
				video, clock, _ = stats(t, p)
				return video == 1 && clock > 0.1 && p.Position() > 0.1
			})
			if !ok {
				t.Fatalf("未在 6s 内出画（video=%d clock=%.3f pos=%.3f stats=%s）",
					video, clock, p.Position(), p.Stats())
			}
			if p.State() != player.StatePlaying {
				t.Fatalf("状态应为 playing，实际 %q", p.State())
			}
		})
	}
}

func TestRealSeekBehavior(t *testing.T) {
	requireGUI(t)

	t.Run("有索引可跳转", func(t *testing.T) {
		p, f, _ := openSample(t, "mkv_cues.mkv")
		defer func() { p.Close(); f.Close() }()
		if !p.Seekable() {
			t.Fatal("带 Cues 的 mkv 应可跳转")
		}
		p.Play()
		pump(t, 2000, func() bool { return p.Position() > 0.2 })
		if err := p.Seek(1.5); err != nil {
			t.Fatalf("跳转失败：%v", err)
		}
		if !pump(t, 3000, func() bool { return p.Position() >= 1.4 }) {
			t.Fatalf("跳转后位置没到目标（position=%.3f）", p.Position())
		}
	})

	t.Run("无索引拒绝跳转且仍能继续播", func(t *testing.T) {
		p, f, _ := openSample(t, "mkv.mkv")
		defer func() { p.Close(); f.Close() }()
		if p.Seekable() {
			t.Fatal("无 Cues 的 mkv 不应声称可跳转")
		}
		p.Play()
		pump(t, 2000, func() bool { return p.Position() > 0.2 })
		err := p.Seek(1.0)
		if err == nil {
			t.Fatal("无索引的跳转应当报错")
		}
		if !pump(t, 2000, func() bool { return p.Position() > 0.3 }) {
			t.Fatalf("跳转被拒后应继续顺序播放（position=%.3f）", p.Position())
		}
	})
}

func TestRealCloseStopsDecoding(t *testing.T) {
	requireGUI(t)

	p, f, _ := openSample(t, "mkv.mkv")
	defer f.Close()
	p.Play()
	pump(t, 3000, func() bool { return p.Position() > 0.2 })
	p.Close()
	if got := p.Stats(); got != "closed" {
		t.Fatalf("关闭后状态应为 closed，实际 %q", got)
	}
	// 关闭后再操作不应 panic。
	p.Pause()
	p.SetVolume(0.5)
	p.Seek(2)
}

// T12.9：整条链 —— 真密档 → vault 解密流 → ffmpeg 解码 → 系统显示层。
// 这是「明文不落盘、不经环回」的关键证据：播放器拿到的是 ReaderAt，
// 磁盘上除了 .svid 没有第二个文件。
func TestRealPlaybackFromSealedVault(t *testing.T) {
	requireGUI(t)
	acct, err := account.Generate(12)
	if err != nil {
		t.Fatal(err)
	}
	src := "../media/testdata/mkv.mkv"
	dir := t.TempDir()
	dst := filepath.Join(dir, "movie.mkv.svid")
	if _, err := vault.SealFile(src, dst, acct.PrivateKey().Public().(*ecdsa.PublicKey)); err != nil {
		t.Fatal(err)
	}
	vr, err := vault.Open(dst, acct.PrivateKey())
	if err != nil {
		t.Fatal(err)
	}
	defer vr.Close()

	p, err := player.New(0, 0, 640, 360)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Open(vr, vr.Size()); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Play()
	ok := pump(t, 6000, func() bool {
		video, clock, _ := stats(t, p)
		return video == 1 && clock > 0.1
	})
	if !ok {
		t.Fatalf("从密档播放未出画：state=%s stats=%s", p.State(), p.Stats())
	}

	// 目录里只应该有密档本身 —— 没有任何明文临时文件。
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 1 || ents[0].Name() != "movie.mkv.svid" {
		names := make([]string, 0, len(ents))
		for _, e := range ents {
			names = append(names, e.Name())
		}
		t.Fatalf("目录里出现了额外文件（明文落盘？）：%v", names)
	}
}
