# 构建 go-safemedia 内嵌播放器所需的**最小 LGPL ffmpeg**（004 / M1，Windows x64）。
#
# 与 macOS 的 build.sh 同源思路：只保留 libavformat / libavcodec / libavutil /
# libswresample / libswscale 五个动态库；关掉 GPL、nonfree、网络、程序、编码器、
# 封装器、设备、滤镜。configure 自报 "License: LGPL version 2.1 or later"，脚本断言。
#
# 工具链固定：w64devkit v2.12.0（GCC 16.2.0，含 make/sh/objdump）+ NASM 2.16.03。
# 所有下载都走 win-common.ps1 的 Get-VerifiedDownload（固定 URL + sha256）。
#
# 用法：
#   powershell -NoProfile -ExecutionPolicy Bypass -File tools/ffmpeg-sdk/build-windows.ps1
#   ... -SdkDir D:\sdk -Force     强制重编
#   ... -VerifyOnly               只校验已有产物（不下载、不构建）
#
# 产物布局：<sdk>/include/*.h、<sdk>/lib/*.dll.a、<sdk>/bin/*.dll、
#           <sdk>/许可/*.txt、<sdk>/build-configure.log、<sdk>/.complete

[CmdletBinding()]
param(
	[string]$SdkDir = '',
	[switch]$Force,
	[switch]$VerifyOnly
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'win-common.ps1')

$FfmpegVersion = '7.1'
$FfmpegSha256 = '40973d44970dbc83ef302b0609f2e74982be2d85916dd2ee7472d30678a7abe6'
$FfmpegUrl = "https://ffmpeg.org/releases/ffmpeg-$FfmpegVersion.tar.xz"

$W64Version = '2.12.0'
$W64Sha256 = '1d4842404cc394b15e49978707e8995c8ba29da366bcd2c34561381ddd556d5e'
$W64Url = "https://github.com/skeeto/w64devkit/releases/download/v$W64Version/w64devkit-x64-$W64Version.7z.exe"

$NasmVersion = '2.16.03'
$NasmSha256 = '3ee4782247bcb874378d02f7eab4e294a84d3d15f3f6ee2de2f47a46aa7226e6'
$NasmUrl = "https://www.nasm.us/pub/nasm/releasebuilds/$NasmVersion/win64/nasm-$NasmVersion-win64.zip"

# 「5 个库」是本构建的硬约束：页面播放只需要解封装 + 解码 + 重采样 + 缩放。
$DllNames = @('avcodec-61.dll', 'avformat-61.dll', 'avutil-59.dll', 'swresample-5.dll', 'swscale-8.dll')
$SystemDlls = @('kernel32.dll', 'msvcrt.dll', 'bcrypt.dll')

function Write-Step([string]$Text) { Write-Host "==> $Text" }

function Get-PosixPath([string]$Path) { return ($Path -replace '\\', '/') }

function Get-MediaDir([string]$Sdk) {
	# 「许可」用码点拼出来：脚本在 PowerShell 5.1 下按 ANSI 读取时的兜底。
	return Join-Path $Sdk ([string][char]0x8BB8 + [string][char]0x53EF)
}

# Assert-SdkBasic 只做「文件在、非空、配置日志是 LGPL」这类大小写无关的检查。
function Assert-SdkBasic([string]$Sdk) {
	$bin = Join-Path $Sdk 'bin'
	foreach ($name in $DllNames) {
		$p = Join-Path $bin $name
		if (-not (Test-Path -LiteralPath $p -PathType Leaf)) { throw "missing DLL: $p" }
		if ((Get-Item -LiteralPath $p).Length -le 0) { throw "empty DLL: $p" }
	}
	foreach ($bad in @('avfilter-11.dll', 'avdevice-62.dll', 'ffmpeg.exe', 'ffprobe.exe')) {
		if (Test-Path -LiteralPath (Join-Path $bin $bad)) { throw "forbidden artifact: $bad" }
	}
	$log = Join-Path $Sdk 'build-configure.log'
	if (-not (Test-Path -LiteralPath $log)) { throw "missing configure log: $log" }
	if (-not (Select-String -LiteralPath $log -Pattern '^License: LGPL version 2.1 or later' -Quiet)) {
		throw "configure log is not LGPL 2.1+ (see $log)"
	}
	$lic = Get-MediaDir $Sdk
	foreach ($f in @('LICENSE-ffmpeg-LGPL-2.1.txt', 'LICENSE-ffmpeg-LGPL-3.0.txt', 'ffmpeg-源码获取.txt')) {
		$p = Join-Path $lic $f
		if (-not (Test-Path -LiteralPath $p -PathType Leaf)) { throw "missing license file: $p" }
		if ((Get-Item -LiteralPath $p).Length -le 0) { throw "empty license file: $p" }
	}
}

# Assert-SdkImports 校验每个 DLL 只依赖系统库与这 5 个库（AC7.2）。
function Assert-SdkImports([string]$Sdk, [string]$Objdump) {
	$allowed = New-Object 'System.Collections.Generic.HashSet[string]' ([StringComparer]::OrdinalIgnoreCase)
	foreach ($n in $SystemDlls) { [void]$allowed.Add($n) }
	foreach ($n in $DllNames) { [void]$allowed.Add($n) }
	foreach ($name in $DllNames) {
		$p = Join-Path (Join-Path $Sdk 'bin') $name
		$lines = & $Objdump -p $p 2>&1
		if ($LASTEXITCODE -ne 0) { throw "objdump failed on $p" }
		$seen = 0
		foreach ($line in $lines) {
			if ($line -match '^\s*DLL Name:\s*(.+?)\s*$') {
				$dep = $Matches[1]
				$seen++
				if (-not $allowed.Contains($dep)) { throw "$name depends on unexpected DLL: $dep" }
			}
		}
		if ($seen -eq 0) { throw "no imports found in $name" }
	}
}

function Write-Licenses([string]$Sdk, [string]$Tar) {
	$lic = Get-MediaDir $Sdk
	New-Item -ItemType Directory -Force -Path $lic | Out-Null
	$tarExe = Join-Path $env:SystemRoot 'System32\tar.exe'
	& $tarExe -xOf $Tar "ffmpeg-$FfmpegVersion/COPYING.LGPLv2.1" | Set-Content -LiteralPath (Join-Path $lic 'LICENSE-ffmpeg-LGPL-2.1.txt') -Encoding UTF8
	& $tarExe -xOf $Tar "ffmpeg-$FfmpegVersion/COPYING.LGPLv3" | Set-Content -LiteralPath (Join-Path $lic 'LICENSE-ffmpeg-LGPL-3.0.txt') -Encoding UTF8
	$notice = @"
本程序动态链接了按下述方式构建的 ffmpeg（LGPL v2.1 or later）：

  版本：$FfmpegVersion（Windows x64，GCC 16.2.0 / w64devkit $W64Version / NASM $NasmVersion）
  源码：$FfmpegUrl
  sha256：$FfmpegSha256
  许可证：LGPL version 2.1 or later（COPYING.LGPLv2.1 / COPYING.LGPLv3 随包提供）

构建配置（只保留解封装与解码；无 GPL、无 nonfree、无网络、无程序、无编码器、
无封装器、无设备、无滤镜）：

  ./configure --prefix=<sdk> --arch=x86_64 --target-os=mingw32 \
      --disable-gpl --disable-nonfree --disable-network --disable-doc --disable-debug \
      --disable-programs --disable-encoders --disable-muxers --disable-devices \
      --disable-avfilter --disable-avdevice --disable-autodetect \
      --enable-shared --disable-static
  make V=1 && make install

ffmpeg 以动态库方式使用（发行目录里与 safemedia.exe 同级的 5 个 DLL）。
你可以用自己构建的同版本库替换它们（ABI 兼容），无需重新构建本程序。

本程序的源代码：https://github.com/cc14514/go-safemedia
"@
	Set-Content -LiteralPath (Join-Path $lic 'ffmpeg-源码获取.txt') -Value $notice -Encoding UTF8
}

$Root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
if (-not $SdkDir) { $SdkDir = Join-Path $Root '.sdk\ffmpeg-win' }
$SdkDir = [IO.Path]::GetFullPath($SdkDir)
$Cache = Join-Path $Root '.sdk\cache'
$SrcRoot = Join-Path $Root '.sdk\src\win'
$Tools = Join-Path $Root '.sdk\tools'

if ($VerifyOnly) {
	Assert-SdkBasic $SdkDir
	$objdump = Join-Path (Join-Path $Tools 'w64devkit\w64devkit\bin') 'objdump.exe'
	if (Test-Path -LiteralPath $objdump) { Assert-SdkImports $SdkDir $objdump }
	Write-Step "OK $SdkDir"
	exit 0
}

if ((Test-Path -LiteralPath (Join-Path $SdkDir '.complete')) -and -not $Force) {
	Assert-SdkBasic $SdkDir
	Write-Step "已知存在：$SdkDir（删掉 .complete 或加 -Force 可强制重编）"
	exit 0
}

New-Item -ItemType Directory -Force -Path $Cache, $SrcRoot, $Tools, $SdkDir | Out-Null

$Tarball = Join-Path $Cache "ffmpeg-$FfmpegVersion.tar.xz"
$W64Sfx = Join-Path $Cache "w64devkit-x64-$W64Version.7z.exe"
$NasmZip = Join-Path $Cache "nasm-$NasmVersion-win64.zip"
Get-VerifiedDownload -Url $FfmpegUrl -Sha256 $FfmpegSha256 -Dest $Tarball
Get-VerifiedDownload -Url $W64Url -Sha256 $W64Sha256 -Dest $W64Sfx
Get-VerifiedDownload -Url $NasmUrl -Sha256 $NasmSha256 -Dest $NasmZip

$W64Home = Join-Path $Tools 'w64devkit\w64devkit'
if (-not (Test-Path -LiteralPath (Join-Path $W64Home 'bin\gcc.exe'))) {
	Write-Step "解包 w64devkit $W64Version"
	& $W64Sfx -y "-o$(Join-Path $Tools 'w64devkit')" | Out-Null
	if ($LASTEXITCODE -ne 0) { throw "w64devkit extraction failed ($LASTEXITCODE)" }
}
$NasmDir = Join-Path $Tools 'nasm'
if (-not (Test-Path -LiteralPath (Join-Path $NasmDir 'nasm.exe'))) {
	Write-Step "解包 NASM $NasmVersion"
	Extract-Zip -Zip $NasmZip -Dest (Join-Path $Tools 'nasm-tmp')
	$inner = Join-Path (Join-Path $Tools 'nasm-tmp') "nasm-$NasmVersion"
	if (-not (Test-Path -LiteralPath (Join-Path $inner 'nasm.exe'))) { throw "unexpected NASM layout: $inner" }
	if (Test-Path -LiteralPath $NasmDir) { Remove-Item -LiteralPath $NasmDir -Recurse -Force }
	Move-Item -LiteralPath $inner -Destination $NasmDir
}

$Src = Join-Path $SrcRoot "ffmpeg-$FfmpegVersion"
if (-not (Test-Path -LiteralPath (Join-Path $Src 'configure'))) {
	Write-Step "解包 ffmpeg $FfmpegVersion"
	Extract-TarXz -Tar $Tarball -Dest $SrcRoot
}

$env:PATH = (Join-Path $W64Home 'bin') + ';' + $NasmDir + ';' + $env:PATH
$sh = Join-Path (Join-Path $W64Home 'bin') 'sh.exe'
$make = Join-Path (Join-Path $W64Home 'bin') 'make.exe'
$objdump = Join-Path (Join-Path $W64Home 'bin') 'objdump.exe'
if (-not (Test-Path -LiteralPath $sh)) { throw "missing $sh" }
if (-not (Test-Path -LiteralPath $make)) { throw "missing $make" }

$prefix = Get-PosixPath $SdkDir
$cfgArgs = @(
	'./configure',
	"--prefix=$prefix",
	'--arch=x86_64', '--target-os=mingw32',
	'--disable-gpl', '--disable-nonfree', '--disable-network',
	'--disable-doc', '--disable-debug', '--disable-programs',
	'--disable-encoders', '--disable-muxers', '--disable-devices',
	'--disable-avfilter', '--disable-avdevice', '--disable-autodetect',
	'--enable-shared', '--disable-static'
)
$cfgLog = Join-Path $SdkDir 'build-configure.log'
$makeLog = Join-Path $SdkDir 'build-make.log'
$jobs = [Environment]::ProcessorCount

Push-Location $Src
try {
	Write-Step "configure（最小集，无 GPL/nonfree/网络/程序/编码器/封装器/设备/滤镜）"
	# 注意：PowerShell 5.1 的 `*>` 会把原生命令输出写成 UTF-16LE；配置日志是
	# 产物的一部分（测试和许可证核对都会读），这里显式写成 UTF-8。
	$cfgOut = & $sh @cfgArgs 2>&1 | Out-String
	Set-Content -LiteralPath $cfgLog -Value $cfgOut -Encoding UTF8
	if ($LASTEXITCODE -ne 0) { throw "configure failed, see $cfgLog" }
	if (-not (Select-String -LiteralPath $cfgLog -Pattern '^License: LGPL version 2.1 or later' -Quiet)) {
		throw "configure log is not LGPL 2.1+ (see $cfgLog)"
	}
	Write-Step "make -j$jobs"
	# V=1：ffmpeg 的静默规则把 "@printf ..." 拼进 CC（common.mak 第 28 行），
	# 而在 define 里展开出来的行首空格让 mingw make 不认这个 @ 前缀，
	# 于是 sh 把 "@printf" 当成命令名（实测 GCC 16.2 / GNU Make 4.4.1）。
	# 关掉静默规则后命令就是朴素的 `printf ...; gcc ...`。
	& $make "-j$jobs" 'V=1' *> $makeLog
	if ($LASTEXITCODE -ne 0) { throw "make failed, see $makeLog" }
	Write-Step 'make install'
	& $make install *>> $makeLog
	if ($LASTEXITCODE -ne 0) { throw "make install failed, see $makeLog" }
}
finally {
	Pop-Location
}

Write-Step '写许可证材料'
Write-Licenses -Sdk $SdkDir -Tar $Tarball
Assert-SdkBasic $SdkDir
Write-Step '检查 DLL 依赖'
Assert-SdkImports $SdkDir $objdump

Set-Content -LiteralPath (Join-Path $SdkDir '.complete') -Value "ffmpeg $FfmpegVersion windows x64" -Encoding ASCII
Write-Step "完成：$SdkDir"
Get-ChildItem -LiteralPath (Join-Path $SdkDir 'bin') -Filter '*.dll' |
	Sort-Object Name |
	ForEach-Object { Write-Host ('    {0,7:N1} MB  {1}' -f ($_.Length / 1MB), $_.Name) }
