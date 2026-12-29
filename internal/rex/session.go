//go:build darwin || linux || windows

package rex

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"lex/internal/vt"
)

// scrollback is about how many bytes of output a session keeps above its
// screen, for the windows that attach to it.
const scrollback = 8 << 20

// session is a pseudo-terminal of the server and its shell.
type session struct {
	id      string
	shell   string
	created time.Time
	p       *pty
	// command, place and prompt are as CreateOptions had them.
	command bool
	place   *Place
	prompt  string
	dir     string // it started in

	// sendMu is held while a command types into the session, so that two
	// commands' texts, and the Enter after each, do not mix.
	sendMu sync.Mutex

	mu sync.Mutex
	// vt is the session's screen, kept by libghostty-vt, the emulator of
	// the app's terminals, without a view (internal/vt): a window
	// attaching gets a snapshot of it at its size, as the session shows
	// it now.
	vt         *vt.Terminal
	output     uint64
	modes      modes
	tail       []byte // the sequence its output stopped in (unfinished)
	status     statuses
	bells      atomic.Int64
	clients    map[*attached]struct{}
	lastOutput time.Time
	lastInput  time.Time
	// typedAt is when the user last typed in a window, on a line they have
	// yet to end (typedLine).
	typedAt    time.Time
	resync     *time.Timer
	exited     bool
	waited     bool // the process ended with code, exited or not yet
	code       int
	exitedAt   time.Time
	focus      bool // asked for with "focus", and not shown yet
	cols, rows int
	done       chan struct{}
	// replies holds the answers to the program under way (answer).
	replies chan struct{}
	// read is closed once the program's output ended, and parked told
	// that reading it stopped for an upgrade.
	read   chan struct{}
	parked chan chan struct{}
}

// attached is a connection attached to a session, whose output a
// goroutine writes so that a slow client never holds up the others.
type attached struct {
	conn net.Conn

	mu       sync.Mutex
	wake     *sync.Cond
	pending  []byte // what the goroutine has yet to write
	finished bool   // it closes the connection once it wrote that

	// partial tells that it attached while a full-screen program showed
	// the alternate screen: it has yet to get the shell's, with its
	// scrollback, which the snapshot lacks. The session's mu guards it.
	partial bool
}

// maxPending is how far behind a client may be, in bytes.
const maxPending = 16 << 20

func newAttached(conn net.Conn) *attached {
	a := &attached{conn: conn}
	a.wake = sync.NewCond(&a.mu)
	return a
}

// send queues p, or reports that the client is too far behind: it is
// dropped then, and attaches again.
func (a *attached) send(p []byte) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.pending) > maxPending {
		a.pending = nil // the screen it gets as it attaches has it
		return false
	}
	if !a.finished {
		a.pending = append(a.pending, p...)
		a.wake.Signal()
	}
	return true
}

func (a *attached) finish() {
	a.mu.Lock()
	a.finished = true
	a.wake.Signal()
	a.mu.Unlock()
}

func (a *attached) writer() {
	defer a.conn.Close()
	for {
		a.mu.Lock()
		for len(a.pending) == 0 && !a.finished {
			a.wake.Wait()
		}
		p := a.pending
		a.pending = nil
		a.mu.Unlock()
		if len(p) == 0 {
			return
		}
		if _, err := a.conn.Write(p); err != nil {
			a.mu.Lock()
			a.finished, a.pending = true, nil
			a.mu.Unlock()
			return
		}
	}
}

func newSession(id string, o CreateOptions) (*session, error) {
	path, argv, name, err := shellCommand(o.Command)
	if err != nil {
		return nil, err
	}
	cols, rows := o.Cols, o.Rows
	if cols <= 0 || rows <= 0 {
		cols, rows = 80, 24
	}
	cols, rows = saneSize(cols, rows)
	// "~" is the home directory, as in a saved machine's directory.
	dir := o.Dir
	if dir == "" || dir == "~" {
		dir, _ = os.UserHomeDir()
	} else if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, rest)
	}
	argv, promptEnv := withPrompt(o.Prompt, o.Command, name, argv)
	token := NewID() + NewID() + NewID()
	env := append(sessionEnv(id, append(promptEnv, o.Env...)), "OSC7577_TOKEN="+token)
	p, err := startPTY(path, argv, dir, env, cols, rows)
	if err != nil {
		return nil, err
	}
	s := &session{
		id: id, shell: name, created: time.Now(), p: p,
		command: runsCommand(o.Command), place: o.Place, prompt: o.Prompt, dir: dir,
		cols: cols, rows: rows,
	}
	s.status.token = token
	if err := s.emulate(); err != nil {
		p.hangup()
		go p.wait() // or it would stay a zombie
		return nil, err
	}
	s.run()
	return s, nil
}

// emulate makes the session's screen, and what else it needs to run.
func (s *session) emulate() error {
	s.clients = map[*attached]struct{}{}
	s.done, s.read, s.parked = make(chan struct{}), make(chan struct{}), make(chan chan struct{}, 1)
	s.replies = make(chan struct{}, 8)
	// What the emulator would answer programs is dropped: the windows'
	// terminals answer them, but for the status protocol (status.go).
	term, err := vt.New(s.cols, s.rows, scrollback, func() { s.bells.Add(1) })
	s.vt = term
	return err
}

// run follows the session's program until it ends.
func (s *session) run() {
	go func() {
		s.readOutput()
		close(s.read)
	}()
	go func() {
		if !s.waited {
			// How the program ended can be asked once: not as another
			// server takes over (upgrade_linux.go), which would then not
			// learn it.
			s.p.awaitEnd()
			gate.RLock()
			code := s.p.wait()
			s.mu.Lock()
			s.waited, s.code = true, code
			s.mu.Unlock()
			gate.RUnlock()
		}
		// What it printed last is still to read; then hang up whatever
		// else holds the terminal, as terminal apps do.
		select {
		case <-s.read:
		case <-time.After(150 * time.Millisecond):
		}
		// Whole before an upgrade, or not begun.
		gate.RLock()
		defer gate.RUnlock()
		// Closed also when reading ended by itself, so that a session
		// whose shell ended keeps no descriptor.
		s.p.close()
		<-s.read
		s.mu.Lock()
		s.exited, s.exitedAt = true, time.Now()
		for a := range s.clients {
			a.finish()
		}
		clear(s.clients)
		s.mu.Unlock()
		close(s.done)
		if !s.kept() {
			s.vt.Close()
		}
	}()
}

// runsCommand tells whether what a session starts is a command, and not a
// shell to type into: none at all, or a shell with nothing to run.
func runsCommand(cmd []string) bool {
	if len(cmd) == 0 {
		return false
	}
	switch strings.TrimSuffix(strings.ToLower(filepath.Base(cmd[0])), ".exe") {
	case "sh", "bash", "dash", "zsh", "ksh", "ash", "fish", "nu", "elvish", "pwsh", "powershell", "cmd":
	default:
		return true
	}
	return slices.ContainsFunc(cmd[1:], func(arg string) bool {
		return !strings.HasPrefix(arg, "-") || !strings.HasPrefix(arg, "--") && strings.Contains(arg, "c")
	})
}

// kept is SessionInfo.Kept: its screen stays too, until it is forgotten.
func (s *session) kept() bool { return s.command && s.place != nil }

// sessionEnv returns the environment of a session's shell: the server's,
// without what other terminals and an AppImage set, and what terminal
// apps set, and extra, in place of the server's variables of its names.
func sessionEnv(id string, extra []string) []string {
	var env []string
	hasLang := false
	own := map[string]bool{}
	for _, kv := range extra {
		k, _, _ := strings.Cut(kv, "=")
		own[k] = true
	}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch {
		case own[k]:
			continue
		case k == "TERM", k == "COLORTERM", k == "TERM_PROGRAM", k == "TERM_PROGRAM_VERSION",
			k == "TERM_SESSION_ID", k == "TMUX", k == "TMUX_PANE", k == "STY", k == "WINDOWID",
			k == "COLUMNS", k == "LINES", k == "SHLVL", k == "OLDPWD", k == "PWD", k == "_", k == "OSC7577_TOKEN",
			strings.HasPrefix(k, "ITERM_"), strings.HasPrefix(k, "GHOSTTY_"), strings.HasPrefix(k, "KITTY_"),
			strings.HasPrefix(k, "VSCODE_"), strings.HasPrefix(k, "WEZTERM_"), strings.HasPrefix(k, "ALACRITTY_"),
			strings.HasPrefix(k, "LEX_"), strings.HasPrefix(k, "GOREX_"), strings.HasPrefix(k, "MYGO_"),
			appImageEnv(k):
			continue
		case k == "LANG" || k == "LC_ALL" || k == "LC_CTYPE":
			hasLang = true
		}
		env = append(env, kv)
	}
	env = append(env,
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"TERM_PROGRAM=Lex",
		"TERM_PROGRAM_VERSION="+AppVersion,
		"LEX_SESSION="+id,
		// For "lex list", "send", "send-key" and "capture" in the session,
		// to find this server, and Lex itself (shim.go puts "lex" on the
		// PATH, and LEX_BIN is the executable it runs).
		"LEX_DIR="+Dir(),
	)
	bin := binPath()
	if Upgradable {
		// The executable may go once another took its place: not so the
		// command, which runs the one that serves.
		bin = filepath.Join(shimDir(), "lex")
	}
	if bin != "" {
		env = append(env, "LEX_BIN="+bin)
	}
	if !hasLang {
		env = append(env, "LANG=en_US.UTF-8")
	}
	return withShimPath(append(env, extra...), shimDir())
}

func (s *session) readOutput() {
	buf := make([]byte, 64<<10)
	for {
		n, err := s.p.read(buf)
		if n > 0 {
			data := buf[:n] // which nothing below keeps
			s.mu.Lock()
			s.vt.Feed(data)
			s.modes.feed(data)
			if len(s.tail) > 0 {
				s.tail = unfinished(append(s.tail, data...))
			} else {
				s.tail = unfinished(data)
			}
			s.output += uint64(n)
			s.lastOutput = time.Now()
			asked := s.status.feed(data, s.lastOutput)
			var full []byte
			for a := range s.clients {
				p := data
				if a.partial && !s.modes.alt {
					if full == nil {
						full = append([]byte(resetTerminal), s.snapshot()...)
					}
					p, a.partial = full, false
				}
				if !a.send(p) {
					a.finish()
					delete(s.clients, a)
				}
			}
			s.mu.Unlock()
			if asked > 0 {
				s.answer(statusReply)
			}
		}
		if err != nil && !park(err, s.parked) {
			return
		}
	}
}

// answer writes the server's own answer to the program. It does not wait,
// as the program may read it only once more of its output was read, and
// drops the answers of a program that asks on and reads none.
func (s *session) answer(reply string) {
	select {
	case s.replies <- struct{}{}:
		go func() {
			s.p.write([]byte(reply))
			<-s.replies
		}()
	default:
	}
}

// snapshot is the session's title and screen, for a window to show; s.mu
// is held.
func (s *session) snapshot() []byte {
	snap := s.vt.Snapshot()
	if title := s.vt.Title(); title != "" {
		snap = append([]byte("\x1b]2;"+title+"\x07"), snap...)
	}
	return snap
}

// attach attaches a connection: it gets a snapshot of the session's
// screen and scrollback at its size, then what the session prints, and
// what it sends is typed.
func (s *session) attach(conn net.Conn, cols, rows int) {
	a := newAttached(conn)
	s.mu.Lock()
	if cols > 0 && rows > 0 {
		// The screen reflows to the window's size, which the program
		// learns next.
		s.vt.Resize(saneSize(cols, rows))
	}
	a.partial = s.modes.alt
	a.send(s.snapshot())
	exited := s.exited
	if exited {
		a.finish()
	} else {
		s.clients[a] = struct{}{}
	}
	s.mu.Unlock()
	go a.writer()
	if exited {
		return
	}
	if cols > 0 && rows > 0 {
		s.resize(cols, rows)
	}
	buf := make([]byte, 32<<10)
	for {
		n, err := conn.Read(buf)
		if n > 0 {
			s.typed(buf[:n])
		}
		if err != nil {
			break
		}
	}
	s.mu.Lock()
	if _, ok := s.clients[a]; ok {
		delete(s.clients, a)
		a.finish()
	}
	s.mu.Unlock()
}

// typed is input from a window. An upgrade under way does not hold it up:
// what waited would be lost with the connection.
func (s *session) typed(p []byte) {
	if gate.TryRLock() {
		defer gate.RUnlock()
	}
	if text, ends := typedLine(p); ends || text {
		s.mu.Lock()
		s.typedAt = time.Time{}
		if !ends {
			s.typedAt = time.Now()
		}
		s.mu.Unlock()
	}
	s.input(p)
}

// typedLine tells whether what a window sent is text the user typed or
// pasted, or ends the line they were typing: Enter, Ctrl+C, Ctrl+D or
// Ctrl+U. The rest is sequences: other keys, the mouse, and what the
// terminal answers programs by itself.
func typedLine(p []byte) (text, ends bool) {
	if len(p) == 0 {
		return false, false
	}
	if p[0] != 0x1b {
		switch p[len(p)-1] {
		case '\r', '\n', 0x03, 0x04, 0x15:
			return true, true
		}
		return true, false
	}
	if bytes.HasPrefix(p, []byte(pasteStart)) {
		return true, false
	}
	// Keys as the kitty keyboard protocol sends them: "ESC [ 97 u", and
	// Enter's 13.
	if key, ok := bytes.CutPrefix(p, []byte("\x1b[")); ok && len(key) > 1 && key[len(key)-1] == 'u' && key[0] >= '0' && key[0] <= '9' {
		code := key[:len(key)-1]
		if i := bytes.IndexAny(code, ";:"); i >= 0 {
			code = code[:i]
		}
		return true, string(code) == "13"
	}
	return false, false
}

// typingPause is how long the user has to have typed nothing for a send to
// type into the pane: it would end up in the middle of their line, and its
// Enter run that.
const typingPause = 2 * time.Second

const userTypes = "the user is typing in that pane"

// UserTypes tells whether a send failed as the user is typing in the pane.
func UserTypes(err error) bool { return err != nil && strings.HasPrefix(err.Error(), userTypes) }

// typing is the error of a send while the user types, or nil.
func (s *session) typing() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exited || time.Since(s.typedAt) >= typingPause {
		return nil
	}
	return errors.New(userTypes + ": nothing was sent")
}

func (s *session) input(p []byte) error {
	s.mu.Lock()
	s.lastInput = time.Now()
	exited := s.exited
	s.mu.Unlock()
	if exited {
		return errExited
	}
	_, err := s.p.write(p)
	return err
}

var errExited = errors.New("the pane's program has exited")

// maxSide is the most columns or rows a terminal has: more than any screen
// shows, and few enough for the memory.
const maxSide = 4096

// saneSize keeps the size a client asks for within what a terminal can have:
// one bad number must not end the server, and with it every session.
func saneSize(cols, rows int) (int, int) {
	return min(max(cols, 1), maxSide), min(max(rows, 1), maxSide)
}

// resize sets the size of the terminal.
func (s *session) resize(cols, rows int) {
	cols, rows = saneSize(cols, rows)
	s.mu.Lock()
	if cols == s.cols && rows == s.rows {
		s.mu.Unlock()
		return
	}
	s.cols, s.rows = cols, rows
	exited := s.exited
	s.vt.Resize(cols, rows)
	// Once the program drew its screen at the new size, the windows get it
	// again.
	if s.resync == nil {
		s.resync = time.AfterFunc(resyncDelay, s.resyncScreen)
	} else {
		s.resync.Reset(resyncDelay)
	}
	s.mu.Unlock()
	if !exited {
		s.p.resize(cols, rows)
	}
}

// showAlternate shows a cleared alternate screen.
const showAlternate = "\x1b[?1049h\x1b[H\x1b[2J"

// resyncDelay is how long after the last resize the screen of a
// full-screen program is sent again.
const resyncDelay = 150 * time.Millisecond

// resyncScreen sends the windows the screen of a full-screen program as
// the session has it. A window resizes its terminal as it draws, and the
// session as the request reaches it, while the program's output is on its
// way: what the program drew for one size may land in a screen of
// another, which full-screen programs, redrawing only what changed, do
// not mend. Shells' scrollback reflows alike in both and needs nothing.
func (s *session) resyncScreen() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exited || len(s.clients) == 0 {
		return
	}
	snap := s.vt.Snapshot()
	if !bytes.Contains(snap, []byte("\x1b[?1049h")) {
		return
	}
	// Clear the alternate screen the window shows, then draw it anew.
	msg := append([]byte(showAlternate), snap...)
	for a := range s.clients {
		if !a.send(msg) {
			a.finish()
			delete(s.clients, a)
		}
	}
}

// SendOptions are how a send types into a pane.
type SendOptions struct {
	Paste  bool // as a paste, which the program may ask to have in brackets
	Keys   bool // as keys: the cursor keys as the program asked for them
	Enter  bool // then presses Enter, as a key of its own
	Answer bool // also into a program that waits for the user's answer
}

// waitsForUser starts the error of a send into a pane whose program waits
// for the user.
const waitsForUser = "it waits for the user"

// WaitsForUser tells whether a send failed as the pane's program waits for
// the user, and SendOptions.Answer was not set.
func WaitsForUser(err error) bool {
	return err != nil && strings.HasPrefix(err.Error(), waitsForUser)
}

// waiting is the error of typing into a program that waits for the user, or
// nil: a text meant as its next task, or its Enter, would answer it, and may
// allow what it asks for.
func (s *session) waiting() error {
	in := s.info()
	st := in.Status
	if in.Exited || st == nil || st.State != StateBlocked || in.Idle && isShell(in.Program, s.shell) {
		return nil
	}
	msg := waitsForUser
	if st.Kind != "" {
		msg += " (" + st.Kind + ")"
	}
	if st.Message != "" {
		msg += ": " + strconv.Quote(st.Message)
	}
	return errors.New(msg)
}

// stops tells whether keys only stop or decline: Esc and Ctrl+C, which
// allow nothing.
func stops(data []byte) bool {
	return len(data) > 0 && len(bytes.Trim(data, "\x1b\x03")) == 0
}

// answerTakes is how long after the last input a program that waited for the
// user may still seem to.
const answerTakes = time.Second

// send types data into the session as o says; of a paste in brackets, what
// would end it early is taken out.
func (s *session) send(data []byte, o SendOptions) error {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if !o.Answer && (o.Enter || !stops(data)) {
		// A program just answered or stopped takes a moment to say so.
		for {
			err := s.waiting()
			if err == nil {
				break
			}
			s.mu.Lock()
			typed := s.lastInput
			s.mu.Unlock()
			if time.Since(typed) > answerTakes {
				return err
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	s.mu.Lock()
	exited, modes := s.exited, s.modes
	s.mu.Unlock()
	if exited {
		return errExited
	}
	if o.Paste && modes.paste {
		data = append(append([]byte(pasteStart), stripPasteEnd(data)...), pasteEnd...)
	}
	if o.Keys && modes.appCursor {
		data = applicationKeys(data)
	}
	if len(data) > 0 {
		if err := s.input(data); err != nil {
			return sendError(err)
		}
		if o.Enter {
			time.Sleep(EnterDelay)
			if err := s.waiting(); err != nil && !o.Answer {
				return fmt.Errorf("%w. It began to as the text was typed, so Enter was not pressed", err)
			}
		}
	}
	if o.Enter {
		if err := s.input([]byte("\r")); err != nil {
			return sendError(err)
		}
	}
	return nil
}

func sendError(err error) error {
	if errors.Is(err, errExited) {
		return err
	}
	return fmt.Errorf("the pane closed before it took everything: %w", err)
}

// EnterDelay is how long a send waits between the text and Enter.
// Programs as Claude Code take input that arrives at once for a paste,
// and an Enter in it for a new line: it is pressed a moment after.
const EnterDelay = 150 * time.Millisecond

const pasteStart, pasteEnd = "\x1b[200~", "\x1b[201~"

// stripPasteEnd returns data without what ends a paste, nor what would
// after taking one out of the middle of another.
func stripPasteEnd(data []byte) []byte {
	out := make([]byte, 0, len(data))
	for _, b := range data {
		out = append(out, b)
		if b == '~' && bytes.HasSuffix(out, []byte(pasteEnd)) {
			out = out[:len(out)-len(pasteEnd)]
		}
	}
	return out
}

// capture returns the text the session shows: its last lines, as many as
// the session is high, or n, or all of them, scrollback included. A long
// line a program printed is one line, however many rows it wraps to.
func (s *session) capture(n int, all bool) Capture {
	s.mu.Lock()
	c := Capture{ID: s.id, Alternate: s.modes.alt, Exited: s.exited, Cols: s.cols, Rows: s.rows}
	text := s.vt.Text() // none once closed
	s.mu.Unlock()
	if c.Exited {
		c.Alternate = false
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if !all {
		if n <= 0 {
			n = c.Rows
		}
		if n < len(lines) {
			lines = lines[len(lines)-n:]
		}
	}
	if len(lines) > 0 {
		c.Text = strings.Join(lines, "\n") + "\n"
	}
	return c
}

// binPath is the executable a session's commands run Lex with: the
// AppImage, when one runs the server.
var binPath = sync.OnceValue(func() string {
	exe, _ := Executable()
	return exe
})

// kill hangs up the session and waits a little for it to end.
func (s *session) kill() {
	s.mu.Lock()
	exited := s.exited
	s.mu.Unlock()
	if !exited {
		s.p.hangup()
	}
	select {
	case <-s.done:
	case <-time.After(time.Second):
		s.p.kill()
	}
	if s.kept() {
		s.vt.Close()
	}
}

// info describes the session and what runs in its foreground.
func (s *session) info() SessionInfo {
	s.mu.Lock()
	in := SessionInfo{
		ID: s.id, Shell: s.shell, Created: s.created,
		Title: s.vt.Title(), LastOutput: s.lastOutput, LastInput: s.lastInput,
		Output: s.output, Bells: int(s.bells.Load()), Exited: s.exited, ExitCode: s.code,
		Attached: len(s.clients), Cols: s.cols, Rows: s.rows,
		Alternate: s.modes.alt && !s.exited,
		Command:   s.command, Place: s.place, Focus: s.focus, Seen: s.status.seen,
	}
	s.mu.Unlock()
	in.PID = s.p.pid()
	if in.Exited {
		in.Dir = s.dir
		return in
	}
	asOf := time.Now()
	fg := s.p.foreground()
	if fg <= 0 {
		fg = in.PID
	}
	in.Idle = fg == in.PID && !s.command
	p := inspect(fg)
	if p.name == "" {
		// The first program of a pipeline ended: "git log | less".
		fg = groupMember(fg)
		p = inspect(fg)
	}
	in.fg = fg
	in.Program, in.Args, in.Dir = p.programName(), p.args, p.dir
	if in.Program == "" {
		in.Program = s.shell
	}
	if in.Dir == "" && !in.Idle {
		in.Dir = inspect(in.PID).dir
	}
	s.mu.Lock()
	if in.Idle && isShell(in.Program, s.shell) {
		// The shell is back at its prompt, which not every shell marks:
		// what ran in it, and may have crashed, does nothing more. Not at
		// once, as a shell may report itself, before it starts a command.
		s.status.drop(asOf.Add(-shellSettles))
	}
	in.Status = s.status.current()
	s.mu.Unlock()
	return in
}

// isShell tells whether a session's first program still is its shell, and
// not one the shell gave its place to (exec). A shell called sh is often
// another by its process: bash on macOS.
func isShell(program, shell string) bool {
	if strings.EqualFold(program, shell) {
		return true
	}
	switch program {
	case "bash", "dash", "zsh", "ksh", "ash", "busybox":
		return shell == "sh"
	}
	return false
}

// shellSettles is how long after a report the shell is at its prompt for
// what made the report to have ended.
const shellSettles = time.Second

// LibraryPath is the libghostty-vt the server loads, which the app sets
// from where MyGo's terminal finds it; when empty, the server takes the
// one $MYGO_GHOSTTY_VT names or the one next to the executable, as
// lex-server does on a remote machine.
var LibraryPath string

// loadVT loads libghostty-vt, the sessions' emulator.
func loadVT() error {
	path := LibraryPath
	if path == "" {
		var err error
		if path, err = vt.Find(); err != nil {
			return err
		}
	}
	return vt.Load(path)
}
