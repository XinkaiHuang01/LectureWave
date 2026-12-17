package main

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	db, e := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: src}).String()+"?mode=ro")
	if e != nil {
		t.Fatal(e)
	}
	s, e := get[Settings](db, "settings", 2)
	db.Close()
	if e != nil || s.APIKey == "" {
		t.Fatal("no saved test connection")
	}
	s, e = mergeSettings(s, s)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	root := t.TempDir()
	path, e := filepath.Abs("qa/synthetic.m4a")
	if e != nil {
		t.Fatal(e)
	}
	a := &App{root: root, ctx: ctx}
	job := Job{ID: "e9ccb2d1-25e3-4382-ae4d-8842b5b5a114", SourcePath: path}
	audio, duration, e := a.extract(ctx, job)
	if e != nil || duration > 10 {
		t.Fatalf("synthetic source: %.1fs %v", duration, e)
	}
	remote, e := uploadAudio(ctx, s, job.ID, audio)
	if e != nil {
		t.Fatal(e)
	}
	job.CloudID, e = submitAudio(ctx, s, remote, nil)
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
			state, transcript, message, e := pollAudio(ctx, s, job)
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
