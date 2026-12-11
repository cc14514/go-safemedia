package play

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// T7.4 的单元部分：normalizeDir 展开 ~、把相对路径规范为绝对路径，并拒绝非目录。
// （页面级的错误展示由 picker_test.go 的同名场景覆盖。）
func TestNormalizeDir(t *testing.T) {
	// 用临时主目录，别碰真实家目录：Unix 看 HOME，Windows 看 USERPROFILE。
	home := t.TempDir()
	t.Setenv("HOME", home)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", home)
	}
	if got, err := os.UserHomeDir(); err != nil || filepath.Clean(got) != filepath.Clean(home) {
		t.Skipf("无法把主目录切到临时目录（os.UserHomeDir = %q, %v）", got, err)
	}
	// 主目录下放一个已存在的 .safemedia，断言 ~/... 确实展开到它。
	sub := filepath.Join(home, ".safemedia")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := normalizeDir("~")
	if err != nil {
		t.Fatalf("~ 应可展开: %v", err)
	}
	if filepath.Clean(got) != filepath.Clean(home) {
		t.Fatalf("~ 展开为 %q，期望 %q", got, home)
	}
	if got, err := normalizeDir("~/.safemedia"); err != nil || filepath.Clean(got) != filepath.Clean(sub) {
		t.Fatalf("~/... 展开为 %q, %v；期望 %q", got, err, sub)
	}
	if _, err := normalizeDir("~/missing-dir"); err == nil {
		t.Fatal("~ 下的不存在目录应报错")
	}
	if got, err := normalizeDir(dir); err != nil || got != dir {
		t.Fatalf("合法目录 = %q, %v；期望 %q", got, err, dir)
	}
	if got, err := normalizeDir("."); err != nil || !filepath.IsAbs(got) {
		t.Fatalf("相对路径未规范为绝对路径: %q, %v", got, err)
	}
	if _, err := normalizeDir(file); err == nil {
		t.Fatal("文件不该被当作目录")
	}
	if _, err := normalizeDir("   "); err == nil {
		t.Fatal("空路径应报错")
	}
	if _, err := normalizeDir(filepath.Join(dir, "nope")); err == nil {
		t.Fatal("不存在的目录应报错")
	}
}
