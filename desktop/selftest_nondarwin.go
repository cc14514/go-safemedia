//go:build !darwin

package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cc14514/go-safemedia/internal/desktopcfg"
	"github.com/cc14514/go-safemedia/internal/version"
)

// selfTest 在 Windows 包内做启动自检：用临时目录起与正式启动相同的引擎接线，
// 请求登录页并确认返回 200，然后关停。它不开窗口、不碰用户账户与密档。
//
// 用法：$env:SAFEMEDIA_SELFTEST=1; .\safemedia.exe
// GUI 子系统没有可见控制台，调用方以退出码判定结果。
func selfTest() int {
	home, err := os.MkdirTemp("", "safemedia-selftest-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "[selftest] ✗ 创建临时目录失败：", err)
		return 1
	}
	defer os.RemoveAll(home)
	libDir := filepath.Join(home, "library")
	if err := os.MkdirAll(libDir, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, "[selftest] ✗ 创建测试库失败：", err)
		return 1
	}

	eng, _, err := buildEngine(desktopcfg.Target{Kind: desktopcfg.KindLibrary, Path: libDir}, home, desktopcfg.Config{}, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "[selftest] ✗ 引擎构造失败：", err)
		return 1
	}
	defer eng.Close()
	base, err := eng.Start()
	if err != nil {
		fmt.Fprintln(os.Stderr, "[selftest] ✗ 引擎启动失败：", err)
		return 1
	}

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(base)
	if err != nil {
		fmt.Fprintln(os.Stderr, "[selftest] ✗ 登录页请求失败：", err)
		return 1
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `action="/login"`) {
		fmt.Fprintf(os.Stderr, "[selftest] ✗ 登录页异常：status=%d err=%v\n", resp.StatusCode, err)
		return 1
	}
	if !eng.Locked() {
		fmt.Fprintln(os.Stderr, "[selftest] ✗ 引擎未以锁定态起步")
		return 1
	}
	fmt.Printf("[selftest] OK 引擎以锁定态起步、登录页 200；版本 %s\n", version.String())
	return 0
}
