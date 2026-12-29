package media

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/platform"
)

// Extract writes a mono MP3. Direct uploads need independent frames for
// splitting and retrying, so they do not use the MP3 bit reservoir.
func Extract(ctx context.Context, root string, job lecture.Job, direct bool) (string, float64, error) {
	if _, e := InspectPath(job.SourcePath, ""); e != nil {
		return "", 0, e
	}
	dir := filepath.Join(root, "media", job.ID)
	if e := os.MkdirAll(dir, 0700); e != nil {
		return "", 0, e
	}
	target := filepath.Join(dir, "audio.mp3")
	opts := []string{"-v", "error", "-protocol_whitelist", "file,pipe", "-format_whitelist", Demuxers}
	probe, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	args := append(append([]string{}, opts...), "-select_streams", "a:0", "-show_entries", "format=duration:stream=codec_type", "-of", "json", "-i", job.SourcePath)
	raw, e := platform.MediaCommand(probe, platform.MediaPath("ffprobe"), args...).Output()
	if e != nil {
		return "", 0, errors.New("无法确认媒体时长，请检查文件是否可以正常播放。")
	}
	var data struct {
		Streams []json.RawMessage
		Format  struct{ Duration string }
	}
	if json.Unmarshal(raw, &data) != nil || len(data.Streams) == 0 {
		return "", 0, errors.New("该视频没有可转写的音轨。")
	}
	duration, e := strconv.ParseFloat(data.Format.Duration, 64)
	if e != nil || duration <= 0 || duration > 12*3600 {
		return "", 0, errors.New("音频时长无效或超过 12 小时。")
	}
	// Classroom recorders can repeat or skip audio timestamps. Align the
	// extracted track to the video's time base so subtitle cues stay in sync.
	extract, cancelExtract := context.WithTimeout(ctx, time.Hour)
	defer cancelExtract()
	args = append(append([]string{}, opts...), "-nostdin", "-y", "-i", job.SourcePath, "-map", "0:a:0", "-vn", "-af", "aresample=async=1:first_pts=0", "-ac", "1", "-ar", "16000", "-map_metadata", "-1", "-c:a", "libmp3lame", "-b:a", "48k")
	if direct {
		args = append(args, "-reservoir", "0", "-write_xing", "0", "-id3v2_version", "0")
	}
	args = append(args, target)
	if e = platform.MediaCommand(extract, platform.MediaPath("ffmpeg"), args...).Run(); e != nil {
		return "", 0, errors.New("音轨提取失败，请检查媒体文件。")
	}
	return target, duration, nil
}
