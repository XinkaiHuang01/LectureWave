package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/media"
)

var saveDialog = mygo.Dialog.Save
var openDialog = mygo.Dialog.Open

const lastExportDirKey = "last-export-dir"

type Desktop struct {
	app    *App
	parent *mygo.Window
}

func mediaFilters() []mygo.FileFilter {
	extensions := make([]string, len(media.Extensions))
	for i, ext := range media.Extensions {
		extensions[i] = strings.TrimPrefix(ext, ".")
	}
	return []mygo.FileFilter{{Name: "音视频文件", Extensions: extensions}}
}

func (d Desktop) Select(folder bool) ([]media.LocalFile, error) {
	opts := mygo.OpenDialogOptions{Parent: d.parent, Title: "选择课程音视频", Multiple: !folder, Directory: folder}
	if folder {
		opts.Title = "选择课程文件夹"
	} else {
		opts.Filters = mediaFilters()
	}
	paths, err := openDialog(opts)
	if err != nil {
		return nil, err
	}
	return media.Files(paths)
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
func (a *App) exportView(id, format string, t lecture.Transcript) (lecture.Transcript, bool, error) {
	if format == "srt" {
		return t, false, nil
	}
	a.mu.Lock()
	cache, err := get[lecture.Cache](a.db, "transcript_edits", id)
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
	return lecture.ViewTranscript(lecture.ForReview(t), cache, editing.Correction), false, nil
}

func (d Desktop) Export(ctx context.Context, id, format string) (bool, error) {
	if !lecture.ValidID(id) || (format != "md" && format != "txt" && format != "srt") {
		return false, errors.New("导出参数无效。")
	}
	a := d.app
	job, e := get[lecture.Job](a.db, "jobs", id)
	if e != nil || job.State != "done" {
		return false, errors.New("文稿尚未生成。")
	}
	t, e := get[lecture.Transcript](a.db, "transcripts", id)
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
		if issue := t.SubtitleIssue(); issue != "" {
			return false, fmt.Errorf("所选文稿没有可导出的 SRT 字幕。%s。", issue)
		}
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	name := strings.TrimSuffix(filepath.Base(job.Name), filepath.Ext(job.Name)) + "." + format
	path, e := saveDialog(mygo.SaveDialogOptions{
		Parent:            d.parent,
		Title:             "保存课程文稿",
		DefaultPath:       a.exportDefaultPath(name),
		CreateDirectories: true,
	})
	if e != nil || path == "" {
		return false, e
	}
	if e = ctx.Err(); e != nil {
		return false, e
	}
	if e = os.WriteFile(path, []byte(lecture.Export(job, t, format)), 0600); e != nil {
		return false, e
	}
	_ = a.saveExportDir(filepath.Dir(path))
	return true, nil
}

type exportSkip struct{ ID, Name, Reason string }

type ExportReport struct {
	Exported, Renamed, SkippedRunning, SkippedNoSubtitles int
	Skipped                                               []exportSkip
	Canceled                                              bool
}

func (d Desktop) ExportBatch(ctx context.Context, ids []string, format string) (ExportReport, error) {
	var result ExportReport
	if len(ids) == 0 || (format != "md" && format != "txt" && format != "srt") {
		return result, errors.New("导出参数无效。")
	}
	for _, id := range ids {
		if !lecture.ValidID(id) {
			return result, errors.New("导出参数无效。")
		}
	}
	a := d.app
	type exportItem struct {
		job     lecture.Job
		content string
	}
	seen := map[string]bool{}
	items := []exportItem{}

	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		job, e := get[lecture.Job](a.db, "jobs", id)
		if errors.Is(e, sql.ErrNoRows) {
			result.Skipped = append(result.Skipped, exportSkip{id, "任务 " + id, "任务记录不存在"})
			continue
		}
		if e != nil {
			return result, e
		}
		if job.State != "done" {
			result.Skipped = append(result.Skipped, exportSkip{id, job.Name, "转写尚未完成"})
			continue
		}
		t, e := get[lecture.Transcript](a.db, "transcripts", id)
		if errors.Is(e, sql.ErrNoRows) {
			if format == "srt" {
				result.SkippedNoSubtitles++
			}
			result.Skipped = append(result.Skipped, exportSkip{id, job.Name, lecture.MissingTranscript})
			continue
		}
		if e != nil {
			return result, e
		}
		if format == "srt" {
			if issue := t.SubtitleIssue(); issue != "" {
				result.SkippedNoSubtitles++
				result.Skipped = append(result.Skipped, exportSkip{id, job.Name, issue})
				continue
			}
		}
		t, busy, e := a.exportView(id, format, t)
		if e != nil {
			return result, e
		}
		if busy {
			result.SkippedRunning++
			result.Skipped = append(result.Skipped, exportSkip{id, job.Name, "纠错进行中，完成后可导出 Markdown 或 TXT"})
			continue
		}
		items = append(items, exportItem{job: job, content: lecture.Export(job, t, format)})
	}
	if len(items) == 0 {
		if result.SkippedRunning > 0 {
			return result, errors.New("所选文稿正在纠错中，完成后可导出 Markdown 或 TXT。")
		}
		if result.SkippedNoSubtitles > 0 {
			return result, errors.New("所选文稿没有可导出的 SRT 字幕。")
		}
		return result, errors.New("所选任务中没有可导出的文稿。")
	}
	paths, e := openDialog(mygo.OpenDialogOptions{
		Parent:            d.parent,
		Title:             "选择导出文件夹",
		ButtonLabel:       "导出到这里",
		DefaultPath:       a.exportDefaultDir(),
		Directory:         true,
		CreateDirectories: true,
	})
	if e != nil || len(paths) == 0 || paths[0] == "" {
		result.Canceled = e == nil
		return result, e
	}
	dir := paths[0]
	for i, item := range items {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		alternate, err := writeBatchFile(dir, item.job, format, item.content)
		if err != nil {
			return result, fmt.Errorf("已导出 %d/%d 篇，写入「%s」失败。请检查目标文件夹。%w", i, len(items), item.job.Name, err)
		}
		result.Exported++
		if alternate {
			result.Renamed++
		}
	}
	_ = a.saveExportDir(dir)
	return result, nil
}

// Batch export has no per-file replace prompt. Claim each name atomically
// so an existing note, symlink or concurrent export cannot be overwritten.
func writeBatchFile(dir string, job lecture.Job, format, content string) (bool, error) {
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
