package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/media"
	"local/lecturewave/internal/platform"
)

func localRecording(t *testing.T, path string) media.LocalFile {
	t.Helper()
	src, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := media.InspectPath(src, "")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestVoiceDecoder(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	f := localRecording(t, "testdata/synthetic.m4a")
	d := voiceDecoder{ctx: ctx, tool: platform.MediaPath("ffmpeg"), path: f, length: voiceRate * 4}
	defer d.Close()
	read := func() float32 {
		buf := make([]float32, voiceRate)
		n, err := d.Read(buf)
		if err != nil || n != len(buf) {
			t.Fatalf("read: %d %v", n, err)
		}
		var energy float32
		for _, v := range buf {
			if v < -1 || v > 1 {
				t.Fatalf("volume %f", v)
			}
			energy += v * v
		}
		return energy
	}
	if read() == 0 {
		t.Fatal("silent fixture")
	}
	process := d.cmd
	if err := d.SetPosition(voiceRate); err != nil || process.ProcessState == nil {
		t.Fatal("seek did not release the previous command")
	}
	if read() == 0 || d.offset != 2*voiceRate {
		t.Fatal("wrong seek position")
	}
	if err := d.SetPosition(voiceRate * 3); err != nil {
		t.Fatal(err)
	}
	if n, err := d.Read(make([]float32, voiceRate)); n <= 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("end: %d %v", n, err)
	}
	d.path.Size++
	d.SetPosition(0)
	if _, err := d.Read(make([]float32, 256)); err == nil {
		t.Fatal("replaced file accepted")
	}
}

func TestNativeAssociateRecording(t *testing.T) {
	q := newNativeTest(t)
	r := newReader(lecture.Job{ID: exampleJobs()[1].ID, Name: "课程.m4a", Size: 100, Duration: 142, State: "done"})
	r.load(readerFixtureTranscript())
	q.s.reader = r
	q.Frame()
	f := localRecording(t, "testdata/synthetic.m4a")
	openDialog = func(o mygo.OpenDialogOptions) ([]string, error) {
		if o.Multiple || o.Directory || len(o.Filters) == 0 {
			t.Error("expected a media file chooser")
		}
		return []string{f.Path}, nil
	}
	q.click("关联原文件")
	q.settle()
	if q.s.pendingAction == nil {
		t.Fatal("size mismatch needs confirmation")
	}
	q.click("返回")
	if r.listen.file.Path != "" {
		t.Fatal("unexpected association")
	}
	q.click("关联原文件")
	q.settle()
	q.click("仍然关联")
	if r.listen.file.Path != f.Path || q.s.recordings[r.job.ID].Size != f.Size {
		t.Fatal("association")
	}
	if err := q.ClickWith(ui.Alt, "回听 00:00:17"); err != nil {
		t.Fatal(err)
	}
	if q.Clipboard() != "00:00:17" || r.listen.playing {
		t.Fatal("alt-click should only copy")
	}
	q.click("切换播放速度")
	if r.listen.speed != 1.25 {
		t.Fatal(r.listen.speed)
	}
}

func TestVoiceCloseOnQuit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{ctx: ctx}
	defer cancel()
	p := a.openVoice(localRecording(t, "testdata/synthetic.m4a"), 3586, nil)
	if p.player.Playing() || !p.player.PreservesPitch() {
		t.Fatal("new player state")
	}
	cancel()
	closed := make(chan struct{})
	go func() { a.wg.Wait(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(4 * time.Second):
		t.Fatal("audio work kept the app alive")
	}
	p.close()
}

// The optional test uses the real system output with a zero gain in this
// process. No recording is sent to a server or written anywhere.
func TestMutedLocalPlayback(t *testing.T) {
	src := os.Getenv("LECTUREWAVE_PLAYBACK_QA")
	if src == "" {
		t.Skip("set LECTUREWAVE_PLAYBACK_QA to a local recording of at least three minutes")
	}
	f := localRecording(t, src)
	audio.SetVolume(0)
	q := newNativeTest(t)
	r := newReader(lecture.Job{ID: exampleJobs()[1].ID, Name: "录音.mp4", Size: f.Size, Duration: 180, State: "done"})
	r.load(readerFixtureTranscript())
	r.listen.file = f
	q.s.reader = r
	q.Frame()
	q.click("回听 00:00:17")
	step := func() {
		time.Sleep(100 * time.Millisecond)
		for len(q.posted) > 0 {
			(<-q.posted)()
		}
		q.Advance(100 * time.Millisecond)
		q.Frame()
	}
	defer q.s.leaveReader()
	for i := 0; i < 40 && r.track.cursor < 17200; i++ {
		step()
	}
	if !r.listen.playing || r.track.cursor < 17200 || r.focus != 1 {
		t.Fatalf("playback: %.1f ms focus %d playing %t error %v", r.track.cursor, r.focus, r.listen.playing, audio.Err())
	}
	q.click("切换播放速度")
	if r.listen.voice.player.Speed() != 1.25 {
		t.Fatal("speed")
	}
	b, ok := q.Find("按时间定位")
	if !ok {
		t.Fatal("no timeline")
	}
	x, y := b.X+b.W*.3, b.Y+b.H/2
	q.Press(x, y)
	q.Move(b.X+b.W*.57, y)
	q.Release(b.X+b.W*.57, y)
	for range 4 {
		step()
	}
	if r.listen.dragging || !r.listen.playing || r.track.cursor < 99000 || r.track.cursor > 106000 {
		t.Fatalf("drag seek %.0f ms, dragging %t playing %t", r.track.cursor, r.listen.dragging, r.listen.playing)
	}
	q.click("暂停")
	if r.listen.playing || r.listen.voice.player.Playing() {
		t.Fatal("pause")
	}
	q.Key(ui.Cmd, ui.KeyP)
	step()
	if !r.listen.playing {
		t.Fatal("resume")
	}
	before := r.listen.voice
	q.click("返回转写台")
	if q.s.reader != nil || before.player.Playing() || r.listen.voice != nil {
		t.Fatal("audio continued after navigating away")
	}
	q.settle()
}
