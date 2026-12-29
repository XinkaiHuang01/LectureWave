package lecture

import "testing"

func TestSRTValidIntervals(t *testing.T) {
	negative, zero, one, two := int64(-1), int64(0), int64(1), int64(2)
	tr := Transcript{Segments: []Segment{
		{&zero, &one, "甲"},
		{&negative, &one, "负数"},
		{&two, &one, "倒序"},
		{&one, &one, "零时长"},
		{nil, &one, "缺起点"},
		{&one, nil, "缺终点"},
		{&one, &two, " "},
		{&one, &two, "乙"},
	}}
	want := "1\n00:00:00,000 --> 00:00:00,001\n甲\n\n2\n00:00:00,001 --> 00:00:00,002\n乙\n"
	if got := Export(Job{}, tr, "srt"); got != want {
		t.Fatalf("unexpected SRT: %q", got)
	}
	if issue := tr.SubtitleIssue(); issue != "" {
		t.Fatalf("partly valid transcript incorrectly skipped: %s", issue)
	}
}

func TestSubtitleIssues(t *testing.T) {
	negative, zero, one := int64(-1), int64(0), int64(1)
	for _, tc := range []struct {
		segment Segment
		want    string
	}{
		{Segment{&zero, &one, "  "}, "原稿没有非空字幕文本"},
		{Segment{nil, nil, "甲"}, "缺少起止时间"},
		{Segment{nil, &one, "乙"}, "缺少开始时间"},
		{Segment{&zero, nil, "丙"}, "缺少结束时间"},
		{Segment{&negative, &one, "丁"}, "开始时间为负数"},
		{Segment{&one, &one, "戊"}, "起止时间相同"},
		{Segment{&one, &zero, "己"}, "结束时间早于开始时间"},
	} {
		tr := Transcript{Segments: []Segment{tc.segment, tc.segment}}
		if got := tr.SubtitleIssue(); got != tc.want {
			t.Errorf("%+v: got %q, want %q", tc.segment, got, tc.want)
		}
	}
	if got := (Transcript{Text: "全文"}).SubtitleIssue(); got != "原稿只有全文，缺少分句时间" {
		t.Fatalf("text-only issue = %q", got)
	}
}
