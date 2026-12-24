package main

import (
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	"lex/internal/rex"
)

// ending is a command that prints text and ends.
func ending(text string) []string {
	if runtime.GOOS == "windows" {
		return []string{"cmd.exe", "/c", "echo " + text}
	}
	return []string{"/bin/sh", "-c", "echo " + text}
}

func openedSession(t *testing.T, a *App, place rex.Place, command []string) string {
	t.Helper()
	in, err := a.client.Create(rex.CreateOptions{Command: command, Dir: os.TempDir(), Cols: 80, Rows: 24, Place: &place})
	if err != nil {
		t.Fatal(err)
	}
	return in.ID
}

// Panes opened with the lex command show where they were asked to be, and
// leave the focus; one whose command ended stays until lex close.
func TestOpenedPanes(t *testing.T) {
	a, tt := newTestApp(t)
	first := a.tab().Focus
	tt.Frame()
	sid := openedSession(t, a, rex.Place{Beside: first.SID, Down: true}, ending("forty-two"))
	tab := openedSession(t, a, rex.Place{Beside: first.SID, Tab: true, Name: "tests"}, nil)
	refresh(a)
	p, q := a.paneOf("", sid), a.paneOf("", tab)
	if p == nil || q == nil {
		t.Fatal("no panes for them")
	}
	if p.Tab != a.tabs[0] || !p.Tab.Root.Vertical || p.Tab.Root.B.Pane != p || q.Tab != a.tabs[1] || q.Tab.Name != "tests" {
		t.Errorf("they are elsewhere: %+v", p.Tab.Root)
	}
	if a.active != 0 || a.tab().Focus != first {
		t.Error("they took the focus")
	}
	waitFor(t, tt, "the ended pane", func() bool {
		refresh(a)
		return p.ended && p.info.Exited && paneShows(p, "forty-two") && containsText(tt.Texts(), "Ended")
	})
	if n := len(a.tabs[0].panes()); n != 2 {
		t.Errorf("%d panes", n)
	}

	// lex focus waits until the user does not type.
	a.client.Focus(tab)
	a.typed = time.Now()
	refresh(a)
	if a.active != 0 {
		t.Error("the focus moved while typing")
	}
	a.typed = time.Time{}
	refresh(a)
	if a.active != 1 {
		t.Error("the focus did not move")
	}

	if err := a.client.CloseSession(sid, false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "the pane to close", func() bool { refresh(a); return p.closed })
	// A pane the user closes does not come back from a list of before.
	infos, _ := a.client.List()
	a.closePane(q)
	byID := map[string]rex.SessionInfo{}
	for _, in := range infos {
		byID[in.ID] = in
	}
	a.apply("", byID)
	if a.paneOf("", tab) != nil {
		t.Error("the closed pane came back")
	}
}

// Those opened and closed while no window is open are there, and gone, at
// the next launch.
func TestOpenedWhileClosed(t *testing.T) {
	a, tt := newTestApp(t)
	first := a.tab().Focus
	gone := openedSession(t, a, rex.Place{Beside: first.SID}, nil)
	goneTab := openedSession(t, a, rex.Place{Beside: first.SID, Tab: true}, nil)
	refresh(a)
	tt.Frame()
	a.selectTab(0)
	a.newTab("", os.TempDir())
	a.selectTab(slices.Index(a.tabs, first.Tab))
	a.saveNow()
	for _, tab := range a.tabs {
		for _, p := range tab.panes() {
			p.term.Close()
		}
	}
	for _, sid := range []string{gone, goneTab} {
		if err := a.client.CloseSession(sid, false); err != nil {
			t.Fatal(err)
		}
	}
	sid := openedSession(t, a, rex.Place{Beside: first.SID}, ending("while away"))
	b := &App{client: a.client}
	if !b.restore() {
		t.Fatal("nothing restored")
	}
	p := b.paneOf("", sid)
	if p == nil || p.Tab != b.tabs[0] || len(p.Tab.panes()) != 2 || len(b.tabs) != 2 {
		t.Fatalf("restored %d tabs, the pane %+v", len(b.tabs), p)
	}
	if b.active != 0 || b.tab().Focus.SID != first.SID {
		t.Error("the focus moved")
	}
}
