// Package mux carries many streams over one connection, as Lex's link to a
// session server on another machine does over the standard input and
// output of one ssh: the control connection and one connection per pane,
// without a handshake each. Each stream has a window of what may be sent
// before its reader takes it, so that a pane printing fast holds up no
// other, and pings tell a link that went silent from a quiet one.
//
// A frame is a type, a stream's ID and a length, then as many bytes:
//
//	type (1 byte) | stream ID (4 bytes) | length (4 bytes) | payload
//
// Open opens a stream (its payload names what it is for), Data carries its
// bytes, Close ends it both ways (its payload, when any, is why), Window
// lets the other side send as many more bytes, and Ping asks for a Pong.
// Frames of other types are ignored, for the versions to come.
package mux

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// Frame types.
const (
	frameOpen byte = 1 + iota
	frameData
	frameClose
	frameWindow
	framePing
	framePong
)

const (
	headerSize = 9
	// maxPayload is the largest frame's payload.
	maxPayload = 32 << 10
	// window is how many bytes of a stream may be on their way, or wait
	// for its reader.
	window = 256 << 10
	// maxKept is how much room a stream whose reader took all keeps for
	// what comes next.
	maxKept = 64 << 10
)

var (
	// ErrClosed is the error of a session closed, or of a stream closed
	// on this side.
	ErrClosed = errors.New("mux: closed")
	// ErrTimeout is the error of a session whose link was silent longer
	// than KeepAlive allows.
	ErrTimeout  = errors.New("mux: the link went silent")
	errProtocol = errors.New("mux: protocol error")
)

// Session is one side of a connection carrying streams.
type Session struct {
	conn   io.ReadWriteCloser
	accept func(*Stream)

	wmu sync.Mutex // one frame at a time
	out []byte     // the frame being written, whose room the next takes

	mu      sync.Mutex
	streams map[uint32]*Stream
	nextID  uint32

	// ctl holds the frames the reading goroutine sends, which a writing
	// goroutine of its own writes: the reader never waits on the
	// connection, so that two sides writing at once never both stop
	// reading.
	ctlMu  sync.Mutex
	ctl    []frame
	ctlSig chan struct{}

	lastRead  atomic.Int64
	done      chan struct{}
	closeOnce sync.Once
	err       error
}

// New starts a session on conn. The two sides of a connection give
// different values of client, so that the streams they open take different
// IDs. accept, when set, is called on a goroutine of its own for each
// stream the other side opens; without it, those are refused.
func New(conn io.ReadWriteCloser, client bool, accept func(*Stream)) *Session {
	s := &Session{
		conn: conn, accept: accept, streams: map[uint32]*Stream{},
		ctlSig: make(chan struct{}, 1), done: make(chan struct{}),
		nextID: 2,
	}
	if client {
		s.nextID = 1
	}
	s.lastRead.Store(time.Now().UnixNano())
	go s.read()
	go s.writeCtl()
	return s
}

// Done is closed once the session ends; Err then says why.
func (s *Session) Done() <-chan struct{} { return s.done }

// Err returns why the session ended: ErrClosed when Close ended it.
func (s *Session) Err() error {
	select {
	case <-s.done:
		return s.err
	default:
		return nil
	}
}

// Close ends the session and its streams, and closes the connection.
func (s *Session) Close() error {
	s.fail(ErrClosed)
	return nil
}

// fail ends the session with err.
func (s *Session) fail(err error) {
	s.closeOnce.Do(func() {
		s.err = err
		close(s.done)
		// The streams end first: closing the connection may take a while,
		// as it does for an ssh that hangs.
		s.mu.Lock()
		all := make([]*Stream, 0, len(s.streams))
		for _, st := range s.streams {
			all = append(all, st)
		}
		s.mu.Unlock()
		for _, st := range all {
			st.mu.Lock()
			st.dead = err
			st.cond.Broadcast()
			st.mu.Unlock()
		}
		s.conn.Close()
	})
}

// KeepAlive pings the other side every interval, and ends the session
// with ErrTimeout once nothing came from it for timeout: any frame tells
// that the link lives, a Pong when nothing else comes. It returns when the
// session ends.
func (s *Session) KeepAlive(interval, timeout time.Duration) {
	// It looks more often than it pings, to end the session on time.
	const looks = 10
	t := time.NewTicker(interval / looks)
	defer t.Stop()
	for n := 1; ; n++ {
		select {
		case <-s.done:
			return
		case <-t.C:
		}
		if time.Since(time.Unix(0, s.lastRead.Load())) > timeout {
			s.fail(ErrTimeout)
			return
		}
		if n%looks == 0 {
			s.sendCtl(frame{framePing, 0, nil})
		}
	}
}

// Open opens a stream; target tells the other side what it is for.
func (s *Session) Open(target string) (*Stream, error) {
	s.mu.Lock()
	if s.Err() != nil {
		s.mu.Unlock()
		return nil, s.Err()
	}
	id := s.nextID
	s.nextID += 2
	st := newStream(s, id, target)
	s.streams[id] = st
	s.mu.Unlock()
	if err := s.write(frame{frameOpen, id, []byte(target)}); err != nil {
		return nil, err
	}
	return st, nil
}

func (s *Session) remove(id uint32) {
	s.mu.Lock()
	delete(s.streams, id)
	s.mu.Unlock()
}

func (s *Session) stream(id uint32) *Stream {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.streams[id]
}

// frame is a frame to send: its type, stream and payload.
type frame struct {
	typ byte
	id  uint32
	p   []byte
}

// append adds the frame's bytes to b.
func (f frame) append(b []byte) []byte {
	b = binary.BigEndian.AppendUint32(append(b, f.typ), f.id)
	b = binary.BigEndian.AppendUint32(b, uint32(len(f.p)))
	return append(b, f.p...)
}

// write writes a frame, waiting for the connection: not from the reading
// goroutine, which sends with sendCtl.
func (s *Session) write(f frame) error {
	if err := s.Err(); err != nil {
		return err
	}
	s.wmu.Lock()
	s.out = f.append(s.out[:0])
	_, err := s.conn.Write(s.out)
	s.wmu.Unlock()
	if err != nil {
		s.fail(err)
		return s.Err()
	}
	return nil
}

// sendCtl has the writing goroutine of control frames write f.
func (s *Session) sendCtl(f frame) {
	s.ctlMu.Lock()
	s.ctl = append(s.ctl, f)
	s.ctlMu.Unlock()
	select {
	case s.ctlSig <- struct{}{}:
	default:
	}
}

func (s *Session) writeCtl() {
	for {
		select {
		case <-s.done:
			return
		case <-s.ctlSig:
		}
		s.ctlMu.Lock()
		q := s.ctl
		s.ctl = nil
		s.ctlMu.Unlock()
		for _, f := range q {
			if s.write(f) != nil {
				return
			}
		}
	}
}

func (s *Session) read() {
	r := bufio.NewReaderSize(s.conn, 64<<10)
	var hdr [headerSize]byte
	buf := make([]byte, maxPayload) // each payload is copied where it goes
	for {
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			s.fail(err)
			return
		}
		typ, id, n := hdr[0], binary.BigEndian.Uint32(hdr[1:5]), binary.BigEndian.Uint32(hdr[5:9])
		if n > maxPayload {
			s.fail(errProtocol)
			return
		}
		p := buf[:n]
		if _, err := io.ReadFull(r, p); err != nil {
			s.fail(err)
			return
		}
		s.lastRead.Store(time.Now().UnixNano())
		switch typ {
		case frameOpen:
			if s.accept == nil {
				s.sendCtl(frame{frameClose, id, []byte("mux: streams are not accepted")})
				continue
			}
			s.mu.Lock()
			if s.Err() != nil {
				s.mu.Unlock()
				return // nothing would end the stream any more
			}
			_, taken := s.streams[id]
			st := newStream(s, id, string(p))
			if !taken {
				s.streams[id] = st
			}
			s.mu.Unlock()
			if taken {
				s.fail(errProtocol)
				return
			}
			go s.accept(st)
		case frameData:
			if st := s.stream(id); st != nil && !st.push(p) {
				s.fail(errProtocol)
				return
			}
		case frameClose:
			if st := s.stream(id); st != nil {
				st.remoteClose(string(p))
			}
		case frameWindow:
			if st := s.stream(id); st != nil && n == 4 {
				st.grant(int(binary.BigEndian.Uint32(p)))
			}
		case framePing:
			s.sendCtl(frame{framePong, 0, nil})
		}
	}
}

// Stream is a connection carried by a session. It is a net.Conn whose
// deadlines are not supported: their methods do nothing.
type Stream struct {
	s      *Session
	id     uint32
	target string

	mu   sync.Mutex
	cond *sync.Cond
	// buf is what came and was not read yet; consumed is what was read
	// since the other side was last told to send more.
	buf      bytes.Buffer
	consumed int
	// sendWin is how many bytes may still be sent.
	sendWin int
	// lclosed tells that this side closed the stream, rclosed that the
	// other did, with rerr as why; dead is the error of a session that
	// ended.
	lclosed, rclosed bool
	rerr             string
	dead             error
}

func newStream(s *Session, id uint32, target string) *Stream {
	st := &Stream{s: s, id: id, target: target, sendWin: window}
	st.cond = sync.NewCond(&st.mu)
	return st
}

// Target returns what the side that opened the stream named it for.
func (st *Stream) Target() string { return st.target }

// push takes data that came, and reports whether it fit the window.
func (st *Stream) push(p []byte) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.lclosed {
		return true
	}
	if st.buf.Len()+len(p) > window {
		return false
	}
	st.buf.Write(p)
	st.cond.Broadcast()
	return true
}

func (st *Stream) grant(n int) {
	st.mu.Lock()
	st.sendWin += n
	st.cond.Broadcast()
	st.mu.Unlock()
}

func (st *Stream) remoteClose(why string) {
	st.mu.Lock()
	st.rclosed, st.rerr = true, why
	lclosed := st.lclosed
	st.cond.Broadcast()
	st.mu.Unlock()
	if lclosed {
		st.s.remove(st.id)
	}
}

// Read reads what the other side wrote. Once it closed the stream and all
// was read, Read returns io.EOF, or the error it closed it with.
func (st *Stream) Read(p []byte) (int, error) {
	st.mu.Lock()
	for st.buf.Len() == 0 && !st.rclosed && !st.lclosed && st.dead == nil {
		st.cond.Wait()
	}
	switch {
	case st.lclosed:
		st.mu.Unlock()
		return 0, ErrClosed
	case st.buf.Len() > 0:
	case st.rclosed:
		why := st.rerr
		st.mu.Unlock()
		if why != "" {
			return 0, &ClosedError{Why: why}
		}
		return 0, io.EOF
	default:
		err := st.dead
		st.mu.Unlock()
		return 0, err
	}
	n, _ := st.buf.Read(p)
	if st.buf.Len() == 0 && st.buf.Cap() > maxKept {
		st.buf = bytes.Buffer{}
	}
	st.consumed += n
	more := 0
	if st.consumed >= window/4 {
		more, st.consumed = st.consumed, 0
	}
	st.mu.Unlock()
	if more > 0 {
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], uint32(more))
		st.s.write(frame{frameWindow, st.id, b[:]})
	}
	return n, nil
}

// Write writes p to the other side, waiting while its window is full.
func (st *Stream) Write(p []byte) (int, error) {
	written := 0
	for len(p) > 0 {
		st.mu.Lock()
		for st.sendWin == 0 && !st.lclosed && !st.rclosed && st.dead == nil {
			st.cond.Wait()
		}
		switch {
		case st.lclosed:
			st.mu.Unlock()
			return written, ErrClosed
		case st.rclosed:
			st.mu.Unlock()
			return written, io.ErrClosedPipe
		case st.dead != nil:
			err := st.dead
			st.mu.Unlock()
			return written, err
		}
		n := min(len(p), st.sendWin, maxPayload)
		st.sendWin -= n
		st.mu.Unlock()
		if err := st.s.write(frame{frameData, st.id, p[:n]}); err != nil {
			return written, err
		}
		written += n
		p = p[n:]
	}
	return written, nil
}

// Close closes the stream both ways.
func (st *Stream) Close() error { return st.CloseWithError("") }

// ClosedError is why the other side closed a stream, as it told with
// CloseWithError.
type ClosedError struct{ Why string }

func (e *ClosedError) Error() string { return e.Why }

// CloseWithError closes the stream, telling the other side why: its reads
// return an error of that text.
func (st *Stream) CloseWithError(why string) error {
	st.mu.Lock()
	if st.lclosed {
		st.mu.Unlock()
		return nil
	}
	st.lclosed = true
	rclosed := st.rclosed
	st.buf = bytes.Buffer{}
	st.cond.Broadcast()
	st.mu.Unlock()
	// Not waiting for the connection, which may hang: the app closes
	// streams from its main thread. What was written before is on its way
	// already, so the frame still comes after it.
	st.s.sendCtl(frame{frameClose, st.id, []byte(why)})
	if rclosed {
		st.s.remove(st.id)
	}
	return nil
}

type addr struct{}

func (addr) Network() string { return "mux" }
func (addr) String() string  { return "mux" }

func (st *Stream) LocalAddr() net.Addr                { return addr{} }
func (st *Stream) RemoteAddr() net.Addr               { return addr{} }
func (st *Stream) SetDeadline(t time.Time) error      { return nil }
func (st *Stream) SetReadDeadline(t time.Time) error  { return nil }
func (st *Stream) SetWriteDeadline(t time.Time) error { return nil }

var _ net.Conn = (*Stream)(nil)
