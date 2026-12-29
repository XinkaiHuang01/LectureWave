package app

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"local/lecturewave/internal/lecture"
)

var iExpand = lineIcon("M14 4h6v6M20 4l-7 7m-3 9H4v-6m0 6 7-7")

type termEditor struct {
	open bool
	text string
}

func (s *studio) openTerms() {
	d := &s.draft
	if d.submitting || d.suggesting {
		return
	}
	s.terms = &termEditor{open: true, text: strings.Join(d.allTerms(), "、")}
}

func (s *studio) termsView(c *ui.Context) {
	e := s.terms
	if e == nil {
		return
	}
	t := c.Theme()
	width, height := c.Size()
	ui.DialogBase(c.Key("bulk-terms"), &e.open, func(back, panel ui.Element) {
		modalStyle(c, back, panel, 586)
		panel.Height(min(452, height-40)).Label("批量编辑热词").Gap(12)
		ui.Row(c).Gap(8).Children(func() {
			ui.Icon(c, iBook).TextColor(t.Accent).FontSize(20)
			heading(c, "批量编辑热词")
			ui.Spacer(c)
			if tool(c, "关闭热词编辑", iClose).Clicked() {
				e.open = false
			}
		})
		quiet(c, "用逗号、顿号、分号或换行分隔，自动去重。").LineHeight(1.5)
		input := textBox(ui.TextAreaBase(c.Key("term-text"), &e.text), t).
			Grow(1).Label("热词列表").AutoFocus().LineHeight(1.65).FontSize(15).Padding(12, 16).
			Placeholder("输入或粘贴课程里的术语、人名和缩写")
		terms := lecture.SplitTerms(e.text)
		changed := !slices.Equal(terms, s.draft.allTerms())
		n := utf8.RuneCountInString(strings.Join(terms, ""))
		invalid := len(terms) > 40 || n > 350
		if invalid {
			input.Invalid(true).Border(1, t.Danger)
			ink(c, "已超出上限，请减少热词或字数。", 12, 500, t.Danger).Role(ui.RoleStatus)
		}
		ui.Row(c).Gap(8).Children(func() {
			color := t.TextMuted
			if invalid {
				color = t.Danger
			}
			count := fmt.Sprintf("%d / 40 个热词  ·  %d / 350 字", len(terms), n)
			if width < 420 {
				count = fmt.Sprintf("%d/40 词  ·  %d/350 字", len(terms), n)
			}
			number(c, count, 13, color)
			ui.Spacer(c)
			copyIcon := iCopy
			if width < 380 {
				copyIcon = nil
			}
			if len(terms) > 0 && action(c, "复制热词", copyIcon, link).Height(28).Clicked() {
				c.WriteClipboard(strings.Join(terms, "、"))
				c.Toast("已复制去重后的热词")
			}
		})
		rule(c)
		ui.Row(c).Gap(8).Children(func() {
			if e.text != "" && action(c, "清空热词", nil, destructive).Clicked() {
				e.text = ""
			}
			ui.Spacer(c)
			if action(c, "取消", nil, outlined).Clicked() {
				e.open = false
			}
			applyIcon := iCheck
			if width < 380 {
				applyIcon = nil
			}
			if action(c, "应用热词", applyIcon, filled).Disabled(invalid || !changed).Clicked() {
				d := &s.draft
				d.editedTerms()
				d.terms, d.word = terms, ""
				e.open = false
			}
		})
	})
	if !e.open {
		s.terms = nil
	}
}
