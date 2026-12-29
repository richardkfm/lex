package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lex/internal/rex"
)

// testShell is the shell of the tests: its prompt ends with prompt, and
// typing run runs program for a while in dir.
var testShell = func() (s struct{ path, prompt, run, program, dir string }) {
	if runtime.GOOS == "windows" {
		s.path, s.prompt, s.program, s.dir = "cmd.exe", ">", "PING", os.Getenv("SystemRoot")
		s.run = `cd /d ` + s.dir + ` && ping -n 4 127.0.0.1 >nul`
		return
	}
	s.path, s.prompt, s.run, s.program, s.dir = "/bin/sh", "$", "cd /usr/bin && sleep 3", "sleep", "/usr/bin"
	if os.Geteuid() == 0 {
		s.prompt = "#" // sh's prompt for root, as in containers
	}
	return
}()

// testDir is a directory of the tests' own: in /tmp, whose path is short
// enough for the socket, on macOS.
func testDir(t *testing.T) string {
	base := "/tmp"
	if runtime.GOOS == "windows" {
		base = ""
	}
	dir, err := os.MkdirTemp(base, "lex")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// newTestApp starts a session server of its own and an app on it, whose
// view runs without a window.
func newTestApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	dir := testDir(t)
	t.Setenv("LEX_DIR", dir)
	t.Setenv("SHELL", testShell.path)
	setServerLibrary()
	go rex.Serve()
	var client *rex.Client
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(rex.SocketPath()); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	client, err := rex.Connect()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		client.Shutdown()
		time.Sleep(100 * time.Millisecond)
		os.RemoveAll(dir)
	})
	registerFonts()
	// No app runs to take the appearance.
	setThemeSource = func(mygo.ThemeSource) {}
	// Nor to show notifications.
	a := &App{client: client, showNote: func(note) func() { return func() {} }}
	a.newTab("", os.TempDir())
	tt := ui.NewTester(a.view, 1000, 620)
	return a, tt
}

// refresh asks the server what runs in the sessions, as the window does
// every half second.
func refresh(a *App) {
	infos, _ := a.client.List()
	byID := map[string]rex.SessionInfo{}
	for _, in := range infos {
		byID[in.ID] = in
	}
	a.apply("", byID)
}

// waitFor runs frames until cond holds, or fails after a few seconds.
func waitFor(t *testing.T, tt *ui.Tester, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s; texts %q", what, tt.Texts())
		}
		time.Sleep(20 * time.Millisecond)
		tt.Frame()
	}
}

func paneShows(p *Pane, s string) bool {
	return p.term != nil && strings.Contains(p.term.Text(), s)
}

func TestPanesAndTabs(t *testing.T) {
	a, tt := newTestApp(t)
	tab := a.tab()
	p := tab.Focus
	waitFor(t, tt, "the shell", func() bool { return p.term != nil && strings.Contains(p.term.Text(), testShell.prompt) })

	// The command palette splits the pane.
	a.openPalette()
	tt.Frame()
	tt.Type("split right")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if n := len(tab.panes()); n != 2 {
		t.Fatalf("%d panes after Split Right", n)
	}
	if a.paletteOpen.Peek() {
		t.Error("the palette stays open")
	}
	right := tab.Focus
	if right == p {
		t.Fatal("the new pane does not have the focus")
	}

	// The header's buttons split down and zoom.
	if err := tt.Click("Split Down"); err != nil {
		t.Fatal(err)
	}
	if n := len(tab.panes()); n != 3 || !tab.Root.B.Vertical {
		t.Fatalf("%d panes after Split Down", n)
	}
	if err := tt.Click("Zoom"); err != nil {
		t.Fatal(err)
	}
	if tab.Zoom == nil {
		t.Fatal("not zoomed")
	}
	a.toggleZoom()

	// Focus moves between panes by where they are: the frame after the one
	// that lays them out anew knows where.
	tt.Frame()
	tt.Frame()
	a.moveFocus(-1, 0)
	if tab.Focus != p {
		t.Errorf("focus left went to pane %d, not %d", tab.Focus.ID, p.ID)
	}
	a.moveFocus(1, 0)
	if tab.Focus == p {
		t.Error("focus right stayed")
	}

	// Typing reaches the shell, and the header follows its directory.
	a.focusReq = p
	tab.setFocus(p)
	a.touch()
	tt.Frame()
	tt.Type(testShell.run)
	tt.Key(0, ui.KeyEnter)
	waitFor(t, tt, testShell.program+" in the header", func() bool {
		refresh(a)
		name, detail := p.label()
		return strings.EqualFold(name, testShell.program) && samePath(detail, shortDir(testShell.dir))
	})

	// A second tab, renamed, then closed with its pane.
	a.newTab("", os.TempDir())
	if len(a.tabs) != 2 || a.active != 1 {
		t.Fatalf("%d tabs, active %d", len(a.tabs), a.active)
	}
	a.startRename()
	tt.Frame()
	tt.Type("logs")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.tabs[1].Name != "logs" {
		t.Errorf("tab named %q", a.tabs[1].Name)
	}
	a.closeFocused()
	if len(a.tabs) != 1 || a.active != 0 {
		t.Fatalf("%d tabs, active %d, after closing the last pane of a tab", len(a.tabs), a.active)
	}

	// A shell that exits closes its pane. Its prompt comes first: typed
	// before the shell reads it (cmd under ConPTY, on a slow machine), the
	// exit could be lost.
	a.selectTab(0)
	tab.setFocus(right)
	waitFor(t, tt, "the right pane's shell", func() bool {
		return right.term != nil && strings.Contains(right.term.Text(), testShell.prompt)
	})
	// cmd has taken over five seconds to end, on a busy runner, or not
	// seen what was typed: it is told again every five seconds, for up to
	// twenty, and a failure shows what the pane shows.
	right.term.Send([]byte("exit\r"))
	deadline, again := time.Now().Add(20*time.Second), time.Now().Add(5*time.Second)
	for len(tab.panes()) != 2 {
		if time.Now().After(deadline) {
			t.Fatalf("the pane did not close after exit; it shows %q", right.term.Text())
		}
		if time.Now().After(again) {
			right.term.Send([]byte("exit\r"))
			again = time.Now().Add(5 * time.Second)
		}
		time.Sleep(20 * time.Millisecond)
		tt.Frame()
	}
}

func TestRestore(t *testing.T) {
	a, tt := newTestApp(t)
	a.split(false)
	a.tab().Root.Ratio = 0.3
	a.newTab("", testShell.dir)
	a.tabs[1].Name = "second"
	tt.Frame()
	a.saveNow()
	sids := map[string]bool{}
	for _, tab := range a.tabs {
		for _, p := range tab.panes() {
			sids[p.SID] = true
			p.term.Close() // detach, as when the app quits
		}
	}
	// Another app, as the next launch, finds them all.
	b := &App{client: a.client}
	if !b.restore() {
		t.Fatal("nothing restored")
	}
	if len(b.tabs) != 2 || b.tabs[1].Name != "second" || b.active != 1 {
		t.Fatalf("restored %d tabs, active %d", len(b.tabs), b.active)
	}
	if r := b.tabs[0].Root; r.Pane != nil || r.Ratio != 0.3 {
		t.Errorf("first tab's root %+v", r)
	}
	for _, tab := range b.tabs {
		for _, p := range tab.panes() {
			if !sids[p.SID] || p.restored {
				t.Errorf("pane of session %q not attached again", p.SID)
			}
		}
	}
}

func TestLabels(t *testing.T) {
	home, _ := os.UserHomeDir()
	site, short := filepath.Join(home, "Sites", "rex-snake"), filepath.Join("~", "Sites", "rex-snake")
	p := &Pane{info: rex.SessionInfo{Shell: "zsh", Program: "zsh", Idle: true, Dir: site}}
	if n, d := p.label(); n != "zsh" || d != short {
		t.Errorf("shell label %q %q", n, d)
	}
	p.info = rex.SessionInfo{Shell: "fish", Program: "lazygit", Dir: site}
	p.title = "lazygit ~/Sites/rex-snake"
	if n, d := p.label(); n != "Git Changes" || d != short {
		t.Errorf("lazygit label %q %q", n, d)
	}
	p.info.Program = "codex"
	p.title = "Stress-test Snake demo | rex-snake"
	if n, d := p.label(); n != p.title || d != "" {
		t.Errorf("codex label %q %q", n, d)
	}
	p.info, p.title = rex.SessionInfo{Shell: "zsh", Program: "ssh", Args: []string{"ssh", "-p", "22", "box.local"}}, ""
	if n, d := p.label(); n != "SSH" || d != "box.local" {
		t.Errorf("ssh label %q %q", n, d)
	}
	// Windows's consoles name the shell in their title as a program runs.
	p.info, p.title = rex.SessionInfo{Shell: "cmd", Program: "node", Dir: site}, `C:\WINDOWS\system32\cmd.exe - node app.js`
	if n, d := p.label(); n != "Node" || d != short {
		t.Errorf("node label %q %q", n, d)
	}
	if d := shortDir(filepath.FromSlash("/private/tmp/a/b/c/d/e")); d != filepath.FromSlash("…/d/e") {
		t.Errorf("short dir %q", d)
	}
}

// TestCloseButtons presses and releases the close buttons that show while
// the pointer is over a tab or a pane, with a frame between: pressing one
// must not hide it.
func TestCloseButtons(t *testing.T) {
	a, tt := newTestApp(t)
	first := a.tabs[0]
	a.newTab("", os.TempDir())
	tt.Frame()
	track, ok := tt.Find("Tabs")
	if !ok {
		t.Fatal("no tab bar")
	}
	// The pointer over the first tab shows its close button.
	tt.MoveTo(ui.Point{X: track.X + 40, Y: track.Y + track.H/2})
	tt.Frame()
	x, ok := tt.Find("Close Tab")
	if !ok {
		t.Fatalf("no close button over the tab; texts %q", tt.Texts())
	}
	tt.Press(ui.Point{X: x.X + x.W/2, Y: x.Y + x.H/2}, 0)
	tt.Frame()
	tt.Release(ui.Point{X: x.X + x.W/2, Y: x.Y + x.H/2})
	tt.Frame()
	if len(a.tabs) != 1 || slices.Contains(a.tabs, first) {
		t.Fatalf("%d tabs after clicking the first one's close button", len(a.tabs))
	}

	// A pane without the focus shows its buttons under the pointer.
	a.split(false)
	tt.Frame()
	tt.Advance(time.Second) // the panes settle in their new places
	tab := a.tab()
	left := tab.panes()[0]
	if tab.Focus == left {
		t.Fatal("the left pane has the focus")
	}
	b := left.bounds()
	tt.MoveTo(ui.Point{X: b.X + 60, Y: b.Y + headerH/2})
	tt.Frame()
	cx, cy := b.X+b.W-8-13, b.Y+headerH/2 // the last button of the header
	tt.Press(ui.Point{X: cx, Y: cy}, 0)
	tt.Frame()
	tt.Release(ui.Point{X: cx, Y: cy})
	tt.Frame()
	if ps := tab.panes(); len(ps) != 1 || ps[0] == left {
		t.Fatalf("%d panes after clicking the left pane's close button", len(ps))
	}
}

// TestPaletteScrolls checks that the wheel scrolls a palette longer than
// it shows, and that the keys bring the selection back into view.
func TestPaletteScrolls(t *testing.T) {
	registerFonts()
	a := &App{}
	tab := &Tab{ID: 1}
	for i := range 20 {
		n := &Node{Pane: &Pane{ID: i, Tab: tab, info: rex.SessionInfo{Shell: fmt.Sprintf("shell%02d", i)}}}
		n.Pane.Node = n
		if tab.Root == nil {
			tab.Root = n
		} else {
			tab.Root = &Node{A: tab.Root, B: n, Ratio: 0.5}
		}
	}
	a.tabs = []*Tab{tab}
	tt := ui.NewTester(a.palette, 1000, 620)
	a.openPalette()
	tt.Frame()
	// A row out of sight finds an empty box.
	top, _ := tt.Find("shell00")
	row10, _ := tt.Find("shell10")
	tt.MoveTo(ui.Point{X: top.X, Y: top.Y + 100})
	tt.Scroll(ui.Point{X: top.X, Y: top.Y + 100}, 0, 300)
	tt.Frame()
	if r, _ := tt.Find("shell10"); r.Y != row10.Y-300 {
		t.Errorf("scrolled 300: a row moved from %v to %v", row10.Y, r.Y)
	}
	if r, _ := tt.Find("shell00"); r.Y+r.H > top.Y {
		t.Errorf("scrolled 300: the first row still shows, at %v", r.Y)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if r, _ := tt.Find("shell01"); r.Y+r.H <= top.Y {
		t.Errorf("the keys chose a row out of sight, at %v above %v", r.Y, top.Y)
	}
}

// TestSettingsPanel opens the settings with the gear and changes them
// with clicks: each change reaches the terminals' font and settings.json.
func TestSettingsPanel(t *testing.T) {
	saved, font := prefs, termFont
	t.Cleanup(func() { prefs, termFont = saved, font })
	prefs = settings{FontSize: defaultFontSize}
	applyFont()
	a, tt := newTestApp(t)
	tt.Frame()
	click := clicker(t, tt)
	click("Settings")
	if !a.settingsOpen.Peek() {
		t.Fatal("the gear did not open the settings")
	}
	click("Text")
	click("Bar")
	click("Relaxed")
	click("Ligatures")
	click("Blinking cursor")
	click("Bigger Text")
	click("General")
	if !tt.HasExactText(versionLabel(rex.AppVersion)) {
		t.Errorf("General shows no version; texts %q", tt.Texts())
	}
	click("GitHub")
	if got := tt.OpenedURLs(); !slices.Equal(got, []string{repoURL}) {
		t.Errorf("the GitHub link opened %q", got)
	}
	click("Notifications")
	want := settings{FontSize: defaultFontSize + 1, LineHeight: 1.2, Cursor: "bar", NoBlink: true, NoLigatures: true, NoNotify: true}
	if !reflect.DeepEqual(prefs, want) {
		t.Fatalf("settings after the clicks: %+v, want %+v", prefs, want)
	}
	if termFont.LineHeight != 1.2 || termFont.Size != defaultFontSize+1 || !slices.Contains(termFont.Features, "-calt") {
		t.Errorf("the terminals' font is %+v", termFont)
	}
	b, err := os.ReadFile(settingsPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`"cursor": "bar"`, `"noLigatures": true`, `"lineHeight": 1.2`, `"noNotify": true`} {
		if !strings.Contains(string(b), s) {
			t.Errorf("settings.json has no %s:\n%s", s, b)
		}
	}
	if got := string(prefs.cursorSequence()); got != "\x1b[6 q" {
		t.Errorf("the sequence of a steady bar is %q", got)
	}
	click("Text")
	click("Reset")
	if prefs.FontSize != defaultFontSize {
		t.Errorf("Reset left the text size at %v", prefs.FontSize)
	}
}

// TestTerminalTakesFocus checks that the terminal hears that it has the
// focus, beside the pane following it: its block cursor fills, where a
// terminal that thinks it has none draws its outline.
func TestTerminalTakesFocus(t *testing.T) {
	saved := prefs
	t.Cleanup(func() { prefs = saved })
	prefs = settings{FontSize: defaultFontSize, NoBlink: true}
	applyFont()
	a, tt := newTestApp(t)
	tt.SetFocused(true)
	p := a.tab().Focus
	waitFor(t, tt, "the shell", func() bool { return p.term != nil && strings.Contains(p.term.Text(), testShell.prompt) })
	if err := tt.Focus("Terminal"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	b := p.bounds()
	img := tt.Image()
	accent := colorsFor(true).accent
	lit := 0
	for y := int(b.Y + headerH); y < int(b.Y+b.H); y++ {
		for x := int(b.X); x < int(b.X+b.W); x++ {
			c := img.RGBAAt(x, y)
			d := func(u, v uint8) int { return max(int(u)-int(v), int(v)-int(u)) }
			if d(c.R, accent.R) < 24 && d(c.G, accent.G) < 24 && d(c.B, accent.B) < 24 {
				lit++
			}
		}
	}
	if w, h := termFont.Size*0.5, termFont.Size; float32(lit) < w*h {
		t.Errorf("the focused terminal's cursor lights %d pixels: an outline, as if it had no focus", lit)
	}
}

// TestHostPopover checks that the host's popover shows all it holds in a
// low window, by scrolling, and that the pane has the focus after it, and
// after a banner's button: what was typed then went nowhere.
func TestHostPopover(t *testing.T) {
	a, tt := newTestApp(t)
	a.hello.Host = rex.HostInfo{Name: "here", Model: "Model", Chip: "Chip", Memory: 1 << 30, OS: "System", User: "me"}
	tt.SetFocused(true)
	p := a.tab().Focus
	waitFor(t, tt, "the shell", func() bool { return paneShows(p, testShell.prompt) })
	if err := tt.Focus("Terminal"); err != nil {
		t.Fatal(err)
	}
	clicker(t, tt)("Host here")
	if !a.hostOpen.Peek() {
		t.Fatal("the chip did not open the popover")
	}
	const last = "Sessions live in the server: quit Lex and they keep running, and come back as they were when it opens again."
	whole, _ := tt.Find(last)
	tt.Resize(560, 340)
	tt.Frame()
	tt.Scroll(ui.Point{X: 150, Y: 200}, 0, 2000)
	tt.Advance(time.Second)
	if r, _ := tt.Find(last); whole.H == 0 || r.H < whole.H || r.Y+r.H > 340 {
		t.Errorf("the popover's end shows at %v in a window 340 high, and is %v high", r, whole.H)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.hostOpen.Peek() || !tt.Focused("Terminal") {
		t.Errorf("after Escape the popover is open: %v; the terminal has the focus: %v", a.hostOpen.Peek(), tt.Focused("Terminal"))
	}

	// A banner's button leaves it the focus.
	a.err = "went wrong"
	a.touch()
	tt.Resize(1000, 620)
	tt.Frame()
	clicker(t, tt)("Dismiss")
	if a.err != "" || !tt.Focused("Terminal") {
		t.Errorf("after Dismiss the banner says %q; the terminal has the focus: %v", a.err, tt.Focused("Terminal"))
	}
}

func containsText(texts []string, s string) bool {
	for _, t := range texts {
		if strings.Contains(t, s) {
			return true
		}
	}
	return false
}

// Choosing a pane in the palette while another is zoomed shows it: Close
// Pane is to end the one that shows.
func TestPaletteUnhidesPane(t *testing.T) {
	a, tt := newTestApp(t)
	tab := a.tab()
	left := tab.Focus
	a.split(false)
	right := tab.Focus
	tab.Zoom = right
	tt.Frame()
	a.openPalette()
	tt.Frame()
	items := a.paletteItems()
	if len(items) < 2 {
		t.Fatalf("%d items", len(items))
	}
	items[0].run()
	if tab.Focus != left || tab.Zoom != left {
		t.Errorf("the focus is on the left pane: %v; it shows: %v", tab.Focus == left, tab.Zoom == left)
	}
}
