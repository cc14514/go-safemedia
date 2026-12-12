package e2e

import (
	"archive/zip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// 发行 zip 里的中文文件名必须带「UTF-8」标志位（general purpose bit 11）。
//
// 起因：`ditto -c -k` 会把 UTF-8 字节原样写进文件名却不置位，macOS 的归档实用工具
// 照样能显示中文，但 `unzip` 会按 CP437 解 → 用户看到 `许?/`、`说??.txt`。
// 现在 `make dist` 末尾用 tools/ziputf8 补位；这里钉住产物，防止配方被改回去。
func TestDistZipHasUTF8Filenames(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	// 只检查 macOS 发行包；Windows 包有独立内容与平台断言（见下一条用例）。
	zips, err := filepath.Glob(filepath.Join(root, "dist", "safemedia_*_darwin-arm64.zip"))
	if err != nil || len(zips) == 0 {
		t.Skip("没有 macOS dist zip（先跑 make dist）")
	}
	sort.Strings(zips)
	path := zips[len(zips)-1]

	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("%s 不是合法 zip：%v", path, err)
	}
	defer zr.Close()

	var nonASCII int
	for _, f := range zr.File {
		ascii := true
		for _, r := range f.Name {
			if r > 127 {
				ascii = false
				break
			}
		}
		if ascii {
			continue
		}
		nonASCII++
		if f.Flags&0x800 == 0 {
			t.Errorf("%s：非 ASCII 文件名缺 UTF-8 标志位（unzip 会解成乱码）：%q", filepath.Base(path), f.Name)
		}
	}
	if nonASCII == 0 {
		t.Logf("%s 里没有中文文件名（说明.txt / 许可/ 不在？）", filepath.Base(path))
	}

	// 发行包必须同时含 CLI 与 .app，且附带 LGPL 材料。
	var hasCLI, hasApp, hasLicense bool
	for _, f := range zr.File {
		switch {
		case strings.HasSuffix(f.Name, "safemedia.app/Contents/MacOS/safemedia"):
			hasApp = true
		case strings.HasSuffix(f.Name, "/safemedia"):
			hasCLI = true
		case strings.Contains(f.Name, "LICENSE-ffmpeg-LGPL-2.1.txt"):
			hasLicense = true
		}
	}
	if !hasCLI || !hasApp || !hasLicense {
		t.Fatalf("发行包内容不全：CLI=%v app=%v LGPL=%v", hasCLI, hasApp, hasLicense)
	}
	if _, err := os.Stat(filepath.Join(root, "dist")); err != nil {
		t.Fatal(err)
	}

	record("US6 AC6.5 发行 zip 的中文文件名带 UTF-8 标志位（unzip 可正确解出）",
		"ditto 不置 bit 11", "已由 tools/ziputf8 置位", filepath.Base(path), nonASCII > 0)
}

// Windows 发行包必须是桌面版 + 命令行，且中文文件名同样带 UTF-8 标志位。
func TestWindowsDistContainsDesktopAndCLI(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	zips, err := filepath.Glob(filepath.Join(root, "dist", "safemedia_*_windows_amd64.zip"))
	if err != nil || len(zips) == 0 {
		t.Skip("没有 Windows dist zip（先跑 make dist-windows）")
	}
	sort.Strings(zips)
	path := zips[len(zips)-1]
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("%s 不是合法 zip：%v", path, err)
	}
	defer zr.Close()

	want := map[string]bool{
		"safemedia.exe":     false,
		"safemedia-cli.exe": false,
		"说明.txt":            false,
		"LICENSE":           false,
	}
	for _, f := range zr.File {
		base := filepath.Base(strings.TrimSuffix(f.Name, "/"))
		if _, ok := want[base]; ok && !f.FileInfo().IsDir() {
			want[base] = true
		}
		for _, r := range f.Name {
			if r > 127 && f.Flags&0x800 == 0 {
				t.Errorf("%s：非 ASCII 文件名缺 UTF-8 标志位：%q", filepath.Base(path), f.Name)
			}
		}
	}
	for name, found := range want {
		if !found {
			t.Errorf("Windows 发行包缺少 %s", name)
		}
	}
	allFound := true
	for _, found := range want {
		allFound = allFound && found
	}

	record("AC5.1 Windows 发行包含桌面版 + 命令行 + 说明",
		"旧包只有命令行", "safemedia.exe 与 safemedia-cli.exe 同包", filepath.Base(path), allFound)
}
