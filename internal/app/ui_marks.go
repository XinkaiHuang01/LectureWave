package app

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
)

var iMark = lineIcon("M6 4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v17l-6-4-6 4Z")
var iMarked = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M5 4a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v18l-7-4.6L5 22Z" fill="currentColor"/></svg>`))

func marksKey(id string) string { return "review-marks/" + id }

// Store only the original segment numbers. A corrected version may omit
// filler sentences, so its screen row numbers are not stable across versions.
type readingMarks struct {
	loaded  bool
	indices []int
	sources []int
	visible []int
}

func (m *readingMarks) remap(rows int) {
	m.visible = m.visible[:0]
	for _, source := range m.indices {
		i := source
		if len(m.sources) > 0 {
			index, found := slices.BinarySearch(m.sources, source)
			if !found {
				continue
			}
			i = index
		}
		if i >= 0 && i < rows {
			m.visible = append(m.visible, i)
		}
	}
}

func (r *reader) position() int {
	first, last := r.list.Visible()
	if r.focus >= 0 && r.focus >= first && r.focus <= last {
		return r.focus
	}
	return max(0, first)
}

func (s *studio) toggleMark(r *reader, i int) {
	if i < 0 || i >= len(r.rows) {
		return
	}
	m := &r.marks
	source := r.source(i)
	k, on := slices.BinarySearch(m.indices, source)
	if on {
		m.indices = slices.Delete(m.indices, k, k+1)
	} else {
		m.indices = slices.Insert(m.indices, k, source)
	}
	m.remap(len(r.rows))
	// Preserve click order, including a fast toggle followed by closing the
	// reader. Do not block the UI on a database write.
	id, snapshot := r.job.ID, slices.Clone(m.indices)
	previous := s.markCommit
	saved := make(chan struct{})
	s.markCommit = saved
	async(s, func() (struct{}, error) {
		defer close(saved)
		if previous != nil {
			<-previous
		}
		return struct{}{}, put(s.desktop.app.db, "app_meta", marksKey(id), snapshot)
	}, func(_ struct{}, err error) {
		if err != nil && s.markCommit == saved {
			s.failed(fmt.Errorf("复核标记未保存，%w", err))
		}
	})
}

func (s *studio) markButton(c *ui.Context, r *reader, i int) {
	t := c.Theme()
	_, on := slices.BinarySearch(r.marks.visible, i)
	color, icon, label := t.TextMuted.Alpha(.48), iMark, "标记待复核"
	if on {
		color, icon, label = t.Warning, iMarked, "取消复核标记"
	}
	b := ui.ButtonBase(c.Key("bookmark")).Label(fmt.Sprintf("%s 第 %d 段", label, i+1)).Tooltip(label).
		Checked(on).Size(24, r.size*1.7).Radius(radiusTag)
	if b.Hovered() || b.Focused() {
		color = t.Warning
		b.Background(color.Alpha(.09))
	}
	b.Transition(hoverMotion).OnClick(func() { s.toggleMark(r, i) }).Children(func() {
		ui.Icon(c, icon).FontSize(16).TextColor(color)
	})
}

func (r *reader) stepMark(next bool) {
	marks := r.marks.visible
	if len(marks) == 0 {
		return
	}
	i, here := slices.BinarySearch(marks, r.position())
	if next {
		if here && r.focus == marks[i] {
			i++
		}
	} else {
		i--
	}
	r.toolsOpen = false
	r.jump(marks[(i+len(marks))%len(marks)])
}

func (r *reader) markNavigation(c *ui.Context) {
	if len(r.rows) == 0 {
		return
	}
	t := c.Theme()
	n := len(r.marks.visible)
	ui.Row(c).Gap(4).Children(func() {
		ink(c, "待复核", 14, 560, t.Text)
		if n > 0 {
			number(c, fmt.Sprint(n), 12, t.Warning).Background(t.Warning.Alpha(.11)).Padding(2, 6).Radius(radiusTag)
			ui.Spacer(c)
			if n == 1 {
				action(c, "定位", nil, link).Height(32).Label("定位标记").OnClick(func() { r.stepMark(true) })
				return
			}
			tool(c, "上一条标记", iUp).OnClick(func() { r.stepMark(false) })
			tool(c, "下一条标记", iDown).OnClick(func() { r.stepMark(true) })
		} else {
			ui.Spacer(c)
			hint := "点击段落旁的书签"
			if len(r.marks.indices) > 0 {
				hint = "切回原文查看标记"
			}
			quiet(c, hint).FontSize(12).Tooltip("标记当前段落  " + shortcut("B"))
		}
	})
}
