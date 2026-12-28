//go:build linux

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lex/internal/remote"
)

// asks returns how many times the fake ssh asked.
func asks(home string) int {
	b, _ := os.ReadFile(filepath.Join(home, "asked"))
	return strings.Count(string(b), "asked")
}

// answer types into the question a pane shows, once it shows it.
func answer(t *testing.T, tt *ui.Tester, a *App, p *Pane, kind remote.Kind, text string) {
	t.Helper()
	waitFor(t, tt, "the question", func() bool { q := a.questionOf(p); return q != nil && q.Kind == kind })
	tt.Frame()
	tt.Type(text)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
}

// A host that takes a password and a code asks for them in the tab opened
// on it; as the link drops, the tries Lex makes by itself ask nothing, and
// it asks again once, as the tab shows; Cancel stops it until Log In; and
// with a key of Lex's set up, it asks no more.
func TestRemoteLogin(t *testing.T) {
	a, tt := newRemoteTestApp(t)
	home := os.Getenv("FAKE_HOME")
	t.Setenv("FAKE_SSH_ASK", "1")
	t.Setenv("FAKE_SSH_PASSWORD", "hunter2")
	t.Setenv("FAKE_SSH_CODE", "123456")
	tt.Frame()

	a.newHostTab("test-host")
	p := a.tab().Focus
	const again = "the last answer may have been wrong"
	waitFor(t, tt, "the question", func() bool { return a.questionOf(p) != nil })
	first := a.questionOf(p).ID
	if tt.Frame(); containsText(tt.Texts(), again) {
		t.Error("the first question says that it is asked again")
	}
	answer(t, tt, a, p, remote.Secret, "hunter1")
	waitFor(t, tt, "the question again, saying so", func() bool {
		q := a.questionOf(p)
		return q != nil && q.ID != first && containsText(tt.Texts(), again)
	})
	answer(t, tt, a, p, remote.Secret, "hunter2") // typed at once: the field has the focus
	answer(t, tt, a, p, remote.Code, "123456")
	waitFor(t, tt, "the remote shell", func() bool { return paneShows(p, testShell.prompt) })
	waitFor(t, tt, "the key offer", func() bool { return containsText(tt.Texts(), "with a key from now on") })

	// The link drops: Lex's own try fails without asking, then the tab,
	// shown, logs in once, with the next code.
	hc := a.hosts["test-host"]
	t.Setenv("FAKE_SSH_CODE", "654321")
	hc.link.Reconnect()
	answer(t, tt, a, p, remote.Secret, "hunter2")
	answer(t, tt, a, p, remote.Code, "654321")
	waitFor(t, tt, "the host to come back", func() bool { _, _, ok := a.hostState("test-host"); return ok })
	if n := asks(home); n != 2 {
		t.Errorf("ssh asked %d times, want 2", n)
	}

	// Cancel: the pane offers Log In, and nothing asks by itself.
	hc.link.Reconnect()
	waitFor(t, tt, "the question", func() bool { return a.questionOf(p) != nil })
	tt.Frame()
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "Log In", func() bool { return containsText(tt.Texts(), "Log in to test-host to connect again") })
	a.autoLogin()
	tt.Advance(time.Second)
	if a.questionOf(p) != nil || asks(home) != 3 {
		t.Fatalf("it asked again by itself after Cancel (%d asks)", asks(home))
	}
	if err := tt.Click("Log In"); err != nil {
		t.Fatal(err)
	}
	answer(t, tt, a, p, remote.Secret, "hunter2")
	answer(t, tt, a, p, remote.Code, "654321")
	waitFor(t, tt, "the host to come back", func() bool { _, _, ok := a.hostState("test-host"); return ok })

	// Use a Key: Lex's key goes in the host's authorized_keys, and the
	// next tries ask nothing.
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	waitFor(t, tt, "the key offer", func() bool { return containsText(tt.Texts(), "with a key from now on") })
	if err := tt.Click("Use a Key"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "the key", func() bool { return hostsFile().keyed("test-host") })
	b, err := os.ReadFile(filepath.Join(home, ".ssh", "authorized_keys"))
	if err != nil || !strings.Contains(string(b), "lex@") {
		t.Fatalf("authorized_keys: %q %v", b, err)
	}
	before := asks(home)
	hc.link.Reconnect()
	waitFor(t, tt, "the host to come back", func() bool {
		_, _, ok := a.hostState("test-host")
		return ok && hc.status.State == remote.Online
	})
	if n := asks(home); n != before {
		t.Errorf("ssh asked with the key set up")
	}
	if containsText(tt.Texts(), "with a key from now on") {
		t.Error("the key offer after logging in with the key")
	}
}
