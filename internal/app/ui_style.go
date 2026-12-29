package app

import (
	"fmt"
	"log"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"local/lecturewave/resources"
)

// The inset of a grouped control is 4, so its buttons have radius 12 - 4.
const (
	radiusTag     = 6
	radiusControl = 8
	radiusGroup   = 12
	radiusPanel   = 16
	radiusDialog  = 20
	actionIcon    = 16
)

func deskMargin(width float32) float32 {
	switch {
	case width < 480:
		return 12
	case width < 760:
		return 16
	case width < 1024:
		return 24
	case width < 1280:
		return 32
	default:
		return 48
	}
}

func deskWidth(w float32) float32 {
	return min(1392, w-2*deskMargin(w))
}

func scrollHint(c *ui.Context, container ui.Element, side float32) ui.Element {
	return container.KeepScrollbars(true).
		ScrollbarStyle(ui.ScrollbarStyle{ThumbWidth: 4, Thumb: c.Theme().TextMuted.Alpha(.42)}).
		ScrollbarInsets(4, side, 4, side)
}

// Portrait windows have room below the content, not beside it.
func stackPanels(w, h float32) bool {
	return w < 760 || (w < 1024 && h > w*1.15)
}

func loadPrint(name string) func() *ui.Bitmap {
	return sync.OnceValue(func() *ui.Bitmap {
		data, err := resources.ReadArtwork(name)
		var art *ui.Bitmap
		if err == nil {
			art, err = ui.DecodeBitmap(data)
		}
		if err != nil {
			log.Printf("无法载入插画 %s：%v", name, err)
			return nil
		}
		return art
	})
}

var dayPrint = loadPrint("dawn.png")
var nightPrint = loadPrint("nocturne.png")

func seaPrint(c *ui.Context, x, y float32) {
	print := dayPrint
	if c.Theme().Dark {
		print = nightPrint
	}
	if art := print(); art != nil {
		ui.Image(c, art).Absolute().Fill().Fit(ui.Cover).ObjectPosition(x, y).
			AccessHidden(true).IgnoreInput(true)
	}
}

func inkTheme(dark bool, prefs ui.Preferences) *ui.Theme {
	t := ui.LightTheme().WithAccent(ui.Hex("#174f9b"))
	t.Background = ui.Hex("#f8f8f6")
	t.Surface = ui.Hex("#ffffff")
	t.SurfaceHover = ui.Hex("#eef1f4")
	t.SurfacePressed = ui.Hex("#e0e8f4")
	t.Border = ui.Hex("#dae0e6")
	t.Text = ui.Hex("#14253c")
	t.TextMuted = ui.Hex("#58687c")
	t.Success = ui.Hex("#137862")
	t.Warning = ui.Hex("#b35417")
	t.Danger = ui.Hex("#b94336")
	if dark {
		t = ui.DarkTheme().WithAccent(ui.Hex("#8abaff"))
		t.Background = ui.Hex("#0d1421")
		t.Surface = ui.Hex("#162132")
		t.SurfaceHover = ui.Hex("#1f2e44")
		t.SurfacePressed = ui.Hex("#283e5d")
		t.Border = ui.Hex("#304056")
		t.Text = ui.Hex("#f3f6fc")
		t.TextMuted = ui.Hex("#a0b1c8")
		t.Success = ui.Hex("#71d2ba")
		t.Warning = ui.Hex("#ffb675")
		t.Danger = ui.Hex("#ff9589")
	}
	t.FontSize = 14
	t.Radius = radiusControl
	t.Focus = t.Accent.Alpha(.82)
	t.FocusRingWidth = 1.75
	t.FocusRingOffset = 2
	t.TooltipDelay = 480 * time.Millisecond
	prefs.Accent = ui.Transparent
	return t.WithPreferences(prefs)
}

func ink(c *ui.Context, value string, size float32, weight int, color ui.Color) ui.Element {
	return ui.Text(c, value).FontSize(size).FontWeight(weight).TextColor(color)
}

func quiet(c *ui.Context, value string) ui.Element {
	return ink(c, value, 13, 400, c.Theme().TextMuted)
}

func number(c *ui.Context, value string, size float32, color ui.Color) ui.Element {
	return ink(c, value, size, 500, color).FontFeatures("tnum").SingleLine()
}

func heading(c *ui.Context, title string) ui.Element {
	return ink(c, title, 19, 650, c.Theme().Text).SingleLine().Role(ui.RoleHeading)
}

func rule(c *ui.Context) {
	ui.Box(c).Height(1).Shrink(0).Background(c.Theme().Border.Alpha(.67))
}

func dot(c *ui.Context, color ui.Color) {
	ui.Box(c).Size(7, 7).Radius(4).Background(color)
}

var hoverMotion = ui.ElementTransition{Colors: true, Duration: 125 * time.Millisecond}
var enterMotion = ui.ElementTransition{Enter: &ui.Motion{Y: 5, Opacity: .88}, Duration: 165 * time.Millisecond}

type buttonLook int

const (
	plain buttonLook = iota
	link
	outlined
	filled
	destructive
	soft
)

func action(c *ui.Context, label string, symbol *ui.SVG, style buttonLook) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Label(label).Role(ui.RoleButton).Height(36).Radius(radiusControl).Gap(8).PaddingX(12)
	fg, bg, over := t.Text, ui.Transparent, t.SurfaceHover
	switch style {
	case filled:
		fg, bg, over = t.AccentText, t.Accent, t.AccentHover
	case soft:
		fg, bg, over = t.Accent, t.Surface.Mix(t.Accent, .085), t.Surface.Mix(t.Accent, .15)
	case outlined:
		b.Border(1, t.Border)
		bg = t.Surface
	case link:
		fg, over = t.Accent, t.Accent.Alpha(.08)
		b.PaddingX(8)
	case destructive:
		fg, over = t.Danger, t.Danger.Alpha(.08)
	case plain:
		fg = t.TextMuted
		b.PaddingX(8)
	}
	if b.Pressed() {
		bg = over.Mix(fg, .095)
	} else if b.Hovered() {
		bg = over
	}
	return b.TextColor(fg).FontSize(14).FontWeight(500).Background(bg).Transition(hoverMotion).Children(func() {
		if symbol != nil {
			ui.Icon(c, symbol).FontSize(actionIcon)
		}
		if label != "" {
			ui.Text(c, label).SingleLine()
		}
	})
}

func tool(c *ui.Context, label string, symbol *ui.SVG) ui.Element {
	return action(c, "", symbol, plain).Label(label).Tooltip(label).Size(32, 32).Padding(0)
}

// Keep the native radio group and keyboard behavior. A checkmark remains
// visible when the theme or display makes selected colors hard to distinguish.
func choices(c *ui.Context, selected *int, labels ...string) ui.Element {
	t := c.Theme()
	parts := ui.SegmentedBase(c, selected, len(labels))
	parts.Track.Padding(4).Gap(4).Radius(radiusGroup).Background(t.Text.Alpha(.06)).Children(func() {
		for i, label := range labels {
			part := parts.Segment(i).Label(label).Height(32).Gap(4).Radius(radiusControl).Center()
			color := t.TextMuted
			if i == *selected {
				part.Background(t.Surface)
				color = t.Accent
			} else if part.Hovered() {
				part.Background(t.SurfaceHover)
			}
			part.Children(func() {
				if i == *selected {
					ui.Icon(c, iCheck).FontSize(14).TextColor(color)
				}
				ink(c, label, 13, 540, color).SingleLine()
			})
		}
	})
	return parts.Track
}

func textBox(e ui.Element, t *ui.Theme) ui.Element {
	outline := t.Border
	if e.Focused() || e.FocusWithin() {
		outline = t.Accent
	} else if e.Hovered() {
		outline = t.Border.Mix(t.Text, .25)
	}
	return e.Background(t.Surface).Border(1, outline).Radius(radiusControl).FontSize(14).Padding(8, 12).
		FocusRingOffset(1).FocusRingColor(t.Accent.Alpha(.2)).Transition(hoverMotion)
}

func shortcut(keys string) string {
	if runtime.GOOS == "darwin" {
		return "⌘" + keys
	}
	return "Ctrl+" + strings.ReplaceAll(keys, "⇧", "Shift+")
}

func displaySize(n int64) string {
	if n >= 1<<30 {
		return fmt.Sprintf("%.2f GiB", float64(n)/(1<<30))
	}
	if n >= 1<<20 {
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KiB", max(1, (n+512)/1024))
}

func displayDuration(seconds float64) string {
	if seconds <= 0 {
		return "—"
	}
	n := int(seconds)
	if n >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	return fmt.Sprintf("%02d:%02d", n/60, n%60)
}

func lineIcon(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="` + path + `"/></svg>`))
}

var (
	brand     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 40"><circle cx="25.7" cy="11.4" r="8.5" fill="#ff682e"/><path d="M3 17Q11 11 19 17T36 17 M3 25Q11 19 19 25T36 25 M3 33Q11 27 19 33T36 33" fill="none" stroke="currentColor" stroke-linecap="round" stroke-width="4.3"/></svg>`))
	iWave     = lineIcon("M2 10v4m4-8v12m4-15v18m4-13v8m4-11v14m4-9v4")
	iLibrary  = lineIcon("M4 4h4v16H4z M12 4v16m4-15 4 14")
	iSettings = lineIcon("M9 4 10 2h4l1 2 2 1 2.3-.1 2 3.5L20 10v4l1.3 1.6-2 3.5L17 19l-2 1-1 2h-4l-1-2-2-1-2.3.1-2-3.5L4 14v-4L2.7 8.4l2-3.5L7 5z M15.5 12a3.5 3.5 0 1 1-7 0 3.5 3.5 0 1 1 7 0")
	iMoon     = lineIcon("M20.8 13.2A9 9 0 0 1 10.7 3.1a9 9 0 1 0 10.1 10.1Z")
	iSun      = lineIcon("M17 12A5 5 0 1 1 7 12a5 5 0 1 1 10 0 M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5")
	iFolder   = lineIcon("M2.5 18V6a2 2 0 0 1 2-2h5l2 2.5h8a2 2 0 0 1 2 2V18a2 2 0 0 1-2 2h-15a2 2 0 0 1-2-2Z M3 10h18")
	iPlus     = lineIcon("M5 12h14 M12 5v14")
	iClose    = lineIcon("M6 6l12 12M6 18 18 6")
	iBack     = lineIcon("M10 5l-7 7 7 7 M4 12h17")
	iReview   = lineIcon("M5 3h10l4 4v5M5 3a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h6M8 9h6m-6 4h4m1 5 3 3 6-7")
	iArrow    = lineIcon("M14 5l7 7-7 7M3 12h17")
	iExternal = lineIcon("M14 3h7v7M21 3 11 13M10 5H5a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-5")
	iNext     = lineIcon("M9 5l7 7-7 7")
	iUp       = lineIcon("M5 15l7-7 7 7")
	iDown     = lineIcon("M5 9l7 7 7-7")
	iDownload = lineIcon("M4 15v3a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3M12 3v12m-5-5 5 5 5-5")
	iImport   = lineIcon("M4 15v3a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3M12 15V3m-5 5 5-5 5 5")
	iAudio    = lineIcon("M8 17V6l12-3v12M8 9l12-3 M8 17a3 3 0 1 1-6 0 3 3 0 0 1 6 0M20 15a3 3 0 1 1-6 0 3 3 0 0 1 6 0")
	iVideo    = lineIcon("M2 6a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2z M10 8.5v7L16 12z")
	iDoc      = lineIcon("M5 4a2 2 0 0 1 2-2h7l5 5v13a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2zM13 2v6h6M9 12h6m-6 4h5")
	iSpark    = lineIcon("M10 4C9 10 8 11 2 12c6 1 7 2 8 8 1-6 2-7 8-8-6-1-7-2-8-8Z M19 2v6m-3-3h6M19 17v4m-2-2h4")
	iCopy     = lineIcon("M8 10a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2h-9a2 2 0 0 1-2-2zM4 16a2 2 0 0 1-1-2V5a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2")
	iLock     = lineIcon("M5 10h14a1 1 0 0 1 1 1v9a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1v-9a1 1 0 0 1 1-1ZM8 10V7a4 4 0 0 1 8 0v3M12 14v3")
	iCheck    = lineIcon("M4 12l5 5L20 6")
	iRetry    = lineIcon("M3 5v6h6M3 11a9 9 0 1 1 2 7")
	iStop     = lineIcon("M7 7h10v10H7z M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0")
	iInfo     = lineIcon("M12 16v-5m0-3.5v-.1M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0")
	iBook     = lineIcon("M3 4q5-2 9 1v16q-4-3-9-1Z M21 4q-5-2-9 1v16q4-3 9-1Z")
	iClock    = lineIcon("M12 6v6l4 2M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0")
)
