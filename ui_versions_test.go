package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestNativeRestoreAndExport(t *testing.T) {
	q := newNativeTest(t)
	q.SetSize(390, 844)
	job := exampleJobs()[1]
	raw, prior := exampleEdits()
	pending := Cache{Previous: &prior, Enabled: true, Total: 6, Next: 2}
	for table, value := range map[string]any{"jobs": job, "transcripts": raw, "transcript_edits": pending} {
		if err := put(q.a.db, table, job.ID, value); err != nil {
			t.Fatal(err)
		}
	}
	q.a.changed()
	q.settle()
	if state := q.s.jobs[0].Editing; !state.RestoreAvailable || state.RerunAvailable || state.Completed != 2 {
		t.Fatal("stale cache state", state)
	}
	q.click("查看文稿")
	q.settle()
	q.click("阅读工具")
	if _, ok := q.Find("继续纠错"); !ok {
		t.Fatal("missing option to resume")
	}
	q.click("恢复上次纠错稿")
	q.click("返回")
	if !q.s.reader.editing.RestoreAvailable {
		t.Fatal("cancel discarded progress")
	}
	q.click("阅读工具")
	q.click("恢复上次纠错稿")
	q.click("恢复纠错稿")
	q.settle()
	r := q.s.reader
	if !r.editing.Correction || r.editing.RestoreAvailable || len(r.changes) == 0 {
		t.Fatal("original or unrestored transcript in reader", r.editing)
	}
	if r.shown.Originals[1] != raw.Segments[2].Text || r.source(1) != 2 {
		t.Fatal("visible and source indices differ")
	}
	target := filepath.Join(q.a.root, "阅读稿.txt")
	saveDialog = func(mygo.SaveDialogOptions) (string, error) { return target, nil }
	q.click("导出")
	q.click("纯文本")
	q.settle()
	data, err := os.ReadFile(target)
	if err != nil || string(data) != document(job, r.shown, "txt") || strings.Contains(string(data), "评率") {
		t.Fatal("TXT out of sync with reading version", err)
	}
}

func TestNativeBatchExportDetails(t *testing.T) {
	q := newNativeTest(t)
	q.SetSize(320, 520)
	jobs := exampleJobs()[1:3]
	raw := sampleTranscript()
	for i, j := range jobs {
		if err := put(q.a.db, "jobs", j.ID, j); err != nil {
			t.Fatal(err)
		}
		tr := raw
		if i == 1 {
			tr = Transcript{Segments: []Segment{{Start: new(int64(10)), Text: "缺少结束时间的测试内容"}}}
		}
		if err := put(q.a.db, "transcripts", j.ID, tr); err != nil {
			t.Fatal(err)
		}
	}
	q.a.changed()
	q.settle()
	dir := t.TempDir()
	existing := filepath.Join(dir, strings.TrimSuffix(jobs[0].Name, filepath.Ext(jobs[0].Name))+".srt")
	if err := os.WriteFile(existing, []byte("已有字幕"), 0600); err != nil {
		t.Fatal(err)
	}
	openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{dir}, nil }
	q.click("文稿库")
	q.click("全选当前文稿")
	q.click("批量导出")
	if !q.HasText("SRT · 缺少结束时间") || !q.HasText(jobs[1].Name) {
		t.Fatal("skipped file or cause not shown")
	}
	q.click("SRT 字幕")
	q.settle()
	if q.s.export == nil || q.s.export.report == nil {
		t.Fatal("no batch result")
	}
	got := q.s.export.report
	if got.Exported != 1 || got.Renamed != 1 || len(got.Skipped) != 1 || got.Skipped[0].ID != jobs[1].ID || !q.HasText("缺少结束时间") {
		t.Fatal(got)
	}
	if b, e := os.ReadFile(existing); e != nil || string(b) != "已有字幕" {
		t.Fatal("old file overwritten")
	}
	q.click("完成")
	jobs[0].Editing = &EditingState{Running: true, Rerunning: true}
	q.s.openExport(jobs[:1], true)
	q.Frame()
	for _, label := range []string{"Markdown", "纯文本", "SRT 字幕"} {
		if item, ok := q.AccessByRole(ui.RoleButton, label); !ok || item.Disabled != (label != "SRT 字幕") {
			t.Fatalf("wrong availability during correction for %q", label)
		}
	}
	q.s.setRecords([]Job{{ID: jobs[0].ID, State: "done", Subtitles: true, Editing: &EditingState{Done: true, Correction: true}}})
	q.Frame()
	if item, ok := q.AccessByRole(ui.RoleButton, "纯文本"); !ok || item.Disabled || !jobs[0].Editing.Running {
		t.Fatal("open dialog did not follow correction completion independently of its input")
	}
}

func TestNativeMissingManuscript(t *testing.T) {
	q := newNativeTest(t)
	j := exampleJobs()[1]
	if err := put(q.a.db, "jobs", j.ID, j); err != nil {
		t.Fatal(err)
	}
	q.a.changed()
	q.settle()
	q.click("文稿库")
	q.click("需关注")
	if !q.HasText(missingTranscript) {
		t.Fatal("missing transcript is presented as complete")
	}
	if _, ok := q.Find("查看文稿"); ok {
		t.Fatal("broken reader link")
	}
	if _, ok := q.Find("选择 " + j.Name); ok {
		t.Fatal("missing transcript selectable")
	}
}

func TestNativePortraitLibraryUsesAvailableSpace(t *testing.T) {
	q := newNativeTest(t)
	jobs := exampleJobs()
	j := jobs[1]
	if err := put(q.a.db, "transcripts", j.ID, sampleTranscript()); err != nil {
		t.Fatal(err)
	}
	q.SetSize(834, 1194)
	q.s.setRecords(jobs)
	q.s.navigate(libraryPage)
	q.s.library.selected[j.ID] = true
	q.settle()
	visibleControl(t, q, "阅读全文", 834, 1194)
	visibleControl(t, q, "批量导出", 834, 1194)
	q.SetSize(834, 610)
	q.settle()
	if q.HasText("文稿预览") {
		t.Fatal("short window lost the scrollable library")
	}
	visibleControl(t, q, "批量导出", 834, 610)
}
