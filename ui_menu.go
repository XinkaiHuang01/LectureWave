package main

import (
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (s *studio) beginSearch() {
	if s.reader == nil {
		s.navigate(libraryPage)
	}
	s.focusSearch = true
}

func (s *studio) exportCurrent() {
	if r := s.reader; r != nil && len(r.rows) > 0 {
		s.openExport([]Job{r.job}, false)
	} else if r == nil && s.current == libraryPage && len(s.library.selected) > 0 {
		s.openExport(s.library.selectedJobs(), true)
	} else {
		s.say("请先打开或选择要导出的文稿")
	}
}

func (s *studio) shortcuts(c *ui.Context) {
	if s.modalOpen() {
		return
	}
	switch {
	case c.Shortcut(ui.Cmd, ui.KeyComma):
		s.openSettings()
	case c.Shortcut(ui.Cmd, ui.Key1), c.Shortcut(ui.Cmd, ui.KeyN):
		s.navigate(deskPage)
	case c.Shortcut(ui.Cmd, ui.Key2):
		s.navigate(libraryPage)
	case c.Shortcut(ui.Cmd, ui.KeyO):
		s.choose(false)
	case c.Shortcut(ui.Cmd|ui.Shift, ui.KeyO):
		s.choose(true)
	case c.Shortcut(ui.Cmd, ui.KeyF):
		s.beginSearch()
	case s.reader != nil && s.reader.listen.file.Path != "" && c.Shortcut(ui.Cmd, ui.KeyP):
		s.playOrPause(s.reader)
	case s.reader != nil && c.Shortcut(ui.Cmd, ui.KeyB):
		s.toggleMark(s.reader, s.reader.position())
	case c.Shortcut(ui.Cmd, ui.KeyE):
		s.exportCurrent()
	case c.Shortcut(ui.Cmd|ui.Shift, ui.KeyS):
		s.openSample()
	case s.reader != nil && (c.Shortcut(0, ui.KeyEscape) || c.Shortcut(ui.Cmd, ui.KeyBracketLeft)):
		s.navigate(s.current)
	case s.reader == nil && s.current == deskPage && c.Shortcut(ui.Cmd, ui.KeyEnter):
		s.start()
	}
}

// macOS sends menu accelerators to the menu bar. The native view handles
// the same keys when there is no system menu, including on Windows.
func (s *studio) installMenu() {
	if runtime.GOOS != "darwin" {
		return
	}
	item := func(label, key string, run func()) *mygo.MenuItem {
		return &mygo.MenuItem{Label: label, Accelerator: "CmdOrCtrl+" + key,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				s.post(func() {
					if !s.modalOpen() && s.desktop.app.ctx.Err() == nil {
						run()
					}
				})
			}}
	}
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout}, mygo.Separator(),
			item("连接设置…", ",", s.openSettings), mygo.Separator(),
			{Role: mygo.RoleServices}, mygo.Separator(),
			{Role: mygo.RoleHide}, {Role: mygo.RoleHideOthers}, {Role: mygo.RoleUnhide}, mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Label: "文件", Submenu: []*mygo.MenuItem{
			item("导入音视频…", "O", func() { s.choose(false) }),
			item("导入文件夹…", "Shift+O", func() { s.choose(true) }),
			mygo.Separator(),
			item("导出文稿…", "E", s.exportCurrent),
			mygo.Separator(), {Role: mygo.RoleClose},
		}},
		{Role: mygo.RoleEditMenu, Label: "编辑"},
		{Label: "显示", Submenu: []*mygo.MenuItem{
			item("转写台", "1", func() { s.navigate(deskPage) }),
			item("文稿库", "2", func() { s.navigate(libraryPage) }),
			item("查找", "F", s.beginSearch),
			mygo.Separator(), {Role: mygo.RoleToggleFullScreen},
		}},
		{Role: mygo.RoleWindowMenu, Label: "窗口"},
		{Role: mygo.RoleHelp, Label: "帮助", Submenu: []*mygo.MenuItem{
			item("打开示例文稿", "Shift+S", s.openSample),
		}},
	}))
}
