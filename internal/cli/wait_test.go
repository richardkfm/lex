package cli

import (
	"strings"
	"testing"
	"time"

	"lex/internal/rex"
)

func TestWaiter(t *testing.T) {
	t0 := time.Now()
	at := func(s float64) time.Time { return t0.Add(time.Duration(s * float64(time.Second))) }
	st := func(state string, since float64) *rex.ProgramStatus {
		return &rex.ProgramStatus{State: state, Since: at(since)}
	}
	type step struct {
		at   float64
		in   rex.SessionInfo
		want string // "" to wait on
	}
	agent := func(input float64, s *rex.ProgramStatus) rex.SessionInfo {
		return rex.SessionInfo{Created: at(-100), LastInput: at(input), Program: "claude", Status: s}
	}
	shell := func(input float64) rex.SessionInfo {
		return rex.SessionInfo{Created: at(-100), LastInput: at(input), Program: "sh", Idle: true}
	}
	for name, tc := range map[string]struct {
		quiet time.Duration
		steps []step
	}{
		"a command": {0, []step{{0, rex.SessionInfo{Created: at(0), Program: "make"}, ""},
			{900, rex.SessionInfo{Created: at(0), Exited: true}, "done"}}},
		"a command that fails": {0, []step{{1, rex.SessionInfo{Exited: true, ExitCode: 2}, "failed: exited with code 2"}}},
		// Its state of before the prompt says nothing.
		"an agent given a prompt": {0, []step{{0.1, agent(0, st("done", -50)), ""}, {1, agent(0, st("working", 1)), ""},
			{60, agent(0, st("blocked", 60)), "blocked"}}},
		"an agent long done":        {0, []step{{20, agent(0, st("done", -50)), "done"}}},
		"an agent that failed":      {0, []step{{9, agent(0, st("error", 8)), "failed"}}},
		"an agent that starts":      {0, []step{{2, agent(-100, st("idle", 0)), ""}, {3, agent(-100, st("working", 3)), ""}, {9, agent(-100, st("done", 9)), "done"}}},
		"an agent that turns idle":  {0, []step{{2, agent(0, st("working", 1)), ""}, {5, agent(0, st("idle", 5)), ""}, {7, agent(0, st("idle", 5)), "done"}}},
		"an agent at rest":          {0, []step{{15, agent(-100, st("idle", 0)), "done"}}},
		"a shell between commands":  {0, []step{{5, shell(0), ""}, {5.4, agent(0, nil), ""}, {9, shell(0), ""}, {10, shell(0), ""}, {10.6, shell(0), "done"}}},
		"a shell just typed into":   {0, []step{{0, shell(0), ""}, {1, shell(0), ""}, {2, shell(0), "done"}}},
		"a program that is silent":  {0, []step{{1e6, agent(0, nil), ""}}},
		"a program quiet for a bit": {5 * time.Second, []step{{4, agent(0, nil), ""}, {6, agent(0, nil), "done: it printed nothing for 5s"}}},
		"an error the user saw": {0, []step{{9, func() rex.SessionInfo {
			in := agent(0, st("idle", 9))
			in.Seen = st("error", 8)
			return in
		}(), "failed"}}},
	} {
		w := &waiter{quiet: tc.quiet}
		for _, s := range tc.steps {
			got := ""
			if r, over := w.look(s.in, at(s.at)); over {
				got = r.String()
			}
			if got != s.want {
				t.Errorf("%s, after %vs: %q, want %q", name, s.at, got, s.want)
			}
		}
	}
}

func TestWaitTime(t *testing.T) {
	for v, want := range map[string]time.Duration{"90": 90 * time.Second, "10m": 10 * time.Minute, "x": 0, "-1": 0, "0": 0} {
		if d, err := waitTime(map[string]string{"timeout": v}, "timeout"); d != want || (err != nil) != (want == 0) {
			t.Errorf("%q: %v %v", v, d, err)
		}
	}
}

// Sessions the app has yet to show are where it will show them.
func TestLayoutPlaces(t *testing.T) {
	now := time.Now()
	placed := func(id string, after int, p rex.Place) rex.SessionInfo {
		return rex.SessionInfo{ID: id, Created: now.Add(time.Duration(after) * time.Second), Place: &p}
	}
	pl := parseLayout([]byte(testLayout), []rex.SessionInfo{
		placed("one", 1, rex.Place{Beside: "aa1100000000"}),
		placed("two", 2, rex.Place{Beside: "one", Down: true}), // beside one placed itself
		placed("tab", 3, rex.Place{Beside: "aa1100000000", Tab: true, Name: "tests"}),
		{ID: "gone", Exited: true, Place: &rex.Place{Beside: "aa1100000000"}},
	})
	if n, _ := pl.neighbor("aa1100000000", "right"); n != "one" {
		t.Errorf("right: %q", n)
	}
	if n, _ := pl.neighbor("one", "down"); n != "two" {
		t.Errorf("below it: %q", n)
	}
	if pl.panes["tab"].tab != 2 || pl.names[2] != "tests" || pl.panes["dd4400000000"].tab != 3 || pl.panes["gone"].sid != "" {
		t.Errorf("tabs: %+v", pl.panes)
	}
	if pl := parseLayout(nil, []rex.SessionInfo{placed("one", 1, rex.Place{})}); pl.panes["one"].tab != 1 {
		t.Error("without a layout")
	}
}

func TestPaneCommand(t *testing.T) {
	if _, err := paneCommand([]string{"no-such-program-here"}); err == nil {
		t.Error("a program that is not there")
	}
	own, cmd := cutCommand([]string{"down", "--", "go", "--", "x"})
	if strings.Join(own, " ") != "down" || strings.Join(cmd, " ") != "go -- x" {
		t.Errorf("%q %q", own, cmd)
	}
}
