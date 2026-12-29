package app

import (
	"maps"
	"net/http"
	"testing"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/provider"
)

func TestReviewRepeatedTermsAfterLastBatch(t *testing.T) {
	calls := 0
	app, settings := recoveryApp(t, func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		calls++
		content := `{"edits":[]}`
		if calls == 2 {
			content = `{"edits":[{"id":50,"from":"特征直","to":"特征值"}]}`
		}
		return jsonResponse(200, `{"choices":[{"finish_reason":"stop","message":{"content":`+provider.MustJSON(content)+`}}]}`), nil
	})
	job := lecture.Job{ID: "12345678-1234-1234-1234-123456789abc", State: "done", Terms: []string{"特征值"}}
	tr := lecture.Transcript{Segments: make([]lecture.Segment, 51)}
	for i := range tr.Segments {
		tr.Segments[i].Text = "继续看下一题。"
	}
	tr.Segments[0].Text = "计算特征直，再计算特征直。"
	tr.Segments[1].Text = "计算特征直，再比较特征直。"
	tr.Segments[2].Text = "原话是“计算特征直”。"
	tr.Segments[50].Text = "先计算特征直，然后作图。"
	if err := put(app.db, "transcript_edits", job.ID, lecture.Cache{Total: 2, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	app.wg.Add(1)
	app.proofreading(app.ctx, func() {}, job, tr, settings.LLM)
	cache, err := get[lecture.Cache](app.db, "transcript_edits", job.ID)
	want := map[int]string{0: "计算特征值，再计算特征值。", 50: "先计算特征值，然后作图。"}
	if err != nil || calls != 2 || !cache.Done || !maps.Equal(cache.Replacements, want) {
		t.Fatalf("expected one local pass after two requests, got %d calls and %+v (%v)", calls, cache, err)
	}
}
