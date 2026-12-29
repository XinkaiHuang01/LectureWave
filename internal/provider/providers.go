// Package provider defines speech and language services and their network protocols.
package provider

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The same vendor may expose two unrelated APIs. A role is also part of the
// credential identity, even when the vendor and address happen to match.
type Role string

const (
	Speech   Role = "asr"
	Language Role = "llm"

	Bailian     = "bailian"
	Tencent     = "tencent"
	IFlytek     = "iflytek"
	Azure       = "azure"
	VolcEngine  = "volcengine"
	SiliconFlow = "siliconflow"
	OpenAI      = "openai"
	Groq        = "groq"
	Deepgram    = "deepgram"
	AssemblyAI  = "assemblyai"
	DeepSeek    = "deepseek"
	Compatible  = "compatible"
	Disabled    = "disabled"
)

const (
	BailianASRModel      = "fun-asr"
	BailianBase          = "https://dashscope.aliyuncs.com/api/v1"
	BailianLanguageModel = "qwen-flash"
)

var keyPattern = regexp.MustCompile(`^sk-[A-Za-z0-9_.-]{6,512}$`)
var workspaceHost = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*\.cn-beijing\.maas\.aliyuncs\.com$`)
var modelID = regexp.MustCompile(`(?i)^[a-z0-9][a-z0-9_.:/-]{0,149}$`)

type Preset struct {
	ID, Name, Base string
	Models         []string
}

var speechProviders = []Preset{
	{Bailian, "阿里云百炼", BailianBase, []string{BailianASRModel}},
	{Tencent, "腾讯云 · 极速版", "https://asr.cloud.tencent.com/asr/flash/v1", []string{"16k_zh", "16k_zh_en", "16k_multi_lang", "16k_yue", "16k_en", "16k_ja", "16k_ko"}},
	{IFlytek, "科大讯飞 · 录音文件转写", "https://office-api-ist-dx.iflyaisol.com/v2", []string{"autodialect", "autominor"}},
	{VolcEngine, "火山引擎 · 豆包标准版", "https://openspeech.bytedance.com/api/v3/auc/bigmodel", []string{VolcStandard2, VolcStandard1}},
	{SiliconFlow, "硅基流动", "https://api.siliconflow.cn/v1", []string{"FunAudioLLM/SenseVoiceSmall", "TeleAI/TeleSpeechASR"}},
	{OpenAI, "OpenAI", "https://api.openai.com/v1", []string{"gpt-transcribe", "whisper-1", "gpt-4o-transcribe", "gpt-4o-mini-transcribe", "gpt-4o-transcribe-diarize"}},
	{Groq, "Groq", "https://api.groq.com/openai/v1", []string{"whisper-large-v3-turbo", "whisper-large-v3"}},
	{Deepgram, "Deepgram", "https://api.deepgram.com/v1", []string{"nova-3"}},
	{Azure, "Azure Speech", "", []string{"fast-transcription"}},
	{AssemblyAI, "AssemblyAI", "https://api.assemblyai.com/v2", []string{"assemblyai-stt-3-7", "universal-2"}},
	{Compatible, "自定义 · OpenAI 兼容", "", []string{"whisper-1"}},
}

var languageProviders = []Preset{
	{Bailian, "阿里云百炼", BailianBase, []string{BailianLanguageModel}},
	{DeepSeek, "DeepSeek", "https://api.deepseek.com", []string{"deepseek-flash", "deepseek-v4-pro"}},
	{SiliconFlow, "硅基流动", "https://api.siliconflow.cn/v1", []string{"Qwen/Qwen3.6-27B"}},
	{OpenAI, "OpenAI", "https://api.openai.com/v1", []string{"gpt-5.4-mini"}},
	{Groq, "Groq", "https://api.groq.com/openai/v1", []string{"openai/gpt-oss-20b"}},
	{Compatible, "自定义 · OpenAI 兼容", "", []string{""}},
	{Disabled, "不使用大语言模型", "", []string{""}},
}

func Presets(role Role) []Preset {
	switch role {
	case Speech:
		return speechProviders
	case Language:
		return languageProviders
	}
	return nil
}

func Find(role Role, id string) Preset {
	for _, p := range Presets(role) {
		if p.ID == id {
			return p
		}
	}
	return Preset{}
}

func (p Preset) Defaults() Endpoint {
	return Endpoint{Provider: p.ID, Base: p.Base, Model: p.Models[0]}
}

func Name(id string) string {
	switch id {
	case "", Bailian:
		return "百炼"
	case Tencent:
		return "腾讯云"
	case IFlytek:
		return "科大讯飞"
	case VolcEngine:
		return "火山引擎"
	case Compatible:
		return "自定义服务"
	}
	for _, role := range []Role{Speech, Language} {
		if p := Find(role, id); p.ID != "" {
			return p.Name
		}
	}
	return "未知服务"
}

// Only the explicit custom option accepts a third-party host. Keep the base
// free of credentials, query parameters and ambiguous path components.
func CustomBase(raw string) (string, error) {
	invalid := errors.New("请填写有效的 HTTPS Base URL。本机服务也可使用 HTTP。")
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || strings.ContainsAny(raw, "?#\\") ||
		(u.Scheme != "https" && !(u.Scheme == "http" && localHost(u.Hostname()))) ||
		strings.HasSuffix(u.Host, ":") || strings.Contains(u.Host, "%") || u.EscapedPath() != u.Path {
		return "", invalid
	}
	if port := u.Port(); port != "" {
		v, err := strconv.Atoi(port)
		if err != nil || v < 1 || v > 65535 {
			return "", invalid
		}
	}
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimRight(u.Path, "/")
	if u.Path != "" && path.Clean(u.Path) != u.Path {
		return "", invalid
	}
	for _, suffix := range []string{"/audio/transcriptions", "/chat/completions", "/models"} {
		if strings.HasSuffix(u.Path, suffix) {
			return "", errors.New("请填写 Base URL，去掉末尾的 " + suffix + "。")
		}
	}
	return u.String(), nil
}

func localHost(host string) bool {
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}

func (e Endpoint) Local() bool {
	if e.Provider != Compatible {
		return false
	}
	u, err := url.Parse(e.Base)
	return err == nil && localHost(u.Hostname())
}

func (e Endpoint) Destination() string {
	if e.Provider == Compatible {
		if u, err := url.Parse(e.Base); err == nil && u.Host != "" {
			return u.Host
		}
	}
	return Name(e.Provider)
}

// A background action may start after the settings dialog has saved a
// different host. Only act on the destination shown when it was requested.
func (e Endpoint) SameTarget(other Endpoint) bool {
	return e.Provider == other.Provider && e.Base == other.Base && e.Model == other.Model && e.Whisper == other.Whisper && e.OldConsole == other.OldConsole && e.TOSHost == other.TOSHost
}

func (e Endpoint) SendsTerms() bool {
	switch e.Provider {
	case SiliconFlow, IFlytek:
		return false
	case Compatible:
		return e.Whisper
	case OpenAI:
		return e.Model != "gpt-4o-transcribe-diarize"
	}
	return true
}

func (e Endpoint) ValidateTerms(terms []string) error {
	for _, term := range terms {
		switch e.Provider {
		case Tencent:
			if len(term) > 30 || strings.ContainsAny(term, "|&,=") {
				return errors.New("腾讯云单个热词最多 30 字节（约 10 个汉字），不能含 |、&、逗号或等号。")
			}
		case OpenAI:
			if e.Model == "gpt-transcribe" && strings.ContainsAny(term, "<>\r\n") {
				return errors.New("OpenAI 热词不能包含尖括号或换行。")
			}
		case AssemblyAI:
			if len(strings.Fields(term)) > 6 {
				return errors.New("AssemblyAI 每条热词最多包含 6 个单词。")
			}
		}
	}
	return nil
}

func (e Endpoint) Direct() bool {
	switch e.Provider {
	case "", Bailian, AssemblyAI, IFlytek, VolcEngine:
		return false
	}
	return true
}

func (e Endpoint) CanCheck() bool {
	switch e.Provider {
	case Disabled, VolcEngine, Tencent, Azure, IFlytek:
		return false
	}
	return true
}

func bailianBase(base string) (string, error) {
	u, err := url.Parse(cmp.Or(base, BailianBase))
	invalid := errors.New("请复制百炼华北 2（北京）的按量付费 Base URL。")
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || strings.ContainsAny(base, "?#") || strings.HasSuffix(u.Host, ":") {
		return "", invalid
	}
	host := strings.ToLower(u.Hostname())
	if (host != "dashscope.aliyuncs.com" && !workspaceHost.MatchString(host)) ||
		!slices.Contains([]string{"", "/api/v1", "/compatible-mode/v1", "/apps/anthropic"}, strings.TrimSuffix(u.EscapedPath(), "/")) {
		return "", invalid
	}
	return "https://" + host + "/api/v1", nil
}

func Normalize(role Role, e Endpoint) (Endpoint, error) {
	p := Find(role, e.Provider)
	if p.ID == "" {
		return Endpoint{}, errors.New("请选择支持的服务商。")
	}
	if p.ID == Disabled {
		return p.Defaults(), nil
	}
	e.Model = strings.TrimSpace(e.Model)
	e.Base = strings.TrimSpace(e.Base)
	var err error
	switch p.ID {
	case Bailian:
		e.Base, err = bailianBase(e.Base)
	case Azure:
		e.Base = strings.ToLower(strings.TrimSuffix(e.Base, "/"))
		if !azureEndpoint.MatchString(e.Base) {
			return Endpoint{}, errors.New("请填写 Azure 语音资源的 HTTPS 终结点地址。")
		}
	case Compatible:
		e.Base, err = CustomBase(e.Base)
	default:
		if e.Base != "" && strings.TrimRight(e.Base, "/") != p.Base {
			return Endpoint{}, errors.New("服务地址不匹配，请重新选择服务商。")
		}
		e.Base = p.Base
	}
	if err != nil {
		return Endpoint{}, err
	}
	if e.Provider != Bailian {
		e.Legacy = false
	}
	if e.Provider == VolcEngine {
		if e.TOSHost, err = normalizeTOSHost(e.TOSHost); err != nil {
			return Endpoint{}, err
		}
	} else {
		e.OldConsole = false
		e.TOSHost = ""
	}
	if !e.Local() {
		e.Keyless = false
	}
	if role != Speech || p.ID != Compatible {
		e.Whisper = false
	}
	e.Model = cmp.Or(e.Model, p.Models[0])
	if !modelID.MatchString(e.Model) || (role == Speech && p.ID != Compatible && !slices.Contains(p.Models, e.Model)) {
		return Endpoint{}, errors.New("请填写有效的模型名称。")
	}
	return e, nil
}

var azureEndpoint = regexp.MustCompile(`^https://[a-z0-9][a-z0-9-]{0,62}\.cognitiveservices\.azure\.com$`)

var tokenPattern = regexp.MustCompile(`^[!-~]+$`)

// These services use two or three fields as one credential. Keep the
// identifiers in the system vault too, never in the base URL or job record.
type AppCredential struct {
	AppID, KeyID, Secret string
}

func (e Endpoint) CredentialLabels() [3]string {
	switch {
	case e.Provider == Tencent:
		return [3]string{"AppID", "SecretID", "SecretKey"}
	case e.Provider == IFlytek:
		return [3]string{"AppID", "APIKey", "APISecret"}
	case e.Provider == VolcEngine && e.OldConsole:
		return [3]string{"AppID", "", "Access Token"}
	}
	return [3]string{}
}

var numberID = regexp.MustCompile(`^[0-9]{1,20}$`)
var appIdentifier = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,256}$`)

func (s Service) AppCredential() (AppCredential, error) {
	var auth AppCredential
	labels := s.CredentialLabels()
	if json.Unmarshal([]byte(s.Key), &auth) != nil || !appIdentifier.MatchString(auth.AppID) ||
		(s.Provider == Tencent && !numberID.MatchString(auth.AppID)) ||
		(labels[1] != "" && !appIdentifier.MatchString(auth.KeyID)) ||
		!tokenPattern.MatchString(auth.Secret) || len(auth.Secret) > 512 {
		return AppCredential{}, fmt.Errorf("请完整填写%s的应用凭据。", Name(s.Provider))
	}
	return auth, nil
}

func (s Service) ValidateKey() error {
	if s.Provider == Disabled || s.Local() && s.Key == "" {
		return nil
	}
	if s.Provider == VolcEngine {
		_, err := s.VolcCredentials()
		return err
	}
	if s.CredentialLabels()[0] != "" {
		_, err := s.AppCredential()
		return err
	}
	if len(s.Key) > 2048 || !tokenPattern.MatchString(s.Key) {
		return fmt.Errorf("请填写%s的完整 API Key，不能包含空格或换行。", Name(s.Provider))
	}
	if s.Provider == Bailian {
		if !keyPattern.MatchString(s.Key) {
			return errors.New("请粘贴完整的百炼 API Key。")
		}
		if strings.HasPrefix(s.Key, "sk-ws-") && s.Base == BailianBase {
			return errors.New("这个 Key 需要配合同一业务空间的 Base URL。")
		}
	}
	return nil
}
