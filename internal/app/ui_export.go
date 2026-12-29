package app

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"local/lecturewave/internal/lecture"
)

type exportMenu struct {
	open, batch bool
	items       []lecture.Job
	report      *ExportReport
}

func (s *studio) openExport(jobs []lecture.Job, batch bool) {
	if len(jobs) == 0 || s.busy["export"] {
		return
	}
	s.export = &exportMenu{open: true, batch: batch, items: slices.Clone(jobs)}
}

// Keep the selected IDs stable while a correction finishes in the background.
func (x *exportMenu) refresh(records []lecture.Job) {
	if x == nil || x.report != nil {
		return
	}
	latest := make(map[string]lecture.Job, len(records))
	for _, j := range records {
		latest[j.ID] = j
	}
	for i, old := range x.items {
		if j, ok := latest[old.ID]; ok {
			x.items[i] = j
		}
	}
}

// The preview uses the same rules as exportView. The batch writer repeats
// validation against the database immediately before opening the dialog.
func (x *exportMenu) preview() (reading, subtitles int, issues []exportSkip) {
	for _, j := range x.items {
		if j.MissingText {
			issues = append(issues, exportSkip{j.ID, j.Name, "全部格式 · " + lecture.MissingTranscript})
			continue
		}
		var reasons []string
		if e := j.Editing; e != nil && e.Running && (e.Correction || e.Rerunning) {
			reasons = append(reasons, "MD、TXT · 正在纠错")
		} else {
			reading++
		}
		if !j.Subtitles {
			reasons = append(reasons, "SRT · "+cmp.Or(j.SubtitleIssue, "缺少字幕时间"))
		} else {
			subtitles++
		}
		if len(reasons) > 0 {
			issues = append(issues, exportSkip{j.ID, j.Name, strings.Join(reasons, "\n")})
		}
	}
	return
}

func (s *studio) exportView(c *ui.Context) {
	x := s.export
	if x == nil {
		return
	}
	w, h := c.Size()
	ui.DialogBase(c.Key("export"), &x.open, func(back, panel ui.Element) {
		modalStyle(c, back, panel, 476)
		title := "导出文稿"
		if x.report != nil {
			title = "未导出文稿"
			if x.report.Exported > 0 {
				title = fmt.Sprintf("已导出 %d 篇文稿", x.report.Exported)
			}
		} else if x.batch {
			title = fmt.Sprintf("导出 %d 篇文稿", len(x.items))
		}
		panel.Label(title).Gap(8).MaxHeight(h - 24)
		ui.Row(c).Shrink(0).Children(func() {
			heading(c, title)
			if x.report == nil || len(x.report.Skipped) > 2 {
				ui.Spacer(c)
				if tool(c, "关闭导出", iClose).Clicked() {
					x.open = false
				}
			}
		})
		rule(c)
		scrollHint(c, ui.Scroll(c.Key("export-formats")), 0).Shrink(1).Gap(8).Padding(0, 4, 0, 0).Children(func() {
			if r := x.report; r != nil {
				var summary []string
				if r.Renamed > 0 {
					summary = append(summary, fmt.Sprintf("自动改名 %d 篇", r.Renamed))
				}
				if len(r.Skipped) > 0 {
					summary = append(summary, fmt.Sprintf("跳过 %d 篇", len(r.Skipped)))
				}
				if len(summary) > 0 {
					quiet(c, strings.Join(summary, "  ·  ")).LineHeight(1.5)
				}
				if len(r.Skipped) > 0 {
					exportIssues(c, "已跳过", r.Skipped)
				}
				return
			}
			reading, subtitles, issues := x.preview()
			md, txt := "标题、时间戳和所选版本正文", "所选版本正文，不含时间戳"
			if reading == 0 {
				md, txt = "暂无可导出的文稿", "暂无可导出的文稿"
			} else if reading < len(x.items) {
				md = fmt.Sprintf("可导出 %d 篇，使用所选阅读版本", reading)
				txt = md
			}
			srt := "原始转写和字幕起止时间"
			if subtitles < len(x.items) {
				srt = fmt.Sprintf("跳过 %d 篇没有字幕时间的文稿", len(x.items)-subtitles)
			}
			if subtitles < len(x.items) && subtitles > 0 {
				for _, j := range x.items {
					if !j.Subtitles && j.SubtitleIssue != "" {
						srt = fmt.Sprintf("可导出 %d 篇，详见跳过原因", subtitles)
						break
					}
				}
			}
			if subtitles == 0 {
				srt = "暂无有效的字幕时间"
			}
			option := func(format, label, detail string, count int) {
				t := c.Theme()
				b := ui.ButtonBase(c.Key(format)).Label(label).Role(ui.RoleButton).Gap(12).Padding(12).MinHeight(72).Shrink(0).Disabled(count == 0).
					Radius(radiusControl).Transition(hoverMotion)
				if w < 420 {
					b.Gap(8).Padding(8)
				}
				if b.Hovered() && count > 0 {
					b.Background(t.SurfaceHover)
				}
				b.Children(func() {
					ink(c, strings.ToUpper(format), 13, 600, t.Accent).Font("monospace").Width(36).TextAlign(ui.Center)
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						ink(c, label, 15, 600, t.Text)
						quiet(c, detail).FontSize(12).LineHeight(1.5)
					})
					if count > 0 {
						ui.Icon(c, iNext).FontSize(16).TextColor(t.TextMuted)
					}
				})
				if b.Clicked() {
					x.open = false
					s.saveExport(x, format)
				}
			}
			option("md", "Markdown", md, reading)
			rule(c)
			option("txt", "纯文本", txt, reading)
			rule(c)
			option("srt", "SRT 字幕", srt, subtitles)
			if len(issues) > 0 {
				exportIssues(c, "将跳过的文稿及原因", issues)
			}
			if x.batch {
				quiet(c, "选择格式后指定文件夹，同名文件会自动改名。").FontSize(12).LineHeight(1.5)
			}
		})
		if x.report != nil && action(c, "完成", nil, filled).Shrink(0).Clicked() {
			x.open = false
		}
	})
	if !x.open {
		s.export = nil
	}
}

func exportIssues(c *ui.Context, title string, issues []exportSkip) {
	t := c.Theme()
	rule(c)
	ink(c, title, 13, 560, t.Text)
	for _, item := range issues {
		ui.Column(c.Key(item.ID)).Gap(4).Shrink(0).Children(func() {
			ink(c, item.Name, 13, 500, t.Text).LineHeight(1.45).Selectable()
			ink(c, item.Reason, 12, 450, t.Warning).LineHeight(1.5)
		})
	}
}

func (s *studio) saveExport(x *exportMenu, format string) {
	d := s.desktop
	ctx := d.app.ctx
	s.busy["export"] = true
	if !x.batch {
		j := x.items[0]
		async(s, func() (bool, error) {
			return d.Export(ctx, j.ID, format)
		}, func(saved bool, err error) {
			delete(s.busy, "export")
			if err != nil {
				s.failed(err)
			} else if saved {
				s.say("文稿已保存")
			}
		})
		return
	}
	ids := make([]string, len(x.items))
	for i, j := range x.items {
		ids[i] = j.ID
	}
	async(s, func() (ExportReport, error) { return d.ExportBatch(ctx, ids, format) }, func(r ExportReport, err error) {
		delete(s.busy, "export")
		if err != nil {
			s.failed(err)
			return
		}
		if r.Canceled {
			return
		}
		if len(r.Skipped) > 0 || r.Renamed > 0 {
			s.export = &exportMenu{open: true, report: &r}
			return
		}
		s.say(fmt.Sprintf("已导出 %d 篇文稿", r.Exported))
	})
}
