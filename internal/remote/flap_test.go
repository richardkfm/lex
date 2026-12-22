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
	p, err := l.start("true", nil)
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
