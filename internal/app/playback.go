package app

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os/exec"
	"strconv"
	"time"

	"github.com/egoist/mygo/audio"

	"local/lecturewave/internal/media"
	"local/lecturewave/internal/platform"
)

const voiceRate = 24000

// MyGo pulls about one second ahead on its decoder goroutine. FFmpeg
// provides mono PCM through a pipe, never a second recording on disk.
type voiceDecoder struct {
	ctx    context.Context
	path   media.LocalFile
	tool   string
	length int64
	offset int64
	cmd    *exec.Cmd
	stop   context.CancelFunc
	out    io.ReadCloser
	buf    []byte
	failed func(error)
	closed func()
}

var _ audio.Decoder = (*voiceDecoder)(nil)

func (d *voiceDecoder) SampleRate() int { return voiceRate }
func (d *voiceDecoder) Channels() int   { return 1 }
func (d *voiceDecoder) Len() int64      { return d.length }

func (d *voiceDecoder) release() {
	if d.cmd != nil {
		d.stop()
		d.out.Close()
		_ = d.cmd.Wait()
		d.cmd = nil
		d.out = nil
	}
}

func (d *voiceDecoder) Close() error {
	d.release()
	if d.closed != nil {
		d.closed()
		d.closed = nil
	}
	return nil
}

func (d *voiceDecoder) SetPosition(frame int64) error {
	d.release()
	d.offset = max(0, frame)
	return nil
}

func (d *voiceDecoder) open() error {
	f, err := media.InspectPath(d.path.Path, "")
	if err != nil || f.Size != d.path.Size || f.Modified != d.path.Modified {
		return errors.New("原文件已移动或更改，请重新关联。")
	}
	ctx, stop := context.WithCancel(d.ctx)
	seconds := strconv.FormatFloat(float64(d.offset)/voiceRate, 'f', 6, 64)
	cmd := platform.MediaCommand(ctx, d.tool, "-v", "error", "-nostdin", "-protocol_whitelist", "file,pipe", "-format_whitelist", media.Demuxers,
		"-ss", seconds, "-i", f.Path, "-map", "0:a:0", "-vn", "-af", "aresample=async=1:first_pts=0",
		"-ac", "1", "-ar", strconv.Itoa(voiceRate), "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		stop()
		if out != nil {
			out.Close()
		}
		return errors.New("无法启动本地回听，请检查 FFmpeg 是否可用。")
	}
	d.cmd, d.stop, d.out = cmd, stop, out
	return nil
}

func (d *voiceDecoder) Read(buf []float32) (int, error) {
	if err := d.ctx.Err(); err != nil {
		return 0, err
	}
	if d.length > 0 {
		if d.offset >= d.length {
			d.release()
			return 0, io.EOF
		}
		buf = buf[:min(int64(len(buf)), d.length-d.offset)]
	}
	if len(buf) == 0 {
		return 0, nil
	}
	if d.cmd == nil {
		if err := d.open(); err != nil {
			if d.failed != nil && d.ctx.Err() == nil {
				d.failed(err)
			}
			return 0, err
		}
	}
	size := len(buf) * 2
	if cap(d.buf) < size {
		d.buf = make([]byte, size)
	}
	n, err := io.ReadFull(d.out, d.buf[:size])
	n /= 2
	for i := 0; i < n; i++ {
		buf[i] = float32(int16(binary.LittleEndian.Uint16(d.buf[2*i:]))) / 32768
	}
	d.offset += int64(n)
	if err != nil {
		exit := d.cmd.Wait()
		d.stop()
		d.cmd = nil
		d.out = nil
		if exit != nil && d.ctx.Err() == nil {
			err = errors.New("无法解码音轨，请检查关联的原文件。")
			if d.failed != nil {
				d.failed(err)
			}
		} else {
			err = io.EOF
		}
	}
	return n, err
}

type voiceSession struct {
	player *audio.Player
	cancel context.CancelFunc
	off    func() bool
}

func (a *App) openVoice(file media.LocalFile, duration int64, failed func(error)) *voiceSession {
	ctx, cancel := context.WithCancel(a.ctx)
	a.wg.Add(1)
	decoder := &voiceDecoder{ctx: ctx, path: file, tool: platform.MediaPath("ffmpeg"), length: duration * voiceRate / 1000, failed: failed, closed: a.wg.Done}
	player := audio.NewPlayer(decoder).SetPreservesPitch(true)
	return &voiceSession{player: player, cancel: cancel, off: context.AfterFunc(ctx, player.Close)}
}

func (v *voiceSession) close() {
	if v != nil {
		v.off()
		v.cancel()
		v.player.Close()
	}
}

func (v *voiceSession) seek(ms float64) {
	if v != nil {
		v.player.Seek(time.Duration(ms * float64(time.Millisecond)))
	}
}
