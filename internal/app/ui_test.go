package app

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/media"
	"local/lecturewave/internal/provider"
)

type nativeTest struct {
	*ui.Tester
	t      *testing.T
	s      *studio
	a      *App
	posted chan func()
}

// Exercise the real UI without loading a user's workspace or opening a
// window. Workers post their results back to the test's UI thread.
func newNativeTest(t *testing.T) *nativeTest {
	t.Helper()
	root := t.TempDir()
	db, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{ctx: ctx, cancel: cancel, db: db, root: root, vault: testCredentials{provider.Bailian: "sk-local-fixture"}, wake: make(chan struct{}, 1), running: map[string]context.CancelFunc{}}
	s := newStudio(a)
	q := &nativeTest{t: t, a: a, s: s, posted: make(chan func(), 100)}
	s.post = func(fn func()) {
		select {
		case q.posted <- fn:
		case <-ctx.Done():
		}
	}
	a.refresh = func() { s.dirty.Store(true) }
	oldClient, oldSave, oldOpen := provider.HTTPClient, saveDialog, openDialog
	provider.HTTPClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		t.Errorf("unexpected network call to %s", r.URL.Path)
		return nil, fmt.Errorf("network disabled")
	})}
	saveDialog = func(mygo.SaveDialogOptions) (string, error) { t.Error("unexpected save dialog"); return "", nil }
	openDialog = func(mygo.OpenDialogOptions) ([]string, error) { t.Error("unexpected open dialog"); return nil, nil }
	t.Cleanup(func() {
		cancel()
		a.wg.Wait()
		provider.HTTPClient, saveDialog, openDialog = oldClient, oldSave, oldOpen
		db.Close()
	})
	if err := a.saveExportDir(root); err != nil {
		t.Fatal(err)
	}
	q.Tester = ui.NewTesterWith(s.view, 1180, 810, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	return q
}

func (q *nativeTest) settle() {
	q.t.Helper()
	for range 24 {
		q.Frame()
		q.a.wg.Wait()
		if len(q.posted) == 0 && !q.s.dirty.Load() {
			return
		}
		for len(q.posted) > 0 {
			(<-q.posted)()
		}
	}
	q.t.Fatal("UI did not settle")
}

func (q *nativeTest) click(label string) {
	q.t.Helper()
	if err := q.Click(label); err != nil {
		q.t.Fatal(err)
	}
	q.Frame()
}

func (q *nativeTest) field(label string) {
	q.t.Helper()
	e, ok := q.AccessByRole(ui.RoleTextField, label)
	if !ok || e.Disabled || e.Offscreen {
		q.t.Fatalf("field missing or unavailable: %s", label)
	}
	b := e.Bounds
	q.ClickAt(b.X+b.W/2, b.Y+b.H/2)
}

func TestNativeDeskImport(t *testing.T) {
	q := newNativeTest(t)
	q.SetSize(760, 560)
	d := &q.s.draft
	dir := filepath.Join(q.a.root, "信号与系统")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"A.mp4", "B.m4a", "notes.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("local"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if !q.DropFiles(200, 198, dir, filepath.Join(dir, "A.mp4")) {
		t.Fatal("drop rejected")
	}
	q.settle()
	if d.course != "信号与系统" || len(d.files) != 2 || d.files[1].Name != "B.m4a" {
		t.Fatalf("drop: %+v", d)
	}
	q.click("连接设置")
	if q.s.settings == nil || len(q.s.jobs) > 0 {
		t.Fatal("unconfigured submission")
	}
	q.click("完成")
	q.s.connection.ASR.Ready = true
	q.Frame()
	q.field("课程名称")
	q.Key(ui.Cmd, ui.KeyA)
	q.Type("声学基础")
	q.field("添加热词")
	q.Type("声压，声强、频率；傅里叶，频率，add")
	q.Key(0, ui.KeyEnter)
	if !slices.Equal(d.terms, []string{"声压", "声强", "频率", "傅里叶", "add"}) || d.word != "" || d.course != "声学基础" {
		t.Fatalf("typing: %q %q %q", d.course, d.terms, d.word)
	}
	q.click("移除热词 add")
	q.field("添加热词")
	q.Type("声功率")
	id := d.files[0].id
	if err := os.Remove(filepath.Join(dir, "B.m4a")); err != nil {
		t.Fatal(err)
	}
	q.Key(ui.Cmd, ui.KeyEnter)
	q.settle()
	if len(d.files) != 1 || d.files[0].problem == "" || len(q.s.jobs) != 1 {
		t.Fatalf("partial submission: %+v / %+v", d, q.s.jobs)
	}
	j := q.s.jobs[0]
	if j.ID != id || j.State != "queued" || !slices.Equal(j.Terms, []string{"声压", "声强", "频率", "傅里叶", "声功率"}) || j.Course != "声学基础" {
		t.Fatalf("queue: %+v", j)
	}
	if _, ok := q.Find("清空"); ok {
		t.Fatal("only one file left, clear all should be hidden")
	}
	q.click("移除 " + d.files[0].Name)
	q.click("取消")
	q.click("返回")
	if q.s.pendingAction != nil || len(d.files) != 0 || d.course != "声学基础" {
		t.Fatal("discard or confirmation")
	}
	q.click("取消")
	q.click("取消转写")
	q.settle()
	if q.s.jobs[0].State != "canceled" {
		t.Fatal(q.s.jobs[0].State)
	}
}

func TestNativeReaderAndExport(t *testing.T) {
	q := newNativeTest(t)
	q.click("外观")
	q.click("夜间")
	if q.s.source != mygo.ThemeDark {
		t.Fatal("theme")
	}
	q.Key(ui.Cmd|ui.Shift, ui.KeyS)
	if q.s.reader != nil {
		t.Fatal("empty workspace opened a reader without a job")
	}
	fixture := readerFixture()
	for table, record := range map[string]any{"jobs": fixture.job, "transcripts": fixture.shown} {
		if err := put(q.a.db, table, fixture.job.ID, record); err != nil {
			t.Fatal(err)
		}
	}
	q.a.changed()
	q.settle()
	q.click("查看文稿")
	q.settle()
	r := q.s.reader
	if r == nil || len(r.rows) != len(fixture.rows) {
		t.Fatal("saved transcript did not open")
	}
	q.Key(ui.Cmd, ui.KeyF)
	q.Type("频率")
	if r.query != "频率" || len(r.matchRows) != 4 || r.focus != 2 {
		t.Fatalf("search %q rows %v focus %d", r.query, r.matchRows, r.focus)
	}
	q.click("下一处")
	if r.focus != 4 || r.track.cursor != 66000 {
		t.Fatalf("next %d %f", r.focus, r.track.cursor)
	}
	q.click("上一处")
	q.click("放大字号")
	if r.size != 18 || r.focus != 2 {
		t.Fatal("reader controls")
	}
	q.click("频谱")
	if r.query != "频谱" || len(r.matchRows) != 1 {
		t.Fatalf("hotword: %s", r.query)
	}
	if q.HasText("上一处") || q.HasText("下一处") {
		t.Fatal("one search result should have only one navigation control")
	}
	r.jump(0)
	q.Frame()
	q.click("定位匹配段落")
	if r.focus != r.matchRows[0] {
		t.Fatal("locating the only match failed")
	}
	b, ok := q.Find("按时间定位")
	if !ok {
		t.Fatal("missing timeline")
	}
	q.ClickAt(b.X+b.W*.95, b.Y+b.H*.5)
	if r.focus != 8 {
		t.Fatalf("timeline %.0f %d", r.track.cursor, r.focus)
	}
	q.click("复制全文")
	if !strings.Contains(q.Clipboard(), "频谱") || !strings.Contains(q.Clipboard(), fixture.rows[8].Text) {
		t.Fatal("clipboard")
	}
	q.click("导出文稿")
	q.Key(ui.Cmd, ui.Key2)
	if q.s.export == nil || q.s.reader != r {
		t.Fatal("modal leaked keystroke")
	}
	path := filepath.Join(q.a.root, "课.srt")
	saveDialog = func(o mygo.SaveDialogOptions) (string, error) {
		if !strings.HasSuffix(o.DefaultPath, ".srt") {
			t.Errorf("bad extension: %s", o.DefaultPath)
		}
		return path, nil
	}
	q.click("SRT 字幕")
	q.settle()
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "00:00:00,000 --> ") || q.s.export != nil {
		t.Fatalf("export %v", err)
	}
	q.click("返回转写台")
	if q.s.reader != nil || len(q.s.jobs) != 1 || q.s.jobs[0].ID != fixture.job.ID {
		t.Fatal("reading or exporting changed the task list")
	}
}

func TestNativeSettings(t *testing.T) {
	q := newNativeTest(t)
	q.Key(ui.Cmd, ui.KeyComma)
	p := q.s.settings
	if p == nil {
		t.Fatal("no settings")
	}
	q.Type("sk-new-test")
	key, ok := q.AccessByRole(ui.RoleTextField, "百炼 API Key")
	if !ok || !key.Password || p.form().key != "sk-new-test" || key.Value == p.form().key {
		t.Fatal("credential needs a masked field")
	}
	q.Key(ui.Cmd, ui.Key2)
	if q.s.current != deskPage {
		t.Fatal("modal leaked shortcut")
	}
	q.Key(0, ui.KeyEscape)
	if q.s.settings != nil || p.form().key != "" {
		t.Fatal("closing must release unsaved credentials")
	}
}

func TestNativeLibrary(t *testing.T) {
	q := newNativeTest(t)
	jobs := exampleJobs()
	q.s.setRecords(jobs)
	q.Frame()
	q.Key(ui.Cmd, ui.KeyF)
	q.Type("信号与系统")
	l := &q.s.library
	if q.s.current != libraryPage || l.search != "信号与系统" || len(l.visible) != 4 {
		t.Fatalf("search %q visible %d", l.search, len(l.visible))
	}
	q.click("已完成")
	if len(l.visible) != 3 {
		t.Fatal("filter")
	}
	q.click("选择 " + jobs[1].Name)
	if err := q.ClickWith(ui.Shift, "选择 "+jobs[6].Name); err != nil {
		t.Fatal(err)
	}
	q.Frame()
	if len(l.selected) != 3 {
		t.Fatalf("shift range: %v", l.selected)
	}
	q.click("批量导出")
	if q.s.export == nil || len(q.s.export.items) != 3 || !q.HasText("跳过 1 篇没有字幕时间的文稿") {
		t.Fatal("batch export")
	}
	q.click("关闭导出")
	q.click("取消选择")
	if len(l.selected) != 0 {
		t.Fatal("clear selection")
	}
	q.click("全选当前文稿")
	if len(l.selected) != 3 {
		t.Fatal("select filtered")
	}
	q.SetSize(760, 560)
	q.click("转写台")
	q.click("查看全部")
	if l.search != "" || l.filter != allJobs {
		t.Fatal("show all")
	}
}

func TestTimelineBoundaries(t *testing.T) {
	if track := buildTimeline([]lecture.Segment{{Text: "legacy"}}, 60); track.duration != 0 || track.rowAt(0) != -1 {
		t.Fatal("untimed text should have no track")
	}
	a, b, c := int64(2500), int64(30), int64(4000)
	track := buildTimeline([]lecture.Segment{{Text: "晚", Start: &a, End: &c}, {Text: "早", Start: &b}, {Text: "无时间"}}, 0)
	if track.duration != c || track.rowAt(0) != 1 || track.rowAt(2499) != 1 || track.rowAt(2500) != 0 || track.rowAt(9999) != 0 {
		t.Fatal("boundary lookup")
	}
	for _, v := range track.bins {
		if v < 0 || v > 1 || v != v {
			t.Fatalf("invalid density %f", v)
		}
	}
}

func TestNativeLongTranscript(t *testing.T) {
	q := newNativeTest(t)
	q.SetSize(760, 560)
	r := newReader(lecture.Job{Name: "长课.mp4", Course: "课程", State: "done"})
	var transcript lecture.Transcript
	for i := range 3200 {
		start, end := int64(i*3000), int64((i+1)*3000-1)
		transcript.Segments = append(transcript.Segments, lecture.Segment{Start: &start, End: &end, Text: fmt.Sprintf("第 %04d 段。", i)})
	}
	r.load(transcript)
	q.s.reader = r
	q.Frame()
	q.Key(ui.Cmd, ui.KeyF)
	q.Type("3198")
	q.Advance(500 * time.Millisecond)
	q.Frame()
	if !q.HasText("第 3198 段。") || len(q.Texts()) > 240 {
		t.Fatalf("search missed row / not virtualized, focus %d, %d built", r.focus, len(q.Texts()))
	}
}

func TestNativeReview(t *testing.T) {
	q := newNativeTest(t)
	j := exampleJobs()[1]
	raw, cache := exampleEdits()
	for table, item := range map[string]any{"jobs": j, "transcripts": raw, "transcript_edits": cache} {
		if err := put(q.a.db, table, j.ID, item); err != nil {
			t.Fatal(err)
		}
	}
	q.a.changed()
	q.settle()
	q.click("查看文稿")
	q.settle()
	r := q.s.reader
	if !r.editing.Correction || len(r.rows) != 8 || len(r.changes) != 4 {
		t.Fatalf("before: %v %d %v", r.editing, len(r.rows), r.changes)
	}
	if r.changes[0].Row != 1 || r.changes[0].After != "" || r.changes[1].Row != 1 || !strings.Contains(r.changes[1].After, "频率") {
		t.Fatalf("omission: %v", r.changes)
	}
	q.click("核对 4 段修改")
	q.click("定位到文稿")
	if q.s.review != nil || r.focus != 1 || r.track.cursor != 31000 {
		t.Fatalf("jump %d %.2f", r.focus, r.track.cursor)
	}
	q.click("原始文稿")
	q.settle()
	if r.editing.Correction || len(r.rows) != 9 || r.changes[1].Row != 2 || r.focus != 2 || r.track.cursor != 31000 {
		t.Fatalf("before: %v, %v", r.editing, r.changes)
	}
	q.click("纠错稿")
	q.settle()
	if !r.editing.Correction || len(r.rows) != 8 || r.changes[1].Row != 1 {
		t.Fatal("corrected version not restored")
	}
	saved, err := get[lecture.Transcript](q.a.db, "transcripts", j.ID)
	if err != nil || saved.Segments[1].Text != "嗯。" || !strings.Contains(saved.Segments[2].Text, "评率") {
		t.Fatal("original changed")
	}
	q.s.connection.LLM.Ready = true
	q.click("重新纠错")
	q.click("返回")
	if q.s.pendingAction != nil || r.editing.Running {
		t.Fatal("rerun wasn't canceled")
	}
}

func TestNativeMarksSurviveEditsAndReopening(t *testing.T) {
	q := newNativeTest(t)
	j := exampleJobs()[1]
	raw, cache := exampleEdits()
	for table, item := range map[string]any{"jobs": j, "transcripts": raw, "transcript_edits": cache} {
		if err := put(q.a.db, table, j.ID, item); err != nil {
			t.Fatal(err)
		}
	}
	q.a.changed()
	q.settle()
	q.click("查看文稿")
	q.settle()
	q.click("标记待复核 第 2 段")
	q.click("标记待复核 第 4 段")
	r := q.s.reader
	if !slices.Equal(r.marks.indices, []int{2, 4}) {
		t.Fatal(r.marks)
	}
	q.click("下一条标记")
	if r.focus != 1 || r.track.cursor != 31000 {
		t.Fatalf("mark nav %d %.1f", r.focus, r.track.cursor)
	}
	q.click("下一条标记")
	if r.focus != 3 {
		t.Fatal(r.focus)
	}
	q.click("上一条标记")
	q.click("原始文稿")
	q.settle()
	if !slices.Equal(r.marks.visible, []int{2, 4}) {
		t.Fatalf("mark shifted: %+v", r.marks)
	}
	q.click("标记待复核 第 2 段")
	q.click("取消复核标记 第 2 段")
	q.click("标记待复核 第 2 段")
	q.click("返回转写台")
	q.click("查看文稿")
	q.settle()
	r = q.s.reader
	if !slices.Equal(r.marks.visible, []int{1, 2, 4}) {
		t.Fatalf("lost marks after reopening: %+v", r.marks)
	}
	q.click("纠错稿")
	q.settle()
	if !slices.Equal(r.marks.visible, []int{1, 3}) || !slices.Equal(r.marks.indices, []int{1, 2, 4}) {
		t.Fatal(r.marks)
	}
	q.click("下一条标记")
	q.Key(ui.Cmd, ui.KeyB)
	q.settle()
	got, err := get[[]int](q.a.db, "app_meta", marksKey(j.ID))
	if err != nil || !slices.Equal(got, []int{1, 4}) {
		t.Fatalf("save order %v %v", got, err)
	}
}

func TestNativeTermsValidationAndPaste(t *testing.T) {
	q := newNativeTest(t)
	q.SetSize(760, 560)
	q.field("添加热词")
	q.SetClipboard("动稳定\r\n短路，动稳定\n频率；阻尼")
	q.Key(ui.Cmd, ui.KeyV)
	q.Frame()
	d := &q.s.draft
	if !slices.Equal(d.terms, []string{"动稳定", "短路", "频率", "阻尼"}) || d.word != "" {
		t.Fatalf("paste: %v %q", d.terms, d.word)
	}
	var words []string
	for i := range 37 {
		words = append(words, fmt.Sprintf("术语%d", i))
	}
	q.Type(strings.Join(words, "、"))
	q.Key(0, ui.KeyEnter)
	q.Frame()
	if !d.invalid() || len(d.terms) != 41 {
		t.Fatalf("term count %d, invalid %t", len(d.terms), d.invalid())
	}
	q.click("移除热词 术语36")
	if d.invalid() || len(d.terms) != 40 {
		t.Fatalf("count after removing: %d", len(d.terms))
	}
	d.terms = []string{strings.Repeat("字", 350)}
	if d.invalid() {
		t.Fatal("350 runes should be allowed")
	}
	d.word = "超"
	if !d.invalid() {
		t.Fatal("uncommitted term must count")
	}
}

func TestNativeBatchAvoidsOverwrite(t *testing.T) {
	q := newNativeTest(t)
	dir := q.a.root
	const existing = "我的原文"
	path := filepath.Join(dir, "同名.txt")
	if err := os.WriteFile(path, []byte(existing), 0600); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for i := range 2 {
		j := lecture.Job{ID: fmt.Sprintf("abcd1234-1234-1234-1234-%012d", i), Name: "同名.mp4", State: "done"}
		ids = append(ids, j.ID)
		if e := put(q.a.db, "jobs", j.ID, j); e != nil {
			t.Fatal(e)
		}
		if e := put(q.a.db, "transcripts", j.ID, lecture.Transcript{Text: fmt.Sprint(i)}); e != nil {
			t.Fatal(e)
		}
	}
	openDialog = func(o mygo.OpenDialogOptions) ([]string, error) { return []string{dir}, nil }
	report, err := q.s.desktop.ExportBatch(q.a.ctx, append(ids, ids[0]), "txt")
	if err != nil || report.Exported != 2 {
		t.Fatalf("%+v %v", report, err)
	}
	for filename, want := range map[string]string{"同名.txt": existing, "同名 · abcd1234.txt": "0\n", "同名 · abcd1234 (2).txt": "1\n"} {
		data, e := os.ReadFile(filepath.Join(dir, filename))
		if e != nil || string(data) != want {
			t.Fatalf("%s: %q %v", filename, data, e)
		}
	}
}

func TestNativeBulkTerms(t *testing.T) {
	q := newNativeTest(t)
	q.SetSize(760, 560)
	d := &q.s.draft
	q.click("批量编辑热词")
	if q.HasText("复制热词") || q.HasText("清空热词") {
		t.Fatal("empty editor should not show copy or clear")
	}
	if b, ok := q.AccessByRole(ui.RoleButton, "应用热词"); !ok || !b.Disabled {
		t.Fatal("unchanged empty terms can be applied")
	}
	q.click("取消")
	d.terms = []string{"声强", "频率"}
	q.Frame()
	q.click("批量编辑热词")
	q.Key(ui.Cmd, ui.KeyA)
	q.Type("声强，频率、声强")
	if b, ok := q.AccessByRole(ui.RoleButton, "应用热词"); !ok || !b.Disabled {
		t.Fatal("equivalent hotwords are still marked as changed")
	}
	q.Key(ui.Cmd, ui.KeyA)
	q.Type("频谱，频率、频谱")
	q.click("复制热词")
	if q.Clipboard() != "频谱、频率" {
		t.Fatal(q.Clipboard())
	}
	q.click("应用热词")
	if q.s.terms != nil || !slices.Equal(d.terms, []string{"频谱", "频率"}) {
		t.Fatal(d.terms)
	}
	q.click("批量编辑热词")
	q.click("清空热词")
	q.Key(0, ui.KeyEscape)
	if len(d.terms) != 2 || q.s.terms != nil {
		t.Fatal("cancel failed")
	}
	q.field("添加热词")
	q.Key(0, ui.KeyBackspace)
	if len(d.terms) != 1 || d.word != "频率" {
		t.Fatalf("edit last: %v %q", d.terms, d.word)
	}
	q.click("批量编辑热词")
	q.Key(ui.Cmd, ui.KeyA)
	q.Type(strings.Repeat("字", 351))
	if a, ok := q.AccessByRole(ui.RoleButton, "应用热词"); !ok || !a.Disabled {
		t.Fatal("bulk limits missing")
	}
	q.click("清空热词")
	q.click("应用热词")
	if len(d.allTerms()) != 0 {
		t.Fatal("failed to clear")
	}
}

func TestNativeAutoFillNeedsCourseClue(t *testing.T) {
	q := newNativeTest(t)
	s := q.s
	s.connection.ASR.Ready, s.connection.LLM.Ready, s.connection.AutoFill = true, true, true
	d := &s.draft
	for _, name := range []string{"2026-12-19 09-31-55.mp3", "001.m4a"} {
		d.files = []candidate{{LocalFile: media.LocalFile{Name: name}, id: "fixture"}}
		s.firstChanged()
		s.start()
		q.Frame()
		start, ok := q.AccessByRole(ui.RoleButton, "开始转写")
		if !ok || !start.Disabled || d.suggesting || d.waiting || d.warning != "" {
			t.Fatalf("should prompt for input without calling a model for %s", name)
		}
	}
	d.course = "101"
	s.courseEdited()
	if !d.suggesting || s.needsCourseInput() {
		t.Fatal("explicit course name should be used even when numeric")
	}
	d.course = ""
	d.word = "特征值"
	d.editedTerms()
	q.Frame()
	if start, ok := q.AccessByRole(ui.RoleButton, "开始转写"); !ok || start.Disabled || d.suggesting {
		t.Fatal("manual terms should enable transcription without a model")
	}
	d.word = ""
	d.files[0].Name = "第05讲 细胞生物学 2026-05-20.m4a"
	if s.needsCourseInput() {
		t.Fatal("dated file with course name should be usable")
	}
}

func TestNativeModelAndSuggestionLifecycle(t *testing.T) {
	q := newNativeTest(t)
	q.s.connection.ASR.Ready = true
	q.Frame()
	q.click("连接设置")
	provider.HTTPClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/api/v1/models":
			return jsonResponse(200, `{"success":true,"output":{"total":2,"page_no":1,"page_size":100,"models":[{"model":"qwen-demo","inference_metadata":{"request_modality":["Text"],"response_modality":["Text"]}},{"model":"image-only","inference_metadata":{"request_modality":["Image"],"response_modality":["Image"]}}]}}`), nil
		case "/compatible-mode/v1/chat/completions":
			return jsonResponse(200, `{"choices":[{"finish_reason":"stop","message":{"content":"{\"course\":\"信号与系统\",\"terms\":[\"卷积\",\"频谱\"]}"}}]}`), nil
		}
		return nil, fmt.Errorf("unexpected HTTP path: %s", r.URL.Path)
	})}
	q.click("大语言模型")
	q.click("拉取模型")
	q.settle()
	p := q.s.settings
	if !slices.Equal(p.form().models, []string{provider.BailianLanguageModel, "qwen-demo"}) {
		t.Fatalf("models: %v, %q", p.form().models, p.message)
	}
	a, ok := q.AccessByRole(ui.RoleSwitch, "自动填写课程和热词")
	if !ok {
		t.Fatal("auto-fill switch")
	}
	q.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
	if !p.form().autofill {
		t.Fatal("toggle")
	}
	q.click("保存本页")
	q.settle()
	if !q.s.connection.AutoFill || p.problem {
		t.Fatalf("save: %q", p.message)
	}
	q.click("完成")
	src := localRecording(t, "testdata/synthetic.m4a")
	q.DropFiles(200, 200, src.Path)
	q.settle()
	d := &q.s.draft
	if d.course != "信号与系统" || !d.inferred || !d.generated || !slices.Equal(d.terms, []string{"卷积", "频谱"}) {
		t.Fatalf("suggestions: %q %q issue=%s", d.course, d.terms, d.warning)
	}
	q.field("课程名称")
	q.Key(ui.Cmd, ui.KeyA)
	q.Type("电子学")
	if len(d.terms) > 0 || !d.suggesting {
		t.Fatal("old generated terms visible")
	}
	// Let the server finish, but do not post the result to the UI until
	// after a manual change. The late result must never overwrite it.
	q.s.scheduleSuggestions(0)
	q.a.wg.Wait()
	q.field("添加热词")
	q.Type("电场")
	q.Key(0, ui.KeyEnter)
	q.settle()
	if d.course != "电子学" || d.generated || d.suggesting || !slices.Equal(d.terms, []string{"电场"}) {
		t.Fatalf("late result: %q %q", d.course, d.terms)
	}
	saved, err := get[provider.Settings](q.a.db, "settings", 2)
	if err != nil || saved.ASR.Key != "" || saved.LLM.Key != "" || !saved.AutoFill {
		t.Fatal("unsafe or incomplete settings")
	}
}

func TestNativePickerShortcutsAndRetry(t *testing.T) {
	q := newNativeTest(t)
	q.s.connection.ASR.Ready = true
	f := localRecording(t, "testdata/synthetic.m4a")
	openDialog = func(o mygo.OpenDialogOptions) ([]string, error) {
		if o.Directory || !o.Multiple || len(o.Filters) != 1 || !slices.Contains(o.Filters[0].Extensions, "m4a") {
			t.Error("file picker settings")
		}
		return []string{f.Path}, nil
	}
	q.Key(ui.Cmd, ui.KeyO)
	q.settle()
	if len(q.s.draft.files) != 1 {
		t.Fatal("no files")
	}
	openDialog = func(o mygo.OpenDialogOptions) ([]string, error) {
		if !o.Directory || o.Multiple || len(o.Filters) != 0 {
			t.Error("folder picker settings")
		}
		return nil, nil
	}
	q.Key(ui.Cmd|ui.Shift, ui.KeyO)
	q.settle()
	if len(q.s.draft.files) != 1 || q.s.draft.scanning {
		t.Fatal("lost pending file after cancel")
	}
	jobs := exampleJobs()
	j := jobs[3]
	j.SourcePath = f.Path
	cloud := jobs[4]
	cloud.CloudID, cloud.APIBase, cloud.NextQuery = jobs[2].ID, provider.BailianBase, 123456
	for _, item := range []lecture.Job{j, cloud} {
		if err := put(q.a.db, "jobs", item.ID, item); err != nil {
			t.Fatal(err)
		}
	}
	q.a.changed()
	q.settle()
	for _, item := range q.s.jobs {
		if item.SourcePath != "" || item.APIBase != "" || item.CloudID != "" {
			t.Fatal("worker state leaked to the task list")
		}
	}
	q.click("文稿库")
	q.click("重试")
	q.settle()
	saved, err := get[lecture.Job](q.a.db, "jobs", j.ID)
	if err != nil || saved.State != "queued" || saved.Message != "" || saved.SourcePath != f.Path {
		t.Fatal("failed job not queued again")
	}
	q.click("查询原任务")
	q.settle()
	saved, err = get[lecture.Job](q.a.db, "jobs", cloud.ID)
	if err != nil || saved.NextQuery != 0 || saved.CloudID != cloud.CloudID || saved.State != "recognizing" || saved.Message != "" {
		t.Fatal("must reuse cloud ID, never resubmit")
	}
}

func TestNativeBatchActions(t *testing.T) {
	q := newNativeTest(t)
	q.s.connection.LLM.Ready = true
	j := exampleJobs()[1]
	if e := put(q.a.db, "jobs", j.ID, j); e != nil {
		t.Fatal(e)
	}
	if e := put(q.a.db, "transcripts", j.ID, readerFixtureTranscript()); e != nil {
		t.Fatal(e)
	}
	q.a.changed()
	q.settle()
	q.click("文稿库")
	q.click("选择 " + j.Name)
	q.click("纠错")
	q.click("返回")
	if q.s.pendingAction != nil {
		t.Fatal("confirm panel did not close")
	}
	provider.HTTPClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			t.Error("unexpected model path")
		}
		return jsonResponse(200, `{"choices":[{"finish_reason":"stop","message":{"content":"{\"edits\":[],\"fillers\":[]}"}}]}`), nil
	})}
	q.click("纠错")
	q.click("开始纠错")
	q.settle()
	if e := q.s.jobs[0].Editing; e == nil || !e.Done || !e.Correction || e.Running {
		t.Fatalf("unexpected batch state: %+v", e)
	}
	q.Key(ui.Cmd, ui.KeyE)
	if q.s.export == nil || !q.s.export.batch {
		t.Fatal("export shortcut")
	}
	openDialog = func(o mygo.OpenDialogOptions) ([]string, error) {
		if !o.Directory || !o.CreateDirectories {
			t.Error("expected a folder picker")
		}
		return []string{q.a.root}, nil
	}
	q.click("Markdown")
	q.settle()
	out, err := os.ReadFile(filepath.Join(q.a.root, strings.TrimSuffix(j.Name, ".m4a")+".md"))
	if err != nil || !strings.Contains(string(out), "记录仪") {
		t.Fatalf("missing exported document %v", err)
	}
}

func TestNativeConnectionFailure(t *testing.T) {
	q := newNativeTest(t)
	q.s.connection.ASR.Ready = true
	q.Frame()
	q.click("连接设置")
	provider.HTTPClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/uploads" {
			t.Error("connection check submitted content")
		}
		return jsonResponse(401, `{"code":"InvalidApiKey","message":"sensitive body"}`), nil
	})}
	q.click("测试已保存连接")
	q.settle()
	p := q.s.settings
	if !p.problem || !strings.Contains(p.message, "InvalidApiKey") || strings.Contains(p.message, "sensitive") || strings.Contains(p.message, "sk-local-fixture") {
		t.Fatal("expected a redacted failure message")
	}
	q.field("Base URL")
	q.Type("http://example.invalid")
	q.click("保存本页")
	q.settle()
	if !p.problem || q.s.connection.ASR.Base != provider.BailianBase {
		t.Fatal("invalid address should never be saved")
	}
}

func TestNativeToolbarInsets(t *testing.T) {
	q := newNativeTest(t)
	q.SetSize(760, 560)
	for _, bar := range []ui.TitleBar{{Height: 44, Left: 82}, {Height: 44, Right: 148}, {Height: 44, Right: 182}} {
		q.SetTitleBar(bar)
		var last float32
		for _, name := range []string{"转写台", "文稿库", "外观", "连接设置"} {
			b, ok := q.Find(name)
			if !ok || b.W < 18 || b.X < max(bar.Left, last) || b.X+b.W > 760-bar.Right || b.Y < 0 {
				t.Fatalf("%s rect %+v insets %+v", name, b, bar)
			}
			last = b.X + b.W
		}
	}
}

func TestNativeCourseHistory(t *testing.T) {
	q := newNativeTest(t)
	s := q.s
	d := &s.draft
	s.connection.ASR.Ready, s.connection.LLM.Ready, s.connection.AutoFill = true, true, true
	jobs := exampleJobs()
	jobs[0].Terms = []string{"冲激响应", "零输入响应"}
	jobs[1].Terms = []string{"旧词"}
	jobs[4].Course = "未分类"
	jobs[5].Course = "  "
	s.setRecords(jobs)
	if len(s.courses) != 2 {
		t.Fatal("same course should appear once, empty names should be skipped")
	}
	q.Frame()
	canceled := false
	d.cancel = func() { canceled = true }
	d.suggesting = true
	q.click("最近课程")
	q.Key(0, ui.KeyHome)
	q.Key(0, ui.KeyEnter)
	q.settle()
	if d.course != jobs[0].Course || !slices.Equal(d.terms, jobs[0].Terms) || !canceled || !d.reused || d.suggesting {
		t.Fatalf("did not reuse latest local terms: %q %v canceled=%v", d.course, d.terms, canceled)
	}
	d.terms[0] = "手动修改"
	d.editedTerms()
	d.word = "未提交"
	if jobs[0].Terms[0] == d.terms[0] {
		t.Fatal("draft shares term storage with history")
	}
	pickSecond := func() {
		q.click("最近课程")
		q.Key(0, ui.KeyEnd)
		q.Key(0, ui.KeyEnter)
		q.Frame()
	}
	pickSecond()
	q.click("返回")
	if d.word != "未提交" || d.terms[0] != "手动修改" || d.course != jobs[0].Course {
		t.Fatal("cancel overwrote input")
	}
	pickSecond()
	q.click("沿用课程")
	d.files = []candidate{{LocalFile: media.LocalFile{Name: "2026-01-01.m4a"}, id: "fixture"}}
	s.firstChanged()
	if d.course != jobs[3].Course || d.word != "" || len(d.terms) != 0 || d.suggesting || !d.reused {
		t.Fatal("empty term list should not call auto fill when importing")
	}
	d.course = ""
	s.courseEdited()
	if d.reused {
		t.Fatal("editing the name should release history selection")
	}
}
