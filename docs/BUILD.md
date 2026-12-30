# 构建与测试

LectureWave 的窗口使用 [MyGo v0.10.0](https://github.com/egoist/mygo/tree/v0.10.0) 的 `WindowOptions.Content` 和 `ui.View`。界面、菜单、文件拖放和阅读器均用 Go 实现。渲染和交互无需浏览器、前端服务器、Node.js 或网页资源。独立编译和 Windows 版通过 `go:embed` 嵌入插画。macOS 打包时使用 `lecturewave_bundle` 构建标签，两种架构从应用的 `Contents/Resources` 读取同一套原图。

## 本地开发

以下命令从项目根目录执行。发布脚本以 Apple 芯片 Mac 为构建机，需 Go 1.27.4 或兼容的更新版本、Xcode Command Line Tools、Python 3 和 Bash。第三方媒体工具建议在不含空格的路径下编译。

在 Mac 上开发和测试，请确保 PATH 中的完整版 FFmpeg 和 FFprobe 可用。安装包自带两者。Windows 下媒体工具位于主程序旁的 `bin` 目录。

```bash
go mod download
go mod verify
go test -count=1 ./...
go vet ./...
go run .
```

默认测试使用临时 SQLite 工作区、合成音频和模拟网络响应。原生交互测试通过 `ui.NewTesterWith` 运行，不建立桌面窗口。`LECTURE_WAVE_DESKTOP_DATA` 可以为手动运行指定独立的工作区目录，系统凭据库仍由同一应用共享。启动应用前确认没有另一份实例使用同一工作区。

### 验证界面和播放

```bash
go test -race -count=1 ./...
LECTUREWAVE_SNAPSHOTS="$PWD/build/views" go test -count=1 -run TestNativeSnapshots ./internal/app
LECTUREWAVE_CONNECTION_SNAPSHOTS="$PWD/build/connections" go test -count=1 -run '^TestConnectionSnapshots$' ./internal/app
LECTUREWAVE_ONE_SIZE=1 LECTUREWAVE_RETINA=1 LECTUREWAVE_SNAPSHOTS="$PWD/build/retina" go test -count=1 -run TestNativeSnapshots ./internal/app
```

Go 会在包目录内执行测试，因此输出路径使用项目根目录下的绝对路径。截图测试用合成任务生成日间、夜间、导入队列、文稿库、阅读、纠错对照、恢复历史版本、核查重复提交和混合导出等状态。MyGo 在每种逻辑尺寸下重新布局。默认覆盖 1440 × 900、834 × 1194、390 × 844 三种验收尺寸，以及 320 × 520、760 × 560、950 × 690、1180 × 810 和 1480 × 930。`LECTUREWAVE_ONE_SIZE=1` 只生成 1180 × 810，`LECTUREWAVE_RETINA=1` 使用两倍分辨率。

### 浏览器验收

按[界面设计与交付规则](../AGENTS.md)分别检查桌面、平板和手机尺寸。以下工具只用于验收，需本机已安装 Google Chrome。将原生截图和浏览器截屏放入各自独立的目录。

```bash
python3 -m venv build/review-env
build/review-env/bin/pip install playwright==1.60.0 Pillow==11.3.0
build/review-env/bin/python scripts/inspect-screens.py --headed build/views build/inspection
build/review-env/bin/python scripts/inspect-screens.py --headed build/connections build/connections-inspection
```

脚本会启动独立的 Chrome 窗口，在离线环境逐张打开 PNG，按原图的像素尺寸截屏，核对显示位置、尺寸和 RGB 像素。去掉 `--headed` 参数可使用无头模式。随后须逐张查看 `build/inspection` 中三种尺寸的截图，检查层级、留白、遮挡、文字可读性及其余设计要求。发现问题后修改实现，重新生成、打开并复查截图。用交互测试或实际窗口验证滚动、焦点和操作可达性。

报告中应区分 MyGo 测试渲染、原生窗口截图与真机测试。使用真实课程时，仅在本地受限目录保留原图及检查结果。项目文档只使用空状态或注明来源的演示数据。

### 本地播放与云端测试

如需验证系统音频输出，可选用本机一段至少三分钟的录音或视频。此测试将当前进程的播放音量设为零，按时间戳起播并检查变速、拖动、暂停与退出，不联网。

```bash
LECTUREWAVE_PLAYBACK_QA="/absolute/path/to/lecture.mp4" go test -count=1 -run TestMutedLocalPlayback ./internal/app
```

默认测试通过内存凭据库、模拟 HTTP 响应和本机测试服务器验证[各服务商](PROVIDERS.md)的地址、鉴权和结果解析，覆盖旧配置升级、分段重试、重复计费保护、字幕和纠错。不会访问真实账号。

本机集成测试使用 `internal/app/testdata/synthetic.m4a`，只允许回环地址。先启动支持 Whisper 扩展的转写服务。可另外启动支持模型列表和 JSON 对话输出的大语言模型服务，将下面的地址和模型名换成本机配置。省略最后两个环境变量时仅测试转写和 SRT。

```bash
LECTUREWAVE_LOCAL_ASR_QA=http://127.0.0.1:8080/v1 \
LECTUREWAVE_LOCAL_LLM_QA=http://127.0.0.1:8081/v1 \
LECTUREWAVE_LOCAL_LLM_MODEL=qwen-local \
go test -count=1 -v -run '^TestLocalSpeechServer$' ./internal/app
```

`TestLiveSyntheticAudio` 是独立的百炼集成测试。仅在主动设置 `LECTURE_WAVE_LIVE_QA=1` 和旧版数据库路径 `LECTURE_WAVE_DESKTOP_LEGACY` 后运行。它会使用该工作区的密钥提交合成音频，可能产生费用。

## 制作 macOS 通用版

各平台打包脚本读取 [mygo.json](../mygo.json) 的 `version` 字段。发布新版本时，在这里填写三段数字版本号，同时更新 README 的发布说明、校验清单和四个下载链接。Mac 应用、Windows 程序、安装程序和输出文件名会使用相同的版本号。

```bash
python3 -m venv build/dmg-env
build/dmg-env/bin/pip install dmgbuild==1.6.5 Pillow==11.3.0
bash scripts/mac.sh
bash scripts/verify-mac.sh
```

构建脚本会下载并核对 FFmpeg 与 LAME 源码包的 SHA-256，编译 arm64 和 x86_64，并通过 lipo 合并。应用位于 `build/universal/LectureWave.app`，本地签名的 DMG 位于 `release/`。脚本仅做本地临时签名。Developer ID 签名和 Apple 公证需要另外配置。

macOS 安装包通过 `libsqlite3` 构建标签使用系统 SQLite，关闭动态扩展加载。Windows 和默认的 `go run .` 沿用纯 Go 驱动。以下命令可在 Mac 上测试系统驱动，其中 `TestMacWorkspaceInteroperability` 检查两种驱动能否互读同一份临时工作区。

```bash
go test -count=1 -tags=libsqlite3,sqlite_omit_load_extension ./...
```

打包版把两个媒体工具放在 `Contents/Helpers`，它们共用 `Contents/Frameworks` 里的编解码、封装、过滤和重采样库。工具和库均在应用内签名，不需要用户安装 Homebrew 或 FFmpeg。

验证脚本只读挂载 DMG，检查签名、架构、最低系统版本、安装快捷方式及背景图。它还会核对两幅插画与原图一致、可执行文件中没有重复插画、源码包位于应用外且校验值匹配。验证时请保留 `release/` 中两个配套源码包。脚本用 PATH 中的完整版 FFmpeg 生成 21 种格式的测试样本，再用包内工具分别检查时长、转写用的单声道 MP3 以及本地回听用的 24 kHz PCM。默认只运行本机架构。具备 Rosetta 时可在 Apple 芯片 Mac 上一并测试 Intel 版本。

```bash
TEST_ARCHS='arm64 x86_64' bash scripts/verify-mac.sh
```

如需单架构安装包，先生成通用版，再运行以下脚本。原通用版保持不变。

```bash
bash scripts/split-mac.sh
bash scripts/verify-mac.sh arm64
bash scripts/verify-mac.sh x86_64
```

如果构建机无法执行 Intel 程序，可运行 `bash scripts/verify-mac.sh x86_64 --static-only`，只检查安装包结构、版本、架构和签名。此项检查不覆盖 Intel 实机运行或媒体解码。

## 制作 Windows x64 版

仅交叉编译应用可运行以下命令。`mygo_nowebview` 会移除 Windows 的 WebView2 后端。

```bash
mkdir -p build/windows
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags=mygo_nowebview -trimpath -ldflags='-s -w -H=windowsgui' -o build/windows/LectureWave.exe .
```

要生成完整安装程序，请在上述 macOS 构建环境中准备以下工具。

- 将 LLVM-MinGW 20261215 UCRT 的 macOS 通用版解压到 `build/deps/llvm-mingw-20261215-ucrt-macos-universal`。
- 将 macOS 版 NSIS 3.13 放在 `build/deps/makensis/3.13`，其下应有 `bin/makensis` 和 `share/nsis`。
- 使用上文的 `build/dmg-env` 环境提供 Pillow，用于将应用图标打包成 ICO。

```bash
bash scripts/windows.sh
```

主程序、媒体工具和许可文件位于 `build/windows/`，NSIS 安装程序位于 `release/`。两个媒体工具和共用的 DLL 必须一起保留在 `bin/` 中。交叉编译后还需在 Windows 上验证安装、系统凭据、文件选择和音频输出。

## 发布媒体工具的对应源码

macOS 和 Windows 打包脚本都会验证上游归档的 SHA-256，并将未经修改的 `ffmpeg-8.1.4.tar.xz` 和 `lame-3.100.tar.gz` 放入 `release/`。所有平台共用这两份源码。发布安装包时，请将这两个文件作为独立附件放在**同一个 Release**，纳入校验清单，并在发布说明中标明源码下载位置。离线分发时也要一同提供对应源码。参见 [FFmpeg 许可说明](https://ffmpeg.org/legal.html)。

应用的 `Licenses` 目录只保留 FFmpeg、LAME 的许可和该平台实际使用的 Go 依赖声明。构建脚本依据二进制的模块清单，从 [THIRD_PARTY_NOTICES.txt](../THIRD_PARTY_NOTICES.txt) 选取完整许可。如果新增或升级依赖时缺少对应版本的声明，构建会失败。

校验值和构建脚本随同一版本的项目源码提供。将两个源码附件放入 `release/` 后，可在 Apple 芯片 Mac 上执行以下命令。编译 Windows 版媒体工具还需要前文所列的 LLVM-MinGW。没有本地归档时，可直接运行最后三条命令，脚本会从上游下载并核对归档。

```bash
bash scripts/media-sources.sh --verify-release
mkdir -p build/deps
cp release/ffmpeg-8.1.4.tar.xz build/deps/ffmpeg.tar.xz
cp release/lame-3.100.tar.gz build/deps/lame.tar.gz
bash scripts/media.sh arm64
bash scripts/media.sh x86_64
bash scripts/media.sh windows
```

## 发布前核对

从版本标签检出干净的工作区再构建正式安装包。用 `go version -m` 检查各架构主程序的模块版本和 `vcs.revision` 与标签指向的提交一致，并确认 `vcs.modified=false`。

四个安装包验证通过后，用以下命令为当前版本生成校验清单。若目录里已有历史版本的清单，请先归档，或在独立的构建目录执行。

```bash
version=$(plutil -extract version raw mygo.json)
(
  set -e
  cd release
  shasum -a 256 LectureWave-"$version"-macOS-{arm64,x86_64,Universal}.dmg \
    "LectureWave-$version-Windows-x64-Setup.exe" ffmpeg-8.1.4.tar.xz lame-3.100.tar.gz > SHA256SUMS.txt
  shasum -a 256 -c SHA256SUMS.txt
)
```

GitHub Release 使用与构建源码一致的 `v<版本号>` 标签，附上清单中的六个文件和 `SHA256SUMS.txt`。发布后，从 README 逐项下载并再次核对校验值，检查仓库简介和服务商说明是否与正式版一致。

## 资源和源码

修改 [icon.svg](../resources/icon.svg) 后，在 macOS 上运行 `go run scripts/icons.go` 即可通过 MyGo 和 `iconutil` 更新 PNG 和 ICNS。两幅插画的来源和生成提示词见 [ART.md](ART.md)。

| 位置 | 职责 |
| --- | --- |
| [main.go](../main.go) | 桌面程序入口 |
| [internal/app](../internal/app) | 原生窗口和菜单、任务队列、SQLite 工作区、连接配置、回听及导出。以 `ui_` 开头的文件负责 MyGo 界面和交互 |
| [internal/provider](../internal/provider) | 语音转写和大语言模型服务、鉴权、请求与响应、临时对象存储 |
| [internal/lecture](../internal/lecture) | 课程记录、文稿分段、纠错和术语保护、阅读版本、字幕与文稿格式 |
| [internal/media](../internal/media) | 本地媒体选择与校验、音轨提取、长录音切分与时间戳合并 |
| [internal/platform](../internal/platform) | macOS 和 Windows 的系统凭据、工作区文件锁及媒体工具调用 |
| [resources](../resources) | 图标、插画、原生应用配置和插画加载代码 |
| [scripts](../scripts) | 各平台构建、打包、许可核对与截图验收 |

各包的自动化测试放在同一目录，文件名以 `_test.go` 结尾。跨模块的流程和界面测试位于 `internal/app`，使用 [testdata](../internal/app/testdata) 中的合成录音。正式构建不包含这些测试、录音或截图中的演示文稿。以 `review` 命名的正式代码用于文稿纠错和修改对照。

`build/` 和 `release/` 是本地生成目录，不提交到源码仓库。
