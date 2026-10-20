# 003 · 任务清单（测试先行）

> 规格：[`spec.md`](spec.md)｜计划：[`plan.md`](plan.md)｜ADR：[`docs/adr/0003-native-ffmpeg-player.md`](../../docs/adr/0003-native-ffmpeg-player.md)
> 图例：`[x]` 完成并有测试/证据｜`[ ]` 未做
> **测试子任务排在实现子任务之前**（宪法 II）。

## M1 工具链（最小 LGPL ffmpeg）

- [x] T1.1 脚本固定源码 URL + sha256，并在解包前校验（不可复现/被篡改就失败）
- [x] T1.2 配置断言：`--disable-gpl --disable-nonfree --disable-network --disable-programs --disable-encoders --disable-muxers --disable-devices --disable-avfilter`；日志必须出现 `License: LGPL version 2.1 or later`
- [x] T1.3 产物断言：5 个 dylib 齐全、`libavfilter.dylib` 不存在、`libavformat` 不链接 `libavfilter`
- [x] T1.4 `Makefile` 目标 `ffmpeg-sdk`（幂等：`.complete` 存在即跳过）与 `desktop-dylibs`
- [x] T1.5 许可证合规：`许可/LICENSE-ffmpeg-LGPL-2.1.txt` + `许可/ffmpeg-源码获取.txt`（版本、URL、configure 行、可替换 dylib 的说明）

## M2 解码层（desktop/media）

- [x] T2.1 **测试先行**：真实样本逐帧解码（mp4 / mkv(Mpeg4-ASP+AAC) / avi(packed B-frames+mp3) / flv(Sorenson+mp3)）——断言宽高、PTS 递增、像素数据非全零
- [x] T2.2 自定义 AVIO：从 `io.ReaderAt` 读，`seek` 支持 `AVSEEK_SIZE`
- [x] T2.3 `ProbeSeekableFile`：一次性解码器探测能否跳转；探测失败不影响后续播放
- [x] T2.4 打开失败的错误面：容器损坏/编码不支持 → 中文原因，不 panic
- [x] T2.5 音频统一成 48 kHz / 立体声 / S16LE（swresample），与显示层声明的 ASBD 一致

## M3 显示层（desktop/player）

- [x] T3.1 **测试先行**：屏幕外窗口里真播 mkv/avi/flv —— 断言显示层 `status=rendering`、时钟推进、位置前进
- [x] T3.2 几何：CSS（左上原点）→ Cocoa（左下原点）转换；`SetFrame` 后可命中
- [x] T3.3 seek：有索引（mkv_cues）可跳；无索引（mkv 无 Cues）返回 `ErrNoIndex` 且**不破坏**顺序播放
- [x] T3.4 `Close` 顺序：先叫停并等解码循环退出、再释放解码器与视图（修掉 use-after-free 崩溃）
- [x] T3.5 音视频独立推进：任一路 renderer 满都不能饿死另一路（曾致时钟 0.2 倍速）
- [x] T3.6 并发安全：`-race -count=3` 全绿（pending 帧、handle、Seek 与解码循环）
- [x] T3.7 **整链**：真密档 → `vault.Reader` → 播放器出画，且目录里除 `.svid` 无任何文件（明文不落盘）

## M4 引擎接线（internal/play）

- [x] T4.1 **测试先行**：注入 `NativePlayer` 后播放页不再含 `<video>`，仍有控制接口；响应头 `no-store`
- [x] T4.2 控制接口状态机：`state/play/pause/volume/rect/close` 落到会话；无会话时 409
- [x] T4.3 不可跳转：`seek` 直接回绝并给中文提示，**不调用**底层 `Seek`
- [x] T4.4 运行中 `ErrNoIndex`：降级为不可跳转，后续 seek 不再碰底层
- [x] T4.5 锁定/关闭释放会话（密钥不留在会话里）
- [x] T4.6 打开失败给中文原因、不留下半死会话
- [x] T4.7 锁定态 `/player/*` 与 `/play/open` 一律 403（不回登录页 HTML）

## M5 分发与回归

- [x] T5.1 dylib 打包进 `.app/Contents/Frameworks`，`install_name` 改 `@rpath`、只留一条可移植 rpath，改后重签
- [x] T5.2 自检：包内不残留构建机绝对路径
- [x] T5.3 `dist` 体积门禁（> 60 MB 直接失败）
- [x] T5.4 `dist` 附 `许可/`（LGPL 全文 + 源码获取方式）
- [x] T5.5 封存侧回归：mkv/avi/flv 可封存、可启封；白名单用例覆盖魔数分支
- [x] T5.6 CLI 回归：不注入 `Native` → 仍走浏览器 `<video>` + 环流，输出与退出码不变
- [x] T5.7 文档：README / 手册 / CONTEXT / AGENTS / requirements（FR-7）
- [x] T5.8 打包自检：`SAFEMEDIA_SELFTEST=1` 跑**包内**可执行文件，断言 dyld 从 `@rpath` 加载 5 个 dylib（`make desktop-selftest`，`dist` 前置门禁；不开窗口）
- [x] T5.9 发行 zip 的非 ASCII 文件名带 UTF-8 标志位（`tools/ziputf8`，`tests/e2e/dist_zip_test.go` 钉住；否则 `unzip` 解出乱码）
- [x] T5.10 `许可/` 由 `build.sh` 生成（LGPL 全文 + 源码获取），而非手工放置

## 未做（明确范围外）

- [ ] Windows / Linux 外壳的原生播放面（AVFoundation 是 macOS API）
- [ ] 字幕、音轨切换、画中画、播放列表
- [ ] 硬件解码开关之外的性能调优（4K 高码率场景未压测）