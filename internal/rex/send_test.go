//go:build darwin || linux

package rex

import (
	"bytes"
	"io"
	"net"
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

// conns dials the server and keeps the connections, for a test to cut.
type conns struct {
	mu  sync.Mutex
	all []net.Conn
}

func (cs *conns) dial() (net.Conn, error) {
	c, err := localDial()
	if err == nil {
		cs.mu.Lock()
		cs.all = append(cs.all, c)
		cs.mu.Unlock()
	}
	return c, err
}

func (cs *conns) cut(from int) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for _, c := range cs.all[from:] {
		c.Close()
	}
}

// TestStreamCut: a stream whose connection ends goes on while its session
// lives, and tells when the server is what it lost.
func TestStreamCut(t *testing.T) {
	c := sendServer(t)
	id := shSession(t, c, `while read l; do echo "got<$l>"; done`)
	var cs conns
	cl, err := ConnectWith(Options{Dial: cs.dial})
	if err != nil {
		t.Fatal(err)
	}
	s := cl.Stream(id, 100, 40)
	s.Resize(100, 40)
	out := readAll(s)
	c.Send(id, []byte("one\r"), false)
	out.waitFor(t, 0, "got<one>")
	cs.cut(1) // the stream's only
	c.Send(id, []byte("two\r"), false)
	out.waitFor(t, 0, "got<two>")
	if s.Lost() {
		t.Error("lost, with the server there")
	}
	cs.cut(0)
	if !eventually(5*time.Second, s.Lost) {
		t.Error("not lost, with the server gone")
	}

	// One whose session ended is not lost.
	s2 := c.Stream(id, 100, 40)
	s2.Resize(100, 40)
	ended := make(chan struct{})
	go func() {
		io.Copy(io.Discard, s2)
		close(ended)
	}()
	c.Send(id, []byte{4}, false)
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream goes on after its session ended")
	}
	if s2.Lost() {
		t.Error("lost, with the session ended")
	}
}

// TestSlowReader: a window that stalls while a program prints a lot is
// dropped, then shows the session again.
func TestSlowReader(t *testing.T) {
	c := sendServer(t)
	id := shSession(t, c, "read l; yes 0123456789012345678901234567890123456789 | head -c 40000000; echo fin; sleep 60")
	s := c.Stream(id, 100, 40)
	s.Resize(100, 40) // attached, and reads nothing
	c.Send(id, []byte("\r"), false)
	if !eventually(20*time.Second, shows(c, id, "fin")) {
		t.Fatal("the program waits for the window")
	}
	if n := infoOf(c, id).Attached; n != 0 {
		t.Errorf("%d attached, want the slow one dropped", n)
	}
	out := readAll(s)
	if !eventually(20*time.Second, func() bool { return strings.Contains(out.since(0), "fin") }) {
		t.Error("the stream did not come back")
	}
}

// TestForgetExited: the server drops the sessions that ended, in time.
func TestForgetExited(t *testing.T) {
	ended, running := &session{exited: true, exitedAt: time.Now().Add(-time.Minute)}, &session{}
	s := &Server{sessions: map[string]*session{"a": ended, "b": running}, order: []string{"a", "b"}}
	s.forgetExited(time.Hour)
	if len(s.sessions) != 2 {
		t.Error("dropped too early")
	}
	s.forgetExited(time.Second)
	if len(s.sessions) != 1 || s.sessions["b"] != running || len(s.order) != 1 || s.order[0] != "b" {
		t.Errorf("%v %v", s.sessions, s.order)
	}
}

// TestFullScreenAttach: a window that attached while a full-screen program
// ran gets the shell's screen and scrollback as that quits.
func TestFullScreenAttach(t *testing.T) {
	c := sendServer(t)
	id := shSession(t, c, `echo before; printf '\033[?1049hfull'; read l; printf '\033[?1049lafter'; sleep 30`)
	if !eventually(5*time.Second, shows(c, id, "full")) {
		t.Fatal("not ready")
	}
	s := c.Stream(id, 100, 40)
	s.Resize(100, 40)
	out := readAll(s)
	out.waitFor(t, 0, "full")
	if strings.Contains(out.since(0), "before") {
		t.Skip("the snapshot has both screens")
	}
	c.Send(id, []byte("\r"), false)
	out.waitFor(t, 0, "after")
	if !strings.Contains(out.since(0), "before") {
		t.Errorf("%q", out.since(0))
	}
}

// TestCreateAgain: a session asked for again, as its answer was lost, is
// not made twice.
func TestCreateAgain(t *testing.T) {
	c := sendServer(t)
	o := CreateOptions{ID: NewID(), Command: []string{"/bin/sh"}, Dir: "/tmp"}
	one, err := c.Create(o)
	if err != nil || one.ID != o.ID {
		t.Fatalf("%+v %v", one, err)
	}
	two, err := c.Create(o)
	if err != nil || two.PID != one.PID {
		t.Errorf("%+v %v, want pid %d", two, err, one.PID)
	}
	if list, _ := c.List(); len(list) != 1 {
		t.Errorf("%d sessions", len(list))
	}
	if _, err := c.Create(CreateOptions{ID: "../x"}); err == nil {
		t.Error("took a bad ID")
	}
}

// Esc and Ctrl+C reach a program that waits for the user, and one that
// begins to as a text is typed does not get the Enter after it.
func TestSendWhileBlocked(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	c := sendServer(t)
	blocked := `printf '\033]7501;state=blocked:kind=permission:msg=UnVuIGl0Pw\033\\'; `
	id := shSession(t, c, `trap 'echo stopped' INT; `+blocked+`echo asks; while :; do sleep 0.1; done`)
	if !eventually(5*time.Second, shows(c, id, "asks")) {
		t.Fatal("it does not ask")
	}
	up, _ := KeyBytes("Up")
	if err := c.SendKeys(id, up); !WaitsForUser(err) || !strings.Contains(err.Error(), `"Run it?"`) {
		t.Errorf("Up: %v", err)
	}
	if err := c.SendKeys(id, []byte{0x1b}); err != nil {
		t.Errorf("Esc: %v", err)
	}
	if err := c.SendKeys(id, []byte{3}); err != nil {
		t.Errorf("Ctrl+C: %v", err)
	}
	if !eventually(5*time.Second, shows(c, id, "stopped")) {
		t.Error("Ctrl+C did not stop it")
	}

	id = shSession(t, c, `stty raw -echo; echo ready; dd bs=1 count=1 2>/dev/null; `+blocked+`cat | od -An -c`)
	if !eventually(5*time.Second, shows(c, id, "ready")) {
		t.Fatal("it is not ready")
	}
	if err := c.SendEnter(id, []byte("x"), false); !WaitsForUser(err) || !strings.Contains(err.Error(), "Enter was not pressed") {
		t.Errorf("blocked as the text was typed: %v", err)
	}
}
