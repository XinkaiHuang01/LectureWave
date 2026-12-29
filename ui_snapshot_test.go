package main

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func exampleJobs() []Job {
	names := []string{
		"第 06 讲  傅里叶变换与频谱分析.mp4",
		"第 05 讲  从时域到频域.m4a",
		"第 04 讲  连续时间系统的响应.mp4",
		"讲座回放  复杂网络中的信息传播.mov",
		"2026-04-14  空间与声音的关系.wav",
		"线性代数  特征值和特征向量.mkv",
		"第 03 讲  卷积与冲激响应.mp4",
	}
	states := []string{"recognizing", "done", "done", "failed", "uncertain", "canceled", "done"}
	courses := []string{"信号与系统", "信号与系统", "信号与系统", "计算传播学", "建筑声学", "线性代数", "信号与系统"}
	var jobs []Job
	for i, name := range names {
		j := Job{ID: fmt.Sprintf("%08d-1234-1234-1234-123456789abc", i), Name: name, Course: courses[i], State: states[i], Size: int64((i + 3) * 75690311), Duration: float64(2963 + i*79), Subtitles: i != 2}
		if j.State == "done" {
			j.Editing = &EditingState{Done: i == 1, Correction: i == 1}
		}
		if j.State == "failed" {
			j.Message = "音轨提取失败，请检查媒体文件。"
			j.Retryable = true
		}
		if j.State == "uncertain" {
			j.CanQuery = true
		}
		jobs = append(jobs, j)
	}
	return jobs
}

func exampleEdits() (Transcript, Cache) {
	raw := sampleTranscript()
	raw.Segments[1].Text = "嗯。"
	raw.Segments[2].Text = "每秒振动的次数叫作评率。比如，一根弦每秒完成 440 次振动，我们就说它的频率是 440 赫兹。"
	raw.Segments[4].Text = "其中最低的频率叫作机频。其余频率如果是基频的整数倍，就属于这一组谐波。"
	raw.Segments[5].Text = "把声音里的频率按高低排开，再把每个频率的强度画出来，就得到一张平谱。"
	cache := Cache{Done: true, Enabled: true, Next: 1, Total: 1, Replacements: map[int]string{
		2: strings.Replace(raw.Segments[2].Text, "评率", "频率", 1),
		4: strings.Replace(raw.Segments[4].Text, "机频", "基频", 1),
		5: strings.Replace(raw.Segments[5].Text, "平谱", "频谱", 1),
	}}
	return raw, cache
}

// Shift the offline example to span the hour boundary. It stays visibly
// labelled as an example and never becomes a task in the library.
func hourExample() *reader {
	r := newReader(Job{Name: "跨小时定位", Course: "声音的物理学", State: "done", Subtitles: true, Duration: 3682})
	r.sample = true
	t := sampleTranscript()
	for _, seg := range t.Segments {
		*seg.Start += 3540000
		*seg.End += 3540000
	}
	r.load(t)
	r.jump(4)
	return r
}

// This explicit opt-in writes reference images from the actual Go view.
// No desktop window, real workspace, keychain, or network is involved.
func TestNativeSnapshots(t *testing.T) {
	dir := os.Getenv("LECTUREWAVE_SNAPSHOTS")
	if dir == "" {
		t.Skip("set LECTUREWAVE_SNAPSHOTS to capture the native interface")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, size := range [][2]int{{1180, 810}, {1440, 900}, {834, 1194}, {390, 844}, {320, 520}, {760, 560}, {950, 690}, {1480, 930}} {
		s := newStudio(nil)
		tt := ui.NewTesterWith(s.view, size[0], size[1], ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
		if os.Getenv("LECTUREWAVE_RETINA") == "1" {
			tt.SetScale(2)
		}
		write := func(view string) {
			tt.Frame()
			tt.Advance(240 * time.Millisecond)
			file := filepath.Join(dir, fmt.Sprintf("%s-%d.png", view, size[0]))
			f, err := os.Create(file)
			if err != nil {
				t.Fatal(err)
			}
			if err = png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
			if err = f.Close(); err != nil {
				t.Fatal(err)
			}
		}
		write("empty")
		s.source = mygo.ThemeDark
		write("empty-night")
		s.source = mygo.ThemeLight
		s.openSettings()
		write("settings")
		s.settings = nil
		s.openSample()
		write("reader")
		s.reader.query = "频率"
		s.reader.find()
		write("find")
		if b, ok := tt.Find("按时间定位"); ok {
			tt.Move(b.X+b.W*.83, b.Y+14)
			write("scrub")
			tt.Move(6, 6)
		}
		s.openExport([]Job{s.reader.job}, false)
		write("export")
		s.export = nil
		s.reader = nil
		s.connection.Ready = true
		s.draft.course = "信号与系统"
		s.draft.terms = strings.Fields("傅里叶级数 卷积 频域 冲激响应 拉普拉斯变换 频谱")
		jobs := exampleJobs()
		jobs[0].Terms = s.draft.terms
		jobs[1].Name = "声音为什么会有颜色？.mp4"
		jobs[1].Course = "声音的物理学"
		jobs[1].Duration = 142
		jobs[1].Terms = []string{"频率", "音色", "基频", "谐波", "频谱"}
		jobs[3].Terms = strings.Fields("复杂网络 传播模型 节点 聚类系数")
		jobs[5].Terms = strings.Fields("特征值 特征向量")
		s.setRecords(jobs)
		write("workspace")
		if err := tt.Click("最近课程"); err != nil {
			t.Fatal(err)
		}
		write("courses")
		tt.Key(0, ui.KeyEscape)
		tt.Move(6, 6)
		s.source = mygo.ThemeDark
		write("night")
		s.source = mygo.ThemeLight
		for i := range 6 {
			name := fmt.Sprintf("第 %02d 讲  傅里叶级数与频谱分析.mp4", i+7)
			s.draft.appendFiles([]LocalFile{{Path: name, Name: name, Size: 126076376}})
		}
		write("queue")
		s.draft.files[0].previous = jobs[4].ID
		s.draft.files[0].problem = "「演示样本 · 讲座回放.mp4」可能已计费。文件大小和首、中、尾片段相同，未比对完整文件。"
		write("duplicate")
		s.reviewSource(s.draft.files[0])
		write("duplicate-confirm")
		s.pendingAction = nil
		s.draft.files[0].previous, s.draft.files[0].problem = "", ""
		s.openTerms()
		s.terms.text = "同步发电机、阻尼、短路电流、次暂态电抗、转子运动方程、正序、负序、零序、暂态稳定、功角、励磁、等面积定则、对称分量法、冲击电流、特征根、实部"
		write("terms")
		s.terms = nil
		s.navigate(libraryPage)
		s.library.selected[s.jobs[1].ID] = true
		raw, cache := exampleEdits()
		s.library.preview = previewOf(jobs[1], viewTranscript(raw, cache, true))
		write("library")
		s.reviewSubmission(Job{Name: "演示样本 · 讲座回放.mp4", State: "uncertain", Duration: 3250})
		write("submission")
		s.pendingAction = nil
		mixedJobs := append([]Job(nil), jobs...)
		mixedJobs[1].Editing = &EditingState{Running: true, Correction: true, Total: 8, Completed: 4}
		mixedJobs[2].SubtitleIssue = "缺少结束时间"
		s.setRecords(mixedJobs)
		s.library.selected[jobs[2].ID], s.library.selected[jobs[6].ID] = true, true
		mixed := s.library.selectedJobs()
		s.openExport(mixed, true)
		write("batch")
		s.export = &exportMenu{open: true, report: &ExportReport{Exported: 2, Renamed: 1, Skipped: []exportSkip{{mixed[1].ID, mixed[1].Name, mixed[1].SubtitleIssue}}}}
		write("batch-result")
		s.export = nil
		s.connection.Model = defaultModel
		s.setRecords(jobs)
		r := newReader(jobs[1])
		var detail TranscriptView
		shown := renderTranscript(raw, cache, true, &detail)
		r.changes = detail.Changes
		r.marks = readingMarks{loaded: true, indices: []int{2, 4}, sources: detail.Sources}
		r.load(shown)
		r.editing = EditingState{Done: true, Correction: true, RerunAvailable: true}
		s.reader = r
		r.listen.file = LocalFile{Path: "演示音频.mp4", Name: r.job.Name}
		write("corrected")
		if stackPanels(float32(size[0]), float32(size[1])) {
			if err := tt.Click("阅读工具"); err != nil {
				t.Fatal(err)
			}
			write("tools")
			tt.Key(0, ui.KeyEscape)
			tt.Move(6, 6)
		}
		prior := r.editing
		paused := Cache{Enabled: true, Previous: &cache, Next: 2, Total: 5}
		var uncorrected TranscriptView
		uncorrected.Shown = renderTranscript(raw, paused, false, &uncorrected)
		uncorrected.Editing = describeEditing(paused, false)
		r.show(uncorrected)
		r.toolsOpen = stackPanels(float32(size[0]), float32(size[1]))
		write("restore")
		r.toolsOpen = false
		detail.Editing, detail.Shown = prior, shown
		r.show(detail)
		s.openReview(r)
		write("review")
		s.review = nil
		s.source = mygo.ThemeDark
		write("reader-night")
		s.source = mygo.ThemeLight
		s.reader = hourExample()
		write("hour")
		if os.Getenv("LECTUREWAVE_ONE_SIZE") == "1" {
			break
		}
	}
}
