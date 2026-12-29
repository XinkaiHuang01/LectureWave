package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/volcengine/ve-tos-golang-sdk/v2/tos/enum"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/provider"
)

func (a *App) uploadVolc(ctx context.Context, s provider.Service, j lecture.Job, id, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", errors.New("无法打开临时音频。")
	}
	defer f.Close()
	// Persist the cleanup intent before PUT. A crash or response loss must
	// not leave an untracked recording. Each upload gets a fresh random ID.
	_, err = a.db.Exec("INSERT INTO tos_uploads(id,job_id,expires_at) VALUES(?,?,?)", id, j.ID, time.Now().Add(provider.TOSLifetime+30*time.Minute).UnixMilli())
	if err != nil {
		return "", errors.New("无法记录临时音频的清理任务。")
	}
	version, err := provider.TOSTransfer(ctx, s, id, f, "")
	if err != nil {
		if provider.Rejected(err) {
			// In particular, never delete an object that rejected our PUT.
			_, _ = a.db.Exec("DELETE FROM tos_uploads WHERE id=?", id)
		}
		return "", err
	}
	if version != "" {
		if _, err = a.db.Exec("UPDATE tos_uploads SET version=? WHERE id=?", version, id); err != nil {
			_, _ = provider.TOSTransfer(ctx, s, id, nil, version)
			return "", errors.New("无法记录 TOS 对象版本。")
		}
	}
	address, _, err := provider.TOSURL(s, id, enum.HttpMethodGet, "")
	return address, err
}

// Cleanup uses the original bucket and credential scope, even when the user
// has switched providers. Keep unresolved objects until their read URL expires.
func (a *App) cleanTOS() {
	now := time.Now().UnixMilli()
	rows, err := a.db.Query(`SELECT u.id,u.version,j.record FROM tos_uploads u JOIN jobs j ON j.id=u.job_id
		WHERE u.retry_at<=? AND json_extract(j.record,'$.state')<>'sending' AND
		(u.id<>coalesce(json_extract(j.record,'$.cloudId'),'') OR u.expires_at<=? OR
		json_extract(j.record,'$.state') IN ('failed','done','canceled','closed')) LIMIT 12`, now, now)
	if err != nil {
		return
	}
	type pending struct {
		id, version string
		job         lecture.Job
	}
	var due []pending
	for rows.Next() {
		var p pending
		var raw []byte
		if rows.Scan(&p.id, &p.version, &raw) == nil && json.Unmarshal(raw, &p.job) == nil && provider.VolcEndpoint(p.job).VolcStandard() {
			due = append(due, p)
		}
	}
	rows.Close()
	for _, p := range due {
		if a.ctx.Err() != nil {
			return
		}
		a.mu.Lock()
		if a.jobCancels[p.job.ID] != nil {
			a.mu.Unlock()
			continue
		}
		cfg := a.loadServiceLocked(provider.Speech, provider.VolcEndpoint(p.job))
		a.mu.Unlock()
		if _, err := provider.TOSTransfer(a.ctx, cfg, p.id, nil, p.version); err == nil {
			_, _ = a.db.Exec("DELETE FROM tos_uploads WHERE id=?", p.id)
		} else if a.ctx.Err() == nil {
			_, _ = a.db.Exec("UPDATE tos_uploads SET retry_at=? WHERE id=?", time.Now().Add(5*time.Minute).UnixMilli(), p.id)
		}
		a.changed()
	}
}
