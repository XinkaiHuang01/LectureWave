package lecture

import (
	"slices"
	"strings"
)

const MissingTranscript = "缺少原稿"

// A single usable cue makes the entire document exportable. Only diagnose
// a skipped document, and report each distinct problem once in source order.
func (t Transcript) SubtitleIssue() string {
	if t.HasSubtitles() {
		return ""
	}
	var issues []string
	for _, s := range t.Segments {
		if strings.TrimSpace(s.Text) == "" {
			continue
		}
		var issue string
		switch {
		case s.Start == nil && s.End == nil:
			issue = "缺少起止时间"
		case s.Start == nil:
			issue = "缺少开始时间"
		case s.End == nil:
			issue = "缺少结束时间"
		case *s.Start < 0:
			issue = "开始时间为负数"
		case *s.End < *s.Start:
			issue = "结束时间早于开始时间"
		case *s.End == *s.Start:
			issue = "起止时间相同"
		}
		if !slices.Contains(issues, issue) {
			issues = append(issues, issue)
		}
	}
	if len(issues) > 0 {
		return strings.Join(issues, "、")
	}
	if strings.TrimSpace(t.Text) != "" {
		return "原稿只有全文，缺少分句时间"
	}
	return "原稿没有非空字幕文本"
}
