package rex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// An upgrade puts the server of another build of Lex in place of the one
// that runs, whose sessions go on. The process stays and only its program
// is replaced (execve), so the shells remain its children, and it keeps
// what it has open: the terminals, the socket, the lock, and the
// connections that send requests, as of a "lex wait". Windows attach
// again, and type then what they could not before. The rest goes along as a
// handover, in memory only, as it has all that the sessions show.
//
// The new build first restores the screens for a trial, while everything
// goes on. If it fails after all once it took over, the old one comes back
// the same way.

// upgradeEnv names the handover's descriptor to the server taking over.
const upgradeEnv = "LEX_UPGRADE"

// handover is what a server leaves another build's. Builds of different
// age read it: fields are only added, and mean nothing when missing.
type handover struct {
	// From is the server that left it, and Failed why the one meant to
	// take over did not, once it is back with From.
	From     string        `json:"from"`
	Failed   string        `json:"failed,omitempty"`
	Started  time.Time     `json:"started"`
	Lock     int           `json:"lock"`
	Listener int           `json:"listener"`
	Conns    []heldConn    `json:"conns,omitempty"`
	Sessions []heldSession `json:"sessions,omitempty"`
}

// heldConn is a connection that sends requests.
type heldConn struct {
	FD     int    `json:"fd"`
	Unread []byte `json:"unread,omitempty"`
	// Upgrade is the ID of the request that asked for the upgrade.
	Upgrade int64 `json:"upgrade,omitempty"`
}

type heldSession struct {
	ID      string    `json:"id"`
	Shell   string    `json:"shell"`
	Created time.Time `json:"created"`
	PID     int       `json:"pid"`
	FD      int       `json:"fd"` // the terminal's, unless Exited
	Command bool      `json:"command,omitempty"`
	Place   *Place    `json:"place,omitempty"`
	Prompt  string    `json:"prompt,omitempty"`
	Dir     string    `json:"dir"`
	Cols    int       `json:"cols"`
	Rows    int       `json:"rows"`
	// Screen restores the screen, Under the shell's while a full-screen
	// program shows its own, and Tail is the sequence the output stopped in.
	Screen     []byte    `json:"screen,omitempty"`
	Under      []byte    `json:"under,omitempty"`
	Tail       []byte    `json:"tail,omitempty"`
	Alternate  bool      `json:"alternate,omitempty"`
	Paste      bool      `json:"paste,omitempty"`
	AppCursor  bool      `json:"appCursor,omitempty"`
	Output     uint64    `json:"output"`
	Bells      int64     `json:"bells"`
	LastOutput time.Time `json:"lastOutput"`
	LastInput  time.Time `json:"lastInput"`
	Focus      bool      `json:"focus,omitempty"`
	Exited     bool      `json:"exited,omitempty"`
	Waited     bool      `json:"waited,omitempty"`
	Code       int       `json:"code"`
	ExitedAt   time.Time `json:"exitedAt"`

	Token    string         `json:"token"`
	Statuses []heldStatus   `json:"statuses,omitempty"`
	Seen     *ProgramStatus `json:"seen,omitempty"`
	// Resumes is how its agent last said to be resumed, by the process
	// ResumePID at ResumeTime.
	Resumes    *resumeRecord `json:"resumes,omitempty"`
	ResumePID  int           `json:"resumePid,omitempty"`
	ResumeTime int64         `json:"resumeTime,omitempty"`
}

type heldStatus struct {
	ID      string        `json:"id"`
	Status  ProgramStatus `json:"status"`
	Updated time.Time     `json:"updated"`
	Seq     uint64        `json:"seq"`
}

// The times an upgrade waits: for the trial, and for everything to stop.
const (
	trialTime = 30 * time.Second
	holdTime  = 3 * time.Second
)

var errNoUpgrade = errors.New("this session server cannot be replaced while it runs")

// held returns the session as another build's server needs it. With under,
// it has the shell's screen below a full-screen program's too, and leaves
// the emulator showing that (unswitch).
func (s *session) held(under bool) heldSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := heldSession{
		ID: s.id, Shell: s.shell, Created: s.created, PID: s.p.pid(), FD: -1,
		Command: s.command, Place: s.place, Prompt: s.prompt, Dir: s.dir, Cols: s.cols, Rows: s.rows,
		Screen: s.snapshot(), Tail: s.tail,
		Alternate: s.modes.alt, Paste: s.modes.paste, AppCursor: s.modes.appCursor,
		Output: s.output, Bells: s.bells.Load(), LastOutput: s.lastOutput, LastInput: s.lastInput, Focus: s.focus,
		Exited: s.exited, Waited: s.waited, Code: s.code, ExitedAt: s.exitedAt,
		Token: s.status.token, Seen: s.status.seen,
	}
	if under && h.Alternate && !h.Exited {
		s.vt.Feed([]byte("\x1b[?1049l"))
		h.Under = s.snapshot()
	}
	for id, r := range s.status.records {
		h.Statuses = append(h.Statuses, heldStatus{id, r.ProgramStatus, r.updated, r.seq})
	}
	if r := s.status.resume; r != nil {
		h.Resumes, h.ResumePID, h.ResumeTime = r.record, r.pid, r.time
	}
	return h
}

// unswitch shows the full-screen program's screen again.
func (s *session) unswitch(h *heldSession) {
	if h.Under != nil {
		s.mu.Lock()
		s.vt.Feed(slices.Concat([]byte(showAlternate), h.Screen, h.Tail))
		s.mu.Unlock()
	}
}

// restore makes the session h was, which does not run yet. It returns it
// with an error too, as its terminal closes once nothing holds it.
func (h *heldSession) restore() (*session, error) {
	s := &session{
		id: h.ID, shell: h.Shell, created: h.Created, p: adoptPTY(h.FD, h.PID),
		command: h.Command, place: h.Place, prompt: h.Prompt, dir: h.Dir, cols: h.Cols, rows: h.Rows,
		output: h.Output, lastOutput: h.LastOutput, lastInput: h.LastInput, focus: h.Focus,
		exited: h.Exited, waited: h.Waited, code: h.Code, exitedAt: h.ExitedAt,
	}
	st := &s.status
	st.token, st.seen = h.Token, h.Seen
	for _, r := range h.Statuses {
		if st.records == nil {
			st.records = map[string]*statusRecord{}
		}
		st.records[r.ID] = &statusRecord{ProgramStatus: r.Status, updated: r.Updated, seq: r.Seq}
		st.seq = max(st.seq, r.Seq)
	}
	if h.ResumePID != 0 {
		st.resume = &resumeReport{pid: h.ResumePID, time: h.ResumeTime, record: h.Resumes}
	}
	if err := s.emulate(); err != nil {
		return s, fmt.Errorf("the screen of pane %s: %w", h.ID, err)
	}
	if h.Exited && !s.kept() {
		s.vt.Close()
	}
	if h.Under != nil {
		s.vt.Feed(slices.Concat(h.Under, []byte(showAlternate)))
	}
	s.vt.Feed(h.Screen)
	s.modes = modes{alt: h.Alternate, paste: h.Paste, appCursor: h.AppCursor}
	if len(h.Tail) > 0 {
		s.vt.Feed(h.Tail)
		s.modes.feed(h.Tail)
		st.feed(h.Tail, time.Now())
		s.tail = h.Tail
	}
	s.bells.Store(h.Bells)
	return s, nil
}

// TryHandover restores the sessions of a handover for a trial.
func TryHandover(r io.Reader) error {
	var h handover
	if err := json.NewDecoder(r).Decode(&h); err != nil {
		return err
	}
	if err := loadVT(); err != nil {
		return err
	}
	for i := range h.Sessions {
		s, err := h.Sessions[i].restore()
		if err != nil {
			return err
		}
		s.vt.Close()
	}
	return nil
}

// upgrade puts the server exe in place of this one, for the request id of
// the connection by. It returns only when it could not, and the server
// goes on.
func (s *Server) upgrade(exe string, by *lineConn, id int64) error {
	if !Upgradable {
		return errNoUpgrade
	}
	if !filepath.IsAbs(exe) {
		return errors.New("no server to put in its place")
	}
	if !s.upgrading.TryLock() {
		return errors.New("it is being updated already")
	}
	defer s.upgrading.Unlock()

	h := handover{From: s.exe, Started: s.started}
	for _, ss := range s.all() {
		h.Sessions = append(h.Sessions, ss.held(false))
	}
	if err := try(exe, &h); err != nil {
		return fmt.Errorf("the new session server does not run: %w", err)
	}

	thaw := make(chan struct{})
	holding.Store(&thaw)
	defer close(thaw)
	end := time.Now().Add(holdTime)
	for !gate.TryLock() {
		if time.Now().After(end) {
			return errors.New("a file is being sent, or a program does not read what was typed: try again later")
		}
		time.Sleep(5 * time.Millisecond)
	}
	defer gate.Unlock()
	if s.ending.Load() {
		return errors.New("it is ending")
	}

	// Whoever reads stops at a deadline that is over.
	type reader struct {
		deadline func(time.Time) error
		parked   chan chan struct{}
		gone     chan struct{}
	}
	var readers []reader
	hold := func(r reader) {
		readers = append(readers, r)
		r.deadline(time.Unix(1, 0))
	}
	settle := func(from int) error {
		over := time.After(time.Until(end))
		for _, r := range readers[from:] {
			for still := true; still; {
				select {
				case by := <-r.parked:
					still = by != thaw // but for an upgrade that failed
				case <-r.gone:
					still = false
				case <-over:
					return errors.New("it is too busy: try again later")
				}
			}
		}
		return nil
	}
	defer func() {
		for _, r := range readers {
			r.deadline(time.Time{})
		}
	}()
	ln := s.ln.(*net.UnixListener)
	hold(reader{ln.SetDeadline, s.parked, s.quit})
	if err := settle(0); err != nil {
		return err
	}
	select {
	case <-s.quit:
		return errors.New("it is ending")
	default:
	}
	// The windows can send no more, which they notice, and what they did
	// send is typed, while the terminals are still read.
	from := len(readers)
	s.mu.Lock()
	for conn, gone := range s.windows {
		hold(reader{func(time.Time) error { return conn.(*net.UnixConn).CloseRead() }, nil, gone})
	}
	s.mu.Unlock()
	if err := settle(from); err != nil {
		return err
	}
	from = len(readers)
	var conns []*lineConn
	s.mu.Lock()
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		hold(reader{c.conn.SetReadDeadline, c.parked, c.gone})
	}
	all := s.all()
	for _, ss := range all {
		if ss.p.master != nil {
			hold(reader{ss.p.master.SetReadDeadline, ss.parked, ss.read})
		}
	}
	if err := settle(from); err != nil {
		return err
	}

	// What goes along are copies of the descriptors, which stay open as
	// the program is replaced, and which nothing here closes meanwhile.
	var fds []int
	defer func() {
		for _, fd := range fds {
			unix.Close(fd)
		}
	}()
	keep := func(c syscall.Conn) (int, error) {
		rc, err := c.SyscallConn()
		if err != nil {
			return -1, err
		}
		fd, derr := -1, error(nil)
		if err = rc.Control(func(f uintptr) { fd, derr = unix.FcntlInt(f, unix.F_DUPFD, 3) }); err == nil {
			err = derr
		}
		if err == nil {
			fds = append(fds, fd)
		}
		return fd, err
	}
	var err error
	if h.Lock, err = keep(s.lock); err != nil {
		return err
	}
	if h.Listener, err = keep(ln); err != nil {
		return err
	}
	for _, c := range conns {
		select {
		case <-c.gone:
			continue
		default:
		}
		fd, err := keep(c.conn.(*net.UnixConn))
		if err != nil {
			continue // closed
		}
		held := heldConn{FD: fd, Unread: c.unread}
		if c == by {
			held.Upgrade = id
		}
		h.Conns = append(h.Conns, held)
	}
	h.Sessions = nil
	defer func() {
		for i := range h.Sessions {
			all[i].unswitch(&h.Sessions[i])
		}
	}()
	for _, ss := range all {
		for i := 0; len(ss.replies) > 0 && i < 50; i++ {
			time.Sleep(5 * time.Millisecond)
		}
		hs := ss.held(true)
		if !hs.Exited {
			if hs.FD, err = keep(ss.p.master); err != nil {
				return errors.New("a pane is closing: try again") // killed, and yet to end
			}
		}
		h.Sessions = append(h.Sessions, hs)
	}
	log.Printf("rex: %s takes over %d sessions", exe, len(all))
	err = h.pass(exe)
	log.Printf("rex: going on: %v", err)
	return err
}

// try has the server exe restore the sessions of h for a trial.
func try(exe string, h *handover) error {
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), trialTime)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "try")
	cmd.Stdin = bytes.NewReader(b)
	if out, err := cmd.CombinedOutput(); err != nil {
		if out = bytes.TrimSpace(out); len(out) > 0 {
			return fmt.Errorf("%w: %s", err, out[:min(len(out), 300)])
		}
		return err
	}
	return nil
}

// pass replaces this process's program by the server exe, which gets h. It
// returns only when that failed.
func (h *handover) pass(exe string) error {
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	fd, err := unix.MemfdCreate("lex-handover", 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), "handover")
	defer f.Close()
	if _, err := f.Write(b); err != nil {
		return err
	}
	return syscall.Exec(exe, []string{exe, "-server"}, append(os.Environ(), upgradeEnv+"="+strconv.Itoa(fd)))
}

// takeHandover returns what the server this one takes the place of left,
// or nil.
func takeHandover() *handover {
	v := os.Getenv(upgradeEnv)
	if v == "" {
		return nil
	}
	os.Unsetenv(upgradeEnv)
	fd, err := strconv.Atoi(v)
	if err != nil {
		return nil
	}
	f := os.NewFile(uintptr(fd), "handover")
	defer f.Close()
	h := &handover{}
	if _, err = f.Seek(0, io.SeekStart); err == nil {
		err = json.NewDecoder(f).Decode(h)
	}
	if err != nil {
		log.Printf("rex: what the server before left: %v", err)
		return nil
	}
	return h
}

// serve goes on with the sessions of h, or has the server that left them
// come back.
func (h *handover) serve() error {
	s, all, err := h.restore()
	if err != nil {
		log.Printf("rex: taking over: %v", err)
		if h.Failed == "" {
			h.Failed = err.Error()
			err = h.pass(h.From)
			runtime.KeepAlive(all) // or their terminals would be closed
			runtime.KeepAlive(s)
		}
		return fmt.Errorf("rex: the sessions are lost: %w", err)
	}
	// From here on nothing fails, and the descriptors are this program's
	// alone, not those of the programs it starts.
	for _, fd := range h.fds() {
		unix.CloseOnExec(fd)
	}
	unix.Close(h.Listener) // the listener has a copy
	for _, ss := range all {
		if ss.exited {
			close(ss.read)
			close(ss.done)
		} else {
			ss.run()
		}
	}
	for _, c := range h.Conns {
		f := os.NewFile(uintptr(c.FD), "")
		conn, err := net.FileConn(f)
		f.Close()
		if err != nil {
			continue
		}
		if c.Upgrade != 0 {
			b, _ := json.Marshal(Response{ID: c.Upgrade, Error: h.Failed})
			conn.Write(append(b, '\n'))
		}
		go s.handle(s.lines(conn, c.Unread))
	}
	return s.serve()
}

func (h *handover) fds() []int {
	fds := []int{h.Lock, h.Listener}
	for _, c := range h.Conns {
		fds = append(fds, c.FD)
	}
	for _, ss := range h.Sessions {
		if ss.FD >= 0 {
			fds = append(fds, ss.FD)
		}
	}
	return fds
}

// restore makes the server h is of, which does not run yet.
func (h *handover) restore() (*Server, []*session, error) {
	if err := loadVT(); err != nil {
		return nil, nil, err
	}
	// The descriptors stay open: the server before needs them if this one
	// fails.
	fd, err := unix.Dup(h.Listener)
	if err != nil {
		return nil, nil, err
	}
	lf := os.NewFile(uintptr(fd), "")
	ln, err := net.FileListener(lf)
	lf.Close()
	if err != nil {
		return nil, nil, err
	}
	s := newServer(ln, os.NewFile(uintptr(h.Lock), "server.lock"), h.Started)
	var all []*session
	for i := range h.Sessions {
		ss, err := h.Sessions[i].restore()
		all = append(all, ss)
		if err != nil {
			return s, all, err
		}
		s.sessions[ss.id] = ss
		s.order = append(s.order, ss.id)
	}
	return s, all, nil
}

// adoptPTY takes over a terminal and the process it runs, a child of this
// process already.
func adoptPTY(fd, pid int) *pty {
	p := &pty{cmd: &exec.Cmd{}}
	if fd >= 0 {
		p.master = os.NewFile(uintptr(fd), "/dev/ptmx")
		p.cmd.Process, _ = os.FindProcess(pid)
	}
	return p
}
