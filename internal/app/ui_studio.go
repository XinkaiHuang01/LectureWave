package app

import (
	"fmt"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"local/lecturewave/internal/lecture"
	"local/lecturewave/internal/media"
	"local/lecturewave/internal/provider"
)

type page int

const (
	deskPage page = iota
	libraryPage
)

// All view state belongs to the main thread. A worker only publishes a dirty
// flag or sends a completed result back through the native window.
type studio struct {
	desktop       Desktop
	post          func(func())
	dirty         atomic.Bool
	loading       bool
	source        mygo.ThemeSource
	lastDark      bool
	connection    Connection
	jobs          []lecture.Job
	courses       []provider.Suggestions
	current       page
	draft         draft
	library       library
	reader        *reader
	settings      *preferences
	pendingAction *confirmation
	export        *exportMenu
	review        *reviewPanel
	terms         *termEditor
	busy          map[string]bool
	notice        ui.Toast
	focusSearch   bool
	markCommit    <-chan struct{}
	recordings    map[string]media.LocalFile
}

func newStudio(a *App) *studio {
	s := &studio{
		desktop:    Desktop{app: a},
		source:     mygo.ThemeSystem,
		connection: Connection{ASR: connectionView{Endpoint: provider.Presets(provider.Speech)[0].Defaults()}, LLM: connectionView{Endpoint: provider.Presets(provider.Language)[0].Defaults()}},
		busy:       make(map[string]bool),
		recordings: make(map[string]media.LocalFile),
	}
	s.library.selected = make(map[string]bool)
	return s
}

func openStudio(a *App) *studio {
	s := newStudio(a)
	if pref, err := get[mygo.ThemeSource](a.db, "app_meta", "appearance"); err == nil && (pref == mygo.ThemeLight || pref == mygo.ThemeDark) {
		s.source = pref
		mygo.Theme.SetSource(pref)
	}
	if setting, err := a.settings(); err == nil {
		s.connection = publicSettings(setting)
	} else {
		s.failed(err)
	}
	work := mygo.Screen.PrimaryDisplay().WorkArea
	win := mygo.NewWindow(mygo.WindowOptions{
		Title: "LectureWave",
		Width: min(1180, max(320, work.Width-64)), Height: min(810, max(520, work.Height-40)), MinWidth: 320, MinHeight: 520,
		Content:       ui.View(s.view),
		TitleBarStyle: mygo.TitleBarHidden, TrafficLightPosition: &mygo.Point{X: 21, Y: 27}, TitleBarHeight: 44,
		StateKey:        "studio",
		BackgroundColor: "light-dark(#f8f8f6, #0d1421)",
	})
	s.desktop.parent = win
	s.post = win.Update
	win.OnClosed(s.leaveReader)
	s.installMenu()
	a.refresh = func() { s.dirty.Store(true); win.Invalidate() }
	a.changed()
	if err := a.workers(); err != nil {
		s.failed(fmt.Errorf("无法启动任务队列，%w", err))
	}
	return s
}

// async takes immutable inputs from the initiating action. Neither a UI
// element nor the context of a frame may escape into work.
func async[T any](s *studio, work func() (T, error), done func(T, error)) {
	a := s.desktop.app
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		v, err := work()
		if a.ctx.Err() == nil {
			s.post(func() {
				if a.ctx.Err() == nil {
					done(v, err)
				}
			})
		}
	}()
}

func (s *studio) task(key string, work func() error, done func(error)) {
	if s.busy[key] {
		return
	}
	s.busy[key] = true
	async(s, func() (struct{}, error) { return struct{}{}, work() }, func(_ struct{}, err error) {
		delete(s.busy, key)
		done(err)
	})
}

func (s *studio) say(msg string) { s.notice = ui.Toast{Title: msg} }
func (s *studio) failed(err error) {
	if err != nil {
		s.notice = ui.Toast{Title: err.Error(), Type: "error", Timeout: 7 * time.Second}
	}
}

func (s *studio) refresh() {
	if s.loading || !s.dirty.Swap(false) {
		return
	}
	s.loading = true
	async(s, s.desktop.app.records, func(records []lecture.Job, err error) {
		s.loading = false
		if err != nil {
			s.failed(err)
			return
		}
		s.setRecords(records)
	})
}

func (s *studio) setRecords(records []lecture.Job) {
	s.jobs = records
	s.courses = recentCourses(records)
	s.library.update(records)
	s.export.refresh(records)
	if r := s.reader; r != nil {
		for _, job := range records {
			if job.ID == r.job.ID && job.Editing != nil {
				r.job = job
				if r.editing != *job.Editing {
					if r.editing.Correction != job.Editing.Correction || r.editing.Done != job.Editing.Done {
						s.refreshReader(r)
					} else {
						r.editing = *job.Editing
					}
				}
				break
			}
		}
	}
}

func (s *studio) setAppearance(source mygo.ThemeSource) {
	s.source = source
	if s.desktop.parent == nil {
		return
	}
	mygo.Theme.SetSource(source)
	// Serialize writes so a fast second click wins.
	if !s.busy["appearance"] {
		s.task("appearance", func() error { return put(s.desktop.app.db, "app_meta", "appearance", source) }, func(err error) {
			if err != nil {
				s.failed(err)
			}
			if s.source != source {
				s.setAppearance(s.source)
			}
		})
	}
}

func (s *studio) navigate(to page) {
	s.current = to
	s.library.preview = nil
	s.leaveReader()
	s.focusSearch = false
}

func (s *studio) modalOpen() bool {
	return s.settings != nil || s.pendingAction != nil || s.export != nil || s.review != nil || s.terms != nil || s.reader != nil && s.reader.toolsOpen
}

func (s *studio) view(c *ui.Context) {
	dark := s.source == mygo.ThemeDark || s.source == mygo.ThemeSystem && c.Theme().Dark
	// Text changes immediately. Switch control backgrounds in the same frame
	// so a hover transition never pairs new text with the previous palette.
	if dark != s.lastDark {
		c.DisableAnimations()
		s.lastDark = dark
	}
	c.SetTheme(inkTheme(dark, c.Preferences()))
	s.refresh()
	s.shortcuts(c)
	w, h := c.Size()
	root := ui.Column(c).Fill()
	canDrop := !s.modalOpen() && !s.draft.working()
	over := canDrop && root.FileDragOver()
	if canDrop {
		if files := root.DroppedFiles(); len(files) > 0 {
			s.drop(files)
		}
	}
	root.Children(func() {
		s.toolbar(c, w)
		switch {
		case s.reader != nil:
			s.readingView(c, w, h)
		case s.current == libraryPage:
			s.libraryView(c, w, h)
		default:
			s.workspace(c, w, h)
		}
		if over {
			t := c.Theme()
			ui.Column(c).Absolute().Top(12).Bottom(12).Left(12).Right(12).Center().IgnoreInput(true).
				Background(t.Background.Alpha(.94)).Border(2, t.Accent).BorderStyle(ui.BorderDashed).Radius(radiusPanel).Gap(12).Children(func() {
				ui.Icon(c, iImport).FontSize(48).TextColor(t.Accent)
				heading(c, "松开以添加到转写台")
				quiet(c, "支持同时拖入音视频和文件夹")
			})
		}
	})
	if s.notice.Title != "" {
		c.AddToast(s.notice)
		s.notice = ui.Toast{}
	}
	s.readingToolsSheet(c)
	s.settingsView(c)
	s.confirmationView(c)
	s.exportView(c)
	s.reviewView(c)
	s.termsView(c)
}

func (s *studio) toolbar(c *ui.Context, w float32) {
	t := c.Theme()
	bar := c.TitleBar()
	inset, right := max(16, bar.Left+12), max(16, bar.Right+12)
	space := w - inset - right
	if space < 136 {
		inset, right = max(8, bar.Left+8), max(8, bar.Right+8)
		space = w - inset - right
	}
	twoRows := space < 500
	short := space < 810
	wordmark := space > 560 || (twoRows && space >= 260)
	// Center on the window when both sides of the switcher have room.
	// Otherwise let the two spacers balance the available title-bar area.
	leftTools, rightTools := float32(28), float32(81)
	if wordmark {
		leftTools = 156
	}
	if !short {
		rightTools = 168
	}
	centered := w/2 >= max(inset+leftTools, right+rightTools)+120
	height := float32(64)
	if twoRows {
		height = 52
	}
	ui.Row(c.Key("titlebar")).Height(height).Shrink(0).Padding(0, right, 0, inset).DragWindow().Gap(8).Children(func() {
		ui.Image(c, brand).Size(28, 28).TextColor(t.Accent)
		if wordmark {
			ink(c, "LectureWave", 19, 720, t.Text).LetterSpacing(-.7).SingleLine()
		}
		ui.Spacer(c)
		if !twoRows {
			s.navigation(c, false, centered)
			ui.Spacer(c)
		}
		s.appearanceMenu(c)
		if !twoRows {
			ui.Box(c).Size(1, 16).Background(t.Border)
		}
		config := ui.ButtonBase(c.Key("preferences")).Height(32).Radius(radiusControl).PaddingX(8).Gap(8).
			Role(ui.RoleButton).Label("连接设置").KeyShortcuts(ui.Cmd, ui.KeyComma).Tooltip("连接设置  " + shortcut(","))
		if short {
			config.Width(32).Padding(0)
		}
		if config.Hovered() {
			config.Background(t.SurfaceHover)
		}
		config.OnClick(s.openSettings).Children(func() {
			if !short {
				if s.connection.ASR.Ready {
					dot(c, t.Success)
					ink(c, provider.Name(s.connection.ASR.Provider)+" · 转写", 13, 500, t.TextMuted)
				} else {
					dot(c, ui.Hex("#f38a42"))
					ink(c, "配置转写", 13, 500, t.Text)
				}
			}
			ui.Icon(c, iSettings).FontSize(actionIcon).TextColor(t.TextMuted)
		})
	})
	if twoRows && s.reader == nil {
		s.navigation(c, true, false)
	}
}

func (s *studio) appearanceMenu(c *ui.Context) {
	icon := iSun
	if c.Theme().Dark {
		icon = iMoon
	}
	tool(c, "外观", icon).PopoverMenuButton(func(m *ui.Menu) {
		for _, choice := range []struct {
			label string
			mode  mygo.ThemeSource
		}{{"跟随系统", mygo.ThemeSystem}, {"日间", mygo.ThemeLight}, {"夜间", mygo.ThemeDark}} {
			if m.Item(choice.label).Radio(s.source == choice.mode).Chosen() {
				s.setAppearance(choice.mode)
			}
		}
	}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd,
		Item: func(row ui.Element) { row.Padding(8, 12).Radius(radiusControl) }})
}

func (s *studio) navigation(c *ui.Context, full, centered bool) {
	nav := ui.Row(c.Key("navigation")).Shrink(0).Radius(radiusGroup).Padding(4).Gap(4).Background(c.Theme().Text.Alpha(.055))
	if full {
		w, _ := c.Size()
		nav.Margin(0, deskMargin(w), 8, deskMargin(w))
	}
	if centered {
		nav.Attach(ui.AnchorCenter, ui.AnchorCenter)
	}
	nav.Children(func() {
		s.navItem(c, deskPage, iWave, "转写台", ui.Key1, full)
		s.navItem(c, libraryPage, iLibrary, "文稿库", ui.Key2, full)
	})
}

func (s *studio) navItem(c *ui.Context, to page, icon *ui.SVG, label string, key ui.Key, full bool) {
	t := c.Theme()
	active := s.current == to
	b := ui.ButtonBase(c.Key(to)).Height(32).Radius(radiusControl).Gap(8).PaddingX(16).Role(ui.RoleButton).Label(label).KeyShortcuts(ui.Cmd, key).TextColor(t.TextMuted)
	if full {
		b.Grow(1)
	}
	if active {
		bg := t.Surface
		if t.Dark {
			bg = t.SurfacePressed
		}
		b.Background(bg).TextColor(t.Accent).Current(ui.CurrentPage).Shadow(0, 1, 4, 0, ui.RGBA(4, 28, 48, .1))
	} else if b.Hovered() {
		b.TextColor(t.Text).Background(t.Surface.Alpha(.45))
	}
	b.Transition(hoverMotion).OnClick(func() { s.navigate(to) }).Children(func() {
		ui.Icon(c, icon).FontSize(actionIcon)
		ui.Text(c, label).FontSize(14).FontWeight(540)
	})
}

type confirmation struct {
	title, detail, button string
	check                 string
	acknowledged          bool
	accept                func()
	open                  bool
}

func (s *studio) confirm(title, detail, button string, accept func()) {
	s.pendingAction = &confirmation{title: title, detail: detail, button: button, accept: accept, open: true}
}

func (s *studio) confirmationView(c *ui.Context) {
	d := s.pendingAction
	if d == nil {
		return
	}
	ui.DialogBase(c.Key("confirmation"), &d.open, func(back, panel ui.Element) {
		modalStyle(c, back, panel, 420)
		panel.Label(d.title)
		heading(c, d.title)
		scrollHint(c, ui.Scroll(c.Key("confirmation-detail")), 0).Shrink(1).Padding(0, 8, 0, 0).Children(func() {
			quiet(c, d.detail).LineHeight(1.55)
		})
		if d.check != "" {
			ui.Checkbox(c.Key("acknowledge"), &d.acknowledged, d.check).Label(d.check).Shrink(0)
		}
		ui.Row(c).Justify(ui.End).Gap(8).Shrink(0).Children(func() {
			if action(c, "返回", nil, outlined).AutoFocus().Clicked() {
				d.open = false
			}
			if action(c, d.button, nil, filled).Disabled(d.check != "" && !d.acknowledged).Clicked() {
				d.open = false
				d.accept()
			}
		})
	})
	if !d.open {
		s.pendingAction = nil
	}
}

func modalStyle(c *ui.Context, back, panel ui.Element, width float32) {
	t := c.Theme()
	w, _ := c.Size()
	pad, gap := float32(24), float32(16)
	if w < 520 {
		pad, gap = 16, 12
	}
	back.Background(ui.RGBA(4, 14, 33, .33))
	panel.Width(min(width, w-24)).MaxHeightPercent(96).Padding(pad).Gap(gap).Radius(radiusDialog).
		Background(t.Surface).Shadow(0, 8, 32, 0, ui.RGBA(0, 9, 25, .14))
}
