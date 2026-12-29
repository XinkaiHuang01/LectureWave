package app

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"local/lecturewave/internal/lecture"
)

// Only materialize a short local excerpt when a single selection and the
// list fit on screen together. Never extend a cloud job to build a preview.
type libraryPreview struct {
	id        string
	corrected bool
	ready     bool
	segments  []lecture.Segment
	chars     int
	duration  int64
}

func previewOf(j lecture.Job, t lecture.Transcript) *libraryPreview {
	p := &libraryPreview{id: j.ID, corrected: j.Editing != nil && j.Editing.Correction, ready: true, duration: int64(j.Duration * 1000)}
	if len(t.Segments) > 0 {
		for _, seg := range t.Segments {
			p.chars += utf8.RuneCountInString(seg.Text)
			if seg.Start != nil {
				p.duration = max(p.duration, *seg.Start)
			}
			if seg.End != nil {
				p.duration = max(p.duration, *seg.End)
			}
		}
		p.segments = slices.Clone(t.Segments[:min(12, len(t.Segments))])
	} else {
		p.chars = utf8.RuneCountInString(t.Text)
		for line := range strings.Lines(t.Text) {
			if txt := strings.TrimSpace(line); txt != "" {
				p.segments = append(p.segments, lecture.Segment{Text: txt})
			}
			if len(p.segments) == 12 {
				break
			}
		}
	}
	// A legacy manuscript can have an entire lecture in one paragraph.
	for i, seg := range p.segments {
		text := seg.Text
		if utf8.RuneCountInString(text) > 220 {
			at := 0
			for range 220 {
				_, sz := utf8.DecodeRuneInString(text[at:])
				at += sz
			}
			text = text[:at] + "…"
		}
		p.segments[i].Text = strings.Clone(text)
	}
	return p
}

// A tall portrait window can fit more than the six rows shown on the
// workspace. Estimate the space after the header, batch bar and job rows.
func (l *library) previewRoom(w, h float32) float32 {
	fixed, row := float32(320), float32(72)
	if w < 700 {
		fixed, row = 384, 104
	}
	room := h - fixed - row*float32(len(l.visible))
	if room > 0 {
		for _, j := range l.visible {
			if j.Message != "" || j.MissingText || (j.State == "uncertain" && !j.CanQuery) || (j.Editing != nil && j.Editing.Error != "") {
				room -= 32
			}
		}
	}
	return room
}

func (s *studio) selectionPreview(c *ui.Context, w, h float32) {
	l := &s.library
	if len(l.selected) != 1 || l.previewRoom(w, h) < 200 {
		l.preview = nil
		return
	}
	idx := slices.IndexFunc(l.visible, func(j lecture.Job) bool { return l.selected[j.ID] })
	if idx < 0 {
		l.preview = nil
		return
	}
	job := l.visible[idx]
	if job.Editing != nil && job.Editing.Running {
		l.preview = nil
		return
	}
	corrected := job.Editing != nil && job.Editing.Correction
	p := l.preview
	if p == nil || p.id != job.ID || p.corrected != corrected {
		a := s.desktop.app
		if a == nil {
			return
		}
		p = &libraryPreview{id: job.ID, corrected: corrected}
		l.preview = p
		async(s, func() (*libraryPreview, error) {
			view, err := a.readTranscript(job.ID)
			if err != nil {
				return nil, err
			}
			// Virtual proofreading chunks must not replace legacy line breaks.
			if view.TextOnly && !view.Editing.Correction {
				view.Shown.Segments = nil
			}
			return previewOf(job, view.Shown), nil
		}, func(result *libraryPreview, err error) {
			if l.preview != p {
				return
			}
			if err != nil {
				p.ready = true
				return
			}
			l.preview = result
		})
	}
	if !p.ready || len(p.segments) == 0 {
		return
	}
	t := c.Theme()
	ui.Column(c.Key("preview")).Grow(1).Padding(8, 4, 0, 4).Gap(12).Children(func() {
		ui.Row(c).Gap(8).Shrink(0).Children(func() {
			ui.Icon(c, iBook).FontSize(18).TextColor(t.Accent)
			ink(c, "文稿预览", 16, 600, t.Text)
			version := "原始文稿"
			if p.corrected {
				version = "纠错稿"
			}
			meta := fmt.Sprintf("%s · %d 字", version, p.chars)
			if w < 420 {
				meta = fmt.Sprintf("%d 字", p.chars)
			}
			number(c, meta, 12, t.TextMuted)
			// Keep the shortcut only when other rows separate the preview
			// from the selected document's own reader action.
			if len(l.visible)-idx > 2 {
				ui.Spacer(c)
				action(c, "阅读全文", iArrow, link).PaddingX(4).OnClick(func() { s.openReader(job) })
			}
		})
		scrollHint(c, ui.Scroll(c.Key(p)), 0).Grow(1).Padding(0, 12, 8, 0).Gap(12).Children(func() {
			for _, seg := range p.segments {
				ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
					if seg.Start != nil {
						label := timeLabel(*seg.Start, p.duration, w)
						number(c, label, 12, t.TextMuted).Font("monospace").PaddingY(4).Shrink(0)
					}
					ink(c, seg.Text, 15, 400, t.Text).LineHeight(1.65).Grow(1).MaxLines(4).Selectable()
				})
			}
		})
	})
}
