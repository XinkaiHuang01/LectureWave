package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var mediaExtensions = strings.Fields(".mp4 .mov .m4v .mkv .webm .avi .flv .ts .mts .m2ts .mpg .mpeg .wmv .mp3 .wav .m4a .aac .flac .ogg .opus .wma")

const demuxers = "mov,matroska,webm,avi,mpegts,mp3,wav,aac,ogg,flac,asf,flv,mpeg"
const maxSize = 5 << 30

type LocalFile struct {
	Path, Name, Relative string
	Size, Modified       int64
}

func inspectPath(path, relative string) (LocalFile, error) {
	var file LocalFile
	if !filepath.IsAbs(path) || !slices.Contains(mediaExtensions, strings.ToLower(filepath.Ext(path))) {
		return file, errors.New("请选择支持的本地视频或音频。")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxSize {
		return file, errors.New("文件为空、不可访问或超过 5 GiB。")
	}
	return LocalFile{path, filepath.Base(path), relative, info.Size(), info.ModTime().UnixMilli()}, nil
}
func pathsToFiles(paths []string) ([]LocalFile, error) {
	list := []LocalFile{}
	for _, path := range paths {
		info, e := os.Stat(path)
		if e != nil {
			continue
		}
		if !info.IsDir() {
			if f, e := inspectPath(path, ""); e == nil {
				list = append(list, f)
			}
			continue
		}
		if e := filepath.WalkDir(path, func(p string, d os.DirEntry, e error) error {
			if e != nil {
				if p == path {
					return e
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() && p != path && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			if !d.IsDir() {
				rel, _ := filepath.Rel(filepath.Dir(path), p)
				if f, e := inspectPath(p, filepath.ToSlash(rel)); e == nil {
					list = append(list, f)
				}
			}
			return nil
		}); e != nil {
			return nil, e
		}
	}
	if len(paths) > 0 && len(list) == 0 {
		return nil, errors.New("没有找到可转写且未超过 5 GiB 的音视频文件。")
	}
	return list, nil
}

// A fresh import has a fresh UUID. Check the source as well, including
// unresolved submissions from earlier runs. Call under a.mu when enqueuing.
func (a *App) checkSource(j Job, preparing bool) error {
	rows, err := a.db.Query(`SELECT record FROM jobs WHERE id<>? AND
		json_extract(record,'$.state') IN ('queued','extracting','sending','submitting','recognizing','uncertain') ORDER BY id`, j.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var info os.FileInfo
	var matches []string
	var message string
	for rows.Next() {
		var raw []byte
		var other Job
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

func (a *App) addJob(path, id, course, words string) (ImportResult, error) {
	return a.importJob(path, id, course, words, "")
}

func (a *App) importJob(path, id, course, words, previous string) (ImportResult, error) {
	if previous != "" {
		for _, match := range strings.Split(previous, ",") {
			if !uuidPattern.MatchString(match) {
				return ImportResult{}, errors.New("请重新核查文件。")
			}
		}
	}
	s, e := a.settings()
	if e != nil {
		return ImportResult{}, e
	}
	if s.APIKey == "" {
		return ImportResult{}, errors.New("请先在连接设置填写百炼 API Key。")
	}
	if !uuidPattern.MatchString(id) {
		return ImportResult{}, errors.New("任务编号无效。")
	}
	if existing, e := get[Job](a.db, "jobs", id); e == nil && existing.ID == id {
		return ImportResult{ID: id}, nil
	} else if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return ImportResult{}, e
	}
	f, e := inspectPath(path, "")
	if e != nil {
		return ImportResult{}, e
	}
	terms := splitTerms(words)
	if len(terms) == 0 && s.AutoFill != nil && *s.AutoFill {
		return ImportResult{}, errors.New("尚未取得专业热词。请重新生成、手动填写，或关闭自动填写后再开始转写。")
	}
	if len(terms) > 40 || utf8.RuneCountInString(strings.Join(terms, "")) > 350 {
		return ImportResult{}, errors.New("请将热词限制在 40 个、共 350 字以内。")
	}
	j := Job{ID: id, Name: cleanName(f.Name, 150), Course: first(cleanName(course, 50), "未分类"), Terms: terms, Provider: "bailian", Size: f.Size, State: "queued", SourcePath: f.Path}
	j.SourceDigest, e = readSource(f.Path, f.Size)
	if e != nil {
		return ImportResult{}, e
	}
	j.AllowSource = previous
	a.mu.Lock()
	defer a.mu.Unlock()
	// Another call can have completed while we read the bounded sample.
	if _, e := get[Job](a.db, "jobs", id); e == nil {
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
func (a *App) extract(ctx context.Context, job Job) (string, float64, error) {
	if _, e := inspectPath(job.SourcePath, ""); e != nil {
		return "", 0, e
	}
	dir := filepath.Join(a.root, "media", job.ID)
	if e := os.MkdirAll(dir, 0700); e != nil {
		return "", 0, e
	}
	target := filepath.Join(dir, "audio.mp3")
	opts := []string{"-v", "error", "-protocol_whitelist", "file,pipe", "-format_whitelist", demuxers}
	probe, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	args := append(append([]string{}, opts...), "-select_streams", "a:0", "-show_entries", "format=duration:stream=codec_type", "-of", "json", "-i", job.SourcePath)
	raw, e := mediaCommand(probe, a.mediaPath("ffprobe"), args...).Output()
	if e != nil {
		return "", 0, errors.New("无法确认媒体时长，请检查文件是否可以正常播放。")
	}
	var data struct {
		Streams []json.RawMessage
		Format  struct{ Duration string }
	}
	if json.Unmarshal(raw, &data) != nil || len(data.Streams) == 0 {
		return "", 0, errors.New("该视频没有可转写的音轨。")
	}
	duration, e := strconv.ParseFloat(data.Format.Duration, 64)
	if e != nil || duration <= 0 || duration > 12*3600 {
		return "", 0, errors.New("音频时长无效或超过 12 小时。")
	}
	// Classroom recorders can repeat or skip audio timestamps. Align the
	// extracted track to the video's time base so subtitle cues stay in sync.
	extract, cancelExtract := context.WithTimeout(ctx, time.Hour)
	defer cancelExtract()
	args = append(append([]string{}, opts...), "-nostdin", "-y", "-i", job.SourcePath, "-map", "0:a:0", "-vn", "-af", "aresample=async=1:first_pts=0", "-ac", "1", "-ar", "16000", "-c:a", "libmp3lame", "-b:a", "48k", target)
	if e = mediaCommand(extract, a.mediaPath("ffmpeg"), args...).Run(); e != nil {
		return "", 0, errors.New("音轨提取失败，请检查媒体文件。")
	}
	return target, duration, nil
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
	case "queued", "extracting", "sending", "submitting", "recognizing", "uncertain":
		return true
	}
	return false
}

func (a *App) beginJob(id string) (context.Context, func(), bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	current, err := get[Job](a.db, "jobs", id)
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
		current, _ := get[Job](a.db, "jobs", id)
		a.mu.Unlock()
		if current.State == "canceled" || current.State == "closed" {
			_ = os.RemoveAll(filepath.Join(a.root, "media", id))
		}
	}, true
}

func (a *App) cancelRemote(job Job) {
	if !uuidPattern.MatchString(job.CloudID) {
		return
	}
	settings, err := a.settings()
	if err != nil || settings.APIKey == "" {
		return
	}
	settings, err = mergeSettings(Settings{APIBase: first(job.APIBase, settings.APIBase)}, settings)
	if err != nil {
		return
	}
	var response map[string]any
	if requestJSON(a.ctx, 10*time.Second, "POST", settings.APIBase+"/tasks/"+job.CloudID+"/cancel", settings.APIKey, "取消百炼任务", nil, nil, &response) != nil {
		return
	}
	a.mu.Lock()
	current, err := get[Job](a.db, "jobs", job.ID)
	if err == nil && current.State == "canceled" {
		current.Message = "已向百炼提交取消请求。"
		_ = put(a.db, "jobs", job.ID, current)
	}
	a.mu.Unlock()
	a.changed()
}

func (a *App) cancelJob(id string, reviewed bool) error {
	if !uuidPattern.MatchString(id) {
		return errors.New("任务编号无效。")
	}
	a.mu.Lock()
	job, err := get[Job](a.db, "jobs", id)
	if err != nil {
		a.mu.Unlock()
		return err
	}
	if (job.State == "canceled" && !reviewed) || (job.State == "closed" && reviewed) {
		a.mu.Unlock()
		return nil
	}
	if job.State == "submitting" {
		a.mu.Unlock()
		return errors.New("正在等待百炼返回任务编号，请稍后查看提交结果。")
	}
	if reviewed != (job.State == "uncertain" && job.CloudID == "") {
		a.mu.Unlock()
		return errors.New("请先核查原任务的提交和计费情况。")
	}
	if !cancellableJob(job.State) {
		a.mu.Unlock()
		return errors.New("任务已结束。")
	}
	job.State = "canceled"
	job.SourceDigest, job.AllowSource = "", ""
	if reviewed {
		job.State = "closed"
		job.Message = "仅结束本地跟踪，未撤销云端任务。重新导入可能再次计费。"
	} else if job.CloudID != "" {
		job.Message = "已停止本地处理，已提交的云端任务可能继续执行。"
	} else {
		job.Message = ""
	}
	job.Retryable = false
	err = put(a.db, "jobs", id, job)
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
	if !uuidPattern.MatchString(id) {
		return errors.New("任务编号无效。")
	}
	a.mu.Lock()
	j, err := get[Job](a.db, "jobs", id)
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

func (a *App) setJob(j Job) error {
	a.mu.Lock()
	current, e := get[Job](a.db, "jobs", j.ID)
	if e == nil && (current.State == "canceled" || current.State == "closed") {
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
func (a *App) prepare(j Job, s Settings) {
	ctx, done, ok := a.beginJob(j.ID)
	if !ok {
		return
	}
	defer done()
	// A worker may still hold an old queue snapshot. Re-read only after
	// acquiring this job's exclusive slot, before extracting or submitting.
	current, err := get[Job](a.db, "jobs", j.ID)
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
	digest, err := readSource(j.SourcePath, j.Size)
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
	file, duration, e := a.extract(ctx, j)
	if e != nil {
		failed(e, true)
		return
	}
	j.State = "sending"
	j.Duration = duration
	if a.setJob(j) != nil {
		return
	}
	remote, e := uploadAudio(ctx, s, j.ID, file)
	if e != nil {
		failed(e, true)
		return
	}
	j.State = "submitting"
	j.SubmittedAt = time.Now().UnixMilli()
	if a.setJob(j) != nil {
		return
	}
	id, e := submitAudio(a.ctx, s, remote, j.Terms)
	if e != nil {
		var ce cloudError
		if errors.As(e, &ce) && ce.Status >= 400 && ce.Status < 500 && ce.Status != 408 {
			failed(e, true)
		} else {
			j.State = "uncertain"
			j.Message = "未收到百炼任务编号。为避免重复计费，程序没有再次提交。"
			_ = a.setJob(j)
		}
		return
	}
	j.CloudID = id
	j.SourceDigest = ""
	j.APIBase = s.APIBase
	j.State = "recognizing"
	j.NextQuery = time.Now().Add(6 * time.Second).UnixMilli()
	if err := a.setJob(j); err == nil {
		_ = os.RemoveAll(filepath.Join(a.root, "media", j.ID))
	} else if errors.Is(err, context.Canceled) {
		a.cancelRemote(j)
	}
}
func (a *App) finish(j Job, t Transcript) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	current, e := get[Job](a.db, "jobs", j.ID)
	if e != nil {
		return e
	}
	if current.State == "canceled" || current.State == "closed" {
		return context.Canceled
	}
	j.Message = ""
	course := j.Course
	if course == "." || course == ".." || course == "" {
		course = "未分类"
	}
	archive := filepath.Join(a.root, "文稿", cleanName(course, 50))
	if e := os.MkdirAll(archive, 0700); e == nil {
		e = os.WriteFile(filepath.Join(archive, cleanName(strings.TrimSuffix(j.Name, filepath.Ext(j.Name)), 140)+" · "+j.ID[:8]+".md"), []byte(document(j, t, "md")), 0600)
		if e != nil {
			j.Message = "已转写。自动归档写入失败，请从列表导出。"
		}
	} else {
		j.Message = "已转写。自动归档写入失败，请从列表导出。"
	}
	tx, e := a.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	j.Subtitles = t.hasSubtitles()
	j.State = "done"
	j.SourcePath = ""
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
func (a *App) checkCloud(j Job, s Settings) {
	ctx, done, ok := a.beginJob(j.ID)
	if !ok {
		return
	}
	defer done()
	j.NextQuery = time.Now().Add(6 * time.Second).UnixMilli()
	state, t, message, e := pollAudio(ctx, s, j)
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
	_ = a.setJob(j)
}
func (a *App) workers() error {
	stored, e := a.jobs()
	if e != nil {
		return e
	}
	for _, j := range stored {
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
		if j.State == "submitting" {
			j.State = "uncertain"
			j.Message = "上次退出时未收到任务编号，程序没有再次提交。"
			_ = a.setJob(j)
		}
	}
	a.wg.Add(2)
	go func() {
		defer a.wg.Done()
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for a.ctx.Err() == nil {
			s, _ := a.settings()
			if s.APIKey != "" {
				jobs, _ := a.jobs()
				for i := len(jobs) - 1; i >= 0 && a.ctx.Err() == nil; i-- {
					if jobs[i].State == "queued" {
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
			s, _ := a.settings()
			if s.APIKey == "" {
				continue
			}
			jobs, _ := a.jobs()
			for _, j := range jobs {
				if a.ctx.Err() != nil {
					return
				}
				if uuidPattern.MatchString(j.CloudID) && (j.State == "recognizing" || j.State == "uncertain") && j.NextQuery <= time.Now().UnixMilli() {
					a.checkCloud(j, s)
				}
			}
		}
	}()
	return nil
}
