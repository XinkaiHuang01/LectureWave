package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"time"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/media"
	"local/lecturewave/internal/provider"
)

// Persist the result and leave the potentially billable state in a single
// transaction. A crash must never silently replay a request with no reply.
func (a *App) savePart(j lecture.Job, progress media.Progress) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	current, err := get[lecture.Job](a.db, "jobs", j.ID)
	if err != nil {
		return err
	}
	if current.State != "transcribing" {
		return context.Canceled
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = put(tx, "transcription_parts", j.ID, progress); err != nil {
		return err
	}
	if err = put(tx, "jobs", j.ID, j); err != nil {
		return err
	}
	return tx.Commit()
}

func (a *App) runDirect(ctx context.Context, j lecture.Job, s provider.Service, path string) {
	failed := func(err error, retry bool) {
		if ctx.Err() != nil {
			return
		}
		j.State, j.Retryable, j.Message = "failed", retry, err.Error()
		_ = a.setJob(j)
	}
	uncertain := func(reason string) {
		if ctx.Err() != nil {
			return
		}
		j.State, j.Retryable = "uncertain", false
		j.Message = fmt.Sprintf("第 %d/%d 段%s，可能已计费，未再次提交。", j.Part, j.Parts, reason)
		_ = a.setJob(j)
	}
	file, err := os.Open(path)
	if err != nil {
		failed(errors.New("无法读取提取的音轨。"), true)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		failed(errors.New("无法读取音轨大小。"), true)
		return
	}
	parts, err := media.SplitTrack(info.Size())
	if err != nil {
		failed(err, false)
		return
	}
	progress, err := get[media.Progress](a.db, "transcription_parts", j.ID)
	if errors.Is(err, sql.ErrNoRows) && j.CompletedParts == 0 {
		progress.Size = info.Size()
		progress.Breaks = media.PauseBreaks(ctx, file, parts)
	} else if err != nil || progress.Size != info.Size() || len(progress.Results) != j.CompletedParts || len(progress.Results) > len(parts) || len(parts) != j.Parts {
		failed(errors.New("音轨与已完成的分段不一致。为避免重复计费，已停止处理。"), false)
		return
	}
	if !media.ApplyBreaks(parts, progress.Breaks) {
		failed(errors.New("无法恢复原分段位置。为避免重复计费，已停止处理。"), false)
		return
	}
	j.Parts = len(parts)
	for i := len(progress.Results); i < len(parts); i++ {
		if ctx.Err() != nil {
			return
		}
		audio, err := parts[i].Read(file)
		if err != nil {
			failed(err, false)
			return
		}
		requestCtx, cancel := context.WithTimeout(ctx, provider.DirectTimeout)
		req, err := provider.DirectRequest(requestCtx, s, audio, j.Terms)
		if err != nil {
			cancel()
			failed(err, false)
			return
		}
		j.State, j.Part, j.SubmittedAt = "transcribing", i+1, time.Now().UnixMilli()
		if a.setJob(j) != nil {
			cancel()
			return
		}
		t, err := provider.TranscribeDirect(req, s.Provider)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if provider.Rejected(err) {
				failed(fmt.Errorf("第 %d/%d 段，%w", j.Part, j.Parts, err), true)
			} else {
				uncertain("未收到完整结果")
			}
			return
		}
		progress.Results = append(progress.Results, t)
		j.CompletedParts = len(progress.Results)
		j.State = "sending"
		if err = a.savePart(j, progress); err != nil {
			j.CompletedParts = i
			if !errors.Is(err, context.Canceled) {
				uncertain("结果未能保存")
			}
			return
		}
	}
	t := progress.Join(parts)
	if t.Text == "" {
		failed(errors.New(provider.Name(s.Provider)+"没有识别到有效语音。"), false)
		return
	}
	if err = a.finish(j, t); err != nil && !errors.Is(err, context.Canceled) {
		failed(errors.New("文稿保存失败。重试会使用已完成的分段。"), true)
	}
}
