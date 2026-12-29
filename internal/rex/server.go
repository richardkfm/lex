//go:build darwin || linux || windows

package rex

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Server owns the sessions.
type Server struct {
	createMu sync.Mutex
	layoutMu sync.Mutex // held as the layout is written
	mu       sync.Mutex
	sessions map[string]*session
	order    []string
	layout   json.RawMessage
	resumes  map[string]*resumeRecord // by session (resume.go)
	started  time.Time
	host     HostInfo
	hostDone chan struct{}
	ln       net.Listener
	lock     *os.File
	exe      string
	exeTime  time.Time
	controls int
	idleFrom time.Time
	quit     chan struct{}
	quitOnce sync.Once
	// ending is set as the server says that it will end: none takes its
	// place then.
	ending atomic.Bool
	// conns are the connections that send requests, windows those attached
	// to a session, whose channel closes once they type no more, and parked
	// is told that the server accepts no more: for an upgrade (upgrade.go).
	conns     map[*lineConn]struct{}
	windows   map[net.Conn]chan struct{}
	parked    chan chan struct{}
	upgrading sync.Mutex
}

// idleTimeout is how long a server with no sessions and no app waits
// before it exits.
const idleTimeout = 10 * time.Minute

// Serve runs the server until it is shut down: it returns an error at
// once when another server already runs.
func Serve() error {
	if h := takeHandover(); h != nil {
		return h.serve()
	}
	dir := Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "server.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if err := lockFile(lock); err != nil {
		return errors.New("rex: a server already runs")
	}
	defer lock.Close()
	if err := loadVT(); err != nil {
		return fmt.Errorf("rex: the terminal library: %w", err)
	}
	sock := SocketPath()
	os.Remove(sock)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		return err
	}
	os.Chmod(sock, 0o600)
	return newServer(ln, lock, time.Now()).serve()
}

func newServer(ln net.Listener, lock *os.File, started time.Time) *Server {
	s := &Server{
		sessions: map[string]*session{}, started: started, ln: ln, lock: lock,
		hostDone: make(chan struct{}), idleFrom: time.Now(), quit: make(chan struct{}),
		conns: map[*lineConn]struct{}{}, windows: map[net.Conn]chan struct{}{}, parked: make(chan chan struct{}, 1),
		resumes: loadResumes(),
	}
	// Before any request: those an upgrade brings along come before serve.
	if b, err := os.ReadFile(layoutPath()); err == nil && json.Valid(b) {
		s.layout = b
	}
	s.exe, s.exeTime = Executable()
	return s
}

func layoutPath() string { return filepath.Join(Dir(), "layout.json") }

// serve serves until the server is shut down.
func (s *Server) serve() error {
	ln := s.ln
	sock, shared := socketPath()
	if err := writeShim(shimDir(), binPath()); err != nil {
		log.Printf("rex: the lex command: %v", err)
	}
	go func() {
		s.host = hostInfo()
		close(s.hostDone)
	}()
	go s.watchIdle()
	go func() {
		<-s.quit
		ln.Close()
	}()
	log.Printf("rex: serving on %s (pid %d)", sock, os.Getpid())
	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-s.quit:
				// All at once: one may take a second, and Lex may
				// open again meanwhile.
				var wg sync.WaitGroup
				for _, ss := range s.all() {
					wg.Go(ss.kill)
				}
				wg.Wait()
				os.Remove(sock)
				return nil
			default:
			}
			if park(err, s.parked) {
				continue
			}
			if errors.Is(err, net.ErrClosed) {
				return err
			}
			// Such as too many open files, which may pass, while
			// returning would end every session.
			log.Printf("rex: accepting a connection: %v", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if c, ok := conn.(*net.UnixConn); shared && ok {
			if err := checkPeer(c, os.Geteuid()); err != nil {
				log.Printf("rex: refusing a connection: %v", err)
				conn.Close()
				continue
			}
		}
		go s.handle(s.lines(conn, nil))
	}
}

func (s *Server) watchIdle() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.quit:
			return
		case <-t.C:
		}
		gate.RLock()
		s.do(Request{Op: "list"}) // notes the agents, with no app to ask
		s.forgetExited(exitedKeep)
		gate.RUnlock()
		s.mu.Lock()
		idle := len(s.sessions) == 0 && s.controls == 0 && time.Since(s.idleFrom) > idleTimeout
		s.mu.Unlock()
		if idle {
			log.Print("rex: idle, exiting")
			s.shutdown()
			return
		}
	}
}

// exitedKeep is how long the server keeps a session whose program ended
// and that no app closed, for lex list to tell how it did.
const exitedKeep = 10 * time.Minute

// commandKeep is exitedKeep of the commands the lex command opened: who
// opened one may take its time to read what it left.
const commandKeep = 24 * time.Hour

// forgetExited drops the sessions whose program ended more than keep ago.
func (s *Server) forgetExited(keep time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, ss := range s.sessions {
		ss.mu.Lock()
		keep := keep
		if ss.kept() {
			keep = max(keep, commandKeep)
		}
		gone := ss.exited && time.Since(ss.exitedAt) > keep
		ss.mu.Unlock()
		if !gone {
			continue
		}
		if ss.kept() {
			ss.vt.Close()
		}
		s.remove(id)
	}
}

// remove forgets the session id; s.mu is held.
func (s *Server) remove(id string) {
	delete(s.sessions, id)
	s.order = slices.DeleteFunc(s.order, func(o string) bool { return o == id })
	if len(s.sessions) == 0 {
		s.idleFrom = time.Now()
	}
}

// all returns the sessions, in order.
func (s *Server) all() []*session {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := make([]*session, 0, len(s.order))
	for _, id := range s.order {
		all = append(all, s.sessions[id])
	}
	return all
}

func (s *Server) shutdown() { s.quitOnce.Do(func() { close(s.quit) }) }

func (s *Server) handle(c *lineConn) {
	conn, r := c.conn, c.r
	first, err := c.next()
	if err != nil {
		s.release(c)
		conn.Close()
		return
	}
	var a Attach
	json.Unmarshal(first, &a)
	switch a.Op {
	case "attach", "upload", "forward":
		s.release(c) // it sends no more lines
	}
	if a.Op == "attach" {
		gone := make(chan struct{})
		gate.RLock() // an upgrade under way knows all windows
		s.mu.Lock()
		ss := s.sessions[a.SID]
		if ss != nil {
			s.windows[conn] = gone
		}
		s.mu.Unlock()
		gate.RUnlock()
		if ss == nil {
			conn.Write([]byte(`{"error":"no such session"}` + "\n"))
			conn.Close()
			return
		}
		defer func() {
			s.mu.Lock()
			delete(s.windows, conn)
			s.mu.Unlock()
			close(gone)
		}()
		conn.Write([]byte(`{"ok":true}` + "\n"))
		// What the reader buffered past the first line is input.
		if n := r.Buffered(); n > 0 {
			b, _ := r.Peek(n)
			ss.typed(b)
		}
		ss.attach(conn, a.Cols, a.Rows)
		return
	}
	if a.Op == "upload" {
		var u uploadStart
		if err := json.Unmarshal(first, &u); err == nil {
			gate.RLock() // an upgrade would cut it off
			takeUpload(conn, r, u)
			gate.RUnlock()
			return
		}
	}
	if a.Op == "forward" {
		var f forwardStart
		if err := json.Unmarshal(first, &f); err == nil {
			serveForward(conn, f.Port)
			return
		}
	}
	s.control(c, first)
}

// replyTime is how long a client may take none of its answer: one that
// stopped would keep every upgrade waiting for it.
const replyTime = time.Minute

// control serves a control connection: a request per line.
func (s *Server) control(c *lineConn, line []byte) {
	s.mu.Lock()
	s.controls++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.controls--
		s.idleFrom = time.Now()
		s.mu.Unlock()
		s.release(c)
		c.conn.Close()
	}()
	var wmu sync.Mutex
	reply := func(res Response) {
		b, _ := json.Marshal(res)
		b = append(b, '\n')
		wmu.Lock()
		defer wmu.Unlock()
		for len(b) > 0 {
			c.conn.SetWriteDeadline(time.Now().Add(replyTime))
			n, err := c.conn.Write(b[:min(len(b), 64<<10)])
			if err != nil {
				c.conn.Close()
				return
			}
			b = b[n:]
		}
	}
	for {
		var req Request
		if err := json.Unmarshal(line, &req); err == nil && req.Op == "upgrade" {
			// A success is for the new server to answer.
			go func() {
				if err := s.upgrade(req.Exe, c, req.ID); err != nil {
					reply(Response{ID: req.ID, Error: err.Error()})
				}
			}()
		} else if err == nil {
			c.enter(line)
			answer := func() {
				reply(s.request(req))
				gate.RUnlock()
			}
			// Kills wait for the session to end, and finding who listens
			// on the ports reads all of /proc: answer them aside.
			if req.Op == "kill" || req.Op == "close" || req.Op == "ports" {
				go answer()
			} else {
				answer()
			}
		}
		var err error
		line, err = c.next()
		if err != nil {
			return
		}
	}
}

func (s *Server) request(req Request) Response {
	data, err := s.do(req)
	res := Response{ID: req.ID}
	if err != nil {
		res.Error = err.Error()
	} else if data != nil {
		res.Data, _ = json.Marshal(data)
	}
	return res
}

func (s *Server) session(id string) (*session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ss := s.sessions[id]; ss != nil {
		return ss, nil
	}
	return nil, fmt.Errorf("no session %q", id)
}

// find returns the session a command addresses: by its ID, or by the
// start of one, when no other's starts so.
func (s *Server) find(ref string) (*session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ref == "" {
		return nil, errors.New("no pane given")
	}
	if ss := s.sessions[ref]; ss != nil {
		return ss, nil
	}
	var found *session
	for _, id := range s.order {
		if strings.HasPrefix(id, ref) {
			if found != nil {
				return nil, fmt.Errorf("more than one pane's ID starts with %q", ref)
			}
			found = s.sessions[id]
		}
	}
	if found == nil {
		return nil, fmt.Errorf("no pane %q", ref)
	}
	return found, nil
}

// end ends a session and forgets it.
func (s *Server) end(ss *session) {
	ss.kill()
	defer s.forgetResume(ss.id) // last, as info notes agents until it is gone
	s.mu.Lock()
	defer s.mu.Unlock()
	s.remove(ss.id)
}

func (s *Server) do(req Request) (any, error) {
	switch req.Op {
	case "hello":
		var host HostInfo
		select {
		case <-s.hostDone:
			host = s.host
		case <-time.After(3 * time.Second):
		}
		return Hello{Version: ProtocolVersion, PID: os.Getpid(), Started: s.started, Host: host, Exe: s.exe, ExeTime: s.exeTime,
			App: AppVersion, Upgrades: Upgradable}, nil
	case "list":
		all := s.all()
		infos := make([]SessionInfo, len(all))
		for i, ss := range all {
			infos[i] = s.info(ss)
		}
		return infos, nil
	case "create":
		o := CreateOptions{}
		if req.Create != nil {
			o = *req.Create
		}
		id := o.ID
		if id == "" {
			id = NewID()
		} else if !validID(id) {
			return nil, fmt.Errorf("%q is no session ID", id)
		}
		// One at a time, so that a request made again finds the session.
		s.createMu.Lock()
		defer s.createMu.Unlock()
		if ss, err := s.session(id); err == nil {
			return s.info(ss), nil
		}
		offer := s.offered(o.Resumes)
		if offer != nil {
			o.Dir = offer.Dir
		}
		if o.Place != nil && o.Prompt == "" {
			// As the shell it goes next to has it, which the app chose.
			if ss, err := s.session(o.Place.Beside); err == nil {
				o.Prompt = ss.prompt
			}
		}
		ss, err := newSession(id, o)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		s.sessions[id] = ss
		s.order = append(s.order, id)
		s.mu.Unlock()
		s.takeOver(o.Resumes, id, offer)
		if offer != nil && o.ResumeNow {
			go s.resumeSoon(ss)
		}
		return s.info(ss), nil
	case "resume", "dismiss":
		ss, err := s.session(req.SID)
		if err != nil {
			return nil, err
		}
		if req.Op == "resume" {
			return nil, s.resume(ss)
		}
		s.forgetResume(ss.id)
		return nil, nil
	case "kill":
		ss, err := s.session(req.SID)
		if err != nil {
			s.forgetResume(req.SID)
			return nil, nil // already gone
		}
		s.end(ss)
		return nil, nil
	case "close":
		ss, err := s.find(req.SID)
		if err != nil {
			return nil, err
		}
		if ss.place == nil && !req.Force {
			return nil, errors.New("this pane was not opened with lex split or lex new: --force closes it all the same, and ends what runs in it")
		}
		s.end(ss)
		return nil, nil
	case "focus", "focused":
		ss, err := s.find(req.SID)
		if err != nil {
			return nil, err
		}
		ss.mu.Lock()
		ss.focus = req.Op == "focus"
		ss.mu.Unlock()
		return nil, nil
	case "resize":
		ss, err := s.session(req.SID)
		if err != nil {
			return nil, err
		}
		ss.resize(req.Cols, req.Rows)
		return nil, nil
	case "getLayout":
		s.mu.Lock()
		l := s.layout
		s.mu.Unlock()
		if l == nil {
			return nil, nil
		}
		return l, nil
	case "setLayout":
		if !json.Valid(req.Layout) {
			return nil, errors.New("layout is not JSON")
		}
		// One at a time, or two windows' would mix in the file; and not
		// under s.mu, which a slow disk would hold up every pane with.
		s.layoutMu.Lock()
		defer s.layoutMu.Unlock()
		s.mu.Lock()
		s.layout = req.Layout
		s.mu.Unlock()
		if err := writeOver(layoutPath(), req.Layout, 0o600); err != nil {
			log.Printf("rex: noting the layout: %v", err)
		}
		return nil, nil
	case "send", "sendEnter":
		ss, err := s.find(req.SID)
		if err != nil {
			return nil, err
		}
		if req.Op == "sendEnter" || !stops(req.Data) {
			if err := ss.typing(); err != nil {
				return nil, err
			}
		}
		return nil, ss.send(req.Data, SendOptions{Paste: req.Paste, Keys: req.Keys, Enter: req.Op == "sendEnter", Answer: req.Answer})
	case "capture":
		ss, err := s.find(req.SID)
		if err != nil {
			return nil, err
		}
		return ss.capture(req.Lines, req.All), nil
	case "seen":
		ss, err := s.session(req.SID)
		if err != nil {
			return nil, err
		}
		ss.mu.Lock()
		ss.status.see(time.Now())
		ss.mu.Unlock()
		return nil, nil
	case "ports":
		return listPorts(), nil
	case "skill":
		return skillInfo()
	case "teach":
		return nil, teach(req.Teaching)
	case "authorize":
		return nil, authorize(string(req.Data))
	case "shutdown":
		s.ending.Store(true) // under the gate, which an upgrade takes
		go func() {
			time.Sleep(50 * time.Millisecond)
			s.shutdown()
		}()
		return nil, nil
	}
	return nil, fmt.Errorf("unknown op %q", req.Op)
}

// NewID makes the ID of a session.
func NewID() string {
	var b [6]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func validID(id string) bool {
	b, err := hex.DecodeString(id)
	return err == nil && len(b) == 6
}

// Spawn starts a server in the background, as a process of its own that
// outlives the app: the executable run with -server, or the AppImage,
// whose mount ends with the app's process.
func Spawn() error {
	exe := appImage()
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	logf, err := os.OpenFile(filepath.Join(Dir(), "server.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer logf.Close()
	devnull, err := os.Open(os.DevNull)
	if err != nil {
		return err
	}
	defer devnull.Close()
	cmd := exec.Command(exe, "-server")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devnull, logf, logf
	cmd.SysProcAttr = detached()
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
