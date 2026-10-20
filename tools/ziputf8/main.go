// Command ziputf8 给 zip 里的文件名补上「UTF-8」标志位（general purpose bit 11）。
//
// 为什么需要：macOS 的 ditto 打包时把 UTF-8 字节原样写进文件名，却不置位 bit 11。
// 于是 macOS 的「归档实用工具」能正确显示中文名，而 Info-ZIP 的 unzip 会按 CP437
// 解释这些字节 → 解出来是 `许?/`、`说??.txt` 这种乱码。
//
// 做法只改标志位，不动文件名与偏移：本地文件头偏移 6、中央目录记录偏移 8 的
// 「通用标志」低字节。名字本身必须是合法 UTF-8 才置位（否则保持原样，避免把
// 真正的 CP437 名字标错）。
//
// 用法：ziputf8 <file.zip>
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"unicode/utf8"
)

const flagUTF8 = 1 << 11

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "用法: ziputf8 <file.zip>")
		os.Exit(2)
	}
	n, err := fixFile(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "ziputf8:", err)
		os.Exit(1)
	}
	fmt.Printf("▶ 已为 %d 个文件名置 UTF-8 标志：%s\n", n, os.Args[1])
}

// fixFile 就地修一个 zip；返回被置位的条目数。
func fixFile(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	n, err := fix(b)
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, nil
	}
	st, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return n, os.WriteFile(path, b, st.Mode().Perm())
}

// fix 在内存里改 zip 字节；抽出来便于单测。
func fix(b []byte) (int, error) {
	cd, cdCount, err := findCentralDirectory(b)
	if err != nil {
		return 0, err
	}
	fixed := 0
	off := cd
	for i := 0; i < cdCount; i++ {
		if off+46 > len(b) || binary.LittleEndian.Uint32(b[off:]) != 0x02014b50 {
			return fixed, fmt.Errorf("中央目录第 %d 条记录损坏（偏移 %d）", i, off)
		}
		flags := binary.LittleEndian.Uint16(b[off+8:])
		nameLen := int(binary.LittleEndian.Uint16(b[off+28:]))
		extraLen := int(binary.LittleEndian.Uint16(b[off+30:]))
		commentLen := int(binary.LittleEndian.Uint16(b[off+32:]))
		name := b[off+46 : off+46+nameLen]
		local := int(binary.LittleEndian.Uint32(b[off+42:]))

		if needsUTF8(flags, name) {
			binary.LittleEndian.PutUint16(b[off+8:], flags|flagUTF8)
			if local+8 <= len(b) && binary.LittleEndian.Uint32(b[local:]) == 0x04034b50 {
				lf := binary.LittleEndian.Uint16(b[local+6:])
				binary.LittleEndian.PutUint16(b[local+6:], lf|flagUTF8)
			}
			fixed++
		}
		off += 46 + nameLen + extraLen + commentLen
	}
	return fixed, nil
}

// needsUTF8：名字含非 ASCII 且是合法 UTF-8 时才置位；已置位的跳过。
func needsUTF8(flags uint16, name []byte) bool {
	if flags&flagUTF8 != 0 {
		return false
	}
	ascii := true
	for _, c := range name {
		if c >= 0x80 {
			ascii = false
			break
		}
	}
	return !ascii && utf8.Valid(name)
}

// findCentralDirectory 从 EOCD 找到中央目录起点与条目数。
func findCentralDirectory(b []byte) (int, int, error) {
	if len(b) < 22 {
		return 0, 0, fmt.Errorf("不是 zip：文件太短")
	}
	// EOCD 在末尾，最多带 65535 字节注释。
	limit := len(b) - 22
	start := limit - 65535
	if start < 0 {
		start = 0
	}
	for i := limit; i >= start; i-- {
		if !bytes.Equal(b[i:i+4], []byte{'P', 'K', 5, 6}) {
			continue
		}
		count := int(binary.LittleEndian.Uint16(b[i+10:]))
		off := int(binary.LittleEndian.Uint32(b[i+16:]))
		if off < 0 || off+4 > len(b) || binary.LittleEndian.Uint32(b[off:]) != 0x02014b50 {
			return 0, 0, fmt.Errorf("中央目录偏移无效（%d）", off)
		}
		return off, count, nil
	}
	return 0, 0, fmt.Errorf("找不到中央目录（不是 zip，或不是单卷）")
}
