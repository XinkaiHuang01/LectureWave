package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubmissionWithoutID(t *testing.T) {
	a, settings := recoveryApp(t, func(*http.Request) (*http.Response, error) {
		t.Error("unexpected request during review")
		return jsonResponse(500, "{}"), nil
	})
	d := Desktop{a}
	path := filepath.Join(a.root, "lecture.m4a")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	id := func(i int) string { return fmt.Sprintf("12345678-1234-1234-1234-%012d", i) }
	request := func(i int, action string) error {
		_, err := d.Request(t.Context(), "jobs/"+id(i)+"/"+action, "POST", nil)
		return err
	}
	prev := Job{ID: id(1), SourcePath: path, Size: 4, State: "submitting"}
	prev.SourceDigest, _ = readSource(path, prev.Size)
	save := func(j Job) {
		if err := put(a.db, "jobs", j.ID, j); err != nil {
			t.Fatal(err)
		}
	}
	save(prev)
	for _, action := range []string{"cancel", "retry", "reviewed"} {
		if request(1, action) == nil {
			t.Fatal("premature action", action)
		}
	}
	if _, err := d.Enqueue(path, id(2), "", ""); err == nil {
		t.Fatal("reimport during submission")
	}
	prev.State = "uncertain"
	save(prev)
	for _, action := range []string{"retry", "cancel", "retry"} {
		if request(1, action) == nil {
			t.Fatal("unacknowledged action", action)
		}
	}
	if _, err := d.Enqueue(path, id(1), "", ""); err != nil {
		t.Fatal("same-ID replay", err)
	}
	if _, err := d.Enqueue(path, id(2), "", ""); err == nil || !strings.Contains(err.Error(), "可能已计费") {
		t.Fatal("unguarded file", err)
	}
	alias := filepath.Join(a.root, "also.m4a")
	if err := os.Link(path, alias); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Enqueue(alias, id(2), "", ""); err == nil {
		t.Fatal("unguarded alias")
	}
	old := Job{ID: id(3), SourcePath: path, State: "queued", Size: 4}
	save(old)
	a.prepare(old, settings)
	blocked, err := get[Job](a.db, "jobs", id(3))
	if err != nil || blocked.State != "failed" || !strings.Contains(blocked.Message, "可能已计费") || request(3, "retry") == nil {
		t.Fatal("stale queued job", blocked, err)
	}
	if request(1, "reviewed") != nil || request(1, "reviewed") != nil || request(1, "retry") == nil {
		t.Fatal("review must be idempotent and never restart")
	}
	if a.setJob(prev) == nil {
		t.Fatal("stale worker revived a closed record")
	}
	if err := request(3, "retry"); err != nil {
		t.Fatal("retry after review", err)
	}
	if _, err := d.Enqueue(path, id(2), "", ""); err == nil {
		t.Fatal("duplicate while queued")
	}
	prev.CloudID = id(9)
	save(prev)
	if request(1, "reviewed") == nil || request(1, "retry") != nil {
		t.Fatal("known task must remain queryable")
	}
}

func TestConcurrentImportsOfSameSource(t *testing.T) {
	a, _ := recoveryApp(t, nil)
	path := filepath.Join(a.root, "file.m4a")
	if err := os.WriteFile(path, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 8)
	for i := range cap(results) {
		go func() {
			_, err := a.addJob(path, fmt.Sprintf("12345678-1234-1234-1234-%012d", i), "", "")
			results <- err
		}()
	}
	success := 0
	for range cap(results) {
		if <-results == nil {
			success++
		}
	}
	if jobs, err := a.jobs(); err != nil || len(jobs) != 1 || success != 1 {
		t.Fatal(success, len(jobs), err)
	}
}

func TestRetryTransitions(t *testing.T) {
	db, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := &App{db: db, wake: make(chan struct{}, 1)}
	d := Desktop{a}
	const id = "12345678-1234-1234-1234-123456789abc"
	const cloud = "87654321-1234-1234-1234-123456789abc"
	for _, tc := range []struct {
		state, cloud, want string
		allowed            bool
	}{
		{"failed", "", "queued", true}, {"failed", cloud, "failed", false},
		{"uncertain", cloud, "recognizing", true}, {"uncertain", "", "uncertain", false},
		{"recognizing", cloud, "recognizing", true},
		{"canceled", "", "canceled", false}, {"done", cloud, "done", false},
	} {
		job := Job{ID: id, State: tc.state, CloudID: tc.cloud, Retryable: true, SourcePath: "synthetic.m4a", NextQuery: 123456}
		if err := put(db, "jobs", id, job); err != nil {
			t.Fatal(err)
		}
		retry := func() error { _, e := d.Request(t.Context(), "jobs/"+id+"/retry", "POST", nil); return e }
		if err := retry(); (err == nil) != tc.allowed {
			t.Fatalf("%+v: %v", tc, err)
		}
		got, e := get[Job](db, "jobs", id)
		if e != nil || got.CloudID != tc.cloud || got.State != tc.want {
			t.Fatalf("%+v -> %+v (%v)", tc, got, e)
		}
		if tc.allowed && tc.cloud != "" && got.NextQuery != 0 {
			t.Fatal("original query not scheduled")
		}
		if got.State == "queued" && (got.Retryable || retry() == nil) {
			t.Fatal("accepted duplicate retry")
		}
	}
}
