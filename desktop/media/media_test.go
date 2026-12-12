//go:build (darwin || windows) && cgo

package media

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// 三个「浏览器都不解码」的真实样本（来源与派生说明见 testdata/README.md）：
//
//	mkv.mkv — matroska + MPEG-4 ASP + AAC 6ch，1280x720
//	avi.avi — avi + MPEG-4 Part 2（packed B-frames）+ mp3，512x384
//	flv.flv — flv + Sorenson H.263 + mp3，320x240
func openSample(t *testing.T, name string) *Decoder {
	t.Helper()
	path := filepath.Join("testdata", name)
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("打开样本 %s：%v", name, err)
	}
	t.Cleanup(func() { f.Close() })
	st, err := f.Stat()
	if err != nil {
		t.Fatalf("取样本大小：%v", err)
	}
	d, err := Open(f, st.Size())
	if err != nil {
		t.Fatalf("解码器打开 %s：%v", name, err)
	}
	t.Cleanup(d.Close)
	return d
}

// T12.1 容器与编码识别：三种新容器都要认出来，且报出真实的内层编码。
func TestProbeLegacyContainers(t *testing.T) {
	cases := []struct {
		file     string
		codec    string // 视频编码（ffmpeg 命名）
		width    int
		height   int
		hasAudio bool
	}{
		{"mkv.mkv", "mpeg4", 1280, 720, true},
		{"avi.avi", "mpeg4", 512, 384, true},
		{"flv.flv", "flv1", 320, 240, true},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			d := openSample(t, c.file)
			info := d.Info()
			if !info.HasVideo {
				t.Fatalf("没有识别出视频轨：%+v", info)
			}
			if info.VideoCodec != c.codec {
				t.Errorf("视频编码 = %q，期望 %q", info.VideoCodec, c.codec)
			}
			if info.Width != c.width || info.Height != c.height {
				t.Errorf("尺寸 = %dx%d，期望 %dx%d", info.Width, info.Height, c.width, c.height)
			}
			if info.HasAudio != c.hasAudio {
				t.Errorf("音轨 = %v，期望 %v（编码 %q）", info.HasAudio, c.hasAudio, info.AudioCodec)
			}
			if info.Duration <= 0 {
				t.Errorf("时长 = %v，应为正数", info.Duration)
			}
		})
	}
}

// T12.2 真的解出画面：不是「容器认出来」就算过——必须是连续多帧有效 BGRA 像素。
func TestDecodeFramesFromLegacyContainers(t *testing.T) {
	for _, name := range []string{"mkv.mkv", "avi.avi", "flv.flv"} {
		t.Run(name, func(t *testing.T) {
			d := openSample(t, name)
			info := d.Info()

			var (
				frames   int
				lastPTS  = -1.0
				nonBlack int
				audio    int
			)
			want := info.Width * info.Height * 4
			for frames < 12 {
				p, err := d.Next()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					t.Fatalf("解码失败：%v", err)
				}
				if p.Video != nil {
					f := p.Video
					if len(f.Data) != want {
						t.Fatalf("帧数据 = %d 字节，期望 %d（%dx%d BGRA）", len(f.Data), want, f.W, f.H)
					}
					if f.Stride != f.W*4 {
						t.Errorf("Stride = %d，期望 %d", f.Stride, f.W*4)
					}
					if f.PTS < lastPTS {
						t.Errorf("时间戳倒退：%v → %v", lastPTS, f.PTS)
					}
					lastPTS = f.PTS
					// 不能是整帧同色（那说明 sws 没真正干活）。
					first := f.Data[0]
					diff := 0
					for i := 0; i < len(f.Data); i += 4096 {
						if f.Data[i] != first {
							diff++
						}
					}
					if diff < 4 {
						t.Errorf("第 %d 帧几乎没有像素差异（采样差 %d 处）——疑似空白画面", frames, diff)
					}
					nonBlack++
					frames++
				}
				if p.Audio != nil && audio < 4 {
					if len(p.Audio.Data) != p.Audio.Frames*OutBytesPerFr {
						t.Fatalf("音频块 = %d 字节，期望 %d", len(p.Audio.Data), p.Audio.Frames*OutBytesPerFr)
					}
					audio++
				}
			}
			if frames < 5 {
				t.Fatalf("只解出 %d 帧视频，太少", frames)
			}
			if audio == 0 {
				t.Errorf("没有解出任何音频块")
			}
			if nonBlack != frames {
				t.Errorf("有效帧 %d / %d", nonBlack, frames)
			}
		})
	}
}

// T12.3 跳转：跳到中段后解出的帧必须落在目标附近（关键帧对齐允许略微提前）。
// 用 avi 做「能跳」的正例（它有 idx1 索引）。
func TestSeekLegacyContainer(t *testing.T) {
	d := openSample(t, "avi.avi")
	info := d.Info()
	target := info.Duration / 2

	if err := d.Seek(target); err != nil {
		t.Fatalf("跳转失败：%v", err)
	}
	for i := 0; i < 40; i++ {
		p, err := d.Next()
		if err != nil {
			t.Fatalf("跳转后解码失败：%v", err)
		}
		if p.Video == nil {
			continue
		}
		if p.Video.PTS < target-6 || p.Video.PTS > target+2 {
			t.Errorf("跳转到 %.2fs 后首帧 PTS = %.2fs，偏离过大", target, p.Video.PTS)
		}
		return
	}
	t.Fatal("跳转后没有解出视频帧")
}

// T12.4 没有索引的 mkv：必须明确报告 ErrNoIndex（UI 要据此禁用进度条），
// 而不是静默「跳到 0」或假装成功。
func TestSeekWithoutIndexReportsErrNoIndex(t *testing.T) {
	d := openSample(t, "mkv.mkv")
	if d.Info().Duration <= 0 {
		t.Skip("样本时长未知，无法判断")
	}
	err := d.Seek(d.Info().Duration / 2)
	if err == nil {
		t.Skip("这个样本居然可以跳转（可能带 Cues），本用例只针对无索引文件")
	}
	if !errors.Is(err, ErrNoIndex) {
		t.Fatalf("错误应为 ErrNoIndex，实际 %v", err)
	}
}

// T12.4b 带 Cues 的 mkv 必须能跳：这是最常见的情形（mkvmerge/ffmpeg 默认就写索引）。
// 与 T12.4 一起把「有索引/没索引」两条路都钉住。
func TestSeekMKVWithIndex(t *testing.T) {
	d := openSample(t, "mkv_cues.mkv")
	if !d.ProbeSeekable() {
		t.Fatalf("带 Cues 的 mkv 应当可跳转")
	}
	target := d.Info().Duration / 2
	if err := d.Seek(target); err != nil {
		t.Fatalf("跳转失败：%v", err)
	}
	for i := 0; i < 40; i++ {
		p, err := d.Next()
		if err != nil {
			t.Fatalf("跳转后解码失败：%v", err)
		}
		if p.Video == nil {
			continue
		}
		if p.Video.PTS < target-6 || p.Video.PTS > target+2 {
			t.Errorf("跳转到 %.2fs 后首帧 PTS = %.2fs，偏离过大", target, p.Video.PTS)
		}
		return
	}
	t.Fatal("跳转后没有解出视频帧")
}

// T12.4c ProbeSeekable：打开后就能回答「能不能拖」，UI 不必等用户拖了才报错。
func TestProbeSeekable(t *testing.T) {
	cases := []struct {
		file string
		want bool
	}{
		{"mkv_cues.mkv", true},
		{"avi.avi", true},
		{"mkv.mkv", false}, // 没有 Cues
		// flv 没有全局索引：av_seek_frame 不报错，但下一帧还是从 0 开始。
		// 004 实测过「seek 成功却回到开头」，探测必须认出来，否则页面会给出
		// 一个拖了没反应的进度条。
		{"flv.flv", false},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			d := openSample(t, c.file)
			if got := d.ProbeSeekable(); got != c.want {
				t.Fatalf("ProbeSeekable() = %v，期望 %v", got, c.want)
			}
			// 探测后必须回到开头，否则一打开就从中段开始播。
			p, err := d.Next()
			if err != nil {
				t.Fatalf("探测后解码失败：%v", err)
			}
			for i := 0; p.Video == nil && i < 40; i++ {
				p, err = d.Next()
				if err != nil {
					t.Fatalf("探测后解码失败：%v", err)
				}
			}
			if p.Video != nil && p.Video.PTS > 1.0 {
				t.Fatalf("探测后首帧 PTS = %.2fs，应当从头开始", p.Video.PTS)
			}
		})
	}
}

// T12.5 坏输入：不认识的数据要给出可判定的错误，不能 panic、不能卡死。
func TestOpenRejectsGarbage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "junk.bin")
	if err := os.WriteFile(path, []byte("这不是视频，只是一段文本用来骗解封装器"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, _ := f.Stat()
	if _, err := Open(f, st.Size()); err == nil {
		t.Fatal("垃圾数据竟然打开成功了")
	} else if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("错误应为 ErrUnsupported，实际 %v", err)
	}
}

// 读取器报错时必须是错误，不能崩。
type failingReader struct{}

func (failingReader) ReadAt(p []byte, off int64) (int, error) {
	return 0, errors.New("模拟读取失败")
}

func TestReadErrorSurfaces(t *testing.T) {
	d, err := Open(failingReader{}, 1<<20)
	if err == nil {
		// 打开阶段就失败也算合格；否则要保证 Next 报错而不是 panic。
		_, err = d.Next()
		d.Close()
	}
	if err == nil {
		t.Fatal("读取失败没有被报告")
	}
}

// T12.6 跳转失败后必须还能顺序播放：ffmpeg 的 matroska demuxer 失败后会留下
// 半坏状态（后续 av_read_frame 直接 EOF），所以 Seek 失败路径必须重建解封装器。
func TestFailedSeekKeepsPlayable(t *testing.T) {
	d := openSample(t, "mkv.mkv") // 没有 Cues
	if d.Info().Duration <= 0 {
		t.Skip("样本时长未知")
	}
	if err := d.Seek(d.Info().Duration / 2); err == nil {
		t.Skip("这个样本能跳转，用例不适用")
	} else if !errors.Is(err, ErrNoIndex) {
		t.Fatalf("错误应为 ErrNoIndex，实际 %v", err)
	}
	// 关键：跳转失败之后仍要能解出画面（而不是 EOF）。
	for i := 0; i < 40; i++ {
		p, err := d.Next()
		if err != nil {
			t.Fatalf("跳转失败后无法继续顺序播放：%v", err)
		}
		if p.Video != nil {
			return
		}
	}
	t.Fatal("跳转失败后没有解出任何视频帧")
}
