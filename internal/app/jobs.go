package app

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/media"
	"local/lecturewave/internal/provider"
)

// A fresh import has a fresh UUID. Check the source as well, including
// unresolved submissions from earlier runs. Call under a.mu when enqueuing.
func (a *App) checkSource(j lecture.Job, preparing bool) error {
	rows, err := a.db.Query(`SELECT record FROM jobs WHERE id<>? AND
		json_extract(record,'$.state') IN ('queued','extracting','sending','submitting','transcribing','recognizing','uncertain') ORDER BY id`, j.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var info os.FileInfo
	var matches []string
	var message string
	for rows.Next() {
		var raw []byte
		var other lecture.Job
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &other); err != nil {
			return err
		}
		if preparing && other.State == "queued" {
			continue
		}
		samePath := filepath.Clean(j.SourcePath) == filepath.Clean(other.SourcePath)
		if other.State == "uncertain" && other.CloudID == "" {
			if err := submissionConflict(j, other, samePath); err != nil {
				var warning *sourceWarning
				if !errors.As(err, &warning) {
					return err
				}
				matches = append(matches, warning.id)
				message = warning.message
			}
			continue
		}
		if other.SourcePath == "" {
			continue
		}
		if !samePath {
			if j.Size != other.Size {
				continue
			}
			if info == nil {
				info, _ = os.Stat(j.SourcePath)
			}
			if info == nil || info.Size() != other.Size {
				continue
			}
			old, err := os.Stat(other.SourcePath)
			if err != nil || !os.SameFile(info, old) {
				continue
			}
		}
		return errors.New("该文件已有进行中的任务，请在文稿库中查看。")
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(matches) > 0 && strings.Join(matches, ",") != j.AllowSource {
		if len(matches) > 1 {
			message = "有 " + strconv.Itoa(len(matches)) + " 项待核查记录可能与此文件重复，无法确认内容一致，原任务可能已计费。"
		}
		return &sourceWarning{strings.Join(matches, ","), message}
	}
	return nil
}

// A possible duplicate is never queued until the user confirms the exact
// set of unresolved submissions reported by checkSource.
type ImportResult struct {
	ID, Warning, Previous string
}

func (a *App) enqueue(s provider.Settings, path, id, course, words, previous string) (ImportResult, error) {
	if previous != "" {
		for _, match := range strings.Split(previous, ",") {
			if !lecture.ValidID(match) {
				return ImportResult{}, errors.New("请重新核查文件。")
			}
		}
	}
	if !s.ASR.Ready() {
		return ImportResult{}, errors.New("请先在连接设置中配置音频转写。")
	}
	if !lecture.ValidID(id) {
		return ImportResult{}, errors.New("任务编号无效。")
	}
	if existing, e := get[lecture.Job](a.db, "jobs", id); e == nil && existing.ID == id {
		return ImportResult{ID: id}, nil
	} else if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return ImportResult{}, e
	}
	f, e := media.InspectPath(path, "")
	if e != nil {
		return ImportResult{}, e
	}
	terms := lecture.SplitTerms(words)
	if len(terms) == 0 && s.AutoFillEnabled() {
		return ImportResult{}, errors.New("尚未取得专业热词。请重新生成、手动填写，或关闭自动填写后再开始转写。")
	}
	if len(terms) > 40 || utf8.RuneCountInString(strings.Join(terms, "")) > 350 {
		return ImportResult{}, errors.New("请将热词限制在 40 个、共 350 字以内。")
	}
	if err := s.ASR.ValidateTerms(terms); err != nil {
		return ImportResult{}, err
	}
	j := lecture.Job{ID: id, Name: lecture.CleanName(f.Name, 150), Course: cmp.Or(lecture.CleanName(course, 50), "未分类"), Terms: terms, Provider: s.ASR.Provider, APIBase: s.ASR.Base, ASRModel: s.ASR.Model, Whisper: s.ASR.Whisper, Size: f.Size, State: "queued", SourcePath: f.Path}
	j.TOSHost, j.OldConsole = s.ASR.TOSHost, s.ASR.OldConsole
	j.SourceDigest, e = media.ReadSource(f.Path, f.Size)
	if e != nil {
		return ImportResult{}, e
	}
	j.AllowSource = previous
	a.mu.Lock()
	defer a.mu.Unlock()
	// Another call can have completed while we read the bounded sample.
	if _, e := get[lecture.Job](a.db, "jobs", id); e == nil {
		return ImportResult{ID: id}, nil
	} else if !errors.Is(e, sql.ErrNoRows) {
		return ImportResult{}, e
	}
	if e = a.checkSource(j, false); e != nil {
		var warning *sourceWarning
		if errors.As(e, &warning) {
			return ImportResult{Warning: warning.message, Previous: warning.id}, nil
		}
		return ImportResult{}, e
	}
	if e = put(a.db, "jobs", id, j); e != nil {
		return ImportResult{}, e
	}
	a.notifyWorker()
	a.changed()
	return ImportResult{ID: id}, nil
}

func (a *App) changed() {
	if a.refresh != nil {
		a.refresh()
	}
}

func (a *App) notifyWorker() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

func cancellableJob(state string) bool {
	switch state {
	case "queued", "extracting", "sending", "submitting", "transcribing", "recognizing", "uncertain":
		return true
	}
	return false
}

func (a *App) beginJob(id string) (context.Context, func(), bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	current, err := get[lecture.Job](a.db, "jobs", id)
	if err != nil || !cancellableJob(current.State) || a.jobCancels[id] != nil {
		return nil, nil, false
	}
	ctx, cancel := context.WithCancel(a.ctx)
	if a.jobCancels == nil {
		a.jobCancels = make(map[string]context.CancelFunc)
	}
	a.jobCancels[id] = cancel
	return ctx, func() {
		cancel()
		a.mu.Lock()
		delete(a.jobCancels, id)
		current, _ := get[lecture.Job](a.db, "jobs", id)
		a.mu.Unlock()
		if current.State == "canceled" || current.State == "closed" {
			_ = os.RemoveAll(filepath.Join(a.root, "media", id))
		}
	}, true
}

func (a *App) cancelRemote(job lecture.Job) {
	if cmp.Or(job.Provider, provider.Bailian) != provider.Bailian || !provider.ValidCloudID(job) {
		return
	}
	settings, err := a.settings()
	if err != nil {
		return
	}
	cfg, err := a.serviceForJob(job, settings)
	if err != nil {
		return
	}
	if provider.CancelBailian(a.ctx, cfg, job.CloudID) != nil {
		return
	}
	a.mu.Lock()
	current, err := get[lecture.Job](a.db, "jobs", job.ID)
	if err == nil && current.State == "canceled" {
		current.Message = "已向百炼提交取消请求。"
		_ = put(a.db, "jobs", job.ID, current)
	}
	a.mu.Unlock()
	a.changed()
}

func (a *App) cancelJob(id string, reviewed bool) error {
	if !lecture.ValidID(id) {
		return errors.New("任务编号无效。")
	}
	a.mu.Lock()
	job, err := get[lecture.Job](a.db, "jobs", id)
	if err != nil {
		a.mu.Unlock()
		return err
	}
	if (job.State == "canceled" && !reviewed) || (job.State == "closed" && reviewed) {
		a.mu.Unlock()
		return nil
	}
	if job.State == "submitting" && job.Provider != provider.IFlytek {
		a.mu.Unlock()
		return errors.New("正在等待服务商返回任务编号，请稍后查看提交结果。")
	}
	if reviewed != (job.State == "uncertain" && job.CloudID == "") {
		a.mu.Unlock()
		return errors.New("请先核查原任务的提交和计费情况。")
	}
	if !cancellableJob(job.State) {
		a.mu.Unlock()
		return errors.New("任务已结束。")
	}
	inFlight := job.State == "transcribing" || job.State == "submitting"
	job.State = "canceled"
	if !inFlight {
		job.SourceDigest, job.AllowSource = "", ""
	}
	if reviewed {
		job.State = "closed"
		job.Message = "仅结束本地跟踪，未撤销云端任务。重新导入可能再次计费。"
	} else if inFlight {
		job.State, job.Message = "uncertain", "已停止本地处理，本次请求可能已计费，请核查。"
	} else if job.CloudID != "" {
		job.Message = "已停止本地处理，已提交的云端任务可能继续执行。"
	} else {
		job.Message = ""
	}
	job.Retryable = false
	err = put(a.db, "jobs", id, job)
	if err == nil && job.State != "uncertain" {
		_, _ = a.db.Exec("DELETE FROM transcription_parts WHERE id=?", id)
	}
	cancel := a.jobCancels[id]
	if err == nil && cancel != nil {
		cancel()
	}
	a.mu.Unlock()
	if err != nil {
		return err
	}
	if cancel == nil {
		_ = os.RemoveAll(filepath.Join(a.root, "media", id))
	}
	if job.CloudID != "" {
		a.wg.Add(1)
		go func() { defer a.wg.Done(); a.cancelRemote(job) }()
	}
	a.changed()
	return nil
}

// Re-read under the same lock as cancellation and completion. A delayed
// retry must never rewind a newer worker state or enqueue a submitted job.
func (a *App) retryJob(id string) error {
	return a.retryAfterReview(id, nil)
}

func canResumeParts(j lecture.Job) bool {
	return j.State == "uncertain" && !j.CanQuery && j.CloudID == "" && j.CompletedParts > 0 &&
		j.Part == j.CompletedParts+1 && j.Part <= j.Parts && j.SubmittedAt > 0 && (provider.Endpoint{Provider: j.Provider}).Direct()
}

// Reviewing one uncertain part cannot authorize another, even in the
// same job. Ordinary retries never carry this explicit acknowledgement.
func (a *App) retryAfterReview(id string, reviewed *lecture.Job) error {
	if !lecture.ValidID(id) {
		return errors.New("任务编号无效。")
	}
	a.mu.Lock()
	j, err := get[lecture.Job](a.db, "jobs", id)
	if err == nil && provider.RetiredVolc(j) {
		err = errors.New("原转写版本已移除，请配置标准版并重新导入。")
	}
	if err == nil && reviewed != nil {
		if !canResumeParts(j) || j.SourcePath == "" || a.jobCancels[id] != nil || reviewed.ID != id || reviewed.Part != j.Part || reviewed.SubmittedAt != j.SubmittedAt {
			err = errors.New("分段状态已变化，请重新核查。")
		} else {
			j.State, j.Retryable = "failed", true
		}
	}
	if err == nil {
		switch {
		case (j.State == "recognizing" || j.State == "uncertain") && j.CloudID != "":
			j.NextQuery = 0
			j.State, j.Message = "recognizing", ""
		case j.State == "failed" && j.Retryable && j.SourcePath != "" && j.CloudID == "":
			j.AllowSource = ""
			if err = a.checkSource(j, false); err != nil {
				var warning *sourceWarning
				if errors.As(err, &warning) {
					err = errors.New(warning.message + "请重新选择文件，单独核查。")
				}
				break
			}
			j.State, j.Message, j.Retryable = "queued", "", false
		default:
			err = errors.New("任务状态已变化，无法重试。请查看最新进度。")
		}
	}
	if err == nil {
		err = put(a.db, "jobs", id, j)
	}
	a.mu.Unlock()
	if err == nil {
		a.notifyWorker()
		a.changed()
	}
	return err
}

func (a *App) setJob(j lecture.Job) error {
	a.mu.Lock()
	current, e := get[lecture.Job](a.db, "jobs", j.ID)
	if e == nil && (current.State == "canceled" || current.State == "closed" || current.State == "uncertain" && current.CloudID == "") {
		e = context.Canceled
	}
	if e == nil {
		e = put(a.db, "jobs", j.ID, j)
	}
	a.mu.Unlock()
	if e == nil {
		a.changed()
	}
	return e
}

func (a *App) prepare(j lecture.Job, s provider.Settings) {
	ctx, done, ok := a.beginJob(j.ID)
	if !ok {
		return
	}
	defer done()
	// A worker may still hold an old queue snapshot. Re-read only after
	// acquiring this job's exclusive slot, before extracting or submitting.
	current, err := get[lecture.Job](a.db, "jobs", j.ID)
	if err != nil || current.State != "queued" || current.CloudID != "" {
		return
	}
	j = current
	j.State = "extracting"
	j.Message = ""
	j.Retryable = false
	if a.setJob(j) != nil {
		return
	}
	failed := func(err error, retry bool) {
		if ctx.Err() != nil {
			return
		}
		j.State = "failed"
		j.Message = err.Error()
		j.Retryable = retry
		_ = a.setJob(j)
	}
	// Older versions could leave a duplicate in the queue at shutdown.
	digest, err := media.ReadSource(j.SourcePath, j.Size)
	if err != nil {
		failed(err, true)
		return
	}
	if j.SourceDigest != "" && j.SourceDigest != digest {
		failed(errors.New("排队期间文件内容已变化，请重新选择。"), false)
		return
	}
	j.SourceDigest = digest
	if err := a.checkSource(j, true); err != nil {
		var warning *sourceWarning
		if errors.As(err, &warning) {
			failed(errors.New(warning.message+"请重新选择文件，单独核查。"), false)
			return
		}
		failed(err, true)
		return
	}
	j.AllowSource = ""
	cfg, err := a.serviceForJob(j, s)
	if err != nil {
		failed(err, true)
		return
	}
	j.Provider, j.APIBase, j.ASRModel = cfg.Provider, cfg.Base, cfg.Model
	defer os.RemoveAll(filepath.Join(a.root, "media", j.ID))
	file, duration, e := media.Extract(ctx, a.root, j, cfg.Direct())
	if e != nil {
		failed(e, true)
		return
	}
	j.State = "sending"
	j.Duration = duration
	if a.setJob(j) != nil {
		return
	}
	if cfg.Direct() {
		a.runDirect(ctx, j, cfg, file)
		return
	}
	var remote, id string
	switch cfg.Provider {
	case provider.VolcEngine:
		if duration >= 5*3600 {
			failed(errors.New("豆包标准版要求音频短于 5 小时，请分段后导入。"), false)
			return
		}
		id = uuid.NewString()
		remote, e = a.uploadVolc(ctx, cfg, j, id, file)
	case provider.IFlytek:
		if duration > 5*3600 {
			failed(errors.New("讯飞单次转写最长 5 小时，请分段后导入。"), false)
			return
		}
		// Upload itself creates a billable order. Record the submission
		// state and nonce before a single byte leaves this process.
		j.QueryNonce = rand.Text()[:16]
	case provider.AssemblyAI:
		if duration > 10*3600 {
			failed(errors.New("AssemblyAI 单次转写最长 10 小时，请分段后导入。"), false)
			return
		}
		remote, e = provider.UploadAssembly(ctx, cfg, file)
	case provider.Bailian:
		remote, e = provider.UploadBailian(ctx, cfg, j.ID, file)
	}
	if e != nil {
		failed(e, true)
		return
	}
	j.State = "submitting"
	j.SubmittedAt = time.Now().UnixMilli()
	// Volcengine accepts a client-generated ID. Persist it before POST so a
	// crash after acceptance can recover by query instead of resubmission.
	j.CloudID = id
	if a.setJob(j) != nil {
		return
	}
	switch cfg.Provider {
	case provider.VolcEngine:
		e = provider.SubmitVolc(ctx, cfg, j, remote)
	case provider.IFlytek:
		id, e = provider.SubmitIfly(ctx, cfg, file, j)
	case provider.AssemblyAI:
		id, e = provider.SubmitAssembly(a.ctx, cfg, remote, j.Terms)
	case provider.Bailian:
		id, e = provider.SubmitBailian(a.ctx, cfg, remote, j.Terms)
	}
	if e != nil {
		if provider.Rejected(e) {
			j.CloudID = ""
			failed(e, true)
		} else {
			j.State = "uncertain"
			j.Message = "未收到" + provider.Name(j.Provider) + "任务编号。为避免重复计费，程序没有再次提交。"
			if j.CloudID != "" {
				j.Message = "未收到提交确认，将按原编号查询，不会重新提交。"
				j.NextQuery = time.Now().Add(6 * time.Second).UnixMilli()
			}
			_ = a.setJob(j)
		}
		return
	}
	j.CloudID = id
	j.SourceDigest = ""
	j.State = "recognizing"
	j.NextQuery = time.Now().Add(6 * time.Second).UnixMilli()
	if err := a.setJob(j); errors.Is(err, context.Canceled) {
		a.cancelRemote(j)
	}
}

func (a *App) finish(j lecture.Job, t lecture.Transcript) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	current, e := get[lecture.Job](a.db, "jobs", j.ID)
	if e != nil {
		return e
	}
	if current.State == "canceled" || current.State == "closed" {
		return context.Canceled
	}
	j.Message = ""
	tx, e := a.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	j.Subtitles = t.HasSubtitles()
	j.State = "done"
	j.SourcePath, j.SourceDigest, j.AllowSource = "", "", ""
	if _, e = tx.Exec("DELETE FROM transcription_parts WHERE id=?", j.ID); e != nil {
		return e
	}
	if e = put(tx, "transcripts", j.ID, t); e != nil {
		return e
	}
	if e = put(tx, "jobs", j.ID, j); e != nil {
		return e
	}
	if e = tx.Commit(); e == nil {
		a.changed()
	}
	return e
}

// A confirmed configuration problem needs a user-initiated query, not
// another automatic poll. retryJob resets NextQuery to zero.
const manualQuery int64 = -1

func (a *App) checkCloud(j lecture.Job, s provider.Settings) {
	ctx, done, ok := a.beginJob(j.ID)
	if !ok {
		return
	}
	defer done()
	j.NextQuery = time.Now().Add(6 * time.Second).UnixMilli()
	if !provider.ValidCloudID(j) {
		return
	}
	cfg, e := a.serviceForJob(j, s)
	if e != nil {
		j.NextQuery = time.Now().Add(30 * time.Second).UnixMilli()
		j.State, j.Message = "uncertain", e.Error()
		_ = a.setJob(j)
		return
	}
	var state, message string
	var t lecture.Transcript
	switch cfg.Provider {
	case provider.VolcEngine:
		state, t, message, e = provider.PollVolc(ctx, cfg, j)
	case provider.IFlytek:
		state, t, message, e = provider.PollIfly(ctx, cfg, j)
	case provider.AssemblyAI:
		state, t, message, e = provider.PollAssembly(ctx, cfg, j)
	case provider.Bailian:
		state, t, message, e = provider.PollBailian(ctx, cfg, j)
	}
	if ctx.Err() != nil {
		return
	}
	if e == nil && state == "done" {
		e = a.finish(j, t)
		if e == nil {
			return
		}
	}
	if e != nil {
		j.NextQuery = time.Now().Add(30 * time.Second).UnixMilli()
		j.State = "uncertain"
		j.Message = "查询暂时失败。稍后会自动查询原任务，也可手动查询，不会重新提交。"
		_ = a.setJob(j)
		return
	}
	j.State = state
	j.Message = message
	if state == "uncertain" {
		j.NextQuery = manualQuery
	}
	_ = a.setJob(j)
}

func (a *App) workers() error {
	stored, e := a.jobs()
	if e != nil {
		return e
	}
	for _, j := range stored {
		// A process killed during extraction or upload cannot run defers.
		// The only resumable data is the checkpoint, never the temporary MP3.
		if lecture.ValidID(j.ID) && (j.State == "extracting" || j.State == "sending" || j.State == "submitting" || j.State == "transcribing") {
			_ = os.RemoveAll(filepath.Join(a.root, "media", j.ID))
		}
		if provider.RetiredVolc(j) && (j.State == "queued" || j.State == "extracting" || j.State == "sending" || j.State == "failed" && j.Retryable) {
			j.State, j.Retryable = "failed", false
			j.Message = "原转写版本已移除，请核对用量后选择标准版并重新导入。"
			if err := a.setJob(j); err != nil {
				return err
			}
			continue
		}
		if j.CloudID != "" && (j.State == "queued" || j.State == "extracting" || j.State == "sending" || j.State == "submitting") {
			j.State = "uncertain"
			j.Message = "已有云端任务编号，将继续查询原任务。"
			j.Retryable = false
			if err := a.setJob(j); err != nil {
				return err
			}
			continue
		}
		if j.State == "extracting" || j.State == "sending" {
			j.State = "queued"
			_ = a.setJob(j)
		}
		if j.State == "transcribing" {
			j.State, j.Message = "uncertain", "上次退出时未收到分段结果，可能已计费，未再次提交。"
			if err := a.setJob(j); err != nil {
				return err
			}
		}
		if j.State == "submitting" {
			j.State = "uncertain"
			j.Message = "上次退出时未收到任务编号，程序没有再次提交。"
			_ = a.setJob(j)
		}
	}
	a.wg.Add(3)
	go func() {
		defer a.wg.Done()
		tick := time.NewTicker(5 * time.Second)
		defer tick.Stop()
		for a.ctx.Err() == nil {
			a.cleanTOS()
			select {
			case <-a.ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	go func() {
		defer a.wg.Done()
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for a.ctx.Err() == nil {
			jobs, _ := a.jobs()
			for i := len(jobs) - 1; i >= 0 && a.ctx.Err() == nil; i-- {
				if jobs[i].State == "queued" {
					if s, err := a.settings(); err == nil {
						a.prepare(jobs[i], s)
					}
				}
			}
			select {
			case <-a.ctx.Done():
				return
			case <-tick.C:
			case <-a.wake:
			}
		}
	}()
	go func() {
		defer a.wg.Done()
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-tick.C:
			}
			jobs, _ := a.jobs()
			for _, j := range jobs {
				if a.ctx.Err() != nil {
					return
				}
				if provider.ValidCloudID(j) && (j.State == "recognizing" || j.State == "uncertain") && j.NextQuery != manualQuery && j.NextQuery <= time.Now().UnixMilli() {
					if s, err := a.settings(); err == nil {
						a.checkCloud(j, s)
					}
				}
			}
		}
	}()
	return nil
}
