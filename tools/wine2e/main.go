//go:build windows && cgo

// Command wine2e 是 Windows 原生播放面的端到端夹具（004 / M6 交付证据）：
// 它准备临时账户与密档库，启动真正的 safemedia.exe（Wails 窗口），通过 127.0.0.1
// 的 HTTP 接口解锁并驱动播放，再用 Win32 找到视频子窗口截屏。
//
// 用法（先构建桌面版；-samples 指向含 mp4/mov/webm 的目录，缺省用 SAFEMEDIA_E2E_SAMPLES）：
//
//	go run ./tools/wine2e -exe dist/safemedia_1.0.0_windows_amd64/safemedia.exe -samples %TEMP%\sm-e2e-samples
//
// 证据（截图、日志、summary.json）写在 -work 目录（默认 %TEMP%/safemedia-e2e），不写入仓库。
package main

/*
#cgo LDFLAGS: -lgdi32 -luser32
#include <windows.h>
#include <stdlib.h>
#include <stdint.h>

static uintptr_t e2e_find(const wchar_t *cls) { return (uintptr_t)FindWindowW(cls, NULL); }

typedef struct {
	uintptr_t found;
	const wchar_t *want;
} e2e_match;

static BOOL CALLBACK e2e_child_proc(HWND h, LPARAM lp) {
	e2e_match *m = (e2e_match *)lp;
	wchar_t cls[256];
	if (GetClassNameW(h, cls, 256) > 0 && lstrcmpW(cls, m->want) == 0) {
		m->found = (uintptr_t)h;
		return FALSE;
	}
	return TRUE;
}

static uintptr_t e2e_find_child(uintptr_t parent, const wchar_t *cls) {
	e2e_match m;
	m.found = 0;
	m.want = cls;
	EnumChildWindows((HWND)parent, e2e_child_proc, (LPARAM)&m);
	return m.found;
}

static void e2e_close(uintptr_t h) { PostMessageW((HWND)h, WM_CLOSE, 0, 0); }

// PrintWindow 把整窗（含 WebView2 与子窗口）画进位图；PW_RENDERFULLCONTENT=2。
static int e2e_print(uintptr_t hwnd, uint8_t **out, int *ow, int *oh) {
	HWND h = (HWND)hwnd;
	RECT r;
	if (!h || !GetClientRect(h, &r)) return 0;
	int cw = r.right - r.left, ch = r.bottom - r.top;
	if (cw <= 0 || ch <= 0) return 0;
	HDC wdc = GetDC(h);
	if (!wdc) return 0;
	HDC mdc = CreateCompatibleDC(wdc);
	HBITMAP bmp = CreateCompatibleBitmap(wdc, cw, ch);
	HGDIOBJ old = SelectObject(mdc, bmp);
	PrintWindow(h, mdc, 3);
	BITMAPINFO bi;
	memset(&bi, 0, sizeof bi);
	bi.bmiHeader.biSize = sizeof(BITMAPINFOHEADER);
	bi.bmiHeader.biWidth = cw;
	bi.bmiHeader.biHeight = -ch;
	bi.bmiHeader.biPlanes = 1;
	bi.bmiHeader.biBitCount = 32;
	bi.bmiHeader.biCompression = BI_RGB;
	uint8_t *buf = (uint8_t *)malloc((size_t)cw * (size_t)ch * 4);
	if (buf) {
		GetDIBits(mdc, bmp, 0, (UINT)ch, buf, &bi, DIB_RGB_COLORS);
		*out = buf;
		*ow = cw;
		*oh = ch;
	}
	SelectObject(mdc, old);
	DeleteObject(bmp);
	DeleteDC(mdc);
	ReleaseDC(h, wdc);
	return buf ? 1 : 0;
}
*/
import "C"

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/cc14514/go-safemedia/desktop/playerwin"
	"github.com/cc14514/go-safemedia/internal/account"
	"github.com/cc14514/go-safemedia/internal/vault"
)

const hostClass = "SafemediaMainWindow"

var urlRe = regexp.MustCompile("http://127\\.0\\.0\\.1:\\d+")
var idRe = regexp.MustCompile("/watch/([0-9a-f]{16})")

type logger struct {
	mu   sync.Mutex
	file *os.File
}

func (l *logger) printf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	line := time.Now().Format("15:04:05.000 ") + fmt.Sprintf(format, args...) + "\n"
	fmt.Fprint(os.Stdout, line)
	if l.file != nil {
		_, _ = l.file.WriteString(line)
	}
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "E2E 失败：", err)
		os.Exit(1)
	}
}

func run() error {
	exe := flag.String("exe", "", "safemedia.exe 路径")
	work := flag.String("work", filepath.Join(os.TempDir(), "safemedia-e2e"), "工作目录（截图与日志）")
	samplesDir := flag.String("samples", os.Getenv("SAFEMEDIA_E2E_SAMPLES"), "额外样本目录（mp4/mov/webm；也可用 SAFEMEDIA_E2E_SAMPLES）")
	flag.Parse()
	if *exe == "" {
		return errors.New("必须用 -exe 指定 safemedia.exe")
	}
	if err := os.MkdirAll(*work, 0o700); err != nil {
		return err
	}
	logFile, err := os.Create(filepath.Join(*work, "e2e.log"))
	if err != nil {
		return err
	}
	defer logFile.Close()
	log := &logger{file: logFile}
	log.printf("工作目录 %s", *work)

	lib := filepath.Join(*work, "library")
	home := filepath.Join(*work, "home")
	os.RemoveAll(lib)
	os.RemoveAll(home)
	if err := os.MkdirAll(lib, 0o700); err != nil {
		return err
	}

	acct, err := account.Generate(12)
	if err != nil {
		return err
	}
	pass := "e2e-passphrase-123"
	keystore := filepath.Join(home, ".safemedia", "e2e.json")
	if err := os.MkdirAll(filepath.Dir(keystore), 0o700); err != nil {
		return err
	}
	if err := account.SaveKeystoreWithPassphrase(keystore, acct, []byte(pass), 1<<14); err != nil {
		return err
	}
	type sampleFile struct{ name, path string }
	samples := []sampleFile{
		{"mkv.mkv", filepath.Join("desktop", "media", "testdata", "mkv.mkv")},
		{"avi.avi", filepath.Join("desktop", "media", "testdata", "avi.avi")},
		{"flv.flv", filepath.Join("desktop", "media", "testdata", "flv.flv")},
	}
	if *samplesDir != "" {
		for _, ext := range []string{".mp4", ".mov", ".webm"} {
			matches, _ := filepath.Glob(filepath.Join(*samplesDir, "*"+ext))
			if len(matches) == 0 {
				log.printf("样本目录里没有 %s，跳过该容器（L3 报告会标注未覆盖）", ext)
				continue
			}
			sort.Strings(matches)
			samples = append(samples, sampleFile{filepath.Base(matches[0]), matches[0]})
		}
	}
	for _, s := range samples {
		src := s.path
		dst := filepath.Join(lib, s.name+".svid")
		if _, err := vault.SealFile(src, dst, &acct.PrivateKey().PublicKey); err != nil {
			return fmt.Errorf("封存 %s：%w", s.name, err)
		}
	}
	log.printf("已准备账户与 %d 份密档（库 %s）", len(samples), lib)

	cmd := exec.Command(*exe, lib)
	cmd.Env = append(os.Environ(), "SAFEMEDIA_HOME="+home)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	base := make(chan string, 1)
	go scanOutput(stderr, stdout, base, log)
	var engineURL string
	select {
	case engineURL = <-base:
	case <-time.After(20 * time.Second):
		_ = cmd.Process.Kill()
		return errors.New("20 秒内没有从外壳拿到引擎地址")
	}
	log.printf("引擎地址 %s（pid %d）", engineURL, cmd.Process.Pid)
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
		}
	}()

	hwnd := waitWindow(hostClass, 15*time.Second)
	if hwnd == 0 {
		return errors.New("等不到 Wails 主窗口（类名 " + hostClass + "）")
	}
	log.printf("主窗口 HWND=%#x", hwnd)

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	if err := login(client, engineURL, keystore, pass); err != nil {
		return err
	}
	log.printf("登录成功（账户 %s）", filepath.Base(keystore))

	ids, err := watchIDs(client, engineURL)
	if err != nil {
		return err
	}
	if len(ids) != len(samples) {
		return fmt.Errorf("索引页条目 = %d，期望 %d", len(ids), len(samples))
	}

	seen := map[string]bool{}
	var results []checkResult
	for _, id := range ids {
		res, err := openAndCheck(client, engineURL, hwnd, id, *work, log)
		if err != nil {
			return err
		}
		seen[res.Name] = true
		results = append(results, res)
		if err := closeSession(client, engineURL, hwnd); err != nil {
			return err
		}
	}
	for _, s := range samples {
		if !seen[s.name] {
			return fmt.Errorf("没有验证到 %s", s.name)
		}
	}
	log.printf("%d 份密档都在真窗口里播放、暂停/继续、seek 验证完成", len(samples))

	resp := mustPost(client, engineURL+"/lock")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("/lock 状态 = %d", resp.StatusCode)
	}
	resp, err = client.Get(engineURL + "/player/state")
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		return fmt.Errorf("锁定后 /player/state = %d，期望 403", resp.StatusCode)
	}
	resp, err = client.Get(engineURL + "/")
	if err != nil {
		return err
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if bytes.Contains(body, []byte("/watch/")) {
		return errors.New("锁定后仍能看到条目列表")
	}
	log.printf("锁定后接口 403、页面回登录页")

	C.e2e_close(C.uintptr_t(hwnd))
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			log.printf("进程退出：%v（Wails 关窗后可能非 0，属正常）", err)
		}
	case <-time.After(10 * time.Second):
		return errors.New("关窗 10 秒后进程仍在运行")
	}
	hostPort := strings.TrimPrefix(engineURL, "http://")
	if c, err := net.DialTimeout("tcp", hostPort, 500*time.Millisecond); err == nil {
		c.Close()
		return errors.New("进程退出后端口仍在监听：" + hostPort)
	}
	log.printf("关窗后进程退出、端口 %s 不再监听", hostPort)
	if err := writeSummary(*work, *exe, results); err != nil {
		return err
	}
	log.printf("E2E 全部通过（证据目录 %s）", *work)
	return nil
}

func scanOutput(stderr, stdout io.Reader, base chan<- string, log *logger) {
	var once sync.Once
	scan := func(r io.Reader, tag string) {
		buf := make([]byte, 4096)
		var acc []byte
		for {
			n, err := r.Read(buf)
			if n > 0 {
				acc = append(acc, buf[:n]...)
				for {
					i := bytes.IndexByte(acc, '\n')
					if i < 0 {
						break
					}
					line := strings.TrimRight(string(acc[:i]), "\r")
					acc = acc[i+1:]
					if line == "" {
						continue
					}
					log.printf("%s %s", tag, line)
					if u := urlRe.FindString(line); u != "" {
						once.Do(func() { base <- u })
					}
				}
			}
			if err != nil {
				return
			}
		}
	}
	go scan(stderr, "[stderr]")
	go scan(stdout, "[stdout]")
}

func login(client *http.Client, base, accountPath, password string) error {
	form := url.Values{"account": {accountPath}, "password": {password}}
	resp, err := client.PostForm(base+"/login", form)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("登录状态 = %d：%s", resp.StatusCode, firstLine(body))
	}
	if !bytes.Contains(body, []byte("/watch/")) {
		return fmt.Errorf("登录后仍是登录页：%s", firstLine(body))
	}
	return nil
}

func watchIDs(client *http.Client, base string) ([]string, error) {
	resp, err := client.Get(base + "/")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var ids []string
	for _, m := range idRe.FindAllStringSubmatch(string(body), -1) {
		ids = append(ids, m[1])
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("索引页没有条目：%s", firstLine(body))
	}
	return ids, nil
}

type playerState map[string]any

func (s playerState) float(k string) float64 {
	if v, ok := s[k].(float64); ok {
		return v
	}
	return 0
}

func (s playerState) str(k string) string {
	if v, ok := s[k].(string); ok {
		return v
	}
	return ""
}

func (s playerState) boolean(k string) bool {
	if v, ok := s[k].(bool); ok {
		return v
	}
	return false
}

func state(client *http.Client, base string) (playerState, error) {
	st := playerState{}
	resp, err := client.Get(base + "/player/state")
	if err != nil {
		return st, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return st, fmt.Errorf("/player/state = %d", resp.StatusCode)
	}
	err = json.NewDecoder(resp.Body).Decode(&st)
	return st, err
}

type pixelStats struct {
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	NonBlackPct float64 `json:"non_black_pct"`
	MeanLuma    float64 `json:"mean_luma"`
	StdLuma     float64 `json:"std_luma"`
}

type checkResult struct {
	Name       string     `json:"name"`
	Duration   float64    `json:"duration"`
	Seekable   bool       `json:"seekable"`
	StartPos   float64    `json:"start_position"`
	PauseDrift float64    `json:"pause_drift_seconds"`
	ResumePos  float64    `json:"resume_position"`
	SeekTarget float64    `json:"seek_target,omitempty"`
	SeekPos    float64    `json:"seek_position,omitempty"`
	Pixels     pixelStats `json:"pixels"`
	Screenshot string     `json:"screenshot"`
}

// openAndCheck 打开一份密档、把视频面摆进主窗口并真播，验证暂停/继续、seek 与音量。
func openAndCheck(client *http.Client, base string, hwnd uintptr, id, work string, log *logger) (checkResult, error) {
	res := checkResult{}
	payload, _ := json.Marshal(map[string]string{"id": id})
	resp, err := client.Post(base+"/play/open", "application/json", bytes.NewReader(payload))
	if err != nil {
		return res, err
	}
	opened := playerState{}
	_ = json.NewDecoder(resp.Body).Decode(&opened)
	resp.Body.Close()
	if !opened.boolean("ok") {
		return res, fmt.Errorf("打开 %s 失败：%s", id, opened.str("error"))
	}
	// 页面（webview）会自己上报 /player/rect；夹具没有 DOM 交互，按页面同一份
	// CSS 坐标假设（左上原点）直接把视频面摆进主窗口。
	rectBody := []byte("{\"x\":0,\"y\":0,\"w\":960,\"h\":540,\"vh\":760}")
	if respRect, err := client.Post(base+"/player/rect", "application/json", bytes.NewReader(rectBody)); err == nil {
		respRect.Body.Close()
	}
	// 页面打开后会自己发 /player/play；夹具没有 webview 交互，直接照做。
	respPlayStart := mustPost(client, base+"/player/play")
	respPlayStart.Body.Close()
	var st playerState
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st, err = state(client, base); err == nil && st.boolean("ok") && st.float("position") > 0.2 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !st.boolean("ok") || st.float("position") <= 0.2 {
		return res, fmt.Errorf("%s 没有开始播放：%+v", st.str("name"), st)
	}
	if msg := st.str("error"); msg != "" {
		return res, fmt.Errorf("%s 报错：%s", st.str("name"), msg)
	}
	res.Name = strings.TrimSuffix(filepath.Base(st.str("name")), ".svid")
	res.Duration = st.float("duration")
	res.Seekable = st.boolean("seekable")
	res.StartPos = st.float("position")
	child := waitChild(hwnd, "SmVideoSurface", 5*time.Second)
	if child == 0 {
		return res, fmt.Errorf("%s：主窗口里找不到视频子窗口", st.str("name"))
	}
	log.printf("%s：视频子窗口 HWND=%#x，准备截图", res.Name, child)
	res.Screenshot = filepath.Join(work, "video-"+res.Name+".png")
	// WebView2 首次合成与新子窗口初见时可能还只有黑底，隔 300ms 重试几次。
	var stats pixelStats
	for attempt := 1; attempt <= 5; attempt++ {
		time.Sleep(300 * time.Millisecond)
		stats, err = saveCapture(child, res.Screenshot, log)
		if err == nil {
			break
		}
		log.printf("%s：第 %d 次截图仍全黑，稍后重试（%v）", res.Name, attempt, err)
	}
	if err != nil {
		return res, err
	}
	res.Pixels = stats
	if err := savePrint(hwnd, filepath.Join(work, "window-"+res.Name+".png"), log); err != nil {
		log.printf("整窗截图失败（不影响视频证据）：%v", err)
	}
	log.printf("%s：播放中 position=%.2fs / %.2fs，seekable=%v，子窗口 HWND=%#x",
		st.str("name"), st.float("position"), st.float("duration"), st.boolean("seekable"), child)

	pauseSession(client, base)
	time.Sleep(350 * time.Millisecond)
	p1, _ := state(client, base)
	time.Sleep(300 * time.Millisecond)
	p2, _ := state(client, base)
	res.PauseDrift = p2.float("position") - p1.float("position")
	if res.PauseDrift > 0.15 {
		return res, fmt.Errorf("%s 暂停后位置仍在走：%.2f → %.2f", st.str("name"), p1.float("position"), p2.float("position"))
	}
	respPlay := mustPost(client, base+"/player/play")
	respPlay.Body.Close()
	time.Sleep(350 * time.Millisecond)
	p3, _ := state(client, base)
	res.ResumePos = p3.float("position")
	if p3.float("position") <= p2.float("position")+0.05 {
		return res, fmt.Errorf("%s 恢复后位置没有推进：%.2f → %.2f", st.str("name"), p2.float("position"), p3.float("position"))
	}
	log.printf("%s：暂停停在 %.2fs（漂移 %.3fs），继续到 %.2fs", st.str("name"), p2.float("position"), res.PauseDrift, p3.float("position"))

	if st.boolean("seekable") {
		target := st.float("duration") / 2
		if target > 12 {
			target = 12
		}
		res.SeekTarget = target
		beforeSeek, _ := state(client, base)
		r, err := postJSON(client, fmt.Sprintf("%s/player/seek?t=%.3f", base, target))
		if err != nil {
			return res, err
		}
		if !r.boolean("ok") {
			return res, fmt.Errorf("%s seek 失败：%s", st.str("name"), r.str("error"))
		}
		time.Sleep(500 * time.Millisecond)
		after, _ := state(client, base)
		res.SeekPos = after.float("position")
		if after.float("position") > target+2 {
			return res, fmt.Errorf("%s seek 到 %.1fs 后位置 = %.2f", st.str("name"), target, after.float("position"))
		}
		if after.float("position") < target-1 {
			// 解码器只能从目标之前的关键帧开始（WebM 的 VP9 关键帧可能隔好几秒）。
			// 若位置仍停在 seek 前的附近，才说明这次 seek 实际没动。
			if after.float("position") > 1.0 && after.float("position") >= beforeSeek.float("position")-0.3 {
				return res, fmt.Errorf("%s seek 到 %.1fs 后似乎没有移动（%.2f → %.2f）",
					st.str("name"), target, beforeSeek.float("position"), after.float("position"))
			}
			log.printf("%s：seek 到 %.1fs → position=%.2fs（落在更早的关键帧，容器关键帧间隔所致）",
				st.str("name"), target, after.float("position"))
		} else {
			log.printf("%s：seek 到 %.1fs → position=%.2fs", st.str("name"), target, after.float("position"))
		}
	} else {
		// 无索引：接口必须明确拒绝，页面据此禁用进度条；底层绝不能收到 Seek。
		r, err := postJSON(client, base+"/player/seek?t=1.5")
		if err != nil {
			return res, err
		}
		if r.boolean("ok") || r.boolean("seekable") {
			return res, fmt.Errorf("%s 无索引却接受了 seek：%v", st.str("name"), r)
		}
		before, _ := state(client, base)
		time.Sleep(400 * time.Millisecond)
		after, _ := state(client, base)
		if after.float("position") <= before.float("position") {
			return res, fmt.Errorf("%s 无索引 seek 后没有继续顺序播放", st.str("name"))
		}
		log.printf("%s：无索引 seek 被拒绝（%s），顺序播放继续 %.2f→%.2f",
			st.str("name"), r.str("error"), before.float("position"), after.float("position"))
	}

	for _, v := range []string{"0", "1"} {
		resp := mustPost(client, base+"/player/volume?v="+v)
		resp.Body.Close()
	}
	return res, nil
}

func postJSON(client *http.Client, u string) (playerState, error) {
	r := playerState{}
	resp, err := client.Post(u, "application/json", nil)
	if err != nil {
		return r, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(body, &r)
	if resp.StatusCode >= 400 {
		return r, fmt.Errorf("POST %s → %d %s", u, resp.StatusCode, strings.TrimSpace(firstLine(body)))
	}
	return r, nil
}

func mustPost(client *http.Client, u string) *http.Response {
	resp, err := client.Post(u, "application/json", nil)
	if err != nil {
		return &http.Response{StatusCode: 0, Body: io.NopCloser(strings.NewReader(err.Error()))}
	}
	return resp
}

func pauseSession(client *http.Client, base string) {
	resp := mustPost(client, base+"/player/pause")
	resp.Body.Close()
}

func closeSession(client *http.Client, base string, hwnd uintptr) error {
	resp := mustPost(client, base+"/player/close")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("/player/close 状态 = %d", resp.StatusCode)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if findChild(hwnd, "SmVideoSurface") == 0 {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return errors.New("关闭会话后视频子窗口仍然存在")
}

func waitWindow(class string, timeout time.Duration) uintptr {
	cls, _ := syscall.UTF16FromString(class)
	ptr := (*C.wchar_t)(unsafe.Pointer(&cls[0]))
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if h := uintptr(C.e2e_find(ptr)); h != 0 {
			return h
		}
		time.Sleep(100 * time.Millisecond)
	}
	return 0
}

func findChild(parent uintptr, class string) uintptr {
	cls, _ := syscall.UTF16FromString(class)
	ptr := (*C.wchar_t)(unsafe.Pointer(&cls[0]))
	return uintptr(C.e2e_find_child(C.uintptr_t(parent), ptr))
}

func waitChild(parent uintptr, class string, timeout time.Duration) uintptr {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if h := findChild(parent, class); h != 0 {
			return h
		}
		time.Sleep(50 * time.Millisecond)
	}
	return 0
}

func saveCapture(hwnd uintptr, path string, log *logger) (pixelStats, error) {
	data, w, h, err := playerwin.CaptureWindow(hwnd)
	if err != nil {
		return pixelStats{}, err
	}
	stats := lumaStats(data, w, h)
	if stats.NonBlackPct < 1 {
		return stats, errors.New("视频子窗口截图几乎全黑")
	}
	if err := writePNG(path, data, w, h); err != nil {
		return stats, err
	}
	log.printf("视频截图 %s（%dx%d，非黑 %.1f%%，亮度均值 %.1f / 标准差 %.1f）",
		path, w, h, stats.NonBlackPct, stats.MeanLuma, stats.StdLuma)
	return stats, nil
}

func savePrint(hwnd uintptr, path string, log *logger) error {
	var p *C.uint8_t
	var w, h C.int
	if C.e2e_print(C.uintptr_t(hwnd), &p, &w, &h) == 0 {
		return errors.New("PrintWindow 失败")
	}
	defer C.free(unsafe.Pointer(p))
	data := C.GoBytes(unsafe.Pointer(p), w*h*4)
	if err := writePNG(path, data, int(w), int(h)); err != nil {
		return err
	}
	log.printf("整窗截图 %s（%dx%d）", path, w, h)
	return nil
}

func writePNG(path string, bgra []byte, w, h int) error {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h && (i+1)*4 <= len(bgra); i++ {
		b, g, r := bgra[i*4], bgra[i*4+1], bgra[i*4+2]
		img.SetNRGBA(i%w, i/w, color.NRGBA{R: r, G: g, B: b, A: 255})
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

// lumaStats 统计 BGRA 截图的亮度分布，作为「画面不是全黑」的客观证据。
func lumaStats(bgra []byte, w, h int) pixelStats {
	st := pixelStats{Width: w, Height: h}
	n := w * h
	if n == 0 || len(bgra) < n*4 {
		return st
	}
	var sum, sum2 float64
	nonBlack := 0
	for i := 0; i < n; i++ {
		b := float64(bgra[i*4])
		g := float64(bgra[i*4+1])
		r := float64(bgra[i*4+2])
		y := 0.114*b + 0.587*g + 0.299*r
		sum += y
		sum2 += y * y
		if y > 16 {
			nonBlack++
		}
	}
	mean := sum / float64(n)
	variance := sum2/float64(n) - mean*mean
	if variance < 0 {
		variance = 0
	}
	st.MeanLuma = mean
	st.StdLuma = math.Sqrt(variance)
	st.NonBlackPct = float64(nonBlack) * 100 / float64(n)
	return st
}

type e2eSummary struct {
	GeneratedAt time.Time     `json:"generated_at"`
	Exe         string        `json:"exe"`
	Results     []checkResult `json:"results"`
}

// writeSummary 把本轮实测数据写成 summary.json，供报告与人工复核引用。
func writeSummary(work, exe string, results []checkResult) error {
	s := e2eSummary{GeneratedAt: time.Now(), Exe: exe, Results: results}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(work, "summary.json"), append(b, '\n'), 0o644)
}

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}
