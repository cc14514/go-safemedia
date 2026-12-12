// Package ffmpegsdk 只有测试：这里的「代码」是给 Windows 用的两份 PowerShell 脚本。
//
// 004 / M1 的三条断言都落在这里：
//   - 源码/工具链固定 URL + sha256，篡改或缺失必须失败（T1.1）；
//   - configure 自报 LGPL 2.1+，DLL 依赖只能是系统库 + 5 个库（T1.2）；
//   - 产物 5 个 DLL 齐全，不得出现 avfilter/avdevice/ffmpeg.exe（T1.3）。
package ffmpegsdk

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	ffmpegSha256 = "40973d44970dbc83ef302b0609f2e74982be2d85916dd2ee7472d30678a7abe6"
	w64Sha256    = "1d4842404cc394b15e49978707e8995c8ba29da366bcd2c34561381ddd556d5e"
	nasmSha256   = "3ee4782247bcb874378d02f7eab4e294a84d3d15f3f6ee2de2f47a46aa7226e6"
)

var sdkDlls = []string{
	"avcodec-61.dll", "avformat-61.dll", "avutil-59.dll", "swresample-5.dll", "swscale-8.dll",
}

func readScript(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("读取 %s：%v", name, err)
	}
	// Windows PowerShell 5.1 需要 BOM 才能正确识别非 ASCII 字面量；读进来时去掉。
	return strings.TrimPrefix(string(b), "\ufeff")
}

// T1.1 构建脚本必须把 ffmpeg、w64devkit、NASM 都钉死在固定版本与 sha256 上，
// 并且下载统一走 Get-VerifiedDownload（校验失败抛错 → 非零退出）。
func TestBuildScriptPinsSources(t *testing.T) {
	s := readScript(t, "build-windows.ps1")
	wants := []string{
		`$FfmpegVersion = '7.1'`,
		ffmpegSha256,
		"https://ffmpeg.org/releases/ffmpeg-$FfmpegVersion.tar.xz",
		`$W64Version = '2.12.0'`,
		w64Sha256,
		"w64devkit-x64-$W64Version.7z.exe",
		`$NasmVersion = '2.16.03'`,
		nasmSha256,
		"nasm-$NasmVersion-win64.zip",
		"Get-VerifiedDownload",
		"--disable-gpl",
		"--disable-nonfree",
		"--disable-network",
		"--disable-programs",
		"--disable-avfilter",
		"--disable-avdevice",
		"--enable-shared",
		"--disable-static",
		"License: LGPL version 2.1 or later",
		"Assert-SdkImports",
		"objdump",
		"ffmpeg.exe",
		".complete",
	}
	for _, w := range wants {
		if !strings.Contains(s, w) {
			t.Errorf("build-windows.ps1 缺少：%q", w)
		}
	}
	for _, dll := range sdkDlls {
		if !strings.Contains(s, dll) {
			t.Errorf("build-windows.ps1 缺少 DLL 断言：%s", dll)
		}
	}
}

// T1.1 产物断言脚本本身也钉住：bundle 必须逐名拷贝 5 个 DLL 与许可证。
func TestBundleScriptCopiesDllsAndLicenses(t *testing.T) {
	s := readScript(t, "bundle-windows.ps1")
	for _, dll := range sdkDlls {
		if !strings.Contains(s, dll) {
			t.Errorf("bundle-windows.ps1 缺少 %s", dll)
		}
	}
	for _, w := range []string{"LICENSE-ffmpeg-LGPL-2.1.txt", "LICENSE-ffmpeg-LGPL-3.0.txt", "ffmpeg-源码获取.txt", "avfilter-11.dll", "ffmpeg.exe"} {
		if !strings.Contains(s, w) {
			t.Errorf("bundle-windows.ps1 缺少：%q", w)
		}
	}
}

func runPowerShell(t *testing.T, script string, args ...string) (string, int) {
	t.Helper()
	ps, err := exec.LookPath("powershell.exe")
	if err != nil {
		t.Skip("没有 powershell.exe，跳过脚本行为测试")
	}
	full := append([]string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script}, args...)
	cmd := exec.Command(ps, full...)
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			t.Fatalf("执行 PowerShell 失败：%v（%s）", err, out)
		}
	}
	return string(out), code
}

// T1.1 篡改/缺失必须失败：直接驱动 win-common.ps1 的 Assert-FileHash。
func TestHashGuardRejectsTamperedAndMissing(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows 脚本只在 Windows 上跑")
	}
	common, err := filepath.Abs("win-common.ps1")
	if err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(t.TempDir(), "ffmpeg-7.1.tar.xz")
	if err := os.WriteFile(fake, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		file string
		hash string
		want int
	}{
		{"篡改的文件", fake, strings.Repeat("0", 64), 7},
		{"缺失的文件", filepath.Join(t.TempDir(), "nope.bin"), strings.Repeat("0", 64), 7},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmd := ". '" + strings.ReplaceAll(common, "'", "''") + "'; try { Assert-FileHash -Path '" +
				strings.ReplaceAll(c.file, "'", "''") + "' -Sha256 '" + c.hash + "' | Out-Null; exit 0 } catch { Write-Host $_.Exception.Message; exit 7 }"
			ps, err := exec.LookPath("powershell.exe")
			if err != nil {
				t.Skip("没有 powershell.exe")
			}
			out, err := exec.Command(ps, "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", cmd).CombinedOutput()
			code := 0
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			}
			if code != c.want {
				t.Fatalf("退出码 = %d，期望 %d；输出：%s", code, c.want, out)
			}
		})
	}
}

func fakeSdk(t *testing.T) string {
	t.Helper()
	sdk := t.TempDir()
	bin := filepath.Join(sdk, "bin")
	lic := filepath.Join(sdk, "许可")
	for _, d := range []string{bin, lic} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range sdkDlls {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("fake"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"LICENSE-ffmpeg-LGPL-2.1.txt", "LICENSE-ffmpeg-LGPL-3.0.txt", "ffmpeg-源码获取.txt"} {
		if err := os.WriteFile(filepath.Join(lic, name), []byte("license"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(sdk, "build-configure.log"), []byte("License: LGPL version 2.1 or later\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sdk, ".complete"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	return sdk
}

// T1.6 幂等：.complete 存在就不下载、不重编，直接校验后退出。
func TestBuildScriptSkipsWhenComplete(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows 脚本只在 Windows 上跑")
	}
	sdk := fakeSdk(t)
	script, err := filepath.Abs("build-windows.ps1")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	out, code := runPowerShell(t, script, "-SdkDir", sdk)
	if code != 0 {
		t.Fatalf("幂等路径退出码 = %d，期望 0；输出：%s", code, out)
	}
	if !strings.Contains(out, "已知存在") {
		t.Fatalf("没有报告跳过；输出：%s", out)
	}
	if strings.Contains(out, "download") {
		t.Fatalf("幂等路径不应下载；输出：%s", out)
	}
	if d := time.Since(start); d > 30*time.Second {
		t.Fatalf("幂等路径耗时 %v，太慢（可能真的去构建了）", d)
	}
}

// T1.3 真实产物（本机跑过构建才检查；缺失时跳过，不阻断其它平台）。
func TestBuiltSdkArtifacts(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("只校验 Windows 产物")
	}
	sdk := filepath.Join("..", "..", ".sdk", "ffmpeg-win")
	if _, err := os.Stat(filepath.Join(sdk, ".complete")); err != nil {
		t.Skip("尚未构建 .sdk/ffmpeg-win（先跑 make ffmpeg-sdk-windows）")
	}
	script, err := filepath.Abs("build-windows.ps1")
	if err != nil {
		t.Fatal(err)
	}
	out, code := runPowerShell(t, script, "-VerifyOnly", "-SdkDir", func() string { a, _ := filepath.Abs(sdk); return a }())
	if code != 0 {
		t.Fatalf("产物校验失败（退出码 %d）：%s", code, out)
	}
	entries, err := os.ReadDir(filepath.Join(sdk, "bin"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		if strings.HasSuffix(strings.ToLower(e.Name()), ".dll") {
			got = append(got, e.Name())
		}
	}
	if strings.Join(got, ",") != strings.Join(sdkDlls, ",") {
		t.Fatalf("DLL 列表 = %v，期望恰好 %v", got, sdkDlls)
	}
	log, err := os.ReadFile(filepath.Join(sdk, "build-configure.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "License: LGPL version 2.1 or later") {
		t.Fatalf("configure 日志不是 LGPL 2.1+：\n%s", firstLines(string(log), 5))
	}
}

func firstLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}

// T1.5 bundle 要能装进发行目录，并且在 DLL 缺失时失败。
func TestBundleCopiesAndRequiresDlls(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows 脚本只在 Windows 上跑")
	}
	script, err := filepath.Abs("bundle-windows.ps1")
	if err != nil {
		t.Fatal(err)
	}
	sdk := fakeSdk(t)
	dest := t.TempDir()
	out, code := runPowerShell(t, script, dest, "-SdkDir", sdk)
	if code != 0 {
		t.Fatalf("bundle 失败（%d）：%s", code, out)
	}
	for _, name := range sdkDlls {
		if _, err := os.Stat(filepath.Join(dest, name)); err != nil {
			t.Errorf("目标目录缺少 %s", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dest, "许可", "ffmpeg-源码获取.txt")); err != nil {
		t.Errorf("目标目录缺少许可证：%v", err)
	}

	broken := fakeSdk(t)
	if err := os.Remove(filepath.Join(broken, "bin", "swscale-8.dll")); err != nil {
		t.Fatal(err)
	}
	if _, code := runPowerShell(t, script, t.TempDir(), "-SdkDir", broken); code == 0 {
		t.Fatal("缺 DLL 时 bundle 竟然成功")
	}
}
