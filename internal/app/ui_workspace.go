package app

import (
	"cmp"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"local/lecturewave/internal/provider"
)

const (
	queueBanner  = 80
	queueActions = 56
	queueRow     = 64 // MyGo draws dividers inside the row bounds.
	queueRows    = 3  // Keep the form reachable in portrait windows.
	recentLimit  = 6
)

func (s *studio) workspace(c *ui.Context, w, h float32) {
	t := c.Theme()
	content := deskWidth(w)
	single := stackPanels(w, h)
	hasJobs := len(s.jobs) > 0
	top := float32(16)
	if h < 680 || w < 680 {
		top = 8
	}
	panel := func(box ui.Element) ui.Element {
		return box.Shrink(0).Background(t.Surface).Radius(radiusPanel).Clip().Border(1, t.Border.Alpha(.72))
	}
	mediaPane := func(width, height float32) {
		if len(s.draft.files) == 0 {
			s.welcome(c, width, height)
		} else {
			s.fileList(c, width, height)
		}
	}
	shelf := func() {
		gap := float32(64)
		if w < 600 || h < 680 {
			gap = 48
		}
		ui.Row(c).Height(gap).Shrink(0).Gap(8).Children(func() {
			heading(c, "最近任务")
			if n := s.library.active; n > 0 {
				quiet(c, fmt.Sprintf("%d 项处理中", n)).SingleLine()
			}
			if len(s.jobs) > recentLimit {
				ui.Spacer(c)
				action(c, "查看全部", iLibrary, link).PaddingX(4).OnClick(func() { s.library.reset(); s.navigate(libraryPage) })
			}
		})
		s.recent(c, w)
	}
	if single {
		// Keep the whole import workflow accessible, even in short windows.
		mediaHeight := min(400, max(196, content*.59))
		if len(s.draft.files) > 0 {
			// Account for both the toolbar rule and the pane's bottom border.
			minimum := queueBanner + queueActions + 2 + queueRow*float32(min(queueRows, len(s.draft.files)))
			mediaHeight = max(mediaHeight, minimum)
		}
		formHeight := float32(364)
		if content >= 520 {
			formHeight = 384
		}
		ui.Column(c).Width(content).AlignSelf(ui.Center).Grow(1).Justify(ui.Center).Children(func() {
			scroll := ui.Scroll(c.Key("desk-single")).Shrink(1).Padding(top, 0, 24, 0)
			if hasJobs {
				scroll.Grow(1)
			}
			scroll.Children(func() {
				panel(ui.Column(c)).Height(mediaHeight + formHeight + 2).Children(func() {
					mediaPane(content-2, mediaHeight)
					s.form(c, content-2, formHeight)
				})
				if hasJobs {
					shelf()
				}
			})
		})
		return
	}
	height := max(340, min(h*.53, content*.46, 464))
	left := min(content-336, content*.556)
	ui.Column(c.Key("desk")).Transition(enterMotion).Grow(1).Width(content).AlignSelf(ui.Center).Justify(ui.Center).Padding(top, 0, 16, 0).Children(func() {
		panel(ui.Row(c)).Height(height).AlignItems(ui.Stretch).Children(func() {
			mediaPane(left, height-2)
			s.form(c, content-left-2, height-2)
		})
		if hasJobs {
			ui.Scroll(c.Key("recent-scroll")).Grow(1).Children(shelf)
		}
	})
}

func (s *studio) welcome(c *ui.Context, width, height float32) {
	t := c.Theme()
	fg, sub := ui.Hex("#102e4c"), ui.Hex("#57594f")
	if t.Dark {
		fg, sub = ui.Hex("#fff3db"), ui.Hex("#b9c5df")
	}
	pad := min(48, max(16, width*.068))
	titleSize := max(25, min(width*.068, 44))
	caption, gap, offset := "将音视频或文件夹拖到这里", float32(8), height*.12
	if width < 430 {
		caption, gap, offset = "拖入音视频或文件夹", 4, 16
	}
	ui.Column(c.Key("print")).Size(width, height).Shrink(0).Clip().Children(func() {
		seaPrint(c, .58, .47)
		ui.Column(c).Absolute().Top(offset).Left(pad).Gap(gap).AlignItems(ui.Start).Children(func() {
			ink(c, "导入课程", titleSize, 750, fg).Font("Songti SC").LetterSpacing(1.3).Role(ui.RoleHeading)
			ink(c, caption, max(13, min(16, width*.037)), 450, sub).SingleLine()
			ui.Row(c).Gap(8).Margin(gap, 0, 0, 0).Children(func() {
				s.importButtons(c, width < 465, true)
			})
		})
		if width > 458 {
			ui.Row(c).Absolute().Left(pad).Bottom(24).Radius(radiusTag).Padding(4, 8).Gap(8).
				Background(ui.RGBA(3, 19, 48, .75)).TextColor(ui.Hex("#ffffff")).Children(func() {
				ui.Icon(c, iInfo).FontSize(14)
				ui.Text(c, "单文件 ≤ 5 GiB  ·  最长 12 小时").FontSize(12).FontWeight(500)
			})
		}
	})
}

func (s *studio) importButtons(c *ui.Context, small, print bool) {
	t := c.Theme()
	height, pad := float32(40), float32(16)
	if small {
		height, pad = 36, 8
	}
	if !print {
		height, pad = 36, 8
	}
	label := "选择文件"
	if !print {
		label = "添加文件"
	}
	if s.draft.scanning {
		label = "正在导入…"
	}
	b := action(c, label, iPlus, filled).Height(height).PaddingX(pad).Disabled(s.draft.working()).
		Tooltip("选择音视频  "+shortcut("O")).KeyShortcuts(ui.Cmd, ui.KeyO)
	if print {
		bg := ui.Hex("#10355f")
		if t.Dark {
			bg = ui.Hex("#ffdda1")
			b.TextColor(ui.Hex("#112746"))
		} else {
			b.TextColor(ui.Hex("#ffffff"))
		}
		if b.Hovered() {
			bg = bg.Mix(t.Accent, .34)
		}
		b.Background(bg)
	}
	b.OnClick(func() { s.choose(false) })
	label = "选择文件夹"
	if small || !print {
		label = "文件夹"
	}
	folderIcon := iFolder
	if w, _ := c.Size(); w < 360 {
		folderIcon = nil
	}
	folder := action(c, label, folderIcon, outlined).Height(height).PaddingX(pad).
		Tooltip("选择整个文件夹  "+shortcut("⇧O")).KeyShortcuts(ui.Cmd|ui.Shift, ui.KeyO).
		Disabled(s.draft.working())
	if print {
		bg := t.Surface.Alpha(.48)
		if folder.Hovered() {
			bg = t.Surface.Alpha(.88)
		}
		folder.Background(bg).Border(1, t.Text.Alpha(.2))
	}
	folder.OnClick(func() { s.choose(true) })
}

func (s *studio) fileList(c *ui.Context, width, height float32) {
	d := &s.draft
	t := c.Theme()
	small := width < 498
	pad := float32(16)
	if width >= 380 {
		pad = 24
	}
	if width >= 540 {
		pad = 32
	}
	w, h := c.Size()
	stacked := stackPanels(w, h)
	list := ui.Column(c.Key("file-list")).Transition(enterMotion).Size(width, height).Shrink(0).BorderColor(t.Border).Clip()
	if stacked {
		list.BorderWidth(0, 0, 1, 0)
	} else {
		list.BorderWidth(0, 1, 0, 0)
	}
	list.Children(func() {
		band := height - queueActions - 2 - queueRow*float32(min(queueRows, len(d.files)))
		if !stacked {
			// Give the illustration any space left after whole queue rows.
			available := height - queueActions - 1
			rows := min(math.Round(float64(available-104)/queueRow), float64(len(d.files)))
			band = available - float32(rows)*queueRow
		}
		ui.Column(c).Height(band).Clip().Shrink(0).Children(func() {
			// A tall banner can show the sun and the boat together. A short
			// crop stays with the boat instead of cutting through the sun.
			if band >= width*.45 {
				seaPrint(c, .5, .5)
			} else {
				// The boat is three quarters down the print. Keep it centered
				// in the strip, with the sky above the clipped edge.
				ui.Box(c).Absolute().Left(0).Right(0).Height(band * 2.4).Top(-band * 1.3).Children(func() {
					seaPrint(c, .5, .75)
				})
			}
			ui.Box(c).Absolute().Fill().Gradient(ui.RGBA(4, 23, 52, .86), ui.RGBA(5, 30, 63, .28), 90).IgnoreInput(true)
			ui.Column(c).Absolute().Fill().Justify(ui.Center).AlignItems(ui.Start).Gap(4).PaddingX(pad).Children(func() {
				titleSize := max(20, min(28, band*.11))
				if len(d.files) == 1 {
					ink(c, "待转写", titleSize, 640, ui.Hex("#ffffff"))
					return
				}
				number(c, fmt.Sprintf("待转写  ·  %d 个文件", len(d.files)), titleSize, ui.Hex("#fff")).FontWeight(640)
				var total int64
				for _, item := range d.files {
					total += item.Size
				}
				size := displaySize(total)
				detail := "共 " + size + "，本批共用课程名和热词"
				if small {
					detail = size + "  ·  共用设置"
				}
				info := number(c, detail, 13, ui.Hex("#ffffff")).FontWeight(450)
				if small {
					info.Tooltip("本批共用课程名和热词")
				}
			})
		})
		ui.Row(c).Height(queueActions).PaddingX(pad).Gap(8).Shrink(0).Children(func() {
			s.importButtons(c, small, false)
			if len(d.files) > 1 {
				ui.Spacer(c)
				action(c, "清空", nil, destructive).Disabled(d.working()).OnClick(func() { s.remove(-1) })
			}
		})
		rule(c)
		d.list.Key = func(i int) any { return d.files[i].id }
		queue := ui.List(c.Key("pending"), &d.list, len(d.files), func(i int) {
			item := d.files[i]
			ui.Row(c).MinHeight(queueRow).Gap(12).Padding(4, pad).Children(func() {
				if width >= 340 {
					fileIcon(c, item.Name, false)
				}
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ink(c, item.Name, 14, 540, t.Text).MaxLines(2).Tooltip(cmp.Or(item.Relative, item.Name))
					if item.previous != "" {
						ink(c, "可能已计费，需核查", 12, 500, t.Warning).SingleLine().Tooltip(item.problem)
					} else if item.problem != "" {
						ink(c, item.problem, 12, 500, t.Danger).MaxLines(2).Tooltip(item.problem)
					} else {
						detail := displaySize(item.Size)
						if dir := filepath.Dir(item.Relative); dir != "." {
							detail += "  ·  " + dir
						}
						number(c, detail, 12, t.TextMuted).Tooltip(detail)
					}
				})
				if item.previous != "" {
					action(c, "核查", nil, link).Disabled(d.working()).OnClick(func() { s.reviewSource(item) })
				}
				tool(c, "移除 "+item.Name, iClose).Disabled(d.working()).OnClick(func() { s.remove(i) })
			})
		}).Grow(1).Dividers(1, t.Border.Alpha(.53))
		scrollHint(c, queue, 4)
	})
}

func fileIcon(c *ui.Context, name string, document bool) {
	t := c.Theme()
	glyph, color := iVideo, t.Accent
	ext := strings.ToLower(filepath.Ext(name))
	if slices.Contains([]string{".mp3", ".m4a", ".wav", ".aac", ".flac", ".ogg", ".opus", ".wma"}, ext) {
		glyph, color = iAudio, t.Warning
	}
	if document {
		glyph, color = iDoc, t.Accent
	}
	ui.Box(c).Size(24, 32).Center().Children(func() {
		ui.Icon(c, glyph).FontSize(20).TextColor(color)
	})
}

func (s *studio) courseMenu(c *ui.Context) {
	button := action(c, "最近课程", iClock, link).Height(20).FontSize(12).Gap(4).PaddingX(4).
		Disabled(s.draft.working()).Tooltip("沿用这门课上次的课程名和热词")
	button.PopoverMenuButton(func(m *ui.Menu) {
		m.MaxWidth(286)
		for _, course := range s.courses {
			count := fmt.Sprintf("%d 个热词", len(course.Terms))
			if len(course.Terms) == 0 {
				count = "仅课程名"
			}
			item := m.Item(course.Course).ID(course.Course).Trailing(count)
			if len(course.Terms) > 0 {
				item.Tooltip(strings.Join(course.Terms[:min(5, len(course.Terms))], "、"))
			}
			if item.Chosen() {
				s.reuseCourse(course)
			}
		}
	}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd,
		Item: func(row ui.Element) { row.Padding(8, 12).Radius(radiusControl) }})
}

func (s *studio) form(c *ui.Context, width, height float32) {
	t := c.Theme()
	d := &s.draft
	v, pad, gap := float32(16), float32(16), float32(12)
	if width >= 380 {
		pad = 24
	}
	if width >= 488 {
		pad = 32
	}
	if height >= 375 {
		v, gap = 24, 16
	}
	if height >= 428 {
		v, gap = 32, 24
	}
	ui.Column(c.Key("options")).Grow(1).Padding(v, pad).Gap(gap).Children(func() {
		ui.Row(c).Height(32).Shrink(0).Children(func() {
			heading(c, "转写设置")
			if s.connection.AutoFill {
				ui.Spacer(c)
				ui.Row(c).Gap(4).Children(func() {
					ui.Icon(c, iSpark).FontSize(15).TextColor(t.Success)
					ink(c, "智能填写已开启", 13, 500, t.Success).SingleLine().Role(ui.RoleStatus)
				})
			}
		})
		ui.Column(c).Gap(8).Shrink(0).Children(func() {
			ui.Row(c).Gap(8).Children(func() {
				ink(c, "课程名称", 14, 570, t.Text)
				quiet(c, "选填").FontSize(12)
				if len(s.courses) != 0 {
					ui.Spacer(c)
					s.courseMenu(c)
				}
			})
			course := textBox(ui.TextInputBase(c.Key("course"), &d.course), t).Height(40).Label("课程名称").
				Placeholder("输入课程名称").MaxLength(50).Disabled(d.submitting)
			if course.Changed() {
				s.courseEdited()
			}
		})
		ui.Column(c).Grow(1).Gap(8).Children(func() {
			terms := d.allTerms()
			length := utf8.RuneCountInString(strings.Join(terms, ""))
			ui.Row(c).Gap(4).Height(20).Children(func() {
				ink(c, "专业热词", 14, 570, t.Text)
				tool(c, "批量编辑热词", iExpand).Size(24, 24).Disabled(d.submitting || d.suggesting).OnClick(s.openTerms)
				ui.Spacer(c)
				if d.suggesting {
					ui.Spinner(c).Size(13, 13)
					quiet(c, "正在填写").FontSize(12)
				}
				count := fmt.Sprintf("%d / 40", len(terms))
				if len(terms) > 0 {
					count += fmt.Sprintf("  ·  %d / 350 字", length)
				}
				color := t.TextMuted
				if d.invalid() {
					color = t.Danger
				}
				number(c, count, 12, color)
			})
			s.termField(c)
		})
		ui.Column(c).Gap(8).Shrink(0).Children(func() {
			const courseHint = "请填写课程名称或热词"
			needsInput := s.connection.ASR.Ready && s.needsCourseInput()
			ui.Row(c).Gap(8).Height(18).Children(func() {
				if d.invalid() {
					ui.Icon(c, iInfo).TextColor(t.Danger).FontSize(14)
					ink(c, "最多 40 个热词，合计不超过 350 字", 12, 520, t.Danger).SingleLine()
				} else if needsInput {
					ui.Icon(c, iInfo).TextColor(t.TextMuted).FontSize(14)
					quiet(c, courseHint).FontSize(12).SingleLine()
				} else if d.warning != "" {
					ui.Icon(c, iInfo).TextColor(t.Warning).FontSize(14)
					ink(c, "自动填写失败，可手动输入", 12, 450, t.Warning).SingleLine().Tooltip(d.warning)
					ui.Spacer(c)
					action(c, "重试", nil, link).Height(21).FontSize(12).OnClick(func() { s.scheduleSuggestions(0) })
				} else {
					notice := "本地提取音轨，可独立选择转写服务"
					icon := iLock
					if asr := s.connection.ASR; asr.Ready {
						payload := "音频和热词"
						if !asr.SendsTerms() {
							payload = "音频"
						}
						notice = payload + "发送至 " + asr.Destination()
						if asr.Provider == provider.VolcEngine {
							notice = "音频经私有 TOS 桶交给豆包转写"
						}
					} else if len(d.files) > 0 {
						notice, icon = configureSpeechHint, iInfo
					}
					ui.Icon(c, icon).FontSize(13).TextColor(t.TextMuted)
					quiet(c, notice).FontSize(12).SingleLine().Tooltip(notice)
				}
			})
			label := "开始转写"
			if len(d.files) > 1 {
				label = fmt.Sprintf("转写 %d 个文件", len(d.files))
			}
			if d.waiting {
				label = "等待热词后转写…"
			} else if d.submitting {
				label = fmt.Sprintf("正在加入队列  %d / %d", d.submitted, d.total)
			}
			tip := "开始转写  " + shortcut("↵")
			if len(d.files) == 0 {
				tip = "请先添加音视频或文件夹"
			} else if !s.connection.ASR.Ready {
				tip = configureSpeechHint
			} else if needsInput {
				tip = courseHint
			}
			start := action(c, label, iWave, filled).Height(min(48, max(40, height*.11))).FillWidth().FontSize(15).
				Tooltip(tip).KeyShortcuts(ui.Cmd, ui.KeyEnter).
				Disabled(d.working() || d.invalid() || len(d.files) == 0 || !s.connection.ASR.Ready || needsInput).OnClick(s.start)
			if start.IsDisabled() {
				start.DimDisabled(false).Background(t.Surface.Mix(t.Accent, .13)).TextColor(t.TextMuted)
			}
		})
	})
}

func (s *studio) termField(c *ui.Context) {
	d := &s.draft
	t := c.Theme()
	field := scrollHint(c, ui.Scroll(c.Key("terms")), 1).Grow(1).Radius(radiusControl).
		Padding(8, 12).Background(t.Surface).Disabled(d.submitting)
	outline := t.Border
	if field.FocusWithin() {
		outline = t.Accent
	} else if field.Hovered() {
		outline = t.Border.Mix(t.Text, .25)
	}
	if d.invalid() {
		outline = t.Danger
	}
	field.Border(1, outline).Invalid(d.invalid()).Transition(hoverMotion)
	clicked := field.Clicked()
	field.Children(func() {
		ui.Row(c).Wrap().Gap(8).AlignContent(ui.Start).Children(func() {
			for i, term := range d.terms {
				ui.Row(c.Key(term)).Gap(3).Height(26).MaxWidthPercent(100).Radius(radiusTag).Padding(0, 4, 0, 8).
					Background(t.Surface.Mix(t.Accent, .085)).Children(func() {
					ink(c, term, 13, 530, t.Accent).SingleLine().Tooltip(term).Shrink(1)
					tool(c, "移除热词 "+term, iClose).Size(18, 18).TextColor(t.Accent).OnClick(func() {
						d.editedTerms()
						d.terms = slices.Delete(d.terms, i, i+1)
					})
				})
			}
			hint := "输入术语，用逗号或回车分隔"
			if len(d.terms) > 0 {
				hint = "添加热词"
			}
			e := ui.TextInputBase(c.Key(-1), &d.word).Label("添加热词").MinWidth(82).Grow(1).Height(26).
				Placeholder(hint).OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyBackspace || k.Mods != 0 || k.Text() != "" || len(d.terms) == 0 {
					return false
				}
				d.editedTerms()
				last := len(d.terms) - 1
				k.SetText(d.terms[last])
				d.terms = d.terms[:last]
				return true
			}).OnPaste(func(text string) bool {
				if !strings.ContainsAny(text, "\r\n") {
					return false
				}
				d.editedTerms()
				d.word += strings.ReplaceAll(text, "\r", "\n")
				d.splitInput(true)
				return true
			})
			if clicked {
				e.Focus().ScrollIntoView()
			}
			if e.Changed() || e.Submitted() {
				d.editedTerms()
				d.splitInput(e.Submitted())
				e.ScrollIntoView()
			}
		})
	})
}
