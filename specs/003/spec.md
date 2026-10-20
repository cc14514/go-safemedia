# 003 · 容器支持（mkv / avi / flv）与窗口内原生播放面

> 状态：**待用户过评审门**（见 §9）。通过后再写 `plan.md` → `tasks.md`（测试子任务排在实现任务之前）。
> 需求来源：[`docs/requirements.md`](../../docs/requirements.md) §4 **FR-7** 与 §5 非目标。
> 目标版本：**v1.0.0**（首个正式版）。前置：002 桌面外壳已交付（v0.2.0 已发 Release）。
> 编号说明：本文件内 US/AC 编号是 **003 局部编号**；跨规格引用请写作 `003-US2 / AC2.3`。

---

## 0. 结论先行

用户 2026-10-16 指示：*「下一个版本，我们需要支持 mkv/avi/flv 格式，下一个版本是正式的 1.0.0 版本了」*，随后在方案对比中作出**架构决定**：

> *「我更倾向于在一个 app 内解决问题，哪怕体积膨胀到 60MB。」*

**「支持三种容器」的困难不在封存，全在播放**（§2.2/§2.3 实测）。而播放侧有三条路，用户选了第三条：

| 方案 | 三种容器能否播 | 包体 | 代价 |
|---|---|---|---|
| A 纯 Go 重封装（原拟定方案） | 仅「可解码编码」的 mkv/flv；avi 与老编码拒绝 | +0（13 MB） | 自己写 demux/mux，最费工，仍覆盖不全 |
| B 换 Chromium 壳（CEF） | 多一个 matroska；avi/老编码同样拒绝 | +129~298 MB | 放弃 Wails、Go 绑定停更、逐层签名 |
| **C 内嵌解码器 + 窗口内原生播放面（本规格）** | **全部能播**（含 Xvid/Sorenson/VP6/DTS） | **≤ 60 MB**（预算，实测见 §2.7） | 大型第三方依赖（LGPL）、cgo、自绘控制条、几何同步 |

**本规格交付 C**：封存侧照旧只差一个识别函数（§2.1）；播放侧在桌面外壳内**嵌一个最小 LGPL ffmpeg**（libavformat/libavcodec/libavutil/libswresample/libswscale），用 Apple 的 AVFoundation 显示层把画面渲染进**同一窗口内、贴在 webview 之上的原生视图**（§2.5 已实证可行）。方案 A 的全部重封装代码（demux → mp4 mux → 偏移映射 → Cues 索引 → 拒绝路径）**整体作废**——它想解决的问题，内嵌解码器天然解决。

---

## 1. 背景与范围

- 现状：封存白名单为 mp4 / mov / webm（`internal/vault/whitelist.go`）；mkv/avi/flv 在**封存入口即被拒绝**，播放侧从未考虑非原生容器。
- 本规格交付：
  1. 三种新容器的**封存 / 取回**（一次改动、全链路生效）；
  2. **窗口内原生播放面**：六种容器一律可播，不新开窗口、不外跳浏览器；
  3. **自绘播放控制**（原生面无浏览器控件）；
  4. **解码器工具链与分发**（源码可复现构建、LGPL 合规、体积预算）。
- 明确的**范围外**：真正转码/转封装成可下载文件、导出明文、字幕/画中画/播放列表、Windows/Linux 外壳、DRM。
- **CLI 浏览器模式不变**：CLI 仍把播放页交给系统浏览器（环回），本规格的播放面是**桌面外壳特有**能力；CLI 侧继续保留既有 `--player mpv` 出口。

---

## 2. 依据（本机实测，2026-10-16）

### 2.1 封存侧只有一处闸门（改一处即全链路生效）

| 检查点 | 位置 | 实测结论 |
|---|---|---|
| 容器识别 | `internal/vault/whitelist.go` `DetectContainer` / `DetectFileContainer` | **唯一判定点**；mkv 当前明确返回 `ErrUnsupportedContainer` |
| 调用方 | `internal/seal/collect.go`（CLI 与 GUI 共用输入展开）、`internal/vault/vault.go` `Seal` | 全部经此闸门；`grep` 全仓无第二处判定 |
| 提示字节 | `internal/vault/format.go` `offContainerHint`（@6，单字节） | `ParseHeader` **不校验取值** → 追加取值不破坏旧文件兼容 |
| 文件命名 | `.svid` 后缀，与容器无关 | 无需改动 |

### 2.2 浏览器播放能力实测（真实样本 × 两个引擎）

方法：本机探测服务按指定 MIME 提供样本；**无头 Chrome 155** 与**自写 Swift + WKWebView 探针**（= 桌面外壳的引擎）各自打开同一探测页，结论由页面 POST 回服务（不是文档推断）。

| 样本 | 内层编码 | 无头 Chrome 155 | WKWebView（桌面外壳引擎） |
|---|---|---|---|
| mp4（对照） | H.264 / AAC | ✓ 播放，进度 0.2→2.2 s | ✓ |
| **mkv** | **H.264**（无音轨，含 Cues） | ✓ **播放 + seek 到 6 s 成功**（readyState 4，640×360，13.35 s） | ✗ `NotSupportedError`；`canPlayType("video/x-matroska")` 返回空 |
| mkv **谎报 `video/mp4`** | H.264 | ✓（同上） | ✗ 同样被拒（证明 WKWebView 拒的是内容，不是 MIME） |
| avi | MPEG-4 Part 2（`FMP4` 标签） | ✗ `DEMUXER_ERROR_COULD_NOT_OPEN` | ✗ |
| flv | Sorenson H.263 | ✗ 同上 | ✗ |

### 2.3 决定生死的是内层编码，不是容器

| 内层编码 | 现代浏览器 | 本规格（内嵌解码器） |
|---|---|---|
| H.264/AVC、HEVC、AV1、VP9 | 支持（HEVC 在 Apple 平台原生） | ✓ 支持（且可硬件解码） |
| AAC、MP3、Opus、Vorbis、AC-3、DTS | 部分 | ✓ 支持 |
| **Xvid/DivX（MPEG-4 Part 2）、Sorenson H.263、VP6** | **不支持** | ✓ **支持**（这正是选 C 的核心理由） |

> 方案 A/B 的共同死穴：它们都受制于「浏览器解码器能做什么」。只有内嵌解码器能覆盖用户真实收藏里的老编码。

### 2.4 桌面外壳可以承载**窗口内原生播放面**（本案关键实证）

探针（临时目录，未碰仓库）：在 Wails 窗口里插入一个原生 `NSView`，程序自报结果：

```
① 进程内可见窗口数=2
② 拿到窗口 WailsWindow，contentView=NSView（1 个子视图）
     子视图 WailsWebView frame={{0,0},{900,620}} wantsLayer=1
③ 插入覆盖视图 frame={{100,320},{320,180}}（页面坐标 y=300 → Cocoa 左下原点换算正确）已挂窗口=1
④ hitTest(覆盖区中心)=NSView —— 命中覆盖视图=1      ← 压在 webview 之上
⑤ hitTest(左下角，覆盖区之外)=WailsWebView           ← 坐标映射准确
⑥ 覆盖视图在子视图里的序号=1/2（webview 是 0）        ← 层级顺序确定
⑦ 覆盖视图自身层渲染采样：2 种采样色 1.00/1.00/1.00 1.00/0.00/0.00  ← 它自己产出像素
```

**结论**：保留 Wails，不新开窗口；播放面 = 「页面留出的一块区域 + 贴在其上的原生视图」。
**附带收益**：⑦ 说明「视频面到底有没有出画」可在自动化测试里断言（软件渲染路径的层可被 `renderInContext:` 采样），**不需要屏幕录制权限**。

### 2.5 原生视图与 webview 的层级关系 → 控制条必须放在视频区**之外**

原生视图在 webview **之上**（④⑥），因此**页面内容无法覆盖在画面之上**。所以：

- 播放控制条（播放/暂停、进度、音量、全屏）**常驻在视频区下方**，不采用「鼠标移入时浮现在画面上的半透明控件」；
- 页面上的对话框/提示也不会叠在画面上（保持在视频区外）；
- 全屏 = 外壳切换**原生窗口全屏**，页面随之重报更适合的舞台区域，控制条仍留在底部。

### 2.6 解码器获取：本机 brew 装不了，必须自己编（且本来就该自己编）

- `brew install mpv` 失败，**根因不是网络**：本机已处在一个沙箱内，brew 的沙箱套不进去（`sandbox-exec: sandbox_apply: Operation not permitted`；用 `(deny default)` 最小档复现，`(allow default)` 可过）。brew 有 `HOMEBREW_AVOID_NESTED_SANDBOXING`，但在**默认前缀下直接拒绝**（`sandbox.rb` 内 `odie`）→ 该路封死。
- 自己编本来就是要走的路，且更优：
  - **LGPL 而非 GPL**：`ffmpeg` 以 `--disable-gpl --disable-nonfree` 配置，configure 自报 **`License: LGPL version 2.1 or later`**（已实测）。仓库是 Apache-2.0，只有 LGPL 才能干净共存。
  - **不用 mpv**：mpv ≥ 0.37 的 `meson.build` 里 `dependency('libplacebo')` / `dependency('libass')` 是**裸依赖**（无 `required:` 开关），`meson.options` 里也没有可关掉它们的选项（v0.37.0 与 v0.41.0 均核对过）→ 会把 libplacebo/vulkan + libass/freetype 白送进包。我们只需要 demux + decode，直接用 ffmpeg。
  - **不依赖用户环境**：dylib 随包走 `@rpath`，用户不需要装 brew/ffmpeg。
- 工具链实测可用：源码可达、`python3 -m venv` + `pip install` 成功；**注意 PEP 668**：`pip --user` 被拒（externally managed），必须用 venv（构建脚本已改为只依赖 make/clang + 系统 tar）。
- ffmpeg 侧已按最小集配置成功（`--disable-gpl --disable-nonfree --disable-network --disable-doc --disable-programs --disable-encoders --disable-muxers --disable-devices --disable-autodetect --enable-shared --enable-videotoolbox`），bitstream filters（`extract_extradata`、`h264_mp4toannexb` 等）保留——matroska/mp4 播放需要它们。

### 2.7 体积（预算 ≤ 60 MB，实测值在 M1 里程碑产出）

现状：`.app` 13 MB。本规格新增：`libav{codec,format,util}.dylib` + `libsw{scale,resample}.dylib`（实测合计约 **13.9 MB**，`libavfilter` 不编）。**不猜数字**：M1 结束时给出各 dylib 实测体积与最终 `.app`/zip 体积，若超预算则按序削减（关闭更多 ffmpeg 组件 → 静态合并 → 关掉用不到的解码器）并回报。

### 2.8 样本可得性（取证风险，已知并已有对策）

| 样本 | 状态 |
|---|---|
| mp4 / webm / mov | 已有（`tests/e2e/fetch-samples.sh`） |
| **mkv（H.264，无音轨，含 Cues）** | ✓ 本机已下到 `filesamples.com` 同款（573 KB） |
| avi（MPEG-4 Part 2）/ flv（Sorenson） | ✓ 已下到（同站）；模块缓存内亦有同类样本 |
| mkv（H.264 **+AAC**）/ flv（H.264） | ✗ 本机网络取不到 → 该组合用**合成夹具**覆盖（L1/L2），L3 用已有真样本 |
| 不可达（实测超时，**别再试**） | test-videos.co.uk mkv 路径、sample-videos.com、samples.mplayerhq.hu、raw.githubusercontent 大文件、proxy.golang.org |

---

## 3. 方案要点（实现约束；细节留 `plan.md`）

1. **解码器只出现在外壳侧（`desktop/`）**：`internal/play` **不引入 cgo、不依赖 ffmpeg**——否则引擎与 CLI 会失去交叉编译能力（既有能力，不得回退）。引擎只定义**接口**（沿用既有注入范式：`Options.Sealer` / `Options.Picker` / `Options.AccountsAdmin`）。
2. **引擎定义、外壳实现、页面驱动**（三方职责）：
   - 引擎（`internal/play`）：持有播放器句柄、暴露路由、维护状态、锁定语义、把「页面要求的舞台矩形」转给外壳；
   - 外壳（`desktop/`）：ffmpeg 解码（cgo）+ AVFoundation 显示层 + 几何同步 + 系统级动作（窗口全屏）；
   - 页面（`internal/play/page.go`）：舞台区域 + 控制条 + 状态轮询（延续既有每秒轮询范式）。
3. **喂流用内存流回调，不用环回**：外壳从引擎拿到一个**只读可定位源**（`vault.Reader` 的包装），经 ffmpeg 的**自定义 AVIO 回调**（read/seek，直接读 `io.ReaderAt`）喂给解码器。**明文只存在于进程内存**；不写临时文件、不发 HTTP。环回 `/media/<token>` 路径保留给浏览器模式。
4. **渲染交给系统显示层**：解码出的视频帧（`AVFrame`，YUV）包成 `CMSampleBuffer` 交给 `AVSampleBufferDisplayLayer`（GPU 直接吃 YUV，不经软件色彩转换）；音频同理交给 `AVSampleBufferAudioRenderer`，两者挂在同一个 `AVSampleBufferRenderSynchronizer` 上，**音画同步由系统时钟负责**。整块贴在 webview 之上的 `NSView` 里（§2.4 已实证：能挂、能命中、能自出像素）。
5. **控制条自绘**（原生面无控件）：播放/暂停、可拖拽进度条（拖动→seek）、音量、全屏、键盘快捷键；状态经引擎轮询（位置/时长/暂停/音量/错误）。
6. **几何同步幂等**：页面用 `ResizeObserver` 上报舞台矩形（CSS 像素 + `devicePixelRatio`）；窗口缩放、全屏切换、切页都触发上报；外壳按矩形设置视图 frame 与拉伸；矩形不可见（未播放/已离开播放页）时隐藏视图。
7. **失败可见**：解码器缺失、文件损坏、视图创建失败 → 页面显示中文原因 + 回退提示（mp4/webm 仍可用浏览器 `<video>` 路径）。

---

## 4. Scope

**包含**
- mkv / avi / flv 的**封存**（CLI `seal`、GUI 拖入、GUI 选择器、目录递归扫描）与**原样取回**。
- `.svid` v1 **格式不变**（追加容器提示取值 4/5/6）与**旧版本二进制降级兼容**。
- **窗口内原生播放面**：六种容器可播、硬件解码、窗口内呈现、不新开窗口。
- **自绘播放控制**与键盘快捷键；全屏。
- **解码器工具链**：源码可复现构建（一条 make 目标）、LGPL 构建断言、许可证与源码说明随包。
- 三层测试 + 体积与红线的可验证判据。

**不包含**
- 方案 A 的重封装实现（整体作废）、转码、导出明文文件。
- 字幕/多音轨切换/画中画/播放列表/倍速（倍速若零成本可加，见 §8 D5）。
- 浏览器模式（CLI）的新播放能力：CLI 仍交系统浏览器；mkv 在 CLI 下沿用 `--player mpv`（这是用户机器上已有的外部播放器，不是本项目依赖）。
- Windows / Linux 外壳。
- 改变 mp4/mov/webm 的既有封存与浏览器播放行为（回归门禁）。

---

## 5. 用户故事与验收场景

### US1 封存 mkv / avi / flv

- **AC1.1** Given 一个真实的 mkv/avi/flv 文件（内层任意编码），When `safemedia seal` 或 GUI 封存，Then 成功产出 `.svid`、退出码 0，输出中容器名正确显示为 `mkv` / `avi` / `flv`。
- **AC1.2** 容器判定**只看首字节**：mkv 改名为 `.mp4` 仍识别为 mkv；mp4 改名为 `.mkv` 仍识别为 mp4；扩展名不参与判定。
- **AC1.3** CLI 与 GUI 的目录输入**递归展开**时把三种新容器视同白名单视频（保留目录内相对结构、跳过隐藏项/符号链接/非视频）。
- **AC1.4** 其它类型（`.txt`、截断文件）仍被拒绝并给出中文原因，且**不影响同批其它条目**。
- **AC1.5** 取回（解密导出）与原始文件**字节完全一致**（sha256 相等）。
- **AC1.6** 回归：mkv 不再被 `ErrUnsupportedContainer` 拒绝；webm（`DocType=webm`）与 mp4/mov 识别结果一字不变。

### US2 窗口内播放任意容器（核心）

- **AC2.1** Given 六种容器的密档各一份（含内层 Xvid/Sorenson 的 avi/flv），When 在桌面外壳的播放页打开，Then **画面出现在窗口内的舞台区域**，不新开窗口、不外跳浏览器。
- **AC2.2** **可播性覆盖**：mkv（H.264）、avi（MPEG-4 Part 2）、flv（Sorenson H.263）三份真实样本均能解出画面（reader 侧断言**帧非空且尺寸与源一致**，不靠人眼）。
- **AC2.3** **推进与 seek**：播放开始后位置随时间推进；跳转后位置达到目标并继续推进（断言驱动，容差 ±1 s）。
- **AC2.4** **时长与尺寸**来自解码器解析：页面显示的时长与源一致（±1 s）、画幅比例与源一致。
- **AC2.5** **硬件解码可用**：能取到硬解状态（VideoToolbox）时报告为硬解；不可用时自动回退软解并**不失败**（本机实测结果如实记录）。
- **AC2.6** **音频**：有音轨的样本能出声（引擎侧断言音轨已选、音量属性可设；实际听感由用户确认）。
- **AC2.7** **不新开窗口**：播放期间进程内可见窗口数不增加（对照 §2.4① 的实测基线）。
- **AC2.8** **回归**：mp4/mov/webm 密档在外壳内也走同一播放面（本规格决定，见 §8 D1），封存与 CLI 行为不变。

### US3 自绘播放控制与交互

- **AC3.1** 控制条提供：播放/暂停、进度条（可拖拽 seek）、音量、全屏；均为按钮/整行可点元素，符合既有外观约定（`page_style_test.go` 守护：无裸 `<a>`、无下划线）。
- **AC3.2** 键盘：空格=播放/暂停、←/→=快退/快进 5 s、↑/↓=音量、F=全屏、Esc=退出全屏；**输入框聚焦时不抢键**。
- **AC3.3** 控制条**不覆盖画面**（§2.5）：舞台区域与控制条在布局上互斥；切换全屏后控制条仍在底部且可用。
- **AC3.4** 状态显示准确：暂停/播放图标与真实状态一致（引擎侧状态为准），进度条位置随播放推进、拖动时不被轮询回弹。
- **AC3.5** 未解锁/锁定态下不可操作：控制条与舞台不可用，回登录页（沿用锁定语义）。
- **AC3.6** 几何同步：窗口缩放、全屏切换、切换密档、离开播放页时，舞台矩形与原生视图**保持一致**（无错位、无残留画面；断言矩形与视图 frame 相等）。

### US4 明文红线（只收紧不放宽）

- **AC4.1** 桌面播放路径下，解密数据**只在进程内存**交给解码器：播放全过程中（含大文件、seek、取消、锁定）在 `~/Library/Caches/<bundle-id>`、`~/Library/WebKit/<bundle-id>`、临时目录、以及应用数据目录**零明文残留**；沿用 002 的**阳性对照**方法（先证明检索路径有效，再断言无残留）。
- **AC4.2** **不产生明文文件**：`lsof`/文件系统扫描断言无新增临时明文文件；解码器不得被指向真实文件路径（喂流只经内存回调）。
- **AC4.3** **不经网络**：桌面播放路径下不发起任何 HTTP 请求到环回（对照：浏览器模式仍走环回，两者可区分）。
- **AC4.4** `Cache-Control: no-store` 与 webview 相关约束不得去掉（沿用 002 已验证结论）。
- **AC4.5** 页面/日志不打印明文与密钥；错误信息只含容器名、编码名与原因。

### US5 生命周期：锁定即停

- **AC5.1** 锁定（手动或空闲超时）→ 解码与喂流**立即停止**（断言：播放器已关闭、读流计数停止增长）、密钥清零、回登录页。
- **AC5.2** 切换密档 / 返回索引 / 关闭窗口 → 上一路播放停止，句柄释放；重复打开不泄漏（断言句柄计数）。
- **AC5.3** 播放**不得**阻止空闲锁定（与封存不同：封存中跳过看门狗，播放**不跳过**——播放不代表用户正在操作）。
- **AC5.4** 播放中锁定后重新解锁，可再次打开同一密档并正常播放（无残留状态）。
- **AC5.5** 异常路径：解码器在播放中报错 → 页面显示中文原因，进程不 panic，可返回索引继续操作。

### US6 工具链、许可证与体积

- **AC6.1** `make ffmpeg-sdk` 从**源码**构建最小 LGPL ffmpeg 到仓库内前缀 `.sdk/ffmpeg`（固定 URL + sha256），产出可被 cgo 链接的 5 个 dylib 与 pkg-config 文件；**不需要**用户预装 brew 的 ffmpeg。
- **AC6.2** **LGPL 断言**：构建日志必须出现 `License: LGPL version 2.1 or later`；不得出现 `libavfilter.dylib`；随包提供许可证全文与源码获取方式（`许可/`）。
- **AC6.3** **许可证合规**：发行包内包含 LGPL 文本、所用库的版本与**源码获取方式**（URL + 可复现的构建命令），文档（README/手册）说明这一点。
- **AC6.4** **体积门禁**：`make dist` 产出的 zip **≤ 60 MB**；同时记录 `.app` 与各 dylib 的实测体积（报告如实列出）。
- **AC6.5** **包名可解**：发行 zip 里的非 ASCII 文件名（`说明.txt`、`许可/`）必须带 UTF-8 标志位，`unzip` 解出来不得是乱码（`tools/ziputf8`；`tests/e2e/dist_zip_test.go` 钉住）。
- **AC6.6** **包能跑**：`SAFEMEDIA_SELFTEST=1` 跑**包内**可执行文件，dyld 必须能从 `@rpath` 加载 5 个 dylib 并打印解码器版本（`make desktop-selftest`，`dist` 前置）。
- **AC6.5** **dylib 可加载**：`.app` 内 dylib 以 `@rpath` 引用并随包分发；`codesign --verify --deep --strict` 通过（ad-hoc）；陌生机器上（模拟：清空 `DYLD_*` 环境）能启动。
- **AC6.6** **引擎与 CLI 仍可交叉编译**：`CGO_ENABLED=0 GOOS=windows/darwin/linux go build ./cmd/safemedia` 依旧成功（解码器只在 `desktop/`）。

### US7 失败可见与回退

- **AC7.1** 原生播放面不可用（视图创建失败 / 解码器缺失 / 密档损坏）时，页面显示**中文原因**，不留空白画面。
- **AC7.2** 回退路径可用：mp4/webm 密档仍能用浏览器 `<video>` 路径播放（环回），且该路径不被本规格改动。
- **AC7.3** 失败与回退都**不落明文**、不 panic（与 AC4.x 同判据）。

### US8 兼容与回归

- **AC8.1** `.svid` v1 头部布局不变（156 B、hint 仍单字节 @6）；新增取值 4/5/6 **只追加**。
- **AC8.2** 用**旧版本二进制**（v0.2.0 发行包）读新密档：不崩、能原样取回，容器名显示为「未知」、`Content-Type: application/octet-stream`。
- **AC8.3** 既有 L1/L2/L3 用例全部通过（不退化）；`go test -race ./internal/play/...` 干净。
- **AC8.4** CLI 可见行为：既有命令输出与退出码不变（新增容器只增加可接受的输入）。
- **AC8.5** 外壳既有能力不退化：登录/多账户/账户管理/封存/选择器/库根切换全部照旧。

---

## 6. 非功能需求

- **NFR-1 明文红线只收紧**：桌面路径下明文**只在进程内存**（不落盘、不经网络）；浏览器模式仍只绑 `127.0.0.1`；`no-store` 保留。
- **NFR-2 引擎纯度**：`internal/` 与 `cmd/` **不得**引入 cgo 或 ffmpeg；引擎与 CLI 保持交叉编译能力。
- **NFR-3 依赖最小化**：唯一新增大型依赖是内嵌解码器；**Go 侧不新增第三方依赖**（绑定自写，见 §8 D4），且仅出现在 `desktop/`。
- **NFR-4 体积**：发行 zip ≤ 60 MB（FR-7.10）。
- **NFR-5 性能**：1080p 样本在本机用系统解码 + 软件渲染播放时，不得出现持续掉帧（以「位置单调推进且单位时间推进量与钟表时间差 < 5%」为客观判据；若软件渲染不达标则切 GL 后端）。
- **NFR-6 可测性**：播放正确性必须可用**自动化断言**判定（帧非空/尺寸/位置推进/seek 到位/无残留），不得只靠人眼；无法自动化的部分（真实听感、真实拖动）在报告里标注为**人工验证项**。
- **NFR-7 失败可见**：任何失败都在页面显示中文原因（沿用播放页可见错误约定）。
- **NFR-8 可复现**：解码器构建有固定版本与固定命令；构建产物可被重新构建（AC6.2）。

---

## 7. 三层测试映射

| 层 | 内容 | 关键文件 |
|---|---|---|
| **L1 单元** | 容器识别（六种 + 伪装扩展名 + 截断）；`internal/play` 原生播放面接口的状态机（open/rect/cmd/status/close、锁定即停、未解锁拒绝、并发关闭与状态查询不竞争）；喂流源的 `ReadAt/Seek/Size` 语义（含越界、EOF、并发只读）；控制条模板渲染与外观守护 | `internal/vault/whitelist_test.go`、`internal/play/native_*_test.go`、`internal/play/page_style_test.go` |
| **L2 集成** | 封存→取回 sha256 相等（三种容器）；**用假解码器（记录调用的桩）**断言「页面 → 引擎 → 外壳接口」全链路：矩形上报、命令下发、状态回读、锁定即停、失败可见；mp4/webm 回退路径回归；旧二进制读新密档 | `tests/integration/*.go`、`desktop/*_test.go` |
| **L3 端到端** | **真解码器 + 真外壳进程**：六种容器（三种真实样本 + 既有 mp4/webm/mov）解出帧、尺寸正确、位置推进、seek 到位、无新窗口；阳性对照的明文残留检查；体积与 LGPL 断言；报告逐行标注样本来源与人工验证项 | `tests/e2e/REPORT.md`、`tests/e2e/*_test.go` |

---

## 8. 开放决策（由实现者按宪法红线与实测结果拟定，**待追认**）

- **D1 外壳内一律走原生播放面**（含 mp4/mov/webm），浏览器 `<video>` 仅作回退。理由：一套播放器、一套控制条、一套行为；避免「同一密档两种播放体验」。可推翻——若希望 mp4 继续用浏览器原生播放，改为「按容器分流」。
- **D2 播放面用窗口内原生视图叠加**，不新开窗口、不启独立进程（§2.4 已实证）。
- **D3 喂流走内存流回调**（明文不落盘、不经网络），环回路径保留给浏览器模式。
- **D4 Go 侧绑定自写**：ffmpeg 的 cgo 绑定（demux/decode/自定义 AVIO）由仓库自写最小层，**不引入第三方 Go 依赖**；显示层用 Objective-C 直接调 AVFoundation。
- **D5 首版控制条范围**：播放/暂停、进度拖拽、音量、全屏、快捷键；字幕/多音轨/画中画/播放列表不做；倍速仅在零成本时加。
- **D6 几何与命令走引擎的环回路由**（页面→引擎→外壳接口），不引入 Wails JS 绑定——保持「页面只与引擎通信」的既有分层（同 `OnLibraryChange` / `Options.Picker` 范式）。
- **D7 控制条常驻在视频区下方**（不叠在画面上），见 §2.5 的层级证据。

---

## 9. 评审门（请确认后进入 `plan.md`）

1. **架构**：桌面外壳内嵌**最小 LGPL ffmpeg** + AVFoundation 显示层，窗口内原生播放面；原「纯 Go 重封装」方案与「libmpv」方案都作废（§0 表 C，D2/D3；mpv 的死路见 §2.5）。
2. **依赖与体积**：新增大型第三方依赖（LGPL、随包分发、附许可证与源码说明），发行包 ≤ 60 MB；Go 侧不新增第三方依赖（D4）。
3. **行为**：外壳内**所有容器**走同一播放面（含 mp4/mov/webm，D1）；**控制条常驻视频区下方**、不覆盖画面（§2.5/D7）；CLI 浏览器模式与 `--player mpv`（外部播放器）不变。
4. **测试口径**：播放正确性以**自动化断言**（帧非空/尺寸/位置推进/seek/无残留/不新增窗口）为准；听感与真实拖动标为人工验证项（NFR-6）。

---

## 10. 参考

- 需求：`docs/requirements.md` FR-7、§5；威胁模型 §3（防静态泄露 + 防本机明文窥探）。
- 既有规格：`specs/001`（容器格式/播放）、`specs/002`（桌面外壳、red line 验证方法、注入式接口范式、US6 回归口径）。
- 宪法：`.specify/memory/constitution.md`（规格先行 / 测试门禁 / 安全底线 / 术语一致 / **依赖最小化（本规格走评审门例外）** / 范围纪律）。
- 术语：`CONTEXT.md`（密档 / 封存 / 启封 / 库根 / 引擎 / 桌面外壳；本规格新增：**原生播放面**、**舞台区域**、**解码器**）。
- 外部：ffmpeg `AVIOContext`/`avformat_open_input` 文档、`AVSampleBufferDisplayLayer` 与 `AVSampleBufferRenderSynchronizer` 文档。