package app

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo"

	"local/lecturewave/internal/lecture"
)

func TestExportWithStaleSubtitleFlags(t *testing.T) {
	root := t.TempDir()
	batch := filepath.Join(root, "batch")
	if err := os.Mkdir(batch, 0700); err != nil {
		t.Fatal(err)
	}
	valid := lecture.Job{ID: "11111111-1234-1234-1234-123456789abc", Name: "甲.mp4", State: "done"}
	untimed := lecture.Job{ID: "22222222-1234-1234-1234-123456789abc", Name: "乙.mp4", State: "done", Subtitles: true}
	missing := lecture.Job{ID: "33333333-1234-1234-1234-123456789abc", Name: "丙.mp4", State: "done", Subtitles: true}
	start, mid, end := int64(0), int64(1000), int64(2500)
	db, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range []lecture.Job{valid, untimed, missing} {
		if err := put(db, "jobs", j.ID, j); err != nil {
			t.Fatal(err)
		}
	}
	if err := put(db, "transcripts", valid.ID, lecture.Transcript{Segments: []lecture.Segment{
		{Start: &start, End: &mid, Text: "嗯。"}, {Start: &mid, End: &end, Text: "这是原句。"},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := put(db, "transcripts", untimed.ID, lecture.Transcript{Segments: []lecture.Segment{
		{Start: &end, End: &mid, Text: "倒序"}, {Text: "无时间"},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := put(db, "transcript_edits", valid.ID, lecture.Cache{Enabled: true, Done: true, Next: 1, Total: 1, Replacements: map[int]string{1: "这是纠错稿。"}}); err != nil {
		t.Fatal(err)
	}
	if err := put(db, "app_meta", lastExportDirKey, root); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	oldSave, oldOpen := saveDialog, openDialog
	defer func() { saveDialog, openDialog = oldSave, oldOpen }()
	single := filepath.Join(root, "single.srt")
	saveDialog = func(mygo.SaveDialogOptions) (string, error) { return single, nil }
	openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{batch}, nil }
	db, err = openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	d := Desktop{app: &App{db: db, ctx: t.Context()}}
	issues := map[string]string{valid.ID: "", untimed.ID: "结束时间早于开始时间、缺少起止时间", missing.ID: "缺少原稿"}
	for range 2 {
		items, err := d.app.records()
		if err != nil {
			t.Fatal(err)
		}
		for _, j := range items {
			if j.Subtitles != (j.ID == valid.ID) || j.SubtitleIssue != issues[j.ID] {
				t.Errorf("incorrect subtitle availability for %s: %q", j.Name, j.SubtitleIssue)
			}
		}
	}
	if ok, err := d.Export(t.Context(), valid.ID, "srt"); err != nil || !ok {
		t.Fatal("single export", err)
	}
	if ok, err := d.Export(t.Context(), untimed.ID, "srt"); err == nil || ok || !strings.Contains(err.Error(), issues[untimed.ID]) {
		t.Fatal("single export allowed invalid timestamps")
	}
	res, err := d.ExportBatch(t.Context(), []string{valid.ID, valid.ID, untimed.ID, missing.ID, untimed.ID}, "srt")
	if err != nil || res.Exported != 1 || res.SkippedNoSubtitles != 2 {
		t.Fatal("batch export did not use actual intervals", err)
	}
	wantSkips := []exportSkip{{untimed.ID, untimed.Name, issues[untimed.ID]}, {missing.ID, missing.Name, issues[missing.ID]}}
	if got := res.Skipped; !slices.Equal(got, wantSkips) {
		t.Fatalf("skip details = %+v, want %+v", got, wantSkips)
	}
	if _, err := d.ExportBatch(t.Context(), []string{untimed.ID, missing.ID}, "srt"); err == nil || !strings.Contains(err.Error(), "没有可导出的 SRT 字幕") {
		t.Fatal("no explanation for an empty SRT selection")
	}
	files, err := os.ReadDir(batch)
	if err != nil || len(files) != 1 {
		t.Fatal("duplicate or empty files", err)
	}
	want := "1\n00:00:00,000 --> 00:00:01,000\n嗯。\n\n2\n00:00:01,000 --> 00:00:02,500\n这是原句。\n"
	for _, path := range []string{single, filepath.Join(batch, "甲.srt")} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatal("lost original text, filler, or timing", err)
		}
	}
	// Both reading formats skip active corrections and missing originals.
	d.app.running = map[string]context.CancelFunc{valid.ID: func() {}}
	for _, format := range []string{"md", "txt"} {
		res, err = d.ExportBatch(t.Context(), []string{valid.ID, untimed.ID, missing.ID}, format)
		if err != nil || res.SkippedRunning != 1 || res.Exported != 1 {
			t.Fatal(format, res, err)
		}
		got := res.Skipped
		if len(got) != 2 || got[0].ID != valid.ID || got[0].Name != valid.Name || !strings.Contains(got[0].Reason, "纠错进行中") || got[1] != wantSkips[1] {
			t.Fatalf("%s skip details = %+v", format, got)
		}
	}
}

func TestReadingExportAndOriginal(t *testing.T) {
	root := t.TempDir()
	db, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := &App{db: db, ctx: t.Context(), running: map[string]context.CancelFunc{}}
	d := Desktop{app: a}
	id := "11111111-1234-1234-1234-123456789abc"
	job := lecture.Job{ID: id, State: "done", Name: "讲义.mp4"}
	x, y, z, w := int64(0), int64(500), int64(2500), int64(3700)
	raw := lecture.Transcript{Segments: []lecture.Segment{{Start: &x, End: &y, Text: "嗯。"}, {Start: &y, End: &z, Text: "呃，看看这个这个式子。"}, {Start: &z, End: &w, Text: "啊？"}}}
	cache := lecture.Cache{Enabled: true, Done: true, Replacements: map[int]string{1: "呃，看看这个这个公式。"}}
	for table, v := range map[string]any{"jobs": job, "transcripts": raw, "transcript_edits": cache, "app_meta": root} {
		k := id
		if table == "app_meta" {
			k = lastExportDirKey
		}
		if e := put(db, table, k, v); e != nil {
			t.Fatal(e)
		}
	}
	result, e := a.readTranscript(id)
	if e != nil {
		t.Fatal(e)
	}
	data := result.Shown
	segments := data.Segments
	if len(segments) != 2 || segments[0].Text != "看看这个公式。" || segments[1].Text != "啊？" || *segments[0].Start != y ||
		data.Originals[0] != raw.Segments[1].Text {
		t.Fatal("reading or visible index")
	}
	oldSave, oldOpen := saveDialog, openDialog
	defer func() { saveDialog, openDialog = oldSave, oldOpen }()
	single := filepath.Join(root, "one")
	saveDialog = func(mygo.SaveDialogOptions) (string, error) { return single, nil }
	for _, enabled := range []bool{true, false} {
		cache.Enabled = enabled
		if err := put(db, "transcript_edits", id, cache); err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{dir}, nil }
		for _, format := range []string{"md", "txt", "srt"} {
			want := lecture.Export(job, raw, format)
			if enabled && format == "txt" {
				want = "看看这个公式。\n啊？\n"
			}
			if enabled && format == "md" {
				want = "# 讲义\n\n**00:00:00** 看看这个公式。 啊？\n"
			}
			if ok, e := d.Export(t.Context(), id, format); !ok || e != nil {
				t.Fatal(e)
			}
			if res, e := d.ExportBatch(t.Context(), []string{id, id}, format); e != nil || res.Exported != 1 {
				t.Fatal(e, res)
			}
			for _, file := range []string{single, filepath.Join(dir, "讲义."+format)} {
				b, e := os.ReadFile(file)
				if e != nil || string(b) != want {
					t.Errorf("correction %v, %s: %q, want %q", enabled, format, b, want)
				}
			}
		}
	}
	original, e := get[lecture.Transcript](db, "transcripts", id)
	if e != nil || !reflect.DeepEqual(original, raw) {
		t.Fatal("modified source")
	}
	cache.Done = false
	cache.Enabled = true
	if e := put(db, "transcript_edits", id, cache); e != nil {
		t.Fatal(e)
	}
	a.running[id] = func() {}
	result, e = a.readTranscript(id)
	if e != nil || !reflect.DeepEqual(result.Shown.Segments, raw.Segments) {
		t.Fatalf("unfinished correction should still show the original transcript: %v, %v", result, e)
	}
	for _, format := range []string{"md", "txt"} {
		if _, err := d.Export(t.Context(), id, format); err == nil || !strings.Contains(err.Error(), "纠错") {
			t.Fatal("incomplete reading exported")
		}
		if _, err := d.ExportBatch(t.Context(), []string{id}, format); err == nil || !strings.Contains(err.Error(), "纠错") {
			t.Fatal("incomplete batch exported")
		}
	}
	if ok, e := d.Export(t.Context(), id, "srt"); e != nil || !ok {
		t.Fatal("blocked original subtitles")
	}
}
