package e2e

import (
	"archive/zip"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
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

// Windows 发行包必须是「桌面版（cgo + 5 DLL + 许可/）+ 命令行 + 说明」，中文名带 UTF-8 标志位。
// 在 Windows 上还会把 zip 解到临时目录、跑包内 `SAFEMEDIA_SELFTEST=1 safemedia.exe`，
// 证明 5 个 DLL 真能从发行目录加载（004 / T7.3）。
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

	files := map[string]*zip.File{}
	for _, f := range zr.File {
		name := strings.TrimSuffix(f.Name, "/")
		if f.FileInfo().IsDir() {
			continue
		}
		for _, r := range f.Name {
			if r > 127 && f.Flags&0x800 == 0 {
				t.Errorf("%s：非 ASCII 文件名缺 UTF-8 标志位：%q", filepath.Base(path), f.Name)
			}
		}
		files[name] = f
	}

	top := ""
	for n := range files {
		if i := strings.IndexByte(n, '/'); i > 0 {
			top = n[:i]
			break
		}
	}
	if top == "" {
		t.Fatalf("zip 里没有顶层目录：%v", len(files))
	}

	mustHave := []string{
		top + "/safemedia.exe",
		top + "/safemedia-cli.exe",
		top + "/说明.txt",
		top + "/LICENSE",
	}
	for _, dll := range []string{"avcodec-61.dll", "avformat-61.dll", "avutil-59.dll", "swresample-5.dll", "swscale-8.dll"} {
		mustHave = append(mustHave, top+"/"+dll)
	}
	mustHave = append(mustHave,
		top+"/许可/LICENSE-ffmpeg-LGPL-2.1.txt",
		top+"/许可/ffmpeg-源码获取.txt",
	)
	for _, name := range mustHave {
		if _, ok := files[name]; !ok {
			t.Errorf("Windows 发行包缺少 %s", name)
		}
	}

	// 最小 LGPL 构建只许带解码所需的 5 个 DLL；avfilter/avdevice/ffmpeg.exe 都不许混进来。
	for name := range files {
		base := strings.ToLower(filepath.Base(name))
		switch {
		case strings.HasPrefix(base, "avfilter-"), strings.HasPrefix(base, "avdevice-"):
			t.Errorf("发行包里混入了 %s", name)
		case base == "ffmpeg.exe", base == "ffprobe.exe", base == "ffplay.exe":
			t.Errorf("发行包里混入了 %s", name)
		}
	}

	if st, err := os.Stat(path); err != nil {
		t.Error(err)
	} else {
		t.Logf("zip 体积 %.1f MB", float64(st.Size())/(1<<20))
		if st.Size() > 60<<20 {
			t.Errorf("zip 体积 %.1f MB 超过 60 MB 门禁", float64(st.Size())/(1<<20))
		}
	}

	readText := func(name string) string {
		f, ok := files[name]
		if !ok {
			return ""
		}
		rc, err := f.Open()
		if err != nil {
			t.Errorf("打开 %s：%v", name, err)
			return ""
		}
		defer rc.Close()
		b, err := io.ReadAll(rc)
		if err != nil {
			t.Errorf("读 %s：%v", name, err)
		}
		return string(b)
	}

	notice := readText(top + "/说明.txt")
	for _, kw := range []string{"mp4", "mov", "webm", "mkv", "avi", "flv", "WebView2", "safemedia-cli.exe", "LGPL"} {
		if !strings.Contains(notice, kw) {
			t.Errorf("说明.txt 缺少关键字 %q", kw)
		}
	}

	// 发行文本不许泄漏构建机绝对路径（用户名、仓库位置、临时目录）。
	for name := range files {
		base := filepath.Base(name)
		if !strings.HasSuffix(base, ".txt") && !strings.Contains(strings.ToLower(base), "license") {
			continue
		}
		txt := readText(name)
		for _, bad := range []string{"C:\\Users\\", "C:/Users/", "orca\\workspaces", "AppData\\Local\\Temp"} {
			if strings.Contains(txt, bad) {
				t.Errorf("%s 含构建机路径 %q", name, bad)
			}
		}
	}

	if runtime.GOOS != "windows" {
		t.Log("非 Windows：跳过包内 selftest（DLL 加载只能在 Windows 上验证）")
		return
	}

	// 解压到临时目录，从发行目录跑 selftest：DLL 必须从 exe 同目录加载。
	dir := t.TempDir()
	for name, f := range files {
		dst := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("打开 %s：%v", name, err)
		}
		out, err := os.Create(dst)
		if err != nil {
			rc.Close()
			t.Fatal(err)
		}
		if _, err := io.Copy(out, rc); err != nil {
			out.Close()
			rc.Close()
			t.Fatalf("解压 %s：%v", name, err)
		}
		out.Close()
		rc.Close()
	}

	exe := filepath.Join(dir, filepath.FromSlash(top), "safemedia.exe")
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "SAFEMEDIA_SELFTEST=1")
	var buf strings.Builder
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Start(); err != nil {
		t.Fatalf("启动 selftest：%v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("包内 selftest 失败：%v\n%s", err, buf.String())
		}
	case <-time.After(60 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("包内 selftest 60 秒未退出\n%s", buf.String())
	}
	if !strings.Contains(buf.String(), "内嵌解码器") {
		t.Errorf("selftest 输出里没有解码器版本：%s", buf.String())
	}
	t.Logf("包内 selftest 输出：%s", strings.TrimSpace(buf.String()))

	record("AC5.1 Windows 发行包含桌面版 + 命令行 + 5 DLL + 许可 + 说明",
		"旧包只有命令行、无原生解码", "safemedia.exe / safemedia-cli.exe / 5 DLL / 许可/ / 说明.txt 同包，包内 selftest 通过",
		filepath.Base(path), true)
}
