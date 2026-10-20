package vault

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
)

// ErrUnsupportedContainer 表示文件不是白名单容器（mp4 / mov / webm / mkv / avi / flv）。
var ErrUnsupportedContainer = errors.New("不支持的视频容器：仅支持 mp4、mov、webm、mkv、avi、flv")

// sniffLen 是嗅探容器所需的字节数（足以覆盖 ftyp brand 与 EBML DocType）。
const sniffLen = 512

// DetectContainer 依据明文头部字节判断容器类型，返回头部提示常量与可读名称。
//
// mp4 / mov：ISO BMFF，以 `ftyp` box 起始；major_brand = "qt  " 视为 mov。
// webm / mkv：EBML，以 1A 45 DF A3 起始，靠 DocType "webm" / "matroska" 区分。
// avi：RIFF，以 "RIFF"...."AVI " 起始。
// flv：以 "FLV" + 版本字节起始。
//
// 1.0.0 起 mkv / avi / flv 也进白名单：桌面外壳用内嵌 ffmpeg 解码，
// 不再受浏览器容器/编码支持限制（见 specs/003）。
func DetectContainer(head []byte) (hint byte, name string, err error) {
	if len(head) >= 12 && bytes.Equal(head[4:8], []byte("ftyp")) {
		brand := string(head[8:12])
		if brand == "qt  " {
			return ContainerMOV, "mov", nil
		}
		return ContainerMP4, "mp4", nil
	}
	if len(head) >= 4 && bytes.Equal(head[0:4], []byte{0x1A, 0x45, 0xDF, 0xA3}) {
		if bytes.Contains(head, []byte("webm")) && !bytes.Contains(head, []byte("matroska")) {
			return ContainerWebM, "webm", nil
		}
		if bytes.Contains(head, []byte("matroska")) {
			return ContainerMKV, "mkv", nil
		}
		return 0, "", fmt.Errorf("%w: 未知 EBML 文档类型", ErrUnsupportedContainer)
	}
	// RIFF 容器：AVI 的 FourCC 在偏移 8。
	if len(head) >= 12 && bytes.Equal(head[0:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("AVI ")) {
		return ContainerAVI, "avi", nil
	}
	// FLV：'F''L''V' + version(1) + flags(1) + dataoffset(4)
	if len(head) >= 4 && bytes.Equal(head[0:3], []byte("FLV")) && head[3] == 1 {
		return ContainerFLV, "flv", nil
	}
	return 0, "", ErrUnsupportedContainer
}

// DetectFileContainer 读取文件头部并判断容器类型（目录遍历时用它筛出视频）。
func DetectFileContainer(path string) (hint byte, name string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()

	head := make([]byte, sniffLen)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return 0, "", err
	}
	return DetectContainer(head[:n])
}

// ContainerContentType 返回容器对应的 MIME 类型（播放服务的 fallback）。
func ContainerContentType(hint byte) string {
	switch hint {
	case ContainerMP4:
		return "video/mp4"
	case ContainerMOV:
		return "video/quicktime"
	case ContainerWebM:
		return "video/webm"
	case ContainerMKV:
		return "video/x-matroska"
	case ContainerAVI:
		return "video/x-msvideo"
	case ContainerFLV:
		return "video/x-flv"
	}
	return "application/octet-stream"
}

// SniffContentType 优先按解密后明文首字节嗅探（plan.md §6），失败才回退到头部提示。
func SniffContentType(plainHead []byte, fallbackHint byte) string {
	if hint, _, err := DetectContainer(plainHead); err == nil {
		return ContainerContentType(hint)
	}
	return ContainerContentType(fallbackHint)
}
