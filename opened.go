package main

// Panes opened with the lex command, by an agent or a script: sessions the
// server has with a place, which get their panes here as the app learns of
// them, at once or as it connects.

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"lex/internal/rex"
)

// adopt gives a session no pane shows one: where it was opened to be, or
// in a tab of its own at the end. The focus stays where it is.
func (a *App) adopt(host string, in rex.SessionInfo) *Pane {
	p := &Pane{ID: a.id(), host: host, SID: in.ID, info: in, startDir: in.Dir, opened: in.Place != nil}
	if hc := a.hosts[host]; hc != nil {
		p.home = hc.hello.Host.Home
	}
	a.attach(p, in.Cols, in.Rows)
	at, name := len(a.tabs), ""
	if pl := in.Place; pl != nil {
		name = pl.Name
		if old := a.paneOf(host, pl.Beside); old != nil {
			if !pl.Tab {
				a.putBeside(old, p, pl.Down)
				return p
			}
			at = slices.Index(a.tabs, old.Tab) + 1
		}
	}
	t := &Tab{ID: a.id(), Host: host, Name: name}
	t.Root = &Node{ID: a.id(), Pane: p}
	p.Tab, p.Node = t, t.Root
	t.setFocus(p)
	if at <= a.active && len(a.tabs) > 0 {
		a.active++ // the tab that shows stays so
	}
	a.tabs = slices.Insert(a.tabs, at, t)
	return p
}

// paneOf returns the pane that shows a session of a host, if any.
func (a *App) paneOf(host, sid string) *Pane {
	if sid == "" {
		return nil
	}
	for _, t := range a.tabs {
		for _, p := range t.panes() {
			if p.host == host && p.SID == sid && !p.closed {
				return p
			}
		}
	}
	return nil
}

// typing is how long after a key the user is taken to be typing: the lex
// command moves the focus only later, or what they type would go to
// another program.
const typing = 2 * time.Second

// busyTyping tells whether the user types, in a pane or a field of Lex's.
func (a *App) busyTyping() bool {
	on := func(s *ui.Signal[bool]) bool { return s != nil && s.Peek() }
	t := a.tab()
	return time.Since(a.typed) < typing || on(a.paletteOpen) || on(a.settingsOpen) || a.renaming != nil ||
		t != nil && t.Focus != nil && t.Focus.find.open
}

// applyOpened takes from what a host's server has what the lex command did
// there: panes opened, closed and to show. It reports whether that changed
// what shows.
func (a *App) applyOpened(host string, byID map[string]rex.SessionInfo) (changed bool) {
	if hc := a.hosts[host]; hc != nil {
		gone := hc.gone
		hc.gone = nil
		for _, p := range gone {
			a.closePane(p)
			changed = true
		}
	}
	for _, in := range sortedInfos(byID) {
		if in.Place != nil && (!in.Exited || in.Kept()) && !a.killed[in.ID] && a.paneOf(host, in.ID) == nil {
			a.adopt(host, in)
			changed = true
		}
	}
	for _, t := range slices.Clone(a.tabs) {
		for _, p := range t.panes() {
			if p.host != host || p.SID == "" || p.pending {
				continue
			}
			in, ok := byID[p.SID]
			if p.ended && !ok {
				a.closePane(p) // lex close, or its time is over
				changed = true
				continue
			}
			if ok && in.Focus && !a.busyTyping() {
				a.showPane(p)
				changed = true
				if c := a.clientOf(p); c != nil {
					go c.Focused(p.SID)
				}
			}
		}
	}
	if changed {
		a.changed()
	}
	return changed
}

// endedText says in a word, and in full, that a pane's program ended, for
// one that stays.
func endedText(in rex.SessionInfo) (word, tip string) {
	if in.ExitCode != 0 {
		return fmt.Sprintf("Exit %d", in.ExitCode), fmt.Sprintf("Ended with exit code %d", in.ExitCode)
	}
	return "Ended", "Ended with exit code 0"
}
