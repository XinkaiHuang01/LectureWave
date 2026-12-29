package app

import (
	"math"
	"slices"
	"sort"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"local/lecturewave/internal/lecture"
)

type timePoint struct {
	millis int64
	row    int
}

// The chart measures the distribution of text over time. No waveform or
// playback data is available after the source recording has been removed.
type timeline struct {
	points   []timePoint
	bins     [120]float32
	duration int64
	cursor   float64
	first    int
}

func buildTimeline(parts []lecture.Segment, seconds float64) timeline {
	track := timeline{duration: int64(seconds * 1000)}
	for i, p := range parts {
		if p.Start == nil || *p.Start < 0 {
			continue
		}
		track.points = append(track.points, timePoint{*p.Start, i})
		track.duration = max(track.duration, *p.Start)
		if p.End != nil {
			track.duration = max(track.duration, *p.End)
		}
	}
	if len(track.points) == 0 || track.duration <= 0 {
		return timeline{}
	}
	slices.SortStableFunc(track.points, func(a, b timePoint) int {
		if a.millis < b.millis {
			return -1
		}
		if a.millis > b.millis {
			return 1
		}
		return 0
	})
	size := float64(track.duration) / float64(len(track.bins))
	var peak float32
	for i, pt := range track.points {
		segment := parts[pt.row]
		end := track.duration
		if i+1 < len(track.points) {
			end = track.points[i+1].millis
		}
		if segment.End != nil && *segment.End > pt.millis {
			end = *segment.End
		}
		// Count the fraction of the segment in each time bucket. A
		// timestamp without a duration still gets one bucket.
		lo := min(float64(len(track.bins))-.001, float64(pt.millis)/size)
		hi := max(lo+.001, float64(end)/size)
		letters := utf8.RuneCountInString(segment.Text)
		for j := min(len(track.bins)-1, int(lo)); j < len(track.bins) && float64(j) < hi; j++ {
			overlap := max(0, min(hi, float64(j+1))-max(lo, float64(j)))
			track.bins[j] += float32(overlap / (hi - lo) * float64(letters))
			peak = max(peak, track.bins[j])
		}
	}
	if peak > 0 {
		for i, v := range track.bins {
			track.bins[i] = float32(math.Sqrt(float64(v / peak)))
		}
	}
	return track
}

func (t *timeline) rowAt(ms int64) int {
	if len(t.points) == 0 {
		return -1
	}
	idx := sort.Search(len(t.points), func(i int) bool { return t.points[i].millis > ms })
	return t.points[max(0, idx-1)].row
}

func (r *reader) setPosition(i int) {
	if i >= 0 && i < len(r.rows) && r.rows[i].Start != nil {
		r.track.cursor = float64(*r.rows[i].Start)
	}
}

// Choose a format for the whole recording, so a row that passes the hour
// mark never pushes the transcript out of its column.
func timeLabel(ms, duration int64, width float32) string {
	label := lecture.Timestamp(ms, false)
	if width < 900 && max(ms, duration) < 3600000 {
		return label[3:]
	}
	return label
}

func (r *reader) timelineView(c *ui.Context, inset float32) {
	track := &r.track
	if track.duration <= 0 {
		return
	}
	t := c.Theme()
	first, last := r.list.Visible()
	if !r.listen.playing && !r.listen.dragging && first != track.first && (r.focus < first || r.focus > last) {
		r.setPosition(first)
	}
	track.first = first
	orange := ui.Hex("#e86c29")
	if t.Dark {
		orange = ui.Hex("#ffc57b")
	}
	width, height := c.Size()
	gap, bottom := float32(12), float32(16)
	if stackPanels(width, height) {
		gap, bottom = 8, 8
	}
	label := func(ms int64) string { return timeLabel(ms, track.duration, width) }
	ui.Row(c.Key("timeline")).Padding(0, inset, bottom, inset).Gap(gap).Shrink(0).Children(func() {
		number(c, label(int64(track.cursor)), 12, t.Accent).Font("monospace")
		seek := ui.SliderBase(c, &track.cursor, 0, float64(track.duration)).Grow(1).Height(32).
			PaddingX(4).Cursor(ui.CursorPointer).Label("按时间定位").Value(lecture.Timestamp(int64(track.cursor), false)).
			Description("每个时间段的字数分布，拖动以跳转到对应文稿")
		if seek.Changed() {
			if p := &r.listen; p.playing && !p.dragging {
				p.dragging = true
				p.voice.player.Pause()
			}
			r.focus = track.rowAt(int64(track.cursor))
			r.list.ScrollTo(r.focus, ui.Center)
		}
		if p := &r.listen; p.dragging && !seek.Pressed() {
			p.dragging = false
			p.voice.seek(track.cursor)
			p.voice.player.Play()
		}
		frac := float32(track.cursor / float64(track.duration))
		over := seek.Hovered() || seek.Pressed()
		mouseX, _, hover := seek.PointerPosition()
		w := max(1, seek.Bounds().W-8)
		scrub := min(w, max(0, mouseX-4))
		if hover {
			ms := int64(float64(track.duration) * float64(scrub/w))
			number(c.Key("preview-time"), label(ms), 12, t.Surface).
				Font("monospace").Padding(4, 8).Radius(6).Background(t.Text).
				AttachTo(seek, ui.AnchorTopLeft, ui.AnchorBottom).Translate(scrub+4, -2).IgnoreInput(true).AccessHidden(true)
		}
		seek.Draw(func(p *ui.Painter, b ui.Rect) {
			w := max(0, b.W-8)
			y := b.Y + b.H*.5
			count := min(len(track.bins), max(1, int(w/4)))
			for i := 0; i < count; i++ {
				from, to := len(track.bins)*i/count, len(track.bins)*(i+1)/count
				density := slices.Max(track.bins[from:to])
				h := 2 + density*20
				at := (float32(i) + .5) / float32(count)
				x := b.X + 4 + at*w
				color := t.Accent.Alpha(.37)
				if at <= frac {
					color = t.Accent
				}
				p.Fill(ui.Rect{X: x - 1.15, Y: y - h/2, W: 2.3, H: h}, color, 1.15)
			}
			for _, i := range r.marks.visible {
				if start := r.rows[i].Start; start != nil {
					markX := b.X + 4 + w*float32(*start)/float32(track.duration)
					p.Fill(ui.Rect{X: markX - 2.5, Y: y + 11, W: 5, H: 5}, orange, 2.5)
				}
			}
			if hover {
				p.Fill(ui.Rect{X: b.X + 4 + scrub - 1, Y: y - 14, W: 2, H: 28}, t.Text.Alpha(.78), 1)
			}
			x := b.X + 4 + w*frac
			h := float32(25)
			if over {
				h = 30
			}
			p.Fill(ui.Rect{X: x - 1.5, Y: y - h/2, W: 3, H: h}, orange, 1.5)
			p.Fill(ui.Rect{X: x - 3.5, Y: y - h/2, W: 7, H: 7}, orange, 3.5)
		})
		number(c, label(track.duration), 12, t.TextMuted).Font("monospace")
	})
}
