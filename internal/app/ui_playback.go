package app

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"local/lecturewave/internal/media"
)

var (
	iListen = lineIcon("M3 14v-3a9 9 0 1 1 18 0v3 M3 14a2 2 0 0 1 2-2h2v9H5a2 2 0 0 1-2-2z M21 14a2 2 0 0 0-2-2h-2v9h2a2 2 0 0 0 2-2z")
	iPlay   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M6 5Q6 2 9 4L20 11Q22 12 20 13L9 20Q6 22 6 19Z"/></svg>`))
	iPause  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><g fill="currentColor"><rect x="5" y="4" width="5" height="16" rx="1.5"/><rect x="14" y="4" width="5" height="16" rx="1.5"/></g></svg>`))
)

// Associations are local to the current session. Finished jobs in SQLite
// continue to drop SourcePath, even when a recording is being played.
type playback struct {
	file              media.LocalFile
	voice             *voiceSession
	speed             float64
	playing, dragging bool
}

func (p *playback) close() {
	p.voice.close()
	p.voice = nil
	p.playing, p.dragging = false, false
}

func (s *studio) leaveReader() {
	if s.reader != nil {
		s.reader.listen.close()
	}
	s.reader = nil
}

func (s *studio) attachRecording(r *reader) {
	if s.busy["associate"] {
		return
	}
	s.busy["associate"] = true
	d := s.desktop
	async(s, func() (media.LocalFile, error) {
		paths, err := openDialog(mygo.OpenDialogOptions{Parent: d.parent, Title: "关联原音视频，仅在本地回听", ButtonLabel: "关联原文件", Filters: mediaFilters()})
		if err != nil || len(paths) == 0 || paths[0] == "" {
			return media.LocalFile{}, err
		}
		return media.InspectPath(paths[0], "")
	}, func(file media.LocalFile, err error) {
		delete(s.busy, "associate")
		if s.reader != r {
			return
		}
		if err != nil {
			s.failed(err)
			return
		}
		if file.Path == "" {
			return
		}
		attach := func() {
			r.listen.close()
			r.listen.file = file
			s.recordings[r.job.ID] = file
			s.say("已关联，可点击时间戳回听。原文件仅在本机读取。")
		}
		if r.job.Size > 0 && file.Size != r.job.Size {
			s.confirm("关联不同的文件？", "选择的文件和转写时的大小不同，时间戳可能无法对应。只会在本机回听，不会重新转写。", "仍然关联", attach)
		} else {
			attach()
		}
	})
}

func (s *studio) play(r *reader) {
	p := &r.listen
	if p.file.Path == "" || r.track.duration == 0 {
		return
	}
	if p.voice == nil {
		var v *voiceSession
		v = s.desktop.app.openVoice(p.file, r.track.duration, func(err error) {
			s.post(func() {
				if s.reader == r && p.voice == v {
					p.close()
					s.failed(err)
				}
			})
		})
		p.voice = v
	}
	if r.track.cursor >= float64(r.track.duration) {
		r.track.cursor = 0
	}
	p.voice.player.SetSpeed(p.speed)
	p.voice.seek(r.track.cursor)
	p.voice.player.Play()
	p.playing = true
}

func (s *studio) playOrPause(r *reader) {
	p := &r.listen
	if p.playing {
		p.voice.player.Pause()
		r.track.cursor = float64(p.voice.player.Position().Milliseconds())
		p.playing = false
		return
	}
	s.play(r)
}

func (s *studio) updatePlayhead(c *ui.Context, r *reader) {
	p := &r.listen
	if !p.playing || p.dragging {
		return
	}
	player := p.voice.player
	if audio.Err() != nil {
		s.failed(fmt.Errorf("音频输出不可用，请检查本机播放设备。"))
		p.close()
		return
	}
	ms := min(r.track.duration, player.Position().Milliseconds())
	r.track.cursor = float64(ms)
	if i := r.track.rowAt(ms); i != r.focus {
		r.focus = i
		first, last := r.list.Visible()
		if i < first || i >= last {
			r.list.ScrollTo(i, ui.Center)
		}
	}
	if !player.Playing() {
		p.playing = false
		if r.track.duration-ms < 500 {
			r.track.cursor = float64(r.track.duration)
		}
		return
	}
	c.After(40 * time.Millisecond)
}

func (s *studio) voiceControls(c *ui.Context, r *reader) {
	if r.track.duration == 0 {
		return
	}
	t := c.Theme()
	p := &r.listen
	if p.file.Path == "" {
		action(c, "关联原文件", iListen, soft).Tooltip("选择本机音视频，按时间戳回听。本次退出后自动解除关联。").
			Disabled(s.busy["associate"]).OnClick(func() { s.attachRecording(r) })
	} else {
		ui.Row(c.Key("listen")).Gap(5).Children(func() {
			tool(c, "更换原文件", iListen).Tooltip(p.file.Name + "  ·  更换原文件").Disabled(s.busy["associate"]).OnClick(func() { s.attachRecording(r) })
			icon, label := iPlay, "播放"
			if p.playing {
				icon, label = iPause, "暂停"
			}
			action(c, label, icon, soft).Tooltip("本地回听  " + shortcut("P")).OnClick(func() { s.playOrPause(r) })
			rates := []float64{1, 1.25, 1.5, 2, .75}
			action(c, fmt.Sprintf("%g×", p.speed), nil, plain).Label("切换播放速度").Tooltip("切换播放速度，保持原音调").Width(60).PaddingX(3).OnClick(func() {
				p.speed = rates[(slices.Index(rates, p.speed)+1)%len(rates)]
				if p.voice != nil {
					p.voice.player.SetSpeed(p.speed)
				}
			})
		})
	}
	if !stackPanels(c.Size()) {
		ui.Box(c).Size(1, 16).Background(t.Border)
	}
}
