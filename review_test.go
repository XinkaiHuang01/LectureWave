package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestRestoreInterruptedRecheck(t *testing.T) {
	db, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := &App{db: db, ctx: t.Context()}
	d := Desktop{a}
	id := "12345678-1234-1234-1234-123456789abc"
	if err := put(db, "jobs", id, Job{ID: id, State: "done"}); err != nil {
		t.Fatal(err)
	}
	if err := put(db, "transcripts", id, Transcript{Segments: []Segment{{Text: "原文。"}}}); err != nil {
		t.Fatal(err)
	}
	prior := Cache{Done: true, Enabled: true, Next: 2, Total: 2, Replacements: map[int]string{0: "校对稿。"}}
	if err := put(db, "transcript_edits", id, Cache{Previous: &prior, Enabled: true, Next: 1, Total: 2}); err != nil {
		t.Fatal(err)
	}
	restore := func() error {
		_, e := d.Request(t.Context(), "jobs/"+id+"/editing", "POST", []byte(`{"restore":true}`))
		return e
	}
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	current, err := get[Cache](db, "transcript_edits", id)
	if err != nil || !current.Done || !current.Enabled || current.Previous != nil || current.Replacements[0] != "校对稿。" {
		t.Fatal("completed correction was not restored")
	}
	if restore() == nil {
		t.Fatal("stale restore unexpectedly accepted")
	}
}

func TestReviewUsesVisibleIndexes(t *testing.T) {
	db, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := &App{db: db}
	d := Desktop{a}
	id := "12345678-1234-1234-1234-123456789abc"
	tr := Transcript{Segments: []Segment{{Text: "嗯。"}, {Text: "改变前。"}, {Text: "保留。"}}}
	if err := put(db, "jobs", id, Job{ID: id, State: "done"}); err != nil {
		t.Fatal(err)
	}
	if err := put(db, "transcripts", id, tr); err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{true, false} {
		cache := Cache{Enabled: enabled, Done: true, Replacements: map[int]string{1: "改变后。"}}
		if err := put(db, "transcript_edits", id, cache); err != nil {
			t.Fatal(err)
		}
		result, err := d.Request(t.Context(), "jobs/"+id+"/result?view=1", "GET", nil)
		if err != nil {
			t.Fatal(err)
		}
		view := result.(map[string]any)
		originals, _ := view["originals"].(map[int]string)
		segments := view["segments"].([]Segment)
		if enabled && (len(originals) != 1 || originals[0] != "改变前。" || len(segments) != 2 || segments[0].Text != "改变后。") {
			t.Fatal("misaligned original line")
		}
		if !enabled && (len(originals) != 0 || len(segments) != 3 || segments[1].Text != "改变前。") {
			t.Fatal("original view changed")
		}
	}
}

func TestTextOnlyCorrectionAndBatch(t *testing.T) {
	calls := 0
	a, _ := recoveryApp(t, func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		var input struct{ Messages []struct{ Content string } }
		var payload struct{ Segments []IndexedSegment }
		if json.NewDecoder(r.Body).Decode(&input) != nil || len(input.Messages) != 2 || json.Unmarshal([]byte(input.Messages[1].Content), &payload) != nil || len(payload.Segments) == 0 {
			t.Error("missing plain text")
			return jsonResponse(400, "{}"), nil
		}
		calls++
		reply := mustJSON(map[string]any{"edits": []map[string]any{{"id": payload.Segments[0].ID, "from": "根轨记", "to": "根轨迹"}}})
		return jsonResponse(200, `{"choices":[{"finish_reason":"stop","message":{"content":`+mustJSON(reply)+`}}]}`), nil
	})
	d := Desktop{a}
	id := "12345678-1234-1234-1234-000000123456"
	raw := "讨论根轨记。\n没有时间戳。"
	if err := put(a.db, "jobs", id, Job{ID: id, State: "done"}); err != nil {
		t.Fatal(err)
	}
	if err := put(a.db, "transcripts", id, Transcript{Text: raw}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Request(t.Context(), "jobs/editing", "POST", []byte(mustJSON(map[string]any{"ids": []string{id}})))
	if err != nil {
		t.Fatal(err)
	}
	a.wg.Wait()
	if result.(map[string]any)["started"] != 1 || calls != 1 {
		t.Fatalf("text-only batch: %+v calls=%d", result, calls)
	}
	view, err := d.Request(t.Context(), "jobs/"+id+"/result?view=1", "GET", nil)
	if err != nil {
		t.Fatal(err)
	}
	segments := view.(map[string]any)["segments"].([]Segment)
	if len(segments) == 0 || !strings.Contains(segments[0].Text, "根轨迹") {
		t.Fatal("corrected sentence unavailable")
	}
	for _, s := range segments {
		if s.Start != nil || s.End != nil {
			t.Fatal("fabricated timestamps")
		}
	}
	original, err := get[Transcript](a.db, "transcripts", id)
	if err != nil || original.Text != raw || len(original.Segments) != 0 || original.hasSubtitles() || document(Job{}, original, "txt") != raw+"\n" {
		t.Fatal("original text or subtitle state changed")
	}
}

func TestLongUntimedReviewPreservesInput(t *testing.T) {
	raw := strings.Repeat("术语📝", 600) + "。\n" + strings.Repeat("字", 5000)
	view := reviewableTranscript(Transcript{Text: raw})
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
	if len(reviewableTranscript(Transcript{Text: " \n\t "}).Segments) != 0 {
		t.Fatal("empty text must not trigger a model request")
	}
}

func TestInterruptedBatchKeepsEachDocumentProgress(t *testing.T) {
	var mu sync.Mutex
	calls := map[string]int{}
	a, _ := recoveryApp(t, func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		var input struct{ Messages []struct{ Content string } }
		var payload struct {
			Course   string
			Segments []IndexedSegment
		}
		if json.NewDecoder(r.Body).Decode(&input) != nil || len(input.Messages) != 2 || json.Unmarshal([]byte(input.Messages[1].Content), &payload) != nil || len(payload.Segments) == 0 {
			t.Error("bad request")
			return jsonResponse(400, "{}"), nil
		}
		id := payload.Segments[0].ID
		key := payload.Course
		if id == 50 {
			key += "-second"
		}
		mu.Lock()
		calls[key]++
		n := calls[key]
		mu.Unlock()
		if key == "long-second" && n == 1 {
			return jsonResponse(503, "{}"), nil
		}
		body := mustJSON(map[string]any{"edits": []map[string]any{{"id": id, "from": "根轨记", "to": "根轨迹"}}})
		return jsonResponse(200, `{"choices":[{"finish_reason":"stop","message":{"content":`+mustJSON(body)+`}}]}`), nil
	})
	ids := []string{"11111111-1234-1234-1234-123456789abc", "22222222-1234-1234-1234-123456789abc", "33333333-1234-1234-1234-123456789abc"}
	for i, course := range []string{"short", "long", "pending"} {
		j := Job{ID: ids[i], State: "done", Course: course}
		if i == 2 {
			j.State = "uncertain"
		}
		if err := put(a.db, "jobs", j.ID, j); err != nil {
			t.Fatal(err)
		}
		tr := Transcript{Segments: []Segment{{Text: "讨论根轨记。"}}}
		if i == 1 {
			for len(tr.Segments) < 51 {
				tr.Segments = append(tr.Segments, tr.Segments[0])
			}
		}
		if err := put(a.db, "transcripts", j.ID, tr); err != nil {
			t.Fatal(err)
		}
	}
	run := func(started, done int) {
		d := Desktop{a}
		result, err := d.Request(t.Context(), "jobs/editing", "POST", []byte(mustJSON(map[string]any{"ids": append(ids, ids[0])})))
		if err != nil {
			t.Fatal(err)
		}
		a.wg.Wait()
		stats := result.(map[string]any)
		if stats["started"] != started || stats["alreadyDone"] != done || stats["skipped"] != 1 {
			t.Fatalf("bad summary %+v", stats)
		}
		t.Logf("started=%d done=%d skipped=1 calls=%v", started, done, calls)
	}
	run(2, 0)
	short, _ := get[Cache](a.db, "transcript_edits", ids[0])
	long, _ := get[Cache](a.db, "transcript_edits", ids[1])
	if !short.Done || long.Done || long.Next != 1 || long.Error == "" || len(long.Proposals) != 1 {
		t.Fatalf("lost partial state: %+v %+v", short, long)
	}
	run(1, 1)
	long, _ = get[Cache](a.db, "transcript_edits", ids[1])
	if calls["short"] != 1 || calls["long"] != 1 || calls["long-second"] != 2 || len(calls) != 3 || !long.Done || long.Next != 2 || len(long.Replacements) != 2 {
		t.Fatalf("unexpected repeated calls or lost changes: %v %+v", calls, long)
	}
}
