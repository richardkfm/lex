package main

import (
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lex/internal/rex"
)

const (
	gap       = 8  // between panes, and around them
	titleH    = 44 // the title bar
	cardR     = 6  // the panes' corners, as Breeze rounds them
	headerH   = 33 // the panes' headers
	activeFor = 1500 * time.Millisecond
)

// view makes the window's elements, once, which then follow the state
// (reactive.go).
func (a *App) view() {
	c := ui.Current()
	a.start(c)
	a.uiTheme(c)
	c.Root().Style(s.Background(func() s.Color { return a.k().bg }))
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill))
	// The background image shows through the title bar and the gaps, and
	// faintly through the panes, dimmed toward black, or in a light theme
	// toward its own color.
	root.Draw(func(p *ui.Painter, r ui.Rect) {
		bg := a.background()
		if bg == nil || bg.bmp == nil {
			return
		}
		dim := s.RGBA(0, 0, 0, prefs.backgroundDim())
		if !p.Theme().Dark {
			dim = colorsFor(false).bg.Alpha(prefs.backgroundDim())
		}
		drawBackdrop(p, r, bg, prefs.backgroundFit())
		p.Fill(r, dim, 0)
	})
	ui.Effect(func() {
		a.k()
		root.Repaint()
	})
	root.Children(func() {
		a.titleBar(c)
		panes := ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(0, gap, gap, gap))
		// The tab going goes the other way of the one coming.
		panes.ChildExit(s.Dynamic(func() s.Attr {
			a.watch()
			if !prefs.Animate {
				return s.Of()
			}
			a.followTab()
			return tabExitFor(a.tabDir)
		}))
		panes.Children(func() {
			ui.For(func() []*Tab {
				a.watch()
				a.followTab()
				if t := a.tab(); t != nil {
					return []*Tab{t}
				}
				return nil
			}, func(t *Tab) int { return t.ID }, a.tabContent)
		})
	})
	ui.Show(func() bool { a.watch(); return a.err != "" }, a.errorBanner)
	ui.Show(func() bool { a.watch(); return a.err == "" && a.keyOffer() != "" }, a.keyBanner)
	ui.Show(func() bool { a.watch(); return a.err == "" && a.keyOffer() == "" && a.updateOffer() != "" }, a.updateBanner)
	ui.Show(func() bool {
		a.watch()
		return a.err == "" && a.keyOffer() == "" && a.updateOffer() == "" && a.skillOffer() != ""
	}, a.skillBanner)
	// A host that dropped while the user was away logs in as its tab
	// shows (autoLogin).
	ui.Watch(func() int {
		a.watch()
		if t := a.tab(); t != nil {
			return t.ID
		}
		return 0
	}, func(int, int) { a.autoLogin() })
	a.shortcuts()
	a.palette()
	// The window's title, which the Window menu and Mission Control show,
	// is the active tab's.
	ui.Watch(func() string {
		a.watch()
		t := a.tab()
		if t == nil {
			return "Lex"
		}
		name, detail := t.label()
		return strings.TrimSpace(name + " " + detail)
	}, func(title, _ string) {
		a.title = title
		if a.win != nil {
			a.win.SetTitle(title)
		}
	})
}

// overImage returns a face of color col, translucent as the panes are
// over the background image when the window shows one.
func (a *App) overImage(col s.Color) s.Color {
	if a.bgShown {
		return col.Alpha(prefs.paneOpacity())
	}
	return col
}

// uiTheme gives MyGo's own widgets, as the settings' sliders and the
// inputs, the theme's accent and text, and the window's text the font the
// settings chose, in a light theme and a dark one, of which the window
// shows the system's.
func (a *App) uiTheme(c *ui.Context) {
	themed := func(base *ui.Theme, k *colors) *ui.Theme {
		t := *base
		t.Accent, t.AccentHover, t.AccentPressed, t.AccentText = k.accent, k.accent, k.accent.Alpha(0.85), k.onAccent
		t.InactiveAccent = k.accent
		t.Text, t.TextMuted = k.text, k.textMuted
		t.Selection = k.accent.Alpha(0.3)
		if prefs.UIFont != "" {
			t.Font = prefs.UIFont
		}
		return &t
	}
	ui.Watch(func() string {
		a.watch()
		return prefs.themeFor(false).id + "|" + prefs.themeFor(true).id + "|" + prefs.UIFont
	}, func(string, string) {
		c.SetThemes(themed(ui.LightTheme(), colorsFor(false)), themed(ui.DarkTheme(), colorsFor(true)))
	})
}

// ownControls tells that the title bar draws the window's controls: on
// Windows, whose own would look like none of the rest of it, and on Linux,
// where GTK's take more room than their buttons need. GTK 3 puts its
// buttons in a header bar that also reserves room for a title of at least
// five characters, which stays empty, so Lex's buttons would sit about 90
// pixels to the left of them.
var ownControls = runtime.GOOS == "windows" || runtime.GOOS == "linux"

// titleBar draws the title bar under the window's controls: the host,
// the tabs, and the buttons of the command palette, a new tab and the
// settings.
func (a *App) titleBar(c *ui.Context) {
	bar := c.TitleBar()
	// The title bar has no face of its own: it is the window's, as the
	// gaps between panes are, and over a background image shows it as
	// they do, dimmed as the settings ask.
	row := ui.Row().Style(s.Height(titleH), s.Gap(14), s.Align(s.Center),
		s.Padding(func() s.Edges {
			b := bar.Get()
			left := b.Left
			if left == 0 {
				left = 12 // in full screen, or beside no controls
			} else {
				left += 14
			}
			return s.Pad(0, max(b.Right, 10), 0, left)
		})).DragWindow()
	row.Children(func() {
		a.hostChip()
		a.tabStrip()
		// The title bar between the tabs and the buttons, which drags the
		// window, and a double click on which zooms it.
		ui.Spacer().Style(s.MinWidth(titleFree - 14))
		ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			a.iconButton("quickopen", "Command Palette", 30, 16).Tooltip(tip("Command Palette", &cmdPalette)).
				OnClick(a.act(a.openPalette))
			a.iconButton("list-add", "New Tab", 30, 16).Tooltip(tip("New Tab", &cmdNewTab)).
				OnClick(a.act(func() { a.newTabHere() }))
			a.settingsButton()
		})
		if ownControls {
			a.windowControls(c)
		}
	})
}

// windowControls draws the buttons that minimize, maximize and close the
// window, when it has none of its own: they are the title bar's other
// buttons, and close's face turns red under the pointer.
func (a *App) windowControls(c *ui.Context) {
	// Maximizing and going full screen change the window's size.
	maximized := func() bool { c.Size().Get(); return a.win != nil && a.win.IsMaximized() }
	ui.Show(func() bool { c.Size().Get(); return a.win != nil && !a.win.IsFullScreen() }, func() {
		ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Box().Style(s.Width(1), s.Height(16), s.Margin(0, 6), s.Background(func() s.Color { return a.k().sep }))
			a.iconButton("window-minimize", "Minimize", 30, 16).Tooltip("Minimize").OnClick(func() { a.win.Minimize() })
			a.iconButton(func() string {
				if maximized() {
					return "window-restore"
				}
				return "window-maximize"
			}, "Maximize", 30, 16).Tooltip(func() string {
				if maximized() {
					return "Restore"
				}
				return "Maximize"
			}).OnClick(func() {
				if a.win.IsMaximized() {
					a.win.Unmaximize()
				} else {
					a.win.Maximize()
				}
			})
			b := ui.Box().Group().Style(s.Width(30), s.Height(30), s.Align(s.Center), s.Justify(s.Center), s.Radius(buttonR),
				s.Cursor(s.CursorPointer), buttonFade, s.Dynamic(func() s.Attr {
					k := a.k()
					return s.Of(s.Hover(s.Background(k.danger)), s.Pressed(s.Background(k.danger.Alpha(0.8))))
				})).Role(ui.RoleButton).Label("Close").Tooltip("Close")
			b.Children(func() {
				ui.Icon(icon("window-close")).Style(s.Width(16), s.Height(16), s.Dynamic(func() s.Attr {
					k := a.k()
					return s.Of(s.TextColor(k.iconMuted), s.GroupHover(s.TextColor(k.bg)))
				}))
			})
			b.OnClick(func() { a.win.Close() })
		})
	})
}

// buttonR rounds the buttons' faces.
const buttonR = 5

// buttonFade fades the buttons' faces in and out.
var buttonFade = ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}})

// tip is the tooltip of a button that runs a command: its label and its
// keys.
func tip(label string, cmd *command) string {
	if cmd.Keys == "" {
		return label
	}
	return label + "  " + cmd.Keys
}

// iconButton is a borderless button of an icon, the name of one or a
// function giving it, with a face on hover; label names it for screen
// readers.
func (a *App) iconButton(name any, label string, size, iconSize float32) ui.Element {
	b := ui.Box().Group().Style(s.Width(size), s.Height(size), s.Align(s.Center), s.Justify(s.Center),
		s.Radius(min(buttonR, size/4)), s.Cursor(s.CursorPointer), buttonFade, a.buttonFace()).
		Role(ui.RoleButton).Label(label)
	b.Children(func() {
		var svg func() *ui.SVG
		switch n := name.(type) {
		case string:
			svg = func() *ui.SVG { return icon(n) }
		case func() string:
			svg = func() *ui.SVG { return icon(n()) }
		}
		ui.Icon(svg).Style(s.Width(iconSize), s.Height(iconSize), a.glyphColor())
	})
	return b
}

// buttonFace is the face of a borderless button: one of the second color
// under the pointer, darker as it is pressed.
func (a *App) buttonFace() s.Attr {
	return s.Dynamic(func() s.Attr {
		k := a.k()
		return s.Of(s.Hover(s.Background(k.hover)), s.Pressed(s.Background(k.pressed)))
	})
}

// glyphColor is the color of a borderless button's glyph: muted, and the
// text's as the pointer is over the button.
func (a *App) glyphColor() s.Attr {
	return s.Dynamic(func() s.Attr {
		k := a.k()
		return s.Of(s.TextColor(k.iconMuted), s.GroupHover(s.TextColor(k.text)))
	})
}

// tabContent lays out the panes of a tab, or the one zoomed, in a box of
// the tab's own. Every pane is a child of that box, placed by its share of
// it (cells), and so is every divider, rather than nested in boxes of
// their splits: splitting, closing and zooming then move panes among the
// same siblings, which the settings can animate (motion.go). The box
// keeps the tab's panes when another tab is chosen, so that the tab going
// and the one coming slide past each other.
func (a *App) tabContent(t *Tab) {
	box := ui.Box().Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Dynamic(func() s.Attr {
		a.watch()
		if !prefs.Animate {
			return s.Of()
		}
		a.followTab()
		return tabMotion(a.tabDir)
	}))
	box.Children(func() {
		ui.For(func() []*Pane {
			a.watch()
			if t.Zoom != nil {
				return []*Pane{t.Zoom}
			}
			return t.panes()
		}, func(p *Pane) int { return p.ID }, func(p *Pane) { a.paneCard(t, p) })
		ui.For(func() []*Node {
			a.watch()
			if t.Zoom != nil {
				return nil
			}
			return t.Root.splits()
		}, func(n *Node) int { return n.ID }, func(n *Node) { a.divider(t, n, box) })
	})
}

// splits returns the node's splits, left to right and top to bottom.
func (n *Node) splits() []*Node {
	if n == nil || n.Pane != nil {
		return nil
	}
	return append(append(n.A.splits(), n), n.B.splits()...)
}

// cell is where a pane or a split goes in its tab's box: x, y, w and h are
// shares of the box, and in tells, from the top clockwise, which of its
// sides border another pane, from which half the gap between them keeps it.
type cell struct {
	x, y, w, h float32
	in         [4]bool
}

// full is the whole of a tab's box.
var full = cell{w: 1, h: 1}

// layout gives each pane of the node its cell, within r, and each split
// its own, left to right and top to bottom.
func (n *Node) layout(r cell, pane func(*Pane, cell), split func(*Node, cell)) {
	if n.Pane != nil {
		pane(n.Pane, r)
		return
	}
	a, b := r, r
	if n.Vertical {
		a.h = r.h * n.Ratio
		b.y, b.h = r.y+a.h, r.h-a.h
		a.in[2], b.in[0] = true, true
	} else {
		a.w = r.w * n.Ratio
		b.x, b.w = r.x+a.w, r.w-a.w
		a.in[1], b.in[3] = true, true
	}
	n.A.layout(a, pane, split)
	split(n, r)
	n.B.layout(b, pane, split)
}

// cellOf returns the cell of a pane of the tab, or of a split, as the tab
// is now.
func (t *Tab) cellOf(p *Pane, n *Node) cell {
	if t.Zoom != nil {
		return full
	}
	var out cell
	t.Root.layout(full, func(q *Pane, r cell) {
		if q == p {
			out = r
		}
	}, func(m *Node, r cell) {
		if m == n {
			out = r
		}
	})
	return out
}

// place puts an element at its cell in the tab's box.
func place(r cell) s.Attr {
	const half = gap / 2
	var m [4]float32
	for i, in := range r.in {
		if in {
			m[i] = half
		}
	}
	return s.Of(s.Position(s.Absolute),
		s.Left(s.Percent(r.x*100)), s.Top(s.Percent(r.y*100)),
		s.Right(s.Percent(max(1-r.x-r.w, 0)*100)), s.Bottom(s.Percent(max(1-r.y-r.h, 0)*100)),
		s.Margin(m[0], m[1], m[2], m[3]))
}

// divider draws the gap between the two sides of a split, which drags
// to share the room between them, in the tab's box.
func (a *App) divider(t *Tab, n *Node, box ui.Element) {
	const half = gap / 2
	hovered, dragging := ui.NewSignal(false), ui.NewSignal(false)
	div := ui.Box().Role(ui.RoleSplitter).Label("Divider").Style(s.Dynamic(func() s.Attr {
		a.watch()
		r := t.cellOf(nil, n)
		// Along the split, the divider spans the split's cell; across it,
		// the gap at the line between the sides.
		var top, bottom, left, right float32
		if r.in[0] {
			top = half
		}
		if r.in[2] {
			bottom = half
		}
		if r.in[3] {
			left = half
		}
		if r.in[1] {
			right = half
		}
		var at s.Attr
		if n.Vertical {
			y := r.y + r.h*n.Ratio
			at = s.Of(s.Left(s.Percent(r.x*100)), s.Right(s.Percent(max(1-r.x-r.w, 0)*100)),
				s.Top(s.Percent(y*100)), s.Bottom(s.Percent(max(1-y, 0)*100)),
				s.Margin(-half, right, -half, left), s.Cursor(s.CursorResizeRow))
		} else {
			x := r.x + r.w*n.Ratio
			at = s.Of(s.Left(s.Percent(x*100)), s.Right(s.Percent(max(1-x, 0)*100)),
				s.Top(s.Percent(r.y*100)), s.Bottom(s.Percent(max(1-r.y-r.h, 0)*100)),
				s.Margin(top, -half, bottom, -half), s.Cursor(s.CursorResizeColumn))
		}
		if a.panesMove() {
			return s.Of(s.Position(s.Absolute), at, dividerMotion)
		}
		return s.Of(s.Position(s.Absolute), at)
	}))
	// Dragged, the divider shares the room of its split's cell, as the
	// tab's box is now, as the pointer goes.
	var from ui.Point
	var ratio, total float32
	div.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			if ev.Clicks == 2 {
				n.Ratio = 0.5
				a.changed()
				return
			}
			r, size := t.cellOf(nil, n), box.LayoutBounds()
			from, ratio, total = ev.Window, n.Ratio, size.W*r.w
			if n.Vertical {
				total = size.H * r.h
			}
			dragging.Set(true)
			a.draggingSignal().Set(true)
		case ui.PointerMove:
			if !dragging.Peek() || total <= 0 {
				return
			}
			d := ev.Window.X - from.X
			if n.Vertical {
				d = ev.Window.Y - from.Y
			}
			n.Ratio = min(max(ratio+d/total, 0.08), 0.92)
			a.changed()
		case ui.PointerRelease, ui.PointerCancel:
			dragging.Set(false)
			a.draggingSignal().Set(false)
		}
	})
	div.OnHover(func(in bool) { hovered.Set(in) })
	// The divider under the pointer is a line along the gap, in the
	// second color, and in the accent while it moves.
	div.Draw(func(p *ui.Painter, r ui.Rect) {
		if !hovered.Peek() && !dragging.Peek() {
			return
		}
		k := colorsFor(p.Theme().Dark)
		col := k.hover.Alpha(0.6)
		if dragging.Peek() {
			col = k.accent.Alpha(0.7)
		}
		if n.Vertical {
			p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H/2 - 1, W: r.W, H: 2}, col, 1)
		} else {
			p.Fill(ui.Rect{X: r.X + r.W/2 - 1, Y: r.Y, W: 2, H: r.H}, col, 1)
		}
	})
	ui.Effect(func() {
		hovered.Get()
		dragging.Get()
		div.Repaint()
	})
}

// paneCard draws a pane at its cell of the tab's box: a flat card with a
// header over its terminal, in a hairline rim, brighter round the focused
// pane, whose glyph in the header takes the accent. While the settings
// animate panes, it moves to its cell (paneMotion).
func (a *App) paneCard(t *Tab, p *Pane) {
	c := ui.Current()
	// A pane coming in, as the new side of a split or the others of a
	// zoom undone, shows under the panes moving to make room for it, which
	// uncover it as it fades in.
	under := ui.NewSignal(prefs.Animate)
	if prefs.Animate {
		cancel := c.After(paneDuration, func() { under.Set(false) })
		ui.OnCleanup(cancel)
	}
	hovered := ui.NewSignal(false)
	card := ui.Column().Style(s.Radius(cardR), s.Overflow(s.Clip), s.BorderWidth(1), s.Dynamic(func() s.Attr {
		k := a.k()
		focused := t.Focus == p
		border := k.cardBorder
		if focused {
			border = k.cardBorderFocused
		}
		// A pane of a kind to keep in mind takes its tint in its rim, and
		// as the settings ask, in its header and over its face.
		tn := p.tint(k)
		face := k.card
		if tn.on {
			border = tn.col.Alpha(0.5)
			if focused {
				border = tn.col.Alpha(0.85)
			}
			if tn.wash {
				face = mixColor(face, tn.col, map[bool]float32{true: 0.06, false: 0.05}[a.dark()])
			}
		}
		motion := paneStill
		if a.panesMove() {
			motion = paneMotion
		}
		z := 0
		if under.Get() {
			z = -1
		}
		return s.Of(place(t.cellOf(p, nil)), s.Background(a.overImage(face)), s.BorderColor(border), motion, s.ZIndex(z))
	}))
	p.card = card
	ui.OnCleanup(func() {
		if p.card == card {
			p.card = ui.Element{}
		}
	})
	// While the card moves, what it holds keeps the size it had, clipped
	// by the card or short of it, and takes the new one once the card is
	// there: the terminal would have its program redraw at each size on
	// the way, and a shell its prompt.
	inner := ui.NewSignal(ui.Size{})
	moving := card.Transitioning()
	ui.Watch(func() ui.Size {
		if moving.Get() {
			return ui.Size{Width: -1}
		}
		return card.Size().Get()
	}, func(z, _ ui.Size) {
		if z.Width > 2 && z.Height > 2 {
			p.inner = ui.Size{Width: z.Width - 2, Height: z.Height - 2} // within the rim
			inner.Set(p.inner)
		}
	})
	card.OnHover(func(in bool) { hovered.Set(in) })
	card.OnPress(func(down bool) {
		if down && t.Focus != p && !p.closed {
			t.setFocus(p)
			a.focusReq = p
			a.touch()
		}
	})
	card.Children(func() {
		ui.Column().Style(s.MinWidth(0), s.MinHeight(0), s.Dynamic(func() s.Attr {
			z := inner.Get()
			if z.Width <= 0 {
				return s.Grow(1)
			}
			return s.Of(s.Width(z.Width), s.Height(z.Height), s.NoShrink(true))
		})).Children(func() {
			a.paneHeader(t, p, hovered)
			body := ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Padding(0, 5, 6, 5))
			body.Children(func() {
				if p.anim != "" {
					a.animationView(t, p)
					return
				}
				ui.DynamicOn(func() *terminal.Terminal { a.watch(); return p.term }, func(term *terminal.Terminal) {
					if term == nil {
						return
					}
					tv := terminal.View(term).Style(s.Width(s.Fill), s.Height(s.Fill))
					a.focusable(t, p, tv)
				})
				a.findBar(t, p)
				a.resumeBar(p)
				a.uploadBar(p)
				a.hostOverlay(p)
			})
		})
	})
}

// focusable gives the pane's view the keyboard focus as the app asks
// (focusReq), and the pane the tab's focus as its view takes it.
func (a *App) focusable(t *Tab, p *Pane, view ui.Element) {
	// The terminal's view keeps its own OnFocus, which tells it it has the
	// focus (its cursor fills and blinks then): Lex follows the focus as it
	// changes, beside it.
	ui.Watch(view.Focused, func(in, _ bool) {
		if !in {
			return
		}
		p.attention = false
		if t.Focus != p {
			t.setFocus(p)
			a.changed()
			return
		}
		a.touch()
	})
	ui.Watch(func() bool {
		a.watch()
		return a.focusReq == p && a.tab() == t
	}, func(asked, _ bool) {
		if asked {
			view.Focus()
			a.focusReq = nil
		}
	})
}

// animationView plays a pane's animation, in place of a terminal. It
// takes the keyboard focus from the terminal that had it, as the pane
// takes the tab's, which that terminal would else take back.
func (a *App) animationView(t *Tab, p *Pane) {
	view := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(3), s.Overflow(s.Clip)).
		Focusable().FocusRing(false).Role(ui.RoleImage).
		Label(func() string { a.watch(); return animationOf(p.anim).name })
	view.Draw(func(pt *ui.Painter, r ui.Rect) {
		a.drawAnimation(pt, r, p, prefs.themeFor(pt.Theme().Dark))
	})
	a.focusable(t, p, view)
}

// paneHeader draws a pane's program, title and directory, its activity,
// and its buttons, which show while the pane has the focus or the
// pointer.
func (a *App) paneHeader(t *Tab, p *Pane, hovered *ui.Signal[bool]) {
	tn := func() tint { return p.tint(a.k()) }
	h := ui.Row().Style(s.Height(headerH), s.Padding(0, 8, 0, 12), s.Gap(7), s.Align(s.Center), s.MinWidth(0),
		s.Background(func() s.Color {
			if tn := tn(); tn.header {
				return tn.col.Alpha(map[bool]float32{true: 0.12, false: 0.10}[a.dark()])
			}
			return s.Transparent
		}))
	h.Draw(func(pt *ui.Painter, r ui.Rect) {
		if tn := p.tint(colorsFor(pt.Theme().Dark)); tn.header {
			pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, tn.col.Alpha(0.25), 0)
		}
	})
	ui.Effect(func() {
		tn()
		h.Repaint()
	})
	h.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind != ui.PointerPress || ev.Button != 0 || p.closed {
			return
		}
		t.setFocus(p)
		if ev.Clicks == 2 {
			a.toggleZoom()
			return
		}
		a.focusReq = p
		a.touch()
	})
	h.Children(func() {
		ui.Icon(func() *ui.SVG { a.watch(); return icon(paneProgram(p).Glyph) }).Style(s.Width(15), s.Height(15),
			s.TextColor(func() s.Color {
				k := a.k()
				if t.Focus == p {
					return k.accent
				}
				return k.iconMuted
			}))
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(5), s.Align(s.Center), s.Overflow(s.ClipX)).Children(func() {
			label := func() (string, string) { a.watch(); return p.label() }
			ui.Text(func() string { name, _ := label(); return name }).Style(s.FontSize(12.5), s.FontWeight(600),
				s.TextColor(func() s.Color { return a.k().text }), s.SingleLine(true), s.NoShrink(true), s.MaxWidth(s.Percent(80)))
			ui.Show(func() bool { _, detail := label(); return detail != "" }, func() {
				ui.Text(func() string { _, detail := label(); return detail }).Style(s.FontSize(12.5), s.FontWeight(500),
					s.TextColor(func() s.Color { return a.k().text.Alpha(0.86) }), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			})
			a.activityBadge(p)
		})
		ui.DynamicOn(func() tint {
			if tn := tn(); tn.header {
				return tn
			}
			return tint{}
		}, func(tn tint) {
			if tn.header {
				a.tintChip(tn)
			}
		})
		ui.Show(func() bool { a.watch(); return t.Focus == p || hovered.Get() }, func() {
			ui.Row().Style(s.Gap(1), s.Align(s.Center)).Children(func() {
				if p.anim != "" {
					// The animation before and after this one.
					a.glyphButton("‹", "Previous Animation").OnClick(a.act(func() { a.cycleAnimation(p, -1) }))
					a.glyphButton("›", "Next Animation").OnClick(a.act(func() { a.cycleAnimation(p, 1) }))
					ui.Box().Style(s.Width(1), s.Height(14), s.Margin(0, 4), s.Background(func() s.Color { return a.k().sep }))
				}
				a.iconButton("view-split-left-right", "Split Right", 26, 16).Tooltip(tip("Split Right", &cmdSplitRight)).
					OnClick(a.act(func() {
						t.setFocus(p)
						a.split(false)
					}))
				a.iconButton("view-split-top-bottom", "Split Down", 26, 16).Tooltip(tip("Split Down", &cmdSplitDown)).
					OnClick(a.act(func() {
						t.setFocus(p)
						a.split(true)
					}))
				a.iconButton(func() string {
					a.watch()
					if t.Zoom == p {
						return "view-restore"
					}
					return "view-fullscreen"
				}, "Zoom", 26, 16).Tooltip(func() string {
					a.watch()
					if t.Zoom == p {
						return tip("Unzoom", &cmdZoom)
					}
					return tip("Zoom", &cmdZoom)
				}).OnClick(a.act(func() {
					t.setFocus(p)
					a.toggleZoom()
				}))
				a.iconButton("window-close", "Close Pane", 26, 16).Tooltip(tip("Close Pane", &cmdClosePane)).
					OnClick(a.act(func() { a.closePane(p) }))
			})
		})
	})
}

// glyphButton is a borderless button of a character, as iconButton is of
// an icon; label names it for screen readers and its tooltip.
func (a *App) glyphButton(ch, label string) ui.Element {
	b := ui.Box().Group().Style(s.Width(22), s.Height(26), s.Align(s.Center), s.Justify(s.Center), s.Radius(buttonR),
		s.Cursor(s.CursorPointer), buttonFade, a.buttonFace()).Role(ui.RoleButton).Label(label).Tooltip(label)
	b.Children(func() {
		ui.Text(ch).Style(s.FontSize(17), s.FontWeight(500), a.glyphColor())
	})
	return b
}

// tintChip names the kind of a tinted pane in its header: a dot of its
// color and a word, in a pill of it.
func (a *App) tintChip(tn tint) {
	ui.Row().Style(s.Height(20), s.Padding(0, 8), s.Gap(5), s.Align(s.Center), s.Radius(10), s.NoShrink(true),
		s.Background(tn.col.Alpha(0.14)), s.BorderWidth(1), s.BorderColor(tn.col.Alpha(0.4))).Label(tn.chip).Children(func() {
		ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(tn.col))
		ui.Text(tn.chip).Style(s.FontSize(11), s.FontWeight(600), s.SingleLine(true),
			s.TextColor(func() s.Color { return a.k().text }))
	})
}

// status is what a pane is doing.
type status int

const (
	statusIdle      status = iota // a shell at its prompt
	statusRunning                 // a program printing
	statusQuiet                   // a program running quietly
	statusAttention               // done or ringing out of sight
	// What a program says of itself (rex.ProgramStatus).
	statusWorking
	statusDone
	statusFailed
	statusBlocked // it waits for the user
)

func (a *App) statusOf(p *Pane) status {
	st := p.reported()
	if st != nil {
		switch st.State {
		case rex.StateBlocked:
			return statusBlocked
		case rex.StateError:
			return statusFailed
		case rex.StateDone:
			return statusDone
		case rex.StateWorking:
			// Whatever rang or finished before, it needs nobody now.
			return statusWorking
		}
	}
	if p.attention {
		return statusAttention
	}
	if st != nil {
		return statusQuiet // idle, whatever it prints as the user types
	}
	if p.info.Idle || p.info.Program == "" || programOf(p.info.Program).Shell {
		return statusIdle
	}
	if p.busy {
		return statusRunning
	}
	return statusQuiet
}

// activityBadge shows what a pane does: a pulse while its program
// prints or says it works, a dot when it asks for attention, and a word
// when it says it is blocked, done or failed.
func (a *App) activityBadge(p *Pane) {
	type badge struct {
		st        status
		word, tip string
		dark      bool
	}
	ui.DynamicOn(func() badge {
		a.watch()
		word, tip := statusWords(p.reported())
		if p.info.Exited {
			word, tip = endedText(p.info)
		}
		return badge{a.statusOf(p), word, tip, a.dark()}
	}, func(b badge) {
		k := colorsFor(b.dark)
		if b.st == statusIdle && b.word != "" {
			a.statusChip(b.word, b.tip, k.textFaint) // it ended, and stays
			return
		}
		switch b.st {
		case statusBlocked, statusFailed, statusDone:
			a.statusChip(b.word, b.tip, statusColor(k, b.st))
		case statusWorking:
			activityDot(k.busy, 6).Tooltip(b.tip)
		case statusRunning:
			activityDot(k.busy, 6)
		case statusAttention:
			ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(k.attention), s.Margin(0, 0, 0, 2)).Tooltip("Needs attention")
		}
	})
}

// statusChip says in a pane's header what its program says of itself, in
// a pill of the state's color.
func (a *App) statusChip(word, tip string, col s.Color) {
	ui.Row().Style(s.Height(18), s.Padding(0, 7), s.Margin(0, 0, 0, 2), s.Align(s.Center), s.Radius(9), s.NoShrink(true),
		s.Background(col.Alpha(0.18)), s.BorderWidth(1), s.BorderColor(col.Alpha(0.55))).Label(tip).Tooltip(tip).Children(func() {
		ui.Text(word).Style(s.FontSize(11), s.FontWeight(600), s.SingleLine(true),
			s.TextColor(func() s.Color { return a.k().text }))
	})
}

// activityDot is the dot of a program printing: a solid dot in a soft
// halo. It does not animate, as drawing frames all along would cost more
// than it tells.
func activityDot(col s.Color, size float32) ui.Element {
	e := ui.Box().Style(s.Width(size+6), s.Height(size+6), s.Margin(0, 0, 0, 1)).Tooltip("Printing")
	e.Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		halo := size/2 + 2.5
		p.Fill(ui.Rect{X: cx - halo, Y: cy - halo, W: 2 * halo, H: 2 * halo}, col.Alpha(0.22), halo)
		p.Fill(ui.Rect{X: cx - size/2, Y: cy - size/2, W: size, H: size}, col, size/2)
	})
	return e
}

// errorBanner shows what went wrong with the server.
func (a *App) errorBanner() {
	ui.Overlay(func() {
		ui.Row().Style(s.Position(s.Absolute), s.Bottom(18), s.Left(0), s.Right(0), s.Justify(s.Center)).PassThrough(true).Children(func() {
			ui.Row().Style(s.Gap(10), s.Padding(8, 10, 8, 14), s.Radius(cardR), s.Align(s.Center), s.BorderWidth(1),
				s.Dynamic(func() s.Attr {
					k := a.k()
					return s.Of(s.Background(k.panel), s.BorderColor(k.panelBorder),
						s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: k.shadow}))
				})).Children(func() {
				ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(func() s.Color { return a.k().danger }))
				ui.Text(func() string { a.watch(); return a.err }).Style(s.FontSize(12.5), s.MaxWidth(520),
					s.TextColor(func() s.Color { return a.k().text }))
				a.iconButton("window-close", "Dismiss", 22, 14).OnClick(a.act(func() { a.err = "" }))
			})
		})
	})
}
