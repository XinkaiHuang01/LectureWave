package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type preferences struct {
	open             bool
	key, base, model string
	autofill         bool
	models           []string
	working, message string
	problem          bool
	cancel           context.CancelFunc
}

func (s *studio) openSettings() {
	if s.settings != nil {
		return
	}
	cfg := s.connection
	s.settings = &preferences{open: true, base: cfg.Base, model: cfg.Model, autofill: cfg.AutoFill}
}

func (p *preferences) values() Settings {
	auto := p.autofill
	return Settings{APIKey: p.key, APIBase: p.base, SuggestionModel: strings.TrimSpace(p.model), AutoFill: &auto}
}

func (p *preferences) complete(message string, err error) {
	p.working = ""
	p.message = message
	p.problem = err != nil
	if err != nil {
		p.message = err.Error()
	}
}

func (s *studio) saveConnection(p *preferences) {
	input := p.values()
	p.working = "保存中…"
	async(s, func() (Connection, error) { return s.desktop.app.saveSettings(input) }, func(cfg Connection, err error) {
		p.complete("已保存，可测试上传权限。", err)
		if err != nil {
			return
		}
		changed := cfg != s.connection || input.APIKey != ""
		s.connection = cfg
		p.key = ""
		p.base = cfg.Base
		p.model = cfg.Model
		if changed {
			s.scheduleSuggestions(0)
		}
		if s.settings != p {
			s.say("已保存连接设置")
		}
	})
}

func (s *studio) checkConnection(p *preferences) {
	p.working = "正在检查上传权限…"
	a := s.desktop.app
	ctx, cancel := context.WithCancel(a.ctx)
	p.cancel = cancel
	async(s, func() (uploadPolicy, error) {
		defer cancel()
		cfg, err := a.settings()
		if err != nil {
			return uploadPolicy{}, err
		}
		return getPolicy(ctx, cfg)
	}, func(_ uploadPolicy, err error) {
		p.complete("上传权限正常。未上传文件或调用模型。", err)
	})
}

func (s *studio) fetchModels(p *preferences) {
	p.working = "正在拉取模型…"
	input := p.values()
	input.SuggestionModel = ""
	a := s.desktop.app
	ctx, cancel := context.WithCancel(a.ctx)
	p.cancel = cancel
	async(s, func() ([]ListedModel, error) {
		defer cancel()
		previous, err := a.settings()
		if err != nil {
			return nil, err
		}
		cfg, err := mergeSettings(input, previous)
		if err != nil {
			return nil, err
		}
		return listModels(ctx, cfg)
	}, func(list []ListedModel, err error) {
		p.complete(fmt.Sprintf("已获取 %d 个模型，可输入名称筛选。", len(list)), err)
		if err != nil {
			return
		}
		if len(list) == 0 {
			p.message = "没有找到可用模型。"
			return
		}
		p.models = nil
		for _, model := range list {
			p.models = append(p.models, model.ID)
		}
		if !slices.Contains(p.models, p.model) {
			p.models = append([]string{p.model}, p.models...)
		}
	})
}

func (s *studio) settingsView(c *ui.Context) {
	p := s.settings
	if p == nil {
		return
	}
	t := c.Theme()
	width, height := c.Size()
	compact := width < 520
	caption := func(label, hint string) {
		var pair ui.Element
		if compact {
			pair = ui.Column(c).Gap(4)
		} else {
			pair = ui.Row(c).Gap(8)
		}
		pair.Children(func() {
			ink(c, label, 14, 560, t.Text).SingleLine().Shrink(0)
			quiet(c, hint).FontSize(12).LineHeight(1.4)
		})
	}
	busy := p.working != ""
	ui.DialogBase(c.Key("settings"), &p.open, func(back, panel ui.Element) {
		modalStyle(c, back, panel, 550)
		panel.MaxHeight(height - 24).Label("连接设置").Gap(12)
		ui.Row(c).Gap(8).Children(func() {
			ui.Icon(c, iSettings).TextColor(t.Accent).FontSize(20)
			heading(c, "连接设置")
			ui.Spacer(c)
			if tool(c, "关闭设置", iClose).Disabled(p.working == "保存中…").Clicked() {
				p.open = false
			}
		})
		rule(c)
		scrollHint(c, ui.Scroll(c.Key("preferences-scroll")), 0).Shrink(1).Gap(16).Padding(4, 8, 4, 4).
			Children(func() {
				ui.Column(c).Gap(8).Children(func() {
					ui.Row(c).Gap(8).Children(func() {
						ink(c, "百炼 API Key", 14, 560, t.Text)
						if s.connection.Ready {
							dot(c, t.Success)
							quiet(c, "已保存")
						}
					})
					hint := "粘贴华北 2（北京）的 API Key"
					if s.connection.Ready {
						hint = "留空沿用已保存的密钥"
					}
					apiKey := textBox(ui.TextInputBase(c.Key("api-key"), &p.key), t).Password().Label("百炼 API Key").
						Height(40).Placeholder(hint).Disabled(busy).MaxLength(520)
					if !s.connection.Ready {
						apiKey.AutoFocus()
					}
					if apiKey.Changed() {
						p.models = nil
						p.message = ""
					}
					ui.Row(c).Gap(4).Children(func() {
						ui.Icon(c, iLock).FontSize(13).TextColor(t.TextMuted)
						quiet(c, "密钥存入系统凭据库，仅供本机使用。").FontSize(12)
					})
				})
				ui.Column(c).Gap(8).Children(func() {
					caption("Base URL", "普通 Key 可留空，sk-ws- 需填写对应业务空间地址。")
					baseHint := defaultBase
					if width < 396 {
						baseHint = "留空使用默认地址"
					}
					if textBox(ui.TextInputBase(c.Key("base"), &p.base), t).Height(40).Label("Base URL").
						Placeholder(baseHint).Tooltip(defaultBase).Disabled(busy).Changed() {
						p.models = nil
						p.message = ""
					}
				})
				ui.Column(c).Gap(8).Children(func() {
					caption("大语言模型", "用于智能填写和纠错。语音识别使用 "+asrModel+"。")
					ui.Row(c).Gap(8).Children(func() {
						if len(p.models) > 0 {
							ui.Combobox(c.Key("models"), &p.model, p.models).Label("选择模型").Height(40).Grow(1).Disabled(busy)
						} else {
							textBox(ui.TextInputBase(c.Key("model"), &p.model), t).Label("模型名称").Height(40).Grow(1).
								Disabled(busy).Placeholder(defaultModel).MaxLength(150)
						}
						action(c, "拉取模型", iRetry, outlined).Height(40).Disabled(busy).OnClick(func() { s.fetchModels(p) })
					})
				})
				ui.Row(c).Gap(16).Children(func() {
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						ink(c, "自动填写课程和热词", 14, 560, t.Text)
						quiet(c, "开启后，开始转写前就会将文件名或课程名发给百炼，可能产生费用。").FontSize(12).LineHeight(1.45)
					})
					ui.Switch(c, &p.autofill).Label("自动填写课程和热词").Disabled(busy)
				})
				ui.Row(c).Children(func() {
					ink(c, "外观", 14, 560, t.Text)
					ui.Spacer(c)
					values := []mygo.ThemeSource{mygo.ThemeSystem, mygo.ThemeLight, mygo.ThemeDark}
					selected := slices.Index(values, s.source)
					if choices(c, &selected, "跟随系统", "日间", "夜间").Label("外观").Changed() {
						s.setAppearance(values[selected])
					}
				})
			})
		if busy || p.message != "" {
			color := t.Success
			if p.problem {
				color = t.Danger
			} else if busy {
				color = t.TextMuted
			}
			ink(c, first(p.working, p.message), 13, 500, color).MaxLines(3).Role(ui.RoleStatus).Selectable()
		}
		rule(c)
		ui.Row(c).Gap(8).Children(func() {
			test, icon := "测试已保存连接", iCheck
			if compact {
				test = "测试连接"
			}
			if width < 380 {
				icon = nil
			}
			action(c, test, nil, plain).Label("测试已保存连接").PaddingX(4).Disabled(busy || !s.connection.Ready).
				Tooltip("只检查已保存密钥的上传权限").OnClick(func() { s.checkConnection(p) })
			ui.Spacer(c)
			if action(c, "完成", nil, outlined).Disabled(p.working == "保存中…").Clicked() {
				p.open = false
			}
			action(c, "保存连接", icon, filled).Disabled(busy).OnClick(func() { s.saveConnection(p) })
		})
	})
	if !p.open {
		if p.working == "保存中…" {
			p.open = true
			return
		}
		if p.cancel != nil {
			p.cancel()
		}
		p.key = ""
		s.settings = nil
	}
}
