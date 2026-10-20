# 003 · 实施计划：三种容器 + 窗口内原生播放面（最小 LGPL ffmpeg）

> 状态：**已实施**（M1–M5 完成，见 `tasks.md`）。规格：[`spec.md`](spec.md)。
> 架构决策记录：[`docs/adr/0003-native-ffmpeg-player.md`](../../docs/adr/0003-native-ffmpeg-player.md)。

---

## 1. 结论（要建什么）

```
┌─ 桌面外壳 safemedia.app ─────────────────────────────────────────┐
│  Wails 窗口                                                      │
│   ├─ WKWebView（页面：索引 / 登录 / 播放控制条）                    │
│   └─ NSView（原生视频面，贴在 webview 之上，按页面报的矩形定位）      │
│         ├─ AVSampleBufferDisplayLayer   ← 视频帧（YUV，GPU 直吃）   │
│         └─ AVSampleBufferAudioRenderer  ← 音频                     │
│              └─ AVSampleBufferRenderSynchronizer（统一时钟/音画同步）│
│                                                                  │
│  Go: desktop/player（cgo）                                        │
│         └─ desktop/media：ffmpeg demux + decode → AVFrame          │
│                └─ 自定义 AVIO 回调 ← io.ReaderAt ← vault.Reader     │
└──────────────────────────────────────────────────────────────────┘
```

- **明文路径**：`.svid` → `vault.Reader`（分块 AES-GCM 解密）→ `io.ReaderAt` → ffmpeg AVIO 回调 → 解码帧在内存 → 显示层。**不写临时文件、不发 HTTP、不经环回**。
- **CLI 不变**：CLI 不注入 `Native`，仍用浏览器 `<video>` + 环流；`internal/play` 零 cgo。

## 2. 变更清单

| 文件 | 作用 | 类型 |
|---|---|---|
| `internal/vault/whitelist.go` | `DetectContainer` 增 matroska / `RIFF…AVI ` / `FLV` 三个魔数分支 | 改 |
| `internal/vault/format.go` | 容器 hint 4/5/6 + MIME 映射（`video/x-matroska`、`video/x-msvideo`、`video/x-flv`） | 改 |
| `internal/seal/*` | 无改动即跟随（输入展开只经 `DetectFileContainer` 一个闸门）；补用例 | 测 |
| `internal/play/native.go` | `NativePlayer`/`NativeSession` 接口 + `/player/*` 控制 API + `/play/open` 语义 + `isNativeAPI` | 新 |
| `internal/play/page.go` | 原生播放页模板（控制条 + 快捷键 + 几何回报），无 `<video>` | 改 |
| `internal/play/library.go`、`play.go` | 注入 `Native` 后改走原生面；打开时把 `vault.Reader` 交给外壳 | 改 |
| `internal/play/core.go` | 锁定态对 `/player/*`、`/play/open` 回 403（不回登录页 HTML）；锁定/关闭时关会话 | 改 |
| `desktop/media/` | ffmpeg cgo 封装：Open/Next/Seek + 自定义 AVIO + `ProbeSeekableFile` | 新 |
| `desktop/player/` | 播放会话：解码循环、包 `CMSampleBuffer`、Objective-C 视图/显示层/同步器、几何与显隐 | 新 |
| `desktop/native.go` | 把 `play.NativePlayer` 接到 `desktop/player`，翻译 `ErrNoIndex` | 新 |
| `desktop/main.go` | 构造引擎时注入 `Native: newNativePlayer()` | 改 |
| `tools/ffmpeg-sdk/build.sh` | 从源码构建最小 LGPL ffmpeg（固定 URL+sha256、LGPL 断言、许可证落盘） | 新 |
| `tools/ffmpeg-sdk/bundle.sh` | dylib 装进 `.app/Contents/Frameworks`，`install_name` 改 `@rpath`，重签 | 新 |
| `Makefile` | `ffmpeg-sdk`、`desktop-dylibs`、`dist` 打许可证 + **60MB 体积门禁** | 改 |
| `desktop/player/playertest/` | 测试专用：屏幕外窗口 + run loop 驱动（定 OS 线程） | 新 |

## 3. 关键设计决定

1. **不用 mpv**（见 spec §2.5）：mpv ≥0.37 裸依赖 libplacebo/libass，无开关；我们只要 demux+decode。
2. **显示交给系统**：`AVSampleBufferDisplayLayer` + `AVSampleBufferAudioRenderer` + 同步器。不自绘、不做色彩转换、不自己算音画同步。
3. **AVIO 回调而不是临时文件/HTTP**：`media.Open(io.ReaderAt, size)`，读操作直接落到 `vault.Reader.ReadAt`（已加锁，见 002 的并发修复）。
4. **`Seek` 是「能不能」两段式**：打开时 `ProbeSeekableFile` 预判（一次性解码器，失败不污染播放会话）；运行中若返回 `ErrNoIndex` 则降级为不可跳转并让页面禁用进度条。**不可跳转时绝不调用底层 Seek**——失败会让解封装器进坏状态。
5. **会话生命周期**：`/player/close`、锁定、窗口关闭都会 `Close()`；`Close` 先叫停解码循环并等它退出，再释放解码器与视图（否则 use-after-free，真崩过）。
6. **控制条不覆盖画面**：视频区下方常驻（`spec` D7），全屏时由外壳把窗口切全屏、视频区仍按页面矩形贴。

## 4. 里程碑（全部完成）

| 里程碑 | 内容 | 证据 |
|---|---|---|
| **M1 工具链** | `make ffmpeg-sdk` 产出 5 个 dylib（≈13.9 MB），LGPL 断言、sha256 固定、许可证落盘 | 构建日志；`libavfilter` 不存在 |
| **M2 解码层** | `desktop/media`：demux+decode；四类样本（mp4/mkv/avi/flv）逐帧出画；`ProbeSeekableFile` | `desktop/media/*_test.go`（含真实样本） |
| **M3 显示层** | `desktop/player`：显示层/同步器/视图；坐标翻转；真播放（mkv/avi/flv/mkv_cues）；seek；关闭 | `desktop/player/player_real_test.go`（真窗口，`-race`） |
| **M4 引擎接线** | `NativePlayer` 接口、`/player/*`、`/play/open`、页面模板、锁定语义 | `internal/play/native_test.go`（7 个用例） |
| **M5 分发** | dylib `@rpath` 打包、重签、许可证与源码获取说明、体积门禁 | `make dist` 产物；`codesign --verify` |

## 5. 复杂度与取舍（Complexity Tracking）

| 引入的复杂度 | 为什么需要 | 被否的更简单方案 |
|---|---|---|
| cgo + 5 个 dylib（+13.9 MB） | 浏览器引擎不解码 Xvid/Sorenson/VP6/DTS；这是用户真实收藏的编码 | 纯 Go 重封装：只覆盖 H.264/HEVC/VP9/AV1 容器；Chromium 壳：+129~298 MB、绑定停更 |
| Objective-C 视图叠加 + 几何同步 | 视频不进 webview（浏览器只会 `<video>` 解码） | 独立播放器窗口：破坏「一个 app 内解决」；外部播放器：明文离开 app |
| 自写 cgo 绑定 | 无维护中的 Go 绑定覆盖 AVIO 自定义读 + 样本缓冲输出 | 引第三方绑定（多数只做编码/转码，且不带流回调） |
| 自绘控制条 | 原生面无浏览器控件 | `<video>` 控件：原生面下不存在 |

**红线复核**：明文只在内存（AVIO + 解码缓冲），不落盘；`ACK` 见 `desktop/player` 的「目录里只应有 .svid」用例。

## 6. 风险与已证实/未证实

- **已证实**：Wails 窗口内可插入并命中原生视图（`hitTest`），视图自身能出像素；ffmpeg 能解四种容器；系统显示层进入 `rendering` 且时钟推进；dylib `@rpath` 打包后换机可运行（同一二进制在本机解压即跑）。
- **未自动化**：「人眼看到画面内容正确」需要人看（`AVSampleBufferDisplayLayer` 的像素不回到 CPU）。已自动断言的是：帧解码成功、样本缓冲被接受、显示层 `status=rendering`、时钟推进、位置更新。**验收时请看一次真实播放**。
- **平台**：Objective-C / AVFoundation 只用 macOS API；Windows/Linux 外壳仍未做（spec 范围外）。