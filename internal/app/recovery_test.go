package app

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"testing"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/provider"
)

func recoveryApp(t *testing.T, transport roundTrip) (*App, provider.Settings) {
	t.Helper()
	root := t.TempDir()
	db, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	a := &App{db: db, root: root, ctx: ctx, cancel: stop, vault: testCredentials{provider.Bailian: "offline"}, running: map[string]context.CancelFunc{}, wake: make(chan struct{}, 1)}
	old := provider.HTTPClient
	provider.HTTPClient = &http.Client{Transport: transport}
	t.Cleanup(func() { stop(); a.wg.Wait(); provider.HTTPClient = old; db.Close() })
	s, err := a.settings()
	if err != nil {
		t.Fatal(err)
	}
	return a, s
}

func TestLostUploadAndStalePrepare(t *testing.T) {
	for _, lost := range []bool{true, false} {
		name := "stale_after_success"
		if lost {
			name = "lost_upload_ack"
		}
		t.Run(name, func(t *testing.T) { testResubmit(t, lost) })
	}
}

func testResubmit(t *testing.T, lost bool) {
	calls := map[string]int{}
	keys := map[string]bool{}
	a, s := recoveryApp(t, func(r *http.Request) (*http.Response, error) {
		if r.Body != nil {
			defer r.Body.Close()
		}
		switch r.URL.Path {
		case "/api/v1/uploads":
			calls["policy"]++
			return jsonResponse(200, `{"data":{"upload_host":"https://sample.oss-cn-beijing.aliyuncs.com","upload_dir":"same","oss_access_key_id":"id","signature":"sig","policy":"private","x_oss_object_acl":"private","x_oss_forbid_overwrite":true,"max_file_size_mb":5}}`), nil
		case "", "/":
			calls["upload"]++
			if err := r.ParseMultipartForm(5 << 20); err != nil {
				t.Error(err)
				return jsonResponse(400, "{}"), nil
			}
			defer r.MultipartForm.RemoveAll()
			key := r.FormValue("key")
			if lost && keys[key] {
				return jsonResponse(409, "{}"), nil
			}
			keys[key] = true
			if lost && calls["upload"] == 1 {
				return nil, io.ErrUnexpectedEOF
			}
			return jsonResponse(200, "{}"), nil
		case "/api/v1/services/audio/asr/transcription":
			calls["submit"]++
			return jsonResponse(200, `{"output":{"task_id":"12345678-1234-1234-1234-123456789abc"}}`), nil
		}
		t.Errorf("unexpected request: %s", r.URL.Path)
		return jsonResponse(400, "{}"), nil
	})
	path, err := filepath.Abs("testdata/synthetic.m4a")
	if err != nil {
		t.Fatal(err)
	}
	id := "12345678-1234-1234-1234-000000123456"
	if _, err := a.addJob(path, id, "合成样本", ""); err != nil {
		t.Fatal(err)
	}
	read := func() lecture.Job {
		j, err := get[lecture.Job](a.db, "jobs", id)
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	queued := read()
	a.prepare(queued, s)
	if lost {
		if j := read(); j.State != "failed" || !j.Retryable || calls["submit"] != 0 {
			t.Fatalf("first failure %s counts %v", j.State, calls)
		}
		if err := a.retryJob(id); err != nil {
			t.Fatal(err)
		}
		a.prepare(read(), s)
		t.Logf("after manual retry: %s, %v, unique upload names=%d", read().State, calls, len(keys))
		if j := read(); j.State != "recognizing" || j.CloudID == "" || calls["submit"] != 1 {
			t.Error("lost upload acknowledgement prevents recovery")
		}
		return
	}
	// Re-deliver an outdated queue snapshot after an ID has been bound.
	if j := read(); j.State != "recognizing" || j.CloudID == "" || calls["submit"] != 1 {
		t.Fatal("no accepted submission")
	}
	a.prepare(queued, s)
	t.Logf("after stale queue delivery: %s, %v", read().State, calls)
	if j := read(); j.State != "recognizing" || j.CloudID == "" || calls["upload"] != 1 || calls["submit"] != 1 {
		t.Error("stale prepare rewound an accepted task")
	}
}

func TestStartupNeverQueuesBoundCloudJob(t *testing.T) {
	a, _ := recoveryApp(t, func(r *http.Request) (*http.Response, error) {
		t.Error("unexpected request")
		return jsonResponse(400, "{}"), nil
	})
	a.vault = nil
	for _, j := range []lecture.Job{
		{ID: "11111111-1234-1234-1234-123456789abc", State: "sending", CloudID: "12345678-1234-1234-1234-123456789abc"},
		{ID: "22222222-1234-1234-1234-123456789abc", State: "submitting"},
		{ID: "33333333-1234-1234-1234-123456789abc", State: "canceled"},
	} {
		if err := put(a.db, "jobs", j.ID, j); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.workers(); err != nil {
		t.Fatal(err)
	}
	all, err := a.jobs()
	if err != nil || len(all) != 3 {
		t.Fatal(err)
	}
	if all[0].State != "canceled" || all[1].State != "uncertain" || all[2].State != "uncertain" || all[2].CloudID == "" {
		t.Fatal("restart changed safe states")
	}
}
