package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestProofreadResumeAfterMalformedBatch(t *testing.T) {
	db, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := &App{db: db, ctx: t.Context(), key: "offline-test", running: map[string]context.CancelFunc{}}
	d := Desktop{app}
	job := Job{ID: "12345678-1234-1234-1234-123456789abc", State: "done"}
	tr := Transcript{Segments: make([]Segment, 51)}
	for i := range tr.Segments {
		tr.Segments[i].Text = "这是上下文。"
	}
	tr.Segments[0].Text = "研究根轨记。"
	tr.Segments[50].Text = "画出根轨记和零店。"
	if err := put(db, "jobs", job.ID, job); err != nil {
		t.Fatal(err)
	}
	if err := put(db, "transcripts", job.ID, tr); err != nil {
		t.Fatal(err)
	}
	old := cloudHTTP
	defer func() { cloudHTTP = old }()
	calls := 0
	cloudHTTP = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		var req struct{ Messages []struct{ Content string } }
		var payload struct {
			Segments         []IndexedSegment
			KnownCorrections []GlossaryEntry
			Context          []IndexedSegment
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) != 2 || json.Unmarshal([]byte(req.Messages[1].Content), &payload) != nil || len(payload.Segments) == 0 {
			t.Error("missing model input")
			return jsonResponse(400, `{}`), nil
		}
		calls++
		if req.Messages[0].Content != proofreadPrompt {
			t.Error("unexpected system prompt")
		}
		var reply string
		switch calls {
		case 1:
			if len(payload.Segments) != 50 {
				t.Errorf("unexpected first batch: %d", len(payload.Segments))
			}
			// Context-only ID 50 must not be accepted here.
			reply = `{"edits":[{"id":0,"from":"根轨记","to":"根轨迹"},{"id":50,"from":"零店","to":"零件"}]}`
		case 2, 3:
			if len(payload.Context) != 3 || payload.Context[0].ID != 47 || payload.Context[2].ID != 49 {
				t.Errorf("unexpected batch context: %+v", payload.Context)
			}
			if payload.Segments[0].ID != 50 || !slices.Equal(payload.KnownCorrections, []GlossaryEntry{{"根轨记", "根轨迹"}}) {
				t.Errorf("unexpected resumed batch: %+v", payload)
			}
			reply = `{"edits":null}`
			if calls == 3 {
				// The conflict spans both batches. The unrelated edit must survive.
				reply = `{"edits":[{"id":50,"from":"根轨记","to":"根轨集"},{"id":50,"from":"零店","to":"零点"}]}`
			}
		default:
			t.Error("unexpected extra model call")
			return jsonResponse(400, `{}`), nil
		}
		return jsonResponse(200, `{"choices":[{"finish_reason":"stop","message":{"content":`+mustJSON(reply)+`}}]}`), nil
	})}
	run := func() Cache {
		t.Helper()
		if _, err := d.Request(t.Context(), "jobs/"+job.ID+"/editing", "POST", []byte(`{"correction":true}`)); err != nil {
			t.Fatal(err)
		}
		app.wg.Wait()
		cache, err := get[Cache](db, "transcript_edits", job.ID)
		if err != nil {
			t.Fatal(err)
		}
		return cache
	}
	if c := run(); c.Done || c.Enabled || c.Error == "" || c.Next != 1 || len(c.Proposals) != 1 || len(c.Replacements) != 0 {
		t.Fatalf("unexpected failed batch state: %+v", c)
	}
	if c := run(); !c.Done || !c.Enabled || c.Error != "" || c.Next != 2 || calls != 3 || len(c.Proposals) != 0 || len(c.Replacements) != 1 || c.Replacements[50] != "画出根轨记和零点。" {
		t.Fatalf("unexpected resumed state: %+v", c)
	}
}

func TestProofreadResponseSafety(t *testing.T) {
	const valid = `{"edits":[{"id":0,"from":"正玄波","to":"正弦波"}],"fillers":[]}`
	for _, tc := range []struct {
		name, finish, body string
		usable, rerun      bool
	}{
		{"empty", "stop", `{"edits":[]}`, true, false},
		{"literal", "stop", valid, true, false},
		{"single-fence", "stop", "\x60\x60\x60json\n" + valid + "\n\x60\x60\x60", true, false},
		{"truncated", "length", valid, false, false},
		{"filtered", "content_filter", valid, false, false},
		{"missing-finish", "", valid, false, false},
		{"commentary", "stop", "解释\n" + valid, false, false},
		{"invalid-entry", "stop", `{"edits":[null]}`, false, false},
		{"missing-target", "stop", `{"edits":[{"id":0,"from":"正玄波"}]}`, false, false},
		{"invalid-filler", "stop", `{"edits":[],"fillers":[{}]}`, false, false},
		{"too-many", "stop", `{"edits":[` + strings.Repeat(`{"id":0,"from":"正玄波","to":"正弦波"},`, 30) + `{"id":0,"from":"正玄波","to":"正弦波"}]}`, false, false},
		{"rerun-error", "length", valid, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := openStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			app := &App{db: db, ctx: t.Context(), key: "offline", running: map[string]context.CancelFunc{}}
			d := Desktop{app}
			job := Job{ID: "01234567-1234-1234-1234-123456789abc", State: "done"}
			tr := Transcript{Segments: []Segment{{Text: "画出正玄波。"}}}
			if err = put(db, "jobs", job.ID, job); err != nil {
				t.Fatal(err)
			}
			if err = put(db, "transcripts", job.ID, tr); err != nil {
				t.Fatal(err)
			}
			request := `{"correction":true}`
			if tc.rerun {
				request = `{"rerun":true}`
				if err = put(db, "transcript_edits", job.ID, Cache{Enabled: true, Done: true, Total: 1, Next: 1, Replacements: map[int]string{0: "上次结果。"}}); err != nil {
					t.Fatal(err)
				}
			}
			old := cloudHTTP
			defer func() { cloudHTTP = old }()
			calls := 0
			cloudHTTP = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				var req struct {
					Model    string
					Tokens   int                   `json:"max_tokens"`
					Thinking *bool                 `json:"enable_thinking"`
					Format   struct{ Type string } `json:"response_format"`
				}
				if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != defaultModel || req.Tokens != 3600 || req.Thinking == nil || *req.Thinking || req.Format.Type != "json_object" {
					t.Error("unexpected generation settings")
				}
				return jsonResponse(200, `{"choices":[{"finish_reason":`+mustJSON(tc.finish)+`,"message":{"content":`+mustJSON(tc.body)+`}}]}`), nil
			})}
			if _, err = d.Request(t.Context(), "jobs/"+job.ID+"/editing", "POST", []byte(request)); err != nil {
				t.Fatal(err)
			}
			app.wg.Wait()
			c, err := get[Cache](db, "transcript_edits", job.ID)
			if err != nil || calls != 1 {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
			if tc.rerun {
				if !c.Done || !c.Enabled || c.Error == "" || c.Previous != nil || c.Replacements[0] != "上次结果。" {
					t.Fatalf("lost previous result: %+v", c)
				}
			} else if tc.usable {
				if !c.Done || !c.Enabled || c.Error != "" || c.Next != 1 || (tc.name != "empty" && c.Replacements[0] != "画出正弦波。") {
					t.Fatalf("valid result lost: %+v", c)
				}
			} else if c.Done || c.Enabled || c.Error == "" || c.Next != 0 || len(c.Proposals) > 0 || len(c.Replacements) > 0 {
				t.Fatalf("invalid result advanced: %+v", c)
			}
		})
	}
}
