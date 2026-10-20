#!/bin/sh
# 构建 go-safemedia 内嵌播放器所需的**最小 LGPL ffmpeg**（003 / US12）。
#
# 为什么要自建：
#   - brew 在沙箱里装不了（见 AGENTS「本机环境」），且 Homebrew 的 ffmpeg 是 GPL 构建；
#   - 官方/Debian 的 ffmpeg 带 muxer/encoder/网络/滤镜，对「只解封装 + 只解码」的播放器
#     纯属白送体积与许可证义务。
#
# 只保留：libavformat / libavcodec / libavutil / libswresample / libswscale
# 关掉：  GPL、nonfree、网络、程序（ffmpeg/ffprobe）、编码器、封装器、设备、滤镜
# 许可证：configure 自报 "License: LGPL version 2.1 or later"（脚本末尾断言）
#
# 用法：
#   tools/ffmpeg-sdk/build.sh              # 装到 .sdk/ffmpeg
#   SAFEMEDIA_FFMPEG_SDK=/path tools/ffmpeg-sdk/build.sh
#
# 产物布局：<sdk>/include/*.h、<sdk>/lib/*.dylib、<sdk>/.complete（幂等标记）
set -eu

VERSION=7.1
SHA256=40973d44970dbc83ef302b0609f2e74982be2d85916dd2ee7472d30678a7abe6
URL="https://ffmpeg.org/releases/ffmpeg-$VERSION.tar.xz"

ROOT=$(cd "$(dirname "$0")/../.." && pwd)
SDK=${SAFEMEDIA_FFMPEG_SDK:-$ROOT/.sdk/ffmpeg}
CACHE=$ROOT/.sdk/cache
SRCROOT=$ROOT/.sdk/src
LOG=$ROOT/.sdk/build.log
TARBALL=$CACHE/ffmpeg-$VERSION.tar.xz
JOBS=$(sysctl -n hw.ncpu 2>/dev/null || echo 4)
MIN_MACOS=${MIN_MACOS:-13.0}

# —— 许可证合规：LGPL 要求随二进制提供许可证全文与源码获取方式 ——
# 动态链接 + 用户可替换 dylib，因此我们只需随包提供这些材料（见 许可/）。
write_licenses() {
	mkdir -p "$SDK/许可"
	tar -xOf "$TARBALL" "ffmpeg-$VERSION/COPYING.LGPLv2.1" >"$SDK/许可/LICENSE-ffmpeg-LGPL-2.1.txt"
	tar -xOf "$TARBALL" "ffmpeg-$VERSION/COPYING.LGPLv3" >"$SDK/许可/LICENSE-ffmpeg-LGPL-3.0.txt"
	cat >"$SDK/许可/ffmpeg-源码获取.txt" <<EOF
本程序动态链接了按下述方式构建的 ffmpeg（LGPL v2.1 or later）：

  版本：$VERSION
  源码：$URL
  sha256：$SHA256
  许可证：LGPL version 2.1 or later（COPYING.LGPLv2.1 / COPYING.LGPLv3 随包提供）

构建配置（只保留解封装与解码；无 GPL、无 nonfree、无网络、无程序、无编码器、
无封装器、无设备、无滤镜）：

  ./configure --prefix=<sdk> --disable-gpl --disable-nonfree \
      --disable-network --disable-doc --disable-debug \
      --disable-programs --disable-encoders --disable-muxers \
      --disable-devices --disable-avfilter --disable-avdevice --disable-autodetect \
      --enable-shared --disable-static --enable-videotoolbox --enable-zlib --enable-pic \
      --extra-cflags="-mmacosx-version-min=$MIN_MACOS" \
      --extra-ldflags="-mmacosx-version-min=$MIN_MACOS"
  make && make install

ffmpeg 以动态库方式使用（.app/Contents/Frameworks/libav*.dylib）。你可以用自己构建的
同版本库替换它们（ABI 兼容），无需重新签名本程序的其余部分——替换后按需自行
codesign --force --deep --sign - safemedia.app 重签。

本程序的源代码：https://github.com/cc14514/go-safemedia
EOF
	for f in LICENSE-ffmpeg-LGPL-2.1.txt LICENSE-ffmpeg-LGPL-3.0.txt ffmpeg-源码获取.txt; do
		[ -s "$SDK/许可/$f" ] || { echo "错误：许可证文件缺失或为空：$f" >&2; exit 1; }
	done
	echo "==> 许可证材料：$SDK/许可/"
}

if [ -f "$SDK/.complete" ]; then
	[ -s "$SDK/许可/ffmpeg-源码获取.txt" ] || write_licenses
	echo "已知存在：${SDK}（删掉 .complete 可强制重编）"
	exit 0
fi

mkdir -p "$CACHE" "$SRCROOT" "$(dirname "$LOG")"

if [ ! -f "$TARBALL" ]; then
	echo "==> 下载 ffmpeg $VERSION"
	curl -fL --retry 3 -o "$TARBALL.part" "$URL"
	mv "$TARBALL.part" "$TARBALL"
fi

echo "$SHA256  $TARBALL" | shasum -a 256 -c - >/dev/null
echo "==> 校验通过（sha256）"

echo "==> 解包"
rm -rf "$SRCROOT/ffmpeg-$VERSION"
tar -xf "$TARBALL" -C "$SRCROOT"
cd "$SRCROOT/ffmpeg-$VERSION"

echo "==> configure（最小集，无 GPL/nonfree/网络/程序/编码器/封装器/设备/滤镜）"
./configure \
	--prefix="$SDK" \
	--disable-gpl --disable-nonfree \
	--disable-network --disable-doc --disable-debug \
	--disable-programs --disable-encoders --disable-muxers \
	--disable-devices --disable-avfilter --disable-avdevice --disable-autodetect \
	--enable-shared --disable-static \
	--enable-videotoolbox --enable-zlib --enable-pic \
	--extra-cflags="-mmacosx-version-min=$MIN_MACOS" \
	--extra-ldflags="-mmacosx-version-min=$MIN_MACOS" \
	>"$LOG.configure" 2>&1

echo "==> make -j$JOBS"
{ make -j"$JOBS" && make install; } >"$LOG" 2>&1

# —— 断言：不是 GPL，且没有把滤镜库拖进来 ——
grep -q '^License: LGPL version 2.1 or later' "$LOG.configure" || {
	echo "错误：配置结果不是 LGPL（见 $LOG.configure）" >&2
	exit 1
}
for f in libavformat libavcodec libavutil libswresample libswscale; do
	ls "$SDK"/lib/$f.*.dylib >/dev/null 2>&1 || {
		echo "错误：缺少 $f.dylib" >&2
		exit 1
	}
done
if otool -L "$SDK"/lib/libavformat.*.dylib 2>/dev/null | grep -q libavfilter; then
	echo "错误：libavformat 仍依赖 libavfilter（本构建应无滤镜库）" >&2
	exit 1
fi
[ -f "$SDK/lib/libavfilter.dylib" ] && {
	echo "错误：不该存在 libavfilter.dylib" >&2
	exit 1
}

write_licenses
touch "$SDK/.complete"
echo "==> 完成：$SDK"
ls -l "$SDK"/lib/*.dylib | awk '{printf "    %7.2f MB  %s\n", $5/1048576, $9}'