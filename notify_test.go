package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"lex/internal/rex"
)

// noteApp is an app of n tabs, whose panes' statuses report sets, and
// whose notifications shown and taken back are kept.
type noteApp struct {
	*App
	panes []*Pane
	infos map[string]rex.SessionInfo
	notes []note
	back  []string
	at    time.Time
}

func newNoteApp(t *testing.T, n int) *noteApp {
	saved := prefs
	t.Cleanup(func() { prefs = saved })
	a, _ := newTestApp(t)
	na := &noteApp{App: a, infos: map[string]rex.SessionInfo{}, at: time.Now()}
	for len(a.tabs) < n {
		a.newTab("", os.TempDir())
	}
	for _, tab := range a.tabs {
		na.panes = append(na.panes, tab.Focus)
		na.infos[tab.Focus.SID] = tab.Focus.info
	}
	a.showNote = func(n note) func() {
		na.notes = append(na.notes, n)
		return func() { na.back = append(na.back, n.title) }
	}
	return na
}

// set has the program of pane i report a state, a second after the last.
func (a *noteApp) set(i int, state, kind string) {
	a.at = a.at.Add(time.Second)
	in := a.infos[a.panes[i].SID]
	in.Program, in.Idle = "claude", false
	in.Status = &rex.ProgramStatus{State: state, Kind: kind, App: "claude-code", Since: a.at}
	a.infos[in.ID] = in
}

// poll applies what the panes report, and returns the titles of the new
// notifications.
func (a *noteApp) poll() (titles []string) {
	a.notes, a.back = nil, nil
	a.apply("", a.infos)
	for _, n := range a.notes {
		titles = append(titles, n.title)
	}
	return titles
}

func (a *noteApp) want(t *testing.T, what string, titles ...string) {
	t.Helper()
	if got := a.poll(); !slices.Equal(got, titles) {
		t.Errorf("%s: notified %q, want %q", what, got, titles)
	}
}

func TestNotifyStatus(t *testing.T) {
	a := newNoteApp(t, 4)
	a.selectTab(3)
	a.set(0, rex.StateWorking, "")
	a.want(t, "at work")
	a.set(0, rex.StateBlocked, "permission")
	in := a.infos[a.panes[0].SID]
	in.Status.Message = "approve Bash: a && b"
	a.want(t, "blocked", "Claude Code needs your permission")
	if n := a.notes[0]; !strings.HasSuffix(n.body, "\napprove Bash: a && b") || n.pane != a.panes[0] {
		t.Errorf("the notification is %+v", n)
	}
	a.want(t, "still blocked")

	// Once it goes on, the notification goes.
	a.set(0, rex.StateWorking, "")
	a.want(t, "at work again")
	if len(a.back) != 1 {
		t.Errorf("took back %q", a.back)
	}
	// A pane before the user needs none, nor does it once they go away.
	a.set(3, rex.StateBlocked, "question")
	a.want(t, "in view")
	a.selectTab(2)
	a.want(t, "in view before")

	// A status known before, which shows again as a later one ends.
	a.set(0, rex.StateBlocked, "")
	first := a.infos[a.panes[0].SID]
	a.want(t, "one part blocked", "Claude Code is waiting for you")
	a.set(0, rex.StateBlocked, "auth")
	a.want(t, "another blocked", "Claude Code needs you to log in")
	a.infos[first.ID] = first
	a.want(t, "the first again")

	// Several at once, as after the link was down, come in one.
	a.set(0, rex.StateDone, "")
	a.set(1, rex.StateBlocked, "")
	a.set(3, rex.StateError, "")
	a.want(t, "several", "1 waiting for you, 1 failed, 1 done")
	if n := a.notes[0]; n.pane != a.panes[1] || strings.Count(n.body, "\n") != 2 {
		t.Errorf("the notification of several is %+v", n)
	}

	a.changeSettings(func(s *settings) { s.NoNotify = true })
	a.set(0, rex.StateBlocked, "")
	a.want(t, "turned off")
}

func TestNotifyRemote(t *testing.T) {
	saved := prefs
	t.Cleanup(func() { prefs = saved })
	prefs = settings{Machines: []machine{{Host: "me@10.0.0.7", Label: "build"}}}
	p := &Pane{host: "me@10.0.0.7", home: "/home/me", info: rex.SessionInfo{Program: "node", Dir: "/home/me/app",
		Status: &rex.ProgramStatus{State: rex.StateDone, App: "codex"}}}
	if title, body := noteOf(p); title != "Codex is done" || body != "~/app on build" {
		t.Errorf("%q, %q", title, body)
	}
	p.info.Status = &rex.ProgramStatus{State: rex.StateBlocked, App: "other"}
	p.info.Idle = true
	if title, _ := noteOf(p); title != "other is waiting for you" {
		t.Errorf("%q", title)
	}
}

func TestNextWaiting(t *testing.T) {
	a := newNoteApp(t, 5)
	a.selectTab(4)
	a.nextWaiting()
	if a.active != 4 {
		t.Error("went somewhere, with no pane waiting")
	}
	a.set(0, rex.StateDone, "")
	a.set(2, rex.StateBlocked, "")
	a.set(1, rex.StateBlocked, "")
	a.panes[3].attention = true
	a.poll()
	var went []int
	for range 5 {
		a.nextWaiting()
		went = append(went, a.active)
		a.poll()
	}
	// The blocked ones by how long they wait, then the done one, which is
	// seen then; from it, on to the start.
	if got := fmt.Sprint(went); got != "[2 1 0 2 1]" {
		t.Errorf("went to %s", got)
	}
	a.set(0, rex.StateIdle, "") // as the server has it, once seen
	a.set(2, rex.StateWorking, "")
	a.set(1, rex.StateWorking, "")
	a.poll()
	if a.nextWaiting(); a.active != 3 {
		t.Errorf("went to %d, not to the one that rang", a.active)
	}

	// Beside another in a zoomed tab, the pane shows.
	tab := a.tabs[4]
	a.selectTab(4)
	first := tab.Focus
	a.split(false)
	a.toggleZoom()
	a.selectTab(3)
	a.set(4, rex.StateBlocked, "")
	a.poll()
	a.nextWaiting()
	if a.active != 4 || tab.Focus != first || tab.Zoom != first {
		t.Error("the waiting pane does not show in its zoomed tab")
	}
}

// A tab that closes takes its panes' notifications and uploads with it, as
// a pane that closes does.
func TestCloseTabEndsItsNews(t *testing.T) {
	a := newNoteApp(t, 2)
	a.selectTab(1)
	a.set(0, rex.StateBlocked, "")
	a.want(t, "blocked", "Claude Code is waiting for you")
	canceled := false
	a.panes[0].uploads = []*upload{{cancel: func() { canceled = true }}}
	a.closeTab(a.panes[0].Tab)
	if len(a.back) != 1 || !canceled {
		t.Errorf("took back %q, canceled the upload: %v", a.back, canceled)
	}
}

// A program that goes on printing changes nothing a pane shows, so that the
// polls leave the window alone; the pane still hears of it.
func TestPrintingShowsNothingNew(t *testing.T) {
	a := newNoteApp(t, 1)
	a.set(0, rex.StateWorking, "")
	a.poll()
	in := a.infos[a.panes[0].SID]
	in.Output, in.LastOutput, in.LastInput = in.Output+1, a.at, a.at
	a.infos[in.ID] = in
	if a.apply("", a.infos) {
		t.Error("output alone redraws the window")
	}
	if got := a.panes[0].info; got.Output != in.Output || !got.LastInput.Equal(a.at) {
		t.Errorf("the pane has %+v", got)
	}
}

// A pane that comes into view drops the word for what its program is done
// with, and shows so.
func TestSeenStatusShows(t *testing.T) {
	a := newNoteApp(t, 2)
	a.selectTab(1)
	a.set(0, rex.StateDone, "")
	a.poll()
	if a.apply("", a.infos) {
		t.Error("a status that did not change shows anew")
	}
	a.selectTab(0)
	if !a.apply("", a.infos) || a.panes[0].info.Status != nil {
		t.Errorf("seen, the pane still shows %v", a.panes[0].info.Status)
	}
}
