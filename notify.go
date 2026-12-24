package main

import (
	"cmp"
	"fmt"
	"log"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"lex/internal/rex"
)

// Notifications of what happens out of sight, and the way to the panes
// that wait for the user.

// note is a notification: a click on it shows its pane. One of an id
// replaces the one before it.
type note struct {
	id, title, body string
	pane            *Pane
}

// notify shows a notification, and returns what takes it back.
func (a *App) notify(n note) (retract func()) {
	if a.showNote != nil {
		return a.showNote(n)
	}
	body := n.body
	if runtime.GOOS == "linux" {
		// Its desktops take markup there.
		body = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(body)
	}
	sys := mygo.NewNotification(mygo.NotificationOptions{ID: n.id, Title: n.title, Body: body})
	sys.OnClick(func() { a.do(func() { a.raise(n.pane) }) })
	go func() {
		// The first one waits for the user to allow them, on macOS.
		if err := sys.Show(); err != nil {
			log.Printf("showing a notification: %v", err)
		}
	}()
	return sys.Close
}

// raise brings the window to the front, showing a pane.
func (a *App) raise(p *Pane) {
	if a.win == nil {
		return
	}
	if a.win.IsMinimized() {
		a.win.Restore()
	}
	a.win.Show()
	a.showPane(p)
}

// showPane shows a pane and gives it the focus, if it is still open.
func (a *App) showPane(p *Pane) {
	i := slices.Index(a.tabs, p.Tab)
	if i < 0 || p.closed || !slices.Contains(p.Tab.panes(), p) {
		return
	}
	if p.Tab.Zoom != nil {
		p.Tab.Zoom = p
	}
	p.Tab.setFocus(p)
	a.selectTab(i)
}

// inView tells whether the user has a pane before them.
func (a *App) inView(p *Pane) bool {
	t := a.tab()
	return t != nil && p.Tab == t && (t.Zoom == nil || t.Zoom == p) && a.focusedWin()
}

// needsUser tells whether a program's status is one to tell the user of.
func needsUser(st *rex.ProgramStatus) bool {
	return st != nil && (st.State == rex.StateBlocked || st.State == rex.StateDone || st.State == rex.StateError)
}

// newsOf takes a new status of a pane, and tells whether it is one to
// notify of: the program came to need the user, was not known to, and is
// out of sight. It takes back the notification of what is over or seen.
func (a *App) newsOf(p *Pane, st *rex.ProgramStatus) bool {
	needs := needsUser(st)
	if p.retract != nil && (!needs || !st.Since.Equal(p.told) || a.inView(p)) {
		p.retract()
		p.retract = nil
	}
	// One known before may come up again, as a later one of another part
	// of the program ends.
	if !needs || !st.Since.After(p.told) {
		return false
	}
	p.told = st.Since
	return !prefs.NoNotify && !a.inView(p)
}

// tell notifies of the panes of a host whose programs came to need the
// user: of one by itself, and of several in one, as after the link was
// down.
func (a *App) tell(host string, news []*Pane) {
	switch len(news) {
	case 0:
		return
	case 1:
		p := news[0]
		title, body := noteOf(p)
		p.retract = a.notify(note{id: "lex-pane-" + p.SID, title: title, body: body, pane: p})
		return
	}
	slices.SortStableFunc(news, a.byNeed)
	n := map[status]int{}
	var lines []string
	for _, p := range news {
		n[a.statusOf(p)]++
		if len(lines) < 4 {
			title, _ := noteOf(p)
			lines = append(lines, title+", "+p.shortDir(p.info.Dir))
		}
	}
	if more := len(news) - len(lines); more > 0 {
		lines = append(lines, fmt.Sprintf("and %d more", more))
	}
	title := countWords(n)
	if host != "" {
		title = hostLabel(host) + ": " + title
	}
	a.notify(note{id: "lex-host-" + host, title: title, body: strings.Join(lines, "\n"), pane: news[0]})
}

// noteOf says what a pane's program needs, and where it runs.
func noteOf(p *Pane) (title, body string) {
	st := p.info.Status
	does := map[string]string{rex.StateDone: "is done", rex.StateError: "failed", rex.StateBlocked: "is waiting for you"}[st.State]
	switch st.Kind {
	case "permission":
		does = "needs your permission"
	case "question":
		does = "has a question"
	case "auth":
		does = "needs you to log in"
	}
	body = p.place()
	if text := cmp.Or(st.Message, st.Title); text != "" {
		body += "\n" + shorten(text, 150)
	}
	return agentName(p.info) + " " + does, body
}

// agentName names the program that reports its status.
func agentName(in rex.SessionInfo) string {
	if in.Status != nil && in.Status.App != "" {
		if prog, ok := programs[strings.TrimSuffix(strings.ToLower(in.Status.App), "-code")]; ok {
			return prog.Name
		}
		if in.Idle {
			return in.Status.App // it ended, and the shell is back
		}
	}
	if in.Program == "" {
		return "A program"
	}
	return programOf(in.Program).Name
}

// place says where a pane's program runs: its directory, and its machine.
func (p *Pane) place() string {
	dir := p.shortDir(p.info.Dir)
	switch {
	case p.host == "":
		return dir
	case dir == "":
		return hostLabel(p.host)
	}
	return dir + " on " + hostLabel(p.host)
}

// byNeed orders panes by how much they need the user, and those that need
// them as much by how long.
func (a *App) byNeed(p, q *Pane) int {
	if c := cmp.Compare(urgency[a.statusOf(q)], urgency[a.statusOf(p)]); c != 0 {
		return c
	}
	return p.since().Compare(q.since())
}

func (p *Pane) since() (t time.Time) {
	if st := p.reported(); st != nil {
		t = st.Since
	}
	return t
}

// nextWaiting shows the pane that has waited for the user longest, on any
// machine: first those of programs that can't go on, then of those that
// failed, are done, or rang. From one of them, it goes on to the next.
func (a *App) nextWaiting() {
	var waiting []*Pane
	for _, t := range a.tabs {
		for _, p := range t.panes() {
			if urgency[a.statusOf(p)] >= urgency[statusAttention] {
				waiting = append(waiting, p)
			}
		}
	}
	if len(waiting) == 0 {
		return
	}
	slices.SortStableFunc(waiting, a.byNeed)
	at := -1
	if t := a.tab(); t != nil {
		at = slices.Index(waiting, t.Focus)
	}
	a.showPane(waiting[(at+1)%len(waiting)])
}
