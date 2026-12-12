# 004 · Windows 原生播放面（mkv / avi / flv 与老编码）

> 状态：**待用户过评审门**（见 §9）。本阶段的 `spec.md` / `plan.md` / `tasks.md` 一并作为预审稿；通过后才进入实现（测试子任务排在实现任务之前）。
> 需求来源：[`docs/requirements.md`](../../docs/requirements.md) §4 **FR-8**，以及 FR-7 的平台化修订。
> 前置：003 已在 macOS 交付原生播放面（v1.0.0）；Windows 桌面版 v0（ac7f9f4）走 WebView2 浏览器播放。
> 编号说明：本文件内 US/AC 编号是 **004 局部编号**；跨规格引用写作 `004-US2 / AC2.3`。

---

## 0. 结论先行

**能做，而且第一阶段已经把最难的四段链路打通了。** 本机（Windows 11 x64、Intel Iris Xe、8 逻辑核）实测：

| 待证问题 | 结论 | 证据 |
|---|---|---|
| Windows 上能否编 ffmpeg cgo | **能**。w64devkit v2.12.0（GCC 16.2.0）同时构建 ffmpeg 与 cgo；Zig 0.17.1 也可作 C 编译器 | §2.1 / §2.2 |
| 能否从 `vault.Reader` 的内存流解封装并解码 | **能**。仓库四个样本与自制 1080p H.264/HEVC/MPEG-4 全部出帧 | §2.2 |
| 能否把一帧画进 Windows 窗口 | **能**。GDI `StretchDIBits` 软件路径，1080p→1280×720 单帧约 1.1–1.3 ms | §2.3 |
| 原生视图能否盖在 WebView2 之上 | **能**。Wails 2.16.0 窗口里创建 `WS_CHILD`，`HWND_TOP` 置顶；截图像素证明绿色子窗盖住了页面 | §2.4 |
| 60 MB 体积门禁是否守得住 | **能**。自建最小 ffmpeg 的 5 个 DLL 共 16.7 MB，压缩后 7.2 MB；Wails 外壳 + 5 DLL 的 zip 实测 15.1 MB | §2.5 |

**选型：** 内嵌**自建最小 LGPL ffmpeg 7.1**（5 个 DLL，动态链接）→ `vault.Reader` 的自定义 AVIO → 解码为 BGRA → **WebView2 之上的 Win32 子窗口**用 GDI 出画；音频用 `waveOut` 做 v1，音频播放位置作为主时钟。**D3D11 与 WASAPI 后置**：本机实测 GDI 的 1080p 绘制余量足够，先换取更小的实现风险。

**分步与体量：** 见 §8 与 [`plan.md`](plan.md)。总计约 **13–20 人日**，分 M0–M8 九步（M0 规格与 spike 已完成，M1–M8 为实现）；大头是 Windows 播放会话（窗口/几何/音频同步，约 7–10 人日），不是解码（`desktop/media` 的 demux/decode 代码基本可复用）。

**真正的风险**不在“能不能播”，而在四件事：老编码样本覆盖不足、音画同步与设备切换、无索引容器的 seek 降级、以及 WebView2 与子窗口的层级/DPI 细节。逐项见 §2.7 与 `plan.md` §6。

---

## 1. 背景与范围

### 1.1 现状

- macOS 桌面版已经有完整的原生播放面：`desktop/media`（ffmpeg cgo，demux + decode + 自定义 AVIO）→ `desktop/player`（Objective-C，`AVSampleBufferDisplayLayer` / `AVSampleBufferAudioRenderer` / `AVSampleBufferRenderSynchronizer`）。
- Windows 桌面版 v0 的 `desktop/native_stub.go` 返回 `nil`，引擎走 WebView2 的 `<video>` + `127.0.0.1` 环回流。它能播 mp4/mov/webm，**不能播 mkv/avi/flv**；这三种容器里的 Xvid/DivX、Sorenson H.263、VP6 等老编码，浏览器引擎也不解码。
- 封存侧已经支持六种容器（003），所以 Windows 的缺口只在**播放面**。

### 1.2 本规格包含

1. Windows x64 桌面窗口中播放**六种容器**：mp4 / mov / webm / mkv / avi / flv。
2. 覆盖 **H.264 / HEVC / MPEG-4 Part 2（Xvid/DivX 同解码器）/ Sorenson H.263 / VP6** 等内层编码；以软解为 v1 的交付基线。
3. 复用既有 `NativePlayer` 接口、播放控制条、锁定语义与页面；只补 Windows 的解码、显示、音频实现。
4. 自建最小 LGPL ffmpeg 的 Windows 构建、DLL 打包、许可证与源码获取说明。
5. 可自动断言的三层测试，以及“人眼/人耳”必须确认的边界。

### 1.3 本规格不包含

- 改动 macOS 的 `player.m` / `desktop/media` 行为；macOS 只允许做接口语义的等价重构。
- 新增 Go 第三方依赖；音频与窗口 API 用 `syscall`/`golang.org/x/sys` 之外的系统调用封装（见 §8 D4）。
- 4K/HDR、硬件解码的完整显示链、字幕、多音轨切换、画中画、播放列表。
- Windows 签名与公证；Windows 桌面版仍按 v0 的方式分发。
- CLI 浏览器模式的播放能力变化；CLI 继续走环回与 `--player mpv` 逃生通道。

---

## 2. 依据（本机实测，2026-12-12）

### 2.1 Windows 工具链：两条路都验证过

机器：Windows 11 x64、Go 1.26.0、Intel Iris Xe、8 逻辑核；仓库自带样本 `desktop/media/testdata/{mkv,avi,flv,mkv_cues}`。

| 方案 | 版本/来源 | 结果 |
|---|---|---|
| **w64devkit（推荐）** | v2.12.0，`w64devkit-x64-2.12.0.7z.exe`，GCC 16.2.0，含 `make`/`sh`/`objdump` | 同时编 ffmpeg 和 Go cgo；一条工具链解决 |
| Zig cc | 0.17.1，`zig-x86_64-windows-0.17.1.zip`，clang 22.1.8 | `CC="zig cc -target x86_64-windows-gnu"` 编 cgo 成功；但编 ffmpeg 仍要另找 make/nasm |

实际使用的下载地址：

- `https://github.com/skeeto/w64devkit/releases/download/v2.12.0/w64devkit-x64-2.12.0.7z.exe`（69,533,216 B）
- `https://ziglang.org/download/0.17.1/zig-x86_64-windows-0.17.1.zip`（100,343,666 B，sha256 `b03f477a1943673e02aca0f570e8030dffd536ce1f45cbc4d3326ec31159562e`）
- NASM 2.16.03：`https://www.nasm.us/pub/nasm/releasebuilds/2.16.03/win64/nasm-2.16.03-win64.zip`
- ffmpeg 7.1 源码：`https://ffmpeg.org/releases/ffmpeg-7.1.tar.xz`（sha256 `40973d44970dbc83ef302b0609f2e74982be2d85916dd2ee7472d30678a7abe6`，与 003 的 `build.sh` 一致）

最小 ffmpeg 的实际配置（Windows 侧）：

```sh
./configure --prefix=<sdk> --arch=x86_64 --target-os=mingw32 \
  --disable-gpl --disable-nonfree --disable-network --disable-doc --disable-debug \
  --disable-programs --disable-encoders --disable-muxers --disable-devices \
  --disable-avfilter --disable-avdevice --disable-autodetect \
  --enable-shared --disable-static
```

配置日志出现 `License: LGPL version 2.1 or later`。产物是 `avcodec-61.dll`、`avformat-61.dll`、`avutil-59.dll`、`swresample-5.dll`、`swscale-8.dll`。

### 2.2 解码链路：真实样本与 1080p 自制样本

Go 侧复用 `desktop/media` 的 `Open` / `Next` / `Info` / `Seek` / `ProbeSeekable`，只把 cgo 头文件路径和库名换成 Windows 版本。样本通过 `os.File`（实现 `io.ReaderAt`）喂入，与 `vault.Reader` 的调用形态一致；**没有临时明文文件**。

| 样本 | 容器/编码 | 帧数 | 首帧尺寸 | 耗时 | 解码帧率 |
|---|---|---:|---:|---:|---:|
| `mkv.mkv` | matroska / MPEG-4 Part 2 + AAC | 147 | 1280×720 | 406 ms | 362 fps |
| `avi.avi` | AVI / MPEG-4 Part 2 + MP3 | 601 | 512×384 | 254 ms | 2363 fps |
| `flv.flv` | FLV / Sorenson H.263 + MP3 | 139 | 320×240 | 47 ms | 2955 fps |
| `h264_1080p.mkv`（自制） | H.264 / AAC，10 s | 300 | 1920×1080 | 1301 ms | 231 fps |
| `Big_Buck_Bunny_1080_10s_1MB.mp4`（公开样本） | HEVC，10 s | 300 | 1920×1080 | 2841 ms | 106 fps |
| `mpeg4_1080p.avi`（自制） | MPEG-4 Part 2 + MP3，10 s | 300 | 1920×1080 | 1099 ms | 273 fps |

首帧均写出 PNG，并用 `signalstats` 验证不是空白：例如 1080p H.264 窗口截图的 `YMIN=25 / YMAX=215 / SATAVG=113`。

### 2.3 GDI 窗口渲染与 CPU

探针在 1280×720 客户区的 Win32 窗口里，把 1920×1080 的 BGRA 帧用 `StretchDIBits` 缩放到窗口，按 PTS 节拍播放 10 秒（300 帧），同时记录进程 CPU 时间。

| 1080p 样本 | 实际播放 | 进程 CPU（单核百分比） | 进程 CPU（8 核百分比） | 纯绘制吞吐 |
|---|---:|---:|---:|---:|
| H.264 | 300 帧 / 9.97 s | 20.7% | 2.6% | 934 fps（120 帧 128 ms） |
| HEVC | 300 帧 / 9.97 s | 25.9% | 3.2% | 869 fps（120 帧 138 ms） |
| MPEG-4 Part 2 | 300 帧 / 10.00 s | 11.6% | 1.4% | 872 fps（120 帧 138 ms） |

CPU 数字包含**解码 + 音频解码 + GDI 绘制**，不含音频输出；纯绘制每次约 1.1–1.3 ms。结论：1080p 30 fps 的 GDI 软件路径余量充足，v1 不需要 D3D11。窗口截图像素统计证明内容不是黑屏。

### 2.4 原生子窗口覆盖 WebView2（Wails 2.16.0）

探针（临时目录，不入库）用 `windows.Options{WindowClassName:"SmWailsSpike"}` 固定窗口类名，`FindWindowW` 找到 Wails 顶层窗口，创建 `WS_CHILD` 子窗口并 `SetWindowPos(..., HWND_TOP, ...)`。结果：

- 子窗口创建成功；`PrintWindow` 截图为 1100×720。
- 子窗口区域中心像素为 `RGB(0,136,0)`（绿色渐变），页面背景为 `RGB(33,40,48)`（`#202830`）。
- 这说明子窗口确实盖在 WebView2 之上，而不是被 WebView2 的合成层遮住。

Wails v2 **没有公开的 `WindowGetHWND` API**；可行做法是显式设置 `WindowClassName`（v2.16.0 源码使用 `wailsWindow` 默认类名），再用 `FindWindowW` 取顶层窗口。该做法不依赖 Wails 内部包，版本升级风险可控。

### 2.5 体积：预编译 BtbN 不合格，自建最小构建合格

| 构建 | 5 个必需 DLL 未压缩 | 压缩后 | 结论 |
|---|---:|---:|---|
| BtbN `ffmpeg-n8.1-latest-win64-lgpl-shared-8.1.zip` | 130,577,408 B（约 124.5 MiB） | 54,723,049 B（52.2 MiB） | 仅用于打通 cgo；**不能随包**，且该构建是 LGPLv3、带 avfilter |
| 自建 ffmpeg 7.1 最小构建 | 16,707,584 B（15.9 MiB） | 7,207,470 B（6.9 MiB） | 可随包，LGPL 2.1+，无 avfilter |

Wails 2.16 外壳 + 5 个最小 DLL 的临时打包：未压缩 38.1 MB，zip **15.1 MB**。加上 `safemedia-cli.exe`、说明书与许可证后预计 **18–22 MB**，60 MB 门禁有充足余量。

### 2.6 无索引容器的 seek 降级

复用现有 `ProbeSeekable` 语义在 Windows 上实测：

| 样本 | 时长 | 可跳转 | 跳到中间的结果 |
|---|---:|---|---|
| `mkv.mkv`（无 Cues） | 3.6 s | false | `此视频没有索引，无法跳转，只能从头顺序播放（Operation not permitted）` |
| `mkv_cues.mkv` | 3.6 s | true | ok |
| `avi.avi` | 24.0 s | true | ok |
| `h264_1080p.mkv` | 10.0 s | true | ok |

说明：Windows 侧可以沿用 003 的两段式 seek 规则——打开时探测，运行中失败则降级并禁用进度条，**不可跳转时绝不调用底层 Seek**。

### 2.7 尚未验证的点（不要当成已完成）

- **音频只查到了设备**：本机 `waveOutGetNumDevs()=1`（Surface High Definition Audio，立体声）。实际 waveOut 输出、缓存调度、暂停/恢复与音画同步尚未写进探针。
- **老编码样本以仓库的 MPEG-4 ASP / Sorenson 为主**；Xvid/DivX、VP6、WMV3、AC-3/DTS 的“真实文件”覆盖需要在实现阶段补样本。ffmpeg 解码器本身包含这些格式，但样本不足会掩盖容器时序问题。
- **DPI 150%** 只在设计上给出换算；实际窗口缩放与 WebView2 的 device scale factor 需要实现后测。
- **Wails 子窗口的焦点/输入**：子窗口要设置 `WS_EX_NOACTIVATE` 或确保不抢键盘焦点；本探针只验证了绘制层级。

---

## 3. 方案要点

### 3.1 组件边界

```
internal/play（纯 Go）
  NativePlayer / NativeSession  ← 只定义接口，零 cgo
        ▲
        │ 注入
desktop（Wails 外壳，只做接线）
  newNativePlayer() → desktop/playerwin
        │
        ├─ desktop/media（cgo：ffmpeg demux + decode + swscale）
        │      ▲ io.ReaderAt
        │   vault.Reader（分块 AES-GCM 解密，内存）
        │
        └─ desktop/playerwin（Win32）
              ├─ 子窗口 HWND（WS_CHILD，贴在 WebView2 之上）
              ├─ GDI StretchDIBits（v1）
              ├─ waveOut（v1 音频）
              └─ 主时钟 / 丢帧 / seek / 生命周期
```

- `internal/play` 只认接口；Windows 的 cgo 与 Win32 代码全部在 `desktop/`。
- `desktop/media` 的 C 代码与 Go 解码循环尽量复用 003；平台差异只在 cgo 头文件、库名和链接方式。
- `desktop/playerwin` 是新包，不能用 Objective-C；Windows 文件全部带 `//go:build windows`。

### 3.2 解码：复用 003 的 `desktop/media`

- 自定义 AVIO 回调、`ReadAt` 语义、SWScale 输出 BGRA、音频统一 48 kHz/立体声/S16LE、`ProbeSeekable` 全部保留。
- 把 `media.go` 的平台无关部分与 cgo 链接参数拆开：`media_darwin.go` / `media_windows.go` 只放 `#cgo` 指令；避免为了 Windows 复制一份解码逻辑。
- Windows 的 cgo 链接使用 `.sdk/ffmpeg-win/lib` 下的 `libav*.dll.a`；Go 链接时用 `-l:libavformat.dll.a`（Zig/minGW 对裸 `-lavformat` 找 `avformat.lib` 的行为不一致，实测踩过）。
- 运行时 DLL 放在 `safemedia.exe` 同目录（Windows 加载器优先搜索 exe 目录）；不做 `SetDllDirectory`，保持“用户可替换同 ABI DLL”的 LGPL 要求。

### 3.3 画面：Windows 子窗口 + GDI

- Wails 主窗口设置唯一 `WindowClassName`；外壳启动后用 `FindWindowW` 取得 HWND，按需创建 `WS_CHILD | WS_VISIBLE` 的视频子窗口。
- 子窗口用 `SetWindowPos(HWND_TOP, ...)` 置于 WebView2 之上；页面导航/锁定时 `ShowWindow(SW_HIDE)`。
- 子窗口的 `WM_ERASEBKGND` 返回 1，`WM_PAINT` 只负责把最后一帧重绘，避免闪烁；解码线程只更新帧缓冲与 `InvalidateRect`。
- v1 用 `StretchDIBits`，DIB 为 32 位 BGRA、`biHeight` 为负（top-down）；按窗口客户区做等比 letterbox。
- D3D11 暂不做：本机 GDI 的 1080p 单帧 1.1–1.3 ms，已覆盖 30/60 fps；只有在 4K、HDR 或 GDI 在目标机器上掉帧时再评估 `IDXGISwapChain` + `D3D11VA`。

### 3.4 音频：v1 用 waveOut，WASAPI 后置

- 输出格式：48 kHz / 立体声 / S16LE，与 `desktop/media` 的重采样输出一致。
- 使用 `waveOutOpen` + 多个预分配缓冲（建议 4 × 20 ms 或 3 × 40 ms），`CALLBACK_NULL` + `WHDR_DONE` 轮询，避免从 C 回调进 Go。
- 主时钟：有音轨时以 `waveOutGetPosition` 的已播放字节数为准，换算成媒体时间；无音轨时用 `QueryPerformanceCounter` 单调时钟。视频帧按主时钟调度，落后超过 100 ms 丢帧，领先则等待。
- 音量在软件侧乘增益（不调用 `waveOutSetVolume`），避免影响系统音量。
- 暂停用 `waveOutPause`，恢复用 `waveOutRestart`；seek/切档用 `waveOutReset` 清空队列并重建时钟锚点。

**为什么不是 WASAPI：** WASAPI shared mode 的延迟更低、能跟默认设备切换、支持 per-stream volume，但需要 COM 激活、`IAudioClient3`、`IAudioRenderClient`、`IAudioClock` 与设备变更处理；本项目还要避免新增 Go 直接依赖。v1 的目标是 1080p 文件播放，waveOut 的 20–100 ms 延迟足够，先把音画同步跑通。若后续出现设备切换/低延迟需求，再以独立里程碑接 WASAPI。

### 3.5 几何与 DPI：把坐标语义从 Cocoa 里拿出来

当前 `internal/play/native.go` 在 `/player/rect` 里做 `y' = vh - y - h`，这是 **Cocoa 左下原点**的换算。Windows 是**左上原点**，不能照搬。

本规格把接口语义改为：`NativeSession.SetFrame(x, y, w, h, vh)` 接收**CSS 视口坐标**（左上原点、逻辑像素），`vh` 是 CSS 视口高度。

| 平台 | 后端处理 |
|---|---|
| macOS | 保留 `y' = vh - y - h`，单位 point（行为不变） |
| Windows | 直接用 `(x, y)`，再乘以 `GetDpiForWindow(parent)/96` 得到物理像素；`SetWindowPos` 的坐标相对父窗口客户区，不含标题栏偏移 |

页面已有 `getBoundingClientRect()` 与 `window.innerHeight`，只需在矩形上报里带 `dpr` 或在后端取 DPI。**不要**在 Windows 上再翻转一次；`y=0` 表示窗口客户区顶部。

### 3.6 生命周期与并发

- `/play/open` 成功后，外壳把 `vault.Reader` 的 `io.ReaderAt` 交给 `desktop/media`；会话关闭时先停解码 goroutine、等它退出，再释放解码器、子窗口与 waveOut。顺序与 macOS 的“先停循环再释放”一致。
- 锁定/关闭/切档：停止音频、隐藏并销毁子窗口、关闭 `vault.Reader`；不得留下明文或半读句柄。
- 解码线程与 UI 线程分离：Win32 窗口在固定 OS 线程上创建与销毁；解码线程只写受互斥保护的帧槽，UI 线程 `InvalidateRect`。音频线程只操作 waveOut 队列。
- `NativeSession` 的方法必须可被 HTTP handler 并发调用；状态与时钟加锁，`Close` 幂等。

### 3.7 许可证与分发

- 动态链接 5 个 DLL；DLL 与 exe 同目录，用户可替换同 ABI 版本。
- 随包 `许可/LICENSE-ffmpeg-LGPL-2.1.txt`、`许可/LICENSE-ffmpeg-LGPL-3.0.txt`、`许可/ffmpeg-源码获取.txt`，写明版本、源码 URL、sha256、configure 命令。
- `tools/ffmpeg-sdk/build-windows.sh`（或 `.ps1`）从源码构建；`tools/ffmpeg-sdk/bundle-windows.sh` 把 5 个 DLL 放进发行目录并核对。
- `make dist-windows` 增加 60 MB 门禁与 `SAFEMEDIA_SELFTEST=1`：包内 exe 启动时调用 `media.Version()`，验证 DLL 可加载；不打开窗口。

---

## 4. Scope

**包含**

- Windows x64 桌面外壳的六种容器原生播放；mkv/avi/flv 与 mp4/mov/webm 一套播放面。
- H.264 / HEVC / MPEG-4 Part 2 / Sorenson H.263 / VP6 等软解；硬件解码仅作为后续里程碑。
- WebView2 之上的 Win32 子窗口、CSS 矩形到物理像素的几何同步、全屏/缩放/隐藏。
- waveOut 音频、音频主时钟、暂停/恢复/seek/音量。
- 最小 LGPL ffmpeg 的 Windows 构建、DLL 打包、许可证与体积门禁。
- 三层测试、包内自检、人眼/人耳验收清单。

**不包含**

- 4K/HDR、硬件解码显示链、字幕/多音轨/画中画/播放列表。
- 改变 macOS `player.m` 的行为；只允许把坐标换算移进 macOS 后端。
- CLI 浏览器模式的播放能力；CLI 仍走环回与 `--player mpv`。
- Windows 代码签名、公证、安装器。
- 导入任意钱包私钥/助记词（红线不变）。

---

## 5. 用户故事与验收场景

### US1 六种容器在窗口内播放

- **AC1.1** Given 六种容器的密档各一份，When 在 Windows 桌面版打开，Then 画面出现在**同一窗口的视频区**，不新开顶层窗口、不外跳浏览器；进程内可见顶层窗口数不增加。
- **AC1.2** mkv/avi/flv 不再出现 WebView2 的 `DEMUXER_ERROR` 或空白页；mp4/mov/webm 走同一条原生播放面。
- **AC1.3** 页面控制条仍可用：播放/暂停、进度条、音量、全屏、空格/左右/上下/F/Esc；锁定态与未解锁态不可操作。

### US2 老编码与 1080p 基线

- **AC2.1** Given 仓库样本 `mkv.mkv`（MPEG-4 Part 2）、`avi.avi`（MPEG-4 Part 2）、`flv.flv`（Sorenson H.263），When 解码，Then 视频帧数 > 0、首帧宽高与源一致、像素非全黑且存在颜色方差（自动化断言，不靠人眼）。
- **AC2.2** 1080p H.264 与 HEVC 样本各播放 10 s；在 8 逻辑核机器上，进程 CPU 不超过单核 40%，不出现持续掉帧（位置单调推进，单位时间推进量与时钟差 < 5%）。
- **AC2.3** 真实 Xvid/DivX、VP6 样本至少各一份能在 Windows 出帧；没有样本的编码必须在测试报告里标为“未验证”，不得写成已支持。

### US3 几何、层级与 DPI

- **AC3.1** 100% 缩放下，页面 `#stage` 的 CSS 矩形与子窗口客户区矩形误差 ≤ 1 px；窗口缩放、全屏切换后重新上报并保持一致。
- **AC3.2** 150% 缩放下，子窗口位置 = CSS 坐标 × 1.5；`y=0` 出现在窗口客户区顶部（验证没有 Cocoa 翻转）。
- **AC3.3** 页面导航到索引/登录页、锁定、关闭窗口时子窗口隐藏或销毁；不残留半块画面。
- **AC3.4** 子窗口 `WS_EX_NOACTIVATE` 或等效处理，点击视频区不抢走页面输入框焦点；控制条仍能接收键盘。

### US4 音频与音画同步

- **AC4.1** 有音轨的样本能出声；输出为 48 kHz / 立体声 / S16LE；系统音量不因应用内音量调整而改变（软件增益）。
- **AC4.2** 播放位置单调推进；暂停后时钟停住，恢复后从原位置继续；seek 后音频队列清空、时钟重新锚定。
- **AC4.3** 10 分钟播放中，音频主时钟与视频 PTS 的偏差 ≤ 100 ms；超出时允许丢帧/等待，但不得持续累积。实际听感由用户确认（自动化只断言时钟与队列状态）。
- **AC4.4** 无音轨文件仍能按单调时钟播放，不因缺少音频而卡住。

### US5 锁定、失败与回退

- **AC5.1** 锁定/退出/切档/关窗：解码停止、waveOut 复位、子窗口隐藏、读取器关闭；再次解锁可重新打开同一密档。
- **AC5.2** 解码失败、容器损坏、子窗口创建失败：页面显示中文原因，不 panic、不白屏。
- **AC5.3** ffmpeg DLL 缺失属**打包/安装完整性失败**：`SAFEMEDIA_SELFTEST=1` 在发版前必须失败并给出中文提示；正常包内不得出现。若用户手工删除 DLL，Windows 加载器报错属系统行为，页面不承诺接管。

### US6 明文红线

- **AC6.1** 桌面原生路径下，解密数据只在进程内存：播放期间（含 seek、取消、锁定）在 `%TEMP%`、`%LOCALAPPDATA%`、库根与应用数据目录**零明文残留**；目录里除 `.svid` 外不新增文件。
- **AC6.2** 原生路径不向 `127.0.0.1` 发媒体请求；CLI 浏览器模式仍走环回，两者可区分。
- **AC6.3** 页面与日志不打印明文、密钥或完整文件内容；错误只含容器/编码/原因。

### US7 工具链、许可证与体积

- **AC7.1** Windows 构建脚本固定 ffmpeg 源码 URL + sha256、NASM 与工具链版本；配置日志必须出现 `License: LGPL version 2.1 or later`。
- **AC7.2** 产物必须只有 5 个必需 DLL；不得出现 `avfilter` / `avdevice` / `ffmpeg.exe`；DLL 依赖只能是系统 DLL 与这 5 个库。
- **AC7.3** 发行 zip ≤ 60 MB；zip 内含 `safemedia.exe`、`safemedia-cli.exe`、5 个 DLL、`许可/` 与 `说明.txt`。
- **AC7.4** 包内自检：`SAFEMEDIA_SELFTEST=1 safemedia.exe` 能加载 5 个 DLL 并打印 ffmpeg 版本，不需打开窗口。

### US8 回归

- **AC8.1** macOS 现有 L1/L2/L3 全绿；`go test -race ./internal/play/...` 全绿；macOS 播放行为不变。
- **AC8.2** `internal/...` 与 `cmd/...` 仍可 `CGO_ENABLED=0` 交叉编译；Windows 的 cgo 只在 `desktop/`。
- **AC8.3** CLI `seal/play` 输出与退出码不变；Windows v0 的登录、账户、封存、库根切换、拖放/选择器不退化。
- **AC8.4** 现有 `.svid` v1 可直接播放；不改头部布局、不重封存。

---

## 6. 非功能需求

- **NFR-1 明文红线**：只在内存交给解码器与显示层，不落盘、不经环回；关闭/锁定即清。
- **NFR-2 引擎纯度**：`internal/` 与 `cmd/` 不得 import ffmpeg/Wails/Win32；只定义接口。
- **NFR-3 依赖**：Windows 不新增 Go 第三方依赖；waveOut/Win32 通过 `syscall` 或 `desktop/` 内 C 胶水调用。新增依赖须回评审门。
- **NFR-4 体积**：发行 zip ≤ 60 MB；5 个 DLL 目标 ≤ 25 MB。
- **NFR-5 性能**：1080p H.264/HEVC 软解在 8 逻辑核机器上 CPU ≤ 单核 40%，不持续掉帧；4K 不在 v1 验收。
- **NFR-6 可测性**：帧非空/尺寸/时钟推进/seek/无残留必须能自动化；真实听感与拖动手感列人工验收。
- **NFR-7 失败可见**：任何失败在页面显示中文原因；不 panic、不白屏。
- **NFR-8 可复现**：ffmpeg 版本、工具链、configure 命令、DLL 列表固定；构建产物可重复。

---

## 7. 三层测试映射

| 层 | 内容 | 关键文件 |
|---|---|---|
| **L1 单元** | Windows 几何换算（CSS→物理像素、DPI 1.0/1.5）、子窗口状态机、waveOut 队列/时钟锚点、`ReadAt` 边界、`Close` 幂等；引擎 `NativeSession` 状态机与坐标语义 | `desktop/playerwin/*_test.go`、`internal/play/native_test.go` |
| **L2 集成** | 假解码器 + 假窗口/假音频：页面 → `/player/rect` → 子窗口矩形；打开/暂停/seek/锁定；失败中文原因；mp4/webm 回退 | `tests/integration/desktop_flow_test.go`、`desktop/*_test.go` |
| **L3 端到端** | 真 ffmpeg + 真 Wails 窗口：六种容器出帧、1080p CPU、seek、无索引降级、包内自检、体积与许可证；截图/像素统计 | `tests/e2e/REPORT.md`、`tests/e2e/*_test.go` |

**人眼/人耳验收**：真实画面内容是否正确、音频是否跟画面同步、拖动/全屏手感。自动化只能断言“帧非空/尺寸/时钟/队列”，显示层像素不回 CPU 或需要截屏统计。

---

## 8. 开放决策（实现者按宪法红线与实测结果拟定，**待追认**）

- **D1 音频 v1 用 waveOut**：简单、无 Go 依赖；WASAPI 作为后续里程碑。若用户要求更低延迟或设备切换，需提前改验收。
- **D2 画面 v1 用 GDI**：1080p 实测余量足够；D3D11 只在 4K/HDR/目标机掉帧时做。
- **D3 所有容器在 Windows 桌面模式都走原生面**（含 mp4/mov/webm），与 macOS 行为一致；浏览器 `<video>` 只作为原生不可用时的回退。
- **D4 Win32/waveOut 用 `syscall` 或 `desktop/` 内 C 胶水**，不新增 `golang.org/x/sys` 直接依赖；若实现发现 `syscall` 不足以表达 COM/DPI API，再单独评审。
- **D5 硬件解码后置**：v1 以软解满足 1080p；HEVC 4K/硬解不在本轮验收。若老板要求 4K，需要追加 D3D11VA 里程碑与样本。
- **D6 版本号建议 v1.1.0**（Windows 原生播放面）；具体版本由发布评审决定。

---

## 9. 评审门（请确认后进入实现）

1. **架构**：Windows 子窗口 + GDI + waveOut；解码复用 `desktop/media`；`internal/play` 只改坐标语义（CSS→后端换算）。是否接受？
2. **音频**：v1 用 waveOut、WASAPI 后置；是否接受 20–100 ms 延迟与设备切换限制？
3. **画面**：v1 GDI、D3D11 后置；1080p 软件解码为验收基线，4K/HDR 不在本轮；是否接受？
4. **范围**：先交付六种容器 + H.264/HEVC/老编码软解；真实 Xvid/DivX、VP6 样本需要补齐；是否接受“无样本的编码标为未验证”？
5. **包体**：自建最小 ffmpeg 7.1，5 DLL 约 16.7 MB，整包预估 18–22 MB；是否接受新增 LGPL 依赖与 60 MB 门禁？

---

## 10. 参考

- 需求：[`docs/requirements.md`](../../docs/requirements.md) FR-7 / FR-8、§5 非目标。
- 既有规格：[`specs/003/spec.md`](../003/spec.md)（macOS 原生播放面、AVIO、seek 两段式）、[`specs/002/spec.md`](../002/spec.md)（Wails 外壳、锁定语义、注入式接口）。
- ADR：[`docs/adr/0003-native-ffmpeg-player.md`](../../docs/adr/0003-native-ffmpeg-player.md)。
- 术语：[`CONTEXT.md`](../../CONTEXT.md)（密档/封存/启封/原生播放面/舞台区域/解码器）。
- 外部：ffmpeg `AVIOContext`/`avformat_open_input` 文档；Win32 `CreateWindowEx`/`SetWindowPos`/`StretchDIBits`；`waveOutOpen`/`waveOutGetPosition`；Wails v2 `windows.Options.WindowClassName`。
