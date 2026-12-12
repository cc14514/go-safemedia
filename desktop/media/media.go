// Package media 用内嵌的最小 LGPL ffmpeg 解封装 + 解码密档里的视频（003 / US12）。
//
// 为什么不用浏览器的 <video>：WKWebView（桌面外壳的引擎）只认 mp4/mov/webm，
// 对 mkv 直接 NotSupportedError；Chrome 也救不了 avi/flv 里的老编码（Xvid、Sorenson…）。
// 内嵌解码器是唯一能覆盖用户真实收藏的路径，而它只需要 ffmpeg 的 libav*。
//
// 明文红线：输入的 io.ReaderAt 通常是 vault.Reader —— 解密只发生在内存里，
// 帧数据也只在本进程内存中交给显示层，不落盘、不经过 127.0.0.1。
//
// 平台差异只在 cgo 的 include/链接参数：darwin 见 link_darwin.go，Windows 见
// link_windows.go（004 / M2）。解码逻辑本身两端共用同一份代码。
package media

/*
#include <stdlib.h>
#include <libavformat/avformat.h>
#include <libavcodec/avcodec.h>
#include <libavutil/avutil.h>
#include <libavutil/channel_layout.h>
#include <libavutil/imgutils.h>
#include <libswresample/swresample.h>
#include <libswscale/swscale.h>
#include "media.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"
)

// 输出参数：音频统一成 48 kHz / 立体声 / S16LE（显示层要的是 CMSampleBuffer）。
const (
	OutSampleRate = 48000
	OutChannels   = 2
	OutBytesPerFr = OutChannels * 2
)

// Info 是解封装得到的基本信息。
type Info struct {
	Duration   float64 // 秒；未知为 0
	Width      int
	Height     int
	VideoCodec string
	AudioCodec string
	HasVideo   bool
	HasAudio   bool
}

// VideoFrame 是一帧 BGRA 画面。
//
// Data 指向解码器内部复用的缓冲区：**只在下次调用 Next 之前有效**，
// 调用方要留存必须自己拷贝。
type VideoFrame struct {
	Data   []byte
	W, H   int
	Stride int
	PTS    float64 // 秒
	Dur    float64 // 秒
}

// AudioChunk 是一段 S16LE 交错立体声。
type AudioChunk struct {
	Data   []byte
	Frames int // 采样帧数（每帧 2 声道）
	PTS    float64
}

// Packet 是 Next 的返回值：一次只带一路数据（或 EOF 错误）。
type Packet struct {
	Video *VideoFrame
	Audio *AudioChunk
}

// ErrUnsupported 表示容器/编码不认识（不是读错）。
var ErrUnsupported = errors.New("无法识别的视频容器或编码")

// ErrNoIndex 表示这个文件没有可用的跳转索引（常见于某些 mkv 缺少 Cues）。
// 此时只能顺序播放：引擎要把「不能拖动进度」如实告诉用户，而不是假装跳转成功。
var ErrNoIndex = errors.New("此视频没有索引，无法跳转，只能从头顺序播放")

type readerState struct {
	r    io.ReaderAt
	size int64
	off  int64
	mu   sync.Mutex
}

var (
	readers    sync.Map // int64 -> *readerState
	nextHandle atomic.Int64
)

//export sm_read
func sm_read(opaque unsafe.Pointer, buf *C.uint8_t, size C.int) C.int {
	st, ok := lookup(opaque)
	if !ok || size <= 0 {
		return -1
	}
	st.mu.Lock()
	off := st.off
	st.mu.Unlock()

	dst := unsafe.Slice((*byte)(unsafe.Pointer(buf)), int(size))
	n, err := st.r.ReadAt(dst, off)
	if n > 0 {
		st.mu.Lock()
		st.off = off + int64(n)
		st.mu.Unlock()
		return C.int(n)
	}
	if err == io.EOF || errors.Is(err, io.EOF) {
		return C.sm_averror_eof()
	}
	if err == nil {
		return C.sm_averror_eof()
	}
	return C.sm_averror_io()
}

//export sm_seek
func sm_seek(opaque unsafe.Pointer, off C.int64_t, whence C.int) C.int64_t {
	st, ok := lookup(opaque)
	if !ok {
		return -1
	}
	w := int(whence) &^ C.AVSEEK_FORCE
	if w == C.AVSEEK_SIZE {
		return C.int64_t(st.size)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	switch w {
	case 0: // SEEK_SET
		st.off = int64(off)
	case 1: // SEEK_CUR
		st.off += int64(off)
	case 2: // SEEK_END
		st.off = st.size + int64(off)
	default:
		return -1
	}
	if st.off < 0 {
		st.off = 0
	}
	if st.off > st.size {
		st.off = st.size
	}
	return C.int64_t(st.off)
}

func lookup(opaque unsafe.Pointer) (*readerState, bool) {
	h := int64(uintptr(opaque))
	v, ok := readers.Load(h)
	if !ok {
		return nil, false
	}
	return v.(*readerState), true
}

// Decoder 是解封装 + 解码器。非并发安全：由播放循环单 goroutine 使用。
type Decoder struct {
	handle int64
	st     *readerState

	fmt     *C.AVFormatContext
	pb      *C.AVIOContext
	vc      *C.AVCodecContext
	ac      *C.AVCodecContext
	pkt     *C.AVPacket
	frame   *C.AVFrame
	vStream C.int
	aStream C.int

	sws      *C.struct_SwsContext
	srcW     int
	srcH     int
	srcFmt   C.enum_AVPixelFormat
	srcRange C.int
	swr      *C.SwrContext

	vbuf    unsafe.Pointer // C 内存：sws_scale 的输出（Go 内存不能交给它写）
	vbufCap int
	abuf    unsafe.Pointer
	abufCap int

	vq []VideoFrame
	aq []AudioChunk

	eof   bool
	dirty bool

	lastAudioPTS float64
	audPTSSet    bool

	info Info
	err  error
}

// Open 在给定的随机读取器上打开一个视频容器。size 是明文字节数。
// Version 返回内嵌 libavcodec 的版本号（形如 61.19.100）。
//
// 它同时是一次「动态库能不能加载」的验证：调用它就必须先由 dyld 解析
// 包内的 @rpath dylib，所以打包后的 .app 可用 SAFEMEDIA_SELFTEST 做启动自检。
func Version() string { return C.GoString(C.av_version_info()) }

func Open(r io.ReaderAt, size int64) (*Decoder, error) {
	if r == nil || size <= 0 {
		return nil, fmt.Errorf("media: 空的输入")
	}
	d := &Decoder{handle: nextHandle.Add(1)}
	d.st = &readerState{r: r, size: size}
	readers.Store(d.handle, d.st)
	ok := false
	defer func() {
		if !ok {
			d.Close()
		}
	}()
	if err := d.init(); err != nil {
		return nil, err
	}
	ok = true
	return d, nil
}

// init 建立解封装器、选择音视频流、打开解码器。
// Open 与 reset（跳转失败后重建）共用这一段。
func (d *Decoder) init() error {
	// 句柄由调用方持有：这里只重建解封装器与解码器。
	var cerr C.int
	d.pb = C.sm_avio_new(C.sm_handle(C.int64_t(d.handle)), &cerr)
	if d.pb == nil {
		return fmt.Errorf("media: 无法创建读取上下文（%d）", int(cerr))
	}

	d.fmt = C.avformat_alloc_context()
	if d.fmt == nil {
		return fmt.Errorf("media: 内存不足")
	}
	d.fmt.pb = d.pb
	d.fmt.flags |= C.AVFMT_FLAG_CUSTOM_IO

	if ret := C.avformat_open_input(&d.fmt, nil, nil, nil); ret < 0 {
		d.fmt = nil
		return fmt.Errorf("%w（打开失败：%s）", ErrUnsupported, errString(int(ret)))
	}
	if ret := C.avformat_find_stream_info(d.fmt, nil); ret < 0 {
		return fmt.Errorf("%w（读取流信息失败：%s）", ErrUnsupported, errString(int(ret)))
	}

	var vcodec *C.AVCodec
	d.vStream = C.av_find_best_stream(d.fmt, C.AVMEDIA_TYPE_VIDEO, -1, -1, &vcodec, 0)
	d.aStream = C.av_find_best_stream(d.fmt, C.AVMEDIA_TYPE_AUDIO, -1, -1, nil, 0)
	if d.vStream < 0 && d.aStream < 0 {
		return fmt.Errorf("%w：没有可解码的音视频轨", ErrUnsupported)
	}

	if d.vStream >= 0 && vcodec != nil {
		d.vc = C.avcodec_alloc_context3(vcodec)
		if d.vc == nil {
			return fmt.Errorf("media: 无法分配视频解码器")
		}
		st := d.stream(d.vStream)
		if C.avcodec_parameters_to_context(d.vc, st.codecpar) < 0 {
			return fmt.Errorf("media: 视频参数不可用")
		}
		if ret := C.avcodec_open2(d.vc, vcodec, nil); ret < 0 {
			return fmt.Errorf("%w（视频解码器打不开：%s）", ErrUnsupported, errString(int(ret)))
		}
		d.info.HasVideo = true
		d.info.Width = int(st.codecpar.width)
		d.info.Height = int(st.codecpar.height)
		d.info.VideoCodec = C.GoString(C.avcodec_get_name(st.codecpar.codec_id))
	}

	if d.aStream >= 0 {
		st := d.stream(d.aStream)
		acodec := C.avcodec_find_decoder(st.codecpar.codec_id)
		if acodec != nil {
			d.ac = C.avcodec_alloc_context3(acodec)
			if d.ac != nil {
				if C.avcodec_parameters_to_context(d.ac, st.codecpar) >= 0 && C.avcodec_open2(d.ac, acodec, nil) >= 0 {
					if err := d.initResampler(); err == nil {
						d.info.HasAudio = true
						d.info.AudioCodec = C.GoString(C.avcodec_get_name(st.codecpar.codec_id))
					}
				}
			}
		}
	}

	d.info.Duration = d.durationSeconds()
	d.pkt = C.av_packet_alloc()
	d.frame = C.av_frame_alloc()
	if d.pkt == nil || d.frame == nil {
		return fmt.Errorf("media: 内存不足")
	}
	return nil
}

func (d *Decoder) durationSeconds() float64 {
	if d.fmt == nil {
		return 0
	}
	if d.fmt.duration > 0 {
		return float64(d.fmt.duration) / float64(C.AV_TIME_BASE)
	}
	best := 0.0
	for i := C.int(0); i < C.int(d.fmt.nb_streams); i++ {
		st := d.stream(i)
		if st == nil || st.duration <= 0 {
			continue
		}
		if s := float64(st.duration) * avQ2D(st.time_base); s > best {
			best = s
		}
	}
	return best
}

// Info 返回解封装得到的基本信息。
func (d *Decoder) Info() Info { return d.info }

// Next 取出下一帧（视频或音频）。结束时返回 io.EOF。
func (d *Decoder) Next() (Packet, error) {
	for {
		if len(d.vq) > 0 {
			f := d.vq[0]
			d.vq = d.vq[1:]
			return Packet{Video: &f}, nil
		}
		if len(d.aq) > 0 {
			a := d.aq[0]
			d.aq = d.aq[1:]
			return Packet{Audio: &a}, nil
		}
		if d.err != nil {
			return Packet{}, d.err
		}
		if d.eof {
			return Packet{}, io.EOF
		}
		if d.fmt == nil || d.pkt == nil {
			return Packet{}, io.EOF
		}
		ret := C.av_read_frame(d.fmt, d.pkt)
		if ret < 0 {
			if C.sm_is_eof(ret) != 0 {
				d.eof = true
				d.drainDecoders()
				continue
			}
			d.err = fmt.Errorf("media: 读取失败（%s）", errString(int(ret)))
			return Packet{}, d.err
		}
		idx := d.pkt.stream_index
		switch {
		case d.vc != nil && idx == d.vStream:
			d.decodeVideo()
		case d.ac != nil && idx == d.aStream:
			d.decodeAudio()
		}
		C.av_packet_unref(d.pkt)
	}
}

// ProbeSeekableFile 用一次性解码器探测「这个文件能不能拖进度」，
// 不会扰动调用方正在用的解码器（跳转失败会破坏 demuxer 状态）。
func ProbeSeekableFile(r io.ReaderAt, size int64) bool {
	d, err := Open(r, size)
	if err != nil {
		return false
	}
	defer d.Close()
	return d.ProbeSeekable()
}

// ProbeSeekable 探测能否跳转（用于打开后立刻决定进度条是否可用）：
// 往中间跳一次再跳回 0。有索引时只是读一个 cluster，很快；
// 没有 Cues 的 mkv 会立刻失败，于是不必等用户拖了才报错。
// flv 没有全局索引，av_seek_frame 不报错却把位置留在开头（下一帧 PTS 仍是 0），
// 直接按容器判定为不可跳转。
func (d *Decoder) ProbeSeekable() bool {
	if d.fmt == nil {
		return false
	}
	if d.info.Duration <= 0 {
		return false
	}
	if strings.HasPrefix(d.formatName(), "flv") {
		return false
	}
	mid := d.info.Duration / 2
	ok := true
	if err := d.Seek(mid); err != nil {
		ok = false
	}
	// 无论探测结果如何都要回到开头：调用方可能拿这个解码器直接开播。
	if err := d.Seek(0); err != nil {
		ok = false
	}
	return ok
}

// formatName 返回解封装器名字（flv、matroska,webm、avi、mov,mp4,m4a,3gp,3g2,mj2 …）。
func (d *Decoder) formatName() string {
	if d.fmt == nil || d.fmt.iformat == nil || d.fmt.iformat.name == nil {
		return ""
	}
	return C.GoString(d.fmt.iformat.name)
}

// reset 重建解封装器与解码器（保留 handle 与读取器），用于跳转失败后的恢复。
func (d *Decoder) reset() error {
	if d.vc != nil {
		C.avcodec_free_context(&d.vc)
	}
	if d.ac != nil {
		C.avcodec_free_context(&d.ac)
	}
	if d.sws != nil {
		C.sws_freeContext(d.sws)
		d.sws = nil
	}
	if d.swr != nil {
		C.swr_free(&d.swr)
		d.swr = nil
	}
	if d.pkt != nil {
		C.av_packet_free(&d.pkt)
	}
	if d.frame != nil {
		C.av_frame_free(&d.frame)
	}
	if d.fmt != nil {
		C.avformat_close_input(&d.fmt)
		d.fmt = nil
	}
	if d.pb != nil {
		C.sm_avio_release(d.pb)
		d.pb = nil
	}
	d.st.mu.Lock()
	d.st.off = 0
	d.st.mu.Unlock()
	d.vq = d.vq[:0]
	d.aq = d.aq[:0]
	d.eof = false
	d.err = nil
	d.audPTSSet = false
	d.info = Info{}
	return d.init()
}

// Seek 跳到指定秒数（关键帧对齐，向前回退）。
func (d *Decoder) Seek(sec float64) error {
	if d.fmt == nil {
		return io.EOF
	}
	if sec < 0 {
		sec = 0
	}
	tb := C.AVRational{num: 1, den: 1000}
	idx := d.vStream
	if idx < 0 {
		idx = d.aStream
	}
	if idx < 0 {
		return nil
	}
	if idx == d.vStream {
		tb = d.stream(idx).time_base
	} else {
		tb = d.stream(idx).time_base
	}
	ts := int64(sec / avQ2D(tb))
	if sec == 0 {
		ts = 0
	}
	if ret := C.av_seek_frame(d.fmt, idx, C.int64_t(ts), C.AVSEEK_FLAG_BACKWARD); ret < 0 {
		// 没有 Cues 的 mkv 等文件就是在这里失败：ffmpeg 无从定位。
		// 失败会把 demuxer 留在半坏状态（后续 av_read_frame 直接返回 EOF），
		// 所以必须重建，否则「拖一下进度条」就再也播不了。
		if rerr := d.reset(); rerr != nil {
			return rerr
		}
		return fmt.Errorf("%w（%s）", ErrNoIndex, errString(int(ret)))
	}
	if d.vc != nil {
		C.avcodec_flush_buffers(d.vc)
	}
	if d.ac != nil {
		C.avcodec_flush_buffers(d.ac)
	}
	d.vq = d.vq[:0]
	d.aq = d.aq[:0]
	d.eof = false
	d.err = nil
	d.audPTSSet = false
	// 音频重采样器内部有历史样本，跳转后必须重置，否则会有拖尾/错位。
	d.reinitResampler()
	return nil
}

// Close 释放解码器与 C 侧资源。
func (d *Decoder) Close() {
	if d.vc != nil {
		C.avcodec_free_context(&d.vc)
	}
	if d.ac != nil {
		C.avcodec_free_context(&d.ac)
	}
	if d.sws != nil {
		C.sws_freeContext(d.sws)
		d.sws = nil
	}
	if d.swr != nil {
		C.swr_free(&d.swr)
	}
	if d.pkt != nil {
		C.av_packet_free(&d.pkt)
	}
	if d.frame != nil {
		C.av_frame_free(&d.frame)
	}
	if d.fmt != nil {
		C.avformat_close_input(&d.fmt)
	}
	if d.pb != nil {
		C.sm_avio_release(d.pb)
		d.pb = nil
	}
	if d.handle != 0 {
		readers.Delete(d.handle)
		d.handle = 0
	}
	d.vq = nil
	d.aq = nil
	if d.vbuf != nil {
		C.free(d.vbuf)
		d.vbuf, d.vbufCap = nil, 0
	}
	if d.abuf != nil {
		C.free(d.abuf)
		d.abuf, d.abufCap = nil, 0
	}
}

// ---- 内部 ----

func (d *Decoder) initResampler() error {
	var outCh C.AVChannelLayout
	C.av_channel_layout_default(&outCh, OutChannels)
	defer C.av_channel_layout_uninit(&outCh)

	var swr *C.SwrContext
	ret := C.swr_alloc_set_opts2(&swr,
		&outCh, C.AV_SAMPLE_FMT_S16, OutSampleRate,
		&d.ac.ch_layout, d.ac.sample_fmt, d.ac.sample_rate,
		0, nil)
	if ret < 0 || swr == nil {
		return fmt.Errorf("media: 无法创建重采样器（%s）", errString(int(ret)))
	}
	if ret := C.swr_init(swr); ret < 0 {
		C.swr_free(&swr)
		return fmt.Errorf("media: 重采样器初始化失败（%s）", errString(int(ret)))
	}
	d.swr = swr
	return nil
}

func (d *Decoder) reinitResampler() {
	if d.ac == nil {
		return
	}
	if d.swr != nil {
		C.swr_free(&d.swr)
	}
	_ = d.initResampler()
}

func (d *Decoder) drainDecoders() {
	if d.vc != nil {
		C.avcodec_send_packet(d.vc, nil)
		d.receive(d.vc)
	}
	if d.ac != nil {
		C.avcodec_send_packet(d.ac, nil)
		d.receive(d.ac)
	}
}

func (d *Decoder) decodeVideo() {
	if d.vc == nil {
		return
	}
	if ret := C.avcodec_send_packet(d.vc, d.pkt); ret < 0 && C.sm_is_eagain(ret) == 0 {
		return
	}
	d.receive(d.vc)
}

func (d *Decoder) decodeAudio() {
	if d.ac == nil || d.swr == nil {
		return
	}
	if ret := C.avcodec_send_packet(d.ac, d.pkt); ret < 0 && C.sm_is_eagain(ret) == 0 {
		return
	}
	d.receive(d.ac)
}

func (d *Decoder) receive(cc *C.AVCodecContext) {
	for {
		if ret := C.avcodec_receive_frame(cc, d.frame); ret < 0 {
			return
		}
		if cc == d.vc {
			d.handleVideoFrame()
		} else {
			d.handleAudioFrame()
		}
		C.av_frame_unref(d.frame)
	}
}

func (d *Decoder) handleVideoFrame() {
	w := int(d.frame.width)
	h := int(d.frame.height)
	if w <= 0 || h <= 0 {
		return
	}
	pixFmt := C.enum_AVPixelFormat(d.frame.format)
	if d.sws == nil || w != d.srcW || h != d.srcH || pixFmt != d.srcFmt || C.int(d.frame.color_range) != d.srcRange {
		if d.sws != nil {
			C.sws_freeContext(d.sws)
		}
		d.sws = C.sws_getContext(
			C.int(w), C.int(h), pixFmt,
			C.int(w), C.int(h), C.AV_PIX_FMT_BGRA,
			C.SWS_BILINEAR, nil, nil, nil)
		d.srcW, d.srcH, d.srcFmt, d.srcRange = w, h, pixFmt, C.int(d.frame.color_range)
		if d.sws == nil {
			return
		}
	}
	need := w * h * 4
	if !ensureCBuf(&d.vbuf, &d.vbufCap, need) {
		return
	}
	buf := unsafe.Slice((*byte)(d.vbuf), need)

	dst := [4]*C.uint8_t{(*C.uint8_t)(d.vbuf), nil, nil, nil}
	stride := [4]C.int{C.int(w * 4), 0, 0, 0}
	C.sws_scale(d.sws,
		(**C.uint8_t)(unsafe.Pointer(&d.frame.data[0])),
		(*C.int)(unsafe.Pointer(&d.frame.linesize[0])),
		0, C.int(h),
		&dst[0],
		&stride[0])

	st := d.stream(d.vStream)
	pts := float64(0)
	if d.frame.best_effort_timestamp != C.int64_t(C.AV_NOPTS_VALUE) {
		pts = float64(d.frame.best_effort_timestamp) * avQ2D(st.time_base)
	}
	dur := 1.0 / 30
	if d.frame.duration > 0 {
		dur = float64(d.frame.duration) * avQ2D(st.time_base)
	} else if st != nil && st.avg_frame_rate.den > 0 {
		dur = 1 / avQ2D(st.avg_frame_rate)
	}
	d.vq = append(d.vq, VideoFrame{Data: buf, W: w, H: h, Stride: w * 4, PTS: pts, Dur: dur})
}

func (d *Decoder) handleAudioFrame() {
	nb := int(d.frame.nb_samples)
	if nb <= 0 || d.swr == nil {
		return
	}
	outCount := int(C.swr_get_out_samples(d.swr, C.int(nb)))
	if outCount <= 0 {
		outCount = nb + 256
	}
	need := outCount * OutBytesPerFr
	if !ensureCBuf(&d.abuf, &d.abufCap, need) {
		return
	}
	out := (*C.uint8_t)(d.abuf)
	n := C.swr_convert(d.swr, &out, C.int(outCount), d.frame.extended_data, C.int(nb))
	if n <= 0 {
		return
	}
	frames := int(n)
	data := unsafe.Slice((*byte)(d.abuf), frames*OutBytesPerFr)

	st := d.stream(d.aStream)
	pts := float64(0)
	ok := false
	if d.frame.best_effort_timestamp != C.int64_t(C.AV_NOPTS_VALUE) {
		pts = float64(d.frame.best_effort_timestamp) * avQ2D(st.time_base)
		ok = true
	}
	if !ok {
		if d.audPTSSet {
			pts = d.lastAudioPTS + float64(frames)/OutSampleRate
		} else {
			pts = 0
		}
	}
	d.lastAudioPTS = pts
	d.audPTSSet = true

	d.aq = append(d.aq, AudioChunk{Data: data, Frames: frames, PTS: pts})
}

// stream 安全取第 i 条流（cgo 里 AVFormatContext.streams 是 **AVStream）。
func (d *Decoder) stream(i C.int) *C.AVStream {
	if d.fmt == nil || i < 0 || int(i) >= int(d.fmt.nb_streams) {
		return nil
	}
	return unsafe.Slice(d.fmt.streams, int(d.fmt.nb_streams))[i]
}

// ensureCBuf 保证 *p 至少有 need 字节的 C 内存（供 ffmpeg 直接写入）。
func ensureCBuf(p *unsafe.Pointer, capacity *int, need int) bool {
	if *p != nil && *capacity >= need {
		return true
	}
	if *p != nil {
		C.free(*p)
		*p = nil
		*capacity = 0
	}
	np := C.malloc(C.size_t(need))
	if np == nil {
		return false
	}
	*p = np
	*capacity = need
	return true
}

func avQ2D(r C.AVRational) float64 {
	if r.den == 0 {
		return 0
	}
	return float64(r.num) / float64(r.den)
}

func errString(code int) string {
	var buf [256]C.char
	C.sm_strerror(C.int(code), &buf[0], C.int(len(buf)))
	return C.GoString(&buf[0])
}
