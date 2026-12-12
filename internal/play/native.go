package play

// 原生播放面（003 / US12）：把解码与显示交给桌面外壳的原生视图，
// 页面只负责控制条。
//
// 引擎**不** import 任何桌面/ffmpeg 包：这里只定义接口，实现由外壳注入
// （desktop/player）。CLI 形态不注入，于是仍然用浏览器 <video> 播环回流。

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// NativeSession 是一次原生播放会话（由外壳实现）。
type NativeSession interface {
	Play()
	Pause()
	Seek(sec float64) error
	SetVolume(v float64)
	Position() float64
	Duration() float64
	State() string // playing | paused | ended | error
	// Seekable 表示这个文件能否拖动进度（没有索引的容器不能，打开后即可问）。
	Seekable() bool
	Err() string
	// SetFrame 接收**CSS 视口坐标**（左上原点、逻辑像素，vh = CSS 视口高度）。
	// 坐标语义由各后端自己换算：macOS 在实现里做 Cocoa 的 y 翻转，Windows 直接用
	// 左上原点并乘 DPI（004 / §3.5）。引擎不做平台相关的翻转。
	SetFrame(x, y, w, h, vh float64)
	SetHidden(hidden bool)
	Close()
}

// NativePlayer 由外壳注入：引擎把**已解密的流**交给它，明文只留在内存里。
type NativePlayer interface {
	Open(name string, r io.ReaderAt, size int64) (NativeSession, error)
}

// SeekUnavailableMessage 是「这个文件不能拖进度」的中文提示（页面直接显示）。
const SeekUnavailableMessage = "此视频没有索引，无法拖动进度，只能顺序播放"

// ErrNoIndex 表示文件没有跳转索引（外壳的实现可返回它）。
var ErrNoIndex = errors.New("此视频没有索引，无法跳转，只能顺序播放")

// nativeState 是 /player/state 的响应体。
type nativeState struct {
	OK       bool    `json:"ok"`
	State    string  `json:"state"`
	Position float64 `json:"position"`
	Duration float64 `json:"duration"`
	Name     string  `json:"name"`
	Error    string  `json:"error"`
	Seekable bool    `json:"seekable"`
}

func (c *core) nativePlayer() NativePlayer { return c.native }

// isNativeMode 判断是否走原生播放面。
func (c *core) isNativeMode() bool { return c.native != nil }

// openNative 为某个条目打开原生播放会话。r 是已启封的读取器。
//
// ownReader 表示会话接管读取器的生命周期：库模式每次播放都新开一份 Reader，
// 会话结束（关闭/换片/锁定/关停）时必须关掉它，否则文件句柄会一直占用
// （Windows 上表现为密档删不掉、移不走）。单密档模式由 Server 持有 Reader，
// 续播还要复用，因此只借用、不在这里关（由 Server.wipe 负责）。
func (c *core) openNative(id, name string, r io.ReaderAt, size int64, ownReader bool) error {
	np := c.nativePlayer()
	if np == nil {
		return errors.New("当前模式不支持原生播放")
	}
	sess, err := np.Open(name, r, size)
	if err != nil {
		return err
	}
	var closer io.Closer
	if ownReader {
		if cl, ok := r.(io.Closer); ok {
			closer = cl
		}
	}
	c.nativeMu.Lock()
	old := c.nativeSession
	oldCloser := c.nativeCloser
	c.nativeSession = sess
	c.nativeCloser = closer
	c.nativeID = id
	c.nativeName = name
	c.nativeSeekable = sess.Seekable()
	c.nativeMu.Unlock()
	if old != nil {
		old.Close()
	}
	if oldCloser != nil {
		_ = oldCloser.Close()
	}
	return nil
}

// closeNative 关闭当前会话（锁定/退出时调用）。
func (c *core) closeNative() {
	c.nativeMu.Lock()
	sess := c.nativeSession
	closer := c.nativeCloser
	c.nativeSession = nil
	c.nativeCloser = nil
	c.nativeID = ""
	c.nativeMu.Unlock()
	if sess != nil {
		sess.Close()
	}
	if closer != nil {
		_ = closer.Close()
	}
}

func (c *core) currentNative() (NativeSession, string) {
	c.nativeMu.Lock()
	defer c.nativeMu.Unlock()
	return c.nativeSession, c.nativeName
}

// handlePlayerAPI 处理 /player/* 的控制请求（全部要求已解锁）。
func (c *core) handlePlayerAPI(w http.ResponseWriter, r *http.Request) {
	writeNoCacheHeaders(w)
	action := strings.TrimPrefix(r.URL.Path, "/player/")

	switch action {
	case "state":
		sess, name := c.currentNative()
		st := nativeState{OK: sess != nil, Name: name}
		if sess != nil {
			st.State = sess.State()
			st.Position = sess.Position()
			st.Duration = sess.Duration()
			st.Error = sess.Err()
		}
		c.nativeMu.Lock()
		st.Seekable = c.nativeSeekable
		c.nativeMu.Unlock()
		writeJSON(w, st)
		return
	case "rect":
		var body struct {
			X, Y, W, H, VH float64
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "参数错误", http.StatusBadRequest)
			return
		}
		if sess, _ := c.currentNative(); sess != nil {
			// 原样转交 CSS 坐标（左上原点）；翻转只发生在 macOS 后端（004 / T6.1）。
			sess.SetFrame(body.X, body.Y, body.W, body.H, body.VH)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	case "close":
		c.closeNative()
		w.WriteHeader(http.StatusNoContent)
		return
	}

	sess, _ := c.currentNative()
	if sess == nil {
		http.Error(w, "没有正在播放的会话", http.StatusConflict)
		return
	}
	switch action {
	case "play":
		sess.Play()
	case "pause":
		sess.Pause()
	case "volume":
		v, err := strconv.ParseFloat(r.URL.Query().Get("v"), 64)
		if err != nil {
			http.Error(w, "参数错误", http.StatusBadRequest)
			return
		}
		sess.SetVolume(v)
	case "seek":
		// 打开时就已知不可跳转的文件：直接回绝，不要真去 seek ——
		// 失败会让底层解封装器进入坏状态，连顺序播放都受影响。
		c.nativeMu.Lock()
		canSeek := c.nativeSeekable
		c.nativeMu.Unlock()
		if !canSeek {
			writeJSON(w, map[string]any{"ok": false, "error": SeekUnavailableMessage, "seekable": false})
			return
		}
		sec, err := strconv.ParseFloat(r.URL.Query().Get("t"), 64)
		if err != nil {
			http.Error(w, "参数错误", http.StatusBadRequest)
			return
		}
		if err := sess.Seek(sec); err != nil {
			c.nativeMu.Lock()
			if errors.Is(err, ErrNoIndex) {
				c.nativeSeekable = false
			}
			c.nativeMu.Unlock()
			if errors.Is(err, ErrNoIndex) {
				writeJSON(w, map[string]any{"ok": false, "error": "此视频没有索引，无法拖动进度，只能顺序播放", "seekable": false})
				return
			}
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
	default:
		http.NotFound(w, r)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

// isNativeAPI 报告路径是否是原生播放的「机器接口」（不是给人看的页面）。
// 锁定态下这些接口一律 403，而不是回登录页 HTML。
func isNativeAPI(p string) bool {
	return strings.HasPrefix(p, "/player/") || p == "/play/open"
}
