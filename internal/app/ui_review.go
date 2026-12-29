package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"local/lecturewave/internal/lecture"
)

type reviewPanel struct {
	open   bool
	reader *reader
	list   ui.ListState
}

func (s *studio) openReview(r *reader) {
	r.toolsOpen = false
	s.review = &reviewPanel{open: true, reader: r}
}

// Isolate the changed phrase in each line, keeping shared context legible.
// Work in runes so a CJK replacement can never split a UTF-8 code point.
func markedText(text, other string, color ui.Color) []ui.Span {
	a, b := []rune(text), []rune(other)
	lo := 0
	for lo < min(len(a), len(b)) && a[lo] == b[lo] {
		lo++
	}
	hi, end := len(a), len(b)
	for hi > lo && end > lo && a[hi-1] == b[end-1] {
		hi--
		end--
	}
	return []ui.Span{
		{Text: string(a[:lo])},
		{Text: string(a[lo:hi]), Color: color, Weight: 650, Background: color.Alpha(.12), Radius: 3},
		{Text: string(a[hi:])},
	}
}

func (s *studio) reviewView(c *ui.Context) {
	p := s.review
	if p == nil {
		return
	}
	t := c.Theme()
	r := p.reader
	width, height := c.Size()
	ui.DialogBase(c.Key("review"), &p.open, func(back, panel ui.Element) {
		modalStyle(c, back, panel, 680)
		panel.Height(min(656, height-48)).Gap(12).Label("核对修改")
		ui.Row(c).Gap(8).Children(func() {
			ui.Icon(c, iReview).FontSize(20).TextColor(t.Accent)
			heading(c, "核对修改")
			quiet(c, fmt.Sprintf("共 %d 段", len(r.changes)))
			ui.Spacer(c)
			if tool(c, "关闭对照", iClose).Clicked() {
				p.open = false
			}
		})
		rule(c)
		changes := ui.List(c.Key("changes"), &p.list, len(r.changes), func(i int) {
			change := r.changes[i]
			ui.Column(c.Key(i)).Gap(8).Padding(12, 12, 16, 0).Children(func() {
				ui.Row(c).Gap(8).Children(func() {
					if change.Start != nil {
						ui.Icon(c, iClock).FontSize(14).TextColor(t.TextMuted)
						number(c, lecture.Timestamp(*change.Start, false), 13, t.TextMuted).Font("monospace")
					} else {
						quiet(c, fmt.Sprintf("修改 %d", i+1))
					}
					ui.Spacer(c)
					if action(c, "定位到文稿", iArrow, link).Height(26).FontSize(13).Disabled(len(r.rows) == 0).Clicked() {
						r.jump(min(change.Row, len(r.rows)-1))
						p.open = false
					}
				})
				line := func(label, text, other string, color ui.Color) {
					ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
						ink(c, label, 12, 600, color).Background(color.Alpha(.09)).Radius(radiusTag).Padding(4, 8).SingleLine().Shrink(0)
						if text == "" {
							quiet(c, "已省略这一段").LineHeight(1.7)
						} else {
							ui.RichText(c, markedText(text, other, color)...).FontSize(15).LineHeight(1.6).Selectable().Grow(1)
						}
					})
				}
				line("原文", change.Before, change.After, t.Warning)
				line("纠错", change.After, change.Before, t.Success)
			})
		}).Grow(1).Dividers(1, t.Border.Alpha(.64))
		scrollHint(c, changes, 0)
		rule(c)
		ui.Row(c).Gap(12).Children(func() {
			hint := "原始文稿已保留，切换阅读版本可查看全文。"
			if width < 500 {
				hint = "原始文稿已保留。"
			}
			quiet(c, hint)
			ui.Spacer(c)
			if action(c, "完成", nil, filled).PaddingX(24).Clicked() {
				p.open = false
			}
		})
	})
	if !p.open {
		s.review = nil
	}
}
