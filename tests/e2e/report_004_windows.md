## 004 Windows 原生播放面（Native Playback · M7/M8 验收）

> 本段由 **Windows 11 x64** 上的真窗口 E2E 采集（`tools/wine2e` 驱动发行包里的 `safemedia.exe`），
> 与上方 001–003 的 macOS 结果分处不同机器；证据目录 `%TEMP%\safemedia-e2e-six`（6 张视频子窗口截图、整窗截图、`e2e.log`、`summary.json`）。
> 被测二进制：`dist/safemedia_1.0.0_windows_amd64/safemedia.exe`（cgo + 5 个 ffmpeg 7.1 DLL，同一目录加载）。

| # | 容器 | 编码 | 时长 | 窗口内出画（960×540 截图） | 暂停/继续 | 进度拖动 | 证据文件 |
|---|------|------|------|------------------------------|-----------|----------|----------|
| 1 | mp4 | H.264 | 10.00s | 非黑 100.0%（亮度均值 88.4 / σ 27.3） | 停在 0.73s，漂移 0.000s | ✅ 5.0 → 5.50s | `video-Big_Buck_Bunny_360_10s_1MB.mp4.png` |
| 2 | mov | H.264 | 13.35s | 非黑 100.0%（均值 199.1 / σ 19.9） | 停在 0.65s，漂移 0.000s | ✅ 6.7 → 7.17s | `video-sample_640x360.mov.png` |
| 3 | webm | VP9 + Opus | 5.77s | 非黑 96.4%（均值 130.5 / σ 88.0） | 停在 0.77s，漂移 0.000s | ✅ 2.9 → 0.44s（回落到 0.007s 关键帧，见下） | `video-sample-5s.webm.png` |
| 4 | mkv | MPEG-4 + AAC | 3.60s | 非黑 97.5%（均值 76.9 / σ 38.3） | 停在 1.03s，漂移 0.000s | 无 Cues → 禁用进度条，中文原因 | `video-mkv.mkv.png` |
| 5 | avi | MPEG-4 + MP3 | 24.00s | 非黑 73.8%（均值 52.0 / σ 53.6） | 停在 0.76s，漂移 0.000s | ✅ 12.0 → 12.00s | `video-avi.avi.png` |
| 6 | flv | Sorenson H.263 + MP3 | 5.56s | 非黑 56.5%（均值 47.5 / σ 46.9） | 停在 0.72s，漂移 0.000s | 无索引 → 禁用进度条，中文原因 | `video-flv.flv.png` |

说明：

- **flv 修正**：004 发现 flv 没有全局索引，`av_seek_frame` 返回成功却把位置留在开头。`ProbeSeekable` 现在按容器直接判为不可跳（`desktop/media` 的 `TestProbeSeekable` 钉住），页面禁用进度条并显示「此视频没有索引，无法拖动进度，只能顺序播放」；seek 被拒绝后顺序播放继续推进（1.05 → 1.45s）。该修正是共享代码，macOS 同样受益（符合规格 §2.6）。
- **webm 的 seek 落点**：`sample-5s.webm` 只有 0.007s / 4.274s 两个 VP9 关键帧，seek 到 2.9s 只能从 0.007s 的关键帧重放，所以位置回落到 0.44s；这是解码器的关键帧语义（AVPlayer 同样如此），不是失败。
- 六份密档全部由发行包 exe 解码；每次播放都在 Wails 主窗口里创建 `SmVideoSurface` 子窗口，截图按 BGRA 统计亮度，确认画面不是全黑。

### 锁定、关窗与包内自检

| # | 场景 | 期望（Pre） | 实测（Post） | 证据 | 判定 |
|---|------|-------------|--------------|------|------|
| 1 | 锁定释放会话（AC3.3） | 锁定后 `/player/*` 403、页面回登录页、会话释放 | `POST /lock` 200 → `/player/state` 403、`GET /` 不再含 `/watch/`；六次 `/player/close` 后子窗口都消失 | `tools/wine2e` 日志 | **PASS** |
| 2 | 关窗无孤儿（AC3.4） | 关窗后进程退出、端口不再监听 | `WM_CLOSE` 后进程 10s 内退出；`127.0.0.1:<port>` 连接被拒 | `tools/wine2e` 日志 | **PASS** |
| 3 | 包内自检（T7.3） | `SAFEMEDIA_SELFTEST=1 safemedia.exe` → 5 DLL 从包内加载、打印解码器版本、登录页 200、退出码 0 | `[selftest] OK 内嵌解码器 7.1（DLL 已从包内加载）` + `[selftest] OK 引擎以锁定态起步、登录页 200；版本 go-safemedia 1.0.0`，退出码 0 | `go test ./tests/e2e -run TestWindowsDistContainsDesktopAndCLI` | **PASS** |
| 4 | 发行包内容（AC5.1 / AC7.x） | 桌面版 + 命令行 + 5 DLL + 许可/ + 说明；zip ≤ 60MB | `safemedia_1.0.0_windows_amd64.zip` **18.8MB**（未压缩 42.0MB），sha256 `75e3cb1c62abff8ea1db820d718f1a8749cc0ce6220128e811d3ef0f593026cc`；无 avfilter/avdevice/ffmpeg.exe；中文名带 UTF-8 标志位 | `make dist-windows` + `tests/e2e/dist_zip_test.go` | **PASS** |
| 5 | 锁定态 403 与无索引降级（T6.6） | 锁定态所有 `/player/*` 403；无索引容器 `ErrNoIndex` 不调用底层 Seek | 同 1；mkv/flv 的 `/player/seek` 返回 `ok=false` + 中文原因，顺序播放继续 | `tools/wine2e` + `desktop/playerwin` 单测 | **PASS** |
| 6 | 明文不落盘（AC4.1，红线） | 原生播放不经环回、页面无媒体 URL；播放页/索引页仍 `no-store` | 桌面版 `NativePlayer` 直接从 `vault.Reader` 读解密流；页面无 `/media/` URL，`no-store` 由 L1/L2 断言钉住；截图只写 `%TEMP%` 证据目录 | `internal/play/native_test.go`、`page_style_test.go`、`tests/e2e/scenarios_test.go` | **PASS** |

### 性能与主时钟（上一轮 M5 实测，同一台机器）

- 1080p 解码（`desktop/media`）：H.264 263 fps、HEVC 135 fps、MPEG-4 Part 2 318 fps。
- 显示循环：60 帧 / 2 秒真实时钟，0 丢帧；音画最大偏差 0.035s。
- 10 分钟连播：媒体时间 609.75s / 墙钟心跳 610.85s，15,430 帧 0 丢帧；−1.10s 全部来自 26 次 seek 后的音频重构（每次 40–200ms），顺序播放段无累积漂移。
- CPU 占用未单独采样（桌面机上有其它进程干扰，单次数字参考价值低）；性能判据取解码 fps、0 丢帧与主时钟差。

### 待人工验证（Windows 004）

- [ ] **150% DPI**：系统缩放 150% 后打开桌面版，确认视频子窗口与页面占位对齐、文字不糊、点击位置正确。
- [ ] **窗口缩放/全屏**：拖动窗口边缘、最大化、全屏，确认视频面跟随重排且没有黑边错位（自动化只覆盖固定 960×540 rect）。
- [ ] **真实拖放**：从资源管理器把 mp4/mkv 拖进窗口，确认 Wails 原生拖放接管并出现封存进度。
- [ ] **拔声卡**：播放中禁用/拔出音频设备，确认不崩溃、画面继续（waveOut 失败应退回 QPC 节拍器并给出原因）。
- [ ] **听感与画面**：人耳确认有声音、音画同步；人眼确认颜色/比例正常（自动化只证明帧非全黑与时钟推进）。
- [ ] **老编码实播**：Xvid/DivX（MPEG-4 Part 2 ASP）与 VP6 没有随包样本，**未验证**；解码器由 ffmpeg 提供，需自备样本按同一流程复跑。

