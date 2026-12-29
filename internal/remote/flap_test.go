//go:build linux

package remote

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// sshScript has the link run script as ssh.
func sshScript(t *testing.T, script string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	path := filepath.Join(dir, "ssh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\ncd '"+dir+"'\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEX_SSH", path)
	return dir
}

// TestLinkFlaps: a link that ends as soon as it is up is tried again at
// once, then after longer and longer waits.
func TestLinkFlaps(t *testing.T) {
	dir := sshScript(t, "echo run >> log\necho lex-ok\n")
	l, err := New("host", Options{Servers: servers})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	time.Sleep(2500 * time.Millisecond)
	b, _ := os.ReadFile(filepath.Join(dir, "log"))
	// At 0, at once, and after 1 s; the next after 2 s more.
	if n := strings.Count(string(b), "run"); n < 2 || n > 4 {
		t.Errorf("%d tries in 2.5 s", n)
	}
}

// TestStopLeftover: stopping ssh does not wait for what it left behind,
// as the ssh of a ProxyJump, which holds its output.
func TestStopLeftover(t *testing.T) {
	sshScript(t, "sleep 30 &\necho $! > pid\necho lex-ok\nexec sleep 30\n")
	l := &Link{host: "host"}
	p, err := l.start("true")
	if err != nil {
		t.Fatal(err)
	}
	p.out.ReadString('\n')
	start := time.Now()
	p.stop()
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("stop took %v", d)
	}
}

// TestLinkJunk: a login that prints more than Lex reads fails, and the
// link can be closed.
func TestLinkJunk(t *testing.T) {
	sshScript(t, "head -c 1000000 /dev/zero | tr '\\0' x | fold\nsleep 30\n")
	sts := newStatuses()
	l, err := New("host", Options{Servers: servers, OnStatus: sts.add})
	if err != nil {
		t.Fatal(err)
	}
	if st := sts.waitFor(t, Waiting); !strings.Contains(st.Err.Error(), "too much") {
		t.Errorf("%v", st.Err)
	}
	closed := make(chan struct{})
	go func() { l.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Error("Close waits")
	}
}

// TestLinkEndlessLine: a login that prints without ever ending the line
// fails as soon as it printed too much, rather than be read without end.
func TestLinkEndlessLine(t *testing.T) {
	sshScript(t, "head -c 1000000 /dev/zero | tr '\\0' x\nexec sleep 30\n")
	sts := newStatuses()
	l, err := New("host", Options{Servers: servers, OnStatus: sts.add})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if st := sts.waitFor(t, Waiting); !strings.Contains(st.Err.Error(), "too much") {
		t.Errorf("%v", st.Err)
	}
}

// TestLinkAsksLate: a question that comes once its ssh ended, and the try
// with it, is declined: it leaves the link stopped.
func TestLinkAsksLate(t *testing.T) {
	dir := sshScript(t, "(sleep 0.5; \"$SSH_ASKPASS\" \"me@host's password: \"; echo $? > asked) >/dev/null 2>&1 &\n"+
		"echo 'Permission denied' >&2\nexit 255\n")
	sts := newStatuses()
	l, err := New("host", Options{Servers: servers, Ask: true, OnStatus: sts.add})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	sts.waitFor(t, Stopped)
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if b, _ := os.ReadFile(filepath.Join(dir, "asked")); len(b) > 0 {
			break
		}
		if st := l.Status(); st.State != Stopped {
			t.Fatalf("the link is %v", st.State)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "asked")); string(b) != "1\n" {
		t.Errorf("askpass exited with %q, want 1", b)
	}
}

// TestCloseAfterRetry: a link told to try again and then closed starts no
// other ssh.
func TestCloseAfterRetry(t *testing.T) {
	l := &Link{changed: make(chan struct{}), retry: make(chan struct{}, 1), done: make(chan struct{})}
	close(l.done)
	for range 50 {
		l.Retry()
		if l.pause(0) {
			t.Fatal("the closed link tries again")
		}
	}
}
