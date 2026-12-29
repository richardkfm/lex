package main

// Agents after a reboot: a pane whose session is gone gets a new one in its
// place, which offers to go on with the agent that ran there. The session
// server knows which (internal/rex/resume.go).

import (
	"slices"

	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lex/internal/rex"
)

// renewPane gives a pane a new session in place of the one it had, which
// went with its host's server as the machine restarted. It reports whether
// it did: a pane the lex command opened goes instead, unless an agent ran
// there.
func (a *App) renewPane(p *Pane) bool {
	if p.host == "" || p.opened && p.info.Agent == "" {
		return false
	}
	cols, rows := p.info.Cols, p.info.Rows
	if p.term != nil {
		cols, rows = p.term.Size()
		p.term.Close()
	}
	for _, u := range slices.Clone(p.uploads) {
		u.cancel()
	}
	dir := p.info.Dir
	if dir == "" {
		dir = p.startDir
	}
	p.resumes, p.wants, p.SID = p.SID, p.SID, ""
	p.info = rex.SessionInfo{Dir: dir, Cols: cols, Rows: rows}
	p.term, p.stream, p.title = nil, nil, ""
	if p.find.open {
		// It looked in the terminal that is gone.
		p.find.open, p.find.asked, p.find.status = false, false, terminal.SearchStatus{}
		if t := a.tab(); t != nil && t.Focus == p {
			a.focusReq = p
		}
	}
	p.pending, p.restored, p.opened = true, true, false
	id := rex.NewID()
	a.whenHost(p.host, func(c *rex.Client) {
		if !p.closed {
			a.createRemote(p, c, id, dir, cols, rows)
		}
	})
	a.touch()
	return true
}

// resumeOffer is what the pane offers to go on with, at its prompt.
func (p *Pane) resumeOffer() *rex.Resume {
	if p.closed || p.pending || !p.info.Idle {
		return nil
	}
	return p.info.Resume
}

// resumeBar offers, over the pane's lower edge, to go on with the agent
// that ran there before the restart.
func (a *App) resumeBar(p *Pane) {
	offer := func() rex.Resume {
		a.watch()
		if r := p.resumeOffer(); r != nil {
			return *r
		}
		return rex.Resume{}
	}
	ui.Show(func() bool { return offer().Command != "" }, func() {
		ui.Row().Style(s.Position(s.Absolute), s.Bottom(10), s.Left(0), s.Right(0), s.ZIndex(1), s.Justify(s.Center)).PassThrough(true).Children(func() {
			ui.Row().Style(s.Gap(8), s.Padding(6, 6, 6, 12), s.Align(s.Center), s.Radius(cardR), s.BorderWidth(1), s.MinWidth(0), s.MaxWidth(s.Percent(94)),
				s.Dynamic(func() s.Attr {
					k := a.k()
					return s.Of(s.Background(k.panel), s.BorderColor(k.panelBorder), s.Shadow(s.BoxShadow{Y: 6, Blur: 18, Spread: -4, Color: k.shadow}))
				})).Children(func() {
				ui.Column().Style(s.MinWidth(0), s.Shrink(1), s.Gap(1)).Children(func() {
					ui.Text(func() string { return offer().Agent + " ran here before the restart" }).Style(s.FontSize(12), s.SingleLine(true), s.MinWidth(0), a.textColor())
					ui.Text(func() string { return offer().Command }).Style(s.FontSize(11), s.SingleLine(true), s.MinWidth(0), a.mutedColor())
				})
				a.textButton("Resume").Style(s.NoShrink(true)).OnClick(a.act(func() { a.answerOffer(p, (*rex.Client).Resume) }))
				a.iconButton("window-close", "Don't Resume", 22, 13).Style(s.NoShrink(true)).Tooltip("Don't resume").OnClick(a.act(func() { a.answerOffer(p, (*rex.Client).Dismiss) }))
			})
		})
	})
}

// answerOffer takes the user's answer to what the pane offers, and gives
// the pane the focus, for them to go on typing.
func (a *App) answerOffer(p *Pane, answer func(*rex.Client, string) error) {
	c := a.clientOf(p)
	if c == nil {
		return
	}
	p.info.Resume = nil
	a.focusReq = p
	sid := p.SID
	go func() {
		if err := answer(c, sid); err != nil {
			a.update(func() {
				a.err = "Lex could not resume the agent: " + err.Error()
				a.touch()
			})
		}
	}()
}
