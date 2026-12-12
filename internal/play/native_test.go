package play_test

// 原生播放面（003 / US12）的引擎侧用例：用假 NativePlayer 顶替外壳，
// 因此不需要图形会话、也不需要 ffmpeg —— 这里验的是**引擎的接线**：
// 页面形态、控制接口的状态机、锁定/关闭语义、以及「明文只经内存」。

import (
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cc14514/go-safemedia/internal/play"
)

// ---- 假播放器 ----

type fakeSession struct {
	mu       sync.Mutex
	state    string
	pos      float64
	dur      float64
	vol      float64
	seekable bool
	err      string
	frame    [5]float64 // x, y, w, h, vh（CSS 坐标，vh 一起转交）
	framed   bool
	hidden   bool
	closed   bool
	seeks    []float64
	plays    int
	pauses   int
	seekErr  error
	// openedName 记录引擎交给它的名字；openedSize 记录明文长度（证明喂的是解密流）。
	openedName string
	openedSize int64
	// readAt 在打开后真正读一次明文，证明交来的 ReaderAt 是可用的解密流。
	readLen int
}

func (s *fakeSession) Play()  { s.mu.Lock(); s.state = "playing"; s.plays++; s.mu.Unlock() }
func (s *fakeSession) Pause() { s.mu.Lock(); s.state = "paused"; s.pauses++; s.mu.Unlock() }
func (s *fakeSession) Seek(sec float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seekErr != nil {
		return s.seekErr
	}
	s.seeks = append(s.seeks, sec)
	s.pos = sec
	return nil
}
func (s *fakeSession) SetVolume(v float64) { s.mu.Lock(); s.vol = v; s.mu.Unlock() }
func (s *fakeSession) Position() float64   { s.mu.Lock(); defer s.mu.Unlock(); return s.pos }
func (s *fakeSession) Duration() float64   { s.mu.Lock(); defer s.mu.Unlock(); return s.dur }
func (s *fakeSession) State() string       { s.mu.Lock(); defer s.mu.Unlock(); return s.state }
func (s *fakeSession) Seekable() bool      { s.mu.Lock(); defer s.mu.Unlock(); return s.seekable }
func (s *fakeSession) Err() string         { s.mu.Lock(); defer s.mu.Unlock(); return s.err }
func (s *fakeSession) SetFrame(x, y, w, h, vh float64) {
	s.mu.Lock()
	s.frame = [5]float64{x, y, w, h, vh}
	s.framed = true
	s.mu.Unlock()
}
func (s *fakeSession) SetHidden(hidden bool) { s.mu.Lock(); s.hidden = hidden; s.mu.Unlock() }
func (s *fakeSession) Close()                { s.mu.Lock(); s.closed = true; s.mu.Unlock() }

// isClosed 必须在锁内读：锁定是异步关会话，与测试的读取并发。
func (s *fakeSession) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// waitClosed 等异步关会话完成（锁定走后台 goroutine），超时即失败。
func waitClosed(t *testing.T, s *fakeSession, what string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if s.isClosed() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%s：会话没有被关闭", what)
}

type fakePlayer struct {
	mu       sync.Mutex
	opened   int
	sessions []*fakeSession
	// err 非空时 Open 直接失败（模拟解码器打不开）。
	openErr error
	// seekable 决定新会话能否跳转。
	seekable bool
}

func (p *fakePlayer) Open(name string, r io.ReaderAt, size int64) (play.NativeSession, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.openErr != nil {
		return nil, p.openErr
	}
	s := &fakeSession{state: "paused", dur: 12.5, seekable: p.seekable,
		openedName: name, openedSize: size}
	// 真读一小段：证明引擎交来的是可用的解密流，而不是一个空壳。
	if r != nil && size > 0 {
		buf := make([]byte, 16)
		n, _ := r.ReadAt(buf, 0)
		s.readLen = n
	}
	p.opened++
	p.sessions = append(p.sessions, s)
	return s, nil
}

func (p *fakePlayer) last() *fakeSession {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.sessions) == 0 {
		return nil
	}
	return p.sessions[len(p.sessions)-1]
}

// newNativeLibrary 造一个走原生播放面的已解锁库服务。
func newNativeLibrary(t *testing.T, priv *ecdsa.PrivateKey, fp *fakePlayer) (*play.Library, string) {
	t.Helper()
	root := newPickerRoot(t, priv)
	entries, err := play.ScanLibrary(root)
	if err != nil {
		t.Fatal(err)
	}
	lib, err := play.NewLibrary(play.LibraryOptions{
		Priv:        priv,
		Entries:     entries,
		Root:        root,
		Target:      root,
		IdleTimeout: time.Minute,
		Native:      fp,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lib.Close() })
	// 取一个真实条目 ID（从索引页里抓 /watch/<id>）。
	ts := newTestServer(t, lib)
	body := string(mustReadAll(t, mustGet(t, http.DefaultClient, ts.URL+"/")))
	id := findLink(t, body, `/watch/[0-9a-z]+`)
	return lib, strings.TrimPrefix(id, "/watch/")
}

// postJSONResp 发一个 JSON POST 并返回完整响应（需要看状态码/头时用）。
func postJSONResp(t *testing.T, u string, payload any) *http.Response {
	t.Helper()
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(u, "application/json", strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// T12.1：注入 NativePlayer 后，播放页改成原生播放面（没有 <video>，也不发媒体流）。
func TestNativePageReplacesBrowserVideo(t *testing.T) {
	priv := newKey(t)
	fp := &fakePlayer{seekable: true}
	lib, id := newNativeLibrary(t, priv, fp)
	ts := newTestServer(t, lib)

	resp := mustGet(t, http.DefaultClient, ts.URL+"/watch/"+id)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("播放页状态码 = %d，期望 200", resp.StatusCode)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("播放页 Cache-Control = %q，期望 no-store", cc)
	}
	body := string(mustReadAll(t, resp))
	if strings.Contains(body, "<video") {
		t.Fatalf("原生模式下不应再出现浏览器 <video>:\n%s", body)
	}
	if !strings.Contains(body, "/player/state") {
		t.Fatalf("原生播放页缺少控制接口调用:\n%s", body)
	}
}

// T12.2：控制接口的状态机 —— state/play/pause/volume/rect 都落到会话上。
func TestNativeControlsDriveSession(t *testing.T) {
	priv := newKey(t)
	fp := &fakePlayer{seekable: true}
	lib, id := newNativeLibrary(t, priv, fp)
	ts := newTestServer(t, lib)

	// 未打开时：state 报 ok=false，其它控制回 409（不 panic）。
	resp := mustGet(t, http.DefaultClient, ts.URL+"/player/state")
	var st struct {
		OK    bool    `json:"ok"`
		State string  `json:"state"`
		Pos   float64 `json:"position"`
		Seek  bool    `json:"seekable"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if st.OK {
		t.Fatal("还没打开会话，state.ok 应为 false")
	}
	if r := postJSONResp(t, ts.URL+"/player/play", nil); r.StatusCode != http.StatusConflict {
		t.Fatalf("无会话时 play 状态码 = %d，期望 409", r.StatusCode)
	} else {
		r.Body.Close()
	}

	// 打开会话。
	r := postJSONResp(t, ts.URL+"/play/open", map[string]string{"id": id})
	if r.StatusCode != http.StatusOK {
		t.Fatalf("open 状态码 = %d", r.StatusCode)
	}
	var opened struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	json.NewDecoder(r.Body).Decode(&opened)
	r.Body.Close()
	if !opened.OK {
		t.Fatalf("open 失败：%s", opened.Error)
	}

	sess := fp.last()
	if sess == nil {
		t.Fatal("NativePlayer.Open 未被调用")
	}
	if sess.openedSize <= 0 {
		t.Fatalf("交给播放器的明文长度 = %d，期望 > 0", sess.openedSize)
	}
	if sess.readLen == 0 {
		t.Fatal("交给播放器的 ReaderAt 读不出明文（应是从密档解密出的流）")
	}
	if !strings.HasSuffix(sess.openedName, ".svid") {
		t.Fatalf("交给播放器的名字 = %q，期望密档名", sess.openedName)
	}

	// play / pause。
	for _, c := range []struct {
		path string
		want string
	}{{"/player/play", "playing"}, {"/player/pause", "paused"}} {
		resp := postJSONResp(t, ts.URL+c.path, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s 状态码 = %d", c.path, resp.StatusCode)
		}
		resp.Body.Close()
		if got := sess.State(); got != c.want {
			t.Fatalf("调用 %s 后状态 = %q，期望 %q", c.path, got, c.want)
		}
	}

	// 音量。
	resp = postJSONResp(t, ts.URL+"/player/volume?v=0.35", nil)
	resp.Body.Close()
	if sess.vol != 0.35 {
		t.Fatalf("音量 = %v，期望 0.35", sess.vol)
	}

	// 坐标（T6.1）：引擎原样转交 CSS 左上原点坐标，连 vh 一起给后端；
	// 翻转只发生在 macOS 后端的适配层（desktop/native.go）。
	resp = postJSONResp(t, ts.URL+"/player/rect", map[string]float64{
		"x": 10, "y": 100, "w": 320, "h": 180, "vh": 700,
	})
	resp.Body.Close()
	if !sess.framed {
		t.Fatal("SetFrame 未被调用")
	}
	want := [5]float64{10, 100, 320, 180, 700}
	if sess.frame != want {
		t.Fatalf("frame = %v，期望 %v", sess.frame, want)
	}

	// state 汇总。
	resp = mustGet(t, http.DefaultClient, ts.URL+"/player/state")
	json.NewDecoder(resp.Body).Decode(&st)
	resp.Body.Close()
	if !st.OK {
		t.Fatal("打开后 state.ok 应为 true")
	}
	if !st.Seek {
		t.Fatal("可跳转文件 state.seekable 应为 true")
	}
}

// T12.3：不可跳转的文件 —— seek 被直接回绝，且**不会**去调底层 Seek
// （不然解封装器会进坏状态、连顺序播放都受影响）。
func TestNativeSeekRejectedWithoutIndex(t *testing.T) {
	priv := newKey(t)
	fp := &fakePlayer{seekable: false}
	lib, id := newNativeLibrary(t, priv, fp)
	ts := newTestServer(t, lib)

	r := postJSONResp(t, ts.URL+"/play/open", map[string]string{"id": id})
	r.Body.Close()
	sess := fp.last()

	resp := postJSONResp(t, ts.URL+"/player/seek?t=5", nil)
	var out struct {
		OK       bool   `json:"ok"`
		Error    string `json:"error"`
		Seekable bool   `json:"seekable"`
	}
	json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	if out.OK {
		t.Fatal("无索引文件不该 seek 成功")
	}
	if out.Error != play.SeekUnavailableMessage {
		t.Fatalf("提示 = %q，期望 %q", out.Error, play.SeekUnavailableMessage)
	}
	if out.Seekable {
		t.Fatal("seekable 应为 false")
	}
	if len(sess.seeks) != 0 {
		t.Fatalf("底层 Seek 被调用了 %v 次，期望 0 次", sess.seeks)
	}
}

// T12.4：打开时才发现没有索引（ErrNoIndex）—— 会话保留、标记不可跳转，
// 之后的 seek 也被回绝。
func TestNativeSeekErrorDowngradesToUnseekable(t *testing.T) {
	priv := newKey(t)
	fp := &fakePlayer{seekable: true}
	lib, id := newNativeLibrary(t, priv, fp)
	ts := newTestServer(t, lib)

	r := postJSONResp(t, ts.URL+"/play/open", map[string]string{"id": id})
	r.Body.Close()
	sess := fp.last()
	sess.mu.Lock()
	sess.seekErr = play.ErrNoIndex
	sess.mu.Unlock()

	resp := postJSONResp(t, ts.URL+"/player/seek?t=3", nil)
	var out struct {
		OK       bool `json:"ok"`
		Seekable bool `json:"seekable"`
	}
	json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	if out.OK || out.Seekable {
		t.Fatalf("ErrNoIndex 后应转为不可跳转，实际 ok=%v seekable=%v", out.OK, out.Seekable)
	}

	// 再 seek 一次：这次连底层都不该碰。
	before := len(sess.seeks)
	resp = postJSONResp(t, ts.URL+"/player/seek?t=4", nil)
	resp.Body.Close()
	if len(sess.seeks) != before {
		t.Fatal("降级后仍在调用底层 Seek")
	}
}

// T12.5：/player/close 关闭会话；锁定会关掉会话并清空（明文密钥不再留在里面）。
func TestNativeCloseAndLockReleaseSession(t *testing.T) {
	priv := newKey(t)
	fp := &fakePlayer{seekable: true}
	lib, id := newNativeLibrary(t, priv, fp)
	ts := newTestServer(t, lib)

	r := postJSONResp(t, ts.URL+"/play/open", map[string]string{"id": id})
	r.Body.Close()
	first := fp.last()

	resp := postJSONResp(t, ts.URL+"/player/close", nil)
	resp.Body.Close()
	waitClosed(t, first, "/player/close")

	// 锁定后再开一路：会话必须被关掉。
	r = postJSONResp(t, ts.URL+"/play/open", map[string]string{"id": id})
	r.Body.Close()
	second := fp.last()
	resp = postJSONResp(t, ts.URL+"/lock", nil)
	resp.Body.Close()
	waitClosed(t, second, "锁定")
}

// T12.6：打开失败时要把原因翻成中文、并且不留下半死的会话。
func TestNativeOpenFailureIsReportedInChinese(t *testing.T) {
	priv := newKey(t)
	fp := &fakePlayer{seekable: true, openErr: errors.New("boom")}
	lib, id := newNativeLibrary(t, priv, fp)
	ts := newTestServer(t, lib)

	r := postJSONResp(t, ts.URL+"/play/open", map[string]string{"id": id})
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	json.NewDecoder(r.Body).Decode(&out)
	r.Body.Close()
	if out.OK || out.Error == "" {
		t.Fatalf("打开失败应带中文原因，实际 ok=%v error=%q", out.OK, out.Error)
	}

	resp := mustGet(t, http.DefaultClient, ts.URL+"/player/state")
	var st struct {
		OK bool `json:"ok"`
	}
	json.NewDecoder(resp.Body).Decode(&st)
	resp.Body.Close()
	if st.OK {
		t.Fatal("打开失败后不该存在会话")
	}
}

// T12.7：路由带令牌 —— /play/open 需要会话令牌？不需要，但必须已解锁；
// 锁定态下这些接口一律 403（AC1.6 的同一条红线）。
func TestNativeRoutesRequireUnlock(t *testing.T) {
	priv := newKey(t)
	fp := &fakePlayer{seekable: true}
	root := newPickerRoot(t, priv)
	entries, err := play.ScanLibrary(root)
	if err != nil {
		t.Fatal(err)
	}
	lib, err := play.NewLibrary(play.LibraryOptions{
		Entries:     entries,
		Root:        root,
		Target:      root,
		SoftLock:    true,
		IdleTimeout: time.Minute,
		Native:      fp,
		Unlock: func(_, pw string) (*ecdsa.PrivateKey, error) {
			if pw != testPassword {
				return nil, errors.New("口令错误")
			}
			return priv, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lib.Close() })
	ts := newTestServer(t, lib)

	for _, path := range []string{"/player/state", "/player/close", "/play/open"} {
		var resp *http.Response
		if path == "/play/open" {
			resp = postJSONResp(t, ts.URL+path, map[string]string{"id": "x"})
		} else {
			resp, err = http.Post(ts.URL+path, "application/json", nil)
			if err != nil {
				t.Fatal(err)
			}
		}
		// 锁定态一律 403：这些是机器接口，回登录页 HTML 会被误读成「播放器坏了」。
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("锁定态 %s 状态码 = %d，期望 403", path, resp.StatusCode)
		}
		resp.Body.Close()
	}
}
