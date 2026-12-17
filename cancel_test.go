package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCancelJobsAndProofreading(t *testing.T) {
	db, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	a := &App{db: db, root: t.TempDir(), key: "sk-testproofread", ctx: ctx, wake: make(chan struct{}, 1), running: map[string]context.CancelFunc{}}
	d := Desktop{a}
	previousHTTP := cloudHTTP
	defer func() { cloudHTTP = previousHTTP }()
	requested := make(chan string, 2)
	started := make(chan struct{}, 1)
	cloudHTTP = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/cancel") {
			requested <- r.Method
			return jsonResponse(200, `{"output":{"task_status":"CANCELED"}}`), nil
		}
		started <- struct{}{}
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	job := Job{ID: "12345678-1234-1234-1234-123456789abc", State: "recognizing", CloudID: "87654321-1234-1234-1234-123456789abc", APIBase: defaultBase}
	if err := put(db, "jobs", job.ID, job); err != nil {
		t.Fatal(err)
	}
	work, release, ok := a.beginJob(job.ID)
	if !ok {
		t.Fatal("job did not start")
	}
	if _, err = d.Request(ctx, "jobs/"+job.ID+"/cancel", "POST", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if work.Err() == nil {
		t.Fatal("worker was not canceled")
	}
	release()
	if err := a.setJob(job); err == nil {
		t.Fatal("stale write revived canceled job")
	}
	select {
	case method := <-requested:
		if method != "POST" {
			t.Fatal(method)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cloud cancel not requested")
	}
	a.wg.Wait()
	canceled, _ := get[Job](db, "jobs", job.ID)
	if canceled.State != "canceled" || canceled.Retryable {
		t.Fatalf("%+v", canceled)
	}
	job.State = "done"
	if err = put(db, "jobs", job.ID, job); err != nil {
		t.Fatal(err)
	}
	if err = put(db, "transcripts", job.ID, Transcript{Segments: []Segment{{Text: "这里讲设置控制器。"}}}); err != nil {
		t.Fatal(err)
	}
	prior := Cache{Done: true, Enabled: true, Replacements: map[int]string{0: "这里讲数字控制器。"}}
	if err = put(db, "transcript_edits", job.ID, prior); err != nil {
		t.Fatal(err)
	}
	if _, err = d.Request(ctx, "jobs/"+job.ID+"/editing", "POST", []byte(`{"rerun":true}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("proofreading did not start")
	}
	if _, err = d.Request(ctx, "jobs/"+job.ID+"/editing", "POST", []byte(`{"cancel":true}`)); err != nil {
		t.Fatal(err)
	}
	a.wg.Wait()
	state, err := d.Request(ctx, "jobs/"+job.ID+"/editing", "GET", nil)
	if err != nil {
		t.Fatal(err)
	}
	current := state.(EditingState)
	if current.Running || !current.Done || !current.Correction {
		t.Fatalf("%+v", current)
	}
	restored, _ := get[Cache](db, "transcript_edits", job.ID)
	if restored.Replacements[0] != prior.Replacements[0] {
		t.Fatal("previous proofread result not restored")
	}
}
