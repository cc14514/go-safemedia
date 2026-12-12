# 把 .sdk/ffmpeg-win 的 5 个 DLL 与许可证装进 Windows 发行目录（004 / M1，T1.5）。
#
# Windows 加载器先搜索 exe 所在目录，因此 DLL 与 safemedia.exe 同级即可；
# 不调用 SetDllDirectory，保留「用户可替换同 ABI DLL」的 LGPL 要求。
#
# 用法：
#   powershell -NoProfile -ExecutionPolicy Bypass -File tools/ffmpeg-sdk/bundle-windows.ps1 <目标目录>

[CmdletBinding()]
param(
	[Parameter(Mandatory = $true, Position = 0)][string]$Dest,
	[string]$SdkDir = ''
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'win-common.ps1')

$DllNames = @('avcodec-61.dll', 'avformat-61.dll', 'avutil-59.dll', 'swresample-5.dll', 'swscale-8.dll')
$MediaDirName = [string][char]0x8BB8 + [string][char]0x53EF

$Root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
if (-not $SdkDir) { $SdkDir = Join-Path $Root '.sdk\ffmpeg-win' }
$Dest = [IO.Path]::GetFullPath($Dest)
New-Item -ItemType Directory -Force -Path $Dest | Out-Null

$srcBin = Join-Path $SdkDir 'bin'
foreach ($name in $DllNames) {
	$p = Join-Path $srcBin $name
	if (-not (Test-Path -LiteralPath $p -PathType Leaf)) {
		throw "missing $p（先跑 tools/ffmpeg-sdk/build-windows.ps1）"
	}
	Copy-Item -LiteralPath $p -Destination (Join-Path $Dest $name) -Force
}

$srcLic = Join-Path $SdkDir $MediaDirName
$dstLic = Join-Path $Dest $MediaDirName
if (-not (Test-Path -LiteralPath $srcLic)) { throw "missing license dir: $srcLic" }
if (Test-Path -LiteralPath $dstLic) { Remove-Item -LiteralPath $dstLic -Recurse -Force }
New-Item -ItemType Directory -Force -Path $dstLic | Out-Null
Get-ChildItem -Path (Join-Path $srcLic '*.txt') | Copy-Item -Destination $dstLic -Force

foreach ($f in @('LICENSE-ffmpeg-LGPL-2.1.txt', 'LICENSE-ffmpeg-LGPL-3.0.txt', 'ffmpeg-源码获取.txt')) {
	$p = Join-Path $dstLic $f
	if (-not (Test-Path -LiteralPath $p -PathType Leaf)) { throw "missing license file after copy: $p" }
}
foreach ($bad in @('avfilter-11.dll', 'avdevice-62.dll', 'ffmpeg.exe', 'ffprobe.exe')) {
	if (Test-Path -LiteralPath (Join-Path $Dest $bad)) { throw "forbidden artifact in ${Dest}: $bad" }
}

Write-Host "==> 已装 $(($DllNames).Count) 个 DLL 与许可证到 $Dest"
