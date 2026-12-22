//go:build darwin || linux

package rex

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStripPasteEnd(t *testing.T) {
	for in, want := range map[string]string{
		"plain ~ text":                         "plain ~ text",
		"a\x1b[201~b":                          "ab",
		"a\x1b[20\x1b[201~1~b":                 "ab",
		"\x1b[2\x1b[20\x1b[201~1~01~b\x1b[201": "b\x1b[201",
	} {
		if got := stripPasteEnd([]byte(in)); string(got) != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	// Linear in what it is given.
	stripPasteEnd(bytes.Repeat([]byte(pasteEnd), 1<<20))
}

func TestApplicationKeys(t *testing.T) {
	if got := applicationKeys([]byte("\x1b[A\x1b[H\x1b[5~x\x1b\x1b[D")); string(got) != "\x1bOA\x1bOH\x1b[5~x\x1b\x1bOD" {
		t.Errorf("%q", got)
	}
}

// sendServer runs a server and returns its client.
func sendServer(t *testing.T) *Client {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "rex")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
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
	t.Cleanup(func() { c.Shutdown() })
	return c
}

// shSession starts sh running script.
func shSession(t *testing.T, c *Client, script string) string {
	t.Helper()
	in, err := c.Create(CreateOptions{Command: []string{"/bin/sh", "-c", script}, Dir: "/tmp", Cols: 100, Rows: 40})
	if err != nil {
		t.Fatal(err)
	}
	return in.ID
}

// eventually waits until ok, for at most d.
func eventually(d time.Duration, ok func() bool) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return true
		}
	}
	return false
}

func shows(c *Client, id, want string) func() bool {
	return func() bool {
		cp, _ := c.Capture(id, 0, true)
		return strings.Contains(cp.Text, want)
	}
}

func infoOf(c *Client, id string) SessionInfo {
	list, _ := c.List()
	for _, in := range list {
		if in.ID == id {
			return in
		}
	}
	return SessionInfo{}
}

// TestSendEnterTogether: the Enter of each send comes right after its
// text, however many commands send to the pane at once.
func TestSendEnterTogether(t *testing.T) {
	c := sendServer(t)
	id := shSession(t, c, "echo ready; while read l; do echo \"got<$l>\"; done")
	if !eventually(5*time.Second, shows(c, id, "ready")) {
		t.Fatal("not ready")
	}
	const n = 5
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			// A client each, as each command is.
			c, err := Dial()
			if err != nil {
				t.Error(err)
				return
			}
			defer c.Close()
			if err := c.SendEnter(id, []byte("msg"+strconv.Itoa(i)), true); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	one := regexp.MustCompile(`got<msg\d>`)
	var text string
	if !eventually(5*time.Second, func() bool {
		cp, _ := c.Capture(id, 0, true)
		text = cp.Text
		return len(one.FindAllString(text, -1)) == n
	}) {
		t.Errorf("sends mixed: %q", text)
	}
}

// TestSendKeysApplicationCursor: the cursor keys come as the program asked
// for them, and text stays as it is.
func TestSendKeysApplicationCursor(t *testing.T) {
	c := sendServer(t)
	id := shSession(t, c, `stty -echo; printf '\033[?1hready'; cat -v`)
	if !eventually(5*time.Second, shows(c, id, "ready")) {
		t.Fatal("not ready")
	}
	up, _ := KeyBytes("Up")
	c.SendKeys(id, up)
	c.Send(id, append(up, '\r'), false)
	if !eventually(5*time.Second, shows(c, id, "^[OA^[[A")) {
		cp, _ := c.Capture(id, 0, true)
		t.Errorf("%q", cp.Text)
	}
}

// TestExitWithBackgroundJob: a session whose shell ended is over, though
// a job it left holds the terminal.
func TestExitWithBackgroundJob(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the terminal's master blocks there")
	}
	c := sendServer(t)
	id := shSession(t, c, "trap '' HUP; sleep 30 & exit 3")
	if !eventually(5*time.Second, func() bool { return infoOf(c, id).Exited }) {
		t.Fatalf("%+v", infoOf(c, id))
	}
	if in := infoOf(c, id); in.ExitCode != 3 {
		t.Errorf("exit code %d", in.ExitCode)
	}
}

// TestKillWhileSending: ending a pane whose program reads nothing ends the
// send that waits on it, and tells it.
func TestKillWhileSending(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the terminal's master blocks there")
	}
	c := sendServer(t)
	id := shSession(t, c, "stty raw -echo; echo ready; exec sleep 30")
	if !eventually(5*time.Second, shows(c, id, "ready")) {
		t.Fatal("not ready")
	}
	sender, err := Dial()
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()
	sent := make(chan error, 1)
	go func() { sent <- sender.Send(id, bytes.Repeat([]byte("x"), 1<<20), false) }()
	select {
	case err := <-sent:
		t.Fatalf("sent to a program that reads nothing: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := c.Kill(id); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-sent:
		if err == nil {
			t.Error("a send cut off by the kill reported success")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the send still waits after the kill")
	}
}

// TestPipelineProgram: the last program of a pipeline whose first ended
// names what runs.
func TestPipelineProgram(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("found on Linux")
	}
	c := sendServer(t)
	in, err := c.Create(CreateOptions{Command: []string{"/bin/bash", "--norc", "-i"}, Dir: "/tmp", Cols: 80, Rows: 24})
	if err != nil {
		t.Skip(err)
	}
	c.Send(in.ID, []byte("echo hi | sleep 20\r"), false)
	if !eventually(5*time.Second, func() bool { return infoOf(c, in.ID).Program == "sleep" }) {
		t.Errorf("%+v", infoOf(c, in.ID))
	}
}
