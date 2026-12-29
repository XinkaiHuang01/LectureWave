package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type EditingState struct {
	Correction       bool
	Running          bool
	Rerunning        bool
	Done             bool
	Completed        int
	Total            int
	RerunAvailable   bool
	RestoreAvailable bool
	Error            string
}

func (a *App) editingLocked(id string, c Cache) EditingState {
	return describeEditing(c, a.running[id] != nil)
}

func describeEditing(c Cache, running bool) EditingState {
	rerunning := running && c.Previous != nil && !c.Done
	restore := !running && !c.Done && c.Previous != nil && c.Previous.Done
	message := c.Error
	if restore {
		message = "重新纠错已中断。恢复上次纠错稿不计费，将放弃本次未完成的进度。"
	} else if message == "" && c.Enabled && !c.Done && !running {
		message = "上次纠错已中断。可从未完成的批次继续。"
	}
	return EditingState{
		Correction:       c.Enabled && (c.Done || (running && !rerunning)),
		Running:          running,
		Rerunning:        rerunning,
		Done:             c.Done,
		Completed:        c.Next,
		Total:            c.Total,
		RerunAvailable:   c.Done && !running,
		RestoreAvailable: restore,
		Error:            message,
	}
}

// Read just the status fields alongside each job. Loading an entire cached
// transcript and its proposals for every row made each progress update
// increasingly expensive as the library grew.
func (a *App) records() ([]Job, error) {
	a.mu.Lock()
	running := make(map[string]bool, len(a.running))
	for id, stop := range a.running {
		running[id] = stop != nil
	}
	a.mu.Unlock()
	rows, err := a.db.Query(`SELECT j.record,
		coalesce(json_extract(e.record,'$.enabled'),0),
		coalesce(json_extract(e.record,'$.done'),0),
		coalesce(json_extract(e.record,'$.error'),''),
		coalesce(json_extract(e.record,'$.nextBatch'),0),
		coalesce(json_extract(e.record,'$.totalBatches'),0),
		coalesce(json_type(e.record,'$.previous')='object',0),
 coalesce(json_extract(e.record,'$.previous.done'),0)
		FROM jobs AS j LEFT JOIN transcript_edits AS e ON j.id=e.id
		ORDER BY j.rowid DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []Job
	for rows.Next() {
		var raw []byte
		var j Job
		var c Cache
		var previous, previousDone bool
		if err := rows.Scan(&raw, &c.Enabled, &c.Done, &c.Error, &c.Next, &c.Total, &previous, &previousDone); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &j); err != nil {
			return nil, err
		}
		j.CanQuery = j.CloudID != ""
		j.SourcePath, j.APIBase, j.CloudID = "", "", ""
		j.SourceDigest, j.AllowSource = "", ""
		if j.State == "done" {
			if previous {
				c.Previous = &Cache{Done: previousDone}
			}
			state := describeEditing(c, running[j.ID])
			j.Editing = &state
		}
		records = append(records, j)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Release the single database connection before looking up legacy transcripts.
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range records {
		j := &records[i]
		if j.State == "done" {
			j.SubtitleIssue = a.storedSubtitleIssue(j.ID)
			j.Subtitles = j.SubtitleIssue == ""
			j.MissingText = j.SubtitleIssue == missingTranscript
		}
	}
	return records, nil
}

type CorrectionReport struct {
	Started, AlreadyDone, AlreadyRunning, Skipped int
}

func (a *App) proofreadBatch(ids []string) (CorrectionReport, error) {
	var result CorrectionReport
	if len(ids) == 0 {
		return result, errors.New("请先选择要纠错的任务。")
	}
	for _, id := range ids {
		if !uuidPattern.MatchString(id) {
			return result, errors.New("任务参数无效。")
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	settings, e := a.settingsLocked()
	if e != nil {
		return result, e
	}
	if settings.APIKey == "" {
		return result, errors.New("请先在连接设置保存百炼 API Key。")
	}
	seen := map[string]bool{}
	started, alreadyDone, alreadyRunning, skipped := 0, 0, 0, 0
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		job, err := get[Job](a.db, "jobs", id)
		if err != nil || job.State != "done" {
			skipped++
			continue
		}
		if a.running[id] != nil {
			alreadyRunning++
			continue
		}
		cache, err := get[Cache](a.db, "transcript_edits", id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return result, err
		}
		if cache.Done {
			alreadyDone++
			continue
		}
		t, err := get[Transcript](a.db, "transcripts", id)
		t = reviewableTranscript(t)
		if err != nil || len(t.Segments) == 0 {
			skipped++
			continue
		}
		cache.Enabled = true
		cache.Error = ""
		cache.Total = len(batchesFor(t))
		if err = put(a.db, "transcript_edits", id, cache); err != nil {
			return result, err
		}
		runCtx, abort := context.WithCancel(a.ctx)
		a.running[id] = abort
		a.wg.Add(1)
		go a.proofreading(runCtx, abort, job, t, settings)
		started++
	}
	if started > 0 {
		a.changed()
	}

	return CorrectionReport{started, alreadyDone, alreadyRunning, skipped}, nil
}

type TranscriptView struct {
	TextOnly bool
	Shown    Transcript
	Changes  []transcriptChange
	Sources  []int
	Marks    []int
	Editing  EditingState
}

func (a *App) readTranscript(id string) (TranscriptView, error) {
	var view TranscriptView
	if !uuidPattern.MatchString(id) {
		return view, errors.New("任务编号无效。")
	}
	t, e := get[Transcript](a.db, "transcripts", id)
	if e != nil {
		return view, errors.New("找不到文稿。")
	}
	a.mu.Lock()
	cache, e := get[Cache](a.db, "transcript_edits", id)
	view.Editing = a.editingLocked(id, cache)
	a.mu.Unlock()
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return view, e
	}
	view.TextOnly = len(t.Segments) == 0
	view.Shown = renderTranscript(reviewableTranscript(t), cache, view.Editing.Correction, &view)
	view.Marks, _ = get[[]int](a.db, "app_meta", marksKey(id))
	return view, nil
}

type EditRequest struct {
	Correction             *bool
	Rerun, Cancel, Restore bool
}

func (a *App) edit(id string, input EditRequest) error {
	if !uuidPattern.MatchString(id) {
		return errors.New("任务编号无效。")
	}
	job, e := get[Job](a.db, "jobs", id)
	if e != nil {
		return errors.New("没有找到这项任务。")
	}
	if job.State != "done" {
		return errors.New("文稿尚未生成。")
	}
	t, e := get[Transcript](a.db, "transcripts", job.ID)
	if e != nil {
		return errors.New("找不到文稿。")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	cache, e := get[Cache](a.db, "transcript_edits", job.ID)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	t = reviewableTranscript(t)
	cancel := a.running[job.ID]
	running := cancel != nil
	if input.Restore {
		if !a.editingLocked(job.ID, cache).RestoreAvailable {
			return errors.New("当前没有可恢复的上次纠错稿。")
		}
		cache = *cache.Previous
		cache.Enabled = true
		cache.Error = ""
		if e = put(a.db, "transcript_edits", job.ID, cache); e != nil {
			return e
		}
		a.changed()
		return nil
	}
	if input.Cancel {
		if running {
			if cache.Previous != nil {
				cache = *cache.Previous
			} else {
				cache.Enabled = false
				cache.Error = ""
			}
			if e = put(a.db, "transcript_edits", job.ID, cache); e != nil {
				return e
			}
			cancel()
			a.changed()
		}
		return nil
	}
	rerun := input.Rerun && cache.Done && !running
	if input.Rerun && !rerun {
		return errors.New("当前无法重新纠错，请查看最新进度。")
	}
	starting := rerun || (input.Correction != nil && *input.Correction && !cache.Done && !running)
	var settings Settings
	if starting {
		settings, e = a.settingsLocked()
		if e != nil {
			return e
		}
		if settings.APIKey == "" {
			return errors.New("请先在连接设置保存百炼 API Key。")
		}
		if len(t.Segments) == 0 {
			return errors.New("这份文稿没有可纠错的转写片段。")
		}
	}
	if input.Correction != nil && !(running && cache.Previous != nil) {
		cache.Enabled = *input.Correction
	}
	if rerun {
		saved := cache
		cache = Cache{Previous: &saved}
	}
	if starting {
		cache.Enabled = true
		cache.Error = ""
		cache.Total = len(batchesFor(t))
	}
	if e = put(a.db, "transcript_edits", job.ID, cache); e != nil {
		return e
	}
	if starting {
		ctx, abort := context.WithCancel(a.ctx)
		a.running[job.ID] = abort
		a.wg.Add(1)
		go a.proofreading(ctx, abort, job, t, settings)
	}
	a.changed()
	return nil
}
