//go:build darwin || linux

package rex

import (
	"strings"
	"testing"
	"time"
)

// A command that the lex command opened stays once it ended, with its
// screen, until it is closed; other sessions close only with force.
func TestOpened(t *testing.T) {
	c := sendServer(t)
	user := shSession(t, c, "sleep 60")
	in, err := c.Create(CreateOptions{Command: []string{"/bin/sh", "-c", "echo the answer; exit 3"}, Dir: "/usr",
		Cols: 100, Rows: 40, Place: &Place{Beside: user, Down: true}})
	if err != nil || in.Place == nil || !in.Kept() {
		t.Fatalf("%+v %v", in, err)
	}
	get := func(id string) (in SessionInfo, ok bool) {
		list, _ := c.List()
		for _, s := range list {
			if s.ID == id {
				return s, true
			}
		}
		return in, false
	}
	if !eventually(5*time.Second, func() bool { s, _ := get(in.ID); return s.Exited }) {
		t.Fatal("it did not end")
	}
	s, _ := get(in.ID)
	if s.ExitCode != 3 || s.Dir != "/usr" || !s.Place.Down || s.Idle {
		t.Errorf("ended: %+v", s)
	}
	if out, err := c.Capture(in.ID, 0, true); err != nil || !strings.Contains(out.Text, "the answer") {
		t.Errorf("its screen: %+v %v", out, err)
	}
	// A window that opens now shows it.
	st := c.Stream(in.ID, 80, 24)
	defer st.Close()
	buf := make([]byte, 4096)
	if n, _ := st.Read(buf); !strings.Contains(string(buf[:n]), "the answer") {
		t.Errorf("attached: %q", buf[:n])
	}

	if err := c.Focus(in.ID); err != nil {
		t.Fatal(err)
	}
	if s, _ := get(in.ID); !s.Focus {
		t.Error("the focus is not asked for")
	}
	c.Focused(in.ID)
	if s, _ := get(in.ID); s.Focus {
		t.Error("the focus is still asked for")
	}

	if err := c.CloseSession(user, false); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Errorf("closing the user's pane: %v", err)
	}
	if _, ok := get(user); !ok {
		t.Fatal("the user's pane was closed")
	}
	if err := c.CloseSession(in.ID, false); err != nil {
		t.Error(err)
	}
	if err := c.CloseSession(user, true); err != nil {
		t.Error(err)
	}
	if list, _ := c.List(); len(list) != 0 {
		t.Errorf("left: %+v", list)
	}
}

func TestRunsCommand(t *testing.T) {
	for cmd, want := range map[string]bool{"": false, "/bin/bash": false, "bash --login": false, "zsh -il": false,
		"sh -c ls": true, "bash build.sh": true, "claude": true, "fish --command ls": true} {
		if got := runsCommand(strings.Fields(cmd)); got != want {
			t.Errorf("%q: %v", cmd, got)
		}
	}
}

// What the user saw stays known until the program works again.
func TestStatusSeen(t *testing.T) {
	var st statuses
	now := time.Now()
	st.feed([]byte(osc("state=error:msg="+b64("no luck"))), now)
	st.see(now)
	if st.current().State != StateIdle || st.seen == nil || st.seen.State != StateError || st.seen.Message != "no luck" {
		t.Errorf("seen: %+v", st.seen)
	}
	st.see(now) // again, as it is idle
	st.feed([]byte(osc("state=idle")), now)
	if st.seen == nil {
		t.Error("forgotten while idle")
	}
	st.feed([]byte(osc("state=working")), now)
	if st.seen != nil {
		t.Error("still known as it works")
	}
}
