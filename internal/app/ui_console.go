package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"local/lecturewave/internal/provider"
)

// Links are fixed destinations, never derived from an editable Base URL or
// from credentials. A click opens only the console for the selected service.
var keyConsoles = map[string]string{
	provider.Bailian:     "https://bailian.console.aliyun.com/cn-beijing/model/settings/api-key",
	provider.Tencent:     "https://console.cloud.tencent.com/cam/capi",
	provider.IFlytek:     "https://console.xfyun.cn/services/new_lfasr",
	provider.VolcEngine:  "https://console.volcengine.com/speech/new/setting/apikeys?projectName=default",
	provider.SiliconFlow: "https://cloud.siliconflow.cn/account/ak",
	provider.OpenAI:      "https://platform.openai.com/api-keys",
	provider.Groq:        "https://console.groq.com/keys",
	provider.Deepgram:    "https://console.deepgram.com/",
	provider.Azure:       "https://portal.azure.com/",
	provider.AssemblyAI:  "https://www.assemblyai.com/dashboard/home",
	provider.DeepSeek:    "https://platform.deepseek.com/api_keys",
}

const tosConsole = "https://console.volcengine.com/tos/bucket"

var openConsole = mygo.Shell.OpenExternal

func (p *preferences) consoleLink(c *ui.Context, label, address string) {
	if address == "" {
		return
	}
	ui.Spacer(c)
	action(c, label, iExternal, link).Height(26).PaddingX(4).Gap(4).FontSize(13).
		Tooltip("在浏览器中打开 " + address).Disabled(p.busy()).OnClick(func() {
		if err := openConsole(address); err != nil {
			p.message, p.problem = "无法打开浏览器，请检查默认浏览器设置。", true
		}
	})
}

func (f *serviceForm) keyConsole() string {
	if f.Provider == provider.VolcEngine && f.OldConsole {
		return "https://console.volcengine.com/speech/app"
	}
	return keyConsoles[f.Provider]
}
