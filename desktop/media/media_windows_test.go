//go:build windows && cgo

package media

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unicode"
)

// T2.2 1080p 基线：仓库不带 7 MB 级样本，用 SAFEMEDIA_MEDIA_1080P_DIR 指向
// 本地样本目录（%TEMP%\sm-spike 那种）。断言能解出足够帧、首帧尺寸正确、
// 像素不全黑，并把帧数/耗时/尺寸打进测试日志（报告引用这段输出）。
func TestDecode1080pSamples(t *testing.T) {
	dir := os.Getenv("SAFEMEDIA_MEDIA_1080P_DIR")
	if dir == "" {
		t.Skip("未设置 SAFEMEDIA_MEDIA_1080P_DIR，跳过 1080p 样本")
	}
	cases := []struct {
		file  string
		codec string
	}{
		{"h264_1080p.mkv", "h264"},
		{"Big_Buck_Bunny_1080_10s_1MB.mp4", "hevc"},
		{"mpeg4_1080p.avi", "mpeg4"},
	}
	for _, c := range cases {
		c := c
		t.Run(c.file, func(t *testing.T) {
			path := filepath.Join(dir, c.file)
			f, err := os.Open(path)
			if err != nil {
				t.Skipf("缺少样本 %s", path)
			}
			defer f.Close()
			st, err := f.Stat()
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			d, err := Open(f, st.Size())
			if err != nil {
				t.Fatalf("打开 %s：%v", c.file, err)
			}
			defer d.Close()
			info := d.Info()
			if info.Width != 1920 || info.Height != 1080 {
				t.Fatalf("尺寸 = %dx%d，期望 1920x1080", info.Width, info.Height)
			}
			if info.VideoCodec != c.codec {
				t.Fatalf("编码 = %q，期望 %q", info.VideoCodec, c.codec)
			}
			frames := 0
			firstW, firstH := 0, 0
			lastPTS := -1.0
			for {
				p, err := d.Next()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					t.Fatalf("解码失败：%v", err)
				}
				if p.Video == nil {
					continue
				}
				if frames == 0 {
					firstW, firstH = p.Video.W, p.Video.H
					if !hasColorVariance(p.Video.Data, p.Video.Stride) {
						t.Fatalf("首帧没有颜色方差（疑似空白）")
					}
				}
				if p.Video.PTS < lastPTS {
					t.Fatalf("PTS 倒退：%v → %v", lastPTS, p.Video.PTS)
				}
				lastPTS = p.Video.PTS
				frames++
			}
			elapsed := time.Since(start)
			if frames < 100 {
				t.Fatalf("只解出 %d 帧", frames)
			}
			t.Logf("%s: %d 帧，首帧 %dx%d，耗时 %v（%.0f fps）", c.file, frames, firstW, firstH, elapsed, float64(frames)/elapsed.Seconds())
		})
	}
}

func hasColorVariance(b []byte, stride int) bool {
	if len(b) == 0 || stride <= 0 {
		return false
	}
	first := b[0]
	diff := 0
	for i := 0; i < len(b); i += stride*8 + 4 {
		if b[i] != first {
			diff++
		}
	}
	return diff >= 4
}

// T2.6 损坏的容器必须给中文原因（包一层 media: ...），不能 panic。
func TestTruncatedSampleReportsChineseError(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "mkv.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "half.mkv")
	if err := os.WriteFile(path, data[:4096], 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, _ := f.Stat()
	d, err := Open(f, st.Size())
	if err == nil {
		for i := 0; i < 200; i++ {
			_, nerr := d.Next()
			if nerr != nil {
				err = nerr
				break
			}
		}
		d.Close()
	}
	if err == nil {
		t.Fatal("半截容器居然完整解码成功")
	}
	// 截断在数据流中间时 ffmpeg 报 EOF（按「播完了」处理，可接受）；
	// 其它错误必须是包了中文原因的（media: …），绝不能是裸的英文系统错误。
	if !errors.Is(err, io.EOF) && !hasCJK(err.Error()) {
		t.Fatalf("错误里没有中文原因：%v", err)
	}
}

func hasCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}
