# ADR 0003 · 窗口内播放用内嵌最小 ffmpeg + AVFoundation，而不是 mpv

- 状态：已采纳（v1.0.0）
- 日期：2026-10-20
- 关联：`specs/003/spec.md`、`specs/003/plan.md`、`docs/requirements.md` FR-7

## 背景

1.0.0 要支持 mkv / avi / flv。实测结论（`specs/003/spec.md` §2）：

- **封存侧几乎白送**：只改 `DetectContainer` 的魔数分支（`.svid` v1 布局不动）。
- **播放侧才是墙**：这三种容器里用户真实收藏的内层编码（Xvid/DivX、Sorenson H.263、VP6、AC-3/DTS）**任何浏览器都不解码**——WKWebView 对 mkv 直接 `NotSupportedError`；Chrome 对 avi/flv 报 `DEMUXER_ERROR_COULD_NOT_OPEN`。换容器救不了编码。
- 结论：只有**内嵌解码器**能让「一个 app 内什么都能播」成立。

## 决策

桌面外壳内嵌**最小 LGPL ffmpeg**（libavformat / libavcodec / libavutil / libswresample / libswscale），解码帧通过 **AVFoundation 的样本缓冲显示层**（`AVSampleBufferDisplayLayer` / `AVSampleBufferAudioRenderer` / `AVSampleBufferRenderSynchronizer`）渲染进贴在 webview 之上的 `NSView`。

- 明文只经内存：`vault.Reader` → `io.ReaderAt` → ffmpeg 自定义 AVIO 回调 → 解码缓冲 → 显示层。
- `internal/play` 只定义 `NativePlayer` 接口，**不引入 cgo**；CLI 不注入它，仍走浏览器 `<video>` + 环回。
- 工具链可复现：`make ffmpeg-sdk`（固定源码 URL + sha256、LGPL 断言、许可证随包）。

## 被否的替代方案

| 方案 | 否决理由（实测） |
|---|---|
| **mpv（libmpv）** | mpv ≥0.37 的 `meson.build` 里 `dependency('libplacebo', version:'>=6.338.2')`、`dependency('libass','>=0.12.2')` 是**裸依赖**，无 `required:` 开关；`meson.options` 里也没有可关掉的选项（v0.37.0 / v0.41.0 都核对过）→ 必然连带 libplacebo+vulkan/glslang 与 libass+freetype/harfbuzz。我们只要 demux+decode，这些是纯负担。 |
| **Chromium（CEF）壳** | CEF macosarm64 minimal 129 MB / standard 298 MB（压缩包）；Go 绑定停更（`cef2go` 2020-12、`richardwilkes/cef` 已归档）；Wails v2 的 darwin 实现是 WKWebView，换引擎＝放弃 Wails。而且它**也只多 matroska**：avi/flv 与老编码照样拒。 |
| **纯 Go 重封装成 mp4** | 只覆盖「浏览器可解码」的编码；avi/flv 与 Xvid/Sorenson 无解。需要自写 demux→mux→偏移映射→索引，工作量最大、覆盖面最小。 |
| **导出明文交给外部播放器** | 明文落盘，踩 FR-4 红线。 |
| **独立播放器窗口 / 外部进程** | 破坏「一个 app 内解决」；外部进程还要求用户另装软件。 |

## 后果

**好的：**

- mkv/avi/flv 与老编码**全部**能播，且 `mp4/mov/webm` 走同一条路（行为一致：一套控制条、一套 seek 语义）。
- 包体可控：5 个 dylib 实测 ≈13.9 MB（`libavfilter` 不编），`.app` 预算 60 MB 有门禁。
- 许可证干净：只有 LGPL 2.1+（动态链接），随包给许可证全文与源码获取方式。
- **明文不落盘更严**：不经环回、不经临时文件，只在进程内存里交给解码器。
- 体积收益：不需要 mp4 封装器/编码器（`--disable-muxers --disable-encoders`）。

**代价：**

- 引入 cgo 与平台相关代码（Objective-C），**只有 macOS**；Windows/Linux 外壳需要各自的原生显示层。
- 播放控制要自绘（原生面没有浏览器控件）。
- 视频面是独立 `NSView`，必须与页面元素做几何同步（滚动/缩放/全屏）。
- 「画面内容是否正确」无法自动断言（显示层像素不回 CPU）；自动化只到「帧解码成功 + 缓冲被接受 + `status=rendering` + 时钟推进」，**人眼验收是交付的一部分**。
- 今后升级 ffmpeg 要重跑 `make ffmpeg-sdk` 并重验四类样本。

## 备注：`brew install mpv` 为何不通

本机处在一个沙箱内，brew 自己的沙箱套不进去（`sandbox-exec: sandbox_apply: Operation not permitted`），`HOMEBREW_AVOID_NESTED_SANDBOXING` 在默认前缀下被直接拒绝。这**不是**选择 ffmpeg 的理由（理由是上面的裸依赖），但它确实让「brew 装 mpv」这条路在本机不可行；自建工具链本来也是发版该走的路。