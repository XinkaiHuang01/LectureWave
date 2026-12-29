package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"local/lecturewave/internal/provider"
)

type preferences struct {
	open             bool
	tab              int
	panes            [2]serviceForm
	scroll           [2]ui.ScrollState
	working, message string
	fetching         bool
	problem          bool
	cancel           context.CancelFunc
}

type serviceForm struct {
	provider.Endpoint
	name, key        string
	appID, secretID  string
	tosID, tosSecret string
	autofill         bool
	models           []string
	modelStatus      string
	modelError       string
}

func (p *preferences) busy() bool { return p.working != "" || p.fetching }

func (s *studio) openSettings()      { s.showSettings(provider.Speech) }
func (s *studio) openModelSettings() { s.showSettings(provider.Language) }

func (s *studio) showSettings(role provider.Role) {
	if s.settings != nil {
		return
	}
	p := &preferences{open: true}
	for i, r := range []provider.Role{provider.Speech, provider.Language} {
		if r == role {
			p.tab = i
		}
		p.panes[i].selectProvider(s.connection, r, s.connection.view(r).Provider)
	}
	s.settings = p
}

func (p *preferences) role() provider.Role {
	if p.tab == 1 {
		return provider.Language
	}
	return provider.Speech
}

func (p *preferences) form() *serviceForm { return &p.panes[p.tab] }

func (f *serviceForm) selectProvider(cfg Connection, role provider.Role, id string) {
	p := provider.Find(role, id)
	if p.ID == "" {
		p = provider.Presets(role)[0]
	}
	e := p.Defaults()
	if current := cfg.view(role); current.Provider == p.ID {
		e = current.Endpoint
	} else if prior, ok := cfg.Profiles[provider.ProfileID(role, p.ID)]; ok {
		e = prior
	}
	if e.Provider == provider.Bailian && e.Base == provider.BailianBase {
		e.Base = ""
	}
	// A typed key is never moved across providers, even between two
	// compatible APIs. Switching tabs keeps each independent edit intact.
	*f = serviceForm{Endpoint: e, name: p.Name, autofill: role == provider.Language && cfg.AutoFill && cfg.LLM.Provider == p.ID}
}

func (p *preferences) values() serviceInput {
	f := p.form()
	key := f.key
	if f.Provider == provider.VolcEngine {
		auth := provider.VolcCredentials{APIKey: strings.TrimSpace(f.key), AppID: strings.TrimSpace(f.appID),
			AccessKeyID: strings.TrimSpace(f.tosID), SecretAccessKey: strings.TrimSpace(f.tosSecret)}
		key = ""
		if auth != (provider.VolcCredentials{}) {
			key = provider.MustJSON(auth)
		}
	} else if f.CredentialLabels()[0] != "" && (f.appID != "" || f.secretID != "" || f.key != "") {
		key = provider.MustJSON(provider.AppCredential{AppID: strings.TrimSpace(f.appID), KeyID: strings.TrimSpace(f.secretID), Secret: strings.TrimSpace(f.key)})
	}
	return serviceInput{Role: p.role(), Endpoint: f.Endpoint, Key: key, AutoFill: f.autofill}
}

func (p *preferences) edited() {
	p.message = ""
}

// Compare with the saved values, so reverting a change restores the saved
// state. Model list responses and connection checks are not form edits.
func (f *serviceForm) changed(cfg Connection, role provider.Role) bool {
	saved := cfg.view(role).Endpoint
	current := f.Endpoint
	// These flags describe how a saved credential is resolved. A refresh
	// of the other pane may change them without any edit to this form.
	current.Legacy, current.Keyless = saved.Legacy, saved.Keyless
	current.Base = strings.TrimSpace(current.Base)
	if current.Provider == provider.Bailian && current.Base == "" {
		current.Base = provider.BailianBase
	}
	current.Model = strings.TrimSpace(current.Model)
	current.TOSHost = strings.TrimSpace(current.TOSHost)
	return current != saved || role == provider.Language && f.autofill != cfg.AutoFill ||
		f.key != "" || f.appID != "" || f.secretID != "" || f.tosID != "" || f.tosSecret != ""
}

func (p *preferences) complete(message string, err error) {
	p.working, p.cancel = "", nil
	p.message, p.problem = message, err != nil
	if err != nil {
		p.message = err.Error()
	}
}

func (s *studio) saveConnection(p *preferences) {
	input := p.values()
	// A pending Start is for the destination shown when the user clicked.
	// The suggestion itself still belongs to the independent language pane.
	if input.Role == provider.Speech {
		s.draft.waiting = false
	}
	p.working = "保存中…"
	async(s, func() (Connection, error) { return s.desktop.app.saveService(input) }, func(cfg Connection, err error) {
		label := "音频转写"
		if input.Role == provider.Language {
			label = "大语言模型"
		}
		p.complete("已保存"+label+"设置。", err)
		if err != nil {
			return
		}
		changed := s.connection.LLM != cfg.LLM || s.connection.AutoFill != cfg.AutoFill || input.Role == provider.Language && input.Key != ""
		s.connection = cfg
		f := p.form()
		models, status := f.models, f.modelStatus
		f.selectProvider(cfg, input.Role, input.Provider)
		f.models, f.modelStatus = models, status
		if changed {
			s.scheduleSuggestions(0)
		}
		if s.settings != p {
			s.say("已保存" + label + "设置")
		}
	})
}

func (s *studio) checkConnection(p *preferences) {
	p.working = "正在检查已保存的连接…"
	a, role := s.desktop.app, p.role()
	ctx, cancel := context.WithCancel(a.ctx)
	p.cancel = cancel
	async(s, func() (string, error) {
		defer cancel()
		cfg, err := a.settings()
		if err != nil {
			return "", err
		}
		return provider.Check(ctx, role, cfg.Service(role))
	}, p.complete)
}

func (s *studio) fetchModels(p *preferences) {
	p.fetching = true
	f := p.form()
	f.modelStatus, f.modelError = "", ""
	input := p.values()
	// Listing is also useful before a custom model name is known.
	input.Model = "list"
	a := s.desktop.app
	ctx, cancel := context.WithCancel(a.ctx)
	p.cancel = cancel
	async(s, func() ([]provider.ListedModel, error) {
		defer cancel()
		cfg, err := a.resolveService(input)
		if err != nil {
			return nil, err
		}
		return provider.ListModels(ctx, cfg)
	}, func(list []provider.ListedModel, err error) {
		p.fetching, p.cancel = false, nil
		if s.settings != p {
			return
		}
		if err != nil {
			f.modelError = err.Error()
			return
		}
		f.models = nil
		if len(list) == 0 {
			f.modelStatus = "暂无模型"
			return
		}
		f.modelStatus = fmt.Sprintf("已获取 %d 个", len(list))
		for _, model := range list {
			f.models = append(f.models, model.ID)
		}
		if f.Model != "" && !slices.Contains(f.models, f.Model) {
			f.models = append([]string{f.Model}, f.models...)
		}
	})
}

func (f *serviceForm) speechHint() string {
	switch f.Provider {
	case provider.Bailian:
		return "支持热词和分句时间戳，提交后可查询原任务。"
	case provider.Tencent:
		return "支持分句时间戳。每条热词最多 30 字节（约 10 个汉字）。"
	case provider.IFlytek:
		return "autodialect 使用中英文套餐，autominor 使用多语种套餐。单次最长 5 小时，支持分句时间戳。热词仅用于纠错。"
	case provider.VolcEngine:
		return "支持热词和分句时间戳，音频须短于 5 小时。"
	case provider.SiliconFlow:
		return "仅返回正文，无时间戳和 SRT 字幕。热词仅用于纠错。"
	case provider.OpenAI:
		switch f.Model {
		case "whisper-1":
			return "支持热词提示和分段时间戳。此模型为旧版。"
		case "gpt-4o-transcribe-diarize":
			return "返回分段时间戳，热词仅用于纠错。此模型为旧版。"
		}
		return "支持热词提示。仅返回正文，无时间戳和 SRT 字幕。"
	case provider.AssemblyAI:
		return "支持分句时间戳，单次最长 10 小时。每条热词最多 6 个单词。"
	case provider.Compatible:
		if f.Whisper {
			return "请求 verbose_json 分段时间戳，热词作为 prompt 发送。"
		}
		return "仅发送音频和模型名。自动读取返回的正文和分段时间。"
	}
	return "支持热词提示和分段时间戳，可回听和导出 SRT 字幕。"
}

func (s *studio) settingsView(c *ui.Context) {
	p := s.settings
	if p == nil {
		return
	}
	t := c.Theme()
	width, height := c.Size()
	busy := p.busy()
	saving := p.working == "保存中…"
	ui.DialogBase(c.Key("settings"), &p.open, func(back, panel ui.Element) {
		modalStyle(c, back, panel, 536)
		if height < 680 {
			panel.Padding(16)
		}
		panel.MaxHeight(height - 24).Label("连接设置").Gap(12)
		ui.Row(c).Gap(8).Shrink(0).Children(func() {
			ui.Icon(c, iSettings).TextColor(t.Accent).FontSize(20)
			heading(c, "连接设置")
			ui.Spacer(c)
			if tool(c, "关闭设置", iClose).Disabled(saving).Clicked() {
				p.open = false
			}
		})
		if choices(c, &p.tab, "音频转写", "大语言模型").FillEqually().Label("连接用途").Disabled(busy).Changed() {
			p.message = ""
		}
		f, role := p.form(), p.role()
		current := s.connection.view(role)
		scrollHint(c, ui.Scroll(c.Key(f)).TrackScroll(&p.scroll[p.tab]), 0).Shrink(1).Gap(16).Padding(4, 8, 4, 4).
			Children(func() { s.serviceFields(c, p) })
		dirty := f.changed(s.connection, role)
		otherRole := provider.Language
		if role == provider.Language {
			otherRole = provider.Speech
		}
		otherDirty := p.panes[1-p.tab].changed(s.connection, otherRole)
		if p.working != "" || p.message != "" {
			color := t.Success
			if p.working != "" {
				color = t.TextMuted
			} else if p.problem {
				color = t.Danger
			}
			ink(c, cmp.Or(p.working, p.message), 13, 500, color).MaxLines(3).Shrink(0).Role(ui.RoleStatus).Selectable()
		}
		if p.working == "" && otherDirty {
			other := "音频转写"
			if role == provider.Speech {
				other = "大语言模型"
			}
			ink(c, other+"页也有未保存的更改，请分别保存。", 12, 450, t.Warning).Shrink(0)
		}
		rule(c)
		ui.Row(c).Gap(8).Shrink(0).Children(func() {
			test, icon := "测试已保存连接", iCheck
			if width < 520 {
				test = "测试连接"
			}
			if width < 380 {
				icon = nil
			}
			if f.CanCheck() {
				tip := "仅检查已保存的连接，不上传音频或调用模型"
				if dirty {
					tip = "请先保存本页更改"
				}
				action(c, test, nil, plain).Label("测试已保存连接").PaddingX(4).Disabled(busy || !current.Ready || dirty).
					Tooltip(tip).OnClick(func() { s.checkConnection(p) })
			} else if f.Provider != provider.Disabled {
				quiet(c, "转写时验证").FontSize(12).SingleLine().Tooltip("该服务需要提交音频才能验证权限")
			}
			ui.Spacer(c)
			closeLabel := "完成"
			if dirty || otherDirty {
				closeLabel = "取消"
			}
			if action(c, closeLabel, nil, outlined).Disabled(saving).Clicked() {
				p.open = false
			}
			saved := current.Ready || current.Provider == provider.Disabled
			action(c, "保存本页", icon, filled).Disabled(busy || saved && !dirty).OnClick(func() { s.saveConnection(p) })
		})
	})
	if !p.open {
		if saving {
			p.open = true
			return
		}
		if p.cancel != nil {
			p.cancel()
		}
		for i := range p.panes {
			p.panes[i] = serviceForm{}
		}
		s.settings = nil
	}
}

func (s *studio) serviceFields(c *ui.Context, p *preferences) {
	t := c.Theme()
	f, role := p.form(), p.role()
	busy := p.busy()
	current := s.connection.view(role)
	title := func(label string) { ink(c, label, 14, 560, t.Text).SingleLine() }
	hint := func(label string) { quiet(c, label).FontSize(12).LineHeight(1.45) }
	field := func(draw func()) { ui.Column(c).Gap(8).Shrink(0).Children(draw) }
	field(func() {
		ui.Row(c).Gap(8).Children(func() {
			title("服务商")
			ui.Spacer(c)
			if f.changed(s.connection, role) {
				ink(c, "本页未保存", 12, 500, t.Warning)
			} else if current.Ready {
				dot(c, t.Success)
				ink(c, "已配置", 12, 500, t.Success)
			} else if role == provider.Language {
				quiet(c, "选填").FontSize(12)
			}
		})
		var names []string
		for _, svc := range provider.Presets(role) {
			names = append(names, svc.Name)
		}
		selectProvider := ui.Select(c.Key("provider"), &f.name, names).Label("选择服务商").Height(40).FillWidth().Disabled(busy)
		if selectProvider.Changed() {
			for _, svc := range provider.Presets(role) {
				if svc.Name == f.name {
					f.selectProvider(s.connection, role, svc.ID)
					p.message = ""
					break
				}
			}
		}
		if role == provider.Language {
			if f.modelError != "" {
				ink(c, f.modelError, 12, 450, t.Danger).LineHeight(1.45).SingleLine().Tooltip(f.modelError).Role(ui.RoleStatus)
			} else {
				hint("仅用于智能填写和纠错，转写时可不配置。")
			}
		}
	})
	if f.Provider == provider.Disabled {
		return
	}
	spec := provider.Find(role, f.Provider)
	identity := string(role) + "-" + f.Provider
	if f.Provider == provider.VolcEngine {
		field(func() {
			title("转写模型")
			i := max(0, slices.Index(spec.Models, f.Model))
			if choices(c, &i, "标准版 2.0", "标准版 1.0").FillEqually().Label("转写模型名称").Disabled(busy).Changed() {
				f.Model = spec.Models[i]
				p.edited()
			}
			hint(f.speechHint())
		})
	}
	if f.Provider == provider.Compatible || f.Provider == provider.Bailian || f.Provider == provider.Azure {
		field(func() {
			placeholder := "https://example.com/v1"
			title("Base URL")
			if f.Provider == provider.Bailian {
				placeholder = "留空使用百炼北京地址"
			} else if f.Provider == provider.Azure {
				placeholder = "粘贴 Azure 语音资源终结点"
			}
			if textBox(ui.TextInputBase(c.Key("base-"+identity), &f.Base), t).Height(40).Label("Base URL").
				Placeholder(placeholder).Tooltip(cmp.Or(spec.Base, placeholder)).MaxLength(512).Disabled(busy).Changed() {
				f.models, f.modelStatus, f.modelError = nil, "", ""
				f.autofill = false
				p.edited()
			}
			if f.Provider == provider.Bailian {
				hint("普通密钥可留空此项，sk-ws- 需填写对应业务空间地址。")
			} else if f.Provider == provider.Azure {
				hint("例如 https://example.cognitiveservices.azure.com")
			} else {
				suffix := "/audio/transcriptions"
				if role == provider.Language {
					suffix = "/chat/completions"
				}
				hint("填写受信任的服务地址，应用会追加 " + suffix + "。")
			}
		})
	}
	saved, has := s.connection.Profiles[provider.ProfileID(role, f.Provider)]
	if f.Provider == current.Provider {
		saved, has = current.Endpoint, current.Ready
	}
	has = has && !saved.Keyless && saved.OldConsole == f.OldConsole && saved.Base == cmp.Or(strings.TrimSpace(f.Base), spec.Base) && saved.TOSHost == f.TOSHost
	field(func() {
		if f.Provider == provider.VolcEngine {
			if ui.Checkbox(c.Key("old-console"), &f.OldConsole, "使用旧版控制台凭据").Disabled(busy).Changed() {
				f.appID, f.secretID, f.key, f.tosID, f.tosSecret = "", "", "", "", ""
				p.edited()
			}
		}
		if labels := f.CredentialLabels(); labels[0] != "" {
			fields := [3]*string{&f.appID, &f.secretID, &f.key}
			for i, name := range labels {
				if name == "" {
					continue
				}
				if i == 0 {
					ui.Row(c).Children(func() {
						title(name)
						p.consoleLink(c, "获取密钥", f.keyConsole())
					})
				} else {
					title(name)
				}
				label := provider.Name(f.Provider) + " " + name
				placeholder := "填写" + label
				if has {
					placeholder = "全部留空可沿用已保存的凭据"
				}
				if textBox(ui.TextInputBase(c.Key(identity+"-"+name), fields[i]), t).Height(40).Label(label).Password().
					Placeholder(placeholder).Disabled(busy).MaxLength(512).Changed() {
					p.edited()
				}
			}
			hint("以上凭据一并存入系统凭据库。")
			return
		}
		ui.Row(c).Gap(8).Children(func() {
			title("API Key")
			if has {
				quiet(c, "已保存").FontSize(12)
			}
			p.consoleLink(c, "获取密钥", f.keyConsole())
		})
		placeholder := "粘贴" + provider.Name(f.Provider) + "的 API Key"
		if has {
			placeholder = "留空沿用此连接的密钥"
			if f.Provider == provider.VolcEngine {
				placeholder = "全部留空可沿用已保存的凭据"
			}
		} else if f.Local() {
			placeholder = "本机服务无需鉴权时可留空"
		}
		key := textBox(ui.TextInputBase(c.Key("key-"+identity), &f.key), t).Height(40).Password().Label(provider.Name(f.Provider) + " API Key").
			Placeholder(placeholder).Disabled(busy).MaxLength(2048)
		if !current.Ready && f.Provider == provider.Bailian {
			key.AutoFocus()
		}
		if key.Changed() {
			f.models, f.modelStatus, f.modelError = nil, "", ""
			p.edited()
		}
		if current.KeyError && current.Provider == f.Provider {
			ink(c, "无法读取已保存的凭据，请检查权限或重新填写。", 12, 450, t.Warning)
		} else {
			ui.Row(c).Gap(4).Children(func() {
				ui.Icon(c, iLock).FontSize(13).TextColor(t.TextMuted)
				hint("密钥按用途和服务地址存入系统凭据库。")
			})
		}
	})
	if f.Provider == provider.VolcEngine {
		field(func() {
			ui.Row(c).Children(func() {
				title("TOS 桶外网域名")
				p.consoleLink(c, "管理存储桶", tosConsole)
			})
			if textBox(ui.TextInputBase(c.Key("tos-host"), &f.TOSHost), t).Height(40).Label("TOS 桶外网域名").
				Placeholder("example.tos-cn-beijing.volces.com").MaxLength(180).Disabled(busy).Changed() {
				p.edited()
			}
			hint("请使用私有桶。音频通过临时链接交给豆包，任务结束后自动清理。")
		})
		w, _ := c.Size()
		drawSecrets := func() {
			for _, item := range []struct {
				name  string
				value *string
			}{{"AccessKey ID", &f.tosID}, {"Secret Access Key", &f.tosSecret}} {
				col := ui.Column(c).Gap(8).Shrink(0)
				if w >= 520 {
					col.Grow(1).Basis(0)
				}
				col.Children(func() {
					title(item.name)
					placeholder := "填写 TOS " + item.name
					if has {
						placeholder = "全部留空可沿用已保存的凭据"
					}
					if textBox(ui.TextInputBase(c.Key("tos-"+item.name), item.value), t).Height(40).
						Label("TOS " + item.name).Password().Placeholder(placeholder).MaxLength(512).Disabled(busy).Changed() {
						p.edited()
					}
				})
			}
		}
		if w >= 520 {
			ui.Row(c).Gap(12).Shrink(0).Children(drawSecrets)
		} else {
			ui.Column(c).Gap(12).Shrink(0).Children(drawSecrets)
		}
		return
	}
	field(func() {
		if role == provider.Speech {
			ui.Row(c).Gap(12).Children(func() {
				title("转写模型")
				if len(spec.Models) == 1 && f.Provider != provider.Compatible {
					ui.Spacer(c)
					ink(c, f.Model, 14, 500, t.TextMuted).SingleLine()
				}
			})
			if f.Provider == provider.Compatible {
				if textBox(ui.TextInputBase(c.Key("asr-model"), &f.Model), t).Label("转写模型名称").Height(40).MaxLength(150).Disabled(busy).Changed() {
					p.edited()
				}
				if ui.Checkbox(c.Key("whisper"), &f.Whisper, "使用 Whisper 扩展参数").Disabled(busy).Changed() {
					p.edited()
				}
			} else if len(spec.Models) > 1 {
				if ui.Select(c.Key("model-"+identity), &f.Model, spec.Models).Label("转写模型名称").Height(40).FillWidth().Disabled(busy).Changed() {
					p.edited()
				}
			}
			hint(f.speechHint())
			return
		}
		// Fetch feedback shares the title row so the dialog and field stay put.
		ui.Row(c).Height(26).Gap(8).Children(func() {
			title("对话模型")
			switch {
			case p.fetching:
				quiet(c, "拉取中…").FontSize(12).SingleLine().Role(ui.RoleStatus)
			case f.modelError != "":
				ink(c, "拉取失败", 12, 500, t.Danger).SingleLine().Role(ui.RoleStatus).Tooltip(f.modelError)
			case f.modelStatus != "":
				quiet(c, f.modelStatus).FontSize(12).SingleLine().Role(ui.RoleStatus)
			}
			ui.Spacer(c)
			action(c, "拉取模型", iRetry, link).Height(26).PaddingX(4).Gap(4).FontSize(13).Disabled(busy).OnClick(func() { s.fetchModels(p) })
		})
		var model ui.Element
		if len(f.models) > 0 {
			model = ui.Combobox(c.Key("models-"+identity), &f.Model, f.models).Label("选择模型")
		} else {
			model = textBox(ui.TextInputBase(c.Key("model-"+identity), &f.Model), t).Label("模型名称").Placeholder("填写支持 JSON 输出的模型名称").MaxLength(150)
		}
		if model.Height(40).FillWidth().Disabled(busy).Changed() {
			p.edited()
		}
	})
	if role == provider.Language {
		ui.Row(c).Gap(16).Shrink(0).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Cursor(ui.CursorPointer).Disabled(busy).OnClick(func() {
				f.autofill = !f.autofill
				p.edited()
			}).Children(func() {
				title("自动填写课程和热词")
				hint("开启后，转写前会将文件名或课程名发送给" + provider.Name(f.Provider) + "，可能产生费用。")
			})
			if ui.Switch(c, &f.autofill).Label("自动填写课程和热词").Disabled(busy).Changed() {
				p.edited()
			}
		})
	}
}
