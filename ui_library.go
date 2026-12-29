package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

type filter int

const (
	allJobs filter = iota
	processing
	finished
	attention
	canceled
)

var filterNames = []string{"全部", "处理中", "已完成", "需关注", "已停止"}

func (j Job) readable() bool { return j.State == "done" && !j.MissingText }

func category(j Job) filter {
	switch j.State {
	case "done":
		if j.MissingText {
			return attention
		}
		if j.Editing != nil && j.Editing.Running {
			return processing
		}
		return finished
	case "failed", "uncertain":
		return attention
	case "canceled", "closed":
		return canceled
	}
	return processing
}

type library struct {
	search          string
	filter          filter
	selected        map[string]bool
	anchor          string
	counts          [5]int
	active          int
	sorted, visible []Job
	allList         ui.ListState
	preview         *libraryPreview
}

func (l *library) update(jobs []Job) {
	l.sorted = slices.Clone(jobs)
	// Keep the newest records first within each group. Long-running work
	// must remain visible even if many small files finish after it.
	slices.SortStableFunc(l.sorted, func(a, b Job) int {
		if (category(a) == processing) == (category(b) == processing) {
			return 0
		}
		if category(a) == processing {
			return -1
		}
		return 1
	})
	l.active = 0
	valid := make(map[string]bool)
	for _, j := range jobs {
		if category(j) == processing {
			l.active++
		}
		if j.readable() && l.selected[j.ID] {
			valid[j.ID] = true
		}
	}
	l.selected = valid
	l.applyFilter()
}

func (l *library) applyFilter() {
	l.counts = [5]int{}
	l.visible = l.visible[:0]
	query := strings.ToLower(strings.TrimSpace(l.search))
	for _, j := range l.sorted {
		if query != "" && !strings.Contains(strings.ToLower(j.Name+" "+j.Course+" "+strings.Join(j.Terms, " ")), query) {
			continue
		}
		l.counts[allJobs]++
		cat := category(j)
		l.counts[cat]++
		if l.filter == allJobs || cat == l.filter {
			l.visible = append(l.visible, j)
		}
	}
}

func (l *library) reset() {
	l.search = ""
	l.filter = allJobs
	l.applyFilter()
	l.allList.ScrollTo(0, ui.Start)
}

func (l *library) toggle(job Job, checked, span bool) {
	from, to := -1, -1
	if span && l.anchor != "" {
		for i, j := range l.visible {
			if j.ID == l.anchor {
				from = i
			}
			if j.ID == job.ID {
				to = i
			}
		}
	}
	items := []Job{job}
	if from >= 0 && to >= 0 {
		items = l.visible[min(from, to) : max(from, to)+1]
	}
	for _, j := range items {
		if !j.readable() {
			continue
		}
		if checked {
			l.selected[j.ID] = true
		} else {
			delete(l.selected, j.ID)
		}
	}
	l.anchor = job.ID
}

func (l *library) selectedJobs() []Job {
	jobs := make([]Job, 0, len(l.selected))
	for _, j := range l.sorted {
		if l.selected[j.ID] {
			jobs = append(jobs, j)
		}
	}
	return jobs
}

// Six rows at most. Only the surrounding viewport scrolls, so the last
// divider always lands on the last task, including an expanded error row.
func (s *studio) recent(c *ui.Context, w float32) {
	ui.Column(c.Key("recent")).Shrink(0).Clip().Radius(radiusPanel).Background(c.Theme().Surface).Children(func() {
		for i, j := range s.library.sorted[:min(6, len(s.library.sorted))] {
			if i > 0 {
				rule(c)
			}
			s.jobRow(c, j, w, false)
		}
	})
}

func (s *studio) emptyShelf(c *ui.Context) {
	t := c.Theme()
	w, h := c.Size()
	small := w < 536
	pad := float32(24)
	if small || h < 640 {
		pad = 12
	}
	ui.Row(c.Key("first-use")).Shrink(0).Padding(pad).Center().Radius(radiusPanel).Gap(12).Background(t.Surface).Children(func() {
		if !small {
			ui.Image(c, emptyMark).Size(72, 60).TextColor(t.Accent)
		}
		ui.Column(c).Gap(4).Shrink(1).Children(func() {
			ink(c, "还没有转写记录", 15, 560, t.Text)
			hint := "导入后，任务进度和文稿会显示在这里。"
			if small {
				hint = "可离线试读示例文稿。"
			}
			quiet(c, hint)
		})
		if small {
			ui.Spacer(c)
		}
		action(c, "试读示例", iBook, soft).Shrink(0).Tooltip("无需联网即可阅读示例文稿").OnClick(s.openSample)
	})
}

var emptyMark = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 84 68">
<g fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
<path d="M15 49L9 16Q8 12 13 11L44 5Q49 4 50 10L56 43Z" fill="currentColor" fill-opacity=".15" stroke-opacity=".6"/>
<path d="M23 17Q23 12 28 12H55L67 24V54Q67 59 62 59H28Q23 59 23 54Z" fill="#fff8e9"/>
<path d="M55 13V23H66M33 46H55M33 51H48" stroke-opacity=".55"/>
<path d="M33 33v3m4-6v8m4-13v17m4-14v10m4-5v4m4-8v11m4-7v2" stroke-width="2.3"/>
<path d="M4 60Q14 55 24 60T44 60T64 60T83 60" stroke-width="2.3"/>
</g><circle cx="72" cy="11" r="6" fill="#ff864d"/></svg>`))

func (s *studio) libraryView(c *ui.Context, w, h float32) {
	l, t := &s.library, c.Theme()
	content := deskWidth(w)
	compact := w < 700
	pad, gap := float32(16), float32(16)
	if compact {
		pad, gap = 8, 12
	}
	lookup := func() {
		field := ui.SearchField(c.Key("lookup"), &l.search).Label("搜索文稿库").Placeholder("搜索文件、课程或热词").
			Height(40).Background(t.Surface).Radius(radiusControl)
		if !compact {
			field.Width(min(304, content*.34))
		}
		if s.focusSearch {
			field.Focus()
			s.focusSearch = false
		}
		if field.Changed() {
			l.applyFilter()
			l.allList.ScrollTo(0, ui.Start)
		}
	}
	ui.Column(c.Key("library")).Transition(enterMotion).Grow(1).Width(content).AlignSelf(ui.Center).Padding(pad, 0, 16, 0).Gap(gap).Children(func() {
		ui.Row(c).Gap(12).Shrink(0).Children(func() {
			heading(c, "文稿库").Font("Songti SC").FontWeight(700).FontSize(28).LetterSpacing(.5)
			total := fmt.Sprintf("共 %d 项", len(s.jobs))
			if l.filter != allJobs || l.search != "" {
				total = fmt.Sprintf("%d / %d 项", len(l.visible), len(s.jobs))
			}
			number(c, total, 13, t.TextMuted)
			ui.Spacer(c)
			if !compact {
				lookup()
			}
			action(c, "导入文件", iPlus, filled).Height(40).OnClick(func() { s.choose(false) })
		})
		if compact {
			lookup()
		}
		ui.Row(c).Gap(4).Shrink(0).Children(func() {
			for i, name := range filterNames {
				f := filter(i)
				color, bg := t.TextMuted, ui.Transparent
				b := ui.ButtonBase(c.Key(f)).Role(ui.RoleButton).Label(name).Height(36).Radius(radiusControl).Gap(8).PaddingX(12)
				if compact {
					b.Grow(1).PaddingX(4).Gap(4)
				}
				if l.filter == f {
					bg = t.Surface.Mix(t.Accent, .1)
					color = t.Accent
					b.Current(ui.CurrentPage).BorderWidth(0, 0, 2, 0).BorderColor(t.Accent)
				} else if b.Hovered() {
					bg = t.SurfaceHover
				}
				b.Background(bg).Transition(hoverMotion).OnClick(func() {
					l.filter = f
					l.applyFilter()
					l.allList.ScrollTo(0, ui.Start)
				}).Children(func() {
					ink(c, name, 13, 540, color).SingleLine()
					if w >= 520 {
						number(c, fmt.Sprint(l.counts[i]), 12, color)
					}
				})
			}
		})
		if len(l.visible) == 0 {
			ui.Column(c).Grow(1).Padding(16).Center().Gap(12).Children(func() {
				ui.Image(c, emptyMark).Size(92, 78).TextColor(t.Accent)
				if len(s.jobs) == 0 {
					heading(c, "还没有转写记录")
					quiet(c, "可以先打开示例，体验文稿阅读和导出。")
					action(c, "试读示例", iBook, soft).OnClick(s.openSample)
				} else {
					heading(c, "未找到匹配的记录")
					action(c, "清除搜索和筛选", nil, soft).OnClick(l.reset)
				}
			})
		} else {
			// Short lists fit the content. Keep the header fixed and
			// virtualize rows once there are enough tasks to fill the view.
			card := func() ui.Element { return ui.Column(c.Key("results")).Clip().Radius(radiusPanel).Background(t.Surface) }
			if len(l.visible) <= 6 || l.previewRoom(w, h) >= 120 {
				scrollHint(c, ui.Scroll(c.Key("library-scroll")), 4).Shrink(1).Children(func() {
					card().Shrink(0).Children(func() {
						s.libraryHead(c, w)
						for _, j := range l.visible {
							rule(c)
							s.jobRow(c, j, w, true)
						}
					})
				})
			} else {
				card().Grow(1).Children(func() {
					s.libraryHead(c, w)
					rule(c)
					l.allList.Key = func(i int) any { return l.visible[i].ID }
					l.allList.KeepOffset = true
					rows := ui.List(c.Key("all-jobs"), &l.allList, len(l.visible), func(i int) {
						s.jobRow(c, l.visible[i], w, true)
					}).Grow(1).Dividers(1, t.Border.Alpha(.6))
					scrollHint(c, rows, 4)
				})
			}
		}
		if len(l.selected) > 0 {
			s.batchView(c)
		}
		s.selectionPreview(c, w, h)
	})
}

func (s *studio) libraryHead(c *ui.Context, w float32) {
	t := c.Theme()
	l := &s.library
	total, selected := 0, 0
	for _, j := range l.visible {
		if j.readable() {
			total++
			if l.selected[j.ID] {
				selected++
			}
		}
	}
	state := ui.CheckOff
	if selected > 0 {
		state = ui.CheckMixed
		if selected == total {
			state = ui.CheckOn
		}
	}
	pad := float32(24)
	if w < 700 {
		pad = 12
	}
	ui.Row(c).Height(44).Shrink(0).PaddingX(pad).Gap(12).Background(t.Background.Mix(t.Surface, .5)).Children(func() {
		b := ui.CheckboxState(c, &state, "").Label("全选当前文稿").Width(22).Disabled(total == 0).
			Tooltip("仅选择当前列表中已生成的文稿")
		if b.Changed() {
			for _, j := range l.visible {
				if !j.readable() {
					continue
				}
				if state == ui.CheckOn {
					l.selected[j.ID] = true
				} else {
					delete(l.selected, j.ID)
				}
			}
			l.anchor = ""
		}
		if w < 700 {
			quiet(c, "全选文稿")
			ui.Spacer(c)
			number(c, fmt.Sprintf("%d 篇可选", total), 12, t.TextMuted)
			return
		}
		quiet(c, "文件与课程").Grow(1).Padding(0, 0, 0, 36)
		if w >= 915 {
			quiet(c, "时长").Width(80).TextAlign(ui.End)
		}
		quiet(c, "状态").Width(128).PaddingX(12)
		quiet(c, "操作").Width(152).TextAlign(ui.End).PaddingX(8)
	})
}

func (s *studio) batchView(c *ui.Context) {
	t, l := c.Theme(), &s.library
	w, _ := c.Size()
	pad := float32(16)
	if w < 560 {
		pad = 8
	}
	ui.Row(c.Key("batch")).Shrink(0).Padding(pad).Radius(radiusGroup).Gap(8).Background(t.Surface.Mix(t.Accent, .065)).Children(func() {
		number(c, fmt.Sprintf("已选 %d 篇", len(l.selected)), 13, t.Accent).FontWeight(600)
		clearAll := func() { clear(l.selected); l.anchor = "" }
		spark, download := iSpark, iDownload
		if w < 540 {
			tool(c, "取消选择", iClose).OnClick(clearAll)
			if w < 420 {
				spark, download = nil, nil
			}
		} else {
			action(c, "取消选择", nil, plain).OnClick(clearAll)
		}
		ui.Spacer(c)
		fix := action(c, "批量纠错", spark, outlined).Disabled(s.busy["proofread"]).OnClick(func() { s.batchCorrection(l.selectedJobs()) })
		export := action(c, "批量导出", download, filled).Disabled(s.busy["export"]).OnClick(func() { s.openExport(l.selectedJobs(), true) })
		if w < 420 {
			fix.PaddingX(8).FontSize(13)
			export.PaddingX(8).FontSize(13)
		}
	})
}

func (s *studio) jobRow(c *ui.Context, j Job, w float32, selectable bool) {
	t, l := c.Theme(), &s.library
	checked := selectable && l.selected[j.ID]
	compact := w < 700
	var row ui.Element
	if compact {
		row = ui.Column(c.Key(j.ID)).Padding(12).Gap(4).Shrink(0)
	} else {
		row = ui.Row(c.Key(j.ID)).Gap(12).Padding(12, 24).MinHeight(68).Shrink(0)
	}
	if checked {
		row.Background(t.Accent.Alpha(.065))
	} else if row.Hovered() {
		row.Background(t.SurfaceHover.Alpha(.68))
	}
	summary := func() {
		if selectable {
			if j.readable() {
				b := ui.Checkbox(c.Key("check"), &checked, "").Width(22).Label("选择 " + j.Name)
				if b.Changed() {
					l.toggle(j, checked, b.ClickModifiers()&ui.Shift != 0)
				}
			} else if compact {
				fileIcon(c, j.Name, false)
			} else {
				ui.Box(c).Width(22)
			}
		}
		if !compact || !selectable {
			fileIcon(c, j.Name, j.readable())
		}
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			title := ink(c, j.Name, 14, 540, t.Text).Tooltip(j.Name)
			if compact {
				title.MaxLines(2)
			} else {
				title.SingleLine()
			}
			if j.readable() {
				title.Cursor(ui.CursorPointer).OnClick(func() { s.openReader(j) })
			}
			var parts []string
			if j.Course != "" && strings.TrimSuffix(j.Name, filepath.Ext(j.Name)) != j.Course {
				parts = append(parts, j.Course)
			}
			if j.Size > 0 {
				parts = append(parts, displaySize(j.Size))
			}
			if j.Duration > 0 && w < 915 {
				parts = append(parts, displayDuration(j.Duration))
			}
			if detail := strings.Join(parts, "  ·  "); detail != "" {
				value := number(c, detail, 12, t.TextMuted).Tooltip(detail)
				if compact {
					value.MaxLines(2)
				}
			}
			msg := j.Message
			if j.State == "uncertain" && !j.CanQuery {
				msg = "未收到任务编号，可能已计费。重新导入前请核查。"
			} else if j.MissingText {
				msg = "未找到原稿，请检查本地文稿归档。"
			} else if j.Editing != nil && j.Editing.Error != "" {
				msg = j.Editing.Error
			}
			if msg != "" {
				ink(c, msg, 12, 450, t.Warning).MaxLines(2).Tooltip(msg).Selectable()
			}
		})
	}
	row.Children(func() {
		if compact {
			ui.Row(c).Gap(12).Children(summary)
			ui.Row(c).Gap(4).Children(func() {
				jobStatus(c, j)
				ui.Spacer(c)
				s.jobActions(c, j)
			})
			return
		}
		summary()
		if w >= 915 {
			number(c, displayDuration(j.Duration), 13, t.TextMuted).Width(80).TextAlign(ui.End)
		}
		jobStatus(c, j)
		s.jobActions(c, j)
	})
}

func (s *studio) jobActions(c *ui.Context, j Job) {
	ui.Row(c).Width(152).Justify(ui.End).Gap(4).Children(func() {
		if j.readable() {
			action(c, "查看文稿", iNext, link).OnClick(func() { s.openReader(j) })
			return
		}
		if j.State == "uncertain" && !j.CanQuery {
			action(c, "如何核查", iInfo, link).Disabled(s.busy[j.ID]).OnClick(func() { s.reviewSubmission(j) })
			return
		}
		if j.State == "submitting" {
			quiet(c, "等待编号").FontSize(13)
			return
		}
		label := ""
		if j.State == "uncertain" && j.CanQuery {
			label = "查询原任务"
		} else if j.State == "failed" && j.Retryable && !j.CanQuery {
			label = "重试"
		}
		if label != "" {
			action(c, label, nil, link).Disabled(s.busy[j.ID]).OnClick(func() { s.retry(j) })
		}
		if cancellableJob(j.State) {
			action(c, "取消", nil, destructive).Disabled(s.busy[j.ID]).OnClick(func() { s.cancelJob(j) })
		}
	})
}

var jobLabels = map[string]string{
	"queued": "等待处理", "extracting": "提取音轨", "sending": "上传音轨", "submitting": "提交任务",
	"recognizing": "云端识别", "uncertain": "待核查", "closed": "本地已结束", "failed": "转写失败", "canceled": "已取消", "done": "已完成",
}

func jobStatus(c *ui.Context, j Job) {
	t := c.Theme()
	color := t.Accent
	label := first(jobLabels[j.State], j.State)
	var progress, total int
	switch category(j) {
	case finished:
		color = t.Success
		if e := j.Editing; e != nil {
			switch {
			case e.Error != "":
				label = "纠错中断"
				if e.Done {
					label = "重新纠错失败"
				}
				color = t.Warning
			case e.Done && e.Correction:
				label = "校对完成"
			case e.Done:
				label = "使用原稿"
			}
		}
	case attention:
		color = t.Warning
		if j.State == "uncertain" && j.CanQuery {
			label = "查询中断"
		}
		if j.MissingText {
			label = missingTranscript
		}
		if j.State == "failed" || j.MissingText {
			color = t.Danger
		}
	case canceled:
		color = t.TextMuted
	case processing:
		if e := j.Editing; e != nil && e.Running {
			label = "纠错中"
			progress, total = e.Completed, e.Total
			if total > 0 {
				label += fmt.Sprintf("  %d/%d", progress, total)
			}
		}
	}
	w, _ := c.Size()
	status := ui.Column(c).Gap(4)
	if w >= 700 {
		status.Width(128).Padding(0, 0, 0, 12)
	}
	status.Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			if category(j) == processing && j.State != "queued" {
				ui.Spinner(c).Size(13, 13).TextColor(color)
			} else {
				dot(c, color)
			}
			number(c, label, 13, color)
		})
		if total > 0 {
			ui.Progress(c, float64(progress)/float64(total)).Width(103).Height(3)
		}
	})
}

func (s *studio) retry(j Job) {
	if !s.connection.Ready {
		s.openSettings()
		return
	}
	s.task(j.ID, func() error { return s.desktop.app.retryJob(j.ID) }, func(err error) {
		if err != nil {
			s.failed(err)
		} else if j.CanQuery {
			s.say("正在查询原任务，不会重复提交")
		} else {
			s.say("已重新加入转写队列")
		}
	})
}

func (s *studio) reviewSubmission(j Job) {
	when := "旧记录未保存提交时间"
	if j.SubmittedAt > 0 {
		when = "本机提交时间  " + time.UnixMilli(j.SubmittedAt).Local().Format("2006-01-02 15:04:05")
	}
	file := j.Name
	if j.Duration > 0 {
		file += "  ·  " + displayDuration(j.Duration)
	}
	detail := file + "\n" + when + "\n\n未收到任务编号，无法查询或撤销。百炼可能已接收任务并计费。\n\n请在百炼控制台核对对应业务空间的 Fun-ASR 用量、时间和音频时长。记录可能延迟，无法确认时请稍后再查。\n\n解除保护只会结束本地跟踪，不会退款或自动重提。再次导入可能再次计费。"
	s.confirm("核查转写提交", detail, "解除保护", func() {
		s.task(j.ID, func() error { return s.desktop.app.cancelJob(j.ID, true) }, func(err error) {
			if err != nil {
				s.failed(err)
				return
			}
			s.say("已结束本地跟踪。重新导入可能再次计费。")
		})
	})
	s.pendingAction.check = "我已核查，允许重新导入"
}

func (s *studio) cancelJob(j Job) {
	detail := "将停止处理「" + j.Name + "」。原文件会保留。"
	if j.CanQuery || j.State == "submitting" || j.State == "uncertain" {
		detail += " 已提交的云端任务可能继续执行并产生费用。"
	}
	s.confirm("取消这项转写？", detail, "取消转写", func() {
		s.task(j.ID, func() error { return s.desktop.app.cancelJob(j.ID, false) }, s.failed)
	})
}

func (s *studio) batchCorrection(jobs []Job) {
	if !s.connection.Ready {
		s.openSettings()
		return
	}
	ids := make([]string, len(jobs))
	for i, j := range jobs {
		ids[i] = j.ID
	}
	s.confirm("批量纠错", fmt.Sprintf("将使用 %s 校对选中的 %d 篇文稿。文稿片段和术语会发送到百炼，可能产生费用。已纠错和正在纠错的文稿会跳过。", s.connection.Model, len(ids)), "开始纠错", func() {
		s.busy["proofread"] = true
		async(s, func() (CorrectionReport, error) { return s.desktop.app.proofreadBatch(ids) }, func(r CorrectionReport, err error) {
			delete(s.busy, "proofread")
			if err != nil {
				s.failed(err)
				return
			}
			s.say(fmt.Sprintf("已开始纠错 %d 篇，跳过 %d 篇", r.Started, r.AlreadyDone+r.AlreadyRunning+r.Skipped))
		})
	})
}
