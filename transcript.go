package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var fillerPattern = regexp.MustCompile(`^[\s\p{P}]*[嗯啊呃哦唉诶哎喂哈哼欸][嗯啊呃哦唉诶哎喂哈哼欸\s\p{P}]*$`)
var termPattern = regexp.MustCompile(`^[\p{Han}A-Za-z -]{2,24}$`)
var fillerSpan = regexp.MustCompile(`^[嗯啊呃哦诶欸]{1,8}[ \t]*[，,、][ \t]*$`)
var relation = regexp.MustCompile(`(?:不等于|不大于|不小于|等于|大于|小于|至少|至多|不超过|超过|低于|高于|[<>=≤≥≠])(?:负|正|[+-])?(?:[零〇一二两三四五六七八九十百千万亿半\d.]+|[a-z])|[正负][零〇一二两三四五六七八九十百千万亿半\d.]+(?:次(?:方|幂))?|[零〇一二两三四五六七八九十百千万亿半\d.]+次(?:方|幂)|开卷|闭卷`)
var controlTerms = []string{"脉冲传递函数", "传递函数", "Z 变换", "数字控制器", "数字控制器的表达式", "阶跃信号", "斜坡信号", "加速信号", "零误差", "稳态误差", "零阶保持器", "最小拍无差系统", "单位反馈", "根轨迹", "朱里判据", "朱利判据"}
var safeName = regexp.MustCompile(`[\x00-\x1f<>:"/\\|?*]`)

func cleanName(s string, n int) string {
	r := []rune(strings.TrimSpace(safeName.ReplaceAllString(s, "_")))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}
func normalized(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}
func hasHan(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) })
}
func isTerm(s string) bool {
	return strings.TrimSpace(s) == s && termPattern.MatchString(s) && hasHan(s)
}

type IndexedSegment struct {
	ID   int    `json:"id"`
	Text string `json:"text"`
}
type GlossaryEntry struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func batchesFor(transcript Transcript) [][]IndexedSegment {
	var batches [][]IndexedSegment
	var batch []IndexedSegment
	size := 0
	for id, s := range transcript.Segments {
		if strings.TrimSpace(s.Text) == "" || fillerPattern.MatchString(s.Text) {
			continue
		}
		n := utf8.RuneCountInString(s.Text)
		if len(batch) > 0 && (size+n > 2400 || len(batch) >= 50) {
			batches = append(batches, batch)
			batch = nil
			size = 0
		}
		batch = append(batch, IndexedSegment{id, s.Text})
		size += n
	}
	if len(batch) > 0 {
		batches = append(batches, batch)
	}
	return batches
}
func acceptedEdits(batch []IndexedSegment, edits []Edit) []Edit {
	originals := map[int]string{}
	for _, s := range batch {
		originals[s.ID] = s.Text
	}
	var accepted []Edit
	for _, e := range edits {
		if e.ID == nil || e.From == "" || e.Uncertain {
			continue
		}
		text := originals[*e.ID]
		i := strings.Index(text, e.From)
		if i < 0 || i != strings.LastIndex(text, e.From) {
			continue
		}
		if e.Filler {
			before := strings.TrimRightFunc(text[:i], unicode.IsSpace)
			suffix, _ := utf8.DecodeLastRuneInString(before)
			if strings.ContainsAny(text, `“”‘’「」『』"'`) || !fillerSpan.MatchString(e.From) || (before != "" && !strings.ContainsRune("，,、。！？!?；;", suffix)) {
				continue
			}
			e.To = ""
		} else if !isTerm(e.From) || !isTerm(e.To) || normalized(e.From) == normalized(e.To) {
			continue
		}
		e.Evidence = normalized(e.Evidence)
		if size := utf8.RuneCountInString(e.Evidence); size < 4 || size > 48 {
			e.Evidence = ""
		}
		accepted = append(accepted, e)
	}
	return accepted
}

func protectedTerms(job Job) []string {
	terms := append([]string{}, job.Terms...)
	if strings.Contains(job.Course, "自动控制") || strings.Contains(job.Course, "自控原理") {
		terms = append(terms, controlTerms...)
	}
	return splitTerms(strings.Join(terms, "、"))
}
func reconcile(t Transcript, job Job, edits []Edit) (map[int]string, []GlossaryEntry) {
	type patch struct {
		start, end  int
		replacement string
	}
	patches := map[int][]patch{}
	alternatives := map[string]map[string]bool{}
	for _, e := range edits {
		if e.Filler || e.Uncertain || e.To == "" {
			continue
		}
		a, b := normalized(e.From), normalized(e.To)
		if alternatives[a] == nil {
			alternatives[a] = map[string]bool{}
		}
		alternatives[a][b] = true
	}
	var known []GlossaryEntry
	canonical := map[string]string{}
	glossary := map[string]string{}
	for _, term := range job.Terms {
		glossary[normalized(term)] = term
	}
	locked := protectedTerms(job)
	for i, t := range locked {
		locked[i] = normalized(t)
	}
	replacements := map[int]string{}
	for _, e := range edits {
		if e.ID == nil || *e.ID < 0 || *e.ID >= len(t.Segments) || e.Uncertain || e.From == "" {
			continue
		}
		id := *e.ID
		raw := t.Segments[id].Text
		start := strings.Index(raw, e.From)
		if start < 0 || start != strings.LastIndex(raw, e.From) {
			continue
		}
		end := start + len(e.From)
		from, to := normalized(e.From), normalized(e.To)
		replacement := ""
		if !e.Filler {
			if to == "" || len(alternatives[from]) > 1 {
				continue
			}
			context := []string{normalized(raw[:start]), normalized(raw[end:])}
			for j := max(0, id-8); j < min(len(t.Segments), id+9); j++ {
				if j != id {
					context = append(context, normalized(t.Segments[j].Text))
				}
			}
			supported := strings.ContainsFunc(from, func(r rune) bool { return unicode.Is(unicode.Han, r) && strings.ContainsRune(to, r) })
			for _, c := range context {
				supported = supported || strings.Contains(c, to) || (e.Evidence != "" && !strings.Contains(e.Evidence, from) && strings.Contains(c, e.Evidence))
			}
			if !supported {
				continue
			}
			replacement = first(glossary[to], canonical[from], e.To)
			before, after := normalized(raw), normalized(raw[:start]+replacement+raw[end:])
			if strings.Join(relation.FindAllString(before, -1), "|") != strings.Join(relation.FindAllString(after, -1), "|") {
				continue
			}
			changedTerm := false
			for _, term := range locked {
				if term != "" && strings.Count(before, term) > strings.Count(after, term) {
					changedTerm = true
					break
				}
			}
			if changedTerm {
				continue
			}
		}
		overlap := false
		for _, p := range patches[id] {
			if start < p.end && end > p.start {
				overlap = true
				break
			}
		}
		if overlap {
			continue
		}
		patches[id] = append(patches[id], patch{start, end, replacement})
		if !e.Filler && canonical[from] == "" {
			canonical[from] = replacement
			known = append(known, GlossaryEntry{from, replacement})
		}
	}
	for id, list := range patches {
		text := t.Segments[id].Text
		sort.Slice(list, func(i, j int) bool { return list[i].start > list[j].start })
		for _, p := range list {
			text = text[:p.start] + p.replacement + text[p.end:]
		}
		replacements[id] = text
	}
	return replacements, known
}

func (a *App) proofreadLimiter() chan struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.proofreadSem == nil {
		a.proofreadSem = make(chan struct{}, 3)
	}
	return a.proofreadSem
}

func (a *App) proofreading(ctx context.Context, cancel context.CancelFunc, job Job, t Transcript, s Settings) {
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
	batches := batchesFor(t)
	cache, _ := get[Cache](a.db, "transcript_edits", job.ID)
	for i := cache.Next; i < len(batches); i++ {
		if ctx.Err() != nil {
			return
		}
		_, known := reconcile(t, job, cache.Proposals)
		if len(known) > 40 {
			known = known[len(known)-40:]
		}
		context := []IndexedSegment{}
		if i > 0 {
			p := batches[i-1]
			context = append(context, p[max(0, len(p)-3):]...)
		}
		if i+1 < len(batches) {
			n := batches[i+1]
			context = append(context, n[:min(len(n), 3)]...)
		}
		payload := map[string]any{"course": job.Course, "terms": job.Terms, "protectedTerms": protectedTerms(job), "knownCorrections": known, "context": context, "segments": batches[i]}
		var out struct {
			Edits   []Edit
			Fillers []Edit
		}
		err := modelJSON(ctx, s, payload, proofreadPrompt, "纠错", 3600, 45*time.Second, &out)
		if ctx.Err() != nil {
			return
		}
		if err == nil && out.Edits == nil {
			err = errors.New("模型返回的纠错格式有误。")
		}
		a.mu.Lock()
		if ctx.Err() != nil {
			a.mu.Unlock()
			return
		}
		cache, _ = get[Cache](a.db, "transcript_edits", job.ID)
		if err != nil {
			cache.Enabled = false
			cache.Error = err.Error() + " 重新开启可继续。"
		} else {
			edits := append([]Edit{}, out.Edits[:min(len(out.Edits), 30)]...)
			for _, e := range out.Fillers[:min(len(out.Fillers), 30)] {
				e.Filler = true
				edits = append(edits, e)
			}
			cache.Proposals = append(cache.Proposals, acceptedEdits(batches[i], edits)...)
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
	cache, _ = get[Cache](a.db, "transcript_edits", job.ID)
	corrections, _ := reconcile(t, job, cache.Proposals)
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

func stamp(ms int64, srt bool) string {
	ms = max(0, ms)
	text := fmt.Sprintf("%02d:%02d:%02d", ms/3600000, ms/60000%60, ms/1000%60)
	if srt {
		text += fmt.Sprintf(",%03d", ms%1000)
	}
	return text
}
func viewTranscript(t Transcript, c Cache, filter bool) Transcript {
	result := Transcript{Text: t.Text, Segments: []Segment{}}
	for i, segment := range t.Segments {
		if c.Enabled && c.Done {
			if text, ok := c.Replacements[i]; ok {
				segment.Text = text
			}
		}
		if strings.TrimSpace(segment.Text) == "" || (filter && fillerPattern.MatchString(segment.Text)) {
			continue
		}
		result.Segments = append(result.Segments, segment)
	}
	if filter && len(t.Segments) > 0 {
		result.Text = ""
	}
	return result
}
func document(job Job, t Transcript, format string) string {
	if format == "srt" || format == "txt" {
		var lines []string
		for _, s := range t.Segments {
			if strings.TrimSpace(s.Text) == "" {
				continue
			}
			if format == "srt" {
				if s.Start != nil && s.End != nil {
					lines = append(lines, fmt.Sprintf("%d\n%s --> %s\n%s", len(lines)+1, stamp(*s.Start, true), stamp(*s.End, true), s.Text))
				}
			} else {
				lines = append(lines, s.Text)
			}
		}
		if format == "srt" {
			return strings.Join(lines, "\n\n") + "\n"
		}
		if len(lines) == 0 {
			return t.Text + "\n"
		}
		return strings.Join(lines, "\n") + "\n"
	}
	var paragraphs []Segment
	for _, s := range t.Segments {
		s.Text = strings.TrimSpace(s.Text)
		if s.Text == "" {
			continue
		}
		if len(paragraphs) > 0 {
			p := &paragraphs[len(paragraphs)-1]
			if p.Start != nil && p.End != nil && s.Start != nil && s.End != nil && *s.Start >= *p.Start && *s.Start-*p.End <= 2000 && max(*p.End, *s.End)-*p.Start <= 35000 && utf8.RuneCountInString(p.Text)+utf8.RuneCountInString(s.Text)+1 <= 240 {
				p.Text += " " + s.Text
				if *s.End > *p.End {
					p.End = s.End
				}
				continue
			}
		}
		paragraphs = append(paragraphs, s)
	}
	title := strings.TrimSuffix(job.Name, filepath.Ext(job.Name))
	title = strings.Map(func(r rune) rune { return r }, title)
	var escaped strings.Builder
	for _, r := range title {
		if strings.ContainsRune("\\`*_[]#<>&", r) {
			escaped.WriteByte('\\')
		}
		escaped.WriteRune(r)
	}
	lines := []string{}
	for _, p := range paragraphs {
		if p.Start != nil {
			lines = append(lines, "**"+stamp(*p.Start, false)+"** "+p.Text)
		} else {
			lines = append(lines, p.Text)
		}
	}
	body := t.Text
	if len(lines) > 0 {
		body = strings.Join(lines, "\n\n")
	}
	return "# " + escaped.String() + "\n\n" + body + "\n"
}
