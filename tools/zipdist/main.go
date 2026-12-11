// Command zipdist 把目录打成 zip（保留顶层目录名），文件名按 UTF-8 写入。
//
// 为什么不用系统 zip/ditto：发行包里有中文文件名（说明.txt、许可/），必须保证
// zip 头里的「UTF-8 标志位」（general purpose bit 11）置位，GNU unzip 才不会按
// CP437 解成乱码。Go 的 archive/zip 对非 ASCII 名会自动置位，且条目分隔符固定
// 是 `/`，不受打包机器（macOS/Linux/Windows）影响。
//
// 用法：zipdist <目录> <输出.zip>
package main

import (
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "用法: zipdist <目录> <输出.zip>")
		os.Exit(2)
	}
	if err := zipDir(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "zipdist:", err)
		os.Exit(1)
	}
	fmt.Printf("▶ 已打包：%s\n", os.Args[2])
}

// zipDir 把 src 打成一个 zip，包内保留 src 的目录名（与 ditto --keepParent 一致）。
func zipDir(src, out string) error {
	src = filepath.Clean(src)
	parent, base := filepath.Dir(src), filepath.Base(src)
	if base == "." || base == string(filepath.Separator) {
		return fmt.Errorf("无效目录：%s", src)
	}

	f, err := os.Create(out)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	walkErr := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(parent, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if d.IsDir() {
			hdr.Name += "/"
		} else {
			hdr.Method = zip.Deflate
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(w, in)
		closeErr := in.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	if walkErr != nil {
		zw.Close()
		f.Close()
		return walkErr
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
