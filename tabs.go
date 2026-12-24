package main

import (
	"runtime"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	tabH     = 28
	tabMaxW  = 214
	tabMinW  = 120
	tileW    = 21
	tileH    = 16
	tileStep = 5 // how far each tile behind peeks out
	tabR     = 5 // the tabs' corners
)

// tabStrip draws the tabs, flat on the title bar, in a row as wide as they
// are, which shrinks with them when the title bar has no room for them all.
// The row is part of the title bar: the gaps between tabs drag the window.
func (a *App) tabStrip() {
	track := ui.Row().Style(s.Shrink(1), s.MinWidth(0), s.Height(tabH+4), s.Padding(2), s.Align(s.Center), s.Overflow(s.ClipX),
		s.Basis(func() s.Length {
			a.watch()
			total := float32(4 + max(len(a.tabs)-1, 0)) // the padding and separators
			for _, t := range a.tabs {
				total += tabWidth(t)
			}
			return s.Px(total)
		})).DragWindow().Role(ui.RoleTabList).Label("Tabs")
	track.Children(func() {
		ui.For(func() []*Tab { a.watch(); return slices.Clone(a.tabs) }, func(t *Tab) int { return t.ID }, a.tabItem)
	})
}

// tabWidth returns the width a tab takes when the title bar has room: its
// tiles and its label, the label faded out past tabMaxW, and room for its
// close button or its dot.
func tabWidth(t *Tab) float32 {
	name, detail := t.label()
	w := ui.ShapeRichText(tabLabel(name, detail, s.Color{}, s.Color{}), s.Attr{}, 0).Width
	tiles := float32(tileW + tileStep*min(len(t.panes())-1, 2) + 2)
	return min(max(6+tiles+9+w+9+18+10, tabMinW), tabMaxW)
}

// tabLabel is the label of a tab: the name and, fainter, the detail.
func tabLabel(name, detail string, nameColor, detailColor s.Color) []ui.Span {
	return []ui.Span{
		{Text: name, Style: s.Of(s.FontSize(13.5), s.FontWeight(500), s.TextColor(nameColor))},
		{Text: " " + detail, Style: s.Of(s.FontSize(13.5), s.FontWeight(400), s.TextColor(detailColor))},
	}
}

// titleFree is how much of the title bar the tabs leave free, after
// them, to drag the window by.
const titleFree = 56

// tabItem draws a tab, after a separator from the one before: the tiles
// of its panes' programs and its label.
func (a *App) tabItem(t *Tab) {
	index := func() int { a.watch(); return slices.Index(a.tabs, t) }
	active := func() bool { a.watch(); return a.tab() == t }
	ui.Show(func() bool { return index() > 0 }, func() {
		ui.Box().Style(s.Width(1), s.Height(16), s.NoShrink(true), s.Background(func() s.Color {
			k, i := a.k(), index()
			if i == a.active || i-1 == a.active {
				return s.Transparent
			}
			return k.sep
		}))
	})
	hovered, dragging, over := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false)
	e := ui.Row().Style(s.Height(tabH), s.Shrink(1), s.MinWidth(64), s.Padding(0, 10, 0, 5), s.Gap(9), s.Align(s.Center),
		s.Radius(tabR), s.Dynamic(func() s.Attr {
			k := a.k()
			st := s.Of(s.Basis(tabWidth(t)), tabItemMotion(prefs.Animate))
			// The active tab is patina's selection: a faint fill of the
			// accent in a thin edge of it.
			if a.tab() == t {
				st = s.Of(st, s.Background(k.selFill), s.BorderWidth(1), s.BorderColor(k.selEdge))
			} else {
				st = s.Of(st, s.Hover(s.Background(k.hover)))
			}
			if over.Get() {
				st = s.Of(st, s.BorderWidth(1.5), s.BorderColor(k.accent))
			}
			if dragging.Get() {
				st = s.Of(st, s.Opacity(0.4))
			}
			return st
		})).Role(ui.RoleTab).Checked(active).
		Label(func() string {
			a.watch()
			name, detail := t.label()
			if word := tabWord[a.tabStatus(t)]; word != "" {
				detail += ", " + word
			}
			return name + " " + detail
		})
	e.Drag(t).OnDragging(dragging.Set)
	e.OnDragOver(func(d *Tab, in bool) { over.Set(in && d != t) })
	e.OnDrop(func(d *Tab, _ ui.Point) {
		over.Set(false)
		if d != t {
			a.moveTab(d, slices.Index(a.tabs, t))
		}
	})
	e.OnClick(func() {
		if i := slices.Index(a.tabs, t); i >= 0 && a.tab() != t {
			a.selectTab(i)
		}
	})
	e.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 {
			a.selectTab(slices.Index(a.tabs, t))
			a.startRename()
		}
	})
	e.OnHover(hovered.Set)
	e.ContextMenu(func(m *ui.Menu) { a.tabMenu(m, t) })
	e.Children(func() {
		a.tiles(t)
		ui.Show(func() bool { a.watch(); return a.renaming == t }, func() {
			a.renameField(t)
		}, func() {
			label := ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(18))
			label.Draw(func(p *ui.Painter, r ui.Rect) {
				k := colorsFor(p.Theme().Dark)
				name, detail := t.label()
				nameColor := k.text
				if a.tab() != t {
					nameColor = k.textMuted
				}
				fadeText(p, r, name, detail, nameColor, k.textFaint)
			})
			ui.Effect(func() {
				a.k()
				label.Repaint()
			})
		})
		// The close button shows while the pointer is over the tab, and
		// else what the pane that needs the user most does.
		type mark struct {
			kind int
			dark bool
		}
		ui.DynamicOn(func() mark {
			a.watch()
			switch {
			case hovered.Get() && len(a.tabs) > 1:
				return mark{1, false}
			}
			switch st := a.tabStatus(t); st {
			case statusAttention:
				return mark{2, a.dark()}
			case statusRunning, statusWorking:
				return mark{3, a.dark()}
			case statusBlocked, statusFailed, statusDone:
				return mark{10 + int(st), a.dark()}
			}
			return mark{}
		}, func(m mark) {
			k := colorsFor(m.dark)
			switch m.kind {
			case 1:
				a.iconButton("window-close", "Close Tab", 18, 14).Tooltip("Close Tab").
					OnClick(a.act(func() { a.closeTab(t) }))
			case 2:
				ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(k.attention), s.Margin(0, 5, 0, 0))
			case 3:
				activityDot(k.busy, 5.5)
			case 10 + int(statusBlocked), 10 + int(statusFailed), 10 + int(statusDone):
				statusMark(k, status(m.kind-10)).Style(s.Margin(0, 2, 0, 0))
			}
		})
	})
}

// renameField edits the name of a tab in place: Enter or moving the focus
// away keeps it, Escape goes back, and an empty name follows the panes
// again.
func (a *App) renameField(t *Tab) {
	text := ui.NewSignal(t.Name)
	name, _ := t.label()
	focused := false
	done := func(keep bool) {
		if a.renaming != t {
			return
		}
		if keep {
			t.Name = strings.TrimSpace(text.Peek())
		}
		a.renaming = nil
		a.focusReq = t.Focus
		a.changed()
	}
	in := ui.TextInput(text).Placeholder(name).OnSubmit(func() { done(true) }).AutoFocus()
	in.Style(s.Grow(1), s.MinWidth(0), s.Height(22), s.FontSize(13))
	in.OnShortcut(0, ui.KeyEscape, func() { done(false) })
	in.OnFocus(func(on bool) {
		if on {
			focused = true
		} else if focused {
			done(true) // the focus went elsewhere
		}
	})
}

// tabStatus is the status of the pane of a tab that needs the user most.
func (a *App) tabStatus(t *Tab) status {
	most := statusIdle
	for _, p := range t.panes() {
		if st := a.statusOf(p); urgency[st] > urgency[most] {
			most = st
		}
	}
	return most
}

func (a *App) moveTab(t *Tab, to int) {
	from := slices.Index(a.tabs, t)
	if from < 0 || to == from {
		return
	}
	activeTab := a.tab()
	a.tabs = slices.Delete(a.tabs, from, from+1)
	a.tabs = slices.Insert(a.tabs, min(to, len(a.tabs)), t)
	a.active = slices.Index(a.tabs, activeTab)
	a.changed()
}

func (a *App) tabMenu(m *ui.Menu, t *Tab) {
	m.Item("Rename Tab…").OnClick(a.act(func() {
		a.selectTab(slices.Index(a.tabs, t))
		a.startRename()
	}))
	if t.Name != "" {
		m.Item("Reset Name").OnClick(a.act(func() {
			t.Name = ""
			a.changed()
		}))
	}
	m.Separator()
	i := slices.Index(a.tabs, t)
	m.Item("Move Left").Disabled(i <= 0).OnClick(func() { a.moveTab(t, slices.Index(a.tabs, t)-1) })
	m.Item("Move Right").Disabled(i >= len(a.tabs)-1).OnClick(func() { a.moveTab(t, slices.Index(a.tabs, t)+1) })
	m.Separator()
	mods, key := ui.Cmd, ui.KeyT
	if runtime.GOOS != "darwin" {
		mods, key = cmdNewTab.Other.Mods, cmdNewTab.Other.Key
	}
	m.Item("New Tab").Shortcut(mods, key).OnClick(func() { a.newTabHere() })
	m.Item("Close Tab").OnClick(func() { a.closeTab(t) })
	m.Item("Close Other Tabs").Disabled(len(a.tabs) < 2).OnClick(func() {
		for _, o := range slices.Clone(a.tabs) {
			if o != t {
				a.closeTab(o)
			}
		}
	})
}

// tiles draws the tiles of a tab's programs: the focused pane's in front,
// the others peeking out behind it.
func (a *App) tiles(t *Tab) {
	back := func() []*Pane {
		var back []*Pane
		for _, p := range t.panes() {
			if p != t.Focus {
				back = append(back, p)
			}
		}
		return back[:min(len(back), 2)]
	}
	box := ui.Box().Style(s.Height(tileH+4), s.NoShrink(true), s.Width(func() s.Length {
		a.watch()
		return s.Px(float32(tileW + tileStep*len(back()) + 2))
	}))
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		k := colorsFor(p.Theme().Dark)
		back := back()
		y := r.Y + 2
		for i := len(back) - 1; i >= 0; i-- {
			x := r.X + 1 + float32(tileStep*(i+1))
			inset := float32(i+1) * 0.8
			drawTile(p, k, ui.Rect{X: x, Y: y + inset, W: tileW, H: tileH - 2*inset}, paneProgram(back[i]), false)
		}
		if t.Focus != nil {
			drawTile(p, k, ui.Rect{X: r.X + 1, Y: y, W: tileW, H: tileH}, paneProgram(t.Focus), true)
		}
	})
	ui.Effect(func() {
		a.k()
		box.Repaint()
	})
}

func paneProgram(p *Pane) program {
	if p.anim != "" {
		return animProgram(animationOf(p.anim))
	}
	if p.info.Idle || p.info.Program == "" {
		return programOf(p.info.Shell)
	}
	return programOf(p.info.Program)
}

// drawTile draws a program's tile: a rounded card of its color with a
// light rim, a soft shadow and a sheen along its top, and its glyph when it
// is in front.
func drawTile(p *ui.Painter, k *colors, r ui.Rect, prog program, glyph bool) {
	const rad = 4.5
	p.Shadow(r, rad, 0, 0.5, 1.5, 0, s.RGBA(0, 0, 0, 0.18))
	rim := ui.Rect{X: r.X - 1, Y: r.Y - 1, W: r.W + 2, H: r.H + 2}
	p.Fill(rim, k.tileRim, rad+1)
	p.Fill(r, prog.TileBg, rad)
	if prog.TileBorder {
		p.Border(r, s.RGBA(0, 0, 0, 0.12), 0.5, rad)
	}
	p.FillGradient(r, ui.LinearGradient{From: s.RGBA(255, 255, 255, 0.18), To: s.RGBA(255, 255, 255, 0), Angle: 180, End: 0.6}, rad)
	if !glyph {
		return
	}
	g := prog.TileGlyph
	if g == "" {
		g = prog.Glyph
	}
	sz := float32(11)
	p.Icon(icon(g), ui.Rect{X: r.X + (r.W-sz)/2, Y: r.Y + (r.H-sz)/2, W: sz, H: sz}, prog.TileFg)
}

// fadeText draws a tab's label on a line, the name and then the detail,
// fading the end out when they do not fit, rather than cutting them with
// an ellipsis.
func fadeText(p *ui.Painter, r ui.Rect, name, detail string, nameColor, detailColor s.Color) {
	spans := tabLabel(name, detail, nameColor, detailColor)
	l := ui.ShapeRichText(spans, s.Attr{}, 0)
	y := r.Y + (r.H-l.Height)/2
	if l.Width <= r.W {
		p.TextSpans(l, spans, r.X, y, nameColor)
		return
	}
	// The characters past the start of the fade lose their opacity as
	// they near the edge.
	const fade = 30
	names := len([]rune(name))
	p.Clip(r, 0, func() {
		p.TextColored(l, r.X, y, nameColor, func(i int) (s.Color, bool) {
			col := nameColor
			if i >= names {
				col = detailColor
			}
			x0, _, _ := l.Caret(i)
			x1, _, _ := l.Caret(i + 1)
			mid := (x0 + x1) / 2
			if mid <= r.W-fade {
				return col, true
			}
			f := max(1-(mid-(r.W-fade))/fade, 0)
			return col.Alpha(f * f), true
		})
	})
}
