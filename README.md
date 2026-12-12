# go-safemedia

把一个视频**封存**成 `.svid` 密档，只有持有你账户私钥的人能**启封**播放——解密只在本机内存里发生，明文永不落盘。
用于「视频文件存在 U 盘/移动硬盘/网盘同步目录里，不想让捡到硬盘的人直接看到内容」的场景。

- 纯 Go，单二进制，**完全离线**：不上链、不联网、无遥测。
- 账户复用以太坊账户格式：BIP-39 助记词 → BIP-44 `m/44'/60'/0'/0/0` → secp256k1 → 标准 keystore v3（可用 MetaMask 等钱包打开验证）。
- 密档 `.svid` = 156 字节定长头部 + 4 MiB 分块 AES-256-GCM（每块独立随机 nonce，可随机访问，**拖进度条不需要从头解密**）。
- 命令行播放走 `127.0.0.1` 环回 HTTP 流给系统浏览器 `<video>`；装了 mpv 可用 `--player mpv` 作全格式逃生通道。
- **桌面版外壳**：macOS 与 Windows 版都自带解码器（内嵌最小 LGPL ffmpeg），一个窗口里播放 **mp4 / mov / webm / mkv / avi / flv**（含 Xvid、Sorenson、VP6 这类浏览器不解码的老编码）。画面走窗口内的原生子窗口、声音走系统音频，明文不落盘、不经环回。

## 威胁模型（说清楚什么防、什么不防）

| 防 | 不防 |
|---|---|
| **静态泄露**：密档文件被拷走 / 硬盘被捡到 → 没有账户私钥打不开 | **DRM / 防翻录**：播放时录屏、拍照、转发，本工具不做任何对抗 |
| **本机明文窥探**：解密只经环回端口，明文不落盘，播放期间磁盘上不产生视频明文 | **内存提取**：威胁模型不含「攻击者已能读你的进程内存」 |
| **搬运途中**：U 盘里的密档离开你的机器仍然安全 | **口令弱**：账户口令/助记词的强度由你自己负责 |

## 安装与构建

```sh
go build -o bin/safemedia ./cmd/safemedia     # 需要 Go 1.26+（见 go.mod）
# 或
make build
```

**Windows（桌面版 + 命令行）**：下载 `safemedia_<版本>_windows_amd64.zip`，解压得到 `safemedia.exe`（双击打开窗口）、`safemedia-cli.exe`（命令行）与 5 个 ffmpeg DLL（必须与 exe 同目录；`许可/` 里有 LGPL 全文与「可替换 DLL」说明）。桌面版需要 Microsoft Edge WebView2 运行时（Windows 11 自带；Windows 10 通常已随 Edge 安装），不需要另装解码器或 mpv。

📖 **完整使用手册见 [`docs/manual.md`](docs/manual.md)**（安装、命令详解、备份与恢复、兼容性、故障排查、FAQ）。

## 快速开始

```sh
# 1) 新建账户（会显示 12 词助记词并要求抄写 + 抽查复述；账户文件默认 ~/.safemedia/keystore.json）
safemedia account create

# 2) 封存视频（不转码；mp4 / mov / webm / mkv / avi / flv）
safemedia seal ~/Movies/clip.mp4 -o ~/vaults/clip.mp4.svid   # 单个视频
safemedia seal ~/Movies -o ~/vaults                          # 整个目录（递归）→ 另一个目录

# 3) 播放（起本地服务 + 自动开浏览器；Ctrl-C 或空闲 30 分钟自动锁定）
safemedia play ~/vaults/clip.svid
safemedia play ~/vaults/                  # 目录索引（递归子目录，按目录树展示），点选播放
safemedia play ~/vaults/clip.svid --player mpv      # 交给 mpv（HEVC 等）
```

## 桌面版（macOS / Windows）

不想开终端就用桌面版：一个原生窗口套系统 webview，内部仍是同一个引擎（首次进入是登录页，输入账户口令后即可浏览；空闲 30 分钟自动回到登录页）。

**macOS 版的播放是原生的**：视频由 app 内嵌的解码器（最小 LGPL ffmpeg）解码，画面贴在同一窗口里 webview 之上的原生视图上，声音走系统音频渲染器、两边共用一个时钟（音画同步）。所以 mkv / avi / flv 与浏览器不解码的老编码都能播，**不需要装 mpv**；控制条（播放/暂停、进度条、音量、全屏、空格/←/→）是自绘的，常驻画面下方、不压画面。没有索引的 mkv（缺 Cues）会提示「无法拖动进度，只能顺序播放」——顺序播放不受影响。

**Windows 桌面版的播放同样是原生的**（004 起）：同一个 Wails 窗口里由 cgo 链接的内嵌 ffmpeg（5 个 DLL 与 exe 同目录）解码，画面用 GDI `StretchDIBits` 画在 webview 之上的 `WS_CHILD` 子窗口里，声音走 waveOut，音频播放位置作为主时钟驱动视频；没有音轨或音频设备不可用时退回 QPC 节拍器并在页面写明原因。因此 **六种容器与老编码都能直接播**，不需要 mpv。没有索引的 mkv（缺 Cues）与 flv 会禁用进度条并提示「无法拖动进度，只能顺序播放」。窗口、登录、账户管理、封存面板与目录树与 macOS 版完全相同。

登录页会在**下拉框里列出本机所有账户**（`~/.safemedia/*.json` 与 `~/.safemedia/accounts/*.json`；每项显示文件名 + 地址短形式），**必须选对账户并输入该账户的口令**才能解锁——选错账户不会解密任何内容，只会提示「口令错误或与所选账户不匹配」。

**从 Release 安装**（推荐）：打开 [Releases 页面](https://github.com/cc14514/go-safemedia/releases/latest)，

1. 下载 `safemedia_<版本>_darwin-arm64.zip` 并解压（**需要 macOS 13+、Apple Silicon**；包内 `许可/` 是内嵌 ffmpeg 的 LGPL 材料）；
2. 首次双击 `safemedia.app` 若被 Gatekeeper 拦住（未签名/未公证），执行一次：

   ```sh
   xattr -dr com.apple.quarantine /path/to/safemedia.app
   ```

   然后重新双击即可。（首版不做签名与公证，仅 Apple Silicon。**Intel Mac / Linux 请从源码构建**；**Windows 用 `safemedia_<版本>_windows_amd64.zip`**（桌面 + 命令行）——Windows 桌面版用 cgo 内嵌解码器，见下。）

**从源码构建**（桌面外壳需要 `wails` CLI 与 Xcode 命令行工具，不需要 Node）：

```sh
make ffmpeg-sdk     # 首次构建内嵌的最小 LGPL ffmpeg（3–5 分钟；之后有 .complete 就跳过）
make desktop        # -> desktop/build/bin/safemedia.app（自动先跑 ffmpeg-sdk，再装 dylib/打图标/重签）
make desktop-run    # 构建并直接运行
make desktop-selftest   # 只验证包内可执行文件能从 @rpath 加载解码器（不开窗口）
```

只要**命令行**（纯 Go、无 cgo，可交叉编译到 Intel Mac / Windows / Linux）：

```sh
make build                                                    # -> bin/safemedia
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o safemedia.exe ./cmd/safemedia
CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -o safemedia-linux ./cmd/safemedia
```

Windows 桌面版（`wails` CLI + cgo；需要在 Windows 上构建，不能交叉编译）：

```sh
make ffmpeg-sdk-windows   # 首次从源码构建最小 LGPL ffmpeg 7.1 -> .sdk/ffmpeg-win（.complete 存在即跳过）
make dist-windows VERSION=1.0.0   # wails + cgo + 5 DLL + 许可/ + 说明.txt -> dist/...zip（60MB 门禁）
```

构建机需要 `gcc`（w64devkit 或 MSYS2/mingw）在 `PATH` 里，以及 `wails` v2.16.0；`make dist-windows` 会跑包内 `SAFEMEDIA_SELFTEST=1 safemedia.exe` 验证 DLL 真能从发行目录加载。

**看哪个库**：打开后**在界面里选** —— 索引页点「选择密档库（换扫描目录）…」，像文件浏览器一样逐级进入目录（面包屑、上级、每个子目录显示直含密档数），点「使用此目录作为库根」立即按该目录的子目录结构重扫并展示；选择会被记住（写入 `~/.safemedia/desktop.json`），下次启动仍用它。

默认库是 `~/.safemedia/library`（不存在时自动创建，空库会提示「没有密档」）。也可以直接手写配置（适合脚本化部署）：

```json
{ "library": "/Users/you/vaults" }
```

配置文件里还可以加 `"account"` 指定别的账户文件（默认 `~/.safemedia/keystore.json`）；它同时决定登录页里默认选中的是哪个账户，其余账户只要放在 `~/.safemedia/accounts/` 下就会被自动列出。

**账户管理也在 app 里**：登录页点「账户管理」，可以**创建**（当场显示助记词并要求复述抽查）、**恢复**（助记词 / 恢复文件）、**删除**（需输该账户口令，文件移入回收目录、密档不动）。这些动作只在锁定态可用。命令行仍是等价的备用通道（`safemedia account create` / `account recover`，用 `--account ~/.safemedia/accounts/工作.json` 归置多个账户）。

**封存视频也在 app 里**：有两条等价入口 —— 在「封存视频」面板点「**选择视频文件…／选择文件夹…**」（调用 macOS 自己的打开对话框，**不依赖拖放**），或把**视频文件**／**文件夹**拖进窗口。两者都会切到封存面板看**实时进度**（每个条目：名称、百分比、已写/总字节、状态；每秒刷新）。默认输出到**当前库根**（面板里可改，仅本次会话）；选定文件夹会递归展开其中的 mp4/mov/webm/mkv/avi/flv 并**保留相对目录结构**；非白名单、已存在的密档逐条给出原因并跳过，不影响其它条目；在系统对话框里取消不改变任何状态；未解锁时不会写任何文件（弹提示让你先解锁）；封存期间不触发空闲锁定，点「锁定」会中止队列并清理写了一半的文件；完成后自动重扫库根，新密档不用重启就能播。

> 从源码调试时可以直接带参数启动（`make desktop-run ARGS=~/vaults`）；但**双击启动的 `.app` 不会收到启动参数**（macOS 经 LaunchServices 启动时不送达），所以选库请用上面的配置文件。命令行封存（`safemedia seal`）与 app 里共用同一套展开规则与格式，两者都可。

**发布**（维护者）：

```sh
make dist VERSION=1.0.0      # -> dist/safemedia_1.0.0_darwin-arm64.zip（.app + CLI）
make dist-windows VERSION=1.0.0   # -> dist/safemedia_1.0.0_windows_amd64.zip（桌面 + CLI + 5 DLL + 许可/）
make release VERSION=1.0.0   # 上传到 GitHub Release（需 gh 已登录）
```

## 账户与恢复（两条独立路径）

| 坏了什么 | 怎么救 |
|---|---|
| 忘了登录口令 | `safemedia account export-recovery` 事先导出的**恢复文件**（独立恢复口令）→ `account recover` 重置登录口令 |
| 丢了整个账户文件 | `safemedia account recover` 用 **12/24 词助记词**重建（派生路径固定，重建后地址不变 → 旧密档无需重新封存） |

**红线**：`go-safemedia` 只有「新建账户」，**没有导入私钥/助记词**的功能。请不要把持有真实资产的钱包私钥/助记词用在加密视频这件事上——密钥复用意味着一处失窃、两处全完。

## 子命令

```
safemedia account create            新建账户
safemedia account export-recovery   导出恢复文件
safemedia account recover           助记词重建 / 恢复文件重置口令
safemedia seal <video>...           封存为 .svid
safemedia play <vault|dir>          启封播放
safemedia version                   版本信息
```

全局 `--account <path>` 覆盖账户文件位置；`play` 另有 `--player browser|mpv`、`--idle 30m`、`--no-browser`。

## 开发（SDD + TDD）

规格先行：`docs/requirements.md` → `specs/001/spec.md`（验收场景，用户评审门）→ `specs/001/plan.md` → `specs/001/tasks.md`；项目宪法 `.specify/memory/constitution.md`。

```sh
make test-l1     # L1 单元测试（开发者自检）
make test-l2     # L2 集成测试（Feature 完成门禁）
make test        # L1 + L2
make test-l3     # L3 E2E（交付门禁，产出 tests/e2e/REPORT.md）
make vet fmt smoke
```

L3 会做黑盒端到端：建账户 → 封存真实视频 → 起服务 → Range 拉流逐字节比对 → 篡改检测 → 锁定清零 → 助记词重建 → 搬运。有真实样本时可让无头 Chrome 做真实解码校验（含「原文件 vs 密档流」对照）：

```sh
tests/e2e/fetch-samples.sh /tmp/safemedia-samples
SAFEMEDIA_E2E_SAMPLES=/tmp/safemedia-samples make test-l3
```

## 术语

密档（Vault）/ 封存（Seal）/ 启封（Unseal）/ 账户（Account）/ 助记词（Mnemonic）/ 引擎（Engine）/ 桌面外壳（Desktop Shell）——详见 [`CONTEXT.md`](CONTEXT.md)。

## 许可

见 [`LICENSE`](LICENSE)。
