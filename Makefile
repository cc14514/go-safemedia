SHELL := /bin/bash
BIN   := bin/safemedia
PKG   := ./...

# 版本号唯一来源：internal/version/version.go 的 var Version。
VERSION ?= $(shell sed -n 's/^var Version = "\(.*\)"$$/\1/p' internal/version/version.go)
LDFLAGS := -X github.com/cc14514/go-safemedia/internal/version.Version=$(VERSION)

# 桌面外壳（Wails v2）。本机 npm 不可用，故用 -s 跳过前端构建（不需要 Node）。
WAILS     ?= $(shell go env GOPATH)/bin/wails
# 内嵌 ffmpeg 与外壳的最低 macOS 版本；必须与 tools/ffmpeg-sdk/build.sh 的 MIN_MACOS 一致。
MIN_MACOS ?= 13.0
DESKTOP := desktop/build/bin/safemedia.app
ICONSET := desktop/build/icon.iconset
# 图标源 SVG → PNG 用无头 Chrome（L3 已依赖它）；macOS 无内置 SVG 光栅化器（sips 不支持 SVG）。
CHROME  ?= /Applications/Google Chrome.app/Contents/MacOS/Google Chrome

# 桌面分发：macOS 用原生播放面；Windows v0 用 WebView2 浏览器播放。
# 见 specs/002/spec.md 的 Scope。
DIST    := dist
ARCH    := darwin-arm64
PKGNAME := safemedia_$(VERSION)_$(ARCH)
# Windows 桌面包（safemedia.exe + safemedia-cli.exe）。Wails v2 的 Windows
# 后端纯 Go（WebView2 由 go-webview2 加内嵌的 WebView2Loader.dll），不需要 cgo。
WINARCH := windows-amd64
WINPKGNAME := safemedia_$(VERSION)_$(WINARCH)
WINDESKTOP := desktop/build/bin/safemedia.exe
# 发布标签：始终是 v 开头，VERSION 带不带 v 都能用。
TAG     := v$(patsubst v%,%,$(VERSION))

.PHONY: all build test test-l1 test-l2 test-l3 lint vet fmt clean smoke \
        desktop desktop-windows desktop-icon desktop-icon-svg desktop-test desktop-run dist dist-windows release \
        ffmpeg-sdk-windows

all: build

build:
	go build -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/safemedia

## L1 单元测试（开发者自检门禁）
test-l1:
	go test ./internal/... ./cmd/... ./desktop/... ./tools/...

## L2 集成测试（Feature 完成门禁）
test-l2:
	go test ./tests/integration/...

## L3 E2E（QA 交付门禁，需真实浏览器与样本视频）
##   SAFEMEDIA_E2E_SAMPLES=<dir>  指定真实样本目录（见 tests/e2e/fetch-samples.sh）
##   SAFEMEDIA_E2E_NO_BROWSER=1   跳过无头浏览器解码校验
test-l3:
	go test -count=1 ./tests/e2e/... -v
	@echo "▶ L3 报告已生成：tests/e2e/REPORT.md"

test: test-l1 test-l2

vet:
	go vet $(PKG) ./desktop/...

fmt:
	gofmt -l -w .

lint: vet

smoke: build
	./$(BIN) --help

## 构建桌面外壳 .app（仅 macOS；需要 wails CLI 与 Xcode Command Line Tools）
desktop:
	@command -v $(WAILS) >/dev/null 2>&1 || { \
	  echo "缺少 wails CLI。安装：go install github.com/wailsapp/wails/v2/cmd/wails@v2.16.0"; exit 1; }
	@$(MAKE) --no-print-directory ffmpeg-sdk
	cd desktop && CGO_CFLAGS="-mmacosx-version-min=$(MIN_MACOS)" CGO_LDFLAGS="-mmacosx-version-min=$(MIN_MACOS)" \
	  $(WAILS) build -s -ldflags "$(LDFLAGS) -w -s"
	@$(MAKE) --no-print-directory desktop-icon
	@$(MAKE) --no-print-directory desktop-dylibs

## 构建内嵌播放器所需的最小 LGPL ffmpeg（003）。产物在 .sdk/ffmpeg。
## 首次构建约 3–5 分钟；之后只要 .sdk/ffmpeg/.complete 在就跳过。
ffmpeg-sdk:
	@test -f .sdk/ffmpeg/.complete || tools/ffmpeg-sdk/build.sh

## Windows 最小 LGPL ffmpeg（004 / M1）：w64devkit 2.12.0 + NASM 2.16.03 + ffmpeg 7.1，
## 固定 URL 与 sha256，产物 .sdk/ffmpeg-win（.complete 存在即跳过）。
## 跑 Windows 的 cgo 测试前把 .sdk\ffmpeg-win\bin 放进 PATH（测试 exe 要加载 5 个 DLL）。
ffmpeg-sdk-windows:
	@test -f .sdk/ffmpeg-win/.complete || powershell -NoProfile -ExecutionPolicy Bypass -File tools/ffmpeg-sdk/build-windows.ps1

## 把 ffmpeg 的 dylib 装进 .app（改 install_name/rpath，见 tools/ffmpeg-sdk/bundle.sh）
desktop-dylibs:
	APP_VERSION=$(VERSION) tools/ffmpeg-sdk/bundle.sh $(DESKTOP)

## 用 sips + iconutil 重做 .icns 并重新自签（Wails 内置的 icns 编码器只写 5 个 @2x 尺寸、
## 且用最近邻算法缩放，小尺寸会糊；iconutil 会写全 10 个尺寸并做高质量缩放）
desktop-icon:
	@command -v iconutil >/dev/null 2>&1 || { echo "缺少 iconutil（Xcode Command Line Tools）"; exit 1; }
	@test -f desktop/build/appicon.png || { echo "缺少 desktop/build/appicon.png（见 make desktop-icon-svg）"; exit 1; }
	@rm -rf $(ICONSET) && mkdir -p $(ICONSET)
	@for s in 16 32 64 128 256 512 1024; do \
	  sips -z $$s $$s desktop/build/appicon.png --out $(ICONSET)/r$$s.png >/dev/null; done
	@cp $(ICONSET)/r16.png   $(ICONSET)/icon_16x16.png
	@cp $(ICONSET)/r32.png   $(ICONSET)/icon_16x16@2x.png
	@cp $(ICONSET)/r32.png   $(ICONSET)/icon_32x32.png
	@cp $(ICONSET)/r64.png   $(ICONSET)/icon_32x32@2x.png
	@cp $(ICONSET)/r128.png  $(ICONSET)/icon_128x128.png
	@cp $(ICONSET)/r256.png  $(ICONSET)/icon_128x128@2x.png
	@cp $(ICONSET)/r256.png  $(ICONSET)/icon_256x256.png
	@cp $(ICONSET)/r512.png  $(ICONSET)/icon_256x256@2x.png
	@cp $(ICONSET)/r512.png  $(ICONSET)/icon_512x512.png
	@cp $(ICONSET)/r1024.png $(ICONSET)/icon_512x512@2x.png
	iconutil -c icns $(ICONSET) -o $(DESKTOP)/Contents/Resources/iconfile.icns
	codesign --force --deep --sign - $(DESKTOP)

## 由 SVG 源渲染出 1024×1024 的 appicon.png（仅在改图标时需要；用无头 Chrome，不引入 Node 依赖）
desktop-icon-svg:
	@test -f desktop/build/appicon.svg || { echo "缺少 desktop/build/appicon.svg"; exit 1; }
	@command -v "$(CHROME)" >/dev/null 2>&1 || { echo "缺少 Chrome：$(CHROME)"; exit 1; }
	rm -f desktop/build/appicon.png
	"$(CHROME)" --headless=new --disable-gpu --hide-scrollbars --force-device-scale-factor=1 \
	  --window-size=1024,1024 --screenshot=desktop/build/appicon.png "file://$(PWD)/desktop/build/appicon.svg"
	@sips -g pixelWidth -g pixelHeight -g hasAlpha desktop/build/appicon.png | tail -3

## 仅跑外壳的单元测试（不需要 wails CLI）
desktop-test:
	go test ./desktop/... ./internal/desktopcfg/...

## 构建 Windows 桌面外壳（WebView2）。Windows 后端纯 Go，无需 cgo/gcc；
## 非 darwin 平台不注入 NativePlayer，播放自动走引擎的 127.0.0.1 + <video>。
desktop-windows:
	@command -v $(WAILS) >/dev/null 2>&1 || { \
	  echo "缺少 wails CLI。安装：go install github.com/wailsapp/wails/v2/cmd/wails@v2.16.0"; exit 1; }
	cd desktop && $(WAILS) build -s -platform windows/amd64 -ldflags "$(LDFLAGS) -w -s"

## 打包后的启动自检：只验证 dyld 能从包内 @rpath 加载 5 个 ffmpeg 库（不开窗口）。
## 这是「包能跑」唯一能自动化的那一层；画面内容靠人眼验收。
desktop-selftest:
	@SAFEMEDIA_SELFTEST=1 $(DESKTOP)/Contents/MacOS/safemedia

## 本地直接运行已构建的 .app（调试用）
desktop-run: desktop
	./$(DESKTOP)/Contents/MacOS/safemedia $(ARGS)

## 一条命令产出可分发产物：CLI + 桌面 .app，打成 zip
##   默认版本取自 internal/version/version.go；发布时用 make dist VERSION=1.0.0
dist: desktop
	@$(MAKE) --no-print-directory desktop-selftest
	@# .app 的版本号必须与 VERSION 一致（wails.json 只是兜底，见 bundle.sh ③b）
	@v=$$(/usr/libexec/PlistBuddy -c "Print :CFBundleShortVersionString" $(DESKTOP)/Contents/Info.plist); \
	 [ "$$v" = "$(VERSION)" ] || { echo "✗ .app 版本号 $$v ≠ $(VERSION)"; exit 1; }
	rm -rf $(DIST)/$(PKGNAME)
	mkdir -p $(DIST)/$(PKGNAME)
	go build -trimpath -ldflags "$(LDFLAGS) -w -s" -o $(DIST)/$(PKGNAME)/safemedia ./cmd/safemedia
	cp -R $(DESKTOP) $(DIST)/$(PKGNAME)/safemedia.app
	@# LGPL 合规：随包提供许可证全文与「源码从哪来」。ffmpeg 是动态链接，
	@# 用户可自行替换包内 dylib（见 许可/ffmpeg-源码获取.txt）。
	mkdir -p $(DIST)/$(PKGNAME)/许可
	cp .sdk/ffmpeg/许可/*.txt $(DIST)/$(PKGNAME)/许可/
	printf '%s\n' \
	  'go-safemedia $(VERSION) — $(ARCH)' \
	  '' \
	  '包含：' \
	  '  safemedia.app   桌面外壳（双击运行；打开后在索引页点「选择密档库」即可换扫描目录，选择会被记住）' \
	  '                  （默认库 ~/.safemedia/library，可用 ~/.safemedia/desktop.json 的 library 预设）' \
	  '  safemedia       命令行（封存/建账户/播放）' \
	  '  许可/           内嵌 ffmpeg 的 LGPL 许可证与源码获取方式（本程序动态链接它）' \
	  '' \
	  '首次使用：' \
	  '  1) 双击 safemedia.app，点「账户管理 → 创建账户」（当场显示助记词，请离线抄写）' \
	  '     —— 也可以终端执行：./safemedia account create' \
	  '  2) 封存视频：点索引页工具栏「封存」→「选择视频文件…／选择文件夹…」（或把视频拖进窗口）' \
	  '     —— 也可以终端执行：./safemedia seal ~/Movies/a.mp4 -o ~/.safemedia/library/a.svid' \
	  '  3) 回到登录页，选对账户并输入口令，解锁后点选播放' \
	  '     （多个账户放在 ~/.safemedia/accounts/ 下会被自动列出；换扫描目录用索引页的「选择密档库」）' \
	  '' \
	  '若双击提示「无法打开，因为它来自身份不明的开发者」：' \
	  '  这是未签名分发的正常现象（本版本不做签名公证）。在终端执行一次：' \
	  '    xattr -dr com.apple.quarantine /Applications/safemedia.app' \
	  '' \
	  '明文只在内存中交给解码器与显示层，不落盘；命令行播放走本机 127.0.0.1 环回。' \
	  > $(DIST)/$(PKGNAME)/说明.txt
	@# 体积门禁：1.0.0 的预算是 60MB（内嵌解码器约 +18MB），超了就说明有人把
	@# 不该带的东西塞进来了（滤镜/网络/程序/静态库），直接失败而不是悄悄发出去。
	@size=$$(du -sm $(DESKTOP) | cut -f1); \
	  echo "▶ .app 体积：$${size}MB"; \
	  if [ "$$size" -gt 60 ]; then echo "✗ .app 超过 60MB 预算（$${size}MB）" >&2; exit 1; fi
	cd $(DIST) && ditto -c -k --norsrc --keepParent $(PKGNAME) $(PKGNAME).zip
	@# ditto 不置「文件名是 UTF-8」的标志位，GNU unzip 会把中文名解成乱码；补上 bit 11。
	go run ./tools/ziputf8 $(DIST)/$(PKGNAME).zip
	@echo "▶ 产物：$(DIST)/$(PKGNAME).zip"
	@shasum -a 256 $(DIST)/$(PKGNAME).zip
	@du -h $(DIST)/$(PKGNAME).zip

## Windows 桌面包（Wails GUI + 命令行；纯 Go、无 cgo，可在 macOS/Linux 交叉编译）
##   make dist-windows VERSION=1.0.0
##   -> dist/safemedia_1.0.0_windows_amd64.zip
##      （safemedia.exe + safemedia-cli.exe + 说明.txt + LICENSE）
dist-windows:
	rm -rf $(DIST)/$(WINPKGNAME)
	mkdir -p $(DIST)/$(WINPKGNAME)
	@$(MAKE) --no-print-directory desktop-windows
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
	  -ldflags "$(LDFLAGS) -w -s" -o $(DIST)/$(WINPKGNAME)/safemedia-cli.exe ./cmd/safemedia
	cp $(WINDESKTOP) $(DIST)/$(WINPKGNAME)/safemedia.exe
	cp LICENSE $(DIST)/$(WINPKGNAME)/LICENSE
	printf '%s\n' \
	  'go-safemedia $(VERSION) — windows-amd64（桌面版 + 命令行）' \
	  '' \
	  '包含：' \
	  '  safemedia.exe       桌面版（双击打开窗口；需要 Microsoft Edge WebView2 运行时，Windows 11 自带）' \
	  '  safemedia-cli.exe   命令行（封存/建账户/播放）' \
	  '  LICENSE             本源代码的许可证' \
	  '' \
	  '首次使用（桌面版）：' \
	  '  1) 双击 safemedia.exe，点「账户管理 → 创建账户」（当场显示助记词，请离线抄写）' \
	  '  2) 点索引页工具栏「封存」→「选择视频文件…／选择文件夹…」，或把视频文件拖进窗口' \
	  '  3) 回到登录页，选对账户并输入口令，解锁后点选播放' \
	  '' \
	  'Windows 桌面版播放能力：' \
	  '  - mp4 / mov / webm：窗口内直接播放（WebView2 是 Chromium 内核）' \
	  '  - mkv / avi / flv：Windows 桌面版暂不支持（原生解码器尚未移植）' \
	  '  - 这些格式可用命令行配合 mpv：safemedia-cli.exe play <密档> --player mpv' \
	  '' \
	  '命令行快速上手（在 PowerShell 或 cmd 里执行）：' \
	  '  1) safemedia-cli.exe account create' \
	  '     生成 12 词助记词并要求抄写复述；账户文件默认在 %USERPROFILE%\.safemedia\keystore.json' \
	  '  2) safemedia-cli.exe seal D:\Videos\a.mp4 -o D:\Vaults\a.mp4.svid' \
	  '     也可以给目录：safemedia-cli.exe seal D:\Videos -o D:\Vaults（递归，保留子目录）' \
	  '  3) safemedia-cli.exe play D:\Vaults\a.mp4.svid' \
	  '     起 127.0.0.1 环回服务并用系统默认浏览器播放；装了 mpv 可加 --player mpv' \
	  '     目录也行：safemedia-cli.exe play D:\Vaults' \
	  '' \
	  '注意：' \
	  '  - Windows 下请写完整路径或相对路径；cmd/PowerShell 不会把 ~ 展开后传给程序。' \
	  '  - 明文只在内存与本机 127.0.0.1 环回里，不落盘；完全离线、无 DRM。' \
	  '  - 桌面版的库根可在界面里「选择密档库」更换，选择会记住。' \
	  > $(DIST)/$(WINPKGNAME)/说明.txt
	rm -f $(DIST)/$(WINPKGNAME).zip
	go run ./tools/zipdist $(DIST)/$(WINPKGNAME) $(DIST)/$(WINPKGNAME).zip
	@# Go 的 archive/zip 会对非 ASCII 名自动置 bit 11；再用既有补位工具核对一遍。
	go run ./tools/ziputf8 $(DIST)/$(WINPKGNAME).zip
	@echo "▶ 产物：$(DIST)/$(WINPKGNAME).zip"
	@shasum -a 256 $(DIST)/$(WINPKGNAME).zip

## 发布到 GitHub Release（需 gh 已登录；自动创建/复用 $(TAG) 标签）
## 发行说明：默认由 gh 生成；要手写就传 NOTES=docs/releases/v$(VERSION).md
## 注意：gh 在标签不存在时把它指向**远端默认分支的 HEAD**，所以发版前先 git push origin main，
##       否则标签与资产对不上代码（发完用 `gh release view $(TAG) --json tagName` 与
##       `git rev-parse HEAD` 对一下）。
release: dist
	@command -v gh >/dev/null 2>&1 || { echo "缺少 gh CLI"; exit 1; }
	gh release view $(TAG) >/dev/null 2>&1 \
	  && gh release upload $(TAG) $(DIST)/$(PKGNAME).zip --clobber \
	  || gh release create $(TAG) $(DIST)/$(PKGNAME).zip \
	       --title "go-safemedia $(TAG)" \
	       $(if $(NOTES),--notes-file $(NOTES),--generate-notes)
	@echo "▶ 已发布 $(TAG)"

clean:
	rm -rf bin $(DIST) desktop/build/bin desktop/build/darwin desktop/build/icon.iconset desktop/frontend/wailsjs
