# Ottr 本地语音识别基准

在仓库根目录使用与 Ottr 相同的 Go 环境。这个命令独立运行，不需要打开桌面应用，不读取 Ottr 的设置数据库。首次执行需要下载 Go 依赖，prepare 还会联网获取指定素材、识别器和模型。run 和 report 本身不上传数据。可用 `go build -o asrbench.exe ./cmd/asrbench` 构建 Windows 命令行程序，macOS 使用 `go build -o asrbench ./cmd/asrbench`。

## 第一次运行

以下命令适用于 PowerShell 和 macOS 终端。默认目录为系统用户缓存下的 ottr-asrbench。长期留存时建议每条命令都加同一个 `--root`，例如 Windows 用 `--root D:/ottr-bench`，macOS 用 `--root "$HOME/ottr-bench"`。

~~~sh
go run ./cmd/asrbench prepare --sets zh,ja,en --count 10
go run ./cmd/asrbench run --profile smoke
go run ./cmd/asrbench run --profile accuracy
go run ./cmd/asrbench report
~~~

默认安装仓库锁定的 CrispASR、FireRed VAD 和 Cohere Transcribe 2 Nano Q8。FLEURS 的三个测试音频压缩包合计约 1.26 GB，模型约 504 MB，另需运行时和解压空间。即使只选一条，也必须先下载该语言的整包。小流量试用可先用 `prepare --sets w3c` 下载三组英文 MP4/SRT，视频合计约 44 MB，仍需识别器和模型。切换数据源时，已准备的其他组会保留。

- 已经有模型可以用 `prepare --assets=false` 只取语料，再给 run 指定 `--bin-dir` 和 `--model-dir`。运行时目录要有 crispasr（Windows 为 crispasr.exe）、所需动态库和 firered-vad.gguf。仅使用可信的本地运行时。
- 已有样本用 `prepare --sets none` 只安装运行时和指定模型。不要把素材放到 cache、bin 或自动管理的 fleurs 文件夹内。
- 默认模型别名为 nano。还支持 2b-q4、2b-q8、sensevoice、Ottr 模型目录 ID。run 也接受可识别的 GGUF 文件名。all 表示扫描目录内已经安装的识别模型，不自动下载所有模型。并非所有模型都支持所有语言。
- 报告保存在 `runs/<UTC 时间>/report.html` 和同目录的 results.json。终端会打印路径。报告含原文和识别结果，请按本地录音的敏感级别保存。缓存目录可能被系统清理。

## 在同一台电脑上比较

~~~sh
go run ./cmd/asrbench prepare --sets none --models nano,2b-q4
go run ./cmd/asrbench run --profile accuracy --models all --snr clean,10
go run ./cmd/asrbench run --profile performance --models nano --threads 2,4,6 --steps 800,1200 --limit 1 --filter ja/
go run ./cmd/asrbench run --profile endurance --models nano --minutes 30
~~~

| 模式 | 行为 |
|---|---|
| smoke | 每个分组默认取一条，实时回放一轮。若同时有中文和日语或英文，另测合成切换。 |
| accuracy | 每条走生产离线转录，统计含命令行启动、转换和解析的端到端 RTF。每条启动新进程，短音频的模型加载开销较大。 |
| performance | 每个片段默认在一个进程内连续回放三轮。每个模型、参数、噪声条件单独启动进程。 |
| endurance | 默认取排序后的第一条，重复 30 轮。用 --filter 指定唯一文件名，--minutes 指定最短时长，向上取整到完整轮次。每个参数组合和噪声条件分别计时。 |

实时测试以 20 ms 为单位按墙钟发送 16 kHz 单声道 PCM，每轮结尾追加 3 秒静音。默认自动判语，使用 mixed_speech 预设。可指定 `--language ja --preset balanced` 做单语对照。--threads 和 --steps 只影响实时模式。未指定时沿用生产参数及 OTTR_LIVE_THREADS、OTTR_LIVE_STEP_MS 等环境设置。对比参数时固定电源模式、其他负载和硬件，反向再跑一遍以排除温度影响。测试范围从解码到识别进程，不含设备回调、混音、翻译和界面绘制。

## 自有素材与混语

用 `run --data D:/fixtures` 指定其他目录。每个媒体文件搭配同名 UTF-8 .txt 或 .srt，前者优先。支持 WAV、MP3、MP4、M4A、FLAC，实际解码能力与 Ottr 一致，建议使用 WAV 或 AAC-LC。每个文件最长 10 分钟。去除字幕译文、音效标签、滚动重复和非口述文字。SRT 的时间码只用于解析，不用作延迟真值。

| 相对路径 | 评分 |
|---|---|
| zh/meeting.wav 和 zh/meeting.txt | CER |
| ja/interview.mp4 和 ja/interview.srt | CER |
| en/office.wav 和 en/office.txt | WER |
| zh-en/call.wav 和 zh-en/call.txt | MER，汉字按字、拉丁字母和数字按连续词 |
| zh-ja/switch.wav 和 zh-ja/switch.txt | CER，建议人工复核切换片段 |
| silence/room.wav | 无需标注。统计产生有效定稿文字的片段占比。 |

分组取第一级文件夹名。其他目录和直接放在根目录的文件按 CER 处理。默认将 zh 与 ja、en 组按排序配对，中间插入 400 ms 静音，交替改变首句语言。合成组仅测试句间切换，与自然句内混说分开计分。使用 --synthetic=false 或 --filter 时不生成合成组。--limit 对每个分组分别生效。

可选的 [ASCEND](https://huggingface.co/datasets/CAiRE/ASCEND) 导入器需要 Python 3 和 PyArrow，下载约 106 MB 的测试集，验证 SHA-256，选取同时含汉字和拉丁字母的记录。重复导入前请移走旧的 zh-en/ascend 文件夹。以下命令中的 --root 必须一致。

~~~sh
python -m pip install pyarrow
python cmd/asrbench/ascend.py --root D:/ottr-bench --count 20
go run ./cmd/asrbench prepare --root D:/ottr-bench --sets none
go run ./cmd/asrbench run --root D:/ottr-bench --profile accuracy --filter zh-en/
~~~

--snr clean,15,10,5 添加可复现白噪声对照。搭配 --noise 和一个真实背景音文件路径即可循环混入该文件。信噪比基于整段 RMS，削波前计算。不要将噪声文件放在输入目录内。silence 分组仅在 clean 条件下执行。

## 基线与报告

~~~sh
go run ./cmd/asrbench run --profile accuracy --baseline "D:/baseline/results.json" --max-rise 1
go run ./cmd/asrbench report --input "D:/baseline/results.json"
~~~

每次保留新报告。比较前校验语料指纹、噪声、模式和轮次，再按模型文件名、参数组合、分组、噪声等级和计分单位匹配。请检查 JSON 的 Settings 和模型散列，默认配置在不同版本可能改变。基线组缺失、基线含失败样本、错误率上升超过指定百分点、非静音样本无定稿、进程失败或丢包会返回非零状态。--max-error 另设各组绝对错误率上限（百分数）。未指定阈值时，检查通过只说明流程完成且没有上述运行异常。

- 错误率按总编辑距离除以参考单元总数计算。忽略大小写、空白和标点，不自动转换简繁体、数字或同音词。单条分数可能超过 100%。首末变化取每组每个样本的前后各最多五轮。
- FirstMS 从每轮起点到首条非空结果，包括首轮冷启动和音频前导静音。FinalMS 取最终事件到达时间减去模型报告的语音结束时间。回改指相同 utterance ID 的新文本不再以前一版为前缀。按模型报告的起点归属轮次。丢包后的时间线无效。
- PeakMS 是待写入识别器的队列峰值。PacerMS 为最大送包滞后。CPUSeconds 是实时识别子进程累计 CPU 时间，每个会话只记在首轮。RSSMiB 为按秒和轮末采样的每轮最大驻留内存，平台不支持时留空。离线 RTF 为耗时除以音频时长，实时回放受送包速度限制，不报告 RTF。
- 首次建立基线时先查看逐条参考和结果，再将通过人工检查的 results.json 留作对照。现有 CI 只跑合成用例，真实音频和性能数据留在本地。

## 数据来源

[Google FLEURS](https://huggingface.co/datasets/google/fleurs) 采用 CC BY 4.0。[CAiRE ASCEND](https://huggingface.co/datasets/CAiRE/ASCEND) 采用 CC BY-SA 4.0。[W3C WAI Perspectives](https://www.w3.org/WAI/perspective-videos/) 参见其使用说明。媒体和模型未提交到仓库。FLEURS 按 TSV 原顺序取前 N 条，归档使用发布方 SHA-256，TSV 和 W3C 文件首次下载后记录散列以检测缓存变化。
