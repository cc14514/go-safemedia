#!/bin/sh
# 把 .sdk/ffmpeg 的动态库装进 .app，并把所有依赖改成 @rpath。
#
# 为什么必须做：ffmpeg 默认把「安装路径」写成绝对路径（本机是
# /Users/apple/.../.sdk/ffmpeg/lib/libavcodec.61.dylib）。只把 dylib 拷进包内
# 是不够的——可执行文件与库之间仍按绝对路径互相引用，换台机器就 dyld 找不到。
# 这里统一改成 @rpath/<soname>，并在可执行文件上只留
# @executable_path/../Frameworks 这一条 rpath（发行包里不残留构建机路径）。
#
# 用法：tools/ffmpeg-sdk/bundle.sh <app 路径>

set -eu

APP="${1:?用法: bundle.sh <safemedia.app>}"
APP_VERSION="${APP_VERSION:-}"
SDK="$(cd "$(dirname "$0")/../.." && pwd)/.sdk/ffmpeg"
FW="$APP/Contents/Frameworks"
BIN="$APP/Contents/MacOS/safemedia"

test -d "$SDK/lib" || { echo "缺少 $SDK/lib（先跑 make ffmpeg-sdk）" >&2; exit 1; }
test -x "$BIN" || { echo "缺少 $BIN" >&2; exit 1; }

rm -rf "$FW"
mkdir -p "$FW"

# ① 以「soname」为文件名拷入（soname = 库自己的 install_name 的 basename，
#    形如 libavcodec.61.dylib），并把它设为该库的 id。
for f in "$SDK"/lib/lib*.dylib; do
	test -L "$f" && continue
	soname=$(basename "$(otool -D "$f" | sed -n '2p')")
	cp "$f" "$FW/$soname"
	install_name_tool -id "@rpath/$soname" "$FW/$soname"
done

# ② 把所有「指向 SDK 的绝对路径依赖」改成 @rpath/<soname>。
#    可执行文件和每个库都要改（库之间也互相依赖）。
rewrite() {
	target="$1"
	otool -L "$target" | awk 'NR>1 {print $1}' | while read -r dep; do
		case "$dep" in
		"$SDK"/lib/*)
			install_name_tool -change "$dep" "@rpath/$(basename "$dep")" "$target"
			;;
		esac
	done
}

rewrite "$BIN"
for f in "$FW"/*.dylib; do rewrite "$f"; done

# ③ 可执行文件只保留一条可移植的 rpath。
otool -l "$BIN" | awk '/LC_RPATH/{getline; getline; print $2}' | while read -r rp; do
	[ "$rp" = "@executable_path/../Frameworks" ] && continue
	install_name_tool -delete_rpath "$rp" "$BIN" 2>/dev/null || true
done
otool -l "$BIN" | grep -q "@executable_path/../Frameworks" || \
	install_name_tool -add_rpath @executable_path/../Frameworks "$BIN"

# ③b .app 的版本号以 Makefile 的 VERSION 为准（wails.json 里的 productVersion 只是兜底），
#     避免「二进制 version 说 1.0.0、Info.plist 还说 0.2.0」。
if [ -n "${APP_VERSION:-}" ]; then
	/usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString $APP_VERSION" "$APP/Contents/Info.plist" 2>/dev/null || true
	/usr/libexec/PlistBuddy -c "Set :CFBundleVersion $APP_VERSION" "$APP/Contents/Info.plist" 2>/dev/null || true
fi

# ③c Bundle ID / 版权：Wails 把 bundle id 硬编码成 com.wails.<name>，这里改成本项目自己的。
#     注意 bundle id 决定 webview 数据目录（~/Library/Caches/<id>、~/Library/WebKit/<id>），
#     明文不落盘的红线结论与它无关（no-store 由 HTTP 头保证），但文档里的路径要跟着改。
/usr/libexec/PlistBuddy -c "Set :CFBundleIdentifier com.cc14514.safemedia" "$APP/Contents/Info.plist" 2>/dev/null || true
/usr/libexec/PlistBuddy -c "Set :NSHumanReadableCopyright © 2026 cc14514. LGPL ffmpeg 部分见包内 许可/ 目录。" "$APP/Contents/Info.plist" 2>/dev/null || true

# ④ 改过 Mach-O 就必须重新签名（ad-hoc；.icns 之类资源也要重封）。
codesign --force --deep --sign - "$APP" >/dev/null 2>&1 || true

# ⑤ 自检：包里不得残留构建机路径。
if otool -L "$BIN" | grep -q "$SDK"; then
	echo "✗ 可执行文件仍引用构建机路径" >&2; exit 1
fi
for f in "$FW"/*.dylib; do
	if otool -L "$f" | grep -q "$SDK"; then
		echo "✗ $f 仍引用构建机路径" >&2; exit 1
	fi
done

echo "==> 已打包 $(ls "$FW" | wc -l | tr -d ' ') 个 ffmpeg 库，rpath 已改为 @executable_path/../Frameworks"