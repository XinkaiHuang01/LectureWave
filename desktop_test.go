package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func jsonResponse(status int, content string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(content))}
}
func TestDesktopWorkflow(t *testing.T) {
	root := t.TempDir()
	db, e := openStore(root)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Cloud polling validates the key format even with the local transport.
	mockKey := "sk-" + strings.Repeat("x", 6)
	a := &App{db: db, root: root, key: mockKey, ctx: ctx, cancel: cancel, running: map[string]context.CancelFunc{}, wake: make(chan struct{}, 1)}
	d := Desktop{a}
	enabled := true
	if e = put(db, "settings", 2, Settings{APIBase: defaultBase, SuggestionModel: defaultModel, AutoFill: &enabled}); e != nil {
		t.Fatal(e)
	}
	oldHTTP := cloudHTTP
	defer func() { cloudHTTP = oldHTTP }()
	replies := []string{}
	suggestions, submissions, corrections := 0, 0, 0
	wantTerms := []string{"数字控制器", "根轨迹"}
	cloudHTTP = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		replies = append(replies, r.URL.Path)
		switch r.URL.Path {
		case "/api/v1/uploads":
			if r.Header.Get("Authorization") != "Bearer "+mockKey {
				t.Error("bad authorization")
			}
			return jsonResponse(200, `{"data":{"upload_host":"https://sample.oss-cn-beijing.aliyuncs.com","upload_dir":"sample","oss_access_key_id":"id","signature":"sig","policy":"private","x_oss_object_acl":"private","x_oss_forbid_overwrite":true,"max_file_size_mb":5}}`), nil
		case "", "/":
			if r.Header.Get("Authorization") != "" {
				t.Error("API Key forwarded to storage")
			}
			if err := r.ParseMultipartForm(8 << 20); err != nil {
				t.Error(err)
				return jsonResponse(400, `{}`), nil
			}
			defer r.MultipartForm.RemoveAll()
			audio, _, err := r.FormFile("file")
			if err != nil || r.FormValue("x-oss-object-acl") != "private" {
				t.Error("missing private MP3")
			}
			if audio != nil {
				defer audio.Close()
				fragment, _ := io.ReadAll(audio)
				if len(fragment) < 300 {
					t.Error("audio too small")
				}
			}
			return jsonResponse(200, `{}`), nil
		case "/api/v1/services/audio/asr/transcription":
			submissions++
			if r.Header.Get("X-DashScope-Async") != "enable" {
				t.Error("missing async")
			}
			var input struct {
				Model      string
				Parameters struct{ Vocabulary map[string]int }
			}
			want := map[string]int{"数字控制器": 4, "根轨迹": 4}
			if json.NewDecoder(r.Body).Decode(&input) != nil || input.Model != "fun-asr" || !maps.Equal(input.Parameters.Vocabulary, want) {
				t.Error("wrong ASR request")
			}
			return jsonResponse(200, `{"output":{"task_id":"12345678-1234-1234-1234-123456789abc"}}`), nil
		case "/api/v1/tasks/12345678-1234-1234-1234-123456789abc":
			return jsonResponse(200, `{"output":{"task_status":"SUCCEEDED","results":[{"subtask_status":"SUCCEEDED","transcription_url":"https://sample.oss-cn-beijing.aliyuncs.com/result"}]}}`), nil
		case "/result":
			return jsonResponse(200, `{"transcripts":[{"text":"嗯。 这里讲设置控制器。","sentences":[{"begin_time":100,"end_time":500,"text":"嗯。"},{"begin_time":550,"end_time":1000,"text":"这里讲设置控制器。"}]}]}`), nil
		case "/compatible-mode/v1/chat/completions":
			var input struct{ Messages []struct{ Content string } }
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil || len(input.Messages) != 2 {
				return nil, fmt.Errorf("invalid model request")
			}
			if input.Messages[0].Content == suggestPrompt {
				suggestions++
				if input.Messages[1].Content != `{"course":"自动控制原理"}` {
					t.Errorf("expected only the supplied course name, got %q", input.Messages[1].Content)
				}
				body := `{"course":"其他课程","terms":["数字控制器","根轨迹","数字控制器"]}`
				return jsonResponse(200, `{"choices":[{"finish_reason":"stop","message":{"content":`+mustJSON(body)+`}}]}`), nil
			}
			corrections++
			return jsonResponse(200, `{"choices":[{"finish_reason":"stop","message":{"content":"{\"edits\":[{\"id\":1,\"from\":\"设置控制器\",\"to\":\"数字控制器\"}],\"fillers\":[]}"}}]}`), nil
		default:
			return nil, fmt.Errorf("unexpected endpoint %s", r.URL.Path)
		}
	})}
	video := filepath.Join(root, "课回放.mp4")
	fixture, err := os.ReadFile(filepath.Join("qa", "synthetic.m4a"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(video, fixture, 0600); err != nil {
		t.Fatal(err)
	}
	items, e := pathsToFiles([]string{root})
	if e != nil || len(items) != 1 {
		t.Fatalf("picker: %+v %v", items, e)
	}
	id := "87654321-1234-1234-1234-123456789abc"
	if _, err := d.Enqueue(video, id, "自动控制原理", "、 , "); err == nil || !strings.Contains(err.Error(), "热词") {
		t.Fatal("automatic mode accepted an empty vocabulary")
	}
	result, e := d.Request(ctx, "suggestions", "POST", []byte(`{"course":"自动控制原理","fileName":"课回放.mp4"}`))
	if e != nil {
		t.Fatal(e)
	}
	suggested := result.(map[string]any)
	terms := suggested["terms"].([]string)
	if suggested["course"] != "自动控制原理" || !slices.Equal(terms, wantTerms) {
		t.Fatal("unexpected suggestions", suggested)
	}
	if _, e = d.Enqueue(video, id, suggested["course"].(string), strings.Join(terms, "、")); e != nil {
		t.Fatal(e)
	}
	queued, _ := get[Job](db, "jobs", id)
	if queued.SourcePath != video || queued.State != "queued" || !slices.Equal(queued.Terms, wantTerms) {
		t.Fatal(queued)
	}
	// A retry must reuse the stored vocabulary without another suggestion call.
	queued.State, queued.Retryable = "failed", true
	if err := put(db, "jobs", id, queued); err != nil {
		t.Fatal(err)
	}
	if err := a.retryJob(id); err != nil {
		t.Fatal(err)
	}
	queued, e = get[Job](db, "jobs", id)
	if e != nil || queued.State != "queued" || !slices.Equal(queued.Terms, wantTerms) || len(replies) != 1 {
		t.Fatal("retry lost the saved vocabulary or regenerated it")
	}
	s, _ := a.settings()
	a.prepare(queued, s)
	running, _ := get[Job](db, "jobs", id)
	if running.State != "recognizing" {
		t.Fatalf("queued job did not submit: %+v", running)
	}
	a.checkCloud(running, s)
	complete, _ := get[Job](db, "jobs", id)
	if !complete.Subtitles || complete.State != "done" {
		t.Fatal(complete)
	}
	transcript, _ := get[Transcript](db, "transcripts", id)
	if len(transcript.Segments) != 2 {
		t.Fatal(transcript)
	}
	if _, e = d.Request(ctx, "jobs/"+id+"/editing", "POST", []byte(`{"correction":true}`)); e != nil {
		t.Fatal(e)
	}
	a.wg.Wait()
	cache, _ := get[Cache](db, "transcript_edits", id)
	if !cache.Done || cache.Replacements[1] != "这里讲数字控制器。" {
		t.Fatal(cache)
	}
	if text := document(complete, viewTranscript(transcript, cache, true), "md"); !strings.Contains(text, "这里讲数字控制器。") || strings.Contains(text, "嗯。") {
		t.Fatal(text)
	}
	if text := document(complete, transcript, "srt"); !strings.Contains(text, "00:00:00,550 --> 00:00:01,000\n这里讲设置控制器。") {
		t.Fatal(text)
	}
	if _, e = os.Stat(filepath.Join(root, "文稿", "自动控制原理", "课回放 · 87654321.md")); e != nil {
		t.Fatal(e)
	}
	for _, body := range []string{`{"correction":false}`, `{"correction":true}`} {
		if _, e = d.Request(ctx, "jobs/"+id+"/editing", "POST", []byte(body)); e != nil {
			t.Fatal(e)
		}
	}
	if suggestions != 1 || submissions != 1 || corrections != 1 {
		t.Fatalf("expected one suggestion, transcription and correction: %v", replies)
	}
}

func TestExportRemembersLastDirectory(t *testing.T) {
	root := t.TempDir()
	downloadsDir := filepath.Join(root, "Downloads")
	customDir := filepath.Join(root, "Notes", "Control")
	if err := os.MkdirAll(downloadsDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(customDir, 0700); err != nil {
		t.Fatal(err)
	}

	mygo.App.SetPath(mygo.PathDownloads, downloadsDir)
	defer mygo.App.SetPath(mygo.PathDownloads, "")

	db, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &App{db: db, root: root, ctx: ctx, cancel: cancel, running: map[string]context.CancelFunc{}, wake: make(chan struct{}, 1)}
	d := Desktop{a}

	id := "87654321-1234-1234-1234-123456789abc"
	if err := put(db, "jobs", id, Job{ID: id, Name: "自动控制第1讲.mp4", Course: "自动控制原理", State: "done"}); err != nil {
		t.Fatal(err)
	}
	if err := put(db, "transcripts", id, Transcript{Text: "测试正文。"}); err != nil {
		t.Fatal(err)
	}

	oldSaveDialog := saveDialog
	defer func() { saveDialog = oldSaveDialog }()

	var seenDefaultPaths []string
	var nextReturnPath string
	saveDialog = func(opts mygo.SaveDialogOptions) (string, error) {
		seenDefaultPaths = append(seenDefaultPaths, opts.DefaultPath)
		return nextReturnPath, nil
	}

	// 1. First export defaults to Downloads and saves to customDir.
	firstTarget := filepath.Join(customDir, "自动控制第1讲.md")
	nextReturnPath = firstTarget
	ok, err := d.Export(ctx, id, "md")
	if err != nil || !ok {
		t.Fatalf("first export failed: ok=%v err=%v", ok, err)
	}
	if want := filepath.Join(downloadsDir, "自动控制第1讲.md"); seenDefaultPaths[0] != want {
		t.Fatalf("first default path = %q, want %q", seenDefaultPaths[0], want)
	}
	if _, err := os.Stat(firstTarget); err != nil {
		t.Fatalf("exported file missing: %v", err)
	}

	// 2. Second export remembers customDir; cancelling should not overwrite it.
	nextReturnPath = ""
	ok, err = d.Export(ctx, id, "txt")
	if err != nil || ok {
		t.Fatalf("cancelled export unexpected result: ok=%v err=%v", ok, err)
	}
	if want := filepath.Join(customDir, "自动控制第1讲.txt"); seenDefaultPaths[1] != want {
		t.Fatalf("second default path = %q, want %q", seenDefaultPaths[1], want)
	}

	// 3. Third export still remembers customDir after cancellation.
	thirdTarget := filepath.Join(customDir, "自动控制第1讲.txt")
	nextReturnPath = thirdTarget
	ok, err = d.Export(ctx, id, "txt")
	if err != nil || !ok {
		t.Fatalf("third export failed: ok=%v err=%v", ok, err)
	}
	if want := filepath.Join(customDir, "自动控制第1讲.txt"); seenDefaultPaths[2] != want {
		t.Fatalf("third default path = %q, want %q", seenDefaultPaths[2], want)
	}

	// 4. If remembered directory is removed, fall back to Downloads.
	if err := os.RemoveAll(customDir); err != nil {
		t.Fatal(err)
	}
	fallbackTarget := filepath.Join(downloadsDir, "自动控制第1讲.srt")
	if ok, err := d.Export(ctx, id, "srt"); ok || err == nil || len(seenDefaultPaths) != 3 {
		t.Fatalf("expected untimed transcript to be rejected before save dialog: ok=%v err=%v", ok, err)
	}
	start, end := int64(0), int64(1000)
	if err := put(db, "transcripts", id, Transcript{Segments: []Segment{{&start, &end, "测试正文。"}}}); err != nil {
		t.Fatal(err)
	}
	nextReturnPath = fallbackTarget
	ok, err = d.Export(ctx, id, "srt")
	if err != nil || !ok {
		t.Fatalf("fallback export failed: ok=%v err=%v", ok, err)
	}
	if want := filepath.Join(downloadsDir, "自动控制第1讲.srt"); seenDefaultPaths[3] != want {
		t.Fatalf("fallback default path = %q, want %q", seenDefaultPaths[3], want)
	}
	if saved, err := get[string](db, "app_meta", lastExportDirKey); err != nil || saved != downloadsDir {
		t.Fatalf("saved export dir = %q (err=%v), want %q", saved, err, downloadsDir)
	}
}

func TestBatchProofreadAndExport(t *testing.T) {
	root := t.TempDir()
	downloadsDir := filepath.Join(root, "Downloads")
	batchOutDir := filepath.Join(root, "BatchOut")
	if err := os.MkdirAll(downloadsDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(batchOutDir, 0700); err != nil {
		t.Fatal(err)
	}

	mygo.App.SetPath(mygo.PathDownloads, downloadsDir)
	defer mygo.App.SetPath(mygo.PathDownloads, "")

	db, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &App{db: db, root: root, key: "offline", ctx: ctx, cancel: cancel, running: map[string]context.CancelFunc{}, wake: make(chan struct{}, 1)}
	d := Desktop{a}

	id1 := "11111111-1234-1234-1234-123456789abc"
	id2 := "22222222-1234-1234-1234-123456789abc"
	id3 := "33333333-1234-1234-1234-123456789abc"
	start, end := int64(100), int64(900)
	for _, j := range []Job{
		{ID: id1, Name: "第1讲.mp4", Course: "自动控制原理", State: "done", Subtitles: true},
		{ID: id2, Name: "第1讲.mkv", Course: "自动控制原理", State: "done", Subtitles: false},
		{ID: id3, Name: "第2讲.mp4", Course: "自动控制原理", State: "done", Subtitles: true},
	} {
		if err := put(db, "jobs", j.ID, j); err != nil {
			t.Fatal(err)
		}
		if err := put(db, "transcripts", j.ID, Transcript{
			Segments: []Segment{{Start: &start, End: &end, Text: "这里讲设置控制器。"}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := put(db, "transcript_edits", id3, Cache{Done: true, Enabled: true, Replacements: map[int]string{0: "这里讲数字控制器。"}}); err != nil {
		t.Fatal(err)
	}

	oldHTTP := cloudHTTP
	defer func() { cloudHTTP = oldHTTP }()
	calls := 0
	cloudHTTP = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		return jsonResponse(200, `{"choices":[{"finish_reason":"stop","message":{"content":"{\"edits\":[{\"id\":0,\"from\":\"设置控制器\",\"to\":\"数字控制器\"}],\"fillers\":[]}"}}]}`), nil
	})}

	// 1. Batch proofread id1 (not started) and id3 (already done); id2 is unselected.
	payload, _ := json.Marshal(map[string]any{"ids": []string{id1, id3}})
	res, err := d.Request(ctx, "jobs/editing", "POST", payload)
	if err != nil {
		t.Fatalf("batch editing failed: %v", err)
	}
	summary := res.(map[string]any)
	if summary["started"] != 1 || summary["alreadyDone"] != 1 {
		t.Fatalf("unexpected batch editing summary: %+v", summary)
	}
	a.wg.Wait()
	if calls != 1 {
		t.Fatalf("expected 1 model call, got %d", calls)
	}

	// Verify GET jobs includes Editing state for done jobs.
	jobsRes, err := d.Request(ctx, "jobs", "GET", nil)
	if err != nil {
		t.Fatal(err)
	}
	records := jobsRes.([]Job)
	byID := map[string]Job{}
	for _, r := range records {
		byID[r.ID] = r
	}
	if byID[id1].Editing == nil || !byID[id1].Editing.Done || !byID[id1].Editing.Correction {
		t.Fatalf("id1 editing state not updated: %+v", byID[id1].Editing)
	}
	if byID[id2].Editing == nil || byID[id2].Editing.Done {
		t.Fatalf("id2 should remain uncorrected: %+v", byID[id2].Editing)
	}

	// 2. Batch export id1 and id2 (same stem "第1讲") as md, verifying default Downloads dir & deduped filename.
	oldOpenDialog := openDialog
	defer func() { openDialog = oldOpenDialog }()
	var seenOpenDefault string
	openDialog = func(opts mygo.OpenDialogOptions) ([]string, error) {
		seenOpenDefault = opts.DefaultPath
		return []string{batchOutDir}, nil
	}
	expRes, err := d.ExportBatch(ctx, []string{id1, id2}, "md")
	if err != nil {
		t.Fatalf("batch export failed: %v", err)
	}
	if seenOpenDefault != downloadsDir {
		t.Fatalf("batch export default dir = %q, want %q", seenOpenDefault, downloadsDir)
	}
	if expRes["exported"] != 2 {
		t.Fatalf("unexpected export summary: %+v", expRes)
	}
	content1, err := os.ReadFile(filepath.Join(batchOutDir, "第1讲.md"))
	if err != nil || !strings.Contains(string(content1), "这里讲数字控制器。") {
		t.Fatalf("unexpected id1 exported file: err=%v content=%q", err, string(content1))
	}
	content2, err := os.ReadFile(filepath.Join(batchOutDir, "第1讲 · 22222222.md"))
	if err != nil || !strings.Contains(string(content2), "这里讲设置控制器。") {
		t.Fatalf("unexpected id2 exported file: err=%v content=%q", err, string(content2))
	}
	// A new batch must preserve both existing notes and previous exports,
	// including the short-ID fallback name used for duplicates.
	for _, name := range []string{"第1讲.md", "第1讲 · 22222222.md"} {
		if err := os.WriteFile(filepath.Join(batchOutDir, name), []byte("手写笔记"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	next, err := d.ExportBatch(ctx, []string{id1, id2, id2}, "md")
	if err != nil || next["exported"] != 2 || next["renamed"] != 2 {
		t.Fatalf("repeat export: %v, %v", next, err)
	}
	for _, name := range []string{"第1讲.md", "第1讲 · 22222222.md"} {
		note, err := os.ReadFile(filepath.Join(batchOutDir, name))
		if err != nil || string(note) != "手写笔记" {
			t.Fatalf("existing notes overwritten: %s", name)
		}
	}
	files, err := filepath.Glob(filepath.Join(batchOutDir, "*.md"))
	if err != nil || len(files) != 4 {
		t.Fatalf("expected four distinct exports, got %v (%v)", files, err)
	}

	// 3. Both id1 and id2 have valid times, even though id2's flag is false.
	// Conversely id3 has a true flag but no valid interval.
	if err := put(db, "transcripts", id3, Transcript{Segments: []Segment{{&end, &start, "倒序"}}}); err != nil {
		t.Fatal(err)
	}
	expSRT, err := d.ExportBatch(ctx, []string{id1, id2, id3}, "srt")
	if err != nil {
		t.Fatalf("batch srt export failed: %v", err)
	}
	if seenOpenDefault != batchOutDir {
		t.Fatalf("second batch export default dir = %q, want %q", seenOpenDefault, batchOutDir)
	}
	if expSRT["exported"] != 2 || expSRT["skippedNoSubtitles"] != 1 {
		t.Fatalf("unexpected srt export summary: %+v", expSRT)
	}
}
