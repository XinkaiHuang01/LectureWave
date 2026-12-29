package provider

import (
	"fmt"
	"testing"
)

func TestDirectTimestampValidation(t *testing.T) {
	for i, seg := range []speechSegment{{Text: "a"}, {Text: "b", Start: new(0.5), End: new(-1.)}, {Text: "c", Start: new(0.5), End: new(0.4)}, {Text: "d", Start: new(0.), End: new(0.)}} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			got := speechResult("", secondsToSegments([]speechSegment{seg}))
			if got.Text == "" || got.HasSubtitles() || got.Segments[0].Start != nil {
				t.Fatal("invalid subtitle inferred")
			}
		})
	}
}
