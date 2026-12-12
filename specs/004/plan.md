# 004 · 实施计划：Windows 原生播放面（子窗口 + GDI + waveOut）

> 状态：**预审稿**，与 `spec.md` 一起过评审门；通过后才进入实现。
> 规格：[`spec.md`](spec.md)。需求：[`docs/requirements.md`](../../docs/requirements.md) FR-8。
> 本阶段只交付规格与可行性验证；**不写产品代码**，spike 全部在 `%TEMP%\sm-spike`，不进仓库。

---

## 1. 结论（要建什么）

```
┌─ Windows 桌面版 safemedia.exe（Wails 2.16 + WebView2）──────────────┐
│  Wails 顶层窗口（WindowClassName = safemediaWindow）                  │
│   ├─ WebView2（登录 / 索引 / 播放控制条 / 封存面板）                    │
│   └─ Win32 子窗口 "SmVideoSurface"（WS_CHILD，HWND_TOP）               │
│         └─ GDI StretchDIBits ← BGRA 帧（v1；D3D11 后置）                │
│                                                                      │
│  Go: desktop/playerwin（windows）                                     │
│         ├─ 解码 goroutine：desktop/media（ffmpeg cgo）                 │
│         │      └─ 自定义 AVIO ← io.ReaderAt ← vault.Reader             │
│         ├─ 显示/窗口线程：Win32 消息循环 + 子窗口                       │
│         └─ 音频 goroutine：waveOut 48 kHz 立体声 S16LE                  │
└──────────────────────────────────────────────────────────────────────┘
```

- **明文路径**：`.svid` → `vault.Reader` → `io.ReaderAt` → ffmpeg AVIO → BGRA 帧 → GDI 子窗口。**不写临时文件、不发 HTTP、不经环回**。
- **引擎不变薄**：`internal/play` 只定义 `NativePlayer`/`NativeSession`，不 import cgo/Wails/Win32；Windows 实现由外壳注入。
- **CLI 不变**：CLI 不注入 Native，仍走 WebView2/浏览器 `<video>` + `127.0.0.1`。
- **与 macOS 的关系**：`desktop/media` 的解封装/解码代码复用；显示层完全重写为 Win32；macOS 只做坐标语义的等价重构（翻转从前端移进 macOS 后端）。

## 2. 第一阶段已完成（spike 证据）

| 步骤 | 结果 | 证据位置 |
|---|---|---|
| 工具链 | w64devkit v2.12.0 / GCC 16.2.0 同时编 ffmpeg 与 cgo；Zig 0.17.1 也可 | `spec.md` §2.1 |
| 解码 | 仓库 mkv/avi/flv + 自制 1080p H.264/HEVC/MPEG-4 全部出帧；首帧 PNG 非空 | `spec.md` §2.2 |
| 窗口 | GDI 1080p→1280×720 单帧 1.1–1.3 ms；1080p 播放 CPU 12–26% 单核 | `spec.md` §2.3 |
| 覆盖 | Wails 2.16 窗口内 `WS_CHILD` + `HWND_TOP` 盖住 WebView2，截图绿色块与页面背景可区分 | `spec.md` §2.4 |
| 体积 | 最小 5 DLL 16.7 MB；Wails 外壳 + 5 DLL 的 zip 15.1 MB | `spec.md` §2.5 |
| seek | 无 Cues mkv 探测为不可跳转且不破坏顺序播放；有索引文件正常 | `spec.md` §2.6 |

**未完成**：真实音频输出与音画同步、150% DPI、真实拖动手感。它们是实现阶段的门禁，不是本阶段能宣称的结论。

## 3. 变更清单

| 文件/目录 | 作用 | 类型 | 预估 |
|---|---|---|---|
| `desktop/media/media.go` | 拆出平台无关代码；保留 AVIO/解码/重采样/`ProbeSeekable` | 改 | ~100 行移动 |
| `desktop/media/link_windows.go` | Windows cgo 头文件、`.dll.a` 链接参数 | 新 | ~20 行 |
| `desktop/media/link_darwin.go` | 把现有 `#cgo` 指令原样搬入 | 新 | ~20 行 |
| `desktop/playerwin/` | Win32 子窗口、消息循环、GDI 出帧、几何、状态机 | 新 | 700–1000 行 Go+C |
| `desktop/playerwin/audio_waveout.go` / `.c` | waveOut 队列、`waveOutGetPosition` 主时钟、软件音量 | 新 | 400–600 行 |
| `desktop/native_windows.go` | `play.NativePlayer` 到 `playerwin` 的适配；错误翻译 | 新 | ~120 行 |
| `desktop/native_stub.go` | 保留给非 Windows 的 stub（Linux 等） | 改 | 少量 |
| `desktop/main.go` | 注入 `newNativePlayer()`；设置 `WindowClassName`；启动时 `media.Version()` 自检 | 改 | ~30 行 |
| `internal/play/native.go` | `SetFrame` 改用 CSS 坐标（不再在前端翻转） | 改 | ~10 行 |
| `internal/play/page.go` | 矩形上报保持 CSS 坐标；必要时带 `dpr` | 改 | ~5 行 |
| `desktop/player/player.go` | macOS 后端接收 CSS 坐标并执行 `vh-y-h` 翻转 | 改 | ~10 行 |
| `tools/ffmpeg-sdk/build-windows.*` | 固定源码/工具链/NASM；构建最小 LGPL；许可证落盘 | 新 | 300–400 行 |
| `tools/ffmpeg-sdk/bundle-windows.*` | 5 DLL 进发行目录、依赖检查、自检 | 新 | ~150 行 |
| `Makefile` | `ffmpeg-sdk-windows`、`desktop-windows` 改 cgo、`desktop-windows-dlls`、60 MB 门禁 | 改 | ~80 行 |
| `docs/requirements.md` | FR-8 与 FR-7/非目标平台化修订 | 改 | 见本次提交 |

## 4. 里程碑与体量

总计预估 **13–20 人日**（单人；熟悉 Wails/Win32 取低值）。测试任务按宪法 II 排在实现之前。

| 里程碑 | 内容 | 预估 | 完成判据 |
|---|---|---:|---|
| **M0 规格与 spike** | 本文件 + `spec.md` + `tasks.md`；工具链/解码/窗口/覆盖/体积验证 | 1–2 天（已完成） | 用户过评审门 |
| **M1 工具链** | `build-windows` 固定 URL+sha256+NASM；configure 断言 LGPL；5 DLL；许可证 | 1–2 天 | 冷构建可复现；DLL 依赖只有系统库与 5 库 |
| **M2 解码层** | `desktop/media` 拆分平台；Windows cgo；六种容器/老编码样本 | 1–2 天 | 真实样本逐帧出帧；`ProbeSeekable` 语义通过 |
| **M3 窗口与几何** | 顶层 HWND 发现；子窗口创建/置顶/隐藏；DPI 换算；消息循环 | 2–3 天 | 100%/150% 矩形误差 ≤ 1/2 px；盖住 WebView2 |
| **M4 显示循环** | 解码/显示双线程；帧槽；PTS 调度；丢帧；暂停/seek/切档 | 2–3 天 | 1080p 30 fps 不掉帧；无 use-after-free |
| **M5 音频与同步** | waveOut 队列；主时钟；暂停/恢复/seek；软件音量 | 3–4 天 | 10 分钟漂移 ≤ 100 ms；无音轨可播；人耳确认 |
| **M6 引擎接线** | `SetFrame` 语义迁移；macOS 等价重构；Windows 注入；失败提示/回退 | 1–2 天 | L1/L2 全绿；`/player/*` 语义不变 |
| **M7 打包** | 5 DLL 随包；selftest；60 MB 门禁；许可证与说明；zip | 1–2 天 | 包内 exe 可启动；zip ≤ 60 MB；中文文件名正常 |
| **M8 L3 与文档** | 真 Wails 播放、截图/像素统计、CPU、seek、红线；REPORT/手册/AGENTS | 2–3 天 | L3 全 PASS；人眼/人耳验收记录 |

**关键路径**：M3（窗口/DPI）→ M4（显示）→ M5（音频同步）。解码（M2）风险较低，工具链（M1）已由 spike 降为低风险。
## 5. 关键设计

### 5.1 解码层拆分

- `media.go` 目前整文件带 `//go:build darwin`，但它除了 cgo 链接指令外没有 Objective-C 依赖。计划：
  - 把 `package media` 的 Go 逻辑移到无平台标签的文件；
  - `#cgo CFLAGS/LDFLAGS` 分别放 `link_darwin.go` / `link_windows.go`；
  - 保持 `Open/Next/Info/Seek/Close/ProbeSeekable` 的签名与行为不变，macOS 测试不改预期。
- Windows 链接用 `-l:libavformat.dll.a` 等显式文件名。spike 实测：Zig 对 `-lavformat` 只找 `avformat.lib`/`avformat.dll`，找不到自建 minGW 的 `libavformat.dll.a`；显式 `-l:` 解决。
- 运行 DLL 与 exe 同目录；不设置 `SetDllDirectory`。

### 5.2 窗口与显示

- Wails 选项 `Windows: &windows.Options{WindowClassName:"safemediaWindow"}`；不要依赖 Wails 内部包。
- 子窗口类 `SmVideoSurface`，风格 `WS_CHILD | WS_VISIBLE`，扩展风格 `WS_EX_NOACTIVATE`；父窗口为客户区。
- 创建在固定 OS 线程（`runtime.LockOSThread`），消息循环 `GetMessage`/`PeekMessage`；关闭时 `PostMessage(WM_CLOSE)` 并等待线程退出。
- 帧槽：最多 3 个 1920×1080 BGRA 缓冲（约 24 MB）轮转；解码线程写、UI 线程读，互斥或交换指针；不每帧分配。
- `WM_PAINT`：`StretchDIBits` 把当前帧按 letterbox 画到客户区；`WM_ERASEBKGND` 返回 1。
- 几何：`SetFrame(cssX, cssY, cssW, cssH, cssVH)`；Windows 后端 `scale = GetDpiForWindow(parent)/96`，`SetWindowPos(child, HWND_TOP, round(cssX*scale), round(cssY*scale), ...)`。**不做 y 翻转。**
- 全屏：页面继续上报 client rect；不另建窗口，不改变 Wails 全屏逻辑。

### 5.3 音频与主时钟

- `waveOutOpen` 用 `WAVE_MAPPER`（默认设备），格式 48 kHz/2ch/16-bit；4 个 20 ms 缓冲，队列深度 80 ms。
- 音频线程从 `media.Next` 的 `AudioChunk` 取 S16LE，软件增益后写入空闲 `WAVEHDR`；轮询 `WHDR_DONE` 回收。
- 主时钟：
  - 有音轨：`waveOutGetPosition` 的 `MMTIME.TIME_BYTES` → 秒；首帧锚点 `anchorMediaPTS`/`anchorPosition`；
  - 无音轨：`QueryPerformanceCounter`；
  - 暂停：记录暂停时刻，恢复时平移锚点；
  - seek：`waveOutReset`、丢弃旧缓冲、清空重采样器、重建锚点。
- 视频调度：`masterTime >= frame.PTS` 时显示；若 `masterTime - frame.PTS > 100ms` 丢帧；否则等待。两路（音/视频）都不能互相饿死；解码循环在音频队列满时可先处理视频，反之亦然。
- 音量：软件乘增益，范围 0–1；不改系统音量。

### 5.4 生命周期

`Close` 的顺序（与 macOS 的 use-after-free 教训一致）：

1. 置 `closing`，停止解码循环；
2. `waveOutReset` + 关闭 waveOut；
3. `PostMessage(WM_CLOSE)` 给窗口线程并等待退出；
4. 释放 `media.Decoder`、帧缓冲、`vault.Reader`（如果会话持有）；
5. 清状态，允许重复调用。

锁定/切档/窗口关闭都走同一路径。`/player/close` 返回 204；无会话时控制接口 409。

### 5.5 打包与自检

- `make ffmpeg-sdk-windows`：下载 ffmpeg 7.1 源码、校验 sha256、用 w64devkit 构建到 `.sdk/ffmpeg-win`；生成 `许可/`。
- `make desktop-windows`：`CGO_ENABLED=1 CC=<w64devkit>\gcc.exe wails build ...`；随后 `bundle-windows` 把 5 DLL 放到 `desktop/build/bin/windows` 的 exe 同目录。
- `make dist-windows`：复制 `safemedia.exe`、`safemedia-cli.exe`、5 DLL、`许可/`、`说明.txt`；`SAFEMEDIA_SELFTEST=1` 跑包内 exe；压缩后跑 `ziputf8`；检查 zip ≤ 60 MB。
- 自检：`selfTest()` 在非 darwin 也调用 `media.Version()`，打印版本；不开窗口。若 DLL 缺失，进程会在加载器阶段失败——这是包完整性失败，发版前由自检和文件清单拦截。

## 6. 测试策略

### L1（单元）

- 几何换算表：CSS(0,0,1280,720,vh=720) @ DPI 1.0 → (0,0,1280,720)；@1.5 → (0,0,1920,1080)；CSS 顶部矩形不能被翻到底部。
- 子窗口状态机：create/show/hide/resize/close 幂等；关闭后 `SetFrame` 不 panic。
- waveOut 队列：空闲缓冲回收、暂停/恢复、reset；时钟单调、seek 重锚。
- `media` 的 `ReadAt` 越界/EOF；`ProbeSeekable` 失败后顺序仍可读。

### L2（集成，进程内）

- 假解码器 + 假窗口/音频：页面 `/player/rect` → `SetFrame` 收到 CSS 坐标；Windows 适配器用假 DPI 得到预期物理矩形（不真的建窗口）。
- `/play/open`、`/player/play|pause|seek|volume|state|close` 状态机；锁定态 403；无会话 409；失败中文原因。
- mp4/webm 回退：原生不可用时仍走浏览器 `<video>`；`no-store` 保留。
- macOS 回归：现有 `native_test.go` 更新语义后全绿；`go test -race ./internal/play/...`。

### L3（端到端）

- 真 Wails 窗口 + 真 ffmpeg：六种容器各打开一次；断言子窗口存在、矩形匹配、帧非空（截图统计）、位置推进。
- 1080p H.264/HEVC/MPEG-4 各 10 s：CPU、掉帧、时钟差；记录 `tests/e2e/REPORT.md` Pre/Post 对比。
- seek：有索引跳转成功；无 Cues mkv 显示“无法拖动”且继续顺序播放。
- 红线：播放/seek/锁定后目录零明文；无媒体 HTTP 请求。
- 包：`SAFEMEDIA_SELFTEST=1`、5 DLL 列表、许可证、zip 大小与 UTF-8 文件名。

**无法自动化**：真实画面内容正确性、音频听感、拖动/全屏手感；在报告里列为人工验收，不写成 PASS。

## 7. 体积预算

| 项目 | 实测/预估 | 备注 |
|---|---:|---|
| ffmpeg 5 DLL（未压缩） | 16.7 MB | 7.1 最小构建 |
| ffmpeg 5 DLL（zip） | 7.2 MB | 单独压缩实测 |
| Wails 外壳 exe | 21.4 MB | Wails 2.16 spike；实际会多播放器代码 |
| 外壳 + 5 DLL（zip） | 15.1 MB | 临时打包实测 |
| 加 CLI/说明/许可证（预估） | 18–22 MB | 60 MB 门禁余量充足 |

预算上限 25 MB（DLL）与 60 MB（整包）；超出即失败，不允许把 avfilter/avdevice/ffmpeg.exe 带进来。

## 8. 风险与应对

| 风险 | 影响 | 应对 |
|---|---|---|
| 老编码样本不足（Xvid/DivX、VP6、WMV3、AC-3/DTS） | 以为支持、实际容器时序/解码失败 | 实现阶段补真实样本；无样本的编码在报告标“未验证”；先覆盖仓库 MPEG-4 ASP/Sorenson |
| 音画同步 | 声音与口型错位、时钟漂移 | 音频主时钟；10 分钟漂移测试；丢帧阈值；无音轨用 QPC；人耳验收 |
| waveOut 设备切换/延迟 | 拔耳机后无声、延迟高 | v1 接受 20–100 ms；设备切换失败给中文原因；WASAPI 作为后续里程碑 |
| 子窗口与 WebView2 层级 | 画面被盖住/闪烁 | 已实测 `HWND_TOP` 可用；锁定/导航隐藏；`WM_ERASEBKGND` 返回 1 |
| DPI/WebView2 缩放 | 画面错位 | `GetDpiForWindow` 换算；150% 用例；矩形误差门禁 |
| DLL 缺失在加载器阶段崩溃 | 无中文页面 | 包内自检 + 文件清单；用户手工删除属系统加载器行为 |
| LGPL 合规 | 分发风险 | 动态链接、5 DLL、许可证全文 + 源码获取、可替换；配置断言 LGPL 2.1+ |
| 体积门禁 | 无法发版 | 最小构建实测 16.7 MB；CI 中断言 DLL 列表与 zip 大小 |
| Windows 线程/窗口销毁顺序 | use-after-free/崩溃 | 固定 OS 线程；先停解码与音频，再销毁窗口；`Close` 幂等；`-race` |

## 9. 执行顺序与门禁

1. 用户过 `spec.md` §9 评审门。
2. 按 `tasks.md` 先补测试（L1/L2 的假实现），再写实现。
3. M1/M2 完成后先跑一次真实解码与包内自检；不通过不进入窗口/音频。
4. M3/M4 完成后跑 100%/150% 几何与 1080p 显示；不通过不进入音频。
5. M5 完成后跑 10 分钟漂移与锁定清理；不通过不打包。
6. M7/M8 生成 `tests/e2e/REPORT.md`；L3 全 PASS 且人工验收记录齐全才交付 QA。

## 10. 复现命令（spike 摘要）

```powershell
# 工具链：w64devkit v2.12.0 + NASM 2.16.03 + ffmpeg 7.1 源码
$env:PATH = "<w64devkit>\bin;<nasm>;$env:PATH"

# 构建最小 ffmpeg（详见 tools/ffmpeg-sdk/build-windows.*）
./configure --prefix=<sdk> --arch=x86_64 --target-os=mingw32 `
  --disable-gpl --disable-nonfree --disable-network --disable-doc --disable-debug `
  --disable-programs --disable-encoders --disable-muxers --disable-devices `
  --disable-avfilter --disable-avdevice --disable-autodetect `
  --enable-shared --disable-static
make -j8 && make install

# cgo
$env:CGO_ENABLED = "1"
$env:CC = "<w64devkit>\bin\gcc.exe"
go build -o spike.exe .
```

Spike 的原始日志、首帧 PNG、窗口截图、Wails 覆盖截图与打包体积均保存在 `%TEMP%\sm-spike`，未入库；结论已固化到 `spec.md` §2。