//go:build darwin || linux

package rex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestAddressing types into a session and reads it back by the commands
// that address panes: send and capture, by IDs and their starts.
func TestAddressing(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "rex")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	t.Setenv("LEX_DIR", dir)
	go Serve()
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(filepath.Join(dir, "server.sock")); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	c, err := Dial()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown()
	info, err := c.Create(CreateOptions{Command: []string{"/bin/sh"}, Dir: "/tmp", Env: []string{"PS1=$ "}, Cols: 80, Rows: 10})
	if err != nil {
		t.Fatal(err)
	}
	other, err := c.Create(CreateOptions{Command: []string{"/bin/sh"}, Dir: "/tmp", Cols: 80, Rows: 10})
	if err != nil {
		t.Fatal(err)
	}
	ref := info.ID[:6]
	if strings.HasPrefix(other.ID, ref) {
		ref = info.ID
	}
	// waitFor captures the pane until its text holds want.
	waitFor := func(want string) Capture {
		t.Helper()
		var cp Capture
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if cp, err = c.Capture(ref, 0, true); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(cp.Text, want) {
				return cp
			}
			time.Sleep(30 * time.Millisecond)
		}
		t.Fatalf("no %q in %q", want, cp.Text)
		return cp
	}

	if err := c.Send(ref, []byte("echo o''ne; echo t''wo; echo \"$LEX_SESSION $LEX_DIR\"\r"), false); err != nil {
		t.Fatal(err)
	}
	waitFor(info.ID + " " + dir)
	if cp, _ := c.Capture(ref, 3, false); !strings.HasPrefix(cp.Text, "two\n") || cp.ID != info.ID || cp.Alternate {
		t.Errorf("last 3 lines %+v", cp)
	}
	if cp, _ := c.Capture(ref, 0, false); strings.Count(cp.Text, "\n") > 10 || !strings.Contains(cp.Text, "one\n") {
		t.Errorf("screen %q", cp.Text)
	}

	// The shell finds Lex's command line as "lex", first on its PATH.
	c.Send(ref, []byte("command -v lex\r"), false)
	waitFor(filepath.Join(dir, "bin", "lex"))

	// A full-screen program's screen, and a paste in brackets for a
	// program that asked for them.
	c.Send(ref, []byte("printf '\\033[?1049h\\033[?2004h'; cat -v\r"), false)
	deadline := time.Now().Add(5 * time.Second)
	var alt bool
	for !alt && time.Now().Before(deadline) {
		list, _ := c.List()
		for _, s := range list {
			alt = alt || s.ID == info.ID && s.Alternate
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !alt {
		t.Error("list does not tell the alternate screen")
	}
	c.Send(ref, []byte("a\x1b[201~b\nc"), true)
	c.Send(ref, []byte("\r"), false)
	cp := waitFor("c^[[201~")
	if !cp.Alternate || !strings.Contains(cp.Text, "^[[200~ab") {
		t.Errorf("paste %+v", cp)
	}
	key, _ := KeyBytes("C-c")
	c.Send(ref, key, false)

	if _, err := c.Capture("zz", 0, false); err == nil {
		t.Error("capture of no pane")
	}
	if err := c.Send("", []byte("x"), false); err == nil {
		t.Error("send to no pane")
	}
	c.Send(other.ID, []byte("exit\r"), false)
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err = c.Send(other.ID, []byte("x"), false); err != nil {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if err == nil {
		t.Error("send to a pane whose program exited")
	}
}
