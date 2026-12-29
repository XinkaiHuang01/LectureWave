package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
)

type candidate struct {
	LocalFile
	id, problem string
	previous    string
}

type draft struct {
	files                []candidate
	list                 ui.ListState
	scanning, submitting bool
	submitted, total     int
	course, word         string
	terms                []string
	inferred, generated  bool
	reused               bool
	revision             uint64
	cancel               context.CancelFunc
	suggesting, waiting  bool
	expedite             chan struct{}
	warning              string
}

func (d *draft) working() bool { return d.scanning || d.submitting || d.waiting }

// Jobs arrive newest first. Reuse exactly one set of terms per course,
// including a deliberately empty list, without storing a second history.
func recentCourses(jobs []Job) []Suggestions {
	var courses []Suggestions
	seen := make(map[string]bool)
	for _, job := range jobs {
		name := cleanName(job.Course, 50)
		if name == "" || name == "未分类" || seen[name] {
			continue
		}
		seen[name] = true
		courses = append(courses, Suggestions{Course: name, Terms: splitTerms(strings.Join(job.Terms, "、"))})
		if len(courses) == 6 {
			break
		}
	}
	return courses
}

func (s *studio) reuseCourse(course Suggestions) {
	d := &s.draft
	if d.working() {
		return
	}
	apply := func() {
		d.cancelSuggestion()
		d.course, d.terms, d.word = course.Course, slices.Clone(course.Terms), ""
		d.inferred, d.generated, d.reused = false, false, true
	}
	name, terms := strings.TrimSpace(d.course), d.allTerms()
	replaceName := !d.inferred && name != "" && name != course.Course
	replaceTerms := !d.generated && len(terms) > 0 && !slices.Equal(terms, course.Terms)
	if !d.reused && (replaceName || replaceTerms) {
		s.confirm("替换当前填写的内容？", fmt.Sprintf("将使用「%s」和上次的 %d 个热词，已选文件保持不变。", course.Course, len(course.Terms)), "沿用课程", apply)
		return
	}
	apply()
}

func (d *draft) firstID() string {
	if len(d.files) == 0 {
		return ""
	}
	return d.files[0].id
}

func (d *draft) appendFiles(in []LocalFile) int {
	seen := make(map[string]bool, len(d.files)+len(in))
	for _, f := range d.files {
		seen[f.Path] = true
	}
	before := len(d.files)
	for _, f := range in {
		if !seen[f.Path] {
			d.files = append(d.files, candidate{LocalFile: f, id: uuid.NewString()})
			seen[f.Path] = true
		}
	}
	return len(d.files) - before
}

func (s *studio) choose(folder bool) {
	if s.draft.working() {
		return
	}
	s.collect(func() ([]LocalFile, error) { return s.desktop.Select(folder) })
}

func (s *studio) drop(paths []string) {
	if s.draft.working() {
		return
	}
	paths = slices.Clone(paths)
	s.collect(func() ([]LocalFile, error) { return pathsToFiles(paths) })
}

func (s *studio) collect(read func() ([]LocalFile, error)) {
	d := &s.draft
	d.scanning = true
	async(s, read, func(files []LocalFile, err error) {
		d.scanning = false
		if err != nil {
			s.failed(err)
			return
		}
		if len(files) == 0 {
			return
		}
		s.navigate(deskPage)
		previous := d.firstID()
		added := d.appendFiles(files)
		if added != len(files) {
			s.say(fmt.Sprintf("已跳过 %d 个重复文件", len(files)-added))
		}
		if d.firstID() != previous {
			s.firstChanged()
		}
	})
}

func (s *studio) remove(index int) {
	d := &s.draft
	if d.working() {
		return
	}
	if index < 0 {
		d.files = nil
	} else if index < len(d.files) {
		d.files = slices.Delete(d.files, index, index+1)
	}
	if index <= 0 {
		s.firstChanged()
	}
}

func (d *draft) cancelSuggestion() {
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
	d.revision++
	d.expedite = nil
	d.waiting = false
	d.suggesting = false
	d.warning = ""
}

func (d *draft) clearGenerated() {
	if d.generated {
		d.terms = nil
		d.generated = false
	}
}

func (s *studio) firstChanged() {
	d := &s.draft
	if d.inferred {
		d.inferred = false
		d.course = ""
		d.clearGenerated()
	}
	if len(d.files) > 0 && !s.connection.AutoFill && strings.TrimSpace(d.course) == "" {
		if dir, _, ok := strings.Cut(d.files[0].Relative, "/"); ok {
			d.course = cleanName(dir, 50)
			d.inferred = true
		}
	}
	s.scheduleSuggestions(0)
}

func (s *studio) courseEdited() {
	d := &s.draft
	d.reused = false
	d.inferred = false
	d.clearGenerated()
	d.cancelSuggestion()
	if strings.TrimSpace(d.course) != "" {
		s.scheduleSuggestions(750 * time.Millisecond)
	}
}

// Cancellation avoids redundant model calls. The revision also fences off a
// result that was already on its way back to the main thread.
func (s *studio) scheduleSuggestions(delay time.Duration) {
	d := &s.draft
	d.cancelSuggestion()
	if d.reused || !s.connection.AutoFill || !s.connection.Ready || d.submitting || len(d.allTerms()) > 0 {
		return
	}
	values := make(map[string]string)
	if course := cleanName(d.course, 50); course != "" {
		values["course"] = course
	} else if len(d.files) > 0 {
		values["fileName"] = cleanName(filepath.Base(d.files[0].Name), 150)
	} else {
		return
	}
	a := s.desktop.app
	ctx, cancel := context.WithCancel(a.ctx)
	d.cancel = cancel
	d.suggesting = true
	expedite := make(chan struct{}, 1)
	d.expedite = expedite
	version := d.revision
	async(s, func() (Suggestions, error) {
		defer cancel()
		if delay > 0 {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-expedite:
			case <-ctx.Done():
				return Suggestions{}, ctx.Err()
			}
		}
		cfg, err := a.settings()
		if err != nil {
			return Suggestions{}, err
		}
		return suggest(ctx, cfg, values)
	}, func(result Suggestions, err error) {
		if version != d.revision {
			return
		}
		waiting := d.waiting
		d.waiting, d.suggesting = false, false
		d.cancel, d.expedite = nil, nil
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				d.warning = err.Error()
			}
			return
		}
		if result.Course != "" && values["course"] == "" {
			d.course = result.Course
			d.inferred = true
		}
		if len(result.Terms) == 0 {
			d.warning = "没有生成可用的热词。请重新生成、手动填写或关闭智能填写。"
			return
		}
		if len(d.allTerms()) == 0 {
			d.terms = result.Terms
			d.generated = true
		}
		if waiting {
			s.start()
		}
	})
}

func (d *draft) allTerms() []string {
	return splitTerms(strings.Join(d.terms, "、") + "、" + d.word)
}

func (d *draft) editedTerms() {
	d.generated = false
	d.reused = false
	d.cancelSuggestion()
}

// Keep the unfinished word editable. Include it in validation and enqueue
// even if the user clicks Start without pressing Enter.
func (d *draft) splitInput(commit bool) {
	at := strings.LastIndexAny(d.word, "\n,，、;；")
	if !commit && at < 0 {
		return
	}
	rest := ""
	if !commit {
		_, n := utf8.DecodeRuneInString(d.word[at:])
		rest = d.word[at+n:]
		d.word = d.word[:at]
	}
	d.terms = d.allTerms()
	d.word = rest
}

func (d *draft) invalid() bool {
	terms := d.allTerms()
	return len(terms) > 40 || utf8.RuneCountInString(strings.Join(terms, "")) > 350
}

type submission struct {
	failed []candidate
	added  []candidate
}

func (s *studio) start() { s.startBatch("", "") }

func (s *studio) startBatch(only, approved string) {
	d := &s.draft
	if d.working() {
		return
	}
	if len(d.files) == 0 {
		s.say("请先选择音视频或文件夹")
		return
	}
	if !s.connection.Ready {
		s.openSettings()
		return
	}
	d.splitInput(true)
	if d.invalid() {
		s.say("每批最多 40 个热词，合计不超过 350 字")
		return
	}
	// Starting while a course edit is debounced or in flight must join that
	// request. A settings or draft edit cancels the pending start as well.
	if s.connection.AutoFill && len(d.terms) == 0 {
		if only != "" {
			s.say("请先生成或填写热词，再单独核查")
			return
		}
		if !d.suggesting {
			d.reused = false
			s.scheduleSuggestions(0)
		}
		if d.suggesting {
			d.waiting = true
			select {
			case d.expedite <- struct{}{}:
			default:
			}
		}
		return
	}
	files := slices.Clone(d.files)
	if only != "" {
		idx := slices.IndexFunc(files, func(f candidate) bool { return f.id == only && f.previous == approved && approved != "" })
		if idx < 0 {
			return
		}
		files = files[idx : idx+1]
	}
	d.cancelSuggestion()
	d.submitting = true
	d.submitted = 0
	d.total = len(files)
	course, words := d.course, strings.Join(d.terms, "、")
	a := s.desktop.app
	async(s, func() (submission, error) {
		var result submission
		for i, f := range files {
			if err := a.ctx.Err(); err != nil {
				return result, err
			}
			// Don't send a different recording that replaced the selected file.
			f.previous = ""
			current, err := inspectPath(f.Path, f.Relative)
			if err == nil && (current.Modified != f.Modified || current.Size != f.Size) {
				err = errors.New("文件已更改，请移除后重新选择。")
			}
			if err == nil {
				var resultJob ImportResult
				resultJob, err = a.importJob(f.Path, f.id, course, words, approved)
				f.previous = resultJob.Previous
				if err == nil && resultJob.Warning != "" {
					err = errors.New(resultJob.Warning)
				}
			}
			if err != nil {
				f.problem = err.Error()
				result.failed = append(result.failed, f)
			} else {
				result.added = append(result.added, f)
			}
			if (i+1)%10 == 0 {
				s.post(func() { d.submitted = i + 1 })
			}
		}
		return result, nil
	}, func(res submission, err error) {
		d.submitting = false
		if err != nil {
			s.failed(err)
			return
		}
		for _, file := range res.added {
			s.recordings[file.id] = file.LocalFile
		}
		if only != "" {
			for i, f := range d.files {
				if f.id != only {
					continue
				}
				if len(res.failed) > 0 {
					d.files[i] = res.failed[0]
					s.say("文件未加入，请查看核查信息")
				} else {
					d.files = slices.Delete(d.files, i, i+1)
					s.say("已单独加入 1 个文件，其他文件保持不变")
				}
				break
			}
			if len(d.files) > 0 {
				s.dirty.Store(true)
				return
			}
		} else {
			d.files = res.failed
		}
		if len(d.files) > 0 {
			s.say(fmt.Sprintf("已添加 %d 个文件，%d 个未能加入，请检查文件列表", len(res.added), len(d.files)))
		} else {
			if d.inferred {
				d.course = ""
				d.inferred = false
				d.clearGenerated()
			}
			s.say(fmt.Sprintf("已将 %d 个文件加入转写队列", len(res.added)))
		}
		s.dirty.Store(true)
	})
}

// Confirmation only authorizes this file against these exact earlier
// submissions. The backend checks the current matches again under lock.
func (s *studio) reviewSource(f candidate) {
	if f.previous == "" || s.draft.working() {
		return
	}
	s.confirm("核查重复文件", "「"+f.Name+"」\n"+f.problem+"\n\n请先到「文稿库 → 需关注」核查。确认内容不同后可单独转写此文件，原任务仍受保护。再次提交可能重复计费。", "只转写此项", func() {
		s.startBatch(f.id, f.previous)
	})
	s.pendingAction.check = "我已核查，确认是不同文件"
}
