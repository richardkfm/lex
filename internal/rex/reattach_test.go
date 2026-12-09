//go:build darwin || linux || windows

package rex

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/egoist/mygo/plugins/terminal"

	"lex/internal/vt"
)

// A stream that attaches again resets the window's terminal before the
// session's screen is drawn on it: whatever the terminal showed, scrollback,
// a full-screen program's screen, modes, it then shows what a new terminal
// shown the screen does.
func TestResetBeforeSnapshot(t *testing.T) {
	if err := loadVT(); err != nil {
		t.Fatal(err)
	}
	var shown strings.Builder
	for i := range 60 {
		shown.WriteString("old line " + strings.Repeat("x", i%30) + "\r\n")
	}
	shown.WriteString("\x1b[?1049h\x1b[?1000h\x1b[?25l\x1b[5;10r\x1b[2J\x1b[Hhtop was here\x1b[4 q")

	session, err := vt.New(80, 24, scrollback, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for i := range 40 {
		session.Feed([]byte("new line " + strings.Repeat("y", i%20) + "\r\n"))
	}
	session.Feed([]byte("\x1b]2;now\x07$ "))
	snap := session.Snapshot()

	window := newTerm(t)
	window.Feed([]byte(shown.String()))
	window.Feed([]byte(resetTerminal))
	window.Feed(snap)

	fresh := newTerm(t)
	fresh.Feed(snap)

	if a, b := window.Text(), fresh.Text(); a != b {
		t.Errorf("text after reset differs:\nreset: %q\nfresh: %q", a, b)
	}
	if a, b := window.Snapshot(), fresh.Snapshot(); !bytes.Equal(a, b) {
		t.Errorf("state after reset differs:\nreset: %q\nfresh: %q", a, b)
	}
}

func newTerm(t *testing.T) *terminal.Terminal {
	t.Helper()
	pr, _ := io.Pipe()
	term, err := terminal.New(terminal.Options{Conn: nopConn{pr}, Scrollback: scrollback})
	if err != nil {
		t.Fatal(err)
	}
	term.Resize(80, 24)
	t.Cleanup(func() {
		pr.Close()
		term.Close()
	})
	return term
}

type nopConn struct{ r *io.PipeReader }

func (c nopConn) Read(p []byte) (int, error)  { return c.r.Read(p) }
func (c nopConn) Write(p []byte) (int, error) { return len(p), nil }
func (c nopConn) Close() error                { return c.r.Close() }
