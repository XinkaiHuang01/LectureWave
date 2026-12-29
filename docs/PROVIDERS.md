# 转写和大语言模型的连接设置

只想把录音转成文字时，打开右上角齿轮，在「音频转写」选择服务商、填写凭据，确认模型后点击「保存本页」。需要智能填写或纠错时，再打开「大语言模型」单独设置，保存后按需开启智能填写。两页可以选择完全不同的服务商，也可以只配置其中一页。

每个预设云服务的凭据旁只有一个「获取密钥」入口，点击后用系统浏览器打开官方控制台。需要登录或选择项目、资源的服务，请在控制台内继续。自定义地址不显示这个入口。

以腾讯云转写、DeepSeek 纠错为例，在转写页填写腾讯云 AppID、SecretID、SecretKey，保存后切到模型页，选择 DeepSeek 并填写它自己的 API Key。这样音频交给腾讯云，启动纠错时才把文稿片段和术语发给 DeepSeek。若启用智能填写，文件名或课程名也会提前发送给 DeepSeek。

## 音频转写

下表列出当前版本实际发送的参数和使用的返回信息。带时间戳的文稿可以按句回听并导出 SRT。只有正文时，仍可搜索、纠错和导出 TXT 或 Markdown。应用不会为缺少时间的句子推测字幕时间。

| 服务商与接口文档 | 设置 | 转写热词 | 分句时间 |
| --- | --- | --- | --- |
| [阿里云百炼](https://help.aliyun.com/zh/model-studio/fun-asr-recorded-speech-recognition-http-api) | 北京站，`fun-asr`。普通 [API Key](https://help.aliyun.com/zh/model-studio/get-api-key) 可留空 Base URL，`sk-ws-` 需填写同一业务空间的按量付费地址 | 支持 | 支持 |
| [腾讯云极速版](https://cloud.tencent.com/document/product/1093/52097) | 填写三项应用凭据。普通话可选 `16k_zh`，中英粤可选 `16k_zh_en` | 每条最多 30 字节，约 10 个汉字 | 支持 |
| [科大讯飞录音文件转写大模型](https://static.xfyun.cn/doc/spark/asr_llm/Ifasr_llm.html) | AppID、APIKey 和 APISecret。中英文套餐选 `autodialect`，多语种选 `autominor`。单次最长 5 小时 | 不发送 | 支持 |
| [火山引擎豆包标准版](https://docs.volcengine.com/docs/doubao-voice/task-submission-http-1?lang=zh) | 默认 2.0，也可选 1.0。需配置语音凭据和私有 TOS 存储桶，见[配置步骤](#火山引擎豆包标准版) | 支持 | 支持 |
| [硅基流动](https://docs.siliconflow.cn/docs/api/audio-transcriptions-post) | `FunAudioLLM/SenseVoiceSmall` 或 `TeleAI/TeleSpeechASR` | 不发送 | 仅正文 |
| [OpenAI](https://developers.openai.com/api/docs/guides/speech-to-text) | 默认 `gpt-transcribe`。还可选 `whisper-1`、`gpt-4o-transcribe`、`gpt-4o-mini-transcribe` 和 `gpt-4o-transcribe-diarize`，旧模型的可用期以官方公告为准 | 默认使用关键词。说话人区分模型不发送热词 | `whisper-1` 和 `gpt-4o-transcribe-diarize` 返回分段 |
| [Groq](https://console.groq.com/docs/speech-to-text) | `whisper-large-v3-turbo` 或 `whisper-large-v3` | 作为提示词 | 支持 |
| [Deepgram](https://developers.deepgram.com/docs/pre-recorded-audio) | `nova-3`，多语言识别 | [关键词](https://developers.deepgram.com/docs/keyterm) | 支持 |
| [Azure Speech](https://learn.microsoft.com/en-us/azure/ai-services/speech-service/fast-transcription-create) | 语音资源密钥和资源终结点，形如 `https://example.cognitiveservices.azure.com` | 短语列表 | 支持 |
| [AssemblyAI](https://www.assemblyai.com/docs/pre-recorded-audio/getting-started/transcribe-an-audio-file) | `assemblyai-stt-3-7` 或 `universal-2`，单次最长 10 小时 | [每条最多 6 个单词](https://www.assemblyai.com/docs/pre-recorded-audio/prompting) | 支持 |
| 自定义 · OpenAI 兼容 | 填写服务根地址和模型名 | 勾选 Whisper 扩展后作为提示词 | 取决于服务返回值 |

转写接口不接收热词时，词表仍保存在本机，可供之后的纠错使用。模型权限、语言、用量和费用请以服务商控制台为准。

## 火山引擎豆包标准版

[标准版接口](https://docs.volcengine.com/docs/doubao-voice/large-model-recording-file-recognition-standard-version-api?lang=zh)通过链接读取音频。LectureWave 负责上传和生成临时链接，原始视频保留在本机。每段音频须短于 5 小时，提取后的 MP3 须小于 512 MB。语音服务、对象存储和流量可能分别计费。

1. 选择「火山引擎 · 豆包标准版」，按已开通的资源选择 2.0（`volc.seedasr.auc`）或 1.0（`volc.bigasr.auc`）。点击「获取密钥」进入[语音控制台](https://console.volcengine.com/speech/new/setting/apikeys?projectName=default)。已有旧控制台凭据的用户可勾选相应选项，填写 AppID 和 Access Token。两种凭据都使用标准版。
2. 点击「管理存储桶」打开 [TOS 控制台](https://console.volcengine.com/tos/bucket)，选择专用私有桶。复制桶的外网域名，如 `example.tos-cn-beijing.volces.com`。保持私有读写，无需公开桶或手动上传文件。
3. 在[访问密钥管理](https://console.volcengine.com/iam/keymanage/)获取存储用 AccessKey ID 和 Secret Access Key。建议使用专门的子账号，只授权对目标桶 `lecturewave/` 前缀下的对象执行上传、读取和删除。优先使用未开启版本控制的桶，使用版本控制时还需允许删除对应版本。
4. 点击「保存本页」。只调整模型时，凭据全部留空即可沿用。更换桶、切换凭据类型或更新密钥时，请同时填写整套语音和存储凭据。首次转写可用一段非敏感的短录音验证权限。

应用为每次上传随机命名，使用[官方 TOS SDK 签发临时读取链接](https://docs.volcengine.com/docs/torch-object-storage/standard-presigned-url-go-sdk?lang=zh)，有效期 4 小时。链接仅用于提交，不写入任务记录。任务结束、取消或链接过期后，应用会尝试清理对象。清理失败时会在任务下提示，运行期间每 5 分钟重试，退出后下次启动继续。建议同时给 `lecturewave/` 设置对象到期清理规则，防止长期离线、密钥失效或权限变动时留下文件。链接过期本身不会删除对象。

提交前会先保存原任务编号。若网络中断，应用只查询原任务。收到需要核对凭据或任务编号的[错误码](https://docs.volcengine.com/docs/doubao-voice/error-code-query?lang=zh)时，请按任务提示处理，再点击「查询原任务」。旧版已完成的文稿仍可读取，旧接口的任务不会自动切换到标准版重新提交。

## 大语言模型

预设支持百炼、[DeepSeek](https://api-docs.deepseek.com/zh-cn/)、[硅基流动](https://docs.siliconflow.cn/docs/userguide/guides/json-mode)、[OpenAI](https://developers.openai.com/api/docs/models/gpt-5.4-mini)、[Groq](https://console.groq.com/docs/structured-outputs)。也可以选「自定义 · OpenAI 兼容」或「不使用大语言模型」。

- 选择支持 JSON 输出的对话模型。可以手动填写模型名，也可用「拉取模型」查询当前输入的服务。获取的数量显示在「对话模型」旁，在原输入框中选择即可。列表可能包含无法用于纠错的其他类型模型。
- 智能填写仅发送首个文件名或用户输入的课程名。纠错会发送文稿片段、相关上下文、课程名、术语和已知纠正结果。
- 关闭智能填写后仍可手动启动纠错。选择「不使用大语言模型」并保存会停用两项功能，语音转写仍可使用。

## 连接本机或自建服务

应用内置接口客户端。模型文件和推理服务需另外准备并启动。两页均可选择「自定义 · OpenAI 兼容」。远程地址使用 HTTPS，本机可用 `http://127.0.0.1`、`http://localhost` 或 `http://[::1]`。无鉴权的本机服务可以留空密钥。请仅连接信任的服务，避免在 URL 中放入凭据。

以下示例使用两个独立进程，模型路径按实际情况修改。若只需本地转写，只运行第一个命令即可。

```bash
whisper-server -m /path/to/ggml-tiny.bin --language zh \
  --host 127.0.0.1 --port 8080 --inference-path /v1/audio/transcriptions

llama-server -m /path/to/qwen-instruct.gguf -a qwen-local \
  --host 127.0.0.1 --port 8081 -c 8192
```

| 页面 | Base URL | 模型名及选项 |
| --- | --- | --- |
| 音频转写 | `http://127.0.0.1:8080/v1` | `whisper-1`，勾选「使用 Whisper 扩展参数」 |
| 大语言模型 | `http://127.0.0.1:8081/v1` | `qwen-local`，按需启用智能填写 |

- [whisper.cpp 服务端](https://github.com/ggml-org/whisper.cpp/tree/v1.9.6/examples/server)加载的文件决定实际转写模型。应用在 Base URL 后追加 `/audio/transcriptions`，通过 multipart 发送 MP3 文件 `file` 和 `model`。启用扩展会附加 `response_format=verbose_json`，有热词时还会传入 `prompt`。服务需返回 JSON 正文 `text` 或 `segments` 数组，分段使用以秒计的 `start`、`end` 和 `text`。
- [llama.cpp 服务端](https://github.com/ggml-org/llama.cpp/tree/master/tools/server)或其他对话接口需支持 `POST /chat/completions` 和 `response_format={"type":"json_object"}`。应用读取 `choices[0].message.content` 内的 JSON 对象。
- Base URL 不包含以上接口后缀、查询参数或片段。模型列表使用 `GET /models`。部分自建服务只实现推理接口，可直接填写模型名，用短样本验证。
- 同一台机器上的两个服务可以使用不同端口。需要完全离线时，两个连接都应指向本机，或将不需要的大语言模型停用。若只将转写设为本机，云端智能填写和纠错仍会按各自设置发送文本。

## 凭据与任务恢复

两页各自保存。只有当前页有改动时，「保存本页」才能点击。切换页签保留未保存的输入，关闭窗口会丢弃草稿。切换服务商会清空当前页临时输入的凭据。已保存密钥按用途、服务商和地址存入系统凭据库。切回已保存的连接可以留空沿用，改变地址需重新填写。升级时旧版百炼的两项功能继续使用原密钥，任一页换密钥都不会覆盖另一页。

「测试已保存连接」只检查当前页已保存的上传权限、密钥、任务列表或模型列表，不上传录音或调用推理。显示「转写时验证」的服务需要实际提交音频才能确认权限。

- 排队任务保留原服务商、地址和模型。切换服务商后仍使用原连接处理已有任务。若原自定义地址被改写，需要先恢复原地址和对应的凭据。
- 百炼、讯飞、火山引擎和 AssemblyAI 使用异步任务。取得编号后会查询同一任务，遇到查询中断可手动点击「查询原任务」。
- 其他转写服务按最长 15 分钟分段发送，尽量在停顿处分割。结果在本机按原时间轴合并。明确被拒绝时「重试」从未完成段开始。响应丢失时不会自动重发，若已保存前面的分段，可在「需关注」核查后选择「续转」。中断段可能重复计费，已经保存的分段不会重发。
- 本地取消无法保证撤销已送达的请求。遇到「待核查」请先核对用量。选择「解除保护」会丢弃分段进度，再次导入将从头转写。
