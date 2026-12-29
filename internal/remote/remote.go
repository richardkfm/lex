// Package remote reaches the session server of another machine over SSH:
// Lex's sessions there run on through network drops, sleep and quitting
// Lex, and its panes attach to them again.
//
// A Link is one machine. It runs the system's ssh, so that ~/.ssh/config,
// the agent, keys, ProxyJump and known_hosts all hold, and on the other
// side `lex-server bridge`, which carries every connection of the app,
// its control connection and one for each pane, over ssh's standard
// input and output (internal/mux). The first time, and after each Lex
// update, it puts lex-server on the machine. When the link is lost it
// connects again, at once and then less and less often.
//
//	app ──ssh host lex-server bridge── mux ── bridge ──unix──> lex-server -server
package remote

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"path"
	"strings"
	"sync"
	"time"

	"lex/internal/mux"
	"lex/internal/rex"
)

// State is where a link is.
type State int

const (
	// Connecting: ssh runs, and the link is not up yet.
	Connecting State = iota
	// Online: the machine's server is reachable.
	Online
	// Waiting: the last try failed; the next is at Status.RetryAt.
	Waiting
	// Stopped: the link tries no more until Retry, as ssh cannot log in
	// without asking (Status.Auth) or the machine cannot run Lex's server.
	Stopped
	// Closed: Close ended the link.
	Closed
	// Asking: ssh asks the user something (Status.Question), as it logs
	// in on a try the user started.
	Asking
)

func (s State) String() string {
	switch s {
	case Connecting:
		return "connecting"
	case Online:
		return "online"
	case Waiting:
		return "waiting"
	case Stopped:
		return "stopped"
	case Asking:
		return "asking"
	}
	return "closed"
}

// Status is what a link reports as it changes.
type Status struct {
	State State
	// Err is why the last try failed, or why the link was lost.
	Err error
	// RetryAt is when a waiting link tries again.
	RetryAt time.Time
	// Auth tells that ssh could not log in without asking: a password, a
	// passphrase, a host key to accept. ssh run in a terminal can ask.
	Auth bool
	// Need, on a Stopped link, tells that the machine needs a server this
	// Lex does not have at hand: Download or UseArchive go on.
	Need *Need
	// Question is what ssh asks, on an Asking link.
	Question *Question
	// Interactive tells that the last try could ask (Login), and Asked
	// that it did: a try that could and failed to log in without asking
	// had an ssh that cannot ask this way.
	Interactive, Asked bool
	// Password, on an Online link, tells that logging in took the user's
	// password: a key would spare it.
	Password bool
}

// Options configure a link.
type Options struct {
	// Servers is the directory holding the server Lex puts on machines:
	// linux-amd64/ and linux-arm64/, each with lex-server and
	// libghostty-vt.so, or in their place linux-<arch>.json, a Manifest
	// of one to download. A machine of an architecture it lacks, or
	// whose server is to download first, is Stopped with a Need.
	Servers string
	// Cache is the directory where the servers downloaded or given with
	// UseArchive are kept, or "" to keep none.
	Cache string
	// Ask lets the first try ask the user (Status.Question), as for a
	// tab the user just opened; later tries ask after Login.
	Ask bool
	// Askpass is the program ssh runs to ask, which calls AskpassMain
	// first thing: this executable when "".
	Askpass string
	// Identity is a private key for ssh to offer too (-i), as one
	// AuthorizeKey put on the machine.
	Identity string
	// OnStatus, when set, is called as the link's status changes, from
	// the link's goroutines, one change after the other.
	OnStatus func(Status)
}

// The app pings the bridge every pingInterval, and takes the link for
// lost after pingTimeout with nothing from it, as after the laptop slept
// or the network changed: sooner than ssh, whose TCP connection may hang
// for minutes.
const (
	pingInterval = 10 * time.Second
	pingTimeout  = 30 * time.Second
)

// Backoff between tries: from minWait, doubling, up to maxWait; back to
// minWait once a link stayed up for healthy.
const (
	minWait = time.Second
	maxWait = 2 * time.Minute
	healthy = time.Minute
	// settled is how long a link that is lost must have been up for the
	// next try to come at once.
	settled = 5 * time.Second
)

// ErrClosed is the error of Dial on a closed link.
var ErrClosed = errors.New("remote: the link is closed")

// Link is the connection to one machine.
type Link struct {
	host string
	o    Options

	// telling has the app told of the status's changes in their order.
	telling sync.Mutex

	mu      sync.Mutex
	bundles map[string]*bundle
	build   string // buildKey of the bundles
	// download allows downloading the server a machine needs.
	download bool
	// fresh has ssh make a connection of its own (avoidMaster).
	fresh bool
	// ask takes ssh's questions; interactive lets the next try ask, and
	// tryAsks the one that runs.
	ask                  *asker
	interactive, tryAsks bool
	identity             string
	installs             int // servers sent, for tests
	status               Status
	sess                 *mux.Session
	cmd                  *process // the ssh running the bridge, while online
	trying               *process // the ssh of the try that runs
	// noCommand has ssh leave out the RemoteCommand of ~/.ssh/config, for
	// a host that has one (Options).
	noCommand bool
	changed   chan struct{}
	retry     chan struct{}
	done      chan struct{}
	once      sync.Once
	exited    chan struct{}
}

// New starts a link to host, an ssh destination: a name of ~/.ssh/config,
// host, or user@host.
func New(host string, o Options) (*Link, error) {
	if err := checkHost(host); err != nil {
		return nil, err
	}
	l := &Link{
		host: host, o: o, interactive: o.Ask, identity: o.Identity,
		changed: make(chan struct{}), retry: make(chan struct{}, 1),
		done: make(chan struct{}), exited: make(chan struct{}),
	}
	go l.run()
	return l, nil
}

// checkHost refuses what ssh would take for something other than a
// destination.
func checkHost(host string) error {
	if host == "" || strings.HasPrefix(host, "-") || strings.ContainsFunc(host, func(r rune) bool {
		return r <= ' ' || r == 0x7f || r == '\'' || r == '"'
	}) {
		return fmt.Errorf("remote: %q is no host", host)
	}
	return nil
}

// Status returns where the link is.
func (l *Link) Status() Status {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.status
}

// Dial opens a connection to the machine's session server: what
// rex.Options.Dial takes. It waits while the link connects, and fails
// once the link is stopped or closed.
func (l *Link) Dial() (net.Conn, error) { return l.dial(rex.BridgeTarget) }

// Ours tells whether exe, a session server's executable (Hello.Exe), is
// the one this Lex puts on machines.
func (l *Link) Ours(exe string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, b := range l.bundles {
		if path.Base(path.Dir(exe)) == b.id {
			return true
		}
	}
	return false
}

// Upgrade puts this Lex's session server in place of the one that runs on
// the machine, whose sessions go on. When it fails, that one does too.
func (l *Link) Upgrade() error {
	c, err := l.dial(rex.UpgradeTarget)
	if err != nil {
		return err
	}
	defer c.Close()
	defer time.AfterFunc(upgradeTimeout, func() { c.Close() }).Stop()
	var a rex.UpgradeAnswer
	if err := json.NewDecoder(c).Decode(&a); err != nil {
		return fmt.Errorf("no answer: %w", err)
	}
	if a.Error != "" {
		return errors.New(a.Error)
	}
	return nil
}

// upgradeTimeout is longer than a server tries.
const upgradeTimeout = 45 * time.Second

func (l *Link) dial(target string) (net.Conn, error) {
	for {
		l.mu.Lock()
		s, st, changed := l.sess, l.status, l.changed
		l.mu.Unlock()
		switch {
		case s != nil:
			if c, err := s.Open(target); err == nil {
				return c, nil
			}
		case st.State == Stopped:
			return nil, st.Err
		case st.State == Closed:
			return nil, ErrClosed
		}
		select {
		case <-changed:
		case <-l.done:
			return nil, ErrClosed
		}
	}
}

// Retry has a waiting or stopped link try again at once.
func (l *Link) Retry() {
	select {
	case l.retry <- struct{}{}:
	default:
	}
}

// Login has the link try again at once, as Retry does, and lets that
// try ask the user (Status.Question): for a try the user starts.
func (l *Link) Login() {
	l.mu.Lock()
	l.interactive = true
	l.mu.Unlock()
	l.Retry()
}

// SetIdentity has the next tries offer the private key at path too.
func (l *Link) SetIdentity(path string) {
	l.mu.Lock()
	l.identity = path
	l.mu.Unlock()
}

// Reconnect drops the link, or a try that runs, unless that one asks the
// user, and connects again at once: for a link that seems stuck, and for
// tests, as a network that drops.
func (l *Link) Reconnect() {
	l.mu.Lock()
	cmd := l.cmd
	if cmd == nil && l.trying != nil && (l.ask == nil || l.ask.pending == nil) {
		cmd = l.trying
		l.interactive = l.interactive || l.tryAsks
	}
	l.mu.Unlock()
	l.Retry() // no wait before the next try
	if cmd != nil {
		go cmd.stop()
	}
}

// Options are the options that ssh needs for the host besides those of
// ~/.ssh/config, for one run in a terminal too.
func (l *Link) Options() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.noCommand {
		return []string{"-o", "RemoteCommand=none"}
	}
	return nil
}

// dropCommand tells whether a try failed as ~/.ssh/config has a
// RemoteCommand for the host, as to attach to tmux, next to which ssh runs
// no other: the next tries leave it out. Not every one does, as an ssh
// before OpenSSH 7.6 does not know the option.
func (l *Link) dropCommand(err error) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.noCommand || !strings.Contains(err.Error(), "command-line and remote command") {
		return false
	}
	l.noCommand = true
	return true
}

// Close ends the link; the machine's sessions go on.
func (l *Link) Close() error {
	l.once.Do(func() { close(l.done) })
	<-l.exited
	l.closeAsk()
	return nil
}

// set changes the status and wakes who waits for it.
func (l *Link) set(st Status, s *mux.Session, cmd *process) {
	l.change(func() bool {
		l.status, l.sess, l.cmd = st, s, cmd
		return true
	})
}

// change has f change the status, with l.mu held, and tells of it when f
// says that it did. What f decides on is the status that it changes: a
// question that ends as its try does puts no older status over the try's.
func (l *Link) change(f func() bool) {
	l.telling.Lock()
	defer l.telling.Unlock()
	l.mu.Lock()
	if !f() {
		l.mu.Unlock()
		return
	}
	st := l.status
	close(l.changed)
	l.changed = make(chan struct{})
	l.mu.Unlock()
	if l.o.OnStatus != nil {
		l.o.OnStatus(st)
	}
}

// startTry lets this try ask when the user started it, once.
func (l *Link) startTry() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.tryAsks, l.interactive = l.interactive, false
	return l.tryAsks
}

// run connects, and connects again, until the link is closed.
func (l *Link) run() {
	defer close(l.exited)
	wait := minWait
	// atOnce has the link try again without waiting when it is lost: not
	// twice for one that ends as soon as it is up, which would be tried
	// without end.
	atOnce := true
	for {
		interactive := l.startTry()
		l.set(Status{State: Connecting, Err: l.Status().Err, Interactive: interactive}, nil, nil)
		s, cmd, err := l.connect()
		if err != nil && l.dropCommand(err) {
			s, cmd, err = l.connect()
		}
		asked, password := l.endTry()
		if err != nil {
			var stop *stopError
			if errors.As(err, &stop) {
				l.set(Status{State: Stopped, Err: err, Auth: stop.auth, Need: stop.need, Interactive: interactive, Asked: asked}, nil, nil)
				if !l.pause(0) {
					return
				}
				wait = minWait
				continue
			}
			l.set(Status{State: Waiting, Err: err, RetryAt: time.Now().Add(wait), Interactive: interactive, Asked: asked}, nil, nil)
			var open bool
			if wait, open = l.backOff(wait); !open {
				return
			}
			continue
		}
		up := time.Now()
		l.avoidMaster(false)
		l.set(Status{State: Online, Password: password}, s, cmd)
		go s.KeepAlive(pingInterval, pingTimeout)
		select {
		case <-s.Done():
		case <-l.done:
			s.Close()
		}
		cmd.stop()
		if l.closed() {
			l.set(Status{State: Closed}, nil, nil)
			return
		}
		err = s.Err()
		if errors.Is(err, mux.ErrTimeout) {
			l.avoidMaster(true)
		}
		if tail := cmd.stderr.String(); tail != "" {
			err = fmt.Errorf("%w (%s)", err, tail)
		}
		log.Printf("remote: %s: the link was lost: %v", l.host, err)
		l.mu.Lock()
		l.status.Err = err
		l.mu.Unlock()
		if time.Since(up) > healthy {
			wait = minWait
		}
		atOnce = atOnce || time.Since(up) > settled
		if atOnce {
			atOnce = false
			select {
			case <-l.retry: // done with that
			default:
			}
			continue
		}
		l.set(Status{State: Waiting, Err: err, RetryAt: time.Now().Add(wait)}, nil, nil)
		var open bool
		if wait, open = l.backOff(wait); !open {
			return
		}
	}
}

// wallClock is the time, which goes on as the computer sleeps while timers
// stop. Tests change it.
var wallClock = func() time.Time { return time.Now().Round(0) }

// backOff pauses for wait before the next try, and returns the wait before
// the one after it: twice as long, or the first again when the computer
// slept meanwhile, whose network may take a moment to come back.
func (l *Link) backOff(wait time.Duration) (next time.Duration, open bool) {
	start := wallClock()
	open = l.pause(wait)
	if wallClock().Sub(start) > wait+5*time.Second {
		return minWait, open
	}
	return min(wait*2, maxWait), open
}

// pause waits d, or for Retry when d is 0, and tells whether the link is
// still open. The time the computer sleeps counts.
func (l *Link) pause(d time.Duration) bool {
	var after, look <-chan time.Time
	if d > 0 {
		t, tick := time.NewTimer(d), time.NewTicker(time.Second)
		defer t.Stop()
		defer tick.Stop()
		after, look = t.C, tick.C
	}
	start := wallClock()
	for {
		select {
		case <-after:
		case <-look:
			if wallClock().Sub(start) < d {
				continue
			}
		case <-l.retry:
		case <-l.done:
		}
		break
	}
	// Whatever woke it: a link told to try again and then closed starts no
	// other ssh.
	if l.closed() {
		l.set(Status{State: Closed}, nil, nil)
		return false
	}
	return true
}

func (l *Link) closed() bool {
	select {
	case <-l.done:
		return true
	default:
		return false
	}
}

// stopError is a failure that trying again does not mend.
type stopError struct {
	err  error
	auth bool
	need *Need
}

func (e *stopError) Error() string { return e.err.Error() }
func (e *stopError) Unwrap() error { return e.err }
