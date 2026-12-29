package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"time"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/platform"
)

// Extract writes raw, constant-rate MP3 without a bit reservoir for direct
// uploads. At 16 kHz, each MPEG-2 Layer III frame covers 576 samples (36 ms)
// and occupies exactly 216 bytes at 48 kbit/s. Split only at independent
// frames, without re-encoding, overlap, or rounding the timestamp offset.
const (
	FrameBytes    = 216
	FrameMS       = 36
	FramesPerPart = 25000 // 15 min, 5.4 MB. Also bounds memory for base64 APIs.
)

type Part struct {
	start, end int64 // frame indices, half-open
}

func SplitTrack(size int64) ([]Part, error) {
	if size <= 0 || size%FrameBytes != 0 || size > (12*3600+1)*6000 {
		return nil, errors.New("提取的音轨不符合分段要求，请检查音频和 FFmpeg。")
	}
	frames := size / FrameBytes
	count := (frames + FramesPerPart - 1) / FramesPerPart
	parts := make([]Part, count)
	// Distribute the tail so we never send a very short last request.
	for i := range count {
		parts[i] = Part{i * frames / count, (i + 1) * frames / count}
	}
	return parts, nil
}

func (p Part) Read(f io.ReaderAt) ([]byte, error) {
	audio := make([]byte, (p.end-p.start)*FrameBytes)
	if _, err := f.ReadAt(audio, p.start*FrameBytes); err != nil {
		return nil, errors.New("无法读取音轨分段。")
	}
	for i := 0; i < len(audio); i += FrameBytes {
		if audio[i] != 0xff || audio[i+1] != 0xf3 || audio[i+2] != 0x68 || audio[i+4] != 0 {
			return nil, errors.New("音轨没有按独立 MP3 帧编码，请检查 FFmpeg。")
		}
	}
	return audio, nil
}

type Progress struct {
	Size    int64
	Breaks  []int64
	Results []lecture.Transcript
}

// Move a cut at most 3.6 seconds to either side. Decode only the small
// window around it and prefer a quiet 216 ms interval. Preserve independent
// MP3 frame boundaries and the service's per-request duration limit.
func PauseBreaks(ctx context.Context, f io.ReaderAt, parts []Part) []int64 {
	const radius, padding = 100, 5
	breaks := make([]int64, 0, len(parts)-1)
	var start int64
	for i := 0; i+1 < len(parts); i++ {
		middle := parts[i].end
		left := max(middle-radius, parts[i+1].end-FramesPerPart)
		right := min(middle+radius, start+FramesPerPart)
		cut := middle
		if left < right && ctx.Err() == nil {
			window := Part{left - padding, right + padding}
			if buf, err := window.Read(f); err == nil {
				scan, cancel := context.WithTimeout(ctx, 5*time.Second)
				cmd := platform.MediaCommand(scan, platform.MediaPath("ffmpeg"), "-v", "error", "-protocol_whitelist", "pipe", "-f", "mp3", "-i", "pipe:0", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
				cmd.Stdin = bytes.NewReader(buf)
				raw, err := cmd.Output()
				cancel()
				if err == nil && int64(len(raw)) == (window.end-window.start)*PCMFrameBytes {
					cut = window.start + quietFrame(raw, left-window.start, middle-window.start, right-window.start)
				}
			}
		}
		breaks = append(breaks, cut)
		start = cut
	}
	return breaks
}

const PCMFrameBytes = 576 * 2

func quietFrame(pcm []byte, left, middle, right int64) int64 {
	energy := func(cut int64) int64 {
		var sum int64
		window := pcm[(cut-3)*PCMFrameBytes : (cut+3)*PCMFrameBytes]
		for i := 0; i < len(window); i += 2 {
			x := int64(int16(binary.LittleEndian.Uint16(window[i:])))
			sum += x * x
		}
		return sum
	}
	best, initial := middle, energy(middle)
	minimum := initial
	for i := left; i <= right; i++ {
		score := energy(i)
		if score < minimum || score == minimum && (i-middle)*(i-middle) < (best-middle)*(best-middle) {
			best, minimum = i, score
		}
	}
	if minimum*2 >= initial {
		return middle
	}
	return best
}

// Retries use exactly the saved boundaries even if pause detection would
// produce a different result now, e.g. after updating the media tools.
func ApplyBreaks(parts []Part, breaks []int64) bool {
	if len(breaks)+1 != len(parts) {
		return false
	}
	for i, cut := range breaks {
		if cut <= parts[i].start || cut > parts[i].start+FramesPerPart {
			return false
		}
		parts[i].end, parts[i+1].start = cut, cut
	}
	last := parts[len(parts)-1]
	return last.end > last.start && last.end-last.start <= FramesPerPart
}

func (p Progress) Join(parts []Part) lecture.Transcript {
	var lines []string
	var result lecture.Transcript
	var timed bool
	for i, t := range p.Results {
		if t.Text == "" {
			continue
		}
		lines = append(lines, t.Text)
		offset := parts[i].start * FrameMS
		for _, seg := range lecture.ForReview(t).Segments {
			if seg.Start != nil && seg.End != nil {
				seg.Start, seg.End = new(*seg.Start+offset), new(*seg.End+offset)
				timed = true
			}
			result.Segments = append(result.Segments, seg)
		}
	}
	if !timed {
		result.Segments = nil
	}
	result.Text = strings.Join(lines, "\n")
	return result
}
