//go:build linux

package remote

import (
	"os"
	"strings"
	"testing"

	"lex/internal/rex"
)

func TestKindOf(t *testing.T) {
	for prompt, want := range map[string]Kind{
		"me@host's password: ": Secret,
		"Enter passphrase for key '/home/me/.ssh/id_ed25519': ": Secret,
		"(me@host) Verification code: ":                         Code,
		// Names that hold a word for a code, of hosts, users and files.
		"me@codebox's password: ":                                               Secret,
		"token@vscode-dev.example.com's password:":                              Secret,
		"me@my-code's password: ":                                               Secret,
		"(me@token-svc) Password: ":                                             Secret,
		"Password for me@codebox:":                                              Secret,
		"(me@host) Password for code:":                                          Secret,
		"Enter passphrase for key '/home/me/code/id_ed25519': ":                 Secret,
		"Enter passphrase for key '/home/me/my code/id token': ":                Secret,
		"Enter password and token:":                                             Secret,
		"(me@codebox) Passcode or option (1-3): ":                               Code,
		"Enter the code from your authenticator app:":                           Code,
		"OTP password:":                                                         Code,
		"(me@host) Bestätigungscode: ":                                          Code,
		"Token: ":                                                               Code,
		"(me@host) PIN: ":                                                       Secret,
		"One-time password (OATH) for `me': ":                                   Code,
		"Are you sure you want to continue connecting (yes/no/[fingerprint])? ": Confirm,
	} {
		if got := kindOf(prompt); got != want {
			t.Errorf("%q: %v, want %v", prompt, got, want)
		}
	}
}

// asks returns how many times the machine asked through askpass.
func (m *machine) asks() int {
	b, _ := os.ReadFile(m.log)
	return strings.Count(string(b), "\nasked ") + map[bool]int{true: 1}[strings.HasPrefix(string(b), "asked ")]
}

// waitQuestion waits for the link to ask, and returns the question.
func (s *statuses) waitQuestion(t *testing.T) *Question {
	t.Helper()
	st := s.waitFor(t, Asking)
	if st.Question == nil {
		t.Fatal("asking without a question")
	}
	return st.Question
}

// A host that takes a password and a one-time code: the first try,
// which the user started, asks for both once, though the try puts the
// server there; a try the link makes by itself asks nothing and stops;
// Login asks again.
func TestLinkAsks(t *testing.T) {
	m := newMachine(t)
	t.Setenv("FAKE_SSH_ASK", "hostkey,password,code")
	t.Setenv("FAKE_SSH_PASSWORD", "hunter2")
	t.Setenv("FAKE_SSH_CODE", "123456")
	sts := newStatuses()
	l, err := New("test-host", Options{Servers: servers, Ask: true, OnStatus: sts.add})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	q := sts.waitQuestion(t)
	if q.Kind != Confirm || !strings.Contains(q.Prompt, "authenticity of host") {
		t.Fatalf("first question %+v", q)
	}
	l.Answer(q.ID, "yes")
	if q = sts.waitQuestion(t); q.Kind != Secret || q.Prompt != "me@host's password:" {
		t.Fatalf("second question %+v", q)
	}
	l.Answer(q.ID, "hunter2")
	if q = sts.waitQuestion(t); q.Kind != Code {
		t.Fatalf("third question %+v", q)
	}
	l.Answer(q.ID, "123456")
	st := sts.waitFor(t, Online)
	if !st.Password {
		t.Error("online without telling that it took a password")
	}
	if n := m.asks(); n != 3 || l.installed() != 1 {
		t.Errorf("%d questions, %d installs: want 3 in one ssh", n, l.installed())
	}
	c, err := rex.ConnectWith(rex.Options{Dial: l.Dial, Reconnect: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		c.Shutdown()
		c.Close()
	}()

	// The link drops: the link tries again by itself, and stops.
	l.Reconnect()
	st = sts.waitFor(t, Stopped)
	if !st.Auth || st.Interactive || st.Asked {
		t.Errorf("stopped with %+v: want a login that asked nothing", st)
	}
	if n := m.asks(); n != 3 {
		t.Errorf("%d questions: the link asked by itself", n)
	}

	// The user logs in: a wrong code stops it, as a cancel.
	l.Login()
	l.Answer(sts.waitQuestion(t).ID, "yes")
	l.Answer(sts.waitQuestion(t).ID, "hunter2")
	l.Answer(sts.waitQuestion(t).ID, "000000")
	if st = sts.waitFor(t, Stopped); !st.Auth || !st.Interactive || !st.Asked {
		t.Errorf("stopped with %+v after a wrong code", st)
	}
	l.Login()
	l.Answer(sts.waitQuestion(t).ID, "yes")
	l.Cancel(sts.waitQuestion(t).ID)
	if st = sts.waitFor(t, Stopped); !st.Auth || !st.Asked {
		t.Errorf("stopped with %+v after a cancel", st)
	}
	t.Setenv("FAKE_SSH_CODE", "654321") // the next code
	l.Login()
	l.Answer(sts.waitQuestion(t).ID, "yes")
	l.Answer(sts.waitQuestion(t).ID, "hunter2")
	l.Answer(sts.waitQuestion(t).ID, "654321")
	sts.waitFor(t, Online)
}

// A link the app opens by itself, as restoring tabs, asks nothing.
func TestLinkAsksOnlyWhenAllowed(t *testing.T) {
	m := newMachine(t)
	t.Setenv("FAKE_SSH_ASK", "password")
	t.Setenv("FAKE_SSH_PASSWORD", "hunter2")
	sts := newStatuses()
	l, err := New("test-host", Options{Servers: servers, OnStatus: sts.add})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if st := sts.waitFor(t, Stopped); !st.Auth || st.Interactive {
		t.Errorf("stopped with %+v", st)
	}
	if n := m.asks(); n != 0 {
		t.Errorf("%d questions", n)
	}
	l.Login()
	l.Answer(sts.waitQuestion(t).ID, "hunter2")
	sts.waitFor(t, Online)
	c, err := rex.ConnectWith(rex.Options{Dial: l.Dial})
	if err != nil {
		t.Fatal(err)
	}
	c.Shutdown()
	c.Close()
}

// ssh asks again after a wrong password, and so does Lex: it does not give
// the wrong one again by itself, which may lock the user out.
func TestWrongPassword(t *testing.T) {
	m := newMachine(t)
	t.Setenv("FAKE_SSH_ASK", "password")
	t.Setenv("FAKE_SSH_PASSWORD", "hunter2")
	sts := newStatuses()
	l, err := New("test-host", Options{Servers: servers, Ask: true, OnStatus: sts.add})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	q := sts.waitQuestion(t)
	if q.Again {
		t.Error("the first question says that it is asked again")
	}
	l.Answer(q.ID, "hunter1")
	if q = sts.waitQuestion(t); !q.Again || q.Kind != Secret {
		t.Errorf("after a wrong password: %+v", q)
	}
	if n := m.asks(); n != 2 {
		t.Errorf("ssh asked %d times by now, want 2", n)
	}
	l.Answer(q.ID, "hunter2")
	sts.waitFor(t, Online)
	c, err := rex.ConnectWith(rex.Options{Dial: l.Dial})
	if err != nil {
		t.Fatal(err)
	}
	c.Shutdown()
	c.Close()
}
