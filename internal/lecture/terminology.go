package lecture

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// These checks are for *propagating* an edit beyond its original context.
// Restrict the pass to Chinese term spellings, never mathematical notation.
var repeatableTerm = regexp.MustCompile(`^[\p{Han}]{2,24}$`)
var protectedLanguage = regexp.MustCompile("[〇零一二两三四五六七八九十百千万亿上下正负增减乘除等超大小幂根不非未无没勿否莫别禁]|至少|至多|大于|小于|低于|高于|平方|立方|分之|德尔塔|欧米伽|拉姆达|阿尔法|贝塔")

// SplitTerms preserves the first occurrence of each non-empty term.
func SplitTerms(text string) []string {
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

// Common connective words by themselves are not evidence of shared usage.
func termEdges(before, after string) (string, string) {
	l, r := []rune(before), []rune(after)
	edge := func(v []rune) string {
		s := string(v)
		if len(v) < 2 || !repeatableTerm.MatchString(s) || strings.Trim(s, "这那个是也就在的一了和与把有都还为我们你他它吗吧呢啊") == "" {
			return ""
		}
		return s
	}
	return edge(l[max(0, len(l)-2):]), edge(r[:min(2, len(r))])
}

// ReviewRepeatedTerms runs once, after all batches have been reconciled.
// Only the first pass provides evidence. Never feed inferred edits back into
// this pass, edit a disputed segment, or replace an existing correction.
func ReviewRepeatedTerms(t Transcript, job Job, known []GlossaryEntry, proposals []Edit, changes map[int]string) {
	blocked := make(map[int]bool)
	for _, e := range proposals {
		if e.ID != nil {
			blocked[*e.ID] = true
		}
	}
	protected := ProtectedTerms(job)
	pending := make(map[int]string)
	for _, entry := range known {
		from, to := entry.From, entry.To
		if !repeatableTerm.MatchString(from) || !repeatableTerm.MatchString(to) ||
			utf8.RuneCountInString(from) != utf8.RuneCountInString(to) ||
			protectedLanguage.MatchString(from) || protectedLanguage.MatchString(to) {
			continue
		}
		left, right := map[string]bool{}, map[string]bool{}
		examples, originals := 0, 0
		for i, segment := range t.Segments {
			text := segment.Text
			if strings.Contains(text, to) {
				originals++
			}
			if changed, ok := changes[i]; ok && strings.Count(text, from) == 1 &&
				changed == strings.Replace(text, from, to, 1) {
				examples++
				before, after, _ := strings.Cut(text, from)
				l, r := termEdges(before, after)
				left[l], right[r] = true, true
			}
		}
		if examples == 0 || (examples < 2 && originals < 2 && !slices.Contains(protected, to)) {
			continue
		}
		for i, segment := range t.Segments {
			text := segment.Text
			if blocked[i] || !strings.Contains(text, from) || strings.ContainsAny(text, speechQuotes) {
				continue
			}
			// An exact two-character context must recur on the same side
			// of every occurrence. Do not guess between competing matches.
			safe := true
			offset := 0
			for {
				at := strings.Index(text[offset:], from)
				if at < 0 {
					break
				}
				at += offset
				l, r := termEdges(text[:at], text[at+len(from):])
				if (l == "" || !left[l]) && (r == "" || !right[r]) {
					safe = false
					break
				}
				offset = at + len(from)
			}
			if !safe {
				continue
			}
			result := strings.ReplaceAll(text, from, to)
			if strings.Join(protectedLanguage.FindAllString(result, -1), "|") != strings.Join(protectedLanguage.FindAllString(text, -1), "|") {
				continue
			}
			for _, term := range protected {
				if strings.Count(text, term) > strings.Count(result, term) {
					safe = false
					break
				}
			}
			if safe {
				if _, seen := pending[i]; seen {
					blocked[i] = true
					continue
				}
				pending[i] = result
			}
		}
	}
	for i, text := range pending {
		if _, exists := changes[i]; !blocked[i] && !exists {
			changes[i] = text
		}
	}
}
