# 构建与测试

以下步骤从仓库根目录运行。当前发布脚本以 Apple 芯片 Mac 为构建机，使用 Go 1.27.4 或兼容的更新版本、Xcode Command Line Tools、Python 3 和 Bash。建议在不含空格的路径下构建第三方媒体工具。

## 本地开发

LectureWave 使用 [MyGo v0.10.0](https://github.com/egoist/mygo/tree/v0.10.0) 的 Web 前端模式。[main.go](../main.go) 通过 `go:embed` 嵌入 [frontend](../frontend) 目录，用 `mygo.SetFrontend` 加载页面，并通过 `mygo.Bind` 向 JavaScript 暴露 Go 方法。界面由系统 WebView 渲染，无需单独启动前端服务器。

本地运行前，请确保能从 PATH 调用 FFmpeg 和 FFprobe。

```bash
git clone https://github.com/XinkaiHuang01/LectureWave.git
cd LectureWave
go mod download
go mod verify
go test -count=1 .
go vet .
go run .
```

默认测试用合成音频和模拟的云端响应验证转写、纠错、取消及导出流程，不需要真实密钥。不要在常规测试中启用 `LECTURE_WAVE_LIVE_QA`，它会使用旧工作区的密钥提交真实请求并可能计费。

修改任务队列、纠错或热词交互后，可在 macOS 上追加以下离线检查。JavaScript 测试通过系统 JavaScriptCore 模拟延迟返回的桌面调用，覆盖批量导入等待、重复点击、手填优先及失败重试。

```bash
go test -race -shuffle=on -count=3 .
osascript -l JavaScript qa/hotwords.js
```

开发时可用 `LECTURE_WAVE_DESKTOP_DATA` 指向单独的数据目录。该变量只隔离工作区文件，系统钥匙串仍然共用。

## 制作 macOS 通用版

```bash
python3 -m venv build/dmg-env
build/dmg-env/bin/pip install dmgbuild==1.6.5 Pillow==11.3.0
bash scripts/mac.sh
bash scripts/verify-mac.sh
```

首次构建会下载并核对 FFmpeg 和 LAME 源码包的 SHA-256，分别为 arm64 和 x86_64 编译，再用 lipo 合并。脚本会复用 `build/deps` 中已编译的工具。修改媒体编译参数后，先分别运行 `bash scripts/media.sh arm64` 和 `bash scripts/media.sh x86_64`。

应用位于 `build/universal/LectureWave.app`，DMG 位于 `release/`。

验证脚本需要系统 PATH 中有完整版 FFmpeg 和 FFprobe，用于生成并检查测试样本。脚本只读挂载 DMG，验证签名和安装快捷方式，再将媒体工具复制到临时目录测试。默认只测当前架构。在装有 Rosetta 的 Apple 芯片 Mac 上，可运行以下命令额外验证 Intel 架构。

```bash
TEST_ARCHS='arm64 x86_64' bash scripts/verify-mac.sh
```

## 制作单架构安装包

通用版制作完成后，执行以下命令。脚本只读挂载通用版，从主程序、FFmpeg 和 FFprobe 中分别提取指定架构，重新签名并生成两个独立 DMG。原通用版保持不变。

```bash
bash scripts/split-mac.sh
bash scripts/verify-mac.sh arm64
bash scripts/verify-mac.sh x86_64
```

验证时需要能运行对应架构的程序。Apple 芯片 Mac 测试 Intel 包需要 Rosetta。

## 更新图标

矢量源文件为 [icon.svg](../resources/icon.svg)。生成好的图标已提交，只有修改图标时才需要 Node.js 和 npm。

```bash
npm install --prefix build/icon-tools @resvg/resvg-js@2.6.2
node scripts/icons.cjs
```

## 服务与依赖

语音识别使用百炼 `fun-asr`，自动填写和文稿纠错默认使用 `qwen-flash`。本地任务与文稿存储在 SQLite 中。发行包内的 `Contents/Resources/Licenses` 包含第三方声明、FFmpeg 和 LAME 的源码、许可及构建脚本。

## 代码导航

| 文件 | 职责 |
| --- | --- |
| `main.go`、`frontend/` | 桌面窗口、前后端通信、选取文件和导出 |
| `jobs.go`、`cloud.go` | 任务队列、本地音轨提取、百炼接口 |
| `transcript.go` | 纠错、分段、时间戳与输出格式 |
| `store.go`、`platform_*.go` | SQLite、系统凭据与平台相关功能 |
