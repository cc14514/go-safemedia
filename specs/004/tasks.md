# 004 · 任务清单（测试先行）

> 规格：[`spec.md`](spec.md)｜计划：[`plan.md`](plan.md)
> 图例：`[x]` 本阶段完成（规格/spike）｜`[ ]` 未做
> **测试子任务排在实现子任务之前**（宪法 II）。本阶段只到评审门，产品代码一律不在本次提交。

## M0 规格与可行性验证（本阶段）

- [x] T0.1 `spec.md`：范围/非范围、US/AC、接口边界、渲染与音频选型、被否方案、体积与测试策略
- [x] T0.2 `plan.md`：组件拆分、里程碑、体量、风险、打包与门禁
- [x] T0.3 `tasks.md`：测试先行的任务分解
- [x] T0.4 spike：Windows cgo（w64devkit 与 Zig 两条路）
- [x] T0.5 spike：`vault.Reader` 形态的 `io.ReaderAt` → AVIO → demux → decode → swscale；仓库四个样本 + 1080p H.264/HEVC/MPEG-4
- [x] T0.6 spike：GDI 窗口出帧、1080p CPU、首帧/截图非空统计
- [x] T0.7 spike：Wails 2.16 子窗口覆盖 WebView2（像素验证）
- [x] T0.8 spike：最小 LGPL ffmpeg 7.1 构建、DLL 列表/体积/压缩后体积
- [x] T0.9 spike：有索引/无索引 seek 探测结果
- [ ] T0.10 用户过评审门（spec §9）

## M1 工具链（最小 LGPL ffmpeg 7.1，Windows）

- [x] T1.1 **测试先行**：构建脚本固定源码 URL + sha256；篡改/缺失必须失败
- [x] T1.2 **测试先行**：配置日志断言 `License: LGPL version 2.1 or later`；DLL 依赖只能是系统库 + 5 个库
- [x] T1.3 **测试先行**：产物断言 5 个 DLL 齐全；不得有 `avfilter`/`avdevice`/`ffmpeg.exe`
- [x] T1.4 实现 `tools/ffmpeg-sdk/build-windows.*`（w64devkit + NASM；可重复构建）
- [x] T1.5 实现 `tools/ffmpeg-sdk/bundle-windows.*`（5 DLL 进发行目录；许可证与源码获取）
- [x] T1.6 `make ffmpeg-sdk-windows` 幂等（`.complete` 存在即跳过）

## M2 解码层（desktop/media）

- [x] T2.1 **测试先行**：Windows 上仓库 mkv/avi/flv 逐帧解码（宽高、PTS 递增、像素非全零）
- [x] T2.2 **测试先行**：1080p H.264/HEVC/MPEG-4 解码；记录帧数/耗时/首帧尺寸
- [x] T2.3 **测试先行**：`ProbeSeekable` 有索引/无索引；失败后顺序播放仍可读
- [x] T2.4 拆分 `desktop/media` 的平台无关代码与 `link_darwin.go`/`link_windows.go`
- [x] T2.5 Windows cgo 链接（显式 `-l:libav*.dll.a`）；DLL 与 exe 同目录
- [x] T2.6 错误面：损坏容器/不支持编码 → 中文原因，不 panic

## M3 窗口与几何（desktop/playerwin）

- [x] T3.1 **测试先行**：CSS→物理像素换算表（100%/150%；顶部矩形不被翻转）
- [x] T3.2 **测试先行**：子窗口 create/show/hide/resize/close 状态机；关闭后不 panic
- [x] T3.3 **测试先行**：Wails 顶层 HWND 发现（唯一 `WindowClassName`）；失败给中文原因
- [x] T3.4 实现子窗口（`WS_CHILD|WS_VISIBLE`、`WS_EX_NOACTIVATE`、`HWND_TOP`）
- [x] T3.5 固定 OS 线程 + 消息循环；`WM_ERASEBKGND`/`WM_PAINT`
- [ ] T3.6 真机验证 100%/150%、窗口缩放、全屏、页面导航隐藏；截图/像素断言

## M4 显示循环

- [x] T4.1 **测试先行**：帧槽轮转、丢帧阈值、暂停/恢复、seek 重锚（假时钟）
- [x] T4.2 **测试先行**：`Close` 顺序（先停解码 → 停音频 → 销毁窗口 → 释放解码器）；并发 `-race`
- [x] T4.3 解码/显示双线程；最多 3 个 1080p 帧缓冲；不每帧分配
- [x] T4.4 GDI `StretchDIBits`（BGRA、top-down、letterbox）
- [x] T4.5 1080p 30 fps 不掉帧；切档/锁定/关窗无残留

## M5 音频与同步（waveOut）

- [x] T5.1 **测试先行**：waveOut 队列状态机（空闲/已写/完成/复位）；暂停/恢复
- [x] T5.2 **测试先行**：音频主时钟单调、seek 重锚、无音轨回退 QPC
- [x] T5.3 **测试先行**：软件音量不调用 `waveOutSetVolume`；48 kHz/2ch/S16LE 格式断言
- [x] T5.4 实现 waveOut 4×20 ms 队列；轮询 `WHDR_DONE`；`waveOutReset` 路径
- [x] T5.5 音画同步：`masterTime` 调度视频，偏差 >100 ms 丢帧；两路互不饿死
- [ ] T5.6 10 分钟漂移测试；拔设备/打开失败给中文原因

## M6 引擎接线与 macOS 回归

- [x] T6.1 **测试先行**：`SetFrame` 接收 CSS 坐标；`/player/rect` 不再在前端翻转
- [x] T6.2 **测试先行**：macOS 后端等价翻转；现有 `native_test.go` 全绿
- [x] T6.3 `desktop/native_windows.go` 注入；非 Windows stub 保留
- [x] T6.4 `desktop/main.go` 设置 `WindowClassName`；启动自检 `media.Version()`
- [x] T6.5 原生不可用的回退与中文错误；mp4/webm 仍可 `<video>`
- [x] T6.6 `go test -race ./internal/play/...` + 全量 L1/L2

## M7 打包与分发

- [x] T7.1 **测试先行**：zip 必须含 `safemedia.exe`、`safemedia-cli.exe`、5 DLL、`许可/`、`说明.txt`
- [x] T7.2 **测试先行**：zip ≤ 60 MB；DLL 列表精确；中文文件名 UTF-8 标志位
- [x] T7.3 `SAFEMEDIA_SELFTEST=1` 跑**包内** exe，加载 5 DLL 并打印版本
- [x] T7.4 `make desktop-windows` 改 cgo；`make dist-windows` 加 DLL/许可证/门禁
- [x] T7.5 包内不残留构建机绝对路径；不携带 avfilter/ffmpeg.exe

## M8 L3 与文档

- [x] T8.1 真 Wails 窗口 + 真 ffmpeg：六种容器各一次；子窗口矩形/帧非空/位置推进
- [ ] T8.2 1080p H.264/HEVC/MPEG-4 的 CPU/掉帧/时钟差记录到 `tests/e2e/REPORT.md`
- [x] T8.3 seek：有索引成功；无 Cues mkv 显示“无法拖动”且继续播放
- [x] T8.4 红线：目录零明文；原生路径无媒体 HTTP；`no-store` 保留
- [x] T8.5 人工验收清单：真实画面内容、听感、拖动/全屏手感（不得写成自动 PASS）
- [x] T8.6 文档：README / `docs/manual.md` / `CONTEXT.md` / `AGENTS.md` / `specs/004`
- [x] T8.7 新缺陷回流 AGENTS「易错点」

## 明确范围外

- [ ] 4K/HDR、硬件解码显示链（D3D11VA）
- [ ] WASAPI（设备切换/低延迟）
- [ ] 字幕、多音轨、画中画、播放列表
- [ ] Windows 签名/公证/安装器
- [ ] macOS `player.m` 的行为变化（只允许坐标语义等价重构）
