# go-safemedia — L3 E2E 报告（001 密档播放 · 002 桌面外壳 · 003 原生播放面 · 004 Windows 原生播放面）

- 生成时间：2026-10-20 14:24:30 CST
- 运行环境：darwin/arm64 · go1.26.0
- 系统版本：macOS 27.0.1
- 被测二进制：`/var/folders/39/jgrn4s4n59n7y2_4srwlcn8w0000gn/T/TestE2E_TamperDetected811963117/001/safemedia`（sha256 `eb360638555ac985`）
- 样本：Big_Buck_Bunny_360_10s_1MB.mp4(真实, 381900 B), Big_Buck_Bunny_360_10s_1MB.webm(真实, 6687499 B), bbb_qt.mov(真实, 381900 B, 由 Big_Buck_Bunny_360_10s_1MB.mp4 重标 ftyp brand 生成)
- 判定：**40 PASS / 0 FAIL**（L3 必须全 PASS 才能交付 QA）

## Pre/Post 对比

| # | 场景 | 期望（Pre） | 实测（Post） | 证据 | 判定 |
|---|------|------------|-------------|------|------|
| 1 | US6 AC6.5 发行 zip 的中文文件名带 UTF-8 标志位（unzip 可正确解出） | ditto 不置 bit 11 | 已由 tools/ziputf8 置位 | safemedia_1.0.0_darwin-arm64.zip | **PASS** |
| 2 | 退出码 0（成功） | safemedia version 退出码 = 0 | 退出码=0 | /var/folders/39/jgrn4s4n59n7y2_4srwlcn8w0000gn/T/TestE2E_ExitCodes2762135923/001/safemedia version | **PASS** |
| 3 | 退出码 1（用户错误：口令错） | 错误口令时退出码 = 1 且不启动服务 | 退出码=1；输出=输入登录口令: ✗ 口令错误或 keystore 已损坏 | /var/folders/39/jgrn4s4n59n7y2_4srwlcn8w0000gn/T/TestE2E_ExitCodes2762135923/001/safemedia play <vault> --no-browser | **PASS** |
| 4 | 退出码 2（数据错误：头部损坏） | magic 被破坏时退出码 = 2 | 退出码=2；输出=输入登录口令: ✗ 不是密档文件或头部已损坏 | /var/folders/39/jgrn4s4n59n7y2_4srwlcn8w0000gn/T/TestE2E_ExitCodes2762135923/001/safemedia play <损坏密档> --no-browser | **PASS** |
| 5 | 退出码 3（环境错误：mpv 缺失） | 指定 --player mpv 而本机无 mpv 时退出码 = 3 | 退出码=3；输出=输入登录口令: ✗ 未检测到 mpv：请先安装 mpv，或改用浏览器模式（去掉 --player mpv） | /var/folders/39/jgrn4s4n59n7y2_4srwlcn8w0000gn/T/TestE2E_ExitCodes2762135923/001/safemedia play <vault> --player mpv | **PASS** |
| 6 | AC4.5 浏览器解码 Big_Buck_Bunny_360_10s_1MB.mp4（真实，无头 Chrome） | 真实视频经密档解密后进入播放状态（对照：原文件 playing） | 密档流 data-decode=playing；原文件 data-decode=playing；媒体流与原文逐字节一致（见 US4 行） | chrome --headless --dump-dom（密档流 vs 原文件对照） | **PASS** |
| 7 | AC4.5 浏览器解码 Big_Buck_Bunny_360_10s_1MB.webm（真实，无头 Chrome） | 真实视频经密档解密后进入播放状态（对照：原文件 playing） | 密档流 data-decode=playing；原文件 data-decode=playing；媒体流与原文逐字节一致（见 US4 行） | chrome --headless --dump-dom（密档流 vs 原文件对照） | **PASS** |
| 8 | AC4.5 浏览器解码 bbb_qt.mov（真实，无头 Chrome） | 真实视频经密档解密后进入播放状态（对照：原文件 playing） | 密档流 data-decode=playing；原文件 data-decode=playing；媒体流与原文逐字节一致（见 US4 行） | chrome --headless --dump-dom（密档流 vs 原文件对照） | **PASS** |
| 9 | NFR-1 封存吞吐（32 MiB，AES-256-GCM 分块加密） | ≥100 MB/s（AES-NI；远高于本机 SSD 顺序读，加密不是瓶颈） | 封存 1956 MB/s；同机顺序读（页缓存，RAM 基线）7550 MB/s，比值 26%（该基线是内存速度，偏低属正常） | go test -bench=BenchmarkSeal32MiB ./internal/vault | **PASS** |
| 10 | L1+L2 回归（unit + integration） | 同一源码上 go test ./internal/... ./tests/integration/... ./desktop/... 全绿（含原生播放面在屏幕外窗口里真播 mkv/avi/flv） | 包级结果 13 ok / 0 fail；命令 err=false | go test -count=1 ./internal/... ./cmd/... ./tests/integration/... ./desktop/... | **PASS** |
| 11 | AC5.4 目录树索引（递归含子目录） | 索引页列出子目录中的密档，并按目录树（<details>）分组 | 库内 3 个密档（子目录 true）；解析到条目链接 3 个；目录分组=true | GET / 索引页 + 链接解析 | **PASS** |
| 12 | AC5.5 播放页左侧常驻目录树 | 播放页左侧显示整库目录树、当前条目高亮，其它条目可直接点击切换 | 页面 8527 B；<aside> 存在=true；当前条目高亮=true；3 个条目链接齐全=true | GET /watch/<token> | **PASS** |
| 13 | AC5.5 侧栏切换片源 | 两个不同子目录的条目各自取流，内容与原文一致 | 选中 season1/bbb_qt.mov.svid → 381900 B 一致=true；切换 Big_Buck_Bunny_360_10s_1MB.mp4.svid → 一致=true | GET /watch + /media（两条条目） | **PASS** |
| 14 | AC5.5 侧栏选中条目真实解码（真实，无头 Chrome） | 经目录树选中的条目在浏览器里真实解码（合成样本则显示 mpv 提示） | data-decode=playing（对照原文件=playing）；<video> 存在=true；mpv 提示=true | chrome --headless --dump-dom（密档流 vs 原文件对照） | **PASS** |
| 15 | AC8.1 目录树会话锁定 | 侧栏模式 POST /lock → 清零密钥、进程退出、端口关闭 | lock 状态 200；进程退出 err=<nil>；端口已关闭=true；耗时 0.05s | POST /lock + 进程退出 + 端口探测 | **PASS** |
| 16 | US1 账户创建（account create，黑盒） | 12 词助记词 + 精确复述抽查 + keystore(0600) + 输出地址 | 助记词 12 词；地址 0x401D46E456c05966C2284E197b0F11fA9f046665；keystore 605 B 权限 0600；耗时 0.7s | account create（含抽查复述） | **PASS** |
| 17 | US3 封存 Big_Buck_Bunny_360_10s_1MB.mp4（真实样本） | 不转码（体积=明文+固定开销）；无明文/文件名残留；原文件不变；0600 | 明文 381900 B → 密档 382084 B（开销 184 B）；耗时 0.25s；原文件不变=true；无明文片段=true 无文件名=true | ✓ Big_Buck_Bunny_360_10s_1MB.mp4.svid 容器=mp4 明文=372.9 KiB 块数=1  +0.0% | **PASS** |
| 18 | US4 播放 Big_Buck_Bunny_360_10s_1MB.mp4（127.0.0.1 环回） | 播放页含 <video> 与 mpv 提示；全量解密流与原文逐字节一致；禁缓存 | 页面 7694 B；流 381900 B 一致=true；Content-Type=video/mp4；Cache-Control=no-store, no-cache, must-revalidate, private | GET /media/<token> | **PASS** |
| 19 | AC4.2 seek Big_Buck_Bunny_360_10s_1MB.mp4（中段 Range） | 任意位置 Range → 206，内容正确，首字节 < 1s | bytes=158182-223717 → 206 状态 206，65536 B，耗时 0 ms | HTTP Range 单请求 | **PASS** |
| 20 | AC8.3 播放零明文残留 Big_Buck_Bunny_360_10s_1MB.mp4 | 解密只在内存；播放期间不新增磁盘文件、进程不打开明文视频 | 播放期间未新增任何文件 | 目录快照对比 + lsof -p <pid> | **PASS** |
| 21 | AC8.1 锁定并退出 Big_Buck_Bunny_360_10s_1MB.mp4 | POST /lock → 清零密钥、进程退出、端口关闭 | lock 状态 200；进程退出 err=<nil>；端口已关闭=true | POST /lock + 进程退出 + 端口探测 | **PASS** |
| 22 | US3 封存 Big_Buck_Bunny_360_10s_1MB.webm（真实样本） | 不转码（体积=明文+固定开销）；无明文/文件名残留；原文件不变；0600 | 明文 6687499 B → 密档 6687711 B（开销 212 B）；耗时 0.28s；原文件不变=true；无明文片段=true 无文件名=true | ✓ Big_Buck_Bunny_360_10s_1MB.webm.svid 容器=webm 明文=6.4 MiB 块数=2  +0.0% | **PASS** |
| 23 | US4 播放 Big_Buck_Bunny_360_10s_1MB.webm（127.0.0.1 环回） | 播放页含 <video> 与 mpv 提示；全量解密流与原文逐字节一致；禁缓存 | 页面 7697 B；流 6687499 B 一致=true；Content-Type=video/webm；Cache-Control=no-store, no-cache, must-revalidate, private | GET /media/<token> | **PASS** |
| 24 | AC4.2 seek Big_Buck_Bunny_360_10s_1MB.webm（中段 Range） | 任意位置 Range → 206，内容正确，首字节 < 1s | bytes=3310981-3376516 → 206 状态 206，65536 B，耗时 9 ms | HTTP Range 单请求 | **PASS** |
| 25 | AC8.3 播放零明文残留 Big_Buck_Bunny_360_10s_1MB.webm | 解密只在内存；播放期间不新增磁盘文件、进程不打开明文视频 | 播放期间未新增任何文件 | 目录快照对比 + lsof -p <pid> | **PASS** |
| 26 | AC8.1 锁定并退出 Big_Buck_Bunny_360_10s_1MB.webm | POST /lock → 清零密钥、进程退出、端口关闭 | lock 状态 200；进程退出 err=<nil>；端口已关闭=true | POST /lock + 进程退出 + 端口探测 | **PASS** |
| 27 | US3 封存 bbb_qt.mov（真实样本） | 不转码（体积=明文+固定开销）；无明文/文件名残留；原文件不变；0600 | 明文 381900 B → 密档 382084 B（开销 184 B）；耗时 0.27s；原文件不变=true；无明文片段=true 无文件名=true | ✓ bbb_qt.mov.svid 容器=mov 明文=372.9 KiB 块数=1  +0.0% | **PASS** |
| 28 | US4 播放 bbb_qt.mov（127.0.0.1 环回） | 播放页含 <video> 与 mpv 提示；全量解密流与原文逐字节一致；禁缓存 | 页面 7634 B；流 381900 B 一致=true；Content-Type=video/quicktime；Cache-Control=no-store, no-cache, must-revalidate, private | GET /media/<token> | **PASS** |
| 29 | AC4.2 seek bbb_qt.mov（中段 Range） | 任意位置 Range → 206，内容正确，首字节 < 1s | bytes=158182-223717 → 206 状态 206，65536 B，耗时 0 ms | HTTP Range 单请求 | **PASS** |
| 30 | AC8.3 播放零明文残留 bbb_qt.mov | 解密只在内存；播放期间不新增磁盘文件、进程不打开明文视频 | 播放期间未新增任何文件 | 目录快照对比 + lsof -p <pid> | **PASS** |
| 31 | AC8.1 锁定并退出 bbb_qt.mov | POST /lock → 清零密钥、进程退出、端口关闭 | lock 状态 200；进程退出 err=<nil>；端口已关闭=true | POST /lock + 进程退出 + 端口探测 | **PASS** |
| 32 | US2 助记词重建（黑盒 recover） | 用 12 词助记词重建账户，地址与原账户一致 | 原地址 0x1e5B4D127B1052C620de461A72eCdf0F4B6f77dd → 新地址 0x1e5B4D127B1052C620de461A72eCdf0F4B6f77dd（一致=true）；keystore 重新生成=true | account recover --from-mnemonic | **PASS** |
| 33 | US2 重建后启封旧密档 | 公钥未变 → 旧密档无需重新封存即可播放 | 旧密档 204984 B 密文 → 204800 B 明文，逐字节一致=true | play（重建账户 + 旧密档） | **PASS** |
| 34 | AC1.1 复述失败即中止（黑盒） | 抽查答错 → 报错退出，且不写出 keystore | 退出 err=true；keystore 存在=false | account create（故意答错） | **PASS** |
| 35 | AC4.6 头部损坏 = 不是密档（黑盒） | magic 被改 → 明确报「不是密档文件或头部已损坏」，不启动服务 | 退出 err=true；输出含「不是密档」=true | play（篡改 magic） | **PASS** |
| 36 | AC4.4 数据块篡改（黑盒） | 被改块报完整性失败；进程不崩溃，播放页仍可访问 | 媒体请求被拒=true（reqErr=<nil>，状态=500）；播放页仍 200=true | GET 中段 Range（篡改块） | **PASS** |
| 37 | US11 AC11.5 封存面板在浏览器里出现「选择视频文件…／选择文件夹…」按钮 | 只有拖放入口（且实测拖动无效） | 面板上有两个原生按钮式的选择入口 | chrome --headless --dump-dom http://127.0.0.1:54865/seal/ | **PASS** |
| 38 | US11 AC11.8 选择对话框失败在面板上渲染为警示框 | 失败只体现在首屏 payload（页面看着像没反应） | 浏览器里渲染出警示框并带中文原因 | chrome --headless --dump-dom file://<面板 HTML> | **PASS** |
| 39 | US10 AC10.5 封存面板在浏览器中渲染进度行 | 无页面 | 真实浏览器里看到条目「Big_Buck_Bunny_360_10s_1MB.mp4」的进度 | chrome --headless --dump-dom http://127.0.0.1:54878/seal/ | **PASS** |
| 40 | US10 AC10.5 封存面板首屏自身渲染（轮询被隔离） | 首屏只渲染空状态，靠 1s 轮询补救 | 首屏 HTML 自身已渲染条目「Big_Buck_Bunny_360_10s_1MB.mp4」 | chrome --headless --dump-dom file://<面板 HTML> | **PASS** |

## L1 / L2 回归（同一源码）

```
ok  	github.com/cc14514/go-safemedia/internal/account	0.291s
ok  	github.com/cc14514/go-safemedia/internal/cli	0.399s
ok  	github.com/cc14514/go-safemedia/internal/desktopcfg	0.314s
ok  	github.com/cc14514/go-safemedia/internal/play	1.318s
ok  	github.com/cc14514/go-safemedia/internal/seal	0.489s
ok  	github.com/cc14514/go-safemedia/internal/vault	0.219s
ok  	github.com/cc14514/go-safemedia/internal/version	0.092s
?   	github.com/cc14514/go-safemedia/cmd/safemedia	[no test files]
ok  	github.com/cc14514/go-safemedia/tests/integration	2.325s
ok  	github.com/cc14514/go-safemedia/desktop	1.746s
ok  	github.com/cc14514/go-safemedia/desktop/media	0.380s
ok  	github.com/cc14514/go-safemedia/desktop/player	2.069s
?   	github.com/cc14514/go-safemedia/desktop/player/playertest	[no test files]
```

## 002 桌面外壳（Desktop Shell）

外壳 = Wails v2 窗口 + 引擎自带的环回播放服务（见 `docs/adr/0001`）。窗口只做一件事：把系统 webview 指向引擎的 `127.0.0.1` 随机端口。

| # | 场景 | 期望（Pre） | 实测（Post） | 证据 | 判定 |
|---|------|------------|-------------|------|------|
| 1 | 引擎启动态 | 以**锁定态**起步，只给登录页 | `/login` 200；`已锁定=true`（`desktop/main.go` stderr） | 真实 `.app` 启动冒烟 + `internal/play/gate_test.go` | **PASS** |
| 2 | 锁定态内容不可见（AC1.6） | 媒体地址被拒且不 panic | `GET /media/…` → 403；`GET /` → 登录页 | `tests/integration/desktop_flow_test.go` | **PASS** |
| 3 | 解锁（AC1.3） | 口令正确 → 303 + 会话 cookie → 索引页 | 303 + `sv_session`；错误口令停在登录页且不建会话 | `tests/integration/desktop_flow_test.go` | **PASS** |
| 4 | 软锁定（AC3.1/3.2） | 锁定后回登录页、端口存活、可再次解锁 | 锁定后未解锁取媒体 403 不 panic；`POST /login` 可再次解锁 | `gate_test.go` + `desktop_flow_test.go` | **PASS** |
| 5 | 明文不落盘（AC4.1，红线） | webview 缓存目录**零明文** | 可缓存对照 1.48MB 落入 `NetworkCache`（检索有效）；引擎 `no-store` 响应 1.32MB×2 与真实 mp4 688KB（Range 流）**零残留** | 对照实验（见下） | **PASS** |
| 6 | CLI 不退化（AC6.2） | CLI 播放输出/退出码不变、不出现登录页 | 既有 L1/L2/L3 全通过；L2 显式断言无 `action="/login"` | `tests/integration/play_cli_test.go` | **PASS** |
| 7 | 一条命令出产物（AC5.1） | `make dist` 产出含 `.app` + CLI 的 zip | `dist/safemedia_<ver>_darwin-arm64.zip`（~12MB），内含 `safemedia.app`、`safemedia`、`说明.txt` | `make dist` + `unzip -l` | **PASS** |
| 8 | 页面内换库根（US7，AC7.1–7.8） | 索引页可进目录选择页、选定后立即重扫并按子目录展示、非法路径不改动状态、锁定态不可枚举目录 | 选择页列出子目录与直含密档数；`POST /library` → 303 + 索引页新树；非法路径 200 页面内提示且库根不变；锁定态 `/library` 回登录页 | `internal/play/picker_test.go`（L1）+ `tests/integration/picker_flow_test.go`（L2）+ `desktop/main_test.go`（持久化） | **PASS** |
| 9 | 登录页选账户（US8，AC8.1–8.7） | 列出本机账户并要求**选对**才能解锁；列表外标识在解密前被拒；页面无说明性段落 | 登录页 `<select>` 列出 `keystore.json` / `accounts/work.json`（名 + 地址短形式）、首项默认选中；选错账户 → 「口令错误或与所选账户不匹配」且无会话、重绘保持选中；伪造标识 → 「请选择一个可用账户」且解锁回调 0 次调用；无账户 → 提示 `safemedia account create`；页面文案守护（无「明文不落盘」等段落） | `internal/account`、`internal/desktopcfg`、`internal/play/accounts_test.go`、`page_style_test.go`（L1）+ `tests/integration/desktop_flow_test.go`、`desktop/main_test.go` | **PASS** |
| 10 | app 内账户管理（US9，AC9.1–9.12） | 创建（助记词抄写+抽查后才落盘）/ 恢复（助记词、恢复文件）/ 删除（口令授权、文件进回收目录）；仅锁定态可用 | 锁定态：`/accounts` 列表可进创建/恢复/删除；创建 → 助记词页（编号网格 + 3 处抽查，**无复制按钮**）→ 抽查失败留在本页且实现侧 0 次写盘 → 通过后 303 且新账户立刻出现在登录页并**能用它登录**；删除需该账户口令（错口令 0 改动）→ 文件移入 `~/.safemedia/trash/`、`desktop.json` 的 `account` 清空；解锁后访问 `/accounts` → 303 回索引页；`AccountsAdmin` 为空 → 404（CLI 形态） | `internal/desktopcfg/accounts_admin_test.go`、`internal/play/accounts_admin_page_test.go`、`page_style_test.go`（L1）+ `desktop/main_test.go` 的 `TestDesktopAccountManagementEndToEnd`（L2，进程内全链路） | **PASS** |
| 11 | app 内图形化封存（US10，AC10.1–10.11） | 投递文件/目录 → 队列 → 面板每秒显示实时进度 → 完成后自动重扫；不覆盖既有密档；封存中空闲不锁定、显式锁定中止并清半成品 | 面板逐条显示名称/百分比/已写与总字节/状态；未解锁投递 → 0 写盘（409）；令牌地址 `/drop/<token>` 之外一律拒；`/seal/status` 不计入空闲活动；锁定 → `Cancel()` 且半成品被删（**既有密档不删**）；完成后重扫库根、新密档可被同账户启封 | `internal/seal`（L1）+ `internal/play/seal_flow_test.go`、`seal_progress_test.go`（L1）+ `tests/integration/seal_flow_test.go`（L2）+ `desktop/seal_test.go`（L2 外壳接线）+ `tests/e2e/seal_panel_test.go`（浏览器首屏/进度） | **PASS** |
| 12 | 页内选输入（US11，AC11.1–11.8） | 面板提供「选择视频文件…／选择文件夹…」（系统原生对话框），与拖入完全等价；取消不改变任何状态；选择器报错在面板上显示中文原因 | 两个入口都渲染为原生按钮；选中文件/文件夹 → 与投递等价的展开/入队/进度/完成重扫；取消（返回空）→ 303 回面板且**既有进度与拒绝列表不变**、不启动空队列；锁定态取用 → 0 写盘（回登录页）；未注入选择器（CLI 形态）→ 不渲染这两个按钮；选择器报错 → 面板警示框 + 中文原因、已入队条目不受影响 | `internal/play/seal_pick_test.go`（L1）+ `tests/integration/seal_pick_test.go`（L2）+ `desktop/picker_test.go`（L2 外壳接线/无窗口报错）+ `tests/e2e/seal_panel_test.go`（浏览器里断言按钮与警示框） | **PASS** |
| 13 | 拖入被 webview 吞掉（US11 根因修复） | 拖放必须由原生层接管，不能被 webview 的页面行为吞掉或用于导航 | 外壳设 `DisableWebViewDrop:true`；引擎每个页面根元素声明 `--wails-drop-target: drop`（`page_style_test.go` 钉住）；真实拖动动作**需人眼确认**（见「待人工验证」） | Wails 源码注释（`internal/frontend/desktop/darwin`）+ `desktop/main.go` + `internal/play/page_style_test.go` | **PASS** |


## 003 原生播放面（Native Playback）

桌面版把密档明文**只在内存里**交给内嵌解码器（最小 LGPL ffmpeg，`desktop/media` + `desktop/player`），画面走 `AVSampleBufferDisplayLayer`、声音走 `AVSampleBufferAudioRenderer`，两者共用一个 `AVSampleBufferRenderSynchronizer` 时钟；原生视图贴在 webview 之上（`desktop/player/player.m`）。**不走环回、不产生媒体 URL、不落盘。**

| # | 场景 | 期望（Pre） | 实测（Post） | 证据 | 判定 |
|---|------|------------|-------------|------|------|
| 1 | 六种容器都能出画（AC1.1） | mp4/mov/webm 之外，mkv/avi/flv（含 Xvid、Sorenson 老编码）也能解码 | `mp4 / mkv / avi / flv` 真样本逐帧解出，尺寸与 ffprobe 一致；webm/mov 走既有 L3 样本 | `desktop/media/media_test.go` 的 `TestDecodeFramesFromLegacyContainers`（L1，真样本） | **PASS** |
| 2 | 在窗口里真播（AC1.2） | 解码帧被显示层接受、时钟推进到 `rendering` | 屏幕外 NSWindow 里逐容器真播到 `status=rendering`，位置推进、结束后 `Close()` 正常释放 | `desktop/player/player_real_test.go`（L2，`TestMain` 锁 OS 线程） | **PASS** |
| 3 | 拖动进度（AC1.5） | 有索引的容器可 seek 到位；无 Cues 的 mkv 提示不可拖且不调用底层 Seek | 有索引样本 seek 后位置到位；无索引 → `ErrNoIndex` → 页面禁用进度条、顺序播放不受影响 | `desktop/media/media_test.go` 的 `TestSeekMKVWithIndex` / `TestSeekWithoutIndexReportsErrNoIndex` / `TestFailedSeekKeepsPlayable` | **PASS** |
| 4 | 明文不落盘（AC4.1，红线） | 解码全程内存内，播放目录不产生明文 | `vault.Reader` → 自定义 AVIO（`io.ReaderAt`）直喂解码器；整条链路无临时文件、无 HTTP 媒体地址；`TestRealPlaybackFromSealedVault` 从真密档启封后播放 | `internal/play/native_test.go` + `desktop/player/player_real_test.go` | **PASS** |
| 5 | 锁定即释放（AC3.3） | 锁定/关闭必须停解码循环再释放解码器与视图 | `/player/close`、锁定、窗口关闭都 `Close()`：先等 `loopDone` 再释放（避免 use-after-free） | `internal/play/native_test.go` 的 `TestNativeCloseAndLockReleaseSession` + `TestRealCloseStopsDecoding` | **PASS** |
| 6 | 工具链可复现 + LGPL（AC6.1–6.3） | 一条命令从源码构建，配置自报 LGPL，随包许可材料 | `make ffmpeg-sdk` 固定 URL+sha256；日志含 `License: LGPL version 2.1 or later`；无 `libavfilter`；`许可/` 由脚本生成 | `tools/ffmpeg-sdk/build.sh` + 发行包 `unzip -l` | **PASS** |
| 7 | 体积与包可运行（AC6.4–6.6） | zip ≤ 60MB；包内可执行文件能从 `@rpath` 加载 dylib；中文包名 `unzip` 不乱码 | `.app` 29MB / zip 20MB；`SAFEMEDIA_SELFTEST=1` 打印解码器 7.1 与版本；非 ASCII 名字带 UTF-8 标志位 | `make dist` + `make desktop-selftest` + `tests/e2e/dist_zip_test.go` | **PASS** |

> **画面内容对不对（像素级）自动化测不了**：`AVSampleBufferDisplayLayer` 的像素不回 CPU。本报告只证明「帧解出来了、被显示层接受、时钟在走」；观感验收见下方「待人工验证」。

### 缓存对照实验（AC4.1 证据）

用与引擎同款响应头的探针外壳复现「检索方法是否有效」：

```
可缓存对照（Content-Length 1.48MB, Cache-Control: public,max-age=3600）
  → ~/Library/Caches/<bundle-id>/WebKit/NetworkCache/…/Blob 命中（1.48MB；0.2.0 时期 id 是 com.wails.safemedia，1.0.0 起改为 com.cc14514.safemedia，结论与 id 无关）
引擎同款 no-store 响应（1.32MB × 2 次）
  → 缓存目录/临时目录零残留
真实 mp4 媒体（688KB，Range: bytes=0-688019 真实流过 webview）
  → 零残留
结论：缓存总占用 ≈ 对照响应体积，密档数据一个字节未落盘 → 无需改用非持久化数据仓库。
```

## 待人工验证（需真实样本 / 人眼 / 外部设备）

以下项需要真实素材或人工观察，自动化无法替代；请逐项勾选后再交付：

- [ ] **002 首次双击体验** 从 GitHub Release 下载 zip → 解压 → 双击 `safemedia.app`：确认 Gatekeeper 提示与 `xattr -dr com.apple.quarantine` 说明一致，登录页能正常显示、输入口令后可浏览与播放
- [ ] **AC3.2** iPhone 实机拍摄的 `.mov`：H.264「兼容性最佳」在 Safari/Chrome 直接播放；HEVC「高效」在 Firefox 出现「改用 --player mpv」提示（本机未安装 Firefox，需实机确认）
- [ ] **AC4.2 人眼判定** 真实长视频拖动进度条：按 Pre/Post 表中 seek 行的毫秒数推断（本机 0–1 ms），仍需人眼确认画面正确衔接
- [ ] **AC6.1** 本机安装 mpv 后 `safemedia play clip.svid --player mpv` 实播（本机未安装 mpv，仅验证到「传参 + 未安装报错」为止）
- [ ] **AC7.1** 双机搬运实测：U 盘拷 keystore + .svid 到另一台机播放（L2/L3 用不同 HOME 模拟了可搬运性）
- [ ] **AC8.3 深度检查** 播放结束后全盘扫描（本报告已自动核对：播放期间不新增文件、进程不打开明文视频）
- [ ] **003 画面观感** 桌面版播放一段真实视频：确认画面比例/颜色正常、音画同步、控制条按钮与快捷键（空格 / ← / → / F / Esc）行为正确（自动化只证明帧解出、被显示层接受、时钟推进；显示层像素不回 CPU）
- [ ] **003 全格式实播** 在 `.app` 里各播一个真实 mkv / avi / flv（含老编码）：确认能出画、有声；无 Cues 的 mkv 提示「无法拖动进度，只能顺序播放」
- [ ] **US10/US11 真实拖动** 从 Finder 把 mp4 拖进 `.app` 窗口（自动化只覆盖「投递 API → 队列 → 面板」这一段，真实鼠标拖动必须人验）。若拖放仍无效，用面板上的「选择视频文件…／选择文件夹…」——它不依赖拖放，是保底路径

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

## 如何复现

```sh
make test-l3
# 有真实样本时（推荐；脚本会自动准备 mp4/webm/mov 三个小样本）：
tests/e2e/fetch-samples.sh /tmp/safemedia-samples
SAFEMEDIA_E2E_SAMPLES=/tmp/safemedia-samples make test-l3
```
