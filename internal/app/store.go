package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/platform"
	"local/lecturewave/internal/provider"
)

type App struct {
	db             *sql.DB
	root           string
	vault          credentialStore
	keys           map[string]string
	mu             sync.Mutex
	reads          sync.Mutex
	subtitleIssues map[string]string
	running        map[string]context.CancelFunc
	jobCancels     map[string]context.CancelFunc
	proofreadSem   chan struct{}
	wake           chan struct{}
	refresh        func()
	ctx            context.Context
	cancel         context.CancelFunc
	wg             sync.WaitGroup
}

func openStore(root string) (*sql.DB, error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(root, "workspace.sqlite")
	db, err := sql.Open(sqliteDriver, path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
 PRAGMA busy_timeout=6000;
 CREATE TABLE IF NOT EXISTS jobs (id TEXT PRIMARY KEY, record TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS settings (id INTEGER PRIMARY KEY, record TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS transcripts (id TEXT PRIMARY KEY, record TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS transcription_parts (id TEXT PRIMARY KEY, record TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS tos_uploads (
  id TEXT PRIMARY KEY, job_id TEXT NOT NULL, version TEXT NOT NULL DEFAULT '',
  expires_at INTEGER NOT NULL, retry_at INTEGER NOT NULL DEFAULT 0
 );
 CREATE INDEX IF NOT EXISTS tos_upload_job ON tos_uploads(job_id);
 CREATE TABLE IF NOT EXISTS transcript_edits (id TEXT PRIMARY KEY, record TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS app_meta (id TEXT PRIMARY KEY, record TEXT NOT NULL);
 `)
	if err != nil {
		db.Close()
		return nil, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

type dbWriter interface {
	Exec(string, ...any) (sql.Result, error)
}

func put(db dbWriter, table string, id any, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = db.Exec("INSERT INTO "+table+" VALUES (?,?) ON CONFLICT(id) DO UPDATE SET record=excluded.record", id, string(raw))
	return err
}

func get[T any](db *sql.DB, table string, id any) (T, error) {
	var value T
	var raw []byte
	err := db.QueryRow("SELECT record FROM "+table+" WHERE id=?", id).Scan(&raw)
	if err != nil {
		return value, err
	}
	return value, json.Unmarshal(raw, &value)
}

func (a *App) jobs() ([]lecture.Job, error) {
	rows, err := a.db.Query("SELECT record FROM jobs ORDER BY rowid DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []lecture.Job{}
	for rows.Next() {
		var raw []byte
		var j lecture.Job
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &j); err != nil {
			return nil, err
		}
		list = append(list, j)
	}
	return list, rows.Err()
}

// Completed transcripts are immutable. Only the separate correction cache
// changes, so a list refresh need not decode each transcript a second time.
// Older records can have either value of Job.Subtitles out of sync.
func (a *App) storedSubtitleIssue(id string) string {
	a.reads.Lock()
	defer a.reads.Unlock()
	if issue, ok := a.subtitleIssues[id]; ok {
		return issue
	}
	t, err := get[lecture.Transcript](a.db, "transcripts", id)
	if errors.Is(err, sql.ErrNoRows) {
		return lecture.MissingTranscript
	}
	if err != nil {
		return "原稿读取失败，请重试" // Don't cache transient read errors.
	}
	if a.subtitleIssues == nil {
		a.subtitleIssues = make(map[string]string)
	}
	issue := t.SubtitleIssue()
	a.subtitleIssues[id] = issue
	return issue
}

func migrate(db *sql.DB, source string) error {
	if source == "" {
		return nil
	}
	if _, err := get[string](db, "app_meta", "web-migrated"); err == nil {
		return nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := os.Stat(source); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	uri := (&url.URL{Scheme: "file", Path: source}).String() + "?mode=ro"
	legacy, err := sql.Open(sqliteDriver, uri)
	if err != nil {
		return err
	}
	defer legacy.Close()
	legacy.SetMaxOpenConns(1)
	cfg, err := get[legacySettings](legacy, "settings", 2)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	vault := platform.Credentials{}
	current, err := vault.ReadKey(provider.Bailian)
	if err != nil {
		return fmt.Errorf("读取系统凭据失败：%w", err)
	}
	if len(current) == 0 && cfg.APIKey != "" {
		if err = vault.SaveKey(provider.Bailian, cfg.APIKey); err != nil {
			return fmt.Errorf("迁移百炼 Key 失败：%w", err)
		}
	}
	cfg.APIKey = ""
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT OR IGNORE INTO settings VALUES (2,?)", provider.MustJSON(cfg)); err != nil {
		return err
	}
	for _, table := range []string{"jobs", "transcripts", "transcript_edits"} {
		var query string
		if table == "jobs" {
			query = "SELECT id,record FROM jobs WHERE json_extract(record,'$.state') IN ('done','failed') ORDER BY rowid"
		} else {
			query = "SELECT d.id,d.record FROM " + table + " d JOIN jobs j ON j.id=d.id WHERE json_extract(j.record,'$.state')='done' ORDER BY d.rowid"
		}
		rows, e := legacy.Query(query)
		if e != nil {
			return e
		}
		for rows.Next() {
			var id, record string
			if e = rows.Scan(&id, &record); e != nil {
				rows.Close()
				return e
			}
			if _, e = tx.Exec("INSERT OR IGNORE INTO "+table+" (id,record) VALUES (?,?)", id, record); e != nil {
				rows.Close()
				return e
			}
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
	}
	if err = put(tx, "app_meta", "web-migrated", time.Now().UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}
