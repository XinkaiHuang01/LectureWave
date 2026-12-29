//go:build cgo && libsqlite3

package app

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"local/lecturewave/internal/lecture"
)

// Open a workspace created with the previous driver, update it with the
// packaged driver, then read the same records with the previous driver.
func TestMacWorkspaceInteroperability(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "workspace.sqlite")
	previous := func() *sql.DB {
		t.Helper()
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	old := previous()
	defer old.Close()
	if _, err := old.Exec("CREATE TABLE jobs (id TEXT PRIMARY KEY, record TEXT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	job := lecture.Job{ID: "example", Name: "第一课 🎙.m4a", State: "done", Size: 1 << 32, Subtitles: true}
	if err := put(old, "jobs", job.ID, job); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	current, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer current.Close()
	var name string
	if err := current.QueryRow("SELECT json_extract(record,'$.name') FROM jobs WHERE id=?", job.ID).Scan(&name); err != nil || name != job.Name {
		t.Fatalf("read previous workspace: %q, %v", name, err)
	}
	job.Course = "测试课程"
	if err := put(current, "jobs", job.ID, job); err != nil {
		t.Fatal(err)
	}
	if err := current.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := previous()
	defer reopened.Close()
	got, err := get[lecture.Job](reopened, "jobs", job.ID)
	if err != nil || got.Course != job.Course || got.Name != job.Name || got.Size != job.Size || !got.Subtitles {
		t.Fatalf("reopen workspace with previous driver: %+v, %v", got, err)
	}
}
