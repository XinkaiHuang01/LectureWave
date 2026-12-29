package lecture

import (
	"cmp"
	"errors"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

var fillerPattern = regexp.MustCompile(`^[\s\p{P}]*[嗯啊呃哦唉诶哎喂哈哼欸][嗯啊呃哦唉诶哎喂哈哼欸\s\p{P}]*$`)
var termPattern = regexp.MustCompile(`^[\p{Han}A-Za-z -]{2,24}$`)
var fillerSpan = regexp.MustCompile(`^[嗯啊呃哦诶欸]{1,8}[ \t]*[，,、][ \t]*$`)
var relation = regexp.MustCompile(`(?:不等于|不大于|不小于|等于|大于|小于|至少|至多|不超过|超过|低于|高于|[<>=≤≥≠])(?:负|正|[+-])?(?:[零〇一二两三四五六七八九十百千万亿半\d.]+|[a-z])|[正负][零〇一二两三四五六七八九十百千万亿半\d.]+(?:次(?:方|幂))?|[零〇一二两三四五六七八九十百千万亿半\d.]+次(?:方|幂)|开卷|闭卷`)
var safeName = regexp.MustCompile(`[\x00-\x1f<>:"/\\|?*]`)

func CleanName(s string, n int) string {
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

func Batches(transcript Transcript) [][]IndexedSegment {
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
			if strings.ContainsAny(text, speechQuotes) || !fillerSpan.MatchString(e.From) || !removablePause(text[:i], e.From, text[i+len(e.From):]) {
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

// ProtectedTerms returns a fresh list for normalization, independent of the course name.
func ProtectedTerms(job Job) []string {
	return SplitTerms(strings.Join(job.Terms, "、"))
}

func Reconcile(t Transcript, job Job, edits []Edit) (map[int]string, []GlossaryEntry) {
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
	locked := ProtectedTerms(job)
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
			replacement = cmp.Or(glossary[to], canonical[from], e.To)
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

type ProofreadReply struct {
	Edits   []Edit
	Fillers []Edit
}

func (out ProofreadReply) Proposals(batch []IndexedSegment) ([]Edit, error) {
	invalid := errors.New("模型返回的纠错格式有误。")
	if out.Edits == nil || len(out.Edits) > 30 || len(out.Fillers) > 30 {
		return nil, invalid
	}
	edits := make([]Edit, 0, len(out.Edits)+len(out.Fillers))
	for _, e := range out.Edits {
		if e.ID == nil || strings.TrimSpace(e.From) == "" || strings.TrimSpace(e.To) == "" || e.Filler {
			return nil, invalid
		}
		edits = append(edits, e)
	}
	for _, e := range out.Fillers {
		if e.ID == nil || strings.TrimSpace(e.From) == "" || e.To != "" {
			return nil, invalid
		}
		e.Filler = true
		edits = append(edits, e)
	}
	return acceptedEdits(batch, edits), nil
}
