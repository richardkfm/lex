package vt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/plugins/terminal"
)

// The tests load the library MyGo's terminal loads, from the natives cache
// under go test, and hold this binding to MyGo's: fed the same output, both
// must give the same snapshot, text and title. A MyGo update that changes
// the library, or how its terminal sets one up, fails here.
func TestMain(m *testing.M) {
	path, err := terminal.LibraryPath()
	if err == nil {
		err = terminal.Load()
	}
	if err == nil {
		err = Load(path)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "vt:", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

const scrollback = 1 << 20

// streams are what programs print, in the kinds a session's screen sees.
var streams = map[string]string{
	"shell": func() string {
		var b strings.Builder
		b.WriteString("\x1b]2;user@host: ~/src\x07")
		for i := range 120 {
			fmt.Fprintf(&b, "\x1b[1;32muser@host\x1b[0m:\x1b[34m~/src\x1b[0m$ echo %d\r\n", i)
			fmt.Fprintf(&b, "\x1b[38;5;208mline %d\x1b[0m \x1b[38;2;10;200;30mrgb\x1b[0m \x1b[3;4mitalic\x1b[0m\r\n", i)
		}
		b.WriteString(strings.Repeat("long-line-that-wraps ", 12) + "\r\n")
		b.WriteString("\x1b]8;;https://example.com\x1b\\a link\x1b]8;;\x1b\\ \x1b[7minverse\x1b[0m\r\n")
		b.WriteString("wide: 日本語テキスト 👩‍💻 ✌🏽 e\u0301\r\n")
		b.WriteString("tabs:\tone\ttwo\x1bH\r\n")
		b.WriteString("\x1b[?2004h\x1b[1;32m$\x1b[0m partial")
		return b.String()
	}(),
	"alternate": func() string {
		var b strings.Builder
		b.WriteString("before\r\n\x1b[?1049h\x1b[?1h\x1b=\x1b[?25l\x1b[?1000;1006h\x1b[2J\x1b[H")
		b.WriteString("\x1b[3;20r")
		for r := 1; r <= 24; r++ {
			fmt.Fprintf(&b, "\x1b[%d;1H\x1b[44m%-30s\x1b[0m│ row %d", r, fmt.Sprintf(" item %d", r), r)
		}
		b.WriteString("\x1b]0;htop\x07\x1b[5;7H\x1b[4 q")
		return b.String()
	}(),
	"cleared": "a\r\nb\r\nc\x1b[H\x1b[2J\x1b[3Jafter clear\r\n$ ",
	"empty":   "",
}

func pair(t *testing.T, cols, rows int) (*terminal.Terminal, *Terminal) {
	t.Helper()
	pr, _ := io.Pipe()
	ref, err := terminal.New(terminal.Options{Conn: discard{pr}, Scrollback: scrollback})
	if err != nil {
		t.Fatal(err)
	}
	ref.Resize(cols, rows)
	got, err := New(cols, rows, scrollback, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pr.Close()
		ref.Close()
		got.Close()
	})
	return ref, got
}

func same(t *testing.T, what string, ref *terminal.Terminal, got *Terminal) {
	t.Helper()
	if a, b := ref.Snapshot(), got.Snapshot(); !bytes.Equal(a, b) {
		t.Errorf("%s: snapshots differ:\nMyGo: %q\nLex:  %q", what, a, b)
	}
	if a, b := ref.Text(), got.Text(); a != b {
		t.Errorf("%s: texts differ:\nMyGo: %q\nLex:  %q", what, a, b)
	}
	if a, b := ref.Title(), got.Title(); a != b {
		t.Errorf("%s: titles differ: MyGo %q, Lex %q", what, a, b)
	}
}

func TestSameAsMyGo(t *testing.T) {
	for name, s := range streams {
		t.Run(name, func(t *testing.T) {
			ref, got := pair(t, 80, 24)
			// In pieces, as a pseudo-terminal's reads cut it.
			for p := []byte(s); len(p) > 0; {
				n := min(len(p), 61)
				ref.Feed(p[:n])
				got.Feed(p[:n])
				p = p[n:]
			}
			same(t, "fed", ref, got)
			ref.Resize(50, 30)
			got.Resize(50, 30)
			same(t, "narrower", ref, got)
			ref.Resize(132, 20)
			got.Resize(132, 20)
			same(t, "wider", ref, got)
		})
	}
}

// A snapshot fed to a new terminal of the same size shows the same text.
// Soft wraps come back as line breaks, as the formatter writes rows, with
// MyGo's terminal too: the comparison leaves the breaks out.
func TestSnapshotRestores(t *testing.T) {
	for name, s := range streams {
		t.Run(name, func(t *testing.T) {
			a, err := New(80, 24, scrollback, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			a.Feed([]byte(s))
			b, err := New(80, 24, scrollback, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer b.Close()
			b.Feed(a.Snapshot())
			unbroken := func(s string) string { return strings.ReplaceAll(s, "\n", "") }
			if x, y := unbroken(a.Text()), unbroken(b.Text()); x != y {
				t.Errorf("restored text differs:\nwas: %q\nnow: %q", x, y)
			}
		})
	}
}

func TestBell(t *testing.T) {
	n := 0
	term, err := New(80, 24, scrollback, func() { n++ })
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Feed([]byte("a\ab\a\x1b]2;title with no bell\x07c\a"))
	if n != 3 {
		t.Errorf("bells: %d, want 3", n)
	}
}

func TestClosed(t *testing.T) {
	term, err := New(80, 24, scrollback, nil)
	if err != nil {
		t.Fatal(err)
	}
	term.Feed([]byte("\x1b]2;x\x07hello"))
	term.Close()
	term.Close()
	term.Feed([]byte("more"))
	term.Resize(10, 10)
	if s, x, ti := term.Snapshot(), term.Text(), term.Title(); s != nil || x != "" || ti != "" {
		t.Errorf("closed terminal gave %q, %q, %q", s, x, ti)
	}
}

// A library whose structs or enums moved is refused.
func TestCheckRefusesOtherLayouts(t *testing.T) {
	good := manifestOf(t)
	if err := good.check(); err != nil {
		t.Fatalf("the library's own manifest: %v", err)
	}
	cases := map[string]func(m *manifest){
		"size": func(m *manifest) {
			x := m.Types["GhosttyFormatterTerminalOptions"]
			x.Size += 8
			m.Types["GhosttyFormatterTerminalOptions"] = x
		},
		"offset": func(m *manifest) {
			x := m.Types["GhosttyFormatterScreenExtra"]
			f := x.Fields["charsets"]
			f.Offset++
			x.Fields["charsets"] = f
		},
		"enum": func(m *manifest) { m.Types["GhosttyTerminalData"].Values["TITLE"] = 99 },
		"type": func(m *manifest) { delete(m.Types, "GhosttyString") },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			m := manifestOf(t)
			change(m)
			if m.check() == nil {
				t.Error("accepted")
			}
		})
	}
}

func manifestOf(t *testing.T) *manifest {
	t.Helper()
	var m manifest
	if err := json.Unmarshal([]byte(cStringAt(call(fnTypeJSON))), &m); err != nil {
		t.Fatal(err)
	}
	return &m
}

type discard struct{ r *io.PipeReader }

func (d discard) Read(p []byte) (int, error)  { return d.r.Read(p) }
func (d discard) Write(p []byte) (int, error) { return len(p), nil }
func (d discard) Close() error                { return d.r.Close() }
