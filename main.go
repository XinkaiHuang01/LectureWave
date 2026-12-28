package main

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/egoist/mygo"
)

//go:embed frontend
var frontend embed.FS

var workspaceChanged = mygo.NewEvent[bool]("lecturewave:changed")
var jobRoute = regexp.MustCompile(`^jobs/([0-9a-f-]{36})/(result|editing|retry|cancel|reviewed)$`)
var saveDialog = mygo.Dialog.Save
var openDialog = mygo.Dialog.Open

const lastExportDirKey = "last-export-dir"

type Desktop struct{ app *App }

func (d Desktop) Select(ctx context.Context, folder bool) ([]LocalFile, error) {
	opts := mygo.OpenDialogOptions{Parent: mygo.CallerWindow(ctx), Title: "选择课程音视频", Multiple: !folder, Directory: folder}
	if folder {
		opts.Title = "选择课程文件夹"
	}
	paths, err := mygo.Dialog.Open(opts)
	if err != nil {
		return nil, err
	}
	return pathsToFiles(paths)
}
func (d Desktop) Dropped(paths []string) ([]LocalFile, error) { return pathsToFiles(paths) }
func (d Desktop) Enqueue(path, id, course, terms string) (map[string]string, error) {
	return d.app.addJob(path, id, course, terms)
}
func (d Desktop) ConfirmSource(path, id, course, terms, previous string) (map[string]string, error) {
	for _, match := range strings.Split(previous, ",") {
		if !uuidPattern.MatchString(match) {
			return nil, errors.New("请重新核查文件。")
		}
	}
	return d.app.importJob(path, id, course, terms, previous)
}

func (d Desktop) Request(ctx context.Context, path, method string, body json.RawMessage) (any, error) {
	a := d.app
	if len(body) > 8192 {
		return nil, errors.New("请求参数过长。")
	}
	u, e := url.Parse(path)
	if e != nil || u.IsAbs() || u.Host != "" {
		return nil, errors.New("请求路径无效。")
	}
	switch path := u.Path; path {
	case "settings":
		if method == "POST" {
			var input Settings
			if e = json.Unmarshal(body, &input); e != nil {
				return nil, errors.New("设置格式无效。")
			}
			return a.saveSettings(input)
		}
		s, e := a.settings()
		if e != nil {
			return nil, e
		}
		return publicSettings(s), nil
	case "check":
		s, e := a.settings()
		if e != nil {
			return nil, e
		}
		if s.APIKey == "" {
			return nil, errors.New("请先保存百炼 API Key。")
		}
		if _, e = getPolicy(ctx, s); e != nil {
			return nil, e
		}
		return map[string]string{"message": "百炼 Key 已通过上传权限检查。此次没有上传文件或提交转写。"}, nil
	case "models":
		var input Settings
		if e = json.Unmarshal(body, &input); e != nil {
			return nil, errors.New("模型列表参数无效。")
		}
		old, e := a.settings()
		if e != nil {
			return nil, e
		}
		settings, e := mergeSettings(input, old)
		if e != nil {
			return nil, e
		}
		list, e := listModels(ctx, settings)
		if e != nil {
			return nil, e
		}
		return map[string]any{"models": list}, nil
	case "suggestions":
		var input struct{ Course, FileName string }
		if e = json.Unmarshal(body, &input); e != nil {
			return nil, errors.New("课程建议参数无效。")
		}
		values := map[string]string{}
		if name := cleanName(input.Course, 50); name != "" {
			values["course"] = name
		} else if v := cleanName(filepath.Base(input.FileName), 150); input.FileName != "" && v != "" {
			values["fileName"] = v
		} else {
			return nil, errors.New("请先选择文件或填写课程名称。")
		}
		s, e := a.settings()
		if e != nil {
			return nil, e
		}
		return suggest(ctx, s, values)
	case "jobs":
		records, e := a.jobs()
		if e != nil {
			return nil, e
		}
		for i := range records {
			if records[i].State == "done" {
				records[i].SubtitleIssue = a.storedSubtitleIssue(records[i].ID)
				records[i].Subtitles = records[i].SubtitleIssue == ""
				records[i].MissingText = records[i].SubtitleIssue == missingTranscript
			}
		}
		a.mu.Lock()
		for i := range records {
			records[i].CanQuery = records[i].CloudID != ""
			records[i].CloudID = ""
			records[i].SourcePath = ""
			records[i].SourceDigest = ""
			records[i].AllowSource = ""
			records[i].APIBase = ""
			records[i].Terms = nil
			if records[i].State == "done" {
				cache, _ := get[Cache](a.db, "transcript_edits", records[i].ID)
				editing := a.editingLocked(records[i].ID, cache)
				records[i].Editing = &editing
			}
		}
		a.mu.Unlock()
		return records, nil
	case "jobs/editing":
		if method != "POST" {
			return nil, errors.New("操作不受支持。")
		}
		var input struct {
			IDs []string `json:"ids"`
		}
		if e = json.Unmarshal(body, &input); e != nil || len(input.IDs) == 0 {
			return nil, errors.New("请先选择要纠错的任务。")
		}
		for _, id := range input.IDs {
			if !uuidPattern.MatchString(id) {
				return nil, errors.New("任务参数无效。")
			}
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		settings, e := a.settingsLocked()
		if e != nil {
			return nil, e
		}
		if settings.APIKey == "" {
			return nil, errors.New("请先在连接设置保存百炼 API Key。")
		}
		seen := map[string]bool{}
		started, alreadyDone, alreadyRunning, skipped := 0, 0, 0, 0
		for _, id := range input.IDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			job, err := get[Job](a.db, "jobs", id)
			if err != nil || job.State != "done" {
				skipped++
				continue
			}
			if a.running[id] != nil {
				alreadyRunning++
				continue
			}
			cache, err := get[Cache](a.db, "transcript_edits", id)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
			if cache.Done {
				alreadyDone++
				continue
			}
			t, err := get[Transcript](a.db, "transcripts", id)
			t = reviewableTranscript(t)
			if err != nil || len(t.Segments) == 0 {
				skipped++
				continue
			}
			cache.Enabled = true
			cache.Error = ""
			cache.Total = len(batchesFor(t))
			if err = put(a.db, "transcript_edits", id, cache); err != nil {
				return nil, err
			}
			runCtx, abort := context.WithCancel(a.ctx)
			a.running[id] = abort
			a.wg.Add(1)
			go a.proofreading(runCtx, abort, job, t, settings)
			started++
		}
		if started > 0 {
			a.changed()
		}
		return map[string]any{
			"started":        started,
			"alreadyDone":    alreadyDone,
			"alreadyRunning": alreadyRunning,
			"skipped":        skipped,
		}, nil
	}
	matches := jobRoute.FindStringSubmatch(u.Path)
	if len(matches) == 0 || !uuidPattern.MatchString(matches[1]) {
		return nil, errors.New("请求路径无效。")
	}
	job, e := get[Job](a.db, "jobs", matches[1])
	if e != nil {
		return nil, errors.New("没有找到这项任务。")
	}
	if (matches[2] == "cancel" || matches[2] == "reviewed") && method == "POST" {
		return map[string]string{"id": job.ID}, a.cancelJob(job.ID, matches[2] == "reviewed")
	}
	if matches[2] == "retry" && method == "POST" {
		return map[string]string{"id": job.ID}, a.retryJob(job.ID)
	}
	if job.State != "done" {
		return nil, errors.New("文稿尚未生成。")
	}
	t, e := get[Transcript](a.db, "transcripts", job.ID)
	if e != nil {
		return nil, errors.New("找不到文稿。")
	}
	if matches[2] == "result" && u.Query().Get("view") != "1" {
		return t, nil
	}
	t = reviewableTranscript(t)
	a.mu.Lock()
	defer a.mu.Unlock()
	cache, e := get[Cache](a.db, "transcript_edits", job.ID)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return nil, e
	}
	if matches[2] == "editing" && method == "POST" {
		var input struct {
			Correction *bool
			Rerun      bool
			Cancel     bool
			Restore    bool
		}
		if e = json.Unmarshal(body, &input); e != nil {
			return nil, errors.New("纠错参数无效。")
		}
		cancel := a.running[job.ID]
		running := cancel != nil
		if input.Restore {
			if !a.editingLocked(job.ID, cache).RestoreAvailable {
				return nil, errors.New("当前没有可恢复的上次纠错稿。")
			}
			cache = *cache.Previous
			cache.Enabled = true
			cache.Error = ""
			if e = put(a.db, "transcript_edits", job.ID, cache); e != nil {
				return nil, e
			}
			a.changed()
			return a.editingLocked(job.ID, cache), nil
		}
		if input.Cancel {
			if running {
				if cache.Previous != nil {
					cache = *cache.Previous
				} else {
					cache.Enabled = false
					cache.Error = ""
				}
				if e = put(a.db, "transcript_edits", job.ID, cache); e != nil {
					return nil, e
				}
				cancel()
				a.changed()
			}
			return a.editingLocked(job.ID, cache), nil
		}
		rerun := input.Rerun && (cache.Done || cache.Previous != nil) && !running
		starting := rerun || (input.Correction != nil && *input.Correction && !cache.Done && !running)
		var settings Settings
		if starting {
			settings, e = a.settingsLocked()
			if e != nil {
				return nil, e
			}
			if settings.APIKey == "" {
				return nil, errors.New("请先在连接设置保存百炼 API Key。")
			}
			if len(t.Segments) == 0 {
				return nil, errors.New("这份文稿没有可纠错的转写片段。")
			}
		}
		if input.Correction != nil && !(running && cache.Previous != nil) {
			cache.Enabled = *input.Correction
		}
		if rerun {
			previous := cache.Previous
			if cache.Done {
				saved := cache
				previous = &saved
			}
			cache = Cache{Previous: previous}
		}
		if starting {
			cache.Enabled = true
			cache.Error = ""
			cache.Total = len(batchesFor(t))
		}
		if e = put(a.db, "transcript_edits", job.ID, cache); e != nil {
			return nil, e
		}
		if starting {
			ctx, abort := context.WithCancel(a.ctx)
			a.running[job.ID] = abort
			a.wg.Add(1)
			go a.proofreading(ctx, abort, job, t, settings)
		}
		a.changed()
	}
	editing := a.editingLocked(job.ID, cache)
	if matches[2] == "editing" {
		return editing, nil
	}
	if matches[2] == "result" {
		shown := viewTranscript(t, cache, editing.Correction)
		if len(shown.Segments) > 0 {
			shown.Text = ""
		}
		return map[string]any{"segments": shown.Segments, "text": shown.Text, "originals": shown.Originals, "editing": editing}, nil
	}
	return nil, errors.New("操作不受支持。")
}

type EditingState struct {
	Correction       bool   `json:"correction"`
	Running          bool   `json:"running"`
	Rerunning        bool   `json:"rerunning"`
	Done             bool   `json:"done"`
	Completed        int    `json:"completedBatches"`
	Total            int    `json:"totalBatches"`
	RerunAvailable   bool   `json:"rerunAvailable"`
	RestoreAvailable bool   `json:"restoreAvailable"`
	Error            string `json:"error"`
}

func (a *App) editingLocked(id string, c Cache) EditingState {
	running := a.running[id] != nil
	rerunning := running && c.Previous != nil && !c.Done
	restore := !running && !c.Done && c.Previous != nil && c.Previous.Done
	message := c.Error
	if restore {
		message = "重新纠错已中断。恢复上次纠错稿不计费，将放弃本次未完成的进度。"
	} else if message == "" && c.Enabled && !c.Done && !running {
		message = "上次纠错已中断。可从未完成的批次继续。"
	}
	return EditingState{
		Correction:       c.Enabled && (c.Done || (running && !rerunning)),
		Running:          running,
		Rerunning:        rerunning,
		Done:             c.Done,
		Completed:        c.Next,
		Total:            c.Total,
		RerunAvailable:   c.Done && !running,
		RestoreAvailable: restore,
		Error:            message,
	}
}
func isExistingDir(dir string) bool {
	if dir == "" {
		return false
	}
	st, err := os.Stat(dir)
	return err == nil && st.IsDir()
}

func (a *App) exportDefaultDir() string {
	if dir, err := get[string](a.db, "app_meta", lastExportDirKey); err == nil && isExistingDir(dir) {
		return dir
	}
	if dir, err := mygo.App.Path(mygo.PathDownloads); err == nil && isExistingDir(dir) {
		return dir
	}
	return ""
}

func (a *App) exportDefaultPath(name string) string {
	if dir := a.exportDefaultDir(); dir != "" {
		return filepath.Join(dir, name)
	}
	return name
}

func (a *App) saveExportDir(dir string) error {
	dir = filepath.Clean(dir)
	if dir == "" || dir == "." {
		return nil
	}
	return put(a.db, "app_meta", lastExportDirKey, dir)
}

// Both reading formats use the same snapshot as the reader. Preserve the
// original line breaks in raw TXT, especially for untimed plain text.
func (a *App) exportView(id, format string, t Transcript) (Transcript, bool, error) {
	if format == "srt" {
		return t, false, nil
	}
	a.mu.Lock()
	cache, err := get[Cache](a.db, "transcript_edits", id)
	editing := a.editingLocked(id, cache)
	a.mu.Unlock()
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return t, false, err
	}
	if editing.Running && (editing.Correction || editing.Rerunning) {
		return t, true, nil
	}
	if format == "txt" && !editing.Correction {
		return t, false, nil
	}
	return viewTranscript(reviewableTranscript(t), cache, editing.Correction), false, nil
}

func (d Desktop) Export(ctx context.Context, id, format string) (bool, error) {
	if !uuidPattern.MatchString(id) || (format != "md" && format != "txt" && format != "srt") {
		return false, errors.New("导出参数无效。")
	}
	a := d.app
	job, e := get[Job](a.db, "jobs", id)
	if e != nil || job.State != "done" {
		return false, errors.New("文稿尚未生成。")
	}
	t, e := get[Transcript](a.db, "transcripts", id)
	if e != nil {
		return false, e
	}
	t, busy, e := a.exportView(id, format, t)
	if e != nil {
		return false, e
	}
	if busy {
		return false, errors.New("纠错进行中，完成后可导出 Markdown 或 TXT。")
	}
	if format == "srt" {
		if issue := t.subtitleIssue(); issue != "" {
			return false, fmt.Errorf("所选文稿没有可导出的 SRT 字幕。%s。", issue)
		}
	}
	name := strings.TrimSuffix(job.Name, filepath.Ext(job.Name)) + "." + format
	path, e := saveDialog(mygo.SaveDialogOptions{
		Parent:            mygo.CallerWindow(ctx),
		Title:             "保存课程文稿",
		DefaultPath:       a.exportDefaultPath(name),
		CreateDirectories: true,
	})
	if e != nil || path == "" {
		return false, e
	}
	if e = os.WriteFile(path, []byte(document(job, t, format)), 0600); e != nil {
		return false, e
	}
	_ = a.saveExportDir(filepath.Dir(path))
	return true, nil
}

type exportSkip struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

func (d Desktop) ExportBatch(ctx context.Context, ids []string, format string) (map[string]any, error) {
	if len(ids) == 0 || (format != "md" && format != "txt" && format != "srt") {
		return nil, errors.New("导出参数无效。")
	}
	for _, id := range ids {
		if !uuidPattern.MatchString(id) {
			return nil, errors.New("导出参数无效。")
		}
	}
	a := d.app
	type exportItem struct {
		job     Job
		content string
	}
	seen := map[string]bool{}
	items := []exportItem{}
	skipped := []exportSkip{}
	skippedRunning, skippedNoSubtitles := 0, 0
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		job, e := get[Job](a.db, "jobs", id)
		if errors.Is(e, sql.ErrNoRows) {
			skipped = append(skipped, exportSkip{id, "任务 " + id, "任务记录不存在"})
			continue
		}
		if e != nil {
			return nil, e
		}
		if job.State != "done" {
			skipped = append(skipped, exportSkip{id, job.Name, "转写尚未完成"})
			continue
		}
		t, e := get[Transcript](a.db, "transcripts", id)
		if errors.Is(e, sql.ErrNoRows) {
			if format == "srt" {
				skippedNoSubtitles++
			}
			skipped = append(skipped, exportSkip{id, job.Name, missingTranscript})
			continue
		}
		if e != nil {
			return nil, e
		}
		if format == "srt" {
			if issue := t.subtitleIssue(); issue != "" {
				skippedNoSubtitles++
				skipped = append(skipped, exportSkip{id, job.Name, issue})
				continue
			}
		}
		t, busy, e := a.exportView(id, format, t)
		if e != nil {
			return nil, e
		}
		if busy {
			skippedRunning++
			skipped = append(skipped, exportSkip{id, job.Name, "纠错进行中，完成后可导出 Markdown 或 TXT"})
			continue
		}
		items = append(items, exportItem{job: job, content: document(job, t, format)})
	}
	if len(items) == 0 {
		if skippedRunning > 0 {
			return nil, errors.New("所选文稿正在纠错中，完成后可导出 Markdown 或 TXT。")
		}
		if skippedNoSubtitles > 0 {
			return nil, errors.New("所选文稿没有可导出的 SRT 字幕。")
		}
		return nil, errors.New("所选任务中没有可导出的文稿。")
	}
	paths, e := openDialog(mygo.OpenDialogOptions{
		Parent:            mygo.CallerWindow(ctx),
		Title:             "选择批量导出文件夹",
		ButtonLabel:       "导出到这里",
		DefaultPath:       a.exportDefaultDir(),
		Directory:         true,
		CreateDirectories: true,
	})
	if e != nil || len(paths) == 0 || paths[0] == "" {
		return map[string]any{"exported": 0, "canceled": true}, e
	}
	dir := paths[0]
	renamed := 0
	for i, item := range items {
		alternate, err := writeBatchFile(dir, item.job, format, item.content)
		if err != nil {
			return nil, fmt.Errorf("已导出 %d/%d 篇，写入「%s」失败。请检查目标文件夹。%w", i, len(items), item.job.Name, err)
		}
		if alternate {
			renamed++
		}
	}
	_ = a.saveExportDir(dir)
	return map[string]any{
		"exported":           len(items),
		"renamed":            renamed,
		"dir":                dir,
		"skipped":            skipped,
		"skippedRunning":     skippedRunning,
		"skippedNoSubtitles": skippedNoSubtitles,
	}, nil
}

// Batch export has no per-file replace prompt. Claim each name atomically
// so an existing note, symlink or concurrent export cannot be overwritten.
func writeBatchFile(dir string, job Job, format, content string) (bool, error) {
	name := filepath.Base(job.Name)
	base := strings.TrimSuffix(name, filepath.Ext(name))
	short := job.ID[:min(8, len(job.ID))]
	for n := 0; ; n++ {
		stem := base
		if n > 0 {
			stem += " · " + short
		}
		if n > 1 {
			stem += fmt.Sprintf(" (%d)", n)
		}
		path := filepath.Join(dir, stem+"."+format)
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		_, err = file.WriteString(content)
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(path)
		}
		return n > 0, err
	}
}

func legacyPath() string {
	if path, ok := os.LookupEnv("LECTURE_WAVE_DESKTOP_LEGACY"); ok {
		return path
	}
	executable, _ := os.Executable()
	bundle := filepath.Clean(filepath.Join(filepath.Dir(executable), "..", ".."))
	if strings.HasSuffix(bundle, ".app") {
		return filepath.Join(filepath.Dir(bundle), "课声", ".data", "workspace.sqlite")
	}
	return ""
}

// Keep the same database and lock for installations created before the rename.
func workspaceRoot(base string) (string, error) {
	for _, name := range []string{"LectureWave", "课声"} {
		path := filepath.Join(base, name)
		if _, err := os.Stat(filepath.Join(path, "workspace.sqlite")); err == nil {
			return path, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return filepath.Join(base, "LectureWave"), nil
}

func main() {
	if !platformReady() {
		return
	}
	root := os.Getenv("LECTURE_WAVE_DESKTOP_DATA")
	if root == "" {
		base, e := os.UserConfigDir()
		if e != nil {
			log.Fatal(e)
		}
		root, e = workspaceRoot(base)
		if e != nil {
			log.Fatal(e)
		}
	}
	mygo.App.SetPath(mygo.PathUserData, root)
	if e := os.MkdirAll(root, 0700); e != nil {
		log.Fatal(e)
	}
	lock, e := os.OpenFile(filepath.Join(root, "app.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		log.Fatal(e)
	}
	defer lock.Close()
	if e = lockWorkspace(lock); e != nil {
		log.Fatal("LectureWave 已经在运行。")
	}
	db, e := openStore(root)
	if e != nil {
		log.Fatal(e)
	}
	defer db.Close()
	if e = migrate(db, legacyPath()); e != nil {
		log.Printf("网页历史迁移未完成：%v", e)
	}
	raw, e := readKey()
	if e != nil {
		log.Print("读取百炼凭据失败")
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{db: db, root: root, key: string(raw), ctx: ctx, cancel: cancel, running: map[string]context.CancelFunc{}, wake: make(chan struct{}, 1)}
	web, err := fs.Sub(frontend, "frontend")
	if err != nil {
		log.Fatal(err)
	}
	mygo.SetFrontend(web)
	mygo.Bind(Desktop{a})
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{URL: "/", Title: "LectureWave", Width: 1140, Height: 820, MinWidth: 730, MinHeight: 550})
		a.refresh = func() { _ = workspaceChanged.Emit(win, true) }
		if e := a.workers(); e != nil {
			log.Print(fmt.Errorf("启动队列：%w", e))
		}
	})
	mygo.App.OnWillQuit(func(_ *mygo.QuitEvent) { a.cancel() })
	if e = mygo.App.Run(); e != nil {
		log.Print(e)
	}
	a.cancel()
	a.wg.Wait()
}
