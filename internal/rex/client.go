package rex

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"lex/internal/mux"
)

// Client is a control connection to the server.
type Client struct {
	conn net.Conn // wmu guards it
	// dial connects to the server again, for the client's streams and,
	// with reconnect, for the client once the connection is lost.
	dial      func() (net.Conn, error)
	reconnect bool
	onStatus  func(online bool)

	wmu     sync.Mutex
	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan Response
	err     error
	// up is closed while the client is connected, and replaced by an open
	// one while it connects again; stop is closed by Close, and closed
	// once the client is done for good.
	up       chan struct{}
	stop     chan struct{}
	stopOnce sync.Once
	closed   chan struct{}
	// upAt is when the client connected last, and wait how long it waits
	// before it dials again after connections that ended at once; only the
	// reading goroutine uses them.
	upAt time.Time
	wait time.Duration
	// refused is why the other side ended the last connection, when it
	// told so and answered nothing since; mu guards it.
	refused error
	// server is when the server started, as it last said, for a stream to
	// tell whether it is another than the one it attached to.
	server atomic.Int64
}

// Options make a client of a server reached otherwise than through the
// local socket, as one on another machine.
type Options struct {
	// Dial connects to the server: the client's control connection, and
	// one for each stream.
	Dial func() (net.Conn, error)
	// Reconnect has the client dial again when its connection is lost,
	// until it is closed, and its streams attach again: what the server
	// prints meanwhile they show at once, as a window attaching does.
	Reconnect bool
	// OnStatus, when set, is called as the client loses its connection
	// (false) and has it again (true), from a goroutine of its own.
	OnStatus func(online bool)
}

// ErrOffline is the error of requests made while a client connects again.
var ErrOffline = errors.New("rex: connecting to the server again")

// ErrLost is the error of requests whose connection was lost before the
// server answered.
var ErrLost = errors.New("rex: connection to the server lost")

// ConnectWith connects to the server o.Dial reaches.
func ConnectWith(o Options) (*Client, error) {
	conn, err := o.Dial()
	if err != nil {
		return nil, err
	}
	return newClient(conn, o), nil
}

// Connect connects to the server, starting one in the background when
// none runs.
func Connect() (*Client, error) {
	conn, err := dialServer()
	if err != nil {
		return nil, err
	}
	return newClient(conn, Options{Dial: localDial}), nil
}

// dialServer connects to the server's socket, starting a server in the
// background when none runs.
func dialServer() (net.Conn, error) {
	conn, err := localDial()
	if err == nil {
		return conn, nil
	}
	if errors.Is(err, errForeign) {
		return nil, err // which no server started here gets past
	}
	if err := Spawn(); err != nil {
		return nil, fmt.Errorf("rex: starting the server: %w", err)
	}
	spawned := time.Now()
	deadline := spawned.Add(5 * time.Second)
	for {
		time.Sleep(30 * time.Millisecond)
		conn, err = localDial()
		if err == nil {
			return conn, nil
		}
		// A server still ending its sessions keeps the one started here
		// from running: start another once it may be gone.
		if time.Since(spawned) > time.Second {
			spawned = time.Now()
			Spawn()
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("rex: connecting to the server: %w", err)
		}
	}
}

// Dial connects to the server that runs, starting none.
func Dial() (*Client, error) {
	conn, err := localDial()
	if err != nil {
		return nil, err
	}
	return newClient(conn, Options{Dial: localDial}), nil
}

func newClient(conn net.Conn, o Options) *Client {
	c := &Client{
		conn: conn, dial: o.Dial, reconnect: o.Reconnect, onStatus: o.OnStatus,
		pending: map[int64]chan Response{},
		up:      make(chan struct{}), stop: make(chan struct{}), closed: make(chan struct{}),
	}
	close(c.up)
	go c.read(conn)
	return c
}

// localDial connects to the server on this machine. net.Dial would do too,
// and add Go's DNS resolver to lex-server, which looks up no names.
func localDial() (net.Conn, error) {
	sock, shared := socketPath()
	conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		return nil, err // and not a nil *UnixConn
	}
	if shared {
		if err := checkPeer(conn, os.Geteuid()); err != nil {
			conn.Close()
			return nil, fmt.Errorf("%s: %w", sock, err)
		}
	}
	return conn, nil
}

// Executable returns the path of the running executable and when it was
// modified last: the AppImage's, when one runs it.
func Executable() (string, time.Time) {
	exe := appImage()
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return "", time.Time{}
		}
		if p, err := filepath.EvalSymlinks(exe); err == nil {
			exe = p
		}
	}
	st, err := os.Stat(exe)
	if err != nil {
		return exe, time.Time{}
	}
	return exe, st.ModTime()
}

// Restart shuts the server down, ending its sessions, waits for it to
// exit, and connects to a new one.
func (c *Client) Restart(pid int) (*Client, error) {
	c.Shutdown()
	c.Close()
	deadline := time.Now().Add(3 * time.Second)
	for pid > 0 && processAlive(pid) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	return Connect()
}

// Closed is closed once the connection to the server is lost, or, for a
// client that connects again, once it is closed.
func (c *Client) Closed() <-chan struct{} { return c.closed }

// Online tells whether the client is connected, rather than connecting
// again.
func (c *Client) Online() bool { return c.online() != nil }

// online returns up while the client is connected, which is another for
// each connection it has, or nil.
func (c *Client) online() chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-c.up:
		return c.up
	default:
		return nil
	}
}

// Refused returns why the server cannot be used though the machine is
// reached, as when the bridge there cannot start it, or nil.
func (c *Client) Refused() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.refused
}

// waitOnline waits until the client is connected, and fails once it is
// closed.
func (c *Client) waitOnline() error {
	c.mu.Lock()
	up := c.up
	c.mu.Unlock()
	select {
	case <-up:
		return nil
	case <-c.stop:
		return net.ErrClosed
	}
}

// read reads the responses of the connections the client has, one after
// the other.
func (c *Client) read(conn net.Conn) {
	for {
		err := c.readConn(conn)
		conn.Close() // or the link to another machine keeps its lost stream
		select {
		case <-c.stop:
		default:
			if c.reconnect {
				if conn = c.redial(); conn != nil {
					continue
				}
			}
		}
		c.mu.Lock()
		c.err = err
		c.mu.Unlock()
		close(c.closed)
		return
	}
}

// redial dials until it connects, and returns the connection, or nil once
// the client is closed.
func (c *Client) redial() net.Conn {
	c.mu.Lock()
	c.up = make(chan struct{})
	c.mu.Unlock()
	if c.onStatus != nil {
		c.onStatus(false)
	}
	const minWait = 250 * time.Millisecond
	if time.Since(c.upAt) > 5*time.Second {
		c.wait = 0
	} else {
		// Up and lost at once, as when the machine cannot start its
		// server, which a bridge tells by closing what it was asked for.
		select {
		case <-c.stop:
			return nil
		case <-time.After(c.wait):
		}
		c.wait = min(max(c.wait*2, minWait), 5*time.Second)
	}
	wait := minWait
	for {
		conn, err := c.dial()
		if err == nil {
			c.wmu.Lock()
			c.conn = conn
			c.wmu.Unlock()
			select {
			case <-c.stop: // closed while dialing
				conn.Close()
				return nil
			default:
			}
			c.upAt = time.Now()
			c.mu.Lock()
			close(c.up)
			c.mu.Unlock()
			if c.onStatus != nil {
				c.onStatus(true)
			}
			return conn
		}
		select {
		case <-c.stop:
			return nil
		case <-time.After(wait):
		}
		// Soon again: a link that had to log in is up without a word.
		wait = min(wait*2, time.Second)
	}
}

// readConn reads the responses of conn until it fails, and then fails
// the requests waiting.
func (c *Client) readConn(conn net.Conn) error {
	r := bufio.NewReaderSize(conn, 64<<10) // longer lines take more
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			c.mu.Lock()
			if e, ok := errors.AsType[*mux.ClosedError](err); ok {
				c.refused = e
			}
			for id, ch := range c.pending {
				ch <- Response{ID: id, lost: true}
				delete(c.pending, id)
			}
			c.mu.Unlock()
			return err
		}
		var res Response
		if json.Unmarshal(line, &res) != nil {
			continue
		}
		c.mu.Lock()
		c.refused = nil
		ch := c.pending[res.ID]
		delete(c.pending, res.ID)
		c.mu.Unlock()
		if ch != nil {
			ch <- res
		}
	}
}

// sendTimeout is how long a send waits for the program to read it.
const sendTimeout = 2 * time.Minute

// call sends a request and decodes the response's data into out.
func (c *Client) call(req Request, out any) error {
	ch := make(chan Response, 1)
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return ErrLost
	}
	select {
	case <-c.up:
	default:
		c.mu.Unlock()
		return ErrOffline
	}
	c.nextID++
	req.ID = c.nextID
	c.pending[req.ID] = ch
	c.mu.Unlock()
	b, _ := json.Marshal(req)
	c.wmu.Lock()
	_, err := c.conn.Write(append(b, '\n'))
	c.wmu.Unlock()
	if err != nil {
		c.mu.Lock()
		delete(c.pending, req.ID)
		c.mu.Unlock()
		return fmt.Errorf("%w: %w", ErrLost, err)
	}
	var res Response
	timeout := 15 * time.Second
	send := req.Op == "send" || req.Op == "sendEnter"
	if send {
		timeout = sendTimeout // a program may take its time to read it
	}
	select {
	case res = <-ch:
	case <-time.After(timeout):
		c.mu.Lock()
		delete(c.pending, req.ID)
		c.mu.Unlock()
		if send {
			return errors.New("the pane's program has not read everything yet: it still gets the rest once it reads, so do not send it again")
		}
		return fmt.Errorf("rex: %s timed out", req.Op)
	}
	if res.lost {
		return ErrLost
	}
	if res.Error != "" {
		return errors.New(res.Error)
	}
	if out != nil && len(res.Data) > 0 {
		return json.Unmarshal(res.Data, out)
	}
	return nil
}

func (c *Client) Hello() (h Hello, err error) {
	if err = c.call(Request{Op: "hello"}, &h); err == nil {
		c.server.Store(h.Started.UnixNano())
	}
	return
}

func (c *Client) List() (s []SessionInfo, err error) {
	err = c.call(Request{Op: "list"}, &s)
	return
}

func (c *Client) Create(o CreateOptions) (s SessionInfo, err error) {
	err = c.call(Request{Op: "create", Create: &o}, &s)
	return
}

func (c *Client) Kill(sid string) error { return c.call(Request{Op: "kill", SID: sid}, nil) }

func (c *Client) Resize(sid string, cols, rows int) error {
	return c.call(Request{Op: "resize", SID: sid, Cols: cols, Rows: rows}, nil)
}

// Seen tells the server that the user saw that a session's program is done
// or failed (SessionInfo.Status), for every window to show.
func (c *Client) Seen(sid string) error { return c.call(Request{Op: "seen", SID: sid}, nil) }

// Resume goes on with the agent the session offers (SessionInfo.Resume),
// and Dismiss drops the offer.
func (c *Client) Resume(sid string) error { return c.call(Request{Op: "resume", SID: sid}, nil) }

func (c *Client) Dismiss(sid string) error { return c.call(Request{Op: "dismiss", SID: sid}, nil) }

// Focus asks the app to show the session's pane, and Focused tells that it
// did. ref is a session's ID or the start of one.
func (c *Client) Focus(ref string) error { return c.call(Request{Op: "focus", SID: ref}, nil) }

func (c *Client) Focused(sid string) error { return c.call(Request{Op: "focused", SID: sid}, nil) }

// CloseSession ends a session the lex command opened, or with force any.
func (c *Client) CloseSession(ref string, force bool) error {
	return c.call(Request{Op: "close", SID: ref, Force: force}, nil)
}

func (c *Client) Layout() (json.RawMessage, error) {
	var l json.RawMessage
	err := c.call(Request{Op: "getLayout"}, &l)
	return l, err
}

func (c *Client) SetLayout(l json.RawMessage) error {
	return c.call(Request{Op: "setLayout", Layout: l}, nil)
}

// Send types data into the pane ref, a session's ID or the start of one;
// as a paste when paste is set.
func (c *Client) Send(ref string, data []byte, paste bool) error {
	return c.SendWith(ref, data, SendOptions{Paste: paste})
}

// SendEnter types data into the pane ref as Send does, then presses Enter
// as a key of its own, with nothing another command sends in between.
func (c *Client) SendEnter(ref string, data []byte, paste bool) error {
	return c.SendWith(ref, data, SendOptions{Paste: paste, Enter: true})
}

// SendWith types data into the pane ref as o says. When its program waits
// for the user, it types nothing without o.Answer (WaitsForUser), but for
// Esc and Ctrl+C. While the user types there it waits for them to pause, for
// sendWaits at most (UserTypes).
func (c *Client) SendWith(ref string, data []byte, o SendOptions) error {
	for end := time.Now().Add(sendWaits); ; time.Sleep(200 * time.Millisecond) {
		if err := c.sendOnce(ref, data, o); !UserTypes(err) || time.Now().After(end) {
			return err
		}
	}
}

const sendWaits = 30 * time.Second

func (c *Client) sendOnce(ref string, data []byte, o SendOptions) error {
	req := Request{Op: "send", SID: ref, Data: data, Paste: o.Paste, Keys: o.Keys, Answer: o.Answer}
	if o.Enter {
		req.Op = "sendEnter"
	}
	err := c.call(req, nil)
	if err == nil || !o.Enter || !strings.Contains(err.Error(), "unknown op") {
		return err
	}
	// The server of an older Lex, which outlived it: in two requests.
	if len(data) > 0 {
		if err := c.Send(ref, data, o.Paste); err != nil {
			return err
		}
		time.Sleep(EnterDelay)
	}
	return c.Send(ref, []byte("\r"), false)
}

// SendKeys presses keys, as KeyBytes gives them, in the pane ref.
func (c *Client) SendKeys(ref string, keys []byte) error {
	return c.SendWith(ref, keys, SendOptions{Keys: true})
}

// Capture returns the text the pane ref shows: its last lines, as many as
// it is high, or lines, or all of them.
func (c *Client) Capture(ref string, lines int, all bool) (cp Capture, err error) {
	err = c.call(Request{Op: "capture", SID: ref, Lines: lines, All: all}, &cp)
	return
}

// AuthorizeKey adds the public key line key to the server user's
// ~/.ssh/authorized_keys, if it is not there yet.
func (c *Client) AuthorizeKey(key string) error {
	return c.call(Request{Op: "authorize", Data: []byte(key)}, nil)
}

func (c *Client) Shutdown() error { return c.call(Request{Op: "shutdown"}, nil) }

// Close closes the connection; the sessions go on.
func (c *Client) Close() error {
	c.stopOnce.Do(func() { close(c.stop) })
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.conn.Close()
}

// Stream is a session attached to, for a terminal's Conn: it attaches
// once it knows the size of the screen, from the first Resize, or after
// a moment at the size it had last. When its connection ends while its
// session lives, as when the server dropped it for reading too slowly, it
// attaches again, once the client connected again if that lost its
// connection too: it resets the terminal, which the session's screen is
// drawn on anew. What is typed meanwhile is dropped rather than typed late,
// if the client lost its connection; else, as when another server took the
// place of the session's, the stream attaches again at once, and types it.
type Stream struct {
	c        *Client
	sid      string
	attachMu sync.Mutex // one attach at a time
	mu       sync.Mutex
	cond     *sync.Cond
	conn     net.Conn
	err      error
	closed   bool
	// attached tells that the stream attached once, or tried to; replay is
	// what Read returns before what the session prints, after it attached
	// again.
	attached bool
	replay   []byte
	// held is what was typed since the stream's connection ended, first at
	// heldAt, when the client's connection was heldOn (Client.up).
	held   []byte
	heldAt time.Time
	heldOn chan struct{}
	// lost tells that the stream ended with the connection to the server
	// rather than with its session.
	lost bool
	// server is the one its session is of (Client.server), and restarted
	// tells that the stream ended as another took its place.
	server    int64
	restarted bool
	// cols and rows are the terminal's size; sentCols and sentRows the
	// size the server was told last.
	cols, rows         int
	sentCols, sentRows int

	// OnData, when set, is called with the size of what the session
	// prints, from the reading goroutine.
	OnData func(n int)
}

// resetTerminal resets the terminal a stream that attached again shows,
// before the session's screen is drawn on it: its modes, its screen and
// its scrollback, which the snapshot brings back.
const resetTerminal = "\x1bc\x1b[3J"

// Stream returns a stream of the session sid, which attaches lazily.
func (c *Client) Stream(sid string, cols, rows int) *Stream {
	s := &Stream{c: c, sid: sid, cols: cols, rows: rows, server: c.server.Load()}
	s.cond = sync.NewCond(&s.mu)
	time.AfterFunc(400*time.Millisecond, func() {
		s.attach()
		s.sync()
	})
	return s
}

// dialAttach connects to the server and attaches to the session.
func (s *Stream) dialAttach(cols, rows int) (net.Conn, error) {
	return s.c.open(Attach{Op: "attach", SID: s.sid, Cols: cols, Rows: rows})
}

// open makes a connection of its own to the server for what first, its
// first line, asks, and returns it once the server agreed.
func (c *Client) open(first any) (net.Conn, error) {
	conn, err := c.dial()
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(first)
	if _, err = conn.Write(append(b, '\n')); err == nil {
		err = readOK(conn)
	}
	if err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// attach attaches to the session at the terminal's size, once. When that
// fails, as the link drops meanwhile, the stream goes on as one that lost
// its connection: the session most likely lives, and its stream must not end
// as if it had ended.
func (s *Stream) attach() {
	s.mu.Lock()
	attached := s.attached
	s.mu.Unlock()
	if attached {
		return // and does not wait on an attach to come
	}
	s.attachMu.Lock()
	defer s.attachMu.Unlock()
	s.mu.Lock()
	if s.conn != nil || s.err != nil || s.closed || s.attached {
		s.mu.Unlock()
		return
	}
	cols, rows := s.cols, s.rows
	s.mu.Unlock()
	conn, err := s.dialAttach(cols, rows)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		if err == nil {
			conn.Close()
		}
		return
	}
	s.attached = true
	if err != nil {
		go func() { // the caller may be the main thread
			if !s.again() {
				s.mu.Lock()
				s.err = err
				s.cond.Broadcast()
				s.mu.Unlock()
			}
		}()
		return
	}
	s.conn, s.sentCols, s.sentRows = conn, cols, rows
	s.cond.Broadcast()
}

// reattach attaches the stream again after its connection old failed. Only
// the reading goroutine calls it, which had old from the stream: neither
// attach nor its goroutine does anything then.
func (s *Stream) reattach(old net.Conn) bool {
	old.Close()
	s.mu.Lock()
	if s.conn == old {
		s.conn = nil
	}
	s.mu.Unlock()
	return s.again()
}

// again attaches the stream, which has no connection: once the client is
// connected, while the session lives. It reports whether it did.
func (s *Stream) again() bool {
	for {
		s.mu.Lock()
		closed := s.closed
		s.mu.Unlock()
		if closed || s.c.waitOnline() != nil {
			return false
		}
		infos, err := s.c.List()
		if err != nil && !s.c.reconnect {
			s.mu.Lock()
			s.lost = true
			s.mu.Unlock()
			return false
		}
		if err != nil {
			// The client lost its connection again, or has yet to see
			// that it lost it.
			time.Sleep(200 * time.Millisecond)
			continue
		}
		if !liveSession(infos, s.sid) {
			h, err := s.c.Hello()
			if err != nil {
				continue // lost again
			}
			s.mu.Lock()
			s.restarted = s.server != 0 && h.Started.UnixNano() != s.server
			s.mu.Unlock()
			return false
		}
		s.mu.Lock()
		cols, rows := s.cols, s.rows
		s.mu.Unlock()
		conn, err := s.dialAttach(cols, rows)
		if err != nil {
			time.Sleep(200 * time.Millisecond)
			continue
		}
		s.mu.Lock()
		for !s.closed {
			p := s.takeHeld()
			if len(p) == 0 {
				break
			}
			s.mu.Unlock()
			conn.Write(p) // before what Write is given once it has conn
			s.mu.Lock()
		}
		if s.closed {
			s.mu.Unlock()
			conn.Close()
			return false
		}
		s.conn, s.sentCols, s.sentRows = conn, cols, rows
		s.replay = []byte(resetTerminal)
		s.cond.Broadcast()
		s.mu.Unlock()
		go s.sync() // the terminal may have another size since
		return true
	}
}

// What is typed while a stream attaches again is held for so long, and so
// much of it, that it is neither typed late nor fills a connection.
const (
	maxHeldTime = 5 * time.Second
	maxHeld     = 64 << 10
)

// hold keeps p, typed while the stream has no connection, until it attached
// again, if the client has its own. s.mu is held.
func (s *Stream) hold(p []byte) {
	on := s.c.online()
	if on == nil {
		return
	}
	if on != s.heldOn || len(s.held) == 0 {
		s.held, s.heldAt, s.heldOn = nil, time.Now(), on
	}
	if s.held = append(s.held, p...); len(s.held) > maxHeld {
		s.held, s.heldAt = s.held[:maxHeld], time.Time{} // all of a paste, or none
	}
}

// takeHeld returns what is still to be typed of what hold kept: nothing
// once the client lost its connection. s.mu is held.
func (s *Stream) takeHeld() []byte {
	p := s.held
	s.held = nil
	if s.heldOn != s.c.online() || time.Since(s.heldAt) > maxHeldTime {
		return nil
	}
	return p
}

func liveSession(infos []SessionInfo, sid string) bool {
	for _, in := range infos {
		if in.ID == sid {
			return !in.Exited
		}
	}
	return false
}

// sync tells the server the terminal's size, once attached, when it was
// told another.
func (s *Stream) sync() error {
	s.mu.Lock()
	if s.conn == nil || s.cols == s.sentCols && s.rows == s.sentRows {
		s.mu.Unlock()
		return nil
	}
	cols, rows := s.cols, s.rows
	s.sentCols, s.sentRows = cols, rows
	s.mu.Unlock()
	return s.c.Resize(s.sid, cols, rows)
}

// readOK reads the server's answer to open, a byte at a time so as
// to read nothing past it.
func readOK(conn net.Conn) error {
	var line []byte
	b := make([]byte, 1)
	for {
		if _, err := conn.Read(b); err != nil {
			return err
		}
		if b[0] == '\n' {
			break
		}
		line = append(line, b[0])
		if len(line) > 4096 {
			return errors.New("rex: bad answer")
		}
	}
	var res struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(line, &res); err != nil {
		return err
	}
	if !res.OK {
		return errors.New(res.Error)
	}
	return nil
}

func (s *Stream) wait() (net.Conn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for s.conn == nil && s.err == nil && !s.closed {
		s.cond.Wait()
	}
	if s.closed {
		return nil, io.EOF
	}
	return s.conn, s.err
}

func (s *Stream) Read(p []byte) (int, error) {
	for {
		conn, err := s.wait()
		if err != nil {
			return 0, err
		}
		s.mu.Lock()
		if len(s.replay) > 0 {
			n := copy(p, s.replay)
			s.replay = s.replay[n:]
			s.mu.Unlock()
			return n, nil
		}
		s.mu.Unlock()
		n, err := conn.Read(p)
		if n > 0 && s.OnData != nil {
			s.OnData(n)
		}
		if err == nil || n > 0 {
			return n, err
		}
		if !s.reattach(conn) {
			s.mu.Lock()
			if s.err == nil {
				s.err = err
			}
			s.mu.Unlock()
			return 0, err
		}
	}
}

// Restarted tells that the stream ended because the server was started
// anew, as after a reboot of its machine, and has none of its sessions.
func (s *Stream) Restarted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.restarted
}

// Lost tells that the stream ended with the connection to the server,
// which the client does not make again: not that its session did.
func (s *Stream) Lost() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lost
}

// Write types p into the session, or once the stream attached again, if
// that is soon.
func (s *Stream) Write(p []byte) (int, error) {
	s.mu.Lock()
	if s.attached && !s.closed {
		defer s.mu.Unlock()
		for rest := p; ; {
			conn := s.conn
			if conn == nil {
				s.hold(rest)
				return len(p), nil
			}
			s.mu.Unlock()
			n, err := conn.Write(rest)
			s.mu.Lock()
			if err == nil || s.closed {
				return len(p), nil
			}
			rest = rest[n:]
			if s.conn == conn {
				// It ended, which Read has yet to see.
				s.hold(rest)
				return len(p), nil
			}
		}
	}
	s.mu.Unlock()
	conn, err := s.wait()
	if err != nil {
		return 0, err
	}
	return conn.Write(p)
}

// Resize tells the session the size of the screen, attaching first.
func (s *Stream) Resize(cols, rows int) error {
	s.mu.Lock()
	s.cols, s.rows = cols, rows
	s.mu.Unlock()
	s.attach()
	return s.sync()
}

// Close detaches; the session goes on.
func (s *Stream) Close() error {
	s.mu.Lock()
	s.closed = true
	conn := s.conn
	s.cond.Broadcast()
	s.mu.Unlock()
	if conn != nil {
		return conn.Close()
	}
	return nil
}

// Size returns the size the session was last given.
func (s *Stream) Size() (cols, rows int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cols, s.rows
}
