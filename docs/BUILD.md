# 构建与测试

LectureWave 的窗口使用 [MyGo v0.10.0](https://github.com/egoist/mygo/tree/v0.10.0) 的 `WindowOptions.Content` 和 `ui.View`。界面、菜单、文件拖放和阅读器均用 Go 实现。渲染和交互无需浏览器、前端服务器、Node.js 或网页资源。静态插画通过 `go:embed` 嵌入，控件和时间轴由 MyGo 绘制。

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
LECTUREWAVE_SNAPSHOTS=build/views go test -count=1 -run TestNativeSnapshots .
LECTUREWAVE_ONE_SIZE=1 LECTUREWAVE_RETINA=1 LECTUREWAVE_SNAPSHOTS=build/retina go test -count=1 -run TestNativeSnapshots .
```

截图测试用合成任务生成日间、夜间、导入队列、文稿库、阅读、纠错对照、恢复历史版本、核查重复提交和混合导出等状态。MyGo 在每种逻辑尺寸下重新布局。默认覆盖 1440 × 900、834 × 1194、390 × 844 三种验收尺寸，以及 320 × 520、760 × 560、950 × 690、1180 × 810 和 1480 × 930。`LECTUREWAVE_ONE_SIZE=1` 只生成 1180 × 810，`LECTUREWAVE_RETINA=1` 使用两倍分辨率。

### 浏览器验收

按[界面设计与交付规则](../AGENTS.md)分别检查桌面、平板和手机尺寸。以下工具只用于验收，需本机已安装 Google Chrome。将原生截图和浏览器截屏放入各自独立的目录。

```bash
python3 -m venv build/review-env
build/review-env/bin/pip install playwright==1.60.0 Pillow==11.3.0
build/review-env/bin/python scripts/inspect-screens.py --headed build/views build/inspection
```

脚本会启动独立的 Chrome 窗口，在离线环境逐张打开 PNG，按原图的像素尺寸截屏，核对显示位置、尺寸和 RGB 像素。去掉 `--headed` 参数可使用无头模式。随后须逐张查看 `build/inspection` 中三种尺寸的截图，检查层级、留白、遮挡、文字可读性及其余设计要求。发现问题后修改实现，重新生成、打开并复查截图。用交互测试或实际窗口验证滚动、焦点和操作可达性。

报告中应区分 MyGo 测试渲染、原生窗口截图与真机测试。使用真实课程时，仅在本地受限目录保留原图及检查结果。项目文档只使用空状态或注明来源的演示数据。

### 本地播放与云端测试

如需验证系统音频输出，可选用本机一段至少三分钟的录音或视频。此测试将当前进程的播放音量设为零，按时间戳起播并检查变速、拖动、暂停与退出，不联网。

```bash
LECTUREWAVE_PLAYBACK_QA="/absolute/path/to/lecture.mp4" go test -count=1 -run TestMutedLocalPlayback .
```

`TestLiveSyntheticAudio` 是独立的云端集成测试。仅在主动设置 `LECTURE_WAVE_LIVE_QA=1` 和旧版数据库路径 `LECTURE_WAVE_DESKTOP_LEGACY` 后运行。它会使用该工作区的密钥提交合成音频，可能产生费用。

## 制作 macOS 通用版

```bash
python3 -m venv build/dmg-env
build/dmg-env/bin/pip install dmgbuild==1.6.5 Pillow==11.3.0
bash scripts/mac.sh
bash scripts/verify-mac.sh
```

构建脚本会下载并核对 FFmpeg 与 LAME 源码包的 SHA-256，编译 arm64 和 x86_64，并通过 lipo 合并。应用位于 `build/universal/LectureWave.app`，本地签名的 DMG 位于 `release/`。脚本仅做本地临时签名。Developer ID 签名和 Apple 公证需要另外配置。

验证脚本只读挂载 DMG，检查签名、架构、最低系统版本、安装快捷方式及背景图。它用 PATH 中的完整版 FFmpeg 生成 21 种格式的测试样本，再用包内工具分别检查时长、转写用的单声道 MP3 以及本地回听用的 24 kHz PCM。默认只运行本机架构。具备 Rosetta 时可在 Apple 芯片 Mac 上一并测试 Intel 版本。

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

主程序、媒体工具和许可文件位于 `build/windows/`，NSIS 安装程序位于 `release/`。交叉编译后还需在 Windows 上验证安装、系统凭据、文件选择和音频输出。

## 资源和源码

修改 [icon.svg](../resources/icon.svg) 后，在 macOS 上运行 `go run scripts/icons.go` 即可通过 MyGo 和 `iconutil` 更新 PNG 和 ICNS。两幅插画的来源和生成提示词见 [ART.md](ART.md)。

| 文件 | 职责 |
| --- | --- |
| `main.go`、`ui_studio.go`、`ui_menu.go` | 原生窗口、应用生命周期、菜单、快捷键和异步结果分发 |
| `ui_style.go`、`ui_workspace.go`、`ui_import.go`、`ui_terms.go` | 主题、素材、导入、热词与提交队列 |
| `ui_library.go`、`ui_preview.go`、`ui_preferences.go`、`ui_export.go` | 文稿库、选中文稿的本地预览、连接设置及导出交互 |
| `ui_reading.go`、`ui_review.go`、`ui_marks.go`、`ui_timeline.go` | 虚拟列表、搜索、纠错对照、复核标记与时间轴 |
| `playback.go`、`ui_playback.go` | FFmpeg 管道、MyGo 音频播放、变速和定位 |
| `desktop.go`、`editing.go` | 系统文件选择、导出和文稿版本 |
| `jobs.go`、`source.go`、`cloud.go` | 任务队列、重复提交检查、媒体提取和百炼接口 |
| `transcript.go`、`review.go`、`subtitles.go` | 分段与纠错、纯文本兼容、字幕时间检查 |
| `store.go`、`platform_*.go` | SQLite、系统凭据、文件锁和平台工具 |

发行包中的 `Licenses` 目录包含第三方声明、FFmpeg 和 LAME 的源码、许可及构建脚本。
