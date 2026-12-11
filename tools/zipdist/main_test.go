package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 发行包里的中文名必须带 bit 11，且包内保留顶层目录、分隔符固定为 `/`。
func TestZipDirKeepsParentAndSetsUTF8(t *testing.T) {
	root := t.TempDir()
	pkg := filepath.Join(root, "safemedia_1.0.0_windows_amd64")
	if err := os.MkdirAll(filepath.Join(pkg, "许可"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "说明.txt"), []byte("说明"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "许可", "a.txt"), []byte("lic"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "pkg.zip")
	if err := zipDir(pkg, out); err != nil {
		t.Fatal(err)
	}

	r, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	want := map[string]string{
		"safemedia_1.0.0_windows_amd64/说明.txt":   "说明",
		"safemedia_1.0.0_windows_amd64/许可/a.txt": "lic",
		"safemedia_1.0.0_windows_amd64/许可/":      "",
		"safemedia_1.0.0_windows_amd64/":         "",
	}
	seen := map[string]bool{}
	for _, f := range r.File {
		seen[f.Name] = true
		if strings.Contains(f.Name, `\`) {
			t.Errorf("条目使用了反斜杠：%q", f.Name)
		}
		if f.Name != "safemedia_1.0.0_windows_amd64/" && f.Flags&0x800 == 0 {
			t.Errorf("条目未置 UTF-8 标志：%q flags=%#x", f.Name, f.Flags)
		}
		body, ok := want[f.Name]
		if !ok {
			t.Errorf("意外的条目：%q", f.Name)
			continue
		}
		if f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != body {
			t.Errorf("%s 内容 = %q，期望 %q", f.Name, b, body)
		}
	}
	for name := range want {
		if !seen[name] {
			t.Errorf("缺少条目：%q", name)
		}
	}
}
