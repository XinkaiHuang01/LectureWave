package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

type reader struct {
	job                  Job
	sample, toolsOpen    bool
	loading, editingBusy bool
	version              uint64
	issue                string
	editing              EditingState
	shown                Transcript
	changes              []transcriptChange
	marks                readingMarks
	rows                 []Segment
	list                 ui.ListState
	track                timeline
	listen               playback
	size                 float32
	chars                int
	query                string
	matchRows            []int
	match                int
	pattern              *regexp.Regexp
	focus                int
}

func newReader(j Job) *reader {
	return &reader{job: j, size: 17, focus: -1, listen: playback{speed: 1}}
}

func (s *studio) openReader(j Job) {
	s.leaveReader()
	s.library.preview = nil
	s.reader = newReader(j)
	s.reader.listen.file = s.recordings[j.ID]
	s.focusSearch = false
	s.refreshReader(s.reader)
}

func (s *studio) refreshReader(r *reader) {
	id := r.job.ID
	r.version++
	version := r.version
	r.loading = true
	lastSave := s.markCommit
	async(s, func() (TranscriptView, error) {
		if lastSave != nil {
			<-lastSave
		}
		return s.desktop.app.readTranscript(id)
	}, func(res TranscriptView, err error) {
		if s.reader != r || r.version != version {
			return
		}
		r.loading = false
		if err != nil {
			r.issue = err.Error()
			return
		}
		r.issue = ""
		r.show(res)
	})
}

// Use original segment IDs across both versions. Removing a filler above
// the current sentence should move neither the reading position nor audio.
func (r *reader) source(i int) int {
	if i >= 0 && i < len(r.marks.sources) {
		return r.marks.sources[i]
	}
	return i
}

func (r *reader) show(res TranscriptView) {
	previous, at := r.source(r.focus), r.track.cursor
	r.editing = res.Editing
	r.job.Editing = &res.Editing
	r.changes = res.Changes
	if !r.marks.loaded {
		r.marks.indices = res.Marks
		r.marks.loaded = true
	}
	r.marks.sources = res.Sources
	r.load(res.Shown)
	r.track.cursor = min(at, float64(r.track.duration))
	if previous >= 0 && len(r.rows) > 0 {
		i := previous
		if len(res.Sources) > 0 {
			i, _ = slices.BinarySearch(res.Sources, previous)
		}
		r.focus = min(i, len(r.rows)-1)
		if len(r.matchRows) > 0 {
			match, _ := slices.BinarySearch(r.matchRows, r.focus)
			r.match = min(match, len(r.matchRows)-1)
		}
	} else if len(r.matchRows) > 0 && !r.listen.playing {
		r.step(0)
	}
	if len(r.rows) == 0 {
		r.listen.close()
	}
}

func (r *reader) load(t Transcript) {
	r.shown = t
	r.rows = t.Segments
	if len(r.rows) == 0 {
		for _, line := range strings.Split(t.Text, "\n") {
			if strings.TrimSpace(line) != "" {
				r.rows = append(r.rows, Segment{Text: line})
			}
		}
	}
	r.chars = 0
	for _, p := range r.rows {
		r.chars += utf8.RuneCountInString(p.Text)
	}
	r.list.Key = func(i int) any { return r.source(i) }
	r.marks.remap(len(r.rows))
	r.track = buildTimeline(r.rows, r.job.Duration)
	r.indexMatches()
}

func (r *reader) find() {
	r.indexMatches()
	r.step(0)
}

func (r *reader) indexMatches() {
	r.match = 0
	r.matchRows = r.matchRows[:0]
	r.focus = -1
	r.pattern = nil
	q := strings.TrimSpace(r.query)
	if q == "" {
		return
	}
	r.pattern, _ = regexp.Compile("(?i)" + regexp.QuoteMeta(q))
	if r.pattern == nil {
		return
	}
	for i, row := range r.rows {
		if r.pattern.MatchString(row.Text) {
			r.matchRows = append(r.matchRows, i)
		}
	}
}

func (r *reader) step(delta int) {
	n := len(r.matchRows)
	if n == 0 {
		return
	}
	r.match = (r.match + n + delta) % n
	r.jump(r.matchRows[r.match])
}

func (r *reader) jump(index int) {
	if index < 0 || index >= len(r.rows) {
		return
	}
	r.focus = index
	r.setPosition(index)
	if r.listen.playing {
		r.listen.voice.seek(r.track.cursor)
	}
	// Preserve the context of a visible match while typing or stepping.
	// Distant results still open with room on both sides of the paragraph.
	first, last := r.list.Visible()
	if last < first || (index >= first && index <= last) {
		r.list.ScrollIntoView(index)
	} else {
		r.list.ScrollTo(index, ui.Center)
	}
}

func (s *studio) openSample() {
	s.leaveReader()
	s.focusSearch = false
	// This short original text lives only in the reader. Nothing is
	// inserted into a user's task list or sent to the cloud.
	r := newReader(Job{Name: "声音为什么会有颜色？", Course: "声音的物理学", State: "done", Subtitles: true, Duration: 142, Terms: []string{"频率", "音色", "基频", "谐波", "频谱"}})
	r.sample = true
	r.load(sampleTranscript())
	s.reader = r
}

func sampleTranscript() Transcript {
	paragraphs := []string{
		"想象一间没有灯光的教室。钢琴和小提琴先后奏出同一个音，音高一样，响度也差不多。闭上眼睛，你为什么仍然能分辨出是哪件乐器？",
		"今天我们从一根弦开始。拨一下琴弦，弦会来回振动，推动周围的空气。空气里一疏一密的变化传到耳膜，我们就听到了声音。",
		"每秒振动的次数叫作频率。比如，一根弦每秒完成 440 次振动，我们就说它的频率是 440 赫兹。这个数字和我们听到的音高密切相关。",
		"真正有意思的地方在这里。琴弦除了整根来回振动，还会分成两段、三段，甚至更多段同时振动。试着在纸上画出这几种形状。",
		"其中最低的频率叫作基频。其余频率如果是基频的整数倍，就属于这一组谐波。基频相同，谐波的强弱搭配却可以千差万别。",
		"把声音里的频率按高低排开，再把每个频率的强度画出来，就得到一张频谱。把两件乐器的频谱放在一起，刚才听出的区别就有了形状。",
		"还有一个线索藏在开头。钢琴的琴槌敲下去，声音很快出现，随后慢慢减弱。小提琴的弓在弦上走，演奏者可以让声音一点一点长出来。",
		"我们说的音色，就包含了这些频率成分以及它们随时间变化的方式。音色是耳朵辨认声源的重要线索。",
		"课后可以做个实验。把一段乐器录音开头的一小截剪掉，再请同学辨认乐器。和原来的录音相比，你的判断发生了什么变化？",
	}
	offsets := []int64{0, 17, 31, 52, 66, 81, 101, 114, 126, 142}
	pauses := []int64{2150, 500, 2300, 1700, 650, 2800, 700, 2100, 620}
	var t Transcript
	for i, paragraph := range paragraphs {
		start, end := offsets[i]*1000, offsets[i+1]*1000-pauses[i]
		t.Segments = append(t.Segments, Segment{Start: &start, End: &end, Text: paragraph})
	}
	t.Text = strings.Join(paragraphs, "\n")
	return t
}

func (s *studio) editReader(r *reader, req EditRequest) {
	if r.editingBusy || r.sample || s.busy["edit-"+r.job.ID] {
		return
	}
	r.editingBusy = true
	id := r.job.ID
	s.task("edit-"+id, func() error { return s.desktop.app.edit(id, req) }, func(err error) {
		r.editingBusy = false
		if err != nil {
			s.failed(err)
		}
		if s.reader == r {
			s.refreshReader(r)
		}
	})
}

func (s *studio) requestEdit(r *reader, rerun bool) {
	r.toolsOpen = false
	if !s.connection.Ready {
		s.openSettings()
		return
	}
	title := "开始 AI 纠错？"
	if rerun {
		title = "重新纠错？"
	} else if r.editing.Total > 0 || r.editing.RestoreAvailable {
		title = "继续纠错？"
	}
	s.confirm(title, "将向百炼发送文稿片段、上下文和术语，使用 "+s.connection.Model+" 校对，可能产生费用。原始文稿会保留。", "开始纠错", func() {
		enabled := true
		s.editReader(r, EditRequest{Correction: &enabled, Rerun: rerun})
	})
}

var iAdjust = lineIcon("M4 7h3m4 0h9M4 17h9m4 0h3M11 7a2 2 0 1 0-4 0a2 2 0 1 0 4 0M17 17a2 2 0 1 0-4 0a2 2 0 1 0 4 0")

func (s *studio) readerActions(c *ui.Context, r *reader, single bool) {
	w, _ := c.Size()
	ui.Row(c).Gap(8).Shrink(0).Children(func() {
		back := "返回转写台"
		if s.current == libraryPage {
			back = "返回文稿库"
		}
		name := back
		if w < 540 {
			name = "返回"
		}
		action(c, name, iBack, plain).Label(back).PaddingX(4).OnClick(func() { s.navigate(s.current) })
		ui.Spacer(c)
		if single {
			tools := action(c, "阅读工具", iAdjust, soft).PaddingX(8)
			if w < 370 {
				tools.FontSize(13).Gap(4)
			}
			tools.OnClick(func() { r.toolsOpen = true })
		} else {
			s.voiceControls(c, r)
		}
		var copy ui.Element
		if w < 540 {
			copy = tool(c, "复制全文", iCopy)
		} else {
			copy = action(c, "复制全文", iCopy, outlined)
		}
		if copy.Disabled(len(r.rows) == 0).Clicked() {
			c.WriteClipboardThen(strings.TrimSuffix(document(r.job, r.shown, "txt"), "\n"), func(err error) {
				if err != nil {
					s.failed(err)
				} else {
					s.say("已复制当前文稿")
				}
			})
		}
		label := "导出文稿"
		if w < 540 {
			label = "导出"
		}
		action(c, label, iDownload, filled).Label("导出文稿").Disabled(len(r.rows) == 0 || s.busy["export"]).OnClick(func() {
			s.openExport([]Job{r.job}, false)
		})
	})
}

func (s *studio) readingView(c *ui.Context, w, h float32) {
	t, r := c.Theme(), s.reader
	s.updatePlayhead(c, r)
	width := min(1290, w-2*deskMargin(w))
	single := stackPanels(w, h)
	gap, bottom := float32(16), float32(24)
	if single {
		gap, bottom = 8, 12
	} else {
		r.toolsOpen = false
	}
	ui.Column(c.Key(r)).Transition(enterMotion).Width(width).AlignSelf(ui.Center).Padding(8, 0, bottom, 0).Gap(gap).Grow(1).Children(func() {
		s.readerActions(c, r, single)
		if single {
			s.readerSearch(c, r, true)
		}
		ui.Row(c).Grow(1).Gap(16).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Grow(1).Radius(radiusPanel).Background(t.Surface).Clip().Children(func() {
				inset := float32(32)
				if width < 944 {
					inset = 24
				}
				if width < 530 {
					inset = 16
				}
				r.heading(c, inset)
				r.timelineView(c, inset)
				if single && !r.sample && r.track.duration > 0 {
					ui.Row(c).Padding(0, inset, 12, inset).Gap(8).Children(func() {
						s.voiceControls(c, r)
						ui.Spacer(c)
						if n := len(r.marks.visible); n > 0 {
							action(c, fmt.Sprintf("%d", n), iMarked, plain).PaddingX(8).Label("下一条标记").Tooltip("跳转到下一条复核标记").OnClick(func() { r.stepMark(true) })
						}
					})
				}
				rule(c)
				switch {
				case r.issue != "":
					ui.Column(c).Grow(1).Gap(12).Center().Children(func() {
						quiet(c, r.issue)
						action(c, "重新读取", iRetry, soft).OnClick(func() { s.refreshReader(r) })
					})
				case len(r.rows) == 0:
					ui.Column(c).Grow(1).Center().Children(func() {
						if r.loading {
							ui.Spinner(c)
						} else {
							quiet(c, "没有可显示的正文。")
						}
					})
				default:
					ui.Box(c).Height(8).Shrink(0)
					body := ui.List(c.Key("segments"), &r.list, len(r.rows), func(i int) { s.readerRow(c, r, i) }).
						Grow(1).Padding(4, inset-8, 16, inset-8).Gap(4)
					scrollHint(c, body, 2)
					ui.Box(c).Height(8).Shrink(0)
				}
			})
			if !single {
				scrollHint(c, ui.Scroll(c.Key("reading-tools")), 0).Width(max(244, min(304, width*.27))).Padding(4, 8, 16, 4).Gap(16).Children(func() {
					s.readerSearch(c, r, false)
					s.readerOptions(c, r)
				})
			}
		})
	})
}

func (r *reader) heading(c *ui.Context, inset float32) {
	t := c.Theme()
	w, _ := c.Size()
	title := strings.TrimSuffix(r.job.Name, filepath.Ext(r.job.Name))
	course := r.job.Course
	if course == title || course == "" || course == "未分类" {
		course = "原始文稿"
		if r.editing.Correction {
			course = "纠错稿"
		}
	}
	size, top, bottom := float32(28), float32(24), float32(16)
	if w < 1024 {
		size = 24
	}
	if w < 600 {
		size, top, bottom = 21, 16, 8
	}
	ui.Column(c).Padding(top, inset, bottom, inset).Gap(8).Shrink(0).Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			if r.sample {
				ink(c, "示例文稿", 12, 560, t.Accent).Padding(4, 8).Radius(radiusTag).Background(t.Accent.Alpha(.1))
			}
			if !r.sample || w >= 440 {
				ink(c, course, 13, 500, t.Accent).SingleLine().Shrink(1).Tooltip(course)
			}
			quiet(c, "·")
			number(c, displayDuration(r.job.Duration), 13, t.TextMuted).Shrink(0)
			quiet(c, "·")
			number(c, fmt.Sprintf("%d 字", r.chars), 13, t.TextMuted).Shrink(0)
		})
		ink(c, title, size, 700, t.Text).Font("Songti SC").MaxLines(2).Tooltip(r.job.Name).Role(ui.RoleHeading)
	})
}

func (s *studio) readerRow(c *ui.Context, r *reader, i int) {
	p := r.rows[i]
	t := c.Theme()
	w, _ := c.Size()
	stacked := w < 540
	var row ui.Element
	if stacked {
		row = ui.Column(c.Key(r.source(i))).Gap(4)
	} else {
		row = ui.Row(c.Key(r.source(i))).Gap(12).AlignItems(ui.Start)
	}
	row.Padding(8).Radius(radiusControl)
	if i == r.focus {
		row.Background(t.Accent.Alpha(.075))
	}
	timing := func() {
		s.markButton(c, r, i)
		if p.Start != nil {
			label := timeLabel(*p.Start, r.track.duration, w)
			name, tip := "复制时间 "+label, "复制时间戳"
			if r.listen.file.Path != "" {
				name, tip = "回听 "+label, "从这里开始播放，按住 Alt 或 Option 点击可复制时间戳"
			}
			b := ui.ButtonBase(c).Label(name).Tooltip(tip).Padding(0, 2).Height(r.size * 1.7).Children(func() {
				number(c, label, 12, t.Accent).Font("monospace")
			})
			if b.Clicked() {
				if r.listen.file.Path != "" && b.ClickModifiers()&ui.Alt == 0 {
					r.focus = i
					r.setPosition(i)
					s.play(r)
				} else {
					c.WriteClipboard(stamp(*p.Start, false))
					c.Toast("已复制时间戳")
				}
			}
		}
	}
	row.Children(func() {
		if stacked {
			ui.Row(c).Gap(8).Children(timing)
		} else {
			timing()
		}
		var text ui.Element
		if r.pattern != nil && r.pattern.MatchString(p.Text) {
			var parts []ui.Span
			start := 0
			for _, pair := range r.pattern.FindAllStringIndex(p.Text, -1) {
				parts = append(parts, ui.Span{Text: p.Text[start:pair[0]]}, ui.Span{Text: p.Text[pair[0]:pair[1]], Weight: 600, Background: ui.Hex("#ffb049").Alpha(.42), Radius: 3})
				start = pair[1]
			}
			parts = append(parts, ui.Span{Text: p.Text[start:]})
			text = ui.RichText(c, parts...)
		} else {
			text = ui.Text(c, p.Text)
		}
		if !stacked {
			text.Grow(1)
		}
		text.LineHeight(1.72).FontSize(r.size).FontWeight(400).Selectable()
	})
}

func (s *studio) readerSearch(c *ui.Context, r *reader, inline bool) {
	search := func() {
		field := ui.SearchField(c.Key("find"), &r.query).Height(38).Label("查找文稿").Placeholder("查找文稿内容").Radius(radiusControl).Background(c.Theme().Surface)
		if inline {
			field.Grow(1)
		}
		if s.focusSearch {
			field.Focus()
			s.focusSearch = false
		}
		if field.Changed() {
			r.find()
		}
		if field.Submitted() || c.Shortcut(ui.Cmd, ui.KeyG) {
			r.step(1)
		}
		if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyG) {
			r.step(-1)
		}
	}
	matches := func() {
		n := len(r.matchRows)
		count := "没有匹配的段落"
		if n > 0 {
			count = fmt.Sprintf("段落 %d / %d", r.match+1, n)
		}
		if inline {
			if n == 0 {
				count = "无匹配"
			} else {
				count = fmt.Sprintf("%d/%d", r.match+1, n)
			}
		}
		number(c, count, 13, c.Theme().TextMuted)
		if !inline {
			ui.Spacer(c)
		}
		tool(c, "上一处", iUp).Disabled(n == 0).OnClick(func() { r.step(-1) })
		tool(c, "下一处", iDown).Disabled(n == 0).OnClick(func() { r.step(1) })
	}
	if inline {
		ui.Row(c).Gap(4).Shrink(0).Children(func() {
			search()
			if r.pattern != nil {
				matches()
			}
		})
	} else {
		search()
		if r.pattern != nil {
			ui.Row(c).Gap(4).Children(matches)
		}
	}
}

func (s *studio) readingToolsSheet(c *ui.Context) {
	r := s.reader
	if r == nil || !r.toolsOpen {
		return
	}
	_, h := c.Size()
	ui.DialogBase(c.Key("reader-sheet"), &r.toolsOpen, func(back, panel ui.Element) {
		modalStyle(c, back, panel, 412)
		panel.Label("阅读工具")
		ui.Row(c).Children(func() {
			heading(c, "阅读工具")
			ui.Spacer(c)
			tool(c, "关闭阅读工具", iClose).OnClick(func() { r.toolsOpen = false })
		})
		scrollHint(c, ui.Scroll(c.Key("reading-options")), 0).MaxHeight(h-144).Padding(4, 8, 4, 4).Gap(16).
			Children(func() { s.readerOptions(c, r) })
	})
}

func (s *studio) readerOptions(c *ui.Context, r *reader) {
	t := c.Theme()
	ui.Row(c).Gap(8).Children(func() {
		ink(c, "正文字号", 14, 560, t.Text)
		ui.Spacer(c)
		action(c, "A−", nil, outlined).Label("缩小字号").PaddingX(8).Height(30).Disabled(r.size <= 14).OnClick(func() { r.size-- })
		number(c, fmt.Sprint(r.size), 13, t.TextMuted).Width(24).TextAlign(ui.Center)
		action(c, "A+", nil, outlined).Label("放大字号").PaddingX(8).Height(30).Disabled(r.size >= 26).OnClick(func() { r.size++ })
	})
	r.markNavigation(c)
	rule(c)
	if r.sample {
		ui.Row(c).Gap(8).Children(func() { ui.Icon(c, iBook).FontSize(18).TextColor(t.Accent); ink(c, "离线试读", 15, 600, t.Text) })
		quiet(c, "拖动时间轴定位段落，点击时间戳可复制。选择下方热词，试试文稿搜索。").LineHeight(1.55)
	} else {
		s.correctionTools(c, r)
	}
	if len(r.job.Terms) > 0 {
		rule(c)
		ink(c, "课程热词", 14, 600, t.Text)
		ui.Row(c).Wrap().Gap(8).Children(func() {
			for _, word := range slices.Compact(slices.Clone(r.job.Terms)) {
				style := soft
				if word == r.query {
					style = filled
				}
				action(c, word, nil, style).Height(30).FontSize(13).MaxWidthPercent(100).PaddingX(8).OnClick(func() {
					if r.query == word {
						r.query = ""
					} else {
						r.query = word
					}
					r.toolsOpen = false
					r.find()
				})
			}
		})
	}
}

func (s *studio) correctionTools(c *ui.Context, r *reader) {
	t := c.Theme()
	e := r.editing
	ui.Row(c).Gap(8).Children(func() { ui.Icon(c, iSpark).FontSize(18).TextColor(t.Accent); ink(c, "文稿纠错", 15, 600, t.Text) })
	switch {
	case e.Running:
		label := "正在纠错"
		if e.Rerunning {
			label = "正在重新纠错"
		}
		quiet(c, fmt.Sprintf("%s  ·  %d / %d 批", label, e.Completed, e.Total))
		ui.Progress(c, float64(e.Completed)/float64(max(1, e.Total))).Height(5)
		action(c, "停止纠错", iStop, outlined).Disabled(r.editingBusy).OnClick(func() { s.editReader(r, EditRequest{Cancel: true}) })
	case e.Done:
		choice := 0
		if e.Correction {
			choice = 1
		}
		if choices(c, &choice, "原始文稿", "纠错稿").FillEqually().Label("阅读版本").Disabled(r.editingBusy).Changed() {
			on := choice == 1
			s.editReader(r, EditRequest{Correction: &on})
		}
		if len(r.changes) > 0 {
			label := fmt.Sprintf("核对 %d 段修改", len(r.changes))
			action(c, label, iReview, soft).Disabled(r.editingBusy || r.loading).OnClick(func() { s.openReview(r) })
		} else {
			quiet(c, "本次未应用修改。建议复核公式、数字和专有名词。").LineHeight(1.5)
		}
		quiet(c, "Markdown 和 TXT 使用所选版本。SRT 保留原文和时间轴。").LineHeight(1.55)
	default:
		label := "AI 纠错"
		if e.Completed > 0 || e.Total > 0 || e.RestoreAvailable {
			label = "继续纠错"
		}
		if e.Total > 0 {
			caption := "已保存纠错进度"
			if e.RestoreAvailable {
				caption = "重新纠错已中断"
			}
			number(c, fmt.Sprintf("%s  ·  %d / %d 批", caption, e.Completed, e.Total), 13, t.TextMuted)
		} else {
			quiet(c, "根据课程热词和上下文，校对转写中的专业术语。").LineHeight(1.55)
		}
		action(c, label, iSpark, soft).Disabled(r.loading || r.editingBusy || len(r.shown.Segments) == 0).OnClick(func() { s.requestEdit(r, false) })
	}
	if e.Error != "" && !e.RestoreAvailable {
		ink(c, e.Error, 13, 450, t.Danger).LineHeight(1.5).Selectable()
	}
	if e.RestoreAvailable {
		quiet(c, "也可恢复上次纠错稿，无需调用模型。本次未完成的进度将被舍弃。").LineHeight(1.55)
		action(c, "恢复上次纠错稿", iRetry, outlined).Disabled(r.editingBusy).OnClick(func() {
			r.toolsOpen = false
			s.confirm("恢复上次纠错稿？", "将放弃本次未完成的纠错进度，使用保存在本机的上一版纠错稿。无需联网或计费。", "恢复纠错稿", func() {
				s.editReader(r, EditRequest{Restore: true})
			})
		})
	}
	if e.RerunAvailable {
		action(c, "重新纠错", iRetry, plain).Disabled(r.editingBusy).OnClick(func() { s.requestEdit(r, true) })
	}
}
