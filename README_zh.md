<p align="center">
  <img src="internal/native/icon.png" width="84" height="84" alt="Ottr 图标">
</p>

<h1 align="center">Ottr</h1>

<p align="center">
  本地优先的原生录屏与录音桌面应用：实时双语字幕、离线语音转录、AI 结构化纪要与可检索媒体库。
</p>

<p align="center">
  <a href="https://github.com/QinYangWang/ottr/releases/latest"><img alt="最新版本" src="https://img.shields.io/github/v/release/QinYangWang/ottr?include_prereleases&amp;label=release&amp;color=0a84ff&amp;labelColor=161b26"></a>
  <img alt="支持 macOS 与 Windows" src="https://img.shields.io/badge/platform-macOS_%7C_Windows-f4f6fa?labelColor=161b26">
  <img alt="Go 1.27" src="https://img.shields.io/badge/Go-1.27-f4f6fa?logo=go&amp;logoColor=white&amp;labelColor=161b26">
  <a href="https://github.com/egoist/mygo"><img alt="MyGo 1.0.0-beta.13" src="https://img.shields.io/badge/MyGo-1.0.0--beta.13-f4f6fa?labelColor=161b26"></a>
  <a href="https://awesomemygo.dev/apps/ottr"><img alt="已收录于 Awesome MyGo" src="https://awesomemygo.dev/badge.svg"></a>
</p>

<p align="center">
  <a href="https://qinyangwang.github.io/ottr/">官网</a> ·
  <a href="#下载安装">下载安装</a> ·
  <a href="README.md">English</a> ·
  <a href="CHANGELOG.md">更新日志</a>
</p>

<p align="center">
  基于 <a href="https://github.com/egoist/mygo">MyGo</a> 构建 ·
  语音识别支持 <a href="https://github.com/QwenAudio/SenseVoice">SenseVoice</a>、<a href="https://github.com/FunAudioLLM/FunASR">FunASR Nano</a> 与 <a href="https://github.com/QwenLM/Qwen3-ASR">Qwen3-ASR</a> ·
  翻译支持 <a href="https://github.com/bilibili/Index-Translate">Index-Translate</a> 与各类 OpenAI 兼容模型
</p>

<p align="center">
  <img src="docs/assets/playback.gif" alt="Ottr 回放详情页、波形时间轴与双语转录">
</p>

开跨国会议、看外语分享，还是快速记录一段语音备忘？**Ottr** 使用系统级硬件加速录制屏幕或纯音频，在本地完成快速语音转录与实时双语翻译，并将每次记录沉淀为可全文检索的笔记与 AI 纪要——**无 Electron、无 WebView、无 FFmpeg 子进程**。

- **硬件加速录屏与会议捕获**：Windows 端采用 WGC + Direct3D 11 零拷贝 H.264 Media Foundation 编码；macOS 端采用 ScreenCaptureKit + VideoToolbox 硬件编码。支持动态刷新新打开的会议窗口（Teams、Zoom、Slack、飞书/Lark、企业微信、钉钉），并可将录制字幕一键弹出为置顶、不被录制的独立悬浮窗。
- **纯录音转录工作区（Voice Note）**：无需录屏，打开即录纯 WAV 音频。左侧实时流式转录与波形控制，右侧实时总结与带时间戳重点速记，停止后自动归档至媒体库。
- **极速本地语音识别**：[CrispASR](https://github.com/CrispStrobe/CrispASR) 使用 GGUF 语音模型实现离线转录和实时字幕。FireRed 语音活动检测（VAD）可跳过离线音频中的静音片段，并在实时讲话停顿时确定字幕分段。转录任务或实时字幕会话结束后，子进程退出并释放内存。
- **实时双语字幕浮窗**：桌面悬浮字幕支持自定义字号、配色与防误触锁定；默认接入免费 `Index-Translate` 翻译，也支持通过 `llama-server` 运行本地 Qwen3.5 / Qwen3 大模型（可选本地 OCR 上下文与 AI 纠错；本地 AI 模型也可生成摘要），或任意 OpenAI 兼容接口（OpenAI、Gemini、DeepSeek、OpenRouter、Kimi、智谱 GLM、通义千问、xAI、Mistral、Groq、Ollama 等）。
- **AI 结构化纪要与全文检索库**：一键生成概览、核心要点、行动项与时间轴章节；SQLite 全文搜索覆盖标题、转录、说话人与纪要，支持导出 SRT、纯文本与 Markdown。
- **双语原生界面与自动更新**：原生浅色/深色主题与中英双语界面，内置基于 MyGo Updater 的签名自动更新窗口。

## 页面演示

<table>
  <tr>
    <td><img src="docs/assets/recording.gif" alt="屏幕录制与实时双语字幕"></td>
    <td><img src="docs/assets/audio-notes.gif" alt="纯录音转录与实时总结"></td>
  </tr>
  <tr>
    <td align="center"><sub><b>屏幕录制</b></sub></td>
    <td align="center"><sub><b>录音笔记</b></sub></td>
  </tr>
  <tr>
    <td><img src="docs/assets/live-subtitles.gif" alt="实时双语字幕"></td>
    <td><img src="docs/assets/library.gif" alt="可检索媒体库"></td>
  </tr>
  <tr>
    <td align="center"><sub><b>实时字幕</b></sub></td>
    <td align="center"><sub><b>媒体库</b></sub></td>
  </tr>
  <tr>
    <td colspan="2" align="center"><img src="docs/assets/onboarding.gif" alt="首次启动引导"></td>
  </tr>
  <tr>
    <td colspan="2" align="center"><sub><b>首次启动引导</b></sub></td>
  </tr>
</table>

## 下载安装

Ottr 支持 **macOS** 与 **Windows**，并内置自动更新。Windows 可从 GitHub Releases 或 Microsoft Store 安装。

| 平台 | 系统要求 | 安装包 |
| --- | --- | --- |
| **macOS** | macOS 13.0 及以上（Apple Silicon 或 Intel） | `.dmg` / `.tar.gz` |
| **Windows** | Windows 10/11（x64） | NSIS `.exe` 安装程序或 [Microsoft Store](https://apps.microsoft.com/detail/9n48jqp3pssc) |

前往 [GitHub Releases](https://github.com/QinYangWang/ottr/releases/latest) 或 Microsoft Store 下载安装：

- **macOS**：Apple Silicon 请选择 `-arm64.dmg`，Intel 请选择 `-amd64.dmg`（如有提供）。打开磁盘镜像并将 **Ottr** 拖入 Applications。若尚未配置 Apple 公证签名，首次打开请在「系统设置 › 隐私与安全性」点击 **仍要打开**。在 Intel Mac 上，内置语音识别运行时需要 AVX2，可选的本地翻译运行时需要 macOS 13.3 或更高版本。
- **Windows**：运行 `.exe` 安装程序。若 SmartScreen 弹出提示，点击 **更多信息 › 仍要运行**。
- **Windows（Microsoft Store）**：打开 [Microsoft Store 上的 Ottr Studio](https://apps.microsoft.com/detail/9n48jqp3pssc) 并点击 **获取**。商店安装版本会通过 Microsoft Store 自动更新。

## 隐私说明

- **默认本地优先**：录屏、录音、转录文本与 SQLite 数据库全部保存在你的本机设备。本地翻译与摘要通过 `llama-server` 运行 Qwen3.5 / Qwen3；本地 OCR（macOS Vision / Windows OCR）只在本机读取屏幕文字，从不上传截图。
- **离线或云端由你决定**：使用本地语音识别、本地 Qwen 翻译与 OCR 时，音频与识别文字不会离开电脑；开启 OCR 前会显示隐私警告；只有配置云端 AI 服务商时，转录文本（以及开启 OCR 上下文后的屏幕识别文字）才会发送至你指定的服务商。
- **零遥测统计**：不包含任何埋点或第三方分析 SDK。

## 本地语音识别基准

在仓库根目录运行 `go run ./cmd/asrbench prepare --sets zh,ja --count 5` 准备中文、日语和 Cohere Nano Q8，再运行 `go run ./cmd/asrbench run --profile smoke`。首次下载约 1.5 GB 加上运行时。报告保存在本机，包含识别原文。详见[参数对比、离线评分和长时间回放](docs/asrbench.md)。

## 本地开发与构建

需要 Go（`go.mod` 指定 Go 1.27.3）及 C 编译器（用于 cgo 构建）：

```bash
# 1. 下载对应平台的固定版本 CrispASR 子程序和 FireRed VAD 模型
go run ./cmd/setup -platform windows/amd64   # 或 darwin/arm64（Apple Silicon）、darwin/amd64（Intel）

# 2. 直接运行
CGO_ENABLED=1 go run ./cmd/studio

# 3. 校验（vet、单测、架构约束与跨平台编译）
go vet ./... && CGO_ENABLED=1 go test ./...
bash scripts/verify.sh

# 4. 生成确定性浅色模式预览截图
OTTR_PREVIEW_LIGHT=1 OTTR_PREVIEW=./previews go test ./internal/native -run TestPreview

# 5. 在隔离 HOME 中通过 mygo-automation 驱动真实 macOS 应用
scripts/e2e-macos.sh --keep   # 需要窗口服务器与“屏幕录制”权限

# 6. 从固定合成样例重新生成 docs/assets 的截图、GIF、头图和演示视频
bash scripts/docs-assets.sh   # 需要 ffmpeg（libx264）与 cwebp
```

验收证据等级、逐帧动效检查与 PR 验收约定见 [docs/verification.md](docs/verification.md)。

`cmd/setup` 从 CrispASR 的固定版本 GitHub Release 下载 `crispasr`（Windows 上为 `crispasr.exe`），从 Hugging Face 下载 `firered-vad.gguf`，并放入 `resources/<os>-<arch>/bin`。此步骤不会安装语音识别模型；请在 Ottr 的 **设置 → 语音转文字** 中下载并选择 GGUF 语音模型。
