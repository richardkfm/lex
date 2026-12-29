//go:build darwin || linux || windows

package rex

import (
	"bufio"
	"bytes"
	"errors"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
)

// Before another build takes the server's place (upgrade.go), everything
// the server does stops where nothing is lost: requests are answered, what
// was typed is written, and whoever reads a connection or a terminal parks.
// A process has one server, so what they stop at is the package's.

// gate is held for reading while a request is answered or something is
// typed, and for writing during an upgrade.
var gate sync.RWMutex

// Upgradable tells that another build of this executable can take its
// place: lex-server sets it, on Linux.
var Upgradable bool

// holding is the upgrade under way, or the last one tried: its channel is
// closed when the server goes on after all.
var holding atomic.Pointer[chan struct{}]

// park tells whether a read failed with err only because an upgrade
// stopped it. It tells parked, and returns once the server goes on.
func park(err error, parked chan chan struct{}) bool {
	h := holding.Load()
	if h == nil || !errors.Is(err, os.ErrDeadlineExceeded) {
		return false
	}
	tell(parked, *h)
	<-*h
	return true
}

// tell tells parked that its one reader stopped for the upgrade thaw, in
// place of one before that failed and no longer asked.
func tell(parked chan chan struct{}, thaw chan struct{}) {
	select {
	case <-parked:
	default:
	}
	parked <- thaw
}

// lineConn is a connection that sends requests, a line each.
type lineConn struct {
	conn net.Conn
	r    *bufio.Reader
	// unread is what it sent and no one took, once it parked.
	unread []byte
	parked chan chan struct{}
	gone   chan struct{} // closed once it sends no more lines
	once   sync.Once
}

// lines follows a connection, which sent read already.
func (s *Server) lines(conn net.Conn, read []byte) *lineConn {
	r := bufio.NewReaderSize(&readFirst{read, conn}, 64<<10)
	c := &lineConn{conn: conn, r: r, parked: make(chan chan struct{}, 1), gone: make(chan struct{})}
	s.mu.Lock()
	s.conns[c] = struct{}{}
	s.mu.Unlock()
	return c
}

func (s *Server) release(c *lineConn) {
	c.once.Do(func() { close(c.gone) })
	s.mu.Lock()
	delete(s.conns, c)
	s.mu.Unlock()
}

// readFirst reads first, then conn.
type readFirst struct {
	first []byte
	conn  net.Conn
}

func (r *readFirst) Read(p []byte) (int, error) {
	if len(r.first) == 0 {
		return r.conn.Read(p)
	}
	n := copy(p, r.first)
	r.first = r.first[n:]
	return n, nil
}

// maxLine is the longest line taken, which holds more text than anyone
// sends into a pane. What goes on without a line's end would else take all
// memory, and with it every session.
const maxLine = 256 << 20

// next returns the next line.
func (c *lineConn) next() ([]byte, error) {
	var line []byte
	for {
		more, err := c.r.ReadSlice('\n')
		line = append(line, more...)
		c.unread = line
		if err == bufio.ErrBufferFull && len(line) < maxLine {
			continue
		}
		if err == nil || !park(err, c.parked) {
			return line, err
		}
	}
}

// enter takes the gate for the request in line, which stays unread while
// an upgrade is under way.
func (c *lineConn) enter(line []byte) {
	for !gate.TryRLock() {
		h := holding.Load()
		rest, _ := c.r.Peek(c.r.Buffered())
		c.unread = slices.Concat(line, rest)
		tell(c.parked, *h)
		<-*h
	}
}

// maxUnfinished is the most of a sequence kept for another emulator.
const maxUnfinished = 64 << 10

// unfinished returns the escape sequence or the character that data stops
// in the middle of, if any: an emulator that goes on from a snapshot of
// the screen needs it first, or it would print the rest as text.
func unfinished(data []byte) []byte {
	for {
		i := bytes.IndexByte(data, 0x1b)
		if i < 0 {
			break
		}
		data = data[i:]
		n := sequenceLen(data)
		if n == 0 {
			if len(data) > maxUnfinished {
				return nil
			}
			return bytes.Clone(data)
		}
		data = data[n:]
	}
	for i := 1; i <= min(len(data), utf8.UTFMax-1); i++ {
		if end := data[len(data)-i:]; utf8.RuneStart(end[0]) {
			if !utf8.FullRune(end) {
				return bytes.Clone(end)
			}
			break
		}
	}
	return nil
}

// sequenceLen is the length of the escape sequence data starts with, or 0
// when it goes on after data. One that another cuts short ends there.
func sequenceLen(data []byte) int {
	if len(data) < 2 {
		return 0
	}
	kind := data[1]
	for i, c := range data[1:] {
		at := i + 1
		str := strings.IndexByte("]PX^_", kind) >= 0
		switch {
		case c == 0x1b && str && at == len(data)-1:
			return 0 // it may end the string
		case c == 0x1b:
			return at
		case c == 0x18, c == 0x1a: // CAN and SUB
			return at + 1
		}
		switch {
		case str: // up to ESC, or BEL for OSC
			if c == 0x07 && kind == ']' {
				return at + 1
			}
		case kind == '[':
			if at > 1 && c >= 0x40 && c <= 0x7e {
				return at + 1
			}
		default: // one character, after any intermediate ones
			if c >= 0x30 {
				return at + 1
			}
		}
	}
	return 0
}
