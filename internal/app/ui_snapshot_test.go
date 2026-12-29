package app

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

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/media"
	"local/lecturewave/internal/provider"
)

func TestStudioArtwork(t *testing.T) {
	for name, load := range map[string]func() *ui.Bitmap{"day": dayPrint, "night": nightPrint} {
		art := load()
		if art == nil {
			t.Fatalf("missing %s illustration", name)
		}
		if w, h := art.Size(); w <= 0 || h <= 0 || load() != art {
			t.Fatalf("invalid or uncached %s illustration (%d × %d)", name, w, h)
		}
	}
}

func exampleJobs() []lecture.Job {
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
	var jobs []lecture.Job
	for i, name := range names {
		j := lecture.Job{ID: fmt.Sprintf("%08d-1234-1234-1234-123456789abc", i), Name: name, Course: courses[i], State: states[i], Size: int64((i + 3) * 75690311), Duration: float64(2963 + i*79), Subtitles: i != 2}
		if j.State == "done" {
			j.Editing = &lecture.EditingState{Done: i == 1, Correction: i == 1}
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

// Synthetic timed segments exercise search, navigation, edits and export.
// Only tests and documentation renders use these fixtures.
func readerFixtureTranscript() lecture.Transcript {
	lines := []string{
		"先把记录仪接到传感器上。屏幕上方是输入信号，下方是记录仪保存的测量值。",
		"保持输入不变，每隔一毫秒测量一次。图中相邻两个采样点的间隔就是采样周期。",
		"采样频率等于采样周期的倒数。每毫秒取一个点，一秒就能得到一千个点。",
		"把所有测量值标在同一张图上。横轴表示时间，纵轴表示传感器输出的电压。",
		"降低采样频率，观察两次测量之间遗漏了哪些变化。只看这几个点，可能会把快速变化看成缓慢变化。",
		"再看频谱。移动光标，读出峰值对应的频率，和信号发生器上的设置进行比较。",
		"现在把输入换成两组不同的信号。即使两条曲线形状不同，也可能经过同一组采样点。",
		"要避免混叠，需要限制输入信号的带宽，再根据带宽选择合适的采样频率。",
		"课后请保留原始测量值，分别画出两组采样结果，标注每一组的采样周期和单位。",
	}
	offsets := []int64{0, 17, 31, 52, 66, 81, 101, 114, 126, 142}
	tr := lecture.Transcript{Text: strings.Join(lines, "\n")}
	for i, text := range lines {
		start, end := offsets[i]*1000, offsets[i+1]*1000-500
		tr.Segments = append(tr.Segments, lecture.Segment{Start: &start, End: &end, Text: text})
	}
	return tr
}

func readerFixture() *reader {
	job := exampleJobs()[1]
	job.Name = "演示数据 · 采样与混叠.m4a"
	job.Duration = 142
	job.Terms = []string{"频率", "采样周期", "混叠", "带宽", "频谱"}
	r := newReader(job)
	r.load(readerFixtureTranscript())
	return r
}

func exampleEdits() (lecture.Transcript, lecture.Cache) {
	raw := readerFixtureTranscript()
	raw.Segments[1].Text = "嗯。"
	cache := lecture.Cache{Done: true, Enabled: true, Next: 1, Total: 1, Replacements: map[int]string{}}
	for _, edit := range []struct {
		row      int
		from, to string
	}{{2, "频率", "评率"}, {4, "采样", "彩样"}, {5, "频谱", "平谱"}} {
		cache.Replacements[edit.row] = raw.Segments[edit.row].Text
		raw.Segments[edit.row].Text = strings.Replace(raw.Segments[edit.row].Text, edit.from, edit.to, 1)
	}
	return raw, cache
}

// Shift the first timestamp to just before the hour boundary.
func hourExample() *reader {
	r := newReader(lecture.Job{Name: "跨小时定位", Course: "演示数据", State: "done", Subtitles: true, Duration: 3682})
	t := readerFixtureTranscript()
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
		s.navigate(libraryPage)
		write("empty-library")
		s.navigate(deskPage)
		s.source = mygo.ThemeDark
		write("empty-night")
		s.source = mygo.ThemeLight
		s.openSettings()
		write("settings")
		s.settings = nil
		s.reader = readerFixture()
		write("reader")
		s.reader.query = "频率"
		s.reader.find()
		write("find")
		if b, ok := tt.Find("按时间定位"); ok {
			tt.Move(b.X+b.W*.83, b.Y+14)
			write("scrub")
			tt.Move(6, 6)
		}
		s.openExport([]lecture.Job{s.reader.job}, false)
		write("export")
		s.export = nil
		s.reader = nil
		s.connection.ASR.Ready = true
		s.draft.course = "信号与系统"
		s.draft.terms = strings.Fields("傅里叶级数 卷积 频域 冲激响应 拉普拉斯变换 频谱")
		jobs := exampleJobs()
		jobs[0].Terms = s.draft.terms
		jobs[1] = readerFixture().job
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
			s.draft.appendFiles([]media.LocalFile{{Path: name, Name: name, Size: 126076376}})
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
		s.library.preview = previewOf(jobs[1], lecture.ViewTranscript(raw, cache, true))
		write("library")
		s.reviewSubmission(lecture.Job{Name: "演示样本 · 讲座回放.mp4", State: "uncertain", Duration: 3250})
		write("submission")
		s.pendingAction = nil
		mixedJobs := append([]lecture.Job(nil), jobs...)
		mixedJobs[1].Editing = &lecture.EditingState{Running: true, Correction: true, Total: 8, Completed: 4}
		mixedJobs[2].SubtitleIssue = "缺少结束时间"
		s.setRecords(mixedJobs)
		s.library.selected[jobs[2].ID], s.library.selected[jobs[6].ID] = true, true
		mixed := s.library.selectedJobs()
		s.openExport(mixed, true)
		write("batch")
		s.export = &exportMenu{open: true, report: &ExportReport{Exported: 2, Renamed: 1, Skipped: []exportSkip{{mixed[1].ID, mixed[1].Name, mixed[1].SubtitleIssue}}}}
		write("batch-result")
		s.export = nil
		s.connection.LLM.Model = provider.BailianLanguageModel
		s.setRecords(jobs)
		r := newReader(jobs[1])
		var detail lecture.TranscriptView
		shown := lecture.RenderTranscript(raw, cache, true, &detail)
		r.changes = detail.Changes
		r.marks = readingMarks{loaded: true, indices: []int{2, 4}, sources: detail.Sources}
		r.load(shown)
		r.editing = lecture.EditingState{Done: true, Correction: true, RerunAvailable: true}
		s.reader = r
		r.listen.file = media.LocalFile{Path: "演示音频.mp4", Name: r.job.Name}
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
		paused := lecture.Cache{Enabled: true, Previous: &cache, Next: 2, Total: 5}
		var uncorrected lecture.TranscriptView
		uncorrected.Shown = lecture.RenderTranscript(raw, paused, false, &uncorrected)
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

// Render each connection pane independently with the production Go view.
// These examples use only provider presets, never the local credential store.
func TestConnectionSnapshots(t *testing.T) {
	dir := os.Getenv("LECTUREWAVE_CONNECTION_SNAPSHOTS")
	if dir == "" {
		t.Skip("set LECTUREWAVE_CONNECTION_SNAPSHOTS to capture provider settings")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, size := range [][2]int{{1440, 900}, {834, 1194}, {390, 844}, {320, 520}, {519, 640}, {520, 640}, {759, 560}, {760, 560}, {950, 690}} {
		w, h := size[0], size[1]
		s := newStudio(nil)
		s.source = mygo.ThemeLight
		tt := ui.NewTesterWith(s.view, w, h, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
		write := func(name string) {
			tt.Frame()
			tt.Advance(250 * time.Millisecond)
			path := filepath.Join(dir, fmt.Sprintf("%s-%d.png", name, w))
			file, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if err = png.Encode(file, tt.Image()); err != nil {
				t.Fatal(err)
			}
			if err = file.Close(); err != nil {
				t.Fatal(err)
			}
		}
		click := func(name string) {
			if err := tt.Click(name); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
		}
		if w == 320 || w == 390 || w == 834 || w == 1440 {
			write("welcome")
			click("外观")
			write("appearance")
			tt.Key(0, ui.KeyEscape)
			tt.Move(6, 6)
			tt.Frame()
		}
		s.openSettings()
		write("asr")
		if w == 320 || w == 390 || w == 834 || w == 1440 {
			click("选择服务商")
			write("providers")
			tt.Key(0, ui.KeyEscape)
			tt.Move(6, 6)
			tt.Frame()
			s.settings.form().selectProvider(s.connection, provider.Speech, provider.Tencent)
			s.settings.edited()
			write("tencent")
			s.settings.form().selectProvider(s.connection, provider.Speech, provider.IFlytek)
			s.settings.edited()
			write("iflytek")
			s.settings.form().selectProvider(s.connection, provider.Speech, provider.Groq)
			s.settings.edited()
			write("groq")
			s.source = mygo.ThemeDark
			write("asr-night")
			s.settings.form().selectProvider(s.connection, provider.Speech, provider.Compatible)
			s.settings.form().Whisper = true
			s.settings.edited()
			write("custom")
			if w == 320 {
				tt.Scroll(160, 280, 0, 850)
				write("custom-scroll")
			}
			s.source = mygo.ThemeLight
		}
		s.settings = nil
		s.openSettings()
		s.settings.form().selectProvider(s.connection, provider.Speech, provider.VolcEngine)
		s.settings.edited()
		write("standard")
		s.source = mygo.ThemeDark
		s.settings.form().Model = provider.VolcStandard1
		write("standard-night")
		if h < 900 {
			tt.Scroll(float32(w)/2, float32(h)/2, 0, 1000)
			write("standard-scroll")
		}
		s.source = mygo.ThemeLight
		s.settings = nil
		s.openModelSettings()
		s.settings.form().selectProvider(s.connection, provider.Language, provider.DeepSeek)
		s.settings.edited()
		write("llm")
		// Render the same field after a synthetic list response, without keys.
		s.settings.form().models = provider.Find(provider.Language, provider.DeepSeek).Models
		s.settings.form().modelStatus = "已获取 2 个"
		write("llm-fetched")
		s.source = mygo.ThemeDark
		s.settings.form().selectProvider(s.connection, provider.Language, provider.Bailian)
		write("llm-night")
		if w == 320 {
			tt.Scroll(160, 280, 0, 850)
			write("llm-scroll")
		}
		s.settings = nil
		s.source = mygo.ThemeLight
		s.connection.ASR = connectionView{Endpoint: provider.Find(provider.Speech, provider.Groq).Defaults(), Ready: true}
		s.connection.LLM = connectionView{Endpoint: provider.Find(provider.Language, provider.DeepSeek).Defaults(), Ready: true}
		s.connection.AutoFill = true
		write("studio")
		if w == 320 || w == 390 || w == 834 || w == 1440 {
			s.source = mygo.ThemeDark
			write("studio-night")
			s.source = mygo.ThemeLight
			jobs := exampleJobs()[:3]
			jobs[0].State, jobs[0].Provider, jobs[0].Part, jobs[0].Parts = "transcribing", provider.Groq, 3, 4
			jobs[1].Provider, jobs[1].Editing = provider.SiliconFlow, nil
			jobs[2].State, jobs[2].Provider, jobs[2].Part, jobs[2].Parts, jobs[2].CompletedParts = "uncertain", provider.OpenAI, 2, 4, 1
			jobs[2].ASRModel, jobs[2].SubmittedAt = "gpt-transcribe", time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC).UnixMilli()
			jobs[2].Message = "第 2/4 段未收到完整结果，可能已计费，未再次提交。"
			jobs[2].Editing = nil
			s.setRecords(jobs)
			s.current = libraryPage
			write("queue")
			if w == 320 {
				tt.Scroll(152, 398, 0, 650)
				write("queue-scroll")
			}
			s.resumeParts(jobs[2])
			write("resume")
		}
	}
}
