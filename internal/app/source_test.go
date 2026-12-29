package app

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/media"
	"local/lecturewave/internal/provider"
)

func TestPartialSourceWarning(t *testing.T) {
	a, _ := recoveryApp(t, nil)
	path := filepath.Join(a.root, "audio.m4a")
	id := func(i int) string { return fmt.Sprintf("12345678-1234-1234-1234-%012d", i) }
	data := make([]byte, 1<<20)
	original, err := media.SourceDigest(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	prev := lecture.Job{ID: id(1), Name: "original", Size: int64(len(data)), State: "uncertain", SourcePath: path, SourceDigest: original}
	save := func(j lecture.Job) {
		if err := put(a.db, "jobs", j.ID, j); err != nil {
			t.Fatal(err)
		}
	}
	save(prev)
	write := func() {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	// A different file with identical samples must be overridable.
	data[120000] = 1
	write()
	check := func() string {
		res, err := a.addJob(path, id(3), "", "")
		if err != nil || res.Previous == "" || res.Warning == "" || res.ID != "" {
			t.Fatal(res, err)
		}
		return res.Previous
	}
	one := check()
	prev.ID = id(2)
	save(prev)
	both := check()
	if one == both {
		t.Fatal("new unresolved job ignored")
	}
	if res, err := a.importJob(path, id(3), "", "", one); err != nil || res.Previous != both {
		t.Fatal("stale confirmation", res, err)
	}
	for range 2 {
		if res, err := a.importJob(path, id(3), "", "", both); err != nil || res.ID != id(3) {
			t.Fatal(err, res)
		}
	}
	if rows, err := a.jobs(); err != nil || len(rows) != 3 {
		t.Fatal(err, len(rows))
	}
	rows, err := a.records()
	if err != nil || strings.Contains(provider.MustJSON(rows), "sourceDigest") || strings.Contains(provider.MustJSON(rows), "allowSource") {
		t.Fatal("local matching metadata exposed")
	}
	queued, err := get[lecture.Job](a.db, "jobs", id(3))
	if err != nil || a.checkSource(queued, true) != nil {
		t.Fatal("confirmed file cannot proceed")
	}
	data[len(data)/2] = 2
	write()
	a.prepare(queued, provider.Settings{})
	got, err := get[lecture.Job](a.db, "jobs", id(3))
	if err != nil || got.State != "failed" || got.Retryable || !strings.Contains(got.Message, "变化") {
		t.Fatal("stale media uploaded", err, got.State)
	}
	if res, err := a.addJob(path, id(4), "", ""); err != nil || res.ID != id(4) {
		t.Fatal("different middle blocked", res, err)
	}
}

func TestSourceLegacyAndExact(t *testing.T) {
	old := lecture.Job{ID: "12345678-1234-1234-1234-000000000000", State: "uncertain", Name: "old.m4a", Size: 42}
	j := lecture.Job{Name: "old.m4a", Size: 42, SourceDigest: "local", AllowSource: old.ID}
	var warning *sourceWarning
	if !errors.As(submissionConflict(j, old, true), &warning) {
		t.Fatal("missing legacy warning")
	}
	old.SourceDigest = j.SourceDigest
	if err := submissionConflict(j, old, false); err == nil || errors.As(err, &warning) {
		t.Fatal("full match must require review of original")
	}
	j.Size++
	if err := submissionConflict(j, old, true); err != nil {
		t.Fatal("same path, different size", err)
	}
}
