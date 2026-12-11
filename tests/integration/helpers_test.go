package integration

import (
	"runtime"
	"testing"
)

// setHome 把默认账户/配置文件所在的主目录切到 dir。
// Unix 的 os.UserHomeDir 看 HOME；Windows 看 USERPROFILE，所以两者都设。
func setHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", dir)
	}
}
