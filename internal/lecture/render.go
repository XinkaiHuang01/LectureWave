package lecture

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

func Timestamp(ms int64, srt bool) string {
	ms = max(0, ms)
	text := fmt.Sprintf("%02d:%02d:%02d", ms/3600000, ms/60000%60, ms/1000%60)
	if srt {
		text += fmt.Sprintf(",%03d", ms%1000)
	}
	return text
}

// A change uses the index of the paragraph as displayed. An omitted
// paragraph points to the next surviving one, or the end of the document.
type Change struct {
	Row           int
	Start         *int64
	Before, After string
}

func ViewTranscript(t Transcript, c Cache, filter bool) Transcript {
	return RenderTranscript(t, c, filter, nil)
}

func RenderTranscript(t Transcript, c Cache, filter bool, detail *TranscriptView) Transcript {
	result := Transcript{Text: t.Text, Segments: make([]Segment, 0, len(t.Segments))}
	reading := filter && c.Enabled && c.Done
	for i, segment := range t.Segments {
		original := segment.Text
		if c.Done && (reading || detail != nil) {
			text, ok := c.Replacements[i]
			if !ok {
				text = original
			}
			text = cleanSpoken(text)
			if strings.TrimSpace(text) == "" || plainPause(text) {
				text = ""
			}
			if detail != nil && original != text && strings.TrimSpace(original) != "" {
				detail.Changes = append(detail.Changes, Change{Row: len(result.Segments), Start: segment.Start, Before: original, After: text})
			}
			if reading {
				segment.Text = text
			}
		}
		if strings.TrimSpace(segment.Text) == "" {
			continue
		}
		if segment.Text != original {
			if result.Originals == nil {
				result.Originals = make(map[int]string)
			}
			result.Originals[len(result.Segments)] = original
		}
		if detail != nil {
			detail.Sources = append(detail.Sources, i)
		}
		result.Segments = append(result.Segments, segment)
	}
	if reading && len(t.Segments) > 0 {
		result.Text = ""
	}
	return result
}

func (s Segment) validSubtitle() bool {
	return s.Start != nil && s.End != nil && *s.Start >= 0 && *s.End > *s.Start && strings.TrimSpace(s.Text) != ""
}

func (t Transcript) HasSubtitles() bool {
	return slices.ContainsFunc(t.Segments, Segment.validSubtitle)
}

func Export(job Job, t Transcript, format string) string {
	if format == "srt" || format == "txt" {
		var lines []string
		for _, s := range t.Segments {
			if strings.TrimSpace(s.Text) == "" {
				continue
			}
			if format == "srt" {
				if s.validSubtitle() {
					lines = append(lines, fmt.Sprintf("%d\n%s --> %s\n%s", len(lines)+1, Timestamp(*s.Start, true), Timestamp(*s.End, true), s.Text))
				}
			} else {
				lines = append(lines, s.Text)
			}
		}
		if format == "srt" {
			return strings.Join(lines, "\n\n") + "\n"
		}
		if len(lines) == 0 {
			return t.Text + "\n"
		}
		return strings.Join(lines, "\n") + "\n"
	}
	var paragraphs []Segment
	for _, s := range t.Segments {
		s.Text = strings.TrimSpace(s.Text)
		if s.Text == "" {
			continue
		}
		if len(paragraphs) > 0 {
			p := &paragraphs[len(paragraphs)-1]
			if p.Start != nil && p.End != nil && s.Start != nil && s.End != nil && *s.Start >= *p.Start && *s.Start-*p.End <= 2000 && max(*p.End, *s.End)-*p.Start <= 35000 && utf8.RuneCountInString(p.Text)+utf8.RuneCountInString(s.Text)+1 <= 240 {
				p.Text += " " + s.Text
				if *s.End > *p.End {
					p.End = s.End
				}
				continue
			}
		}
		paragraphs = append(paragraphs, s)
	}
	title := strings.TrimSuffix(job.Name, filepath.Ext(job.Name))
	var escaped strings.Builder
	for _, r := range title {
		if strings.ContainsRune("\\`*_[]#<>&", r) {
			escaped.WriteByte('\\')
		}
		escaped.WriteRune(r)
	}
	lines := []string{}
	for _, p := range paragraphs {
		if p.Start != nil {
			lines = append(lines, "**"+Timestamp(*p.Start, false)+"** "+p.Text)
		} else {
			lines = append(lines, p.Text)
		}
	}
	body := t.Text
	if len(lines) > 0 {
		body = strings.Join(lines, "\n\n")
	}
	return "# " + escaped.String() + "\n\n" + body + "\n"
}
