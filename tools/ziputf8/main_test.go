package main

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// 用 archive/zip 造一个「文件名是 UTF-8 但没置 bit 11」的包，验证 fix 会补上。
func TestFixSetsUTF8FlagOnNonASCII(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range []string{"说明.txt", "许可/LICENSE-ffmpeg-LGPL-2.1.txt", "safemedia"} {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, "内容"); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	cleared := clearUTF8Flag(t, raw)

	n, err := fix(cleared)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("应只给 2 个非 ASCII 名字置位，实际 %d", n)
	}

	// 读回来必须还是完整可读的 zip，且两个中文名带 bit 11、ASCII 名字不带。
	zr, err := zip.NewReader(bytes.NewReader(cleared), int64(len(cleared)))
	if err != nil {
		t.Fatalf("改完不是合法 zip：%v", err)
	}
	got := map[string]bool{}
	for _, f := range zr.File {
		got[f.Name] = f.Flags&0x800 != 0
	}
	if !got["说明.txt"] || !got["许可/LICENSE-ffmpeg-LGPL-2.1.txt"] {
		t.Fatalf("非 ASCII 名字未置位：%v", got)
	}
	if got["safemedia"] {
		t.Fatalf("ASCII 名字不该置位：%v", got)
	}
}

// 已经是 UTF-8 的包不应被重复计数。
func TestFixIsIdempotent(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.CreateHeader(&zip.FileHeader{Name: "说明.txt", Method: zip.Deflate})
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(w, "x")
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	if _, err := fix(raw); err != nil {
		t.Fatal(err)
	}
	n, err := fix(raw)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("第二次应无改动，实际改了 %d 个", n)
	}
}

func TestFixFileRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: "说 明.txt"})
	io.WriteString(w, "y")
	zw.Close()

	p := filepath.Join(t.TempDir(), "a.zip")
	if err := os.WriteFile(p, clearUTF8Flag(t, buf.Bytes()), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := fixFile(p); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) != 1 || zr.File[0].Flags&0x800 == 0 {
		t.Fatalf("落盘后未生效：%+v", zr.File)
	}
}

func TestFixRejectsNonZip(t *testing.T) {
	if _, err := fix([]byte("not a zip at all, really not")); err == nil {
		t.Fatal("非 zip 应报错而不是静默通过")
	}
}

// clearUTF8Flag 把 archive/zip 自动置的 bit 11 清掉，模拟 ditto 的产物。
func clearUTF8Flag(t *testing.T, raw []byte) []byte {
	t.Helper()
	b := append([]byte(nil), raw...)
	// 逐个本地头与中央目录记录清位：只改 flag 字段，不动长度。
	for i := 0; i+6 < len(b); i++ {
		switch {
		case bytes.Equal(b[i:i+4], []byte{'P', 'K', 3, 4}):
			b[i+6] &^= 0x08
			b[i+7] &^= 0x08
		case bytes.Equal(b[i:i+4], []byte{'P', 'K', 1, 2}):
			b[i+8] &^= 0x08
			b[i+9] &^= 0x08
		}
	}
	return b
}
