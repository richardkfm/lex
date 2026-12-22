package main

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"lex/internal/rex"
)

// TestRestartThenClose: the pane "Restart Shell in Pane" replaced does not
// get the focus back.
func TestRestartThenClose(t *testing.T) {
	a, _ := newTestApp(t)
	first := a.tab().Focus
	a.split(false)
	a.restartFocused()
	a.closePane(a.tab().Focus)
	if f := a.tab().Focus; f != first {
		t.Errorf("the focus is on %+v, closed %v", f.SID, f.closed)
	}
}

// TestServerLost: the panes stay, under a notice, when the session server
// ends, rather than close as if their programs had.
func TestServerLost(t *testing.T) {
	a, tt := newTestApp(t)
	var mu sync.Mutex
	var conns []net.Conn
	c, err := rex.ConnectWith(rex.Options{Dial: func() (net.Conn, error) {
		conn, err := net.Dial("unix", rex.SocketPath())
		if err == nil {
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
		}
		return conn, err
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.client = c
	a.newTab("", os.TempDir())
	p := a.tab().Focus
	waitFor(t, tt, "the shell", func() bool { return strings.Contains(p.term.Text(), testShell.prompt) })
	mu.Lock()
	for _, conn := range conns {
		conn.Close()
	}
	mu.Unlock()
	waitFor(t, tt, "the notice", func() bool { return containsText(tt.Texts(), "Lost the connection to the session server") })
	if p.closed || len(a.tabs) != 2 {
		t.Errorf("closed %v, %d tabs", p.closed, len(a.tabs))
	}
}

// TestDamagedSettings: a settings file cut short is kept aside, and the
// next one is written whole.
func TestDamagedSettings(t *testing.T) {
	t.Setenv("LEX_DIR", t.TempDir())
	was := prefs
	defer func() { prefs = was; applyFont(); applyAppearance() }()
	damaged := `{"theme": "x", "fontSi`
	if err := os.WriteFile(settingsPath(), []byte(damaged), 0o600); err != nil {
		t.Fatal(err)
	}
	loadSettings()
	saveSettings()
	if b, _ := os.ReadFile(settingsPath() + ".bad"); string(b) != damaged {
		t.Errorf("kept %q", b)
	}
	if b, _ := os.ReadFile(settingsPath()); !strings.HasSuffix(string(b), "}") {
		t.Errorf("saved %q", b)
	}
}

// TestReplaceFile: a link whose file is not there yet stays a link, and a
// file keeps its permissions whatever the umask.
func TestReplaceFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links and permissions")
	}
	dir := t.TempDir()
	link, target := filepath.Join(dir, "link"), filepath.Join(dir, "target")
	if err := os.Symlink("target", link); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"one", "two"} {
		if err := replaceFile(link, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(target); string(b) != text {
			t.Errorf("target %q", b)
		}
		os.Chmod(target, 0o664)
	}
	if err := replaceFile(link, []byte("three"), 0o644); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Lstat(link); st.Mode()&os.ModeSymlink == 0 {
		t.Error("the link is a file now")
	}
	if st, _ := os.Stat(target); st.Mode().Perm() != 0o664 {
		t.Errorf("mode %v", st.Mode())
	}
}
