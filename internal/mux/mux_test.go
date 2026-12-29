package mux

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// pair returns the two sides of a session over net.Pipe, which buffers
// nothing: a side that stops reading stops the other's writes at once.
func pair(t *testing.T, accept func(*Stream)) (client, server *Session) {
	t.Helper()
	a, b := net.Pipe()
	client = New(a, true, nil)
	server = New(b, false, accept)
	t.Cleanup(func() {
		client.Close()
		server.Close()
	})
	return client, server
}

// serve answers streams by their target: echo sends back what it reads,
// stall never reads, and bye writes "bye" and closes.
func serve(st *Stream) {
	switch st.Target() {
	case "echo":
		io.Copy(st, st)
		st.Close()
	case "bye":
		st.Write([]byte("bye"))
		st.Close()
	case "refuse":
		st.CloseWithError("no server runs")
	case "stall":
	}
}

func roundTrip(t *testing.T, c *Session, size int) {
	t.Helper()
	st, err := c.Open("echo")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	want := make([]byte, size)
	rand.Read(want)
	errc := make(chan error, 1)
	go func() {
		_, err := st.Write(want)
		errc <- err
	}()
	got := make([]byte, size)
	if _, err := io.ReadFull(st, got); err != nil {
		t.Fatal(err)
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("echoed bytes differ")
	}
}

// More than a window goes through, as the reader takes it.
func TestEcho(t *testing.T) {
	c, _ := pair(t, serve)
	roundTrip(t, c, 3*window+12345)
}

func TestManyStreams(t *testing.T) {
	c, _ := pair(t, serve)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() { roundTrip(t, c, 100<<10) })
	}
	wg.Wait()
}

// A stream whose reader takes nothing fills its window and holds up no
// other.
func TestStalledStreamHoldsNoOther(t *testing.T) {
	c, _ := pair(t, serve)
	stalled, err := c.Open("stall")
	if err != nil {
		t.Fatal(err)
	}
	go stalled.Write(make([]byte, 4*window))
	time.Sleep(50 * time.Millisecond)
	done := make(chan struct{})
	go func() {
		roundTrip(t, c, 64<<10)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a stalled stream held up another")
	}
}

func TestClose(t *testing.T) {
	c, _ := pair(t, serve)
	st, err := c.Open("bye")
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(st)
	if err != nil || string(b) != "bye" {
		t.Fatalf("read %q, %v; want bye, EOF", b, err)
	}
	if _, err := st.Write([]byte("x")); err == nil {
		t.Error("wrote to a stream the other side closed")
	}
	st.Close()
	if _, err := st.Read(make([]byte, 1)); !errors.Is(err, ErrClosed) {
		t.Errorf("read after Close: %v", err)
	}

	st, _ = c.Open("refuse")
	if _, err := st.Read(make([]byte, 1)); err == nil || err.Error() != "no server runs" {
		t.Errorf("refused stream: %v", err)
	}
}

// A session that accepts nothing refuses the streams opened to it.
func TestNoAccept(t *testing.T) {
	a, b := net.Pipe()
	c, s := New(a, true, nil), New(b, false, nil)
	defer c.Close()
	defer s.Close()
	st, _ := c.Open("echo")
	if _, err := st.Read(make([]byte, 1)); err == nil || !strings.Contains(err.Error(), "not accepted") {
		t.Errorf("stream to a side that accepts none: %v", err)
	}
}

// The other side going away ends the session and wakes its streams.
func TestPeerGone(t *testing.T) {
	c, s := pair(t, serve)
	st, _ := c.Open("stall")
	errc := make(chan error, 1)
	go func() {
		_, err := st.Read(make([]byte, 1))
		errc <- err
	}()
	time.Sleep(20 * time.Millisecond)
	s.Close()
	select {
	case err := <-errc:
		if err == nil {
			t.Error("read went on")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("read never woke")
	}
	select {
	case <-c.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("session went on")
	}
	if _, err := c.Open("echo"); err == nil {
		t.Error("opened a stream on an ended session")
	}
}

// A link that goes silent, writes stuck and nothing coming, times out.
func TestTimeout(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close() // never read: the session's pings stay stuck
	c := New(a, true, nil)
	defer c.Close()
	go c.KeepAlive(10*time.Millisecond, 80*time.Millisecond)
	select {
	case <-c.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("a silent link did not time out")
	}
	if c.Err() != ErrTimeout {
		t.Errorf("err %v, want ErrTimeout", c.Err())
	}
}

// Quiet sessions whose sides ping each other stay up.
func TestKeepAliveQuiet(t *testing.T) {
	c, s := pair(t, serve)
	go c.KeepAlive(10*time.Millisecond, 80*time.Millisecond)
	go s.KeepAlive(10*time.Millisecond, 80*time.Millisecond)
	time.Sleep(400 * time.Millisecond)
	if err := c.Err(); err != nil {
		t.Fatalf("client: %v", err)
	}
	if err := s.Err(); err != nil {
		t.Fatalf("server: %v", err)
	}
	roundTrip(t, c, 1000)
}

// A frame over the limit ends the session.
func TestProtocolError(t *testing.T) {
	a, b := net.Pipe()
	s := New(b, false, serve)
	defer s.Close()
	go a.Write(frame{frameData, 1, make([]byte, maxPayload+1)}.append(nil))
	select {
	case <-s.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("an oversized frame was taken")
	}
	a.Close()
}

func ExampleSession() {
	a, b := net.Pipe()
	New(b, false, serve)
	c := New(a, true, nil)
	st, _ := c.Open("bye")
	msg, _ := io.ReadAll(st)
	fmt.Println(string(msg))
	// Output: bye
}

// stuckConn takes no writes once stuck, as the pipe of an ssh that hangs.
type stuckConn struct {
	stuck chan struct{}
	done  chan struct{}
	once  sync.Once
}

func (c *stuckConn) Read([]byte) (int, error) { <-c.done; return 0, io.EOF }
func (c *stuckConn) Write(p []byte) (int, error) {
	select {
	case <-c.stuck:
		<-c.done
		return 0, io.ErrClosedPipe
	default:
		return len(p), nil
	}
}
func (c *stuckConn) Close() error { c.once.Do(func() { close(c.done) }); return nil }

// TestCloseStuck: closing a stream does not wait for a connection that
// hangs.
func TestCloseStuck(t *testing.T) {
	conn := &stuckConn{stuck: make(chan struct{}), done: make(chan struct{})}
	s := New(conn, true, nil)
	defer s.Close()
	st, err := s.Open("x")
	if err != nil {
		t.Fatal(err)
	}
	close(conn.stuck)
	go st.Write([]byte("held up"))
	time.Sleep(20 * time.Millisecond)
	closed := make(chan struct{})
	go func() { st.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("Close waits for the connection")
	}
}

// slowConn takes a while to close, as an ssh that has to be killed.
type slowConn struct {
	stuckConn
	closing chan struct{}
}

func (c *slowConn) Close() error { <-c.closing; return c.stuckConn.Close() }

// TestFailSlowClose: the streams of a session that ends do not wait for its
// connection to close.
func TestFailSlowClose(t *testing.T) {
	conn := &slowConn{stuckConn{stuck: make(chan struct{}), done: make(chan struct{})}, make(chan struct{})}
	s := New(conn, true, nil)
	st, err := s.Open("x")
	if err != nil {
		t.Fatal(err)
	}
	go s.Close()
	defer close(conn.closing)
	read := make(chan struct{})
	go func() { st.Read(make([]byte, 1)); close(read) }()
	select {
	case <-read:
	case <-time.After(3 * time.Second):
		t.Fatal("Read waits for the connection to close")
	}
}
