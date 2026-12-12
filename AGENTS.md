# AGENTS.md — go-safemedia

面向在此仓库工作的编码代理。人类请看 [`README.md`](README.md) 与手册 [`docs/manual.md`](docs/manual.md)。

## 这是什么

把视频封存成 `.svid` 密档（4 MiB 分块 AES-256-GCM），持有账户私钥者才能启封播放。纯 Go、离线、无 DRM。
威胁模型 → `docs/requirements.md`（含 FR-6 桌面外壳）；验收场景（测试用例唯一来源）→ `specs/001/spec.md`（密档与播放）、`specs/002/spec.md`（桌面外壳）；术语表 → `CONTEXT.md`；桌面外壳选型 → `docs/adr/0001-desktop-shell-wails-loopback.md`。

## 开发范式（强制，继承全局 AGENTS.md）

规格先行 + 测试先行，不可跳步：`docs/requirements.md` → `specs/001/spec.md`（用户评审门）→ `plan.md` → `tasks.md` → 实现。项目宪法：`.specify/memory/constitution.md`。`tasks.md` 中测试子任务必须排在实现之前。
三层门禁：L1 单元（各包 `*_test.go`）→ L2 集成（`tests/integration/`）→ L3 E2E（`tests/e2e/`，产出 `REPORT.md` 的 Pre/Post 对比表）。**L2 不过不合并，L3 不过不交付 QA。**

## 常用命令

```sh
make build          # -> bin/safemedia（go 1.26，见 go.mod；README 的「1.25+」已过时）
make test           # L1 + L2（= internal/... cmd/... desktop/... 与 tests/integration/...）
make test-l3        # L3 E2E，产出 tests/e2e/REPORT.md（必须全 PASS）
make vet fmt smoke  # go vet ./... / gofmt -l -w . / ./bin/safemedia --help
go test ./internal/vault -run TestSealOpen   # 跑单个包 / 单个测试
go test -race ./internal/play/...            # 门控/锁定改动后必跑（清密钥与解密读的竞争）

# 桌面外壳与分发（macOS / Windows x64 都是原生播放：内嵌 ffmpeg + 原生显示/音频）
make ffmpeg-sdk                    # 从源码构建最小 LGPL ffmpeg -> .sdk/ffmpeg（首次 3–5 分钟；.complete 存在即跳过）
make ffmpeg-sdk-windows            # Windows 版同一套源码构建 -> .sdk/ffmpeg-win（w64devkit + NASM）
make desktop                       # 先 ffmpeg-sdk，再 wails build -s，再打图标/装 dylib/重签 -> desktop/build/bin/safemedia.app
                                   # 末步自动跑 desktop-icon：sips+iconutil 重做 .icns 并重新自签
make desktop-icon-svg              # 只在改图标时用：由 build/appicon.svg 渲染 1024 的 appicon.png（无头 Chrome）
make desktop-test                  # 只跑外壳相关单测，不需要 wails CLI
make dist VERSION=1.0.0            # -> dist/safemedia_<ver>_darwin-arm64.zip（.app + CLI + 说明.txt）
make dist-windows VERSION=1.0.0    # -> dist/safemedia_<ver>_windows_amd64.zip（exe 桌面版 + CLI + 5 DLL + 许可/ + 说明；60MB 门禁；需 Windows+gcc+cgo）
make release VERSION=1.0.0         # gh release create/upload（需 gh 已登录）

# L3 真实样本（fetch-samples.sh 需联网下载 4 个样本）
tests/e2e/fetch-samples.sh /tmp/safemedia-samples
SAFEMEDIA_E2E_SAMPLES=/tmp/safemedia-samples make test-l3
SAFEMEDIA_E2E_NO_BROWSER=1 make test-l3      # 无 Chrome 时跳过真实解码校验
```

## 结构

```
cmd/safemedia/       入口（只调 cli.Execute()）
internal/account/    BIP-39/44 派生、keystore v3、口令强度
internal/vault/      format.go 头部布局 / wrap.go 文件密钥封装 / vault.go Seal+Open+ReadAt / whitelist.go 容器嗅探
internal/play/       core.go 单文件与目录共用的生命周期 / play.go 单文件 / library.go 目录模式 / accounts.go 账户列表 / accounts_admin.go 账户管理页 / seal.go 封存队列与面板 / native.go 原生播放面接口与 /player/* API / page.go 模板
internal/seal/       collect.go 输入展开（CLI 与页面共用）/ queue.go 顺序封存队列（进度、取消、不覆盖）
internal/cli/        cobra 命令（中文输出）、prompt.go 交互、exit.go 退出码
internal/version/    构建时注入的版本号（CLI 与外壳共用，见 Makefile 的 LDFLAGS）
internal/desktopcfg/ 外壳的目标解析（启动参数 > desktop.json > 默认库）、账户发现（accounts.go）与配置读写
desktop/             Wails v2 外壳：main.go（接线 + 原生拖放）、sealer.go（封存队列工厂）、picker.go（系统选择对话框）、native.go（darwin → desktop/player；windows+cgo → desktop/playerwin；其它 → native_stub.go 返回 nil → 浏览器播放）、selftest_darwin.go / selftest_nondarwin.go / selftest_windows_cgo.go
desktop/media/       ffmpeg cgo 封装（darwin 与 windows，解密逻辑共用；cgo 参数分在 link_darwin.go / link_windows.go）：demux+decode、自定义 AVIO（io.ReaderAt）、ProbeSeekableFile
desktop/player/      原生播放会话（全部文件 `//go:build darwin`）：解码循环 + AVSampleBufferDisplayLayer/AudioRenderer/Synchronizer；player.m 是 Objective-C 视图层
desktop/playerwin/   Windows 原生播放面（windows+cgo，specs/004）：Win32 WS_CHILD 子窗口 + GDI StretchDIBits 出帧 + 帧环/节拍器；geom.go 的 ScaleCSS 是 CSS→物理像素（左上原点，不翻转）
tools/ffmpeg-sdk/    build.sh / bundle.sh（macOS：源码构建最小 LGPL ffmpeg 到 .sdk/ffmpeg，dylib 进 .app、改 @rpath、重签）；build-windows.ps1 / bundle-windows.ps1 / win-common.ps1（Windows：w64devkit 2.12.0 + NASM 2.16.03 构建到 .sdk/ffmpeg-win）；build-desktop-windows.ps1（wails+cgo 构建 exe）/ dist-windows.ps1（发行包 + 包内 selftest + 体积门禁 + zip + sha256）
tools/ziputf8/       给发行 zip 的非 ASCII 文件名补 UTF-8 标志位（ditto 不置位，unzip 会解成乱码）
tools/zipdist/       把发行目录打成 zip（保留顶层目录；Go archive/zip 自动置 UTF-8 标志）
tools/wine2e/        Windows 端到端夹具（windows+cgo）：真 Wails 窗口里登录→播放六种容器（mp4/mov/webm + 仓库 mkv/avi/flv）→暂停/seek/音量→锁定→关窗，截图、e2e.log 与 summary.json 写 %TEMP%，不入库
tools/winsoak/       Windows 音频主时钟实跑（windows+cgo）：屏幕外窗口连续播 600 s，记录帧数与「媒体时间 vs 墙钟」漂移，日志写 %TEMP%
                     frontend/dist/index.html（引导页，**源码**，别被忽略）+ build/appicon.svg+png（应用图标源，**源码**）
                     build/bin|darwin|windows|icon.iconset 是构建输出（.gitignore 只忽略这些）
tests/integration/   L2 黑盒/灰盒（进程内执行 CLI；desktop_flow_test.go 覆盖外壳链路）
tests/e2e/           L3 端到端 + REPORT.md + fetch-samples.sh + report_004_windows.md（004 段模板，REPORT.md 生成时并入）
```

## 硬约束（改代码前先读）

- **明文不落盘**：解密只在内存与 `127.0.0.1` 响应里；不得引入临时明文文件。
- **只绑环回**：播放服务只监听 `127.0.0.1`，不得绑 `0.0.0.0`；媒体 URL 带随机 token（防本机其它网页盲扫 localhost 偷流）。
- **只新建账户**：不实现「导入私钥/助记词」，文档与提示保持红线（见 `internal/cli/root.go` 的 `redlineWarning`）。
- **格式兼容**：`.svid` v1 头部 156B 定长、4 MiB 分块（`internal/vault/format.go`；布局见 `specs/001/plan.md` §4）。改布局 = 升 version，不得就地改 v1。
- **依赖白名单**（按实际直接 import 列出）：go-ethereum `crypto`、go-bip39、btcsuite/btcd 的 `btcutil/hdkeychain` 与 `chaincfg`、cobra、`golang.org/x/term`、`golang.org/x/crypto`（hkdf/scrypt）。新增依赖须回评审门。
- **引擎侧零额外依赖**：Wails v2 与 **ffmpeg/cgo 只许出现在 `desktop/`**；`internal/...`（含 `internal/play`）不得 import 它们——引擎只定义 `NativePlayer` 接口，外壳注入实现。这样 `internal/` 与 `cmd/` 保持纯 Go 可交叉编译。
- **不 import go-ethereum `crypto/ecies`**：账户密钥来自 btcsuite/btcec 派生的 secp256k1，geth ecies 的曲线类型相等检查会拒绝跨实现调用；文件密钥封装用标准原语显式组合（ECDH + HKDF-SHA256 + AES-256-GCM），见 `internal/vault/wrap.go`。
- **中文**：CLI 与播放页用户可见文案一律中文；术语用「密档/封存/启封」，禁用词见 `CONTEXT.md` 的 _Avoid_ 列。

## 退出码约定（`internal/cli/exit.go`，plan.md §7）

`0` 成功 · `1` 用户/输入错误（口令错、白名单外、文件不存在、不属于本账户）· `2` 数据错误（非密档/头部损坏/被篡改）· `3` 环境错误（如 mpv 缺失）。
`ExitCodeOf` 先看错误是否带 `ExitCode()`，否则 `vault.ErrNotAVault`/`ErrTampered`/`ErrUnsupportedVersion` → 2，其余 → 1。E2E 有用例锁定这些映射，改错误归类会打破它们。

## 测试要点

- **L2 在进程内跑 CLI**：用 `cli.NewRootCmd()` 执行命令，注入脚本化 `cli.Prompt`、临时调低 `cli.ScryptN`（仅影响测试进程）；不要为测试另建入口。
- **L3 起真实服务**，做 Range 逐字节比对、篡改检测、锁定清零、搬运；有 Chrome 时用无头 Chrome 做「原文件 vs 密档流」解码对照。
- 无真实样本时 L3 退回合成 mp4。`fetch-samples.sh` 联网下载 4 个样本，其中 filesamples 的 `sample_640x360.mp4/.mov` 连原文件在 Chrome 里也不可解码（正常，走 mpv 提示路径）——不要误判为解密流缺陷。

## 原生播放面（`desktop/player` + `desktop/media`，specs/003）

- **平台边界**：`desktop/media` 的 cgo 链接参数按平台分开（`link_darwin` / `link_windows`），`desktop/player`、`desktop/playertest` 与 `desktop/native.go` 仍是 `//go:build darwin`；Windows 侧是 `desktop/playerwin`（windows+cgo）与 `desktop/native_windows.go`，纯 Go 构建由 `desktop/native_windows_nocgo.go` 回退 nil，其它平台（如 Linux）由 `desktop/native_stub.go` 回退 nil，引擎按既有逻辑走浏览器 `<video>`；`internal/` 仍然零桌面依赖。新增任何 import AppKit/ffmpeg 的文件都必须带对应平台 tag。

- **链路**：`.svid` → `vault.Reader` → `io.ReaderAt` → ffmpeg 自定义 AVIO → 解码帧（内存）→ `AVSampleBufferDisplayLayer`；音频 → `AVSampleBufferAudioRenderer`；两者挂同一个 `AVSampleBufferRenderSynchronizer`（系统负责音画同步）。**明文不落盘、不经环回**：页面里没有任何媒体 URL。
- **接口边界**：`internal/play/native.go` 只定义 `NativePlayer`/`NativeSession`；实现（`desktop/native.go` → `desktop/player`）由外壳注入 `LibraryOptions.Native` / `Options.Native`。CLI 不注入 → 仍走浏览器 `<video>` + `/media/<token>`。
- **控制接口**（`/player/*`，全部要求已解锁，锁定态 **403**，不回登录页 HTML）：`state` / `play` / `pause` / `volume?v=` / `seek?t=` / `rect`（JSON `{x,y,w,h,vh}`）/ `close`；打开会话是 `POST /play/open {"id":…}`。**坐标语义在 004 拆到后端**：引擎只转交 CSS 左上原点坐标 + vh；macOS 后端做 `y' = vh - y - h` 翻转（003 行为逐字不变），Windows 后端不翻转、只按父窗口 DPI 缩放。
- **Windows 音频与主时钟**（004 / M5）：`desktop/playerwin` 的 waveOut 队列 4×20 ms（48 kHz/2ch/S16LE，swresample 输出格式），以 `waveOutGetPosition` 换算的播放位置当主时钟驱动视频调度；没有音轨或设备打不开时退回 QPC 并给出中文原因（静音继续）。音量是软件增益，不碰系统音量；暂停停设备、seek/换片 `waveOutReset` 重锚，关会话时先停声再等解码线程退出。
- **seek 两段式**：打开时 `media.ProbeSeekableFile` 预判（一次性解码器，不影响播放会话）；运行中返回 `ErrNoIndex` 就把 `nativeSeekable` 置 false 并让页面禁用进度条。**不可跳转时绝不调用底层 Seek**——失败会让解封装器进坏状态，连顺序播放都受影响。
- **会话释放**：`/player/close`、锁定、窗口关闭都要 `Close()`；`Player.Close` 必须先叫停解码循环并 `<-loopDone`，**再**释放解码器与视图。顺序反了就是 use-after-free（真崩过：SIGSEGV in ffmpeg）。
- **工具链**：`make ffmpeg-sdk`（`tools/ffmpeg-sdk/build.sh`）从源码构建最小 LGPL ffmpeg 到 `.sdk/ffmpeg`；`bundle.sh` 把 5 个 dylib 装进 `.app/Contents/Frameworks`、`install_name` 改 `@rpath`、只留 `@executable_path/../Frameworks`，改完 Mach-O **必须重签**。`dist` 有 **60MB 体积门禁**，随包放 `许可/`（LGPL 全文 + 源码获取方式，由 build.sh 生成），末尾用 `tools/ziputf8` 给中文文件名补 UTF-8 标志位。`bundle.sh` 还负责把 `Info.plist` 的版本号对齐 `$(VERSION)`、把 Wails 硬编码的 `CFBundleIdentifier`（`com.wails.<name>`）改成 `com.cc14514.safemedia`、填版权（bundle id 决定 webview 数据目录路径）。`make desktop-selftest`（`SAFEMEDIA_SELFTEST=1`）跑**包内**可执行文件，验证 dyld 真能从 `@rpath` 加载 5 个 dylib —— 这是「包能跑」唯一能自动化的那层，`dist` 已把它设为前置。
- **测试要分两层**：`desktop/media` 用真实样本（`desktop/media/testdata/` 的 mkv/avi/flv）断言逐帧解码；`desktop/player` 在**屏幕外窗口**里真播（`playertest` 造 NSApp+窗口、`TestMain` 锁 OS 线程、pump 到 `status=rendering`），`-race` 必须全绿；引擎侧用假播放器（`internal/play/native_test.go`）。**「画面内容对不对」自动化测不了**（显示层像素不回 CPU），人眼验收是交付的一部分。

## 易错点（踩过的坑，别再踩）

1. **`cipher.AEAD.Open(dst, ...)` 返回 `dst‖明文` 而非纯明文**：曾误传 `enc[:12]`（nonce）作 dst，认证通过但内容全错。解密一律传 `nil`。
2. **跨实现 secp256k1 不能混用**：btcec 与 go-ethereum 的 `S256()` 是不同 Go 类型、接口比较不相等；ECDH 双方必须用同一曲线对象（本仓库统一用 `priv.Curve` + `ScalarMult`/`ScalarBaseMult`）。`ecdsa.PrivateKey` 字段可直接构造，`ToECDSA()` 出来的 Curve 是 btcec 实现，别假设可与 stdlib/其他库曲线互换。
3. **keystore/封装测试用 scrypt N=1<<10**（生产 2^17），否则单测慢到不可用。
4. **`html/template`：`{{template "x" .}}` 里的 `$` 是「本次调用的数据」，不是 `ExecuteTemplate` 的根数据**。递归模板必须显式传上下文（本仓库 `treeCtx` + `nodeWith`），否则 `$.Field` 解析到子节点并报 `can't evaluate field`。
5. **不要 `_ = tmpl.Execute(...)`**：模板执行错误会静默把页面截断成半页（曾致播放页只渲染一半且无报错）。渲染失败必须可见（`renderError`）。
6. **桌面外壳没有任何自动解锁路径，但起真实 `.app` 做冒烟测试会在用户屏幕上弹窗**：用户很可能直接在里面输入口令，此时观察到的「已解锁」是**用户操作**，不是测试结果（曾据此误判为 bug、排查数轮）。要断言解锁语义就用 `tests/integration/desktop_flow_test.go` 的进程内灰盒；起真 `.app` 只用来确认「窗口能看到页面」。
7. **清密钥/换库根必须与读取互斥**：`vault.Reader.ReadAt`（解密读）与 `Wipe`（锁定时清零文件密钥）、`play.Library` 的「锁内取私钥启封」与 `wipe()`、`handleIndex` 读 `tree/root` 与 `SetRoot` 的原子替换，都必须串行化；漏一处 `-race` 就报竞争（软锁定「边流边清零」与并发换库根必现）。改门控/锁定/库根后跑 `go test -race ./internal/play/...`。
8. **桌面 `.app` 收不到启动参数**：macOS 经 LaunchServices 启动（双击 / `open`）时 argv 不送达（实测 macOS 27：`open -n -a safemedia.app --args <dir>` 的新实例仍用默认库）。**选库以界面里的「选择密档库」为准**（会写回 `~/.safemedia/desktop.json`），也支持手写该文件的 `library`；argv 只在终端直接运行二进制时有效（`make desktop-run ARGS=`）。别在文档里承诺「拖放/`open --args` 换库」。
9. **首屏数据必须用 JS 对象字面量注入，不能用 `<script type="application/json">` + `JSON.parse`**：`html/template` 在该位置按 **JS 上下文**转义，注入的是带引号的**字符串字面量**，`JSON.parse` 返回字符串而非对象 → 首屏**静默渲染成空**、脚本不报错、Go 测试全绿。正确写法 `const boot = {{.Status}};`。相关：**别用 `--dump-dom` 断言「页面里有某个字符串」**——它会把 `<script>` 里注入的数据一并打出来，缺陷版本照样「包含」；断言要落在**只有渲染才会产生的序列化结果**上（如空态被改样式后的 `id="empty" style="display: none;"`）。这两条只能靠**真无头 Chrome 执行页面**发现（`make test-l3` 的 `TestE2E_SealPanel*`）。
10. **Wails 拖放失效的根因在 `DisableWebViewDrop`**：Wails 源码注释原文——WebView 只有在 `DisableWebViewDrop=true` 时**才无条件接管拖放**，否则「是否放行由页面的行为决定」，表现为拖入被吞掉。因此外壳必须设 `DisableWebViewDrop:true`，且**引擎页面根元素要声明 `--wails-drop-target: drop`**（`page_style_test.go` 钉住）。**任何依赖真实鼠标拖动的功能都要另留一条不依赖拖放的入口**（这里是面板上的「选择视频文件…／选择文件夹…」，走 `runtime.OpenFileDialog`），因为**拖放的可达性只有人能验**：自动化只能覆盖「投递 API → 队列 → 面板」。相关：Wails 的 `Filters[].Pattern` 会把 `*.` **剥掉**后把剩下的字符串当扩展名交给系统面板（macOS 走 `UTType typeWithFilenameExtension:`），所以**只给具体扩展名**（`*.mp4;*.mov;*.webm`）；写 `*.*` 会变成扩展名 `*` —— 实测 macOS 返回的是**无意义的 dynamic UTType**（`dyn.ah62d4rv4ge8wy`，不是「所有文件」也匹配不到真实文件），空扩展名才返回 nil。`desktop/picker_test.go` 的 `TestPickerFiltersUseConcreteExtensions` 钉住。
11. **「不覆盖」判定失败时绝不能清理目标文件**：`vault.SealOptions{Overwrite:false}` 在**写第一个字节之前**就用 `O_EXCL` 判定并返回 `ErrTargetExists`，此时目标文件是**用户既有的密档**。队列若一律「失败即删掉半成品」，就会把用户既有的密档删掉（曾致 L2 用例报 `open …a.mp4.svid: no such file or directory`，属**数据丢失**）。区分「自己写了一半的产物」与「预先存在的目标」：只有前者可删。
12. **Wails 内置的 icns 编码器不能用**：`internal/build/packager.go` 把原始 1024 图交给 `icns.Encode`，而该库 `Encoder.Algorithm` 零值 = **NearestNeighbor**（源码 `interpolation.go` + `icns.go` 注释「Uses nearest neighbor as interpolation algorithm」），且产物只有 **5 个 @2x 条目**（缺 16/32/128/256/512 的 1x）→ 32px 及以下锯齿明显（人眼对比过：最近邻 32px 边缘呈方块状）。本仓库改为 `sips` 逐尺寸高质量缩放 → `iconutil -c icns`（10 个条目）。**`.icns` 属被封存的资源**，替换后签名失效，必须紧跟 `codesign --force --deep --sign - <app>`（Wails 自己在包好资源后也是这一步），验证用 `codesign --verify --deep --strict`。图标源 `desktop/build/appicon.svg`+`appicon.png` 必须入库（`desktop/icon_test.go` 钉住存在且不是默认灰阶图标）；**注意别把 `desktop/build/` 整目录写进 .gitignore**——它会连带吞掉图标源（与 `desktop/frontend/dist/index.html` 同一类事故）。改图标：改 SVG → `make desktop-icon-svg` → `make desktop`。

## 目录树 / 播放页（目录模式）要点

- `ScanLibrary` 递归扫描（`filepath.WalkDir`），跳过隐藏项、符号链接与白名单外文件；`Entry.Rel` 为库内相对路径（`Label` 即它）。
- 容器按**明文首字节嗅探**（`DetectContainer`：`ftyp` brand `"qt  "` → mov；EBML DocType `webm`/`matroska` 区分，mkv 明确拒绝），不信任文件扩展名。
- 索引页与播放页侧栏**共用同一棵树与同一套模板**（`treeCSS` + `treeTmpl`）；树在 `Library` 构造时扫描一次，追加密档后需重跑 `play` 才可见。
- 播放页 `<aside class="tree">` 常驻左侧（`position:sticky; height:100vh`），`li.file.active` 高亮并 `scrollIntoView`；≤820px 移到播放器上方；全屏只 `<video>` 全屏。
- **页面外观 = 原生深色 app，不是网页**（AC7.9，用户反馈「放个超链接就露馅」）：四页共用 `page.go` 的 `baseCSS`；可点元素一律 `<button>` 或 `<a class="btn">`（导航）／`<a class="row">`（整行可点列表行），禁止无 class 的裸 `<a>` 与 `text-decoration:underline`；工具栏 `header.toolbar > .tbwrap` 与正文同宽（`--content:840px`）左对齐。守护测试 `internal/play/page_style_test.go`（`styleFixturePages` 覆盖引擎全部页面）。改外观后想人眼核对：临时写个把页面渲染成 HTML 的夹具，用 headless Chrome `--screenshot` 出图看（夹具不入库）。
- 改可见文案前先查是不是只对 CLI 成立：曾写「关闭命令行窗口即结束会话」，在桌面外壳里是错的（已改为「明文不落盘」）。

13. **原生播放的两路要各自推进**：解码循环里曾写「视频没被 renderer 接受就 `continue`」，结果音频喂不进去、系统时钟（由音频设备驱动）走成 0.2 倍速、画面跟着慢。两路都要先尝试，只有都腾不出空间才等；`pendingVideo/pendingAudio` 与 `Seek` 共享，读写都要持锁。
14. **AppKit 只能在同一个线程上访问**：测试里用 `TestMain` + `runtime.LockOSThread()` 固定线程、只在那里开/关窗口；`runMode:beforeDate:` **一有输入就立刻返回**，不会等满毫秒，所以「pump N 毫秒」必须按真实时间循环驱动，否则测试的等待时间全是假的。
15. **`ditto -c -k` 不置 zip 的 UTF-8 标志位**：文件名里的 UTF-8 字节原样写入，macOS 归档实用工具显示正常，但 `unzip` 按 CP437 解 → `许?/`、`说??.txt`。`make dist` 末尾必须跑 `go run ./tools/ziputf8 <zip>`；`tests/e2e/dist_zip_test.go` 钉住产物里非 ASCII 名字都带 bit 11。Windows 包由 `tools/zipdist` 直接写 zip（Go 自动置 bit 11、条目分隔符固定 `/`），仍跑一遍 `ziputf8` 核对，别改用 `Compress-Archive`（Windows PowerShell 会写反斜杠分隔符）。
16. **shell 里 `$VAR` 后面紧跟中文标点会被当成变量名的一部分**：`echo "${SDK}（…）"` 里的全角括号让 sh 把变量名解析成 `SDK（`，`set -u` 下直接 `unbound variable`——而且只在「跳过构建」那条分支才会踩到（缓存在时那段代码不执行）。变量后接非 ASCII 时一律写 `${VAR}`。
17. **mpv 不能作为本项目依赖**：≥0.37 的 `meson.build` 里 `dependency('libplacebo')`/`dependency('libass')` 是裸依赖（无 `required:` 开关），`meson.options` 也没有关掉它们的选项 → 必然连带 libplacebo/vulkan + libass/freetype。要 demux+decode 就直接用 ffmpeg（见 ADR 0003）。
18. **mingw 下 ffmpeg 必须 `make V=1`**：静默规则把 `@printf …` 拼进 CC（`common.mak`），define 展开后的行首空格让 GNU Make 不认 `@` 前缀，sh 把 `@printf` 当命令名 → 首次冷构建必失败。`build-windows.ps1` 已固定 `make -j V=1`。
19. **PowerShell 5.1 按 ANSI 读 `.ps1`，含中文的脚本必须 UTF-8 带 BOM**：`apply_patch` 改写后 BOM 可能丢失，改完要复查（`[IO.File]::ReadAllBytes($p)[0..2]`）；测试读脚本时 `TrimPrefix "\ufeff"`。同理 PS 5.1 的 `*>` 把原生命令输出写成 UTF-16LE，要进产物的日志用 `| Out-String` + `Set-Content -Encoding UTF8`。
20. **GDI 显示层的帧缓冲是「所有权转移」而非共享**：`frameRing.nextDue` 弹出的帧归窗口线程，`surface.present` 换下来的旧帧必须 `recycle` 回池；隐藏/关闭时 `present` 原样返回入参，也要回收——否则 4 个缓冲耗尽后解码线程永远等空间（曾因槽位仍被解码器复用而触发真实数据竞争）。`go test -race ./desktop/playerwin` 钉住这条。
21. **waveOut 的播放位置只算「已播完」的字节**：`waveOutGetPosition(TIME_BYTES)` 在 4 块缓冲写满、刚提交完时返回 0，要等驱动真的播出去才涨；拿写指针或积压字节数当初钟会让画面提前 200 ms。时钟锚点应当是 `waveOutGetPosition` 换算的秒数（音频线程单调递增，暂停时停住，reset 时清 0 重锚）。另一个坑：交给驱动的缓冲必须用 C 侧 `calloc` 分配（`GoBytes`/Go 内存会被 GC 移动或复用），音量用软件增益乘样本，`waveOutSetVolume` 在不同设备/格式下不可靠。
22. **flv 的 `av_seek_frame` 会「成功」地回到开头**：flv 无索引，seek 不报错但下一包 pts=0，`ProbeSeekableFile` 的一次性解码器会把它当成可跳。别为这个改 `Decoder.Seek`（会改 macOS 行为），引擎侧对 flv 的 seek 只能靠容器白名单或后续加的真索引判断；E2E 的 seek 验收只用 avi。
23. **引擎从不调 `SetHidden`，原生播放面必须默认可视**：`/player/rect` 只做定位，不负责显隐；Windows 子窗口构造函数里若先 `SetVisible(false)`，真窗口里永远不出画（M4 的遗留 bug，测试用离屏截图看不出来，真 Wails 窗口才暴露）。构造时保持可见（0×0 或屏幕外定位都不会闪）。
24. **seek 之后立刻开声会把 waveOut 饿死约 200 ms**：`av_seek_frame` 后解码器要重新读包，先到的常常是视频关键帧，音频队列在 80 ms 设备缓冲之外没有余量。实测 flv 每次 seek 丢 ~0.20 s、avi ~0.04 s（探针在 position=0.000 处记录设备空转）；连续播放本身不漂移（60 s 真实设备静音喂数据速率 0.9997、零空转）。试过「攒够 160 ms 再写第一块」——会与视频帧环互锁：解码线程等环空、时钟等音频、音频等解码，画面位置永远停在 0。要修就在解码侧预取（seek 时先喂音频、视频帧暂存或丢弃），别在 `tick` 里推迟首写。
25. **flv 的 ProbeSeekable 已按容器判定为不可跳**（第 22 条的历史问题）：`Decoder.ProbeSeekable` 先看解封装器名字，`flv*` 直接返回 false；`TestProbeSeekable` 的 `flv.flv → false` 用例钉住。这是共享代码，macOS 行为同样收紧，符合 004 §2.6 的「无索引就禁用进度条」。
26. **Windows 桌面版构建必须 cgo + gcc，PATH 顺序要对**：`wails build` 用 `gcc` 编译 cgo；`.sdk\ffmpeg-win\bin` 要在 PATH 里，测试 exe 才能加载 5 个 DLL。构建入口是 `tools/ffmpeg-sdk/build-desktop-windows.ps1`（`make desktop-windows`）与 `dist-windows.ps1`（`make dist-windows`）。不能像 002 时代那样「纯 Go 交叉编译」。
27. **PS 5.1 调 GUI 子进程必须用 `Start-Process -Wait -PassThru`**：`& safemedia.exe` 不会等 GUI 进程结束，也拿不到真实退出码。`dist-windows.ps1` 的包内 selftest 靠 `-PassThru` 的 `ExitCode` 判定；另见第 19 条，含中文的 `.ps1` 必须 UTF-8 带 BOM。
28. **发行文本不许带构建机路径**：`说明.txt` / `许可/` 由脚本生成，`dist_zip_test.go` 断言文本里没有 `C:\Users\`、`orca\workspaces`、`AppData\Local\Temp`；同一测试在 Windows 上把 zip 解到临时目录、只从发行目录跑 `SAFEMEDIA_SELFTEST=1 safemedia.exe`，证明 DLL 是包内加载而不是开发机 PATH 命中。

## 桌面外壳（`desktop/`，specs/002）

- 外壳**零 UI、零逻辑**：只做「解账户（登录页回调）→ 起 loopback 服务 → 把系统 webview 指向它」；目录树/播放页/空闲锁定全部复用 `internal/play` 的既有页面。引导页 `desktop/frontend/dist/index.html` 由 `assetserver.Options.Middleware` 把 `__BOOT__` 换成 JSON（url 或 error），出错时窗口里显示中文原因而不是白屏。
- **锁定语义靠 `SoftLock`**：外壳传 `true`（锁定回登录页、端口存活、可再次解锁）；CLI 不传（零值 = 锁定时关停，行为与改动前一致）。改 `internal/play` 门控后**必须同时验证两条语义**（CLI 回归 + 外壳链路）。
- 登录流程：`GET /login`（表单）→ `POST /login`（`account` + `password`）→ 会话 cookie `sv_session`；会话启用时内容路由校验该 cookie，锁定态访问媒体路径 403（不 panic）。
- **多账户（US8）**：登录页有原生 `<select>`；账户列表由外壳发现后**注入**引擎（`Options.Accounts`/`LibraryOptions.Accounts`），引擎自身不遍历文件系统。`Unlock` 回调签名是 `func(accountID, password string)`；列表非空时 `account` 必须在列表内，否则在**调用回调之前**拒绝（AC8.4）。`internal/play` 的账户列表模块是 `accounts.go`，发现逻辑在 `internal/desktopcfg/accounts.go`，只读 keystore 公开地址在 `internal/account/address.go`。
- **页面不放说明性文案（AC8.6）**：登录页/索引页/播放页只留功能性信息（库根、数量、文件名与大小、错误原因）。红线说明留在 CLI 输出与文档里，别往页面上加「明文不落盘」「绝不导入…」这类段落——`page_style_test.go` 会判红（唯一例外：创建页与恢复页的「红线」提示，AC9.5，`TestRedlineNoticeOnlyWhereSecretsEnter` 钉住它只能出现在这两页——它们是用户交出/拿到助记词的地方，恢复页尤其可能被用来导入别人的钱包助记词；CLI 的 `account create` / `account recover` 同样先打印）。
- **账户管理在页面里做（US9）**：登录页 → `/accounts`（创建 / 恢复 / 删除），路由 `core.handleAccounts` 在 `gate` 里**只在锁定态**放行（解锁后 303 回索引页，`accounts_admin_page_test.go` 的 T9.1 钉住）。引擎侧接口是 `Options.AccountsAdmin`（`internal/play` 只定义接口），实现与落盘在 `internal/desktopcfg`（`accountAdmin`/`NewAccountAdmin`），账户文件发现也在那里。
- **图形化封存（US10）**：Wails 原生拖放（`options.DragAndDrop{EnableFileDrop:true}` + `runtime.OnFileDrop` → 绝对路径，**不经 DOM/webview**）→ 外壳 `App.dropPaths` POST 引擎的**令牌地址** `/drop/<token>`（token 只在外壳进程内存里、从不渲染进页面；同 `/media/<token>` 款）→ 引擎队列（`internal/seal`，`Options.Sealer`/`LibraryOptions.Sealer` 注入，`internal/play` 只定义接口 `SealFactory`/`SealQueue`）→ `runtime.WindowExecJS` 跳 `/seal` 面板；`/seal/status` 每秒轮询出实时进度，**它不调 `touch()`**（自动刷新不得刷掉空闲锁定）。失败/锁定态用原生对话框说明原因（409/403）。**封存中空闲看门狗跳过判定**（`SealQueue.Active()`），显式 `lock()` 会 `Cancel()` 队列；队列结束后重扫库根（AC10.10）。输入展开逻辑 CLI 与页面**共用 `internal/seal.Collect`**（CLI 输出与退出码逐字不变）。
- **页内选输入（US11，拖放的保底路径）**：封存面板上方「选择视频文件…／选择文件夹…」→ `POST /seal/pick/files|folder` → `Options.Picker`（`internal/play` 只定义接口 `FilePicker{PickFiles,PickFolder}`，实现是外壳的 `desktop/picker.go`，调 `runtime.OpenMultipleFilesDialog`/`OpenDirectoryDialog`）→ 与 `/drop` 共用 `startSealFromPaths`。**对话框取消返回空 = 状态不变**（AC11.4），报错写 `sealStatus.Error` 在面板上显示中文原因，引擎不 panic。**引擎页面根元素必须声明 `--wails-drop-target: drop`**，且外壳必须 `DisableWebViewDrop:true`——Wails 源码明说「WebView 只有在 DisableWebViewDrop=true 时才无条件接管拖放，否则是否放行由页面行为决定」，拖放失效的根因就在这里（`page_style_test.go` 钉住该声明）。**拖放可达性只有人能验**：自动化只覆盖到「投递 API → 队列 → 面板」，真实拖动动作必须由用户确认。
- **封存不覆盖已存在的密档**：`vault.SealOptions{Overwrite:false}` 用 `O_EXCL` 在写第一个字节之前判定（`ErrTargetExists`）；CLI 仍走 `SealFileWithProgress`（默认覆盖，语义不变）。取消/失败清理半成品（其中不含明文）。
- **创建账户的助记词只出现一次**：`Create` 生成账户 → 助记词只在内存 challenge 里（`putChallenge`）→ 复述抽查通过后才 `ConfirmCreate` 写盘；助记词**从不预写盘**（cli 也是这个顺序），`CancelCreate` 丢弃。抽查失败可重抄，口令与助记词不回显到页面。账户管理页响应头同样 `no-store`，webview 不留缓存。
- **库根在页面里可换**（US7）：索引页 → `/library` 目录选择页（逐级浏览 + 每目录直含密档数）→ `POST /library` → `SetRoot` 规范路径、重扫、原子替换 root/tree/byID/order（`id` 重新分配）→ 回调 `LibraryOptions.OnLibraryChange`（外壳写 `desktop.json` 并保留 account 字段；CLI 不传该回调，选择只对本次会话有效）。非法路径**不改动任何状态**、在页面内显示中文原因；`~` 会展开、相对路径规范为绝对路径。锁定态一律回登录页（不枚举本机目录）。
- 分发：`make desktop`（含图标 `.icns` 重做与重新自签）→ `make dist`（`.app` + CLI + 说明打成 zip）→ `make release`（`gh`）。macOS 桌面版为 arm64、不签名不公证；arm64 上 Go 自动 ad-hoc 签名，用户只需 `xattr -dr com.apple.quarantine`。发版前可跑 `codesign --verify --deep --strict desktop/build/bin/safemedia.app` 确认签名仍然有效。Windows 用 `make dist-windows`（在 Windows 主机上跑，需 `gcc` 在 PATH）：`build-desktop-windows.ps1` 用 `wails build -s -platform windows/amd64` + cgo 产出 `safemedia.exe`，再纯 Go 编译 `safemedia-cli.exe`，`bundle-windows.ps1` 装 5 个 DLL 与 `许可/`，`说明.txt` 由脚本生成，包内 selftest 通过后 `tools/zipdist` 打 zip（60MB 门禁）并打印 sha256。
- **明文红线在 webview 缓存上已验证**：WKWebView 用持久化数据仓库（`~/Library/Caches/<bundle-id>/WebKit`、`~/Library/WebKit/<bundle-id>`），但它尊重 `Cache-Control: no-store`——对照实验（可缓存对照有残留、引擎 `no-store` 响应与真实 mp4 流零残留）见 `tests/e2e/REPORT.md` 的 002 段。**改播放页/媒体响应头时不得去掉 `no-store`。**

## 本机环境（opencode 网关）

本机 opencode 走局域网 yfgw 网关的思考型模型，思维链无法关闭，重负载轮次会烧光 completion 预算 → **空正文**或工具参数生成不全（`tool.input-incomplete`）。因此：**一次只 write 一个大文件**（多个大文件同批必被截断）；先写正文再调用工具，不要在 reasoning 里起草大文件；手工构造的测试 JSON 先过解析器再下结论。codegraph MCP 在本机不可用（已 `disabled`），CLI `codegraph explore` 可用。

## 本机环境（工具链怪癖）

本机装了 WorkBuddy 的「brokered FS」shim，会**随机**让裸调用的核心工具以 `Brokered program policy check unavailable`（exit 13）失败，`npm` 更是直接崩溃（`tryBrokerFileTokenSync: connect failed: Connection refused`）。规避：核心工具用绝对路径（`/bin/ls`、`/usr/bin/tail`）；**不要依赖 npm** —— 桌面外壳的前端构建用 `wails build -s` 跳过。

## 交付门禁

- `make test`（L1+L2）全绿；`make test-l3` 生成 `tests/e2e/REPORT.md` 且**全 PASS**（优先带真实样本跑）。
- 发版用 `make dist VERSION=x.y.z` 产出可双击运行的 `.app`；Windows 桌面 + 命令行包用 `make dist-windows VERSION=x.y.z`（cgo + 5 DLL，包内自带六容器原生播放，不需要 mpv）。Windows 签名与公证不在首版范围。
- 用户可见行为/命令/退出码变化 → 同步更新 `docs/manual.md`。
- 新缺陷 → 记录根因/影响范围/修复文件，**回流本文件「易错点」**；构建/测试/结构/约定变化 → 同步本文件与 `specs/001/*.md`。
