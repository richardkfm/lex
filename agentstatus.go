package main

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lex/internal/rex"
)

// What programs say they do, as Claude Code and Codex do, by the Program
// Status Protocol: the session server follows it (internal/rex/status.go),
// and the panes' headers, the tabs and the host chip show it.

// reported is what the pane's program says it does, or nil. The server
// forgets what one that ended said, but for that it is done or failed.
func (p *Pane) reported() *rex.ProgramStatus {
	if p.info.Exited {
		return nil
	}
	return p.info.Status
}

// urgency orders statuses by how much they need the user: the one of a
// tab is that of its pane of the highest.
var urgency = map[status]int{
	statusIdle: 0, statusQuiet: 1, statusRunning: 2, statusWorking: 3,
	statusAttention: 4, statusDone: 5, statusFailed: 6, statusBlocked: 7,
}

// tabWord tells a tab's status to screen readers.
var tabWord = map[status]string{
	statusAttention: "needs attention", statusWorking: "working",
	statusDone: "done", statusFailed: "failed", statusBlocked: "waiting for you",
}

// statusWords says what a program reports, in a word or two, and with what
// it says of it.
func statusWords(st *rex.ProgramStatus) (word, tip string) {
	if st == nil {
		return "", ""
	}
	switch st.State {
	case rex.StateBlocked:
		switch st.Kind {
		case "permission":
			word, tip = "Permission", "Waits for your permission"
		case "question":
			word, tip = "Question", "Has a question for you"
		case "auth":
			word, tip = "Login", "Waits for you to log in"
		default:
			word, tip = "Waiting", "Waits for you"
		}
	case rex.StateError:
		word, tip = "Failed", "Failed"
	case rex.StateDone:
		word, tip = "Done", "Done"
	case rex.StateWorking:
		word, tip = "Working", "Working"
	default:
		return "", ""
	}
	if st.Progress != nil {
		tip += fmt.Sprintf(", %d%%", *st.Progress)
	}
	if st.Message != "" {
		tip += ": " + shorten(st.Message, 200)
	}
	return word, tip
}

// shorten cuts a text after most characters.
func shorten(text string, most int) string {
	r := []rune(text)
	if len(r) <= most {
		return text
	}
	return strings.TrimSpace(string(r[:most-1])) + "…"
}

func statusColor(k *colors, st status) s.Color {
	switch st {
	case statusBlocked:
		return k.attention
	case statusFailed:
		return k.danger
	}
	return k.busy
}

// statusMark is a status in a small disk, told apart by its sign and not
// by its color alone: "!" for blocked, "×" for failed, a tick for done.
func statusMark(k *colors, st status) ui.Element {
	const size = 14
	e := ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true)).Tooltip(map[status]string{
		statusBlocked: "Waiting for you", statusFailed: "Failed", statusDone: "Done",
	}[st])
	col := statusColor(k, st)
	sign := map[status]string{statusBlocked: "!", statusFailed: "×", statusDone: "✓"}[st]
	e.Style(s.Radius(size/2), s.Background(col.Alpha(0.22)), s.BorderWidth(1), s.BorderColor(col), s.Align(s.Center), s.Justify(s.Center))
	e.Children(func() {
		ui.Text(sign).Style(s.FontSize(9.5), s.FontWeight(800), s.LineHeight(1), s.TextColor(col))
	})
	return e
}

// shownHost is the host of the active tab, which new tabs and panes open
// on too, "" for this machine.
func (a *App) shownHost() string {
	if t := a.tab(); t != nil {
		return t.Host
	}
	return ""
}

// blockedOn counts the panes on a host whose programs wait for the user.
func (a *App) blockedOn(host string) int { return a.countStatus(host)[statusBlocked] }

func (a *App) countStatus(host string) map[status]int {
	n := map[status]int{}
	for _, t := range a.tabs {
		if t.Host != host {
			continue
		}
		for _, p := range t.panes() {
			n[a.statusOf(p)]++
		}
	}
	return n
}

func waitingFor(n int) string { return fmt.Sprintf("%d waiting for you", n) }

// agentsLine sums up what the programs on a host say they do.
func (a *App) agentsLine(host string) string {
	return countWords(a.countStatus(host))
}

// countWords says how many programs are in each state.
func countWords(n map[status]int) string {
	var parts []string
	if n[statusBlocked] > 0 {
		parts = append(parts, waitingFor(n[statusBlocked]))
	}
	for _, x := range []struct {
		st   status
		word string
	}{{statusFailed, "failed"}, {statusDone, "done"}, {statusWorking, "working"}} {
		if n[x.st] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n[x.st], x.word))
		}
	}
	return strings.Join(parts, ", ")
}
