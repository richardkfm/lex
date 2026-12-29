//go:build darwin || linux

package rex

import (
	"bytes"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lex/internal/mux"
)

// link is the app's side of a link to a bridge, over a pipe in place of
// ssh: down drops it, as a network that goes away, and up makes another.
type link struct {
	mu  sync.Mutex
	cur *mux.Session
}

func (l *link) up() {
	a, b := net.Pipe()
	go Bridge(b)
	l.mu.Lock()
	l.cur = mux.New(a, true, nil)
	l.mu.Unlock()
}

func (l *link) down() {
	l.mu.Lock()
	l.cur.Close()
	l.mu.Unlock()
}

func (l *link) dial() (net.Conn, error) {
	l.mu.Lock()
	s := l.cur
	l.mu.Unlock()
	st, err := s.Open(BridgeTarget)
	if err != nil {
		return nil, err
	}
	return st, nil
}

// output collects what a stream reads, from a goroutine of its own.
type output struct {
	mu   sync.Mutex
	b    bytes.Buffer
	err  error
	done chan struct{}
}

func readAll(s *Stream) *output {
	o := &output{done: make(chan struct{})}
	go func() {
		defer close(o.done)
		buf := make([]byte, 4096)
		for {
			n, err := s.Read(buf)
			o.mu.Lock()
			o.b.Write(buf[:n])
			o.err = err
			o.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return o
}

// since returns what came from mark on.
func (o *output) since(mark int) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.String()[mark:]
}

func (o *output) len() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.Len()
}

func (o *output) waitFor(t *testing.T, mark int, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(o.since(mark), want) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no %q in %q", want, o.since(mark))
}

func status(t *testing.T, ch <-chan bool, want bool) {
	t.Helper()
	select {
	case got := <-ch:
		if got != want {
			t.Fatalf("status %v, want %v", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("no status %v", want)
	}
}

// A session on a server reached through a bridge outlives the link: the
// link drops while a command runs, what is typed meanwhile is dropped, and
// once the link is back the pane shows what the command printed.
func TestBridgeReconnect(t *testing.T) {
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

	l := &link{}
	l.up()
	statuses := make(chan bool, 10)
	c, err := ConnectWith(Options{Dial: l.dial, Reconnect: true, OnStatus: func(on bool) { statuses <- on }})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		c.Shutdown()
		c.Close()
	}()
	info, err := c.Create(CreateOptions{Command: []string{"/bin/sh"}, Dir: "/tmp", Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	s := c.Stream(info.ID, 80, 24)
	s.Resize(80, 24)
	out := readAll(s)
	s.Write([]byte("echo he''llo; sleep 1; echo af''ter\n"))
	out.waitFor(t, 0, "hello")

	l.down()
	status(t, statuses, false)
	if c.Online() {
		t.Error("online with the link down")
	}
	if _, err := c.List(); err != ErrOffline {
		t.Errorf("list offline: %v", err)
	}
	s.Write([]byte("echo ty''ped while offline\n"))
	time.Sleep(1500 * time.Millisecond) // "after" prints meanwhile

	mark := out.len()
	l.up()
	status(t, statuses, true)
	out.waitFor(t, mark, resetTerminal)
	out.waitFor(t, mark, "after")
	if got := out.since(mark); !strings.HasPrefix(got, resetTerminal) || !strings.Contains(got, "hello") {
		t.Errorf("after the link came back %q: want the reset, then the screen", got)
	}

	mark = out.len()
	s.Write([]byte("echo ba''ck\n"))
	out.waitFor(t, mark, "back")
	cp, err := c.Capture(info.ID, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(cp.Text, "typed while offline") {
		t.Errorf("what was typed offline was typed: %q", cp.Text)
	}

	// A session that ends ends its stream, the link up.
	if err := c.Kill(info.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-out.done:
	case <-time.After(10 * time.Second):
		t.Fatal("the stream of a session that ended went on")
	}
}

// dropConn is a connection whose link drops before the server answers.
type dropConn struct{ net.Conn }

func (c dropConn) Read([]byte) (int, error) {
	c.Close()
	return 0, io.ErrUnexpectedEOF
}

// A link that drops while a stream attaches first does not end the stream:
// it attaches once it can. One of a session that is gone ends.
func TestFirstAttachDrops(t *testing.T) {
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
	var drops atomic.Int32
	c, err := ConnectWith(Options{Reconnect: true, Dial: func() (net.Conn, error) {
		conn, err := localDial()
		if err == nil && drops.Add(-1) >= 0 {
			return dropConn{conn}, nil
		}
		return conn, err
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		c.Shutdown()
		c.Close()
	}()
	info, err := c.Create(CreateOptions{Command: []string{"/bin/sh"}, Dir: "/tmp", Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	drops.Store(2)
	s := c.Stream(info.ID, 80, 24)
	s.Resize(80, 24)
	out := readAll(s)
	out.waitFor(t, 0, resetTerminal)
	mark := out.len()
	s.Write([]byte("echo he''llo\n"))
	out.waitFor(t, mark, "hello")

	gone := c.Stream(NewID(), 80, 24)
	gone.Resize(80, 24)
	select {
	case <-readAll(gone).done:
	case <-time.After(10 * time.Second):
		t.Fatal("the stream of a session that is gone went on")
	}
	if gone.Lost() || gone.Restarted() {
		t.Error("the stream of a session that is gone says that the server is")
	}
}

// What is typed while a stream attaches again is typed once it did, in
// order, as when another server took the place of the session's; but not
// late, if the client lost its connection meanwhile, nor a part of much.
func TestTypedWhileAttaching(t *testing.T) {
	server := sendServer(t)
	// Once armed, the next dial tells that it began, and waits.
	var armed atomic.Bool
	began, goOn := make(chan struct{}), make(chan struct{})
	conns := make(chan net.Conn, 20)
	statuses := make(chan bool, 10)
	c, err := ConnectWith(Options{Reconnect: true, OnStatus: func(on bool) { statuses <- on }, Dial: func() (net.Conn, error) {
		if armed.CompareAndSwap(true, false) {
			began <- struct{}{}
			<-goOn
		}
		conn, err := localDial()
		conns <- conn
		return conn, err
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	control := <-conns
	id := shSession(t, server, "exec sh")
	s := c.Stream(id, 80, 24)
	s.Resize(80, 24)
	out := readAll(s)
	lose := func() {
		t.Helper()
		armed.Store(true)
		(<-conns).Close()
		select {
		case <-began:
		case <-time.After(5 * time.Second):
			t.Fatal("it does not attach again")
		}
	}

	lose()
	s.Write([]byte("echo fi''rst"))
	s.Write([]byte("-and\n"))
	mark := out.len()
	goOn <- struct{}{}
	out.waitFor(t, mark, "first-and")

	lose()
	s.Write([]byte("echo mu''ch " + strings.Repeat("x", maxHeld)))
	s.Write([]byte("\necho a pa''rt\n"))
	mark = out.len()
	goOn <- struct{}{}
	out.waitFor(t, mark, resetTerminal)

	lose()
	s.Write([]byte("echo la''te\n"))
	control.Close()
	status(t, statuses, false)
	status(t, statuses, true)
	mark = out.len()
	goOn <- struct{}{}
	out.waitFor(t, mark, resetTerminal)
	s.Write([]byte("echo la''st\n"))
	out.waitFor(t, mark, "last")
	cp, err := c.Capture(id, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, no := range []string{"much", "a part", "late"} {
		if strings.Contains(cp.Text, no) {
			t.Errorf("%q was typed: %q", no, cp.Text)
		}
	}
}

// A client closed while it connects again stops trying.
func TestCloseWhileOffline(t *testing.T) {
	l := &link{}
	a, b := net.Pipe()
	defer b.Close()
	l.cur = mux.New(a, true, nil)
	go func() {
		// A bridge's side that takes the control connection and answers
		// nothing.
		mux.New(b, false, func(st *mux.Stream) {})
	}()
	c, err := ConnectWith(Options{Dial: l.dial, Reconnect: true})
	if err != nil {
		t.Fatal(err)
	}
	l.down()
	time.Sleep(100 * time.Millisecond)
	c.Close()
	select {
	case <-c.Closed():
	case <-time.After(5 * time.Second):
		t.Fatal("a closed client went on dialing")
	}
}
