// Package rex is Lex's session server and its client.
//
// The server owns the pseudo-terminals: shells keep running when the app
// quits, and the next launch attaches to them again, with what they printed
// replayed. The app talks to it over a Unix socket: a control connection of
// JSON lines (requests and their responses), and one connection per
// attached session that carries the terminal's bytes both ways.
package rex

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"net"
	"os"
	"path/filepath"
	"time"
)

// ProtocolVersion changes whenever the wire protocol does.
const ProtocolVersion = 1

// AppVersion is the version of the app, which sessions see in
// TERM_PROGRAM_VERSION: the app sets it before it serves.
var AppVersion = "0.0.0"

// Request is a line of the control connection, from the client.
type Request struct {
	ID     int64           `json:"id"`
	Op     string          `json:"op"`
	SID    string          `json:"sid,omitempty"`
	Cols   int             `json:"cols,omitempty"`
	Rows   int             `json:"rows,omitempty"`
	Create *CreateOptions  `json:"create,omitempty"`
	Layout json.RawMessage `json:"layout,omitempty"`
	// Data is what "send" types into the session SID, and "sendEnter"
	// before it presses Enter. They and "capture" take SID as a session's
	// ID or the start of one.
	Data []byte `json:"data,omitempty"`
	// Paste sends Data as a paste, bracketed when the program asked for
	// that (mode 2004), so that its lines do not submit one by one.
	Paste bool `json:"paste,omitempty"`
	// Keys tells that Data is keys pressed rather than text: the cursor
	// keys are sent as the program asked for them.
	Keys bool `json:"keys,omitempty"`
	// Answer has "send" and "sendEnter" type into a pane whose program
	// waits for the user, as for a permission: they refuse it otherwise
	// (WaitsForUser).
	Answer bool `json:"answer,omitempty"`
	// Lines is how many lines "capture" returns, from the end: the
	// session's height when 0; All returns them all.
	Lines int `json:"lines,omitempty"`
	// Force has "close" end a session that the lex command did not open.
	Force bool `json:"force,omitempty"`
	All   bool `json:"all,omitempty"`
	// Teaching is what "teach" installs for the machine's agents, or
	// removes when it is nil.
	Teaching *Teaching `json:"teaching,omitempty"`
	// Exe is the server that "upgrade" puts in place of this one.
	Exe string `json:"exe,omitempty"`
}

// Capture is the server's answer to "capture": the text a session shows.
type Capture struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	// Alternate tells a full-screen program's screen, which has no
	// scrollback: what scrolled off it is gone.
	Alternate bool `json:"alternate"`
	Exited    bool `json:"exited"`
	Cols      int  `json:"cols"`
	Rows      int  `json:"rows"`
}

// Response answers the Request with the same ID.
type Response struct {
	ID    int64           `json:"id"`
	Error string          `json:"error,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
	// lost is the client's own: no answer came.
	lost bool
}

// CreateOptions start a session.
type CreateOptions struct {
	// ID is the session's, from NewID, for a client that may ask again
	// when it lost the answer: a session of that ID is returned as it is.
	// The server makes one when empty.
	ID string `json:"id,omitempty"`
	// Command runs instead of the user's login shell.
	Command []string `json:"command,omitempty"`
	Dir     string   `json:"dir,omitempty"`
	Env     []string `json:"env,omitempty"`
	Cols    int      `json:"cols,omitempty"`
	Rows    int      `json:"rows,omitempty"`
	// Prompt styles the prompt of the user's shell after its own
	// configuration: PromptOhMyPosh, or "" for the shell's own (prompt.go).
	Prompt string `json:"prompt,omitempty"`
	// Place is where the app shows a session that it did not make itself.
	Place *Place `json:"place,omitempty"`
	// Resumes is a session that is gone, as after a reboot, in whose place
	// this one is: it offers to go on with the agent that ran there, in
	// that one's directory (SessionInfo.Resume), and with ResumeNow does so
	// by itself.
	Resumes   string `json:"resumes,omitempty"`
	ResumeNow bool   `json:"resumeNow,omitempty"`
}

// Resume is an agent's conversation that a session offers to go on with.
type Resume struct {
	Agent   string `json:"agent"` // its name, to show
	Command string `json:"command"`
}

// Place is where a session opened with the lex command goes: the app gives
// it a pane there, as it learns of it.
type Place struct {
	// By is the session the command ran in, if any.
	By string `json:"by,omitempty"`
	// Beside is the session its pane goes next to: right of it, or below
	// it with Down, or with Tab in a tab of its own after that one's,
	// called Name.
	Beside string `json:"beside,omitempty"`
	Down   bool   `json:"down,omitempty"`
	Tab    bool   `json:"tab,omitempty"`
	Name   string `json:"name,omitempty"`
}

// SessionInfo describes a session and what runs in it now.
type SessionInfo struct {
	ID      string    `json:"id"`
	PID     int       `json:"pid"`
	Shell   string    `json:"shell"`
	Created time.Time `json:"created"`
	// Program is the name of the program in the foreground, and Args its
	// arguments; Idle tells that it is the shell itself, at its prompt.
	Program string   `json:"program"`
	Args    []string `json:"args,omitempty"`
	Idle    bool     `json:"idle"`
	// Dir is the working directory of the program in the foreground.
	Dir string `json:"dir"`
	// Title is the last title a program set (OSC 0, OSC 2).
	Title      string    `json:"title,omitempty"`
	LastOutput time.Time `json:"lastOutput"`
	LastInput  time.Time `json:"lastInput"`
	Output     uint64    `json:"output"`
	Bells      int       `json:"bells"`
	Exited     bool      `json:"exited"`
	ExitCode   int       `json:"exitCode"`
	Attached   int       `json:"attached"`
	Cols       int       `json:"cols"`
	Rows       int       `json:"rows"`
	// Alternate tells that a full-screen program shows its screen.
	Alternate bool `json:"alternate,omitempty"`
	// Status is what the program says it does, for one that tells.
	Status *ProgramStatus `json:"status,omitempty"`
	// Seen is the "done" or "error" that Status said until the user saw
	// it, while the program has not worked since.
	Seen *ProgramStatus `json:"seen,omitempty"`
	// Command tells that the session runs a command, and no shell to type
	// into: it is never Idle.
	Command bool `json:"command,omitempty"`
	// Place is set for a session opened with the lex command.
	Place *Place `json:"place,omitempty"`
	// Focus tells that "lex focus" asked for its pane, which the app has
	// yet to show.
	Focus bool `json:"focus,omitempty"`
	// Agent is the agent that runs in it, when it could go on after a
	// reboot, and Resume what the session offers to go on with.
	Agent  string  `json:"agent,omitempty"`
	Resume *Resume `json:"resume,omitempty"`

	fg int // the process Program is
}

// Kept tells whether the session stays once its program ended, for what it
// left to be read, until it is closed: one the lex command opened to run a
// command.
func (in SessionInfo) Kept() bool { return in.Command && in.Place != nil }

// Hello is the server's answer to "hello".
type Hello struct {
	Version int       `json:"version"`
	PID     int       `json:"pid"`
	Started time.Time `json:"started"`
	Host    HostInfo  `json:"host"`
	// Exe is the server's executable, and ExeTime when it was modified
	// last as the server started: a development build compares them with
	// its own, to replace a server of an older build.
	Exe     string    `json:"exe,omitempty"`
	ExeTime time.Time `json:"exeTime,omitzero"`
	// App is the version of Lex the server is of, and Upgrades tells that
	// another's can take its place without ending sessions (upgrade.go).
	App      string `json:"app,omitempty"`
	Upgrades bool   `json:"upgrades,omitempty"`
}

// HostInfo describes the machine the server runs on.
type HostInfo struct {
	Name   string `json:"name"`
	Model  string `json:"model"`
	Chip   string `json:"chip"`
	Memory uint64 `json:"memory"`
	OS     string `json:"os"`
	User   string `json:"user"`
	Home   string `json:"home"`
	// Portable tells a machine with a battery, as a laptop, where the
	// model does not.
	Portable bool `json:"portable,omitempty"`
}

// Attach is the first line of a connection attaching to a session.
type Attach struct {
	Op   string `json:"op"` // "attach"
	SID  string `json:"sid"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

// Dir returns the directory of the server's socket, log and state:
// LEX_DIR, or Lex in the user's configuration directory.
func Dir() string {
	if d := os.Getenv("LEX_DIR"); d != "" {
		return d
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "Lex")
}

// SocketPath returns the path of the server's socket: in Dir, unless that
// is too long a path for a socket, then in the temporary directory.
func SocketPath() string {
	sock, _ := socketPath()
	return sock
}

// socketPath is SocketPath, and tells whether the socket is in the temporary
// directory. Others may write there too, and make a socket at the path, which
// they can work out, before the server does: both ends then check whose
// program the other is (checkPeer).
func socketPath() (sock string, shared bool) {
	p := filepath.Join(Dir(), "server.sock")
	if len(p) < 100 {
		return p, false
	}
	h := fnv.New32a()
	h.Write([]byte(p))
	name := fmt.Sprintf("lex-%x.sock", h.Sum32())
	if uid := os.Getuid(); uid >= 0 { // Windows has none, and a temporary directory per user
		name = fmt.Sprintf("lex-%d-%x.sock", uid, h.Sum32())
	}
	return filepath.Join(os.TempDir(), name), true
}

// errForeign is the error of a connection to another user's program.
var errForeign = errors.New("rex: another user's program is at the other end")

// checkPeer tells whether the program at the other end of conn, a connection
// to a shared socket, runs as the user uid.
func checkPeer(conn *net.UnixConn, uid int) error {
	peer, err := peerUID(conn)
	if err != nil {
		return fmt.Errorf("rex: whose program is at the other end: %w", err)
	}
	if peer != uid {
		return errForeign
	}
	return nil
}
