package main

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const speechQuotes = "“”‘’「」『』《》\"'\x60"

// Keep quoted speech, calls for attention and expressive standalone replies.
func plainPause(s string) bool {
	return fillerPattern.MatchString(s) && !strings.ContainsAny(s, speechQuotes+"！!？?喂哎唉哈哼")
}

var (
	hesitation = regexp.MustCompile("^[嗯啊呃哦诶欸]{1,8}[ \\t]*[，,、][ \\t]*")
	lectureCue = regexp.MustCompile("^(接下|接着|下面|我们来|我们再|大家看|注意看|先看|再看|开始讲|继续|也就是|所以|假设|比如|然后再)")
	replyCue   = regexp.MustCompile("^(是[的啊呀]|对[的啊呀，。！]|没错|好[的啊呀，。！]|知道了|明白|可以[，。！]|不[是对行]|谢谢)")
	// Restrict unpunctuated hesitation to a break after a grammatical cue.
	beforeHesitation = regexp.MustCompile("(的|个|是|在|把|将|从|和|与|看|说|发现|前面|比如|对于|因为|所以|然后)$")
	topicIntro       = regexp.MustCompile("(讲|提|复习|回顾|介绍|解释|说明|讨论|强调)了?一下[，,]$")
	deictic          = regexp.MustCompile("^(是|就是|不是|那个|这个|它|我们|你|我|有|没|还|和|与|或|对|不|要|怎么|哪|会|能|[，。？！，、])")
	strayCommas      = regexp.MustCompile("，+[ \\t]*([。！？；])")
	commaRun         = regexp.MustCompile("，([ \\t]*，)+")
)

// A model-suggested deletion must pass the same contextual checks as the
// local pass. A comma alone doesn't distinguish a pause from a reply.
func removablePause(left, pause, right string) bool {
	right = strings.TrimLeft(right, " \t")
	if right == "" || replyCue.MatchString(right) {
		return false
	}
	left = strings.TrimRight(left, " \t")
	prev, _ := utf8.DecodeLastRuneInString(left)
	medial := strings.ContainsRune("，,、；;", prev)
	if left != "" && !medial && !strings.ContainsRune("。！？!?\n", prev) {
		return false
	}
	sound := strings.Trim(pause, " \t，,、")
	if strings.Trim(sound, "呃") == "" {
		return true
	}
	if strings.Trim(sound, "嗯") == "" {
		return medial || lectureCue.MatchString(right)
	}
	return strings.Trim(sound, "啊") == "" && (medial && strings.HasPrefix(right, "呃，") || lectureCue.MatchString(right))
}

// Collapse only closed-class restarts with a continuation. A lone pointer,
// list, emphatic repetition, or a repeated mathematical term is not a restart.
var restartWords = []string{
	"也就是说", "就是说", "我们", "你们", "他们", "咱们", "它们", "它的", "我的", "你的", "他的",
	"这个", "那个", "这些", "那些", "就是", "然后", "所以", "那么",
}

func skipRestart(s string) int {
	for _, word := range restartWords {
		if !strings.HasPrefix(s, word) {
			continue
		}
		tail := s[len(word):]
		for {
			next := strings.TrimLeft(tail, " \t")
			if word == "然后" || word == "就是" || word == "所以" || word == "也就是说" || word == "就是说" {
				next = strings.TrimLeft(strings.TrimPrefix(next, "，"), " \t")
			}
			if !strings.HasPrefix(next, word) {
				break
			}
			tail = next[len(word):]
		}
		skipped := len(s) - len(tail) - len(word)
		if skipped > 0 {
			r, _ := utf8.DecodeRuneInString(strings.TrimLeft(tail, " \t"))
			if unicode.IsLetter(r) && !strings.ContainsRune("吗呢呀啊吧嘛", r) {
				return skipped
			}
		}
	}
	return 0
}

func cleanSpoken(s string) string {
	if strings.ContainsAny(s, speechQuotes) {
		return s
	}
	for {
		var out strings.Builder
		out.Grow(len(s))
		for rest := s; rest != ""; {
			r, n := utf8.DecodeRuneInString(rest)
			// Only remove a detached hesitation after an explicit topic
			// introduction. Leave "看这个", contrasts and questions alone.
			if r == '这' && strings.HasPrefix(rest, "这个，") && topicIntro.MatchString(out.String()) {
				next := rest[len("这个，"):]
				clause, _, _ := strings.Cut(next, "。")
				if len([]rune(clause)) >= 4 && !deictic.MatchString(next) && !strings.ContainsAny(clause, "?？!！") {
					rest = next
					continue
				}
			}
			if strings.HasPrefix(rest, "就就") && strings.HasSuffix(out.String(), "我们") {
				next, _ := utf8.DecodeRuneInString(rest[len("就就"):])
				if unicode.Is(unicode.Han, next) && next != '是' {
					rest = rest[n:]
					continue
				}
			}
			if strings.ContainsRune("嗯啊呃", r) {
				left := out.String()
				if m := hesitation.FindString(rest); m != "" && removablePause(left, m, rest[len(m):]) {
					rest = rest[len(m):]
					continue
				}
				if r == '呃' && beforeHesitation.MatchString(left) {
					next, _ := utf8.DecodeRuneInString(rest[n:])
					if unicode.IsLetter(next) && !strings.ContainsRune("逆字声音", next) {
						rest = rest[n:]
						continue
					}
				}
			}
			if skip := skipRestart(rest); skip != 0 {
				rest = rest[skip:]
				continue
			}
			out.WriteString(rest[:n])
			rest = rest[n:]
		}
		if out.Len() == len(s) {
			return s
		}
		// Each pass strictly shortens the string. Resolve adjacent pauses and
		// restarts exposed by earlier removals before returning a stable view.
		s = commaRun.ReplaceAllString(out.String(), "，")
		s = strayCommas.ReplaceAllString(s, "$1")
	}
}
