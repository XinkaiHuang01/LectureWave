package app

import (
	"context"
	"time"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/provider"
)

func (a *App) proofreadLimiter() chan struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.proofreadSem == nil {
		a.proofreadSem = make(chan struct{}, 3)
	}
	return a.proofreadSem
}

func (a *App) proofreading(ctx context.Context, cancel context.CancelFunc, job lecture.Job, t lecture.Transcript, s provider.Service) {
	defer cancel()
	defer a.wg.Done()
	defer func() { a.mu.Lock(); delete(a.running, job.ID); a.mu.Unlock(); a.changed() }()
	sem := a.proofreadLimiter()
	select {
	case sem <- struct{}{}:
		defer func() { <-sem }()
	case <-ctx.Done():
		return
	}
	batches := lecture.Batches(t)
	cache, err := get[lecture.Cache](a.db, "transcript_edits", job.ID)
	if err != nil || cache.Next < 0 || cache.Next > len(batches) {
		return
	}
	for i := cache.Next; i < len(batches); i++ {
		if ctx.Err() != nil {
			return
		}
		_, known := lecture.Reconcile(t, job, cache.Proposals)
		if len(known) > 40 {
			known = known[len(known)-40:]
		}
		context := []lecture.IndexedSegment{}
		if i > 0 {
			p := batches[i-1]
			context = append(context, p[max(0, len(p)-3):]...)
		}
		if i+1 < len(batches) {
			n := batches[i+1]
			context = append(context, n[:min(len(n), 3)]...)
		}
		payload := map[string]any{"course": job.Course, "terms": lecture.ProtectedTerms(job), "knownCorrections": known, "context": context, "segments": batches[i]}
		var out lecture.ProofreadReply
		err := provider.ModelJSON(ctx, s, payload, provider.ProofreadPrompt, "纠错", 3600, 45*time.Second, &out)
		if ctx.Err() != nil {
			return
		}
		var proposals []lecture.Edit
		if err == nil {
			proposals, err = out.Proposals(batches[i])
		}
		a.mu.Lock()
		if ctx.Err() != nil {
			a.mu.Unlock()
			return
		}
		current, readErr := get[lecture.Cache](a.db, "transcript_edits", job.ID)
		if readErr != nil {
			a.mu.Unlock()
			return
		}
		cache = current
		if err != nil {
			if cache.Previous != nil {
				cache = *cache.Previous
				cache.Error = err.Error() + " 已保留上次纠错结果。"
			} else {
				cache.Enabled = false
				cache.Error = err.Error() + " 可从未完成的批次继续。"
			}
		} else {
			cache.Proposals = append(cache.Proposals, proposals...)
			cache.Next = i + 1
		}
		saveErr := put(a.db, "transcript_edits", job.ID, cache)
		a.mu.Unlock()
		a.changed()
		if err != nil || saveErr != nil {
			return
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	cache, err = get[lecture.Cache](a.db, "transcript_edits", job.ID)
	if err != nil {
		return
	}
	corrections, known := lecture.Reconcile(t, job, cache.Proposals)
	lecture.ReviewRepeatedTerms(t, job, known, cache.Proposals, corrections)
	if cache.Replacements == nil {
		cache.Replacements = map[int]string{}
	}
	for id, text := range corrections {
		cache.Replacements[id] = text
	}
	cache.Done = true
	cache.Proposals = nil
	cache.Previous = nil
	cache.Error = ""
	_ = put(a.db, "transcript_edits", job.ID, cache)
}
