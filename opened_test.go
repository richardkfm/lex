package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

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

// On a remote machine, with no window open, a pane opens another beside
// it, waits for it, reads what it says and closes it; the next one it
// opens shows as the window opens.
func TestAgentOpensPane(t *testing.T) {
	a, tt := newRemoteTestApp(t)
	home := os.Getenv("FAKE_HOME")
	p := a.newTab("test-host", "").Focus
	waitFor(t, tt, "the remote pane", func() bool { return !p.pending && p.term != nil && p.SID != "" })
	a.saveNow()
	time.Sleep(200 * time.Millisecond) // it goes to the servers

	script := `set -x
id=$(lex split down -- sh -c 'sleep 1; echo the answer is 42; exit 5')
lex wait $id --timeout 20 > result; echo $? > code
lex capture $id > answer
lex close "$LEX_SESSION" 2> refused
lex close $id
lex split -- sleep 60 > left
echo over > over
`
	if err := os.WriteFile(filepath.Join(home, "agent.sh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	c := a.hosts["test-host"].client
	if err := c.SendEnter(p.SID, []byte("cd "+home+" && sh agent.sh"), false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	a.closeHosts() // the window closes, and the user's computer is off
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(home, name))
		return strings.TrimSpace(string(b))
	}
	for end := time.Now().Add(20 * time.Second); read("over") == "" && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
	if read("result") != "failed: exited with code 5" || read("code") != "4" || !strings.Contains(read("answer"), "the answer is 42") ||
		!strings.Contains(read("refused"), "--force") || read("left") == "" {
		t.Fatalf("result %q, code %q, answer %q, refused %q, left %q", read("result"), read("code"), read("answer"), read("refused"), read("left"))
	}

	b := &App{client: a.client}
	t.Cleanup(b.closeHosts)
	if !b.restore() {
		t.Fatal("nothing restored")
	}
	bt := ui.NewTester(b.view, 1000, 620)
	defer bt.Close()
	waitFor(t, bt, "the pane it left", func() bool {
		q := b.paneOf("test-host", read("left"))
		return q != nil && len(q.Tab.panes()) == 2 && b.paneOf("test-host", p.SID) == q.Tab.Root.A.Pane
	})
}
