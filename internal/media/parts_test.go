package media

import (
	"bytes"
	"strings"
	"testing"

	"local/lecturewave/internal/lecture"
)

func TestSplitTrackBoundaries(t *testing.T) {
	for _, size := range []int64{0, 1, -1, FrameBytes + 1, 13 * 3600 * 6000} {
		if _, err := SplitTrack(size); err == nil {
			t.Error("accepted invalid file size", size)
		}
	}
	for _, frames := range []int64{1, FramesPerPart, FramesPerPart + 1, 2*FramesPerPart - 1, 2 * FramesPerPart, 1200000} {
		parts, err := SplitTrack(frames * FrameBytes)
		if err != nil {
			t.Fatal(err)
		}
		var last int64
		for _, part := range parts {
			if part.start != last || part.end <= part.start || part.end-part.start > FramesPerPart {
				t.Fatal("gap, overlap or excessive duration", part)
			}
			last = part.end
		}
		if last != frames {
			t.Fatal("missing tail")
		}
	}
	if _, err := (Part{0, 1}).Read(bytes.NewReader(make([]byte, FrameBytes))); err == nil {
		t.Fatal("accepted malformed MP3")
	}
}

func TestJoinKeepsUntimedTextAndSilence(t *testing.T) {
	progress := Progress{Results: []lecture.Transcript{{Text: "无时间"}, {}, {Text: "有时间", Segments: []lecture.Segment{{Start: new(int64(0)), End: new(int64(150)), Text: "有时间"}}}}}
	tr := progress.Join([]Part{{start: 0, end: 200}, {start: 200, end: 400}, {start: 400, end: 600}})
	if len(tr.Segments) != 2 || tr.Segments[0].Start != nil || *tr.Segments[1].Start != 14400 || !strings.Contains(lecture.Export(lecture.Job{}, tr, "txt"), "无时间") {
		t.Fatal("mixed results lost untimed text or skipped silence in offset")
	}
}
