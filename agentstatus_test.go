package main

import (
	"runtime"
	"slices"
	"strings"
	"testing"

	"lex/internal/rex"
)

func TestStatusWords(t *testing.T) {
	forty := 40
	for _, tc := range []struct {
		st        *rex.ProgramStatus
		word, tip string
	}{
		{nil, "", ""},
		{&rex.ProgramStatus{State: rex.StateIdle, Message: "x"}, "", ""},
		{&rex.ProgramStatus{State: rex.StateBlocked, Kind: "permission", Message: "approve Bash: ls"}, "Permission", "Waits for your permission: approve Bash: ls"},
		{&rex.ProgramStatus{State: rex.StateBlocked}, "Waiting", "Waits for you"},
		{&rex.ProgramStatus{State: rex.StateWorking, Progress: &forty}, "Working", "Working, 40%"},
		{&rex.ProgramStatus{State: rex.StateError, Message: strings.Repeat("é", 300)}, "Failed", "Failed: " + strings.Repeat("é", 199) + "…"},
	} {
		if word, tip := statusWords(tc.st); word != tc.word || tip != tc.tip {
			t.Errorf("%+v: %q %q, want %q %q", tc.st, word, tip, tc.word, tc.tip)
		}
	}
}

// TestAgentStatus runs programs that report what they do in two tabs.
func TestAgentStatus(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("types to a POSIX shell")
	}
	a, tt := newTestApp(t)
	first := a.tab()
	p := first.Focus
	ready := func(p *Pane) func() bool {
		return func() bool { return p.term != nil && strings.Contains(p.term.Text(), testShell.prompt) }
	}
	waitFor(t, tt, "the shell", ready(p))
	report := func(p *Pane, body string) {
		t.Helper()
		// Typed as octal, so that what the line shows is no report. The
		// sleep keeps the program in the foreground.
		if err := a.client.Send(p.SID, []byte(`printf '\033]7501;`+body+`\007'; sleep 30`+"\n"), false); err != nil {
			t.Fatal(err)
		}
	}
	stop := func(p *Pane) {
		t.Helper()
		// The report comes before the sleep runs, and a ^C between them
		// ends neither.
		waitFor(t, tt, "the sleep", func() bool { refresh(a); return p.info.Program == "sleep" })
		a.client.Send(p.SID, []byte("\x03"), false)
	}
	is := func(p *Pane, want status) {
		t.Helper()
		waitFor(t, tt, tabWord[want], func() bool { refresh(a); a.touch(); return a.statusOf(p) == want })
	}
	shows := func(want string) bool { tt.Frame(); return slices.Contains(tt.Texts(), want) }

	report(p, "state=working")
	is(p, statusWorking)
	report2 := func(body string) { stop(p); report(p, body) }
	report2("state=blocked:kind=permission")
	is(p, statusBlocked)
	if !shows("Permission") {
		t.Errorf("the header does not say what it waits for; texts %q", tt.Texts())
	}
	if n := a.blockedOn(""); n != 1 || a.agentsLine("") != "1 waiting for you" {
		t.Errorf("%d blocked, %q", n, a.agentsLine(""))
	}

	// From another tab, the first one shows it, and it stays so when the
	// user has looked: only the program knows when it goes on.
	second := a.newTab("", testShell.dir)
	a.touch()
	waitFor(t, tt, "the second shell", ready(second.Focus))
	if st := a.tabStatus(first); st != statusBlocked || !shows("!") {
		t.Errorf("the first tab's status is %v; texts %q", st, tt.Texts())
	}
	a.selectTab(0)
	refresh(a)
	if a.tabStatus(first) != statusBlocked {
		t.Error("looking at a blocked pane unblocked it")
	}

	// Done out of sight shows until the user looks.
	a.selectTab(1)
	report2("state=done")
	is(p, statusDone)
	if !shows("✓") {
		t.Errorf("the first tab does not show it is done; texts %q", tt.Texts())
	}
	a.selectTab(0)
	refresh(a)
	if a.statusOf(p) == statusDone {
		t.Error("done still shows once seen")
	}
	waitFor(t, tt, "the server to know", func() bool {
		infos, _ := a.client.List()
		for _, in := range infos {
			if in.ID == p.SID {
				return in.Status == nil || in.Status.State == rex.StateIdle
			}
		}
		return false
	})

	// A program that ends without a word works no more. That it works
	// shows over what rang before.
	a.selectTab(1)
	p.attention = true
	report2("state=working")
	is(p, statusWorking)
	stop(p)
	waitFor(t, tt, "the shell again", func() bool { refresh(a); return p.info.Idle && p.info.Status == nil })
}
