package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const keyService = "local.lecturewave.desktop"
const defaultBase = "https://dashscope.aliyuncs.com/api/v1"
const defaultModel = "qwen-flash"

type Settings struct {
	APIKey          string `json:"apiKey,omitempty"`
	APIBase         string `json:"apiBase"`
	SuggestionModel string `json:"suggestionModel"`
	AutoFill        *bool  `json:"autoFill,omitempty"`
}
type Job struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	Course        string        `json:"course"`
	Terms         []string      `json:"terms"`
	Provider      string        `json:"provider"`
	Size          int64         `json:"size"`
	State         string        `json:"state"`
	Duration      float64       `json:"duration,omitempty"`
	Subtitles     bool          `json:"subtitles"`
	SubtitleIssue string        `json:"subtitleIssue,omitempty"`
	MissingText   bool          `json:"missingText,omitempty"`
	Retryable     bool          `json:"retryable"`
	CanQuery      bool          `json:"canQuery"`
	Message       string        `json:"message,omitempty"`
	CloudID       string        `json:"cloudId,omitempty"`
	APIBase       string        `json:"apiBase,omitempty"`
	SourcePath    string        `json:"sourcePath,omitempty"`
	SourceDigest  string        `json:"sourceDigest,omitempty"`
	AllowSource   string        `json:"allowSource,omitempty"`
	SubmittedAt   int64         `json:"submittedAt,omitempty"`
	NextQuery     int64         `json:"nextQuery,omitempty"`
	Editing       *EditingState `json:"editing,omitempty"`
}
type Segment struct {
	Start *int64 `json:"start_time"`
	End   *int64 `json:"end_time"`
	Text  string `json:"text"`
}
type Transcript struct {
	Text      string         `json:"text"`
	Segments  []Segment      `json:"segments"`
	Originals map[int]string `json:"-"` // Changed lines keyed by visible index, never persisted.
}
type Edit struct {
	ID        *int   `json:"id"`
	From      string `json:"from"`
	To        string `json:"to,omitempty"`
	Evidence  string `json:"evidence,omitempty"`
	Filler    bool   `json:"filler,omitempty"`
	Uncertain bool   `json:"uncertain,omitempty"`
}
type Cache struct {
	Enabled      bool           `json:"enabled"`
	Done         bool           `json:"done"`
	Error        string         `json:"error"`
	Total        int            `json:"totalBatches"`
	Next         int            `json:"nextBatch"`
	Replacements map[int]string `json:"replacements,omitempty"`
	Proposals    []Edit         `json:"proposals,omitempty"`
	Previous     *Cache         `json:"previous,omitempty"`
}

type App struct {
	db             *sql.DB
	root           string
	key            string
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
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
 PRAGMA busy_timeout=6000;
 CREATE TABLE IF NOT EXISTS jobs (id TEXT PRIMARY KEY, record TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS settings (id INTEGER PRIMARY KEY, record TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS transcripts (id TEXT PRIMARY KEY, record TEXT NOT NULL);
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
func (a *App) jobs() ([]Job, error) {
	rows, err := a.db.Query("SELECT record FROM jobs ORDER BY rowid DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Job{}
	for rows.Next() {
		var raw []byte
		var j Job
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
	t, err := get[Transcript](a.db, "transcripts", id)
	if errors.Is(err, sql.ErrNoRows) {
		return missingTranscript
	}
	if err != nil {
		return "原稿读取失败，请重试" // Don't cache transient read errors.
	}
	if a.subtitleIssues == nil {
		a.subtitleIssues = make(map[string]string)
	}
	issue := t.subtitleIssue()
	a.subtitleIssues[id] = issue
	return issue
}
func (a *App) settings() (Settings, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settingsLocked()
}
func (a *App) settingsLocked() (Settings, error) {
	s, e := get[Settings](a.db, "settings", 2)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return s, e
	}
	s.APIKey = a.key
	if s.APIBase == "" {
		s.APIBase = defaultBase
	}
	if s.SuggestionModel == "" {
		s.SuggestionModel = defaultModel
	}
	return s, nil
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
	legacy, err := sql.Open("sqlite", uri)
	if err != nil {
		return err
	}
	defer legacy.Close()
	legacy.SetMaxOpenConns(1)
	cfg, err := get[Settings](legacy, "settings", 2)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	current, err := readKey()
	if err != nil {
		return fmt.Errorf("读取系统凭据失败：%w", err)
	}
	if len(current) == 0 && cfg.APIKey != "" {
		if err = saveKey(cfg.APIKey); err != nil {
			return fmt.Errorf("迁移百炼 Key 失败：%w", err)
		}
	}
	cfg.APIKey = ""
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT OR IGNORE INTO settings VALUES (2,?)", mustJSON(cfg)); err != nil {
		return err
	}
	for _, table := range []string{"jobs", "transcripts", "transcript_edits"} {
		query := "SELECT id,record FROM " + table + " ORDER BY rowid"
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

func mustJSON(value any) string { raw, _ := json.Marshal(value); return string(raw) }

// Connection is the non-secret part of the current settings used by the views.
type Connection struct {
	Ready, AutoFill bool
	Base, Model     string
}

func (a *App) saveSettings(input Settings) (Connection, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	old, err := a.settingsLocked()
	if err != nil {
		return Connection{}, err
	}
	s, err := mergeSettings(input, old)
	if err != nil {
		return Connection{}, err
	}
	if s.APIKey != a.key {
		if err = saveKey(s.APIKey); err != nil {
			return Connection{}, errors.New("无法将百炼 Key 写入系统凭据存储。")
		}
		a.key = s.APIKey
	}
	view := publicSettings(s)
	s.APIKey = ""
	if err = put(a.db, "settings", 2, s); err != nil {
		return Connection{}, err
	}
	a.notifyWorker()
	return view, nil
}
func publicSettings(s Settings) Connection {
	base := s.APIBase
	if base == defaultBase {
		base = ""
	}
	return Connection{Ready: s.APIKey != "", Base: base, Model: s.SuggestionModel, AutoFill: s.AutoFill != nil && *s.AutoFill}
}
func splitTerms(text string) []string {
	list := []string{}
	seen := map[string]bool{}
	for _, word := range strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune("\n,，、;；", r) }) {
		word = strings.TrimSpace(word)
		if word != "" && !seen[word] {
			list = append(list, word)
			seen[word] = true
		}
	}
	return list
}
