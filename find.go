package main

import (
	"fmt"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Find in a pane: a bar over the terminal's corner, whose text the terminal
// looks for on the screen and in the scrollback (terminal.Terminal.Search).

// finder is a pane's find bar.
type finder struct {
	open bool
	text *ui.Signal[string]
	// status is how the terminal's search goes.
	status terminal.SearchStatus
	// asked asks the bar's field for the keyboard focus.
	asked bool
}

// find opens the focused pane's bar, or goes back to it, with the text
// looked for last.
func (a *App) find() {
	t := a.tab()
	if t == nil || t.Focus == nil || t.Focus.term == nil {
		return
	}
	p := t.Focus
	if p.find.text == nil {
		p.find.text = ui.NewSignal("")
	}
	p.find.open, p.find.asked = true, true
	a.focusReq = nil // the field takes the focus
	p.term.Search(p.find.text.Peek())
	a.touch()
}

// findNext goes to the next match in the focused pane, toward older
// output, or back to newer; without a search, it opens the bar.
func (a *App) findNext(back bool) {
	t := a.tab()
	if t == nil || t.Focus == nil {
		return
	}
	p := t.Focus
	if !p.find.open || p.find.text.Peek() == "" {
		a.find()
		return
	}
	p.findNext(back)
}

func (p *Pane) findNext(back bool) {
	if p.term == nil {
		return // its machine restarted (renewPane)
	}
	if back {
		p.term.SearchPrevious()
	} else {
		p.term.SearchNext()
	}
}

// closeFind closes a pane's bar, and gives the terminal the focus back.
func (a *App) closeFind(p *Pane) {
	p.find.open, p.find.asked = false, false
	if p.term != nil {
		p.term.EndSearch()
	}
	if t := a.tab(); t != nil && t.Focus == p {
		a.focusReq = p
	}
	a.touch()
}

// findCount says how a search goes: "2 of 14", the newest match being the
// first.
func findCount(st terminal.SearchStatus) string {
	more := ""
	if st.Searching {
		more = "…"
	}
	switch {
	case st.Text == "":
		return ""
	case st.Total == 0 && st.Searching:
		return more
	case st.Total == 0:
		return "No matches"
	case st.Selected == 0:
		return fmt.Sprintf("%d%s", st.Total, more)
	}
	return fmt.Sprintf("%d of %d%s", st.Selected, st.Total, more)
}

// findBar shows a pane's bar while it is open.
func (a *App) findBar(t *Tab, p *Pane) {
	ui.Show(func() bool { a.watch(); return p.find.open }, func() {
		bar := ui.Row().Style(s.Position(s.Absolute), s.Top(4), s.Right(10), s.ZIndex(1), s.Width(330), s.MaxWidth(s.Percent(94)), s.Height(34),
			s.Padding(0, 5, 0, 10), s.Gap(6), s.Align(s.Center), s.Radius(6), s.BorderWidth(1), s.Dynamic(func() s.Attr {
				k := a.k()
				return s.Of(s.Background(k.panel), s.BorderColor(k.panelBorder), s.Shadow(s.BoxShadow{Y: 6, Blur: 18, Spread: -4, Color: k.shadow}))
			})).Label("Find in Pane")
		bar.OnPress(func(down bool) {
			// The terminal under it takes no clicks, and the field the keys.
			if down && t.Focus != p {
				t.setFocus(p)
				p.find.asked = true
				a.changed()
			}
		})
		bar.OnShortcut(0, ui.KeyEscape, func() { a.closeFind(p) })
		bar.Children(func() {
			ui.Icon(icon("edit-find")).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(func() s.Color { return a.k().textFaint }))
			in := ui.TextInputBase(p.find.text).Placeholder("Find").
				OnChange(func() {
					if p.term != nil {
						p.term.Search(p.find.text.Peek())
					}
				}).
				OnSubmit(func() { p.findNext(false) })
			in.Label("Find").Style(s.Grow(1), s.MinWidth(0), s.FontSize(13))
			in.OnShortcut(ui.Shift, ui.KeyEnter, func() { p.findNext(true) })
			in.OnShortcut(0, ui.KeyUp, func() { p.findNext(false) })
			in.OnShortcut(0, ui.KeyDown, func() { p.findNext(true) })
			ui.Watch(in.Focused, func(on, _ bool) {
				if on && t.Focus != p {
					t.setFocus(p)
					a.changed()
				}
			})
			// The palette, which may have opened it, has the focus until it
			// closed.
			ui.Watch(func() bool { a.watch(); return p.find.asked && a.tab() == t && !a.paletteOpen.Get() }, func(asked, _ bool) {
				if asked {
					p.find.asked = false
					in.Focus()
					in.SetTextSelection(0, utf8.RuneCountInString(p.find.text.Peek()))
				}
			})
			ui.Text(func() string { a.watch(); return findCount(p.find.status) }).Style(s.FontSize(11.5), s.SingleLine(true), s.NoShrink(true),
				s.TextColor(func() s.Color {
					k := a.k()
					if st := p.find.status; st.Text != "" && st.Total == 0 && !st.Searching {
						return k.attention
					}
					return k.textMuted
				}))
			ui.Row().Style(s.NoShrink(true), s.Align(s.Center)).Children(func() {
				a.iconButton("window-maximize", "Older Match", 24, 14).Tooltip("Older Match (Enter)").OnClick(func() { p.findNext(false) })
				a.iconButton("window-minimize", "Newer Match", 24, 14).Tooltip("Newer Match (Shift+Enter)").OnClick(func() { p.findNext(true) })
				a.iconButton("window-close", "Close Find", 24, 14).Tooltip("Close (Esc)").OnClick(func() { a.closeFind(p) })
			})
		})
	})
}
