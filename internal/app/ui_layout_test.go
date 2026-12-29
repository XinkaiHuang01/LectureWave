package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/media"
)

func visibleControl(t *testing.T, q *nativeTest, name string, width, height int) ui.Rect {
	t.Helper()
	box, ok := q.Find(name)
	if !ok || box.X < 0 || box.W < 16 || box.X+box.W > float32(width)+.5 ||
		box.Y < 0 || box.H < 12 || box.Y+box.H > float32(height)+.5 {
		t.Fatalf("control %q clipped at %d x %d: %+v", name, width, height, box)
	}
	return box
}

func TestNativeLayoutWidths(t *testing.T) {
	for _, size := range [][2]int{{320, 520}, {360, 640}, {390, 844}, {480, 800}, {540, 560}, {699, 628}, {700, 610}, {759, 560}, {760, 560}, {834, 1194}, {1024, 768}, {1440, 900}} {
		w, h := size[0], size[1]
		t.Run(fmt.Sprintf("%dx%d", w, h), func(t *testing.T) {
			q := newNativeTest(t)
			q.SetSize(w, h)
			check := func(name string) ui.Rect { return visibleControl(t, q, name, w, h) }
			for _, bar := range []ui.TitleBar{{Height: 44, Right: 182}, {Height: 44, Left: 82}} {
				q.SetTitleBar(bar)
				for _, name := range []string{"连接设置", "外观", "转写台", "文稿库"} {
					b := check(name)
					if b.Y < bar.Height && (b.X < bar.Left || b.X+b.W > float32(w)-bar.Right) {
						t.Fatalf("system buttons overlap %q: %+v in %+v", name, b, bar)
					}
				}
			}
			check("选择文件")
			q.click("连接设置")
			check("保存本页")
			check("完成")
			q.click("完成")
			jobs := exampleJobs()
			q.s.setRecords(jobs)
			q.Frame()
			q.click("文稿库")
			for _, name := range []string{"导入文件", "搜索文稿库", "已停止", "需关注", "全选当前文稿", "取消"} {
				check(name)
			}
			q.click("已完成")
			q.click("全选当前文稿")
			check("查看文稿")
			check("取消选择")
			check("批量纠错")
			check("批量导出")
			q.click("批量导出")
			for _, name := range []string{"Markdown", "纯文本", "SRT 字幕", "关闭导出"} {
				check(name)
			}
			q.click("关闭导出")
			q.s.reader = readerFixture()
			q.Frame()
			for _, name := range []string{"导出文稿", "复制全文", "查找文稿", "按时间定位"} {
				check(name)
			}
			slider := check("按时间定位")
			if slider.W < 100 {
				t.Fatalf("not enough room to scrub: %+v", slider)
			}
			if stackPanels(float32(w), float32(h)) {
				q.click("阅读工具")
				check("关闭阅读工具")
			}
			check("放大字号")
		})
	}
}

func TestNativeSmallWindowScrolling(t *testing.T) {
	q := newNativeTest(t)
	q.SetSize(320, 520)
	if !q.DropFiles(50, 180, localRecording(t, "testdata/synthetic.m4a").Path) {
		t.Fatal("drop")
	}
	q.settle()
	q.Scroll(80, 340, 0, 900)
	q.Advance(250 * time.Millisecond)
	visibleControl(t, q, "开始转写", 320, 520)
	if b, ok := q.AccessByRole(ui.RoleButton, "开始转写"); !ok || !b.Disabled || !q.HasText(configureSpeechHint) {
		t.Fatal("unconfigured import must direct users to the toolbar")
	}
	q.Key(ui.Cmd, ui.KeyEnter)
	if q.s.settings != nil {
		t.Fatal("start shortcut opened a second settings entry")
	}
	q.click("连接设置")
	if q.s.settings == nil || q.HasText("跟随系统") || q.HasText("夜间") {
		t.Fatal("connection settings must not include appearance controls")
	}
	q.click("完成")
	q.click("外观")
	visibleControl(t, q, "跟随系统", 320, 520)
	q.click("夜间")
	if q.s.source != mygo.ThemeDark {
		t.Fatal("appearance switch unreachable")
	}
	q.Advance(250 * time.Millisecond)
	q.click("外观")
	q.click("跟随系统")
	if q.s.source != mygo.ThemeSystem {
		t.Fatal("unable to restore system appearance")
	}
	q.Advance(250 * time.Millisecond)
	q.click("批量编辑热词")
	q.Type("励磁、阻尼")
	q.click("应用热词")
	if len(q.s.draft.terms) != 2 {
		t.Fatal(q.s.draft.terms)
	}
}

func TestNativeQueueScrolling(t *testing.T) {
	for _, width := range []int{320, 390, 834, 1440} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			q := newNativeTest(t)
			height := map[int]int{320: 520, 390: 844, 834: 1194, 1440: 900}[width]
			q.SetSize(width, height)
			files := make([]media.LocalFile, 9)
			for i := range files {
				name := fmt.Sprintf("第 %02d 讲  傅里叶级数与频谱分析.mp4", i+1)
				files[i] = media.LocalFile{Name: name, Path: name, Size: 1048576}
			}
			q.s.draft.appendFiles(files)
			q.Frame()
			q.Advance(300 * time.Millisecond)
			box := func(i int) ui.Rect { return visibleControl(t, q, "移除 "+files[i].Name, width, height) }
			first, third := box(0), box(2)
			if first.X != third.X || third.Y-first.Y != 2*queueRow {
				t.Fatalf("uneven queue rows: %+v %+v", first, third)
			}
			q.Scroll(first.X-40, first.Y+8, 0, 800)
			q.Advance(300 * time.Millisecond)
			box(8)
			q.click("移除 " + files[8].Name)
			if n := len(q.s.draft.files); n != 8 || q.s.draft.files[n-1].Name != files[7].Name {
				t.Fatal("could not remove the last scrolled file")
			}
		})
	}
}

func TestNativeLongConfirmation(t *testing.T) {
	q := newNativeTest(t)
	q.SetSize(320, 520)
	q.s.confirm("替换当前填写的内容？", strings.Repeat("很长的课程名称和术语描述。", 64), "沿用课程", func() {
		t.Fatal("unexpected confirmation")
	})
	q.Frame()
	visibleControl(t, q, "沿用课程", 320, 520)
	q.click("返回")
	if q.s.pendingAction != nil {
		t.Fatal("dismiss button out of reach")
	}
}

func TestNativeCompactReading(t *testing.T) {
	q := newNativeTest(t)
	q.SetSize(390, 844)
	q.s.reader = readerFixture()
	q.Frame()
	r := q.s.reader
	q.Key(ui.Cmd, ui.KeyF)
	q.Type("频率")
	q.click("下一处")
	q.click("阅读工具")
	q.click("放大字号")
	if r.size != 18 || r.focus != 4 {
		t.Fatal("search or size")
	}
	q.click("频谱")
	if r.toolsOpen || r.query != "频谱" || r.focus != 5 || r.track.cursor != 81000 {
		t.Fatalf("expected the sixth paragraph at 01:21, got query %q, row %d, time %.0f", r.query, r.focus, r.track.cursor)
	}
	q.Advance(300 * time.Millisecond)
	q.Key(ui.Cmd, ui.KeyB)
	q.click("阅读工具")
	q.click("定位标记")
	if r.toolsOpen || r.focus != 5 {
		t.Fatalf("bookmark navigation, row %d, marks %v", r.focus, r.marks.visible)
	}
	q.click("阅读工具")
	q.SetSize(1180, 810)
	q.Frame()
	if q.s.modalOpen() || r.toolsOpen || r.size != 18 || r.focus != 5 || len(r.marks.visible) != 1 {
		t.Fatal("resize lost reading state")
	}
	q.SetSize(320, 520)
	q.Frame()
	q.click("复制全文")
	if !strings.Contains(q.Clipboard(), "频谱") {
		t.Fatal("copy from narrow reader")
	}
	q.click("导出文稿")
	q.click("关闭导出")
	q.click("返回转写台")
	if q.s.reader != nil {
		t.Fatal("back from narrow reader")
	}
}

func TestNativeLibraryPreview(t *testing.T) {
	q := newNativeTest(t)
	q.SetSize(390, 844)
	jobs := exampleJobs()[1:3]
	raw, edits := exampleEdits()
	for i, j := range jobs {
		if err := put(q.a.db, "jobs", j.ID, j); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if err := put(q.a.db, "transcripts", j.ID, raw); err != nil {
				t.Fatal(err)
			}
			if err := put(q.a.db, "transcript_edits", j.ID, edits); err != nil {
				t.Fatal(err)
			}
		} else if err := put(q.a.db, "transcripts", j.ID, lecture.Transcript{Text: "旧版文稿\n分成两段"}); err != nil {
			t.Fatal(err)
		}
	}
	q.a.changed()
	q.settle()
	q.click("文稿库")
	q.click("选择 " + jobs[0].Name)
	q.settle()
	p := q.s.library.preview
	if p == nil || !p.ready || !p.corrected || len(p.segments) != 8 || strings.Contains(p.segments[1].Text, "评率") || !q.HasText("文稿预览") {
		t.Fatal("preview must match the corrected version")
	}
	q.click("选择 " + jobs[1].Name)
	if q.s.library.preview != nil || q.HasText("文稿预览") {
		t.Fatal("preview should close for multi-select")
	}
	q.click("选择 " + jobs[0].Name)
	q.settle()
	p = q.s.library.preview
	if p == nil || p.id != jobs[1].ID || p.corrected || len(p.segments) != 2 || p.segments[1].Text != "分成两段" {
		t.Fatal("old preview or missing legacy paragraphs")
	}
	q.SetSize(320, 520)
	q.Frame()
	if q.HasText("文稿预览") {
		t.Fatal("preview obscures actions in a short window")
	}
	q.SetSize(834, 1194)
	q.settle()
	if _, ok := q.Find("阅读全文"); ok {
		t.Fatal("preview repeats the nearby row action")
	}
	q.click("查看文稿")
	q.settle()
	if q.s.reader == nil || q.s.reader.job.ID != jobs[1].ID || q.s.library.preview != nil {
		t.Fatal("open full transcript")
	}
	q.click("返回文稿库")
	q.settle()
	q.click("取消选择")
	if q.s.library.preview != nil {
		t.Fatal("cleared selection retained preview")
	}
}

func TestNativePreviewTruncation(t *testing.T) {
	text := strings.Repeat("暂态", 200)
	source := lecture.Transcript{Segments: make([]lecture.Segment, 15)}
	for i := range source.Segments {
		source.Segments[i].Text = text
	}
	p := previewOf(lecture.Job{}, source)
	if len(p.segments) != 12 || p.chars != 6000 || p.segments[0].Text != strings.Repeat("暂态", 110)+"…" || source.Segments[0].Text != text {
		t.Fatal("preview should limit text without changing the source or the full count")
	}
}

func TestNativeSearchPreservesViewport(t *testing.T) {
	q := newNativeTest(t)
	q.SetSize(390, 844)
	q.s.reader = readerFixture()
	q.Frame()
	r := q.s.reader
	before := visibleControl(t, q, "复制时间 00:00", 390, 844)
	visibleControl(t, q, "复制时间 00:31", 390, 844)
	q.Key(ui.Cmd, ui.KeyF)
	q.Type("频率")
	q.Advance(300 * time.Millisecond)
	after := visibleControl(t, q, "复制时间 00:00", 390, 844)
	if after.Y != before.Y || r.focus != 2 {
		t.Fatalf("visible match shifted the viewport from %.1f to %.1f, row %d", before.Y, after.Y, r.focus)
	}
	q.Key(ui.Cmd, ui.KeyA)
	q.Type("课后")
	q.Advance(300 * time.Millisecond)
	visibleControl(t, q, "复制时间 02:06", 390, 844)
	if r.focus != 8 {
		t.Fatal("offscreen match did not scroll into view")
	}
	// A search can be submitted before the first layout of a loaded document.
	q.s.reader = readerFixture()
	r = q.s.reader
	r.query = "频率"
	r.find()
	q.Frame()
	q.Advance(300 * time.Millisecond)
	visibleControl(t, q, "复制时间 00:00", 390, 844)
	visibleControl(t, q, "复制时间 00:31", 390, 844)
}

func TestNativeHourTimestamps(t *testing.T) {
	if timeLabel(17000, 3599999, 390) != "00:17" || timeLabel(17000, 3600000, 390) != "00:00:17" {
		t.Fatal("narrow timestamps must keep the hour for long recordings")
	}
	q := newNativeTest(t)
	q.SetSize(834, 1194)
	q.s.reader = hourExample()
	q.Frame()
	check := func(label string) ui.Rect { return visibleControl(t, q, "复制时间 "+label, 834, 1194) }
	before, after := check("00:59:52"), check("01:00:06")
	if before.X != after.X || before.W != after.W {
		t.Fatalf("timestamps no longer line up across the hour: %+v %+v", before, after)
	}
	q.SetSize(390, 844)
	q.Frame()
	q.s.reader.jump(4)
	q.Frame()
	q.click("复制时间 01:00:06")
	if q.Clipboard() != "01:00:06" {
		t.Fatal("copied timestamp lost the hour")
	}
}

func TestNativeThemeChangesInOneFrame(t *testing.T) {
	q := newNativeTest(t)
	q.SetSize(390, 844)
	q.Advance(300 * time.Millisecond)
	field := visibleControl(t, q, "课程名称", 390, 844)
	if e, ok := q.AccessByRole(ui.RoleTextField, "课程名称"); ok {
		field = e.Bounds
	} else {
		t.Fatal("course input")
	}
	pixel := func() uint8 { return q.Image().RGBAAt(int(field.X+field.W-14), int(field.Y+field.H/2)).R }
	for _, theme := range []mygo.ThemeSource{mygo.ThemeDark, mygo.ThemeLight, mygo.ThemeDark} {
		q.s.setAppearance(theme)
		q.Frame()
		first := pixel()
		q.Advance(300 * time.Millisecond)
		if after := pixel(); first != after || (first < 80) != (theme == mygo.ThemeDark) {
			t.Fatalf("mixed %v colors: %d -> %d", theme, first, after)
		}
	}
}

func TestNativeRecentAndImportControls(t *testing.T) {
	q := newNativeTest(t)
	q.SetSize(834, 1194)
	jobs := exampleJobs()
	for _, count := range []int{0, 1, recentLimit, recentLimit + 1, 0} {
		q.s.setRecords(jobs[:count])
		q.Frame()
		if q.HasText("最近任务") != (count > 0) || q.HasText("查看全部") != (count > recentLimit) {
			t.Fatalf("wrong recent controls for %d records", count)
		}
	}
	d := &q.s.draft
	d.appendFiles([]media.LocalFile{{Name: "one.mp3", Path: "one.mp3", Size: 1048576}})
	q.Frame()
	if q.HasText("清空") || q.HasText("共 1.0 MiB") || !q.HasText("1.0 MiB") {
		t.Fatalf("single file controls: %v", q.Texts())
	}
	button := visibleControl(t, q, "移除 one.mp3", 834, 1194)
	q.Scroll(button.X-36, button.Y+6, 0, 300)
	q.Advance(250 * time.Millisecond)
	if after := visibleControl(t, q, "移除 one.mp3", 834, 1194); after != button {
		t.Fatalf("short queue scrolled: %v -> %v", button, after)
	}
	d.appendFiles([]media.LocalFile{{Name: "two.mp3", Path: "two.mp3", Size: 1048576}})
	q.Frame()
	if !q.HasText("共 2.0 MiB") {
		t.Fatalf("combined file size missing: %v", q.Texts())
	}
	q.click("清空")
	if len(d.files) != 0 {
		t.Fatal("clear did not empty the queue")
	}
}

func TestNativeLibrarySelectionStates(t *testing.T) {
	for _, size := range [][2]int{{320, 520}, {834, 1194}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			q := newNativeTest(t)
			q.SetSize(size[0], size[1])
			q.Key(ui.Cmd, ui.Key2)
			q.Key(ui.Cmd, ui.KeyN)
			if q.s.current != libraryPage || !q.HasText("导入文件") || q.HasText("搜索文稿库") || q.HasText("全部") || q.HasText("共 0 项") {
				t.Fatalf("unexpected empty library: %v", q.Texts())
			}
			jobs := exampleJobs()
			q.s.setRecords(jobs[:1])
			q.Frame()
			if q.HasText("全选") || !q.HasText("搜索文稿库") || q.HasText("共 1 项") != (size[0] < 520) {
				t.Fatalf("processing-only library: %v", q.Texts())
			}
			q.s.setRecords(jobs[1:2])
			q.Frame()
			q.click("选择 " + jobs[1].Name)
			if q.HasText("全选") || q.HasText("取消选择") || q.HasText("批量") {
				t.Fatal("redundant single-item selection actions")
			}
			if el, ok := q.AccessByRole(ui.RoleButton, "已纠错"); !ok || !el.Disabled {
				t.Fatal("completed document must not trigger another batch")
			}
			visibleControl(t, q, "导出", size[0], size[1])
			q.click("处理中")
			if !q.HasText("清除搜索和筛选") || !q.HasText("取消选择") {
				t.Fatal("filtered-out selection cannot be cleared")
			}
			q.click("取消选择")
			q.click("清除搜索和筛选")
			q.s.setRecords(jobs[1:3])
			q.Frame()
			q.click("全选当前文稿")
			if el, ok := q.AccessByRole(ui.RoleButton, "批量纠错"); !ok || el.Disabled {
				t.Fatal("an eligible selected document must allow batch correction")
			}
			jobs[2].Editing = &lecture.EditingState{Running: true}
			q.s.setRecords(jobs[1:3])
			q.Frame()
			if el, ok := q.AccessByRole(ui.RoleButton, "无需纠错"); !ok || !el.Disabled {
				t.Fatal("none of the selected documents need correction")
			}
			q.click("处理中")
			q.click("取消选择")
			if len(q.s.library.selected) != 0 {
				t.Fatal("clear failed across filters")
			}
			q.Key(ui.Cmd, ui.Key1)
			if q.s.current != deskPage {
				t.Fatal("workspace shortcut failed")
			}
		})
	}
}
