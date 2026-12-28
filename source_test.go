package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type sourceMeter struct {
	io.ReaderAt
	total int
}

func (m *sourceMeter) ReadAt(p []byte, off int64) (int, error) {
	n, err := m.ReaderAt.ReadAt(p, off)
	m.total += n
	return n, err
}

func TestSourceReadBudget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sparse.m4a")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, size := range []int64{1, wholeSource, wholeSource + 1, 2 << 30, maxSize} {
		if err := f.Truncate(size); err != nil {
			t.Fatal(err)
		}
		m := &sourceMeter{ReaderAt: f}
		want, err := sourceDigest(m, size)
		if err != nil || int64(m.total) != min(size, wholeSource) {
			t.Fatal(size, m.total, err)
		}
		got, err := readSource(path, size)
		if err != nil || got != want {
			t.Fatal(size, err)
		}
	}
	if _, err := sourceDigest(bytes.NewReader([]byte("a")), wholeSource+1); err == nil {
		t.Fatal("partial sample accepted")
	}
}

func TestPartialSourceWarning(t *testing.T) {
	a, _ := recoveryApp(t, nil)
	d := Desktop{a}
	path := filepath.Join(a.root, "audio.m4a")
	id := func(i int) string { return fmt.Sprintf("12345678-1234-1234-1234-%012d", i) }
	data := make([]byte, 1<<20)
	original, err := sourceDigest(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	prev := Job{ID: id(1), Name: "original", Size: int64(len(data)), State: "uncertain", SourcePath: path, SourceDigest: original}
	save := func(j Job) {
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
		res, err := d.Enqueue(path, id(3), "", "")
		if err != nil || res["previous"] == "" || res["warning"] == "" || res["id"] != "" {
			t.Fatal(res, err)
		}
		return res["previous"]
	}
	one := check()
	prev.ID = id(2)
	save(prev)
	both := check()
	if one == both {
		t.Fatal("new unresolved job ignored")
	}
	if res, err := d.ConfirmSource(path, id(3), "", "", one); err != nil || res["previous"] != both {
		t.Fatal("stale confirmation", res, err)
	}
	for range 2 {
		if res, err := d.ConfirmSource(path, id(3), "", "", both); err != nil || res["id"] != id(3) {
			t.Fatal(err, res)
		}
	}
	if rows, err := a.jobs(); err != nil || len(rows) != 3 {
		t.Fatal(err, len(rows))
	}
	rows, err := d.Request(t.Context(), "jobs", "GET", nil)
	if err != nil || strings.Contains(mustJSON(rows), "sourceDigest") || strings.Contains(mustJSON(rows), "allowSource") {
		t.Fatal("local matching metadata exposed")
	}
	queued, err := get[Job](a.db, "jobs", id(3))
	if err != nil || a.checkSource(queued, true) != nil {
		t.Fatal("confirmed file cannot proceed")
	}
	data[len(data)/2] = 2
	write()
	a.prepare(queued, Settings{})
	got, err := get[Job](a.db, "jobs", id(3))
	if err != nil || got.State != "failed" || got.Retryable || !strings.Contains(got.Message, "变化") {
		t.Fatal("stale media uploaded", err, got.State)
	}
	if res, err := d.Enqueue(path, id(4), "", ""); err != nil || res["id"] != id(4) {
		t.Fatal("different middle blocked", res, err)
	}
}

func TestSourceLegacyAndExact(t *testing.T) {
	old := Job{ID: "12345678-1234-1234-1234-000000000000", State: "uncertain", Name: "old.m4a", Size: 42}
	j := Job{Name: "old.m4a", Size: 42, SourceDigest: "local", AllowSource: old.ID}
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
