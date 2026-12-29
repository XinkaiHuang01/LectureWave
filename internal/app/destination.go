package app

import (
	"cmp"
	"errors"
	"fmt"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/provider"
)

// A job keeps its original destination and model. Never borrow the active
// provider's credentials to query, cancel, retry or submit an earlier job.
func (a *App) serviceForJob(j lecture.Job, s provider.Settings) (provider.Service, error) {
	id := cmp.Or(j.Provider, provider.Bailian)
	profile := s.Profile(provider.Speech, id)
	if id == provider.VolcEngine {
		// The storage bucket and authentication mode are pinned at enqueue.
		// A new bucket must never receive audio from an older job.
		if provider.RetiredVolc(j) {
			return provider.Service{}, errors.New("原转写版本已移除，请配置豆包标准版后重新导入。")
		}
		profile = provider.VolcEndpoint(j)
	}
	if profile.Provider != id || (j.APIBase != "" && profile.Base != j.APIBase) {
		return provider.Service{}, fmt.Errorf("请在音频转写中恢复此任务原来的%s连接。", provider.Name(id))
	}
	if j.ASRModel != "" {
		profile.Model, profile.Whisper = j.ASRModel, j.Whisper
	}
	e, err := provider.Normalize(provider.Speech, profile)
	if err != nil {
		return provider.Service{}, err
	}
	cfg := s.ASR
	if cfg.Provider != id || cfg.TOSHost != e.TOSHost || cfg.OldConsole != e.OldConsole {
		a.mu.Lock()
		cfg = a.loadServiceLocked(provider.Speech, e)
		a.mu.Unlock()
	}
	cfg.Endpoint = e
	if !cfg.Ready() {
		return provider.Service{}, fmt.Errorf("请在音频转写中配置%s连接。", provider.Name(id))
	}
	return cfg, nil
}
