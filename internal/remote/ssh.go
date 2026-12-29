package remote

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"lex/internal/mux"
)

// markerTimeout bounds how long ssh may take to log in and answer:
// ConnectTimeout covers only the TCP connection.
const markerTimeout = time.Minute

// sshCommand returns the ssh to run and the arguments before Lex's: ssh,
// or $LEX_SSH, a command and its arguments split at spaces, which tests
// put in its place.
func sshCommand() (string, []string) {
	if v := strings.Fields(os.Getenv("LEX_SSH")); len(v) > 0 {
		return v[0], v[1:]
	}
	return sshPath(), nil
}

// process is an ssh that runs a script on the machine.
type process struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
	stderr *tail
	once   sync.Once
	err    error // how it exited, once stopped
}

// start runs script with sh on the machine; the process's in is a pipe to
// it.
func (l *Link) start(script string) (*process, error) {
	name, args := sshCommand()
	l.mu.Lock()
	asks, identity, fresh := l.tryAsks, l.identity, l.fresh
	l.mu.Unlock()
	// Options on the command line win over ~/.ssh/config: BatchMode,
	// unless the user started the try, so that ssh asks nothing out of
	// the blue, and a bound on connecting. Every other setting stays
	// the user's. "--" keeps the host from being taken for an option;
	// sh runs the script whatever the login shell is, fish or csh
	// included.
	args = append(args, "-T", "-o", "ConnectTimeout=15")
	var env []string
	if asks {
		var err error
		if env, err = l.askEnv(); err != nil {
			return nil, err
		}
	} else {
		args = append(args, "-o", "BatchMode=yes")
	}
	if fresh {
		args = append(args, "-o", "ControlPath=none")
	}
	if identity != "" {
		args = append(args, "-i", identity)
	}
	args = append(args, l.Options()...)
	args = append(args, "--", l.host, "sh -c '"+script+"'")
	cmd := exec.Command(name, args...)
	cmd.Env = env
	cmd.SysProcAttr = hidden()
	p := &process{cmd: cmd, stderr: &tail{}}
	cmd.Stderr = p.stderr
	// What ssh started, as the "ssh -W" of a ProxyJump or the master of a
	// ControlPersist, may outlive it and hold its output open: Wait does
	// not wait for that.
	cmd.WaitDelay = waitDelay
	var err error
	if p.in, err = cmd.StdinPipe(); err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	p.out = bufio.NewReaderSize(out, 64<<10)
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, &stopError{err: fmt.Errorf("no ssh command: %w", err)}
		}
		return nil, err
	}
	return p, nil
}

// avoidMaster has the next tries make a connection of their own, rather
// than share the one of the user's ControlMaster, which hangs as the link
// did.
func (l *Link) avoidMaster(on bool) {
	l.mu.Lock()
	l.fresh = on
	l.mu.Unlock()
}

// stop ends the process, if it runs, and waits for it.
func (p *process) stop() error {
	p.once.Do(func() {
		// Before the pipe closes, which may wait for a write on Windows.
		kill := time.AfterFunc(killDelay, func() { p.cmd.Process.Kill() })
		p.in.Close()
		// Asked to end, ssh ends its ProxyJump's or ProxyCommand's too.
		terminate(p.cmd.Process)
		p.err = exitError(p.cmd.Wait())
		kill.Stop()
	})
	return p.err
}

// wait waits for the process to end by itself, as one does whose output
// ended, but not for long.
func (p *process) wait() error {
	p.once.Do(func() {
		kill := time.AfterFunc(endDelay, func() { p.cmd.Process.Kill() })
		defer kill.Stop()
		p.in.Close()
		p.err = exitError(p.cmd.Wait())
	})
	return p.err
}

const (
	waitDelay = 2 * time.Second // for what ssh left behind to close its output
	killDelay = time.Second     // for ssh to end when asked to
	endDelay  = 5 * time.Second // for ssh to end once its output did
)

// exitError is how ssh exited, from what Wait returned: well, when only
// something it left behind still held its output.
func exitError(err error) error {
	if errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	return err
}

// conn is the bridge's connection: what ssh prints, and its input.
func (p *process) conn() io.ReadWriteCloser { return &sshConn{p} }

type sshConn struct{ p *process }

func (c *sshConn) Read(b []byte) (int, error)  { return c.p.out.Read(b) }
func (c *sshConn) Write(b []byte) (int, error) { return c.p.in.Write(b) }
func (c *sshConn) Close() error {
	c.p.stop()
	return nil
}

// failed says why ssh ended before the script answered, from how it
// exited and what it printed: a failure to log in stops the link, as ssh
// would ask in a terminal.
func (p *process) failed(why error) error {
	p.wait()
	msg := p.stderr.String()
	if msg == "" {
		msg = why.Error()
	}
	if code := p.cmd.ProcessState.ExitCode(); code == 255 && authFailure(msg) {
		return &stopError{err: errors.New(msg), auth: true}
	}
	return errors.New(msg)
}

// authFailure tells whether ssh failed to log in without asking.
func authFailure(msg string) bool {
	for _, s := range []string{
		"Permission denied", "Host key verification failed", "REMOTE HOST IDENTIFICATION HAS CHANGED",
		"No more authentication methods", "Too many authentication failures",
		"passphrase", "password", "Host key for", "host key",
	} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// marker reads what the script says, past what the login printed before
// it (a .bashrc may echo): its first line that starts with "lex-". It waits
// for left at most.
func (l *Link) marker(p *process, left time.Duration) (string, error) {
	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		read := 0
		for read < 64<<10 {
			// A line longer than the reader's buffer comes in parts, so
			// that one without an end takes no memory without end.
			b, err := p.out.ReadSlice('\n')
			read += len(b)
			if line := strings.TrimSpace(string(b)); strings.HasPrefix(line, "lex-") {
				ch <- result{line, nil}
				return
			}
			if err != nil && err != bufio.ErrBufferFull {
				ch <- result{"", err}
				return
			}
		}
		// Nothing reads the rest, which ssh would wait to print.
		p.stop()
		ch <- result{"", errors.New("the machine printed too much before Lex's answer")}
	}()
	// The time runs while ssh asks the user nothing.
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case r := <-ch:
			return r.line, r.err
		case <-tick.C:
			if l.asking() {
				continue
			}
			if left -= time.Second; left > 0 {
				continue
			}
			p.stop()
			l.avoidMaster(true)
			return "", errors.New("ssh took too long to log in")
		case <-l.done:
			p.stop()
			return "", ErrClosed
		}
	}
}

// connect runs ssh and the bridge on the machine, first putting the
// server there, in the same ssh, when it lacks this Lex's.
func (l *Link) connect() (*mux.Session, *process, error) {
	srv, err := l.servers()
	if err != nil {
		return nil, nil, &stopError{err: err}
	}
	p, err := l.start(probeScript(srv))
	if err != nil {
		return nil, nil, err
	}
	l.setTrying(p)
	defer l.setTrying(nil)
	m, err := l.marker(p, markerTimeout)
	if err != nil {
		if errors.Is(err, ErrClosed) {
			return nil, nil, err
		}
		return nil, nil, p.failed(err)
	}
	word, arg, _ := strings.Cut(m, " ")
	switch word {
	case "lex-ok":
		return mux.New(p.conn(), true, nil), p, nil
	case "lex-unsupported":
		p.stop()
		return nil, nil, &stopError{err: fmt.Errorf("%s is %s: Lex's server runs on Linux, on x86-64 and arm64", l.host, arg)}
	case "lex-install":
		if err := l.install(p, goarch(arg), arg); err != nil {
			p.stop()
			return nil, nil, err
		}
		return mux.New(p.conn(), true, nil), p, nil
	}
	p.stop()
	return nil, nil, fmt.Errorf("%s answered %q", l.host, m)
}

func (l *Link) setTrying(p *process) {
	l.mu.Lock()
	l.trying = p
	l.mu.Unlock()
}

// stallTimeout bounds how long ssh may take none of what Lex sends it, as
// on a network that went: a slow one takes some all the time.
var stallTimeout = time.Minute

// send writes data to the probe, and stops it when that comes to a halt or
// the link closes.
func (l *Link) send(p *process, data []byte) error {
	const piece = 16 << 10
	wrote, stop := make(chan error), make(chan struct{})
	defer close(stop)
	go func() {
		for len(data) > 0 {
			n, err := p.in.Write(data[:min(piece, len(data))])
			data = data[n:]
			select {
			case wrote <- err:
			case <-stop:
				return
			}
			if err != nil {
				return
			}
		}
		close(wrote)
	}()
	stall := time.NewTimer(stallTimeout)
	defer stall.Stop()
	for {
		select {
		case err, more := <-wrote:
			if err != nil || !more {
				return err
			}
			stall.Reset(stallTimeout)
		case <-stall.C:
			p.stop()
			l.avoidMaster(true)
			return errStalled
		case <-l.done:
			p.stop()
			return ErrClosed
		}
	}
}

// slowest is the slowest network, in bytes a second, that Lex waits for to
// carry the server.
const slowest = 16 << 10

var errStalled = errors.New("the connection stalled")

// install sends the probe p the server for arch, and waits for its
// bridge.
func (l *Link) install(p *process, arch, machine string) error {
	l.mu.Lock()
	b, download := l.bundles[arch], l.download
	l.mu.Unlock()
	if b == nil {
		return &stopError{
			err:  fmt.Errorf("this Lex has no server for %s, a Linux %s machine", l.host, machine),
			need: &Need{Arch: arch},
		}
	}
	if b.fetch != nil && !download && b.cached(l.o.Cache) == nil {
		return &stopError{
			err:  fmt.Errorf("%s is a Linux %s machine: Lex downloads its server for it once you allow it", l.host, machine),
			need: &Need{Arch: arch, URL: b.fetch.URL, Size: b.fetch.Size},
		}
	}
	tgz, err := l.archive(b)
	if err != nil {
		return err
	}
	l.mu.Lock()
	l.installs++
	l.mu.Unlock()
	err = l.send(p, append(fmt.Appendf(nil, "%s %d\n", b.id, len(tgz)), tgz...))
	if errors.Is(err, ErrClosed) {
		return err
	}
	if errors.Is(err, errStalled) {
		return fmt.Errorf("putting Lex's server on %s: %w", l.host, err)
	}
	// Of another error, what the script or ssh said tells more. All may be
	// with ssh still, which takes a few MB before the network does: a slow
	// one has the time to carry it.
	m, err := l.marker(p, markerTimeout+time.Duration(len(tgz)/slowest)*time.Second)
	if err == nil && m == "lex-ok" {
		return nil
	}
	if errors.Is(err, ErrClosed) {
		return err
	}
	if err == nil {
		err = fmt.Errorf("answered %q", m)
	}
	err = p.failed(err)
	if p.cmd.ProcessState.ExitCode() == exitNoRun {
		return &stopError{err: fmt.Errorf("Lex's server does not run on %s: %w", l.host, err)}
	}
	return fmt.Errorf("putting Lex's server on %s: %w", l.host, err)
}

// goarch is Go's name of the architecture uname -m names.
func goarch(machine string) string {
	switch machine {
	case "x86_64", "amd64":
		return "amd64"
	case "aarch64", "arm64", "armv8l":
		return "arm64"
	}
	return machine
}

// tail keeps the last lines a process printed, for an error to say.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 4<<10 {
		t.buf = t.buf[len(t.buf)-2<<10:]
	}
	t.mu.Unlock()
	return len(p), nil
}

// String returns its last three lines, on one.
func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var lines []string
	for _, l := range strings.Split(string(t.buf), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > 3 {
		lines = lines[len(lines)-3:]
	}
	return strings.Join(lines, " ")
}
