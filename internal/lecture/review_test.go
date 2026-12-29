package lecture

import (
	"strings"
	"testing"
)

func TestLongUntimedReviewPreservesInput(t *testing.T) {
	raw := strings.Repeat("术语📝", 600) + "。\n" + strings.Repeat("字", 5000)
	view := ForReview(Transcript{Text: raw})
	var merged strings.Builder
	for _, segment := range view.Segments {
		if len([]rune(segment.Text)) > 2400 || segment.Start != nil || segment.End != nil {
			t.Fatal("invalid untimed review segment")
		}
		merged.WriteString(segment.Text)
	}
	if merged.String() != raw || len(view.Segments) < 3 || !strings.HasSuffix(view.Segments[0].Text, "。\n") {
		t.Fatal("unicode text lost or sentence boundary ignored")
	}
	if len(ForReview(Transcript{Text: " \n\t "}).Segments) != 0 {
		t.Fatal("empty text must not trigger a model request")
	}
}
