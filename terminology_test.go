package main

import (
	"maps"
	"net/http"
	"testing"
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
		return jsonResponse(200, `{"choices":[{"finish_reason":"stop","message":{"content":`+mustJSON(content)+`}}]}`), nil
	})
	job := Job{ID: "12345678-1234-1234-1234-123456789abc", State: "done", Terms: []string{"特征值"}}
	tr := Transcript{Segments: make([]Segment, 51)}
	for i := range tr.Segments {
		tr.Segments[i].Text = "继续看下一题。"
	}
	tr.Segments[0].Text = "计算特征直，再计算特征直。"
	tr.Segments[1].Text = "计算特征直，再比较特征直。"
	tr.Segments[2].Text = "原话是“计算特征直”。"
	tr.Segments[50].Text = "先计算特征直，然后作图。"
	if err := put(app.db, "transcript_edits", job.ID, Cache{Total: 2, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	app.wg.Add(1)
	app.proofreading(app.ctx, func() {}, job, tr, settings)
	cache, err := get[Cache](app.db, "transcript_edits", job.ID)
	want := map[int]string{0: "计算特征值，再计算特征值。", 50: "先计算特征值，然后作图。"}
	if err != nil || calls != 2 || !cache.Done || !maps.Equal(cache.Replacements, want) {
		t.Fatalf("expected one local pass after two requests, got %d calls and %+v (%v)", calls, cache, err)
	}
}

func TestReviewRepeatedTermsRequiresCorroboration(t *testing.T) {
	terms := []GlossaryEntry{{"特征直", "特征值"}}
	for _, tc := range []struct {
		name      string
		original  []string
		protected []string
		want      bool
	}{
		{"one example alone", nil, nil, false},
		{"one original", []string{"特征值。"}, nil, false},
		{"two originals", []string{"找出特征值。", "已知特征值。"}, nil, true},
		{"glossary", nil, []string{"特征值"}, true},
		{"protected phrase", nil, []string{"特征值", "计算特征直"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := Transcript{Segments: []Segment{{Text: "计算特征直。"}, {Text: "计算特征直以后作图。"}}}
			for _, text := range tc.original {
				tr.Segments = append(tr.Segments, Segment{Text: text})
			}
			changes := map[int]string{0: "计算特征值。"}
			reviewRepeatedTerms(tr, Job{Terms: tc.protected}, terms, nil, changes)
			if got, ok := changes[1]; ok != tc.want || ok && got != "计算特征值以后作图。" {
				t.Fatalf("unexpected propagation: %v", changes)
			}
		})
	}
}

func TestReviewRepeatedTermsKeepsDisputedAndProtectedText(t *testing.T) {
	type pair struct{ from, to string }
	for _, tc := range []pair{{"系数不变", "系数改变"}, {"数量二", "数量三"}, {"正反馈", "负反馈"}, {"甲乙", "甲乙丙"}, {"符号A", "符号B"}} {
		tr := Transcript{Segments: []Segment{{Text: "写出" + tc.from}, {Text: "再次写出" + tc.from}}}
		changes := map[int]string{0: "写出" + tc.to}
		reviewRepeatedTerms(tr, Job{Terms: []string{tc.to}}, []GlossaryEntry{{tc.from, tc.to}}, nil, changes)
		if len(changes) != 1 {
			t.Errorf("changed mathematical or protected language: %v", changes)
		}
	}
	tr := Transcript{Segments: []Segment{
		{Text: "计算特征直。"}, {Text: "求出极店。"}, {Text: "计算特征直，求出极店。"},
		{Text: "计算特征直。"}, {Text: "求出极店。"}, {Text: "《计算特征直》"},
	}}
	changes := map[int]string{0: "计算特征值。", 1: "求出极点。", 4: "已有更改。"}
	want := maps.Clone(changes)
	job := Job{Terms: []string{"特征值", "极点"}}
	id := 3
	reviewRepeatedTerms(tr, job, []GlossaryEntry{{"特征直", "特征值"}, {"极店", "极点"}}, []Edit{{ID: &id}}, changes)
	if !maps.Equal(changes, want) {
		t.Fatalf("changed competing, proposed, corrected or quoted text: %+v", changes)
	}
}
