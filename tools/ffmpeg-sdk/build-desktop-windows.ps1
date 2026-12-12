# 构建 Windows 桌面版（004 / M7）：Wails + cgo（内嵌 ffmpeg 原生播放面）。
#
# 与 macOS 的 make desktop 不同，这里必须跑在有 gcc 的 Windows 上：
#   - .sdk\ffmpeg-win 已经构建好（make ffmpeg-sdk-windows）；
#   - w64devkit（或 MSYS2/mingw）的 bin 在 PATH 里，wails 用 gcc 编译 cgo；
#   - wails CLI v2.16.0 已安装。
#
# 用法：
#   powershell -NoProfile -ExecutionPolicy Bypass -File tools/ffmpeg-sdk/build-desktop-windows.ps1 -Version 1.0.0

[CmdletBinding()]
param(
	[Parameter(Mandatory = $true)][string]$Version
)

$ErrorActionPreference = 'Stop'

$Root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$Sdk = Join-Path $Root '.sdk\ffmpeg-win'
if (-not (Test-Path -LiteralPath (Join-Path $Sdk '.complete'))) {
	throw "缺少 .sdk\ffmpeg-win：先跑 make ffmpeg-sdk-windows"
}
if (-not (Get-Command gcc -ErrorAction SilentlyContinue)) {
	throw "找不到 gcc：原生播放面需要 cgo，请把 w64devkit 的 bin 目录放进 PATH"
}

$wailsExe = $null
$wails = Get-Command wails -ErrorAction SilentlyContinue
if ($wails) {
	$wailsExe = $wails.Source
} else {
	$cand = Join-Path (& go env GOPATH) 'bin\wails.exe'
	if (Test-Path -LiteralPath $cand) { $wailsExe = $cand }
}
if (-not $wailsExe) {
	throw "缺少 wails CLI：go install github.com/wailsapp/wails/v2/cmd/wails@v2.16.0"
}

$env:CGO_ENABLED = '1'
$env:PATH = (Join-Path $Sdk 'bin') + ';' + $env:PATH
$ld = "-X github.com/cc14514/go-safemedia/internal/version.Version=$Version -w -s"

Push-Location (Join-Path $Root 'desktop')
try {
	& $wailsExe build -s -platform windows/amd64 -ldflags $ld
	if ($LASTEXITCODE -ne 0) { throw "wails build 失败（退出码 $LASTEXITCODE）" }
} finally {
	Pop-Location
}

$exe = Join-Path $Root 'desktop\build\bin\safemedia.exe'
if (-not (Test-Path -LiteralPath $exe)) { throw "wails build 没有产出 $exe" }
Write-Host "==> 桌面版：$exe（$([Math]::Round((Get-Item -LiteralPath $exe).Length / 1MB, 1)) MB）"
