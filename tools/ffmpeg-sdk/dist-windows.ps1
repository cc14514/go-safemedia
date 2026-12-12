# Windows 发行包（004 / M7）：桌面版（cgo + 5 DLL）+ 命令行 + 许可/ + 说明.txt。
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File tools/ffmpeg-sdk/dist-windows.ps1 -Version 1.0.0
#   -> dist/safemedia_1.0.0_windows_amd64.zip
#
# 步骤：wails build（cgo） -> 纯 Go 编 CLI -> 装 DLL/许可 -> 写说明 -> 包内 selftest
#      -> 体积门禁（zip ≤ 60MB） -> tools/zipdist 打包 -> ziputf8 补 UTF-8 标志 -> sha256。

[CmdletBinding()]
param(
	[Parameter(Mandatory = $true)][string]$Version
)

$ErrorActionPreference = 'Stop'

$Root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$Dist = Join-Path $Root 'dist'
$PkgName = "safemedia_${Version}_windows_amd64"
$Pkg = Join-Path $Dist $PkgName
$Zip = "$Pkg.zip"
$LimitBytes = 60MB
$LdVersion = "-X github.com/cc14514/go-safemedia/internal/version.Version=$Version -w -s"

# 1) 桌面版（cgo + wails）
& powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $PSScriptRoot 'build-desktop-windows.ps1') -Version $Version
if ($LASTEXITCODE -ne 0) { throw "桌面版构建失败（退出码 $LASTEXITCODE）" }

# 2) 目录骨架
if (Test-Path -LiteralPath $Pkg) { Remove-Item -LiteralPath $Pkg -Recurse -Force }
New-Item -ItemType Directory -Force -Path $Pkg | Out-Null
Copy-Item -LiteralPath (Join-Path $Root 'desktop\build\bin\safemedia.exe') -Destination (Join-Path $Pkg 'safemedia.exe')

# 3) 命令行（纯 Go，与桌面版同一版本号）
$env:CGO_ENABLED = '0'
Push-Location $Root
try {
	& go build -trimpath -ldflags $LdVersion -o (Join-Path $Pkg 'safemedia-cli.exe') ./cmd/safemedia
	if ($LASTEXITCODE -ne 0) { throw "safemedia-cli.exe 构建失败（退出码 $LASTEXITCODE）" }
} finally {
	Pop-Location
}

Copy-Item -LiteralPath (Join-Path $Root 'LICENSE') -Destination (Join-Path $Pkg 'LICENSE')

# 4) 5 个 DLL + 许可/（bundle-windows.ps1 同时挡住 avfilter/ffmpeg.exe）
& powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $PSScriptRoot 'bundle-windows.ps1') -Dest $Pkg
if ($LASTEXITCODE -ne 0) { throw "装 DLL/许可证失败（退出码 $LASTEXITCODE）" }

# 5) 说明.txt（UTF-8 无 BOM；Windows 11 记事本可直接读）
$notice = @'
go-safemedia {VERSION} — windows-amd64（桌面版 + 命令行）

包含：
  safemedia.exe       桌面版（双击打开窗口；需要 Microsoft Edge WebView2 运行时，Windows 11 自带）
  safemedia-cli.exe   命令行（封存/建账户/播放）
  5 个 ffmpeg DLL     内嵌解码器（avcodec-61 / avformat-61 / avutil-59 / swresample-5 / swscale-8）
  许可/               ffmpeg 的 LGPL 许可证全文、源码获取方式与「可替换 DLL」说明
  LICENSE             本源代码的许可证

桌面版播放能力（画面在窗口内的原生子窗口里，明文不落盘、不经 127.0.0.1）：
  - mp4 / mov / webm / mkv / avi / flv 六种容器都能直接播放
  - 老编码：MPEG-4 Part 2（Xvid/DivX 系）、Sorenson H.263、VP6 等由内嵌 ffmpeg 解码；
    Xvid/DivX、VP6 目前没有随包样本，未做端到端验证（解码器本身支持）
  - 音频：waveOut 48 kHz/立体声；没有音轨、或音频设备不可用时静音播放并在页面写明原因
  - 没有索引的容器（无 Cues 的 mkv、flv）不能拖动进度，进度条会被禁用并显示中文原因

首次使用（桌面版）：
  1) 双击 safemedia.exe，点「账户管理 → 创建账户」（当场显示助记词，请离线抄写）
  2) 点索引页工具栏「封存」→「选择视频文件…／选择文件夹…」，或把视频文件拖进窗口
  3) 回到登录页，选对账户并输入口令，解锁后点选播放

命令行快速上手（PowerShell 或 cmd）：
  safemedia-cli.exe account create
  safemedia-cli.exe seal D:\Videos\a.mp4 -o D:\Vaults\a.mp4.svid
  safemedia-cli.exe play D:\Vaults\a.mp4.svid
  （命令行播放起 127.0.0.1 环回服务并调用系统浏览器；装了 mpv 可加 --player mpv）

自检（不开窗口，只用退出码）：
  $env:SAFEMEDIA_SELFTEST=1; .\safemedia.exe     # 0 = DLL 已从包内加载、引擎锁定态登录页 200

LGPL：内嵌 ffmpeg 以动态链接方式使用，同目录 5 个 DLL 可被同 ABI 的构建替换；详情见 许可/。
明文只在内存中交给解码器与显示层，不落盘；桌面版不使用媒体环回 URL。
'@
$notice = $notice.Replace('{VERSION}', $Version)
[IO.File]::WriteAllText((Join-Path $Pkg '说明.txt'), $notice, (New-Object System.Text.UTF8Encoding($false)))

# 6) 包内自检：从发行目录跑 safemedia.exe，验证 DLL 能从包内加载
$env:SAFEMEDIA_SELFTEST = '1'
$st = Start-Process -FilePath (Join-Path $Pkg 'safemedia.exe') -Wait -PassThru -WindowStyle Hidden
Remove-Item Env:\SAFEMEDIA_SELFTEST
if ($st.ExitCode -ne 0) { throw "包内 selftest 失败（退出码 $($st.ExitCode)）" }
Write-Host '==> 包内 selftest 通过（5 个 DLL 从发行目录加载、引擎锁定态登录页 200）'

# 7) 体积门禁（zip）与打包
$unzipped = (Get-ChildItem -LiteralPath $Pkg -Recurse -File | Measure-Object -Property Length -Sum).Sum
Write-Host ("==> 未压缩：{0:N1} MB" -f ($unzipped / 1MB))

Push-Location $Root
try {
	& go run ./tools/zipdist $Pkg $Zip
	if ($LASTEXITCODE -ne 0) { throw "zipdist 失败（退出码 $LASTEXITCODE）" }
	& go run ./tools/ziputf8 $Zip
	if ($LASTEXITCODE -ne 0) { throw "ziputf8 失败（退出码 $LASTEXITCODE）" }
} finally {
	Pop-Location
}

$zipSize = (Get-Item -LiteralPath $Zip).Length
if ($zipSize -gt $LimitBytes) {
	throw ("zip 体积 {0:N1} MB 超过 60 MB 预算" -f ($zipSize / 1MB))
}
$sha = (Get-FileHash -LiteralPath $Zip -Algorithm SHA256).Hash.ToLower()
Write-Host ("==> 产物：{0}（{1:N1} MB）" -f $Zip, ($zipSize / 1MB))
Write-Host "==> sha256：$sha"
