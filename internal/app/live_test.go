package app

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/media"
	"local/lecturewave/internal/provider"
)

func TestLiveSyntheticAudio(t *testing.T) {
	if os.Getenv("LECTURE_WAVE_LIVE_QA") != "1" {
		t.Skip("live verification is opt-in")
	}
	legacy := os.Getenv("LECTURE_WAVE_DESKTOP_LEGACY")
	if legacy == "" {
		t.Fatal("set LECTURE_WAVE_DESKTOP_LEGACY to the source SQLite path")
	}
	src, e := filepath.Abs(legacy)
	if e != nil {
		t.Fatal(e)
	}
	db, e := sql.Open(sqliteDriver, (&url.URL{Scheme: "file", Path: src}).String()+"?mode=ro")
	if e != nil {
		t.Fatal(e)
	}
	old, e := get[legacySettings](db, "settings", 2)
	db.Close()
	if e != nil || old.APIKey == "" {
		t.Fatal("no saved test connection")
	}
	endpoint, e := provider.Normalize(provider.Speech, provider.Endpoint{Provider: provider.Bailian, Base: old.APIBase})
	s := provider.Service{Endpoint: endpoint, Key: old.APIKey}
	if e == nil {
		e = s.ValidateKey()
	}
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	root := t.TempDir()
	path, e := filepath.Abs("testdata/synthetic.m4a")
	if e != nil {
		t.Fatal(e)
	}
	job := lecture.Job{ID: "e9ccb2d1-25e3-4382-ae4d-8842b5b5a114", SourcePath: path}
	audio, duration, e := media.Extract(ctx, root, job, s.Direct())
	if e != nil || duration > 10 {
		t.Fatalf("synthetic source: %.1fs %v", duration, e)
	}
	remote, e := provider.UploadBailian(ctx, s, job.ID, audio)
	if e != nil {
		t.Fatal(e)
	}
	job.CloudID, e = provider.SubmitBailian(ctx, s, remote, nil)
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("Submitted %.1f seconds of synthetic audio.", duration)
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
			state, transcript, message, e := provider.PollBailian(ctx, s, job)
			if e != nil {
				t.Fatal(e)
			}
			switch state {
			case "done":
				if !strings.Contains(transcript.Text, "转写") || len(transcript.Segments) == 0 {
					t.Fatalf("unexpected synthetic transcript %q", transcript.Text)
				}
				t.Log("Synthetic test recognized and downloaded:", transcript.Text)
				return
			case "failed":
				t.Fatal(message)
			}
		}
	}
}

// Only run against an explicitly selected loopback server. Use the same
// queue, FFmpeg extraction and archive path as a desktop import.
func TestLocalSpeechServer(t *testing.T) {
	base := os.Getenv("LECTUREWAVE_LOCAL_ASR_QA")
	if base == "" {
		t.Skip("set LECTUREWAVE_LOCAL_ASR_QA to a local OpenAI-compatible Whisper server")
	}
	endpoint := provider.Endpoint{Provider: provider.Compatible, Base: base, Model: "whisper-1", Whisper: true}
	if !endpoint.Local() {
		t.Fatal("this integration test only permits loopback addresses")
	}
	root := t.TempDir()
	db, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	a := &App{db: db, ctx: ctx, root: root, vault: testCredentials{}, running: map[string]context.CancelFunc{}}
	if _, err = a.saveService(serviceInput{Role: provider.Speech, Endpoint: endpoint}); err != nil {
		t.Fatal(err)
	}
	var words string
	llm := os.Getenv("LECTUREWAVE_LOCAL_LLM_QA")
	if llm != "" {
		model := provider.Endpoint{Provider: provider.Compatible, Base: llm, Model: os.Getenv("LECTUREWAVE_LOCAL_LLM_MODEL")}
		if !model.Local() || model.Model == "" {
			t.Fatal("select a loopback server and set LECTUREWAVE_LOCAL_LLM_MODEL")
		}
		if _, err = a.saveService(serviceInput{Role: provider.Language, Endpoint: model, AutoFill: true}); err != nil {
			t.Fatal(err)
		}
		s := currentSettings(t, a)
		if _, err = provider.Check(ctx, provider.Language, s.LLM); err != nil {
			t.Fatal(err)
		}
		suggestions, err := provider.Suggest(ctx, s, map[string]string{"course": "语音识别与合成"})
		if err != nil || len(suggestions.Terms) == 0 {
			t.Fatal("expected generated speech terminology", err)
		}
		words = strings.Join(suggestions.Terms, "、")
		t.Log("Local model returned", len(suggestions.Terms), "terms")
	}
	j := fixtureJob(t, a, words)
	a.prepare(j, currentSettings(t, a))
	done := storedJob(t, a, j.ID)
	if done.State != "done" || !done.Subtitles {
		t.Fatalf("local recognition %s, %s", done.State, done.Message)
	}
	tr, err := get[lecture.Transcript](db, "transcripts", j.ID)
	if err != nil || strings.TrimSpace(tr.Text) == "" || !strings.Contains(lecture.Export(done, tr, "srt"), " --> ") {
		t.Fatal("missing transcript or cues", err)
	}
	t.Logf("Synthetic recording: %s", lecture.Export(done, tr, "srt"))
	if llm != "" {
		report, err := a.proofreadBatch([]string{j.ID})
		if err != nil || report.Started != 1 {
			t.Fatal("model correction", err)
		}
		a.wg.Wait()
		edited, err := get[lecture.Cache](db, "transcript_edits", j.ID)
		if err != nil || !edited.Done {
			t.Fatal("correction not complete", err, edited.Error)
		}
		t.Log("Local proofread batches completed", edited.Next)
	}
}
