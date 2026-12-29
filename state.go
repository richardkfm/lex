package main

import (
	"cmp"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"lex/internal/rex"
)

// Tab is a tab of the window: panes in a tree of splits.
type Tab struct {
	ID   int
	Name string // the name the user gave it, "" to follow its panes
	// Host is the machine its panes run on, an ssh destination, or "" for
	// this one (hosts.go).
	Host string
	Root *Node
	// Focus is the pane with the focus, and Zoom the pane that fills the
	// tab, when one does.
	Focus *Pane
	Zoom  *Pane
	// recent lists the panes by when they had the focus last, the latest
	// last: closing a pane gives the focus back to the one before.
	recent []*Pane
}

// Node is a pane, or a split of two nodes.
type Node struct {
	ID     int
	Pane   *Pane
	Parent *Node
	// Vertical stacks A above B; otherwise A is left of B. Ratio is A's
	// share of the room.
	Vertical bool
	Ratio    float32
	A, B     *Node
}

// Pane is a terminal attached to a session of the server, or a pane
// that plays an animation (animations.go).
type Pane struct {
	ID     int
	SID    string
	Tab    *Tab
	Node   *Node
	term   *terminal.Terminal
	stream *rex.Stream
	// anim is the animation the pane plays, for one without a session,
	// and player plays it.
	anim   string
	player *animPlayer

	// info is what the server last said of the session.
	info rex.SessionInfo
	// title is the last title the program set.
	title string
	// lastData is when the session last printed, in Unix nanoseconds;
	// printing tells that the window was told (App.printed), and busy
	// that the pane shows it prints.
	lastData atomic.Int64
	printing atomic.Bool
	busy     bool
	// attention marks a pane that rang the bell or whose program finished
	// while it was out of sight; seen clears it.
	attention bool
	// told is since when the program needed the user, the last time Lex
	// took note, and retract takes back the notification of it, if one
	// shows (notify.go).
	told    time.Time
	retract func()
	// uploads are the files on their way to its machine (upload.go).
	uploads []*upload
	// ended tells that the program of a pane that stays then ended
	// (SessionInfo.Kept).
	ended bool
	// opened tells that the lex command opened it: when its session is
	// gone at the next launch it goes, rather than start a shell.
	opened bool
	// find is the pane's find bar (find.go).
	find finder
	// card is the pane's card in its tab's box, while it shows, and
	// inner how large its content was the last time it was not moving,
	// which it keeps while it moves.
	card   ui.Element
	inner  ui.Size
	closed bool
	// restored tells that the session was made anew for a pane of a
	// saved layout whose session was gone.
	restored bool
	// wants is the session a pane of a restored layout is to show, until its
	// host has attached it or made another in its place: the layout keeps it,
	// and closing the pane ends it.
	wants string
	// resumes is the session, gone, in whose place its session is made
	// (resume.go).
	resumes  string
	startDir string
	// host is the machine the session runs on, as its tab's Host, and home
	// its user's home there. pending marks a pane on a host whose session
	// it waits for the host to make or attach, and failed says why making
	// it failed. loginFor is the host a pane running ssh logs in to.
	host     string
	home     string
	pending  bool
	failed   string
	loginFor string
}

// App is the state of Lex's window.
type App struct {
	// machineDraft is the saved machine the settings edit, if any.
	machineDraft *machineDraft
	win          *mygo.Window
	client       *rex.Client
	hello        rex.Hello
	err          string
	// hosts are the connections to the other machines tabs run on.
	hosts map[string]*hostConn
	// killed are the sessions of panes closed here, which a list asked for
	// before may still have. typed is when a key was last pressed in a pane.
	killed map[string]bool
	typed  time.Time

	tabs   []*Tab
	active int
	nextID int

	// focusReq asks the view to give the keyboard focus to a pane's
	// terminal.
	focusReq *Pane

	// The command palette, the host's popover, the settings panel and the
	// tab being renamed.
	paletteOpen  *ui.Signal[bool]
	paletteQuery *ui.Signal[string]
	paletteSel   *ui.Signal[int]
	// paletteHosts turns the palette to the hosts to open a tab on, of
	// hostList (hostsview.go).
	paletteHosts bool
	hostList     []string
	hostOpen     *ui.Signal[bool]
	settingsOpen *ui.Signal[bool]
	renaming     *Tab
	saveDue      bool
	lastSave     time.Time
	quitting     bool
	// showNote shows notifications in place of the system, in tests.
	showNote     func(note) (retract func())
	lastSnapshot string

	// ctx is the window's context, once its view started, and posted
	// what goroutines asked to run on the main thread before it
	// (reactive.go); rev is the signal of the state, which the bindings
	// follow, and saveLater tells that a save is coming.
	postMu    sync.Mutex
	ctx       *ui.Context
	posted    []func()
	rev       *ui.Signal[int]
	saveLater bool

	// The settings panel's section ("look", "text" or "general"), the
	// font list open in it ("term" or "ui"), what it searches, and
	// whether it lists proportional fonts for the terminals; fonts are
	// the system's families, once asked for.
	settingsTab string
	fontOpen    string
	fontQuery   *ui.Signal[string]
	fontAll     bool
	fonts       []ui.FontFamily
	fontsAsked  bool

	// The background image (background.go): bg is the one drawn, bgKey
	// the picture and blur last asked for, bgGen counts the askings, and
	// bgSrc is the picture last decoded. bgShown tells that the frame
	// draws one, so that the panes are translucent.
	bg      *backdrop
	bgKey   bgKey
	bgGen   atomic.Int64
	bgMu    sync.Mutex
	bgSrc   *bgSource
	bgShown bool
	// thumbs are the little pictures of the backgrounds the settings
	// offer, by pattern id, or "file:" and a picture's path.
	thumbs map[string]*ui.Bitmap
	// shownTab is the tab the last frame showed, at shownAt among the
	// tabs, and tabDir the way the tab shown now came from: 1 from the
	// right, -1 from the left (motion.go).
	shownTab *Tab
	shownAt  int
	tabDir   float32
	// dragging tells that a divider is dragged, which the panes then
	// follow at once.
	dragging *ui.Signal[bool]

	// ompPath is where the settings found oh-my-posh, once ompAsked.
	ompPath  string
	ompAsked bool

	// skillErr is why the settings could not install or remove the
	// Claude Code skill, the last time they tried.
	skillErr string
	// sharedErr is the same for the skill in ~/.agents/skills.
	sharedErr string
	// codexErr is the same for Codex's AGENTS.md.
	codexErr string
}

func (a *App) id() int {
	a.nextID++
	return a.nextID
}

func (a *App) tab() *Tab {
	if a.active >= 0 && a.active < len(a.tabs) {
		return a.tabs[a.active]
	}
	return nil
}

// panes returns the panes of a node in order, left to right and top to
// bottom.
func (n *Node) panes() []*Pane {
	if n == nil {
		return nil
	}
	if n.Pane != nil {
		return []*Pane{n.Pane}
	}
	return append(n.A.panes(), n.B.panes()...)
}

func (t *Tab) panes() []*Pane { return t.Root.panes() }

// setFocus gives a pane the focus of its tab.
func (t *Tab) setFocus(p *Pane) {
	if p == nil {
		return
	}
	t.Focus = p
	p.attention = false
	t.recent = slices.DeleteFunc(t.recent, func(q *Pane) bool { return q == p })
	t.recent = append(t.recent, p)
}

// newPane makes a pane with a new session in dir, on a host, or this
// machine for "".
func (a *App) newPane(host, dir string, cols, rows int) *Pane {
	if host != "" {
		return a.remotePane(host, dir, "", cols, rows, false)
	}
	return a.localPane(dir, "", cols, rows)
}

// localPane makes a pane with a new session in dir on this machine, in
// place of the session resumes, if any, which is gone.
func (a *App) localPane(dir, resumes string, cols, rows int) *Pane {
	if cols <= 0 {
		cols, rows = 80, 24
	}
	info, err := a.client.Create(rex.CreateOptions{Dir: dir, Cols: cols, Rows: rows, Prompt: prefs.prompt(),
		Resumes: resumes, ResumeNow: prefs.ResumeAgents})
	if err != nil {
		log.Printf("creating a session: %v", err)
		a.err = err.Error()
		info = rex.SessionInfo{ID: "", Exited: true}
	}
	p := &Pane{ID: a.id(), SID: info.ID, info: info, startDir: dir}
	if p.info.Dir == "" {
		p.info.Dir = dir
	}
	a.attach(p, cols, rows)
	return p
}

// attach makes the pane's terminal, attached to its session.
func (a *App) attach(p *Pane, cols, rows int) {
	light, dark := termThemes()
	if p.SID == "" {
		// Nothing prints there but what Lex feeds it: reading waits until
		// the terminal closes.
		r, _ := io.Pipe()
		conn := struct {
			io.Reader
			io.Writer
			io.Closer
		}{r, io.Discard, r}
		term, err := terminal.New(terminal.Options{Conn: conn, Transparent: true, Font: termFont, Theme: light, DarkTheme: dark,
			Cursor: prefs.cursorStyle(), NoBlink: prefs.NoBlink, CursorPainter: cursorPainter()})
		if err == nil {
			term.Feed([]byte("\x1b[31mCould not start a session: " + a.err + "\x1b[0m\r\n"))
			p.term = term
		}
		return
	}
	if st := p.info.Status; needsUser(st) {
		p.told = st.Since // the window opens showing it
	}
	p.stream = a.clientOf(p).Stream(p.SID, cols, rows)
	p.stream.OnData = func(int) { a.printed(p) }
	// The terminal's callbacks change the state on the main thread.
	update := a.update
	opts := terminal.Options{
		Conn:          p.stream,
		Font:          termFont,
		Theme:         light,
		DarkTheme:     dark,
		Transparent:   true,
		Cursor:        prefs.cursorStyle(),
		NoBlink:       prefs.NoBlink,
		CursorPainter: cursorPainter(),
		// The window's shortcuts come before the program's keys.
		OnKey: func(mods ui.Modifiers, key ui.Key) bool {
			a.typed = time.Now()
			return takeShortcut(a, mods, key)
		},
		OnTitle: func(title string) {
			update(func() { p.title = title })
		},
		OnSearch: func(st terminal.SearchStatus) {
			update(func() { p.find.status = st })
		},
		OnBell: func() {
			update(func() { a.ring(p) })
		},
		OnNotify: func(title, body string) {
			if title == "" {
				title = "Lex"
			}
			update(func() {
				if p.info.Status != nil && !prefs.NoNotify {
					return // Lex notifies of what it reports: not twice
				}
				a.notify(note{title: title, body: body, pane: p})
			})
		},
		OnExit: func(int) {
			update(func() {
				if p.stream.Lost() {
					// The server ended, not the program: the pane stays,
					// with what it showed, under a notice that says so.
					if !p.closed && !a.quitting {
						a.err = lostServer
					}
					return
				}
				if p.stream.Restarted() && !p.closed && !a.quitting && a.renewPane(p) {
					return
				}
				if !p.closed && !a.quitting {
					if p.info.Kept() {
						p.ended = true // and stays, to be read
					} else {
						a.closePane(p)
					}
				}
				if p.loginFor != "" {
					a.retryHost(p.loginFor) // its link tries again
				}
			})
		},
		// What a click opens is the program's word: a link that shows one
		// address can hold another.
		OpenLink: func(link string) bool { return a.openLink(p, link) },
	}
	if p.host != "" {
		// Files and images of this computer go to the pane's first.
		opts.OnPaste = func(d transfer.Data) bool { return a.takePaste(p, d) }
		opts.OnDrop = func(paths []string) bool { return a.takeDrop(p, paths) }
	}
	term, err := terminal.New(opts)
	if err != nil {
		log.Printf("terminal: %v", err)
		a.err = err.Error()
		return
	}
	// Until a view shows it, the terminal has the session's size, so that
	// attaching changes nothing in the session.
	term.Resize(cols, rows)
	p.term = term
}

func (a *App) ring(p *Pane) {
	if t := a.tab(); t == nil || t.Focus != p || p.Tab != t || !a.focusedWin() {
		p.attention = true
	}
}

// newTab opens a tab with a shell in dir, on a host or this machine for
// "", after the active tab.
func (a *App) newTab(host, dir string) *Tab {
	t := a.tabWith(a.newPane(host, dir, 0, 0), host, "")
	a.showNewTab(t)
	return t
}

// tabWith makes a tab of one pane, on a host or this machine for "", with
// a name, or "" to follow the pane.
func (a *App) tabWith(p *Pane, host, name string) *Tab {
	t := &Tab{ID: a.id(), Host: host, Name: name}
	t.Root = &Node{ID: a.id(), Pane: p}
	p.Tab, p.Node = t, t.Root
	t.setFocus(p)
	return t
}

// showNewTab puts a new tab after the active one, and shows it.
func (a *App) showNewTab(t *Tab) {
	at := min(a.active+1, len(a.tabs))
	a.tabs = slices.Insert(a.tabs, at, t)
	a.active = at
	a.focusReq = t.Focus
	a.changed()
}

// currentDir returns the directory new panes open in: the focused pane's,
// or the home directory; "", which is the home directory, on another
// machine.
func (a *App) currentDir() string {
	t := a.tab()
	if t != nil && t.Focus != nil {
		if d := t.Focus.info.Dir; d != "" {
			return d
		}
	}
	if t != nil && t.Host != "" {
		return ""
	}
	home, _ := os.UserHomeDir()
	return home
}

// newTabHere opens a tab where the active tab runs, in its directory.
func (a *App) newTabHere() { a.newTab(a.shownHost(), a.currentDir()) }

// split splits the focused pane, the new pane right of it or below it.
func (a *App) split(vertical bool) {
	host := a.shownHost()
	a.splitWith(vertical, func(cols, rows int) *Pane { return a.newPane(host, a.currentDir(), cols, rows) })
}

// splitWith splits the focused pane, the pane newPane makes, of about
// cols×rows cells, right of it or below it.
func (a *App) splitWith(vertical bool, newPane func(cols, rows int) *Pane) {
	t := a.tab()
	if t == nil || t.Focus == nil {
		return
	}
	old := t.Focus
	t.Zoom = nil
	cols, rows := 80, 24
	if old.term != nil {
		cols, rows = old.term.Size()
		if vertical {
			rows = max(rows/2, 2)
		} else {
			cols = max(cols/2, 10)
		}
	}
	p := newPane(cols, rows)
	a.putBeside(old, p, vertical)
	t.setFocus(p)
	a.focusReq = p
	a.changed()
}

// putBeside gives the pane p half the room of old, right of it or below it.
func (a *App) putBeside(old, p *Pane, vertical bool) {
	n := old.Node
	p.Tab = old.Tab
	left := &Node{ID: a.id(), Pane: old, Parent: n}
	right := &Node{ID: a.id(), Pane: p, Parent: n}
	old.Node, p.Node = left, right
	n.Pane, n.A, n.B, n.Vertical, n.Ratio = nil, left, right, vertical, 0.5
}

// close ends what a pane that goes has here: its uploads, the notification
// of it, and its terminal, which leaves the session as it is.
func (p *Pane) close() {
	p.closed = true
	if p.retract != nil {
		p.retract()
	}
	for _, u := range p.uploads {
		u.cancel()
	}
	if p.term != nil {
		p.term.Close()
	}
}

// closePane closes a pane and ends its session.
func (a *App) closePane(p *Pane) {
	if p.closed {
		return
	}
	p.close()
	a.killSession(p)
	t := p.Tab
	if t.Zoom == p {
		t.Zoom = nil
	}
	t.recent = slices.DeleteFunc(t.recent, func(q *Pane) bool { return q == p })
	n := p.Node
	if n.Parent == nil {
		a.removeTab(t)
		return
	}
	parent := n.Parent
	other := parent.A
	if other == n {
		other = parent.B
	}
	// The other side takes the parent's place.
	parent.Pane, parent.A, parent.B, parent.Vertical, parent.Ratio = other.Pane, other.A, other.B, other.Vertical, other.Ratio
	if parent.Pane != nil {
		parent.Pane.Node = parent
	} else {
		parent.A.Parent, parent.B.Parent = parent, parent
	}
	if t.Focus == p {
		next := (*Pane)(nil)
		if k := len(t.recent); k > 0 {
			next = t.recent[k-1]
		} else if ps := t.panes(); len(ps) > 0 {
			next = ps[0]
		}
		t.Focus = nil
		t.setFocus(next)
	}
	if a.tab() == t {
		a.focusReq = t.Focus
	}
	a.changed()
}

func (a *App) removeTab(t *Tab) {
	i := slices.Index(a.tabs, t)
	if i < 0 {
		return
	}
	a.tabs = slices.Delete(a.tabs, i, i+1)
	if a.active > i || a.active >= len(a.tabs) {
		a.active = max(a.active-1, 0)
	}
	if a.renaming == t {
		a.renaming = nil
	}
	a.releaseHosts()
	if len(a.tabs) == 0 {
		a.changed()
		a.save()
		if a.win != nil {
			a.win.Close()
		}
		return
	}
	if nt := a.tab(); nt != nil {
		a.focusReq = nt.Focus
	}
	a.changed()
}

// closeTab closes a tab and ends the sessions of its panes.
func (a *App) closeTab(t *Tab) {
	for _, p := range t.panes() {
		p.close()
		a.killSession(p)
	}
	a.removeTab(t)
}

func (a *App) selectTab(i int) {
	if i < 0 || i >= len(a.tabs) {
		return
	}
	a.active = i
	t := a.tabs[i]
	if t.Focus != nil {
		t.Focus.attention = false
	}
	a.focusReq = t.Focus
	a.changed()
}

// moveFocus gives the focus to the pane next to the focused one, toward
// dx, dy.
func (a *App) moveFocus(dx, dy int) {
	t := a.tab()
	if t == nil || t.Focus == nil || t.Zoom != nil {
		return
	}
	from := t.Focus.bounds()
	cx, cy := from.X+from.W/2, from.Y+from.H/2
	var best *Pane
	bestScore := float32(1e9)
	for _, p := range t.panes() {
		if p == t.Focus {
			continue
		}
		r := p.bounds()
		var dist, overlap float32
		switch {
		case dx > 0:
			dist = r.X - (from.X + from.W)
			overlap = min(r.Y+r.H, from.Y+from.H) - max(r.Y, from.Y)
		case dx < 0:
			dist = from.X - (r.X + r.W)
			overlap = min(r.Y+r.H, from.Y+from.H) - max(r.Y, from.Y)
		case dy > 0:
			dist = r.Y - (from.Y + from.H)
			overlap = min(r.X+r.W, from.X+from.W) - max(r.X, from.X)
		default:
			dist = from.Y - (r.Y + r.H)
			overlap = min(r.X+r.W, from.X+from.W) - max(r.X, from.X)
		}
		if dist < -4 || overlap <= 0 {
			continue
		}
		// The nearest, then the one most in line with the focused pane's
		// center.
		px, py := r.X+r.W/2, r.Y+r.H/2
		off := px - cx
		if dx != 0 {
			off = py - cy
		}
		score := dist*4 + abs(off)
		if score < bestScore {
			best, bestScore = p, score
		}
	}
	if best != nil {
		t.setFocus(best)
		a.focusReq = best
		a.touch()
	}
}

func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// resizeFocused moves the nearest divider of the focused pane on the
// axis of dx, dy.
func (a *App) resizeFocused(dx, dy int) {
	t := a.tab()
	if t == nil || t.Focus == nil {
		return
	}
	vertical := dy != 0
	for n := t.Focus.Node; n.Parent != nil; n = n.Parent {
		p := n.Parent
		if p.Vertical != vertical {
			continue
		}
		step := float32(0.05)
		if dx < 0 || dy < 0 {
			step = -step
		}
		p.Ratio = min(max(p.Ratio+step, 0.1), 0.9)
		a.changed()
		return
	}
}

// equalize gives every split of the tab equal shares, by the panes on
// either side.
func (a *App) equalize() {
	t := a.tab()
	if t == nil {
		return
	}
	var walk func(n *Node) (cols, rows int)
	walk = func(n *Node) (int, int) {
		if n.Pane != nil {
			return 1, 1
		}
		ac, ar := walk(n.A)
		bc, br := walk(n.B)
		if n.Vertical {
			n.Ratio = float32(ar) / float32(ar+br)
			return max(ac, bc), ar + br
		}
		n.Ratio = float32(ac) / float32(ac+bc)
		return ac + bc, max(ar, br)
	}
	walk(t.Root)
	a.changed()
}

func (a *App) toggleZoom() {
	t := a.tab()
	if t == nil || t.Focus == nil {
		return
	}
	if t.Zoom != nil {
		t.Zoom = nil
	} else if len(t.panes()) > 1 {
		t.Zoom = t.Focus
	}
	a.focusReq = t.Focus
	a.changed()
}

// label returns how a pane names itself: its program, or the title the
// program set, and the directory it works in.
func (p *Pane) label() (name, detail string) {
	if p.anim != "" {
		return animationOf(p.anim).name, "Animation"
	}
	name, detail = p.ownLabel()
	if p.host != "" {
		host := hostLabel(p.host)
		if detail == "" {
			return name, host
		}
		return name, host + ":" + detail
	}
	return name, detail
}

// ownLabel is label, without the host.
func (p *Pane) ownLabel() (name, detail string) {
	in := p.info
	prog := programOf(in.Program)
	dir := p.shortDir(in.Dir)
	if p.pending || p.failed != "" {
		return "Shell", p.shortDir(p.startDir)
	}
	if in.Program == "" {
		return in.Shell, p.shortDir(p.startDir)
	}
	if in.Idle || prog.Shell {
		return in.Program, dir
	}
	if t := strings.TrimSpace(p.title); t != "" && !titleOfShell(t, in) {
		return t, ""
	}
	if in.Program == "ssh" {
		if host := sshHost(in.Args); host != "" {
			return "SSH", host
		}
	}
	return prog.Name, dir
}

// titleOfShell tells a title a shell set, naming the program or the
// directory, from one a program set of its own.
func titleOfShell(title string, in rex.SessionInfo) bool {
	l := strings.ToLower(title)
	for _, w := range []string{strings.ToLower(in.Program), strings.ToLower(in.Shell)} {
		// Windows's consoles title themselves with the shell's file:
		// "C:\WINDOWS\system32\cmd.exe - ping".
		if w != "" && (strings.HasPrefix(l, w) || strings.Contains(l, `\`+w+".exe")) {
			return true
		}
	}
	if home, _ := os.UserHomeDir(); strings.Contains(title, "~") || (home != "" && strings.Contains(title, home)) {
		return true
	}
	return strings.Contains(title, "@") && strings.Contains(title, ":")
}

func sshHost(args []string) string {
	for i := 1; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			if len(a) == 2 && strings.Contains("bcDEeFIiJLlmOopQRSWw", a[1:]) {
				i++
			}
			continue
		}
		return a
	}
	return ""
}

// shortDir shows a directory of this machine as shells do, from ~, and
// only its last parts when it is deep.
func shortDir(d string) string {
	home, _ := os.UserHomeDir()
	return shortDirIn(d, home, filepath.Separator, samePath)
}

// shortDir shows a directory where the pane runs: on another machine, a
// Linux one, from the home of its user there.
func (p *Pane) shortDir(d string) string {
	if p.host == "" {
		return shortDir(d)
	}
	return shortDirIn(d, p.home, '/', func(a, b string) bool { return a == b })
}

// shortDirIn is shortDir, of a machine whose home directory is home, and
// whose paths are of separator sep and equal as same says.
func shortDirIn(d, home string, sep byte, same func(a, b string) bool) string {
	if d == "" {
		return ""
	}
	if home != "" {
		if same(d, home) {
			return "~"
		}
		if len(d) > len(home) && same(d[:len(home)], home) && d[len(home)] == sep {
			d = "~" + d[len(home):]
		}
	}
	parts := strings.Split(d, string(sep))
	if len(parts) > 5 || len(d) > 48 && len(parts) > 3 {
		return "…" + string(sep) + strings.Join(parts[len(parts)-2:], string(sep))
	}
	return d
}

// samePath reports whether two paths are the same, without case on
// Windows.
func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// tabLabel names a tab: its name, or its focused pane's.
func (t *Tab) label() (name, detail string) {
	if t.Name != "" {
		return t.Name, ""
	}
	if t.Focus == nil {
		return "Shell", ""
	}
	return t.Focus.label()
}

// The saved layout: the tabs, their splits and the sessions of their
// panes, which the server keeps, and the app restores when it starts.
type savedLayout struct {
	Active int        `json:"active"`
	Tabs   []savedTab `json:"tabs"`
}

type savedTab struct {
	Name  string     `json:"name,omitempty"`
	Host  string     `json:"host,omitempty"`
	Root  *savedNode `json:"root"`
	Focus int        `json:"focus"`
	Zoom  bool       `json:"zoom,omitempty"`
}

type savedNode struct {
	SID    string `json:"sid,omitempty"`
	Opened bool   `json:"opened,omitempty"`
	// Agent tells that an agent runs there that can go on after a reboot:
	// its pane stays then, though the lex command opened it.
	Agent    bool       `json:"agent,omitempty"`
	Anim     string     `json:"anim,omitempty"`
	Dir      string     `json:"dir,omitempty"`
	Cols     int        `json:"cols,omitempty"`
	Rows     int        `json:"rows,omitempty"`
	Vertical bool       `json:"vertical,omitempty"`
	Ratio    float32    `json:"ratio,omitempty"`
	A        *savedNode `json:"a,omitempty"`
	B        *savedNode `json:"b,omitempty"`
}

func (a *App) snapshot() savedLayout {
	l := savedLayout{Active: a.active}
	var save func(n *Node) *savedNode
	save = func(n *Node) *savedNode {
		if p := n.Pane; p != nil {
			if p.anim != "" {
				return &savedNode{Anim: p.anim}
			}
			s := &savedNode{SID: cmp.Or(p.SID, p.wants), Dir: cmp.Or(p.info.Dir, p.startDir), Opened: p.opened, Agent: p.info.Agent != ""}
			if p.term != nil {
				s.Cols, s.Rows = p.term.Size()
			} else {
				s.Cols, s.Rows = p.info.Cols, p.info.Rows
			}
			return s
		}
		return &savedNode{Vertical: n.Vertical, Ratio: n.Ratio, A: save(n.A), B: save(n.B)}
	}
	for _, t := range a.tabs {
		st := savedTab{Name: t.Name, Host: t.Host, Root: save(t.Root), Zoom: t.Zoom != nil}
		st.Focus = max(slices.Index(t.panes(), t.Focus), 0)
		l.Tabs = append(l.Tabs, st)
	}
	return l
}

// forHost is the layout as a host is told it: its own tabs, and of the
// others only that they are there, as the lex command counts tabs as the
// window does. What runs elsewhere is no business of a machine.
func (l savedLayout) forHost(host string) savedLayout {
	l.Tabs = slices.Clone(l.Tabs)
	for i, t := range l.Tabs {
		if t.Host != host {
			l.Tabs[i] = savedTab{Root: &savedNode{}}
		}
	}
	return l
}

// save sends the layout to the server, which keeps it on disk.
func (a *App) save() {
	a.saveDue = false
	if a.client == nil {
		return
	}
	l := a.snapshot()
	// The hosts' servers keep their part, for the lex command in their
	// panes to find the panes next to one.
	for name, hc := range a.hosts {
		if !hc.usable() {
			continue
		}
		if b, err := json.Marshal(l.forHost(name)); err == nil && string(b) != hc.lastLayout {
			hc.lastLayout = string(b)
			c := hc.client
			go c.SetLayout(b)
		}
	}
	b, err := json.Marshal(l)
	if err != nil || string(b) == a.lastSnapshot {
		return
	}
	a.lastSnapshot = string(b)
	a.lastSave = time.Now()
	c := a.client
	go c.SetLayout(b)
}

// restore opens the tabs of the saved layout, attaching to the sessions
// the server still has and starting new ones in place of those it lost,
// but for panes the lex command opened, which go with their sessions.
func (a *App) restore() bool {
	raw, err := a.client.Layout()
	if err != nil || len(raw) == 0 {
		return false
	}
	var l savedLayout
	if json.Unmarshal(raw, &l) != nil || len(l.Tabs) == 0 {
		return false
	}
	live := map[string]rex.SessionInfo{}
	if infos, err := a.client.List(); err == nil {
		for _, in := range infos {
			if !in.Exited || in.Kept() {
				live[in.ID] = in
			}
		}
	}
	used := map[string]bool{}
	leaf, focused, focus := 0, 0, (*Pane)(nil) // of the tab that loads
	var load func(s *savedNode, t *Tab, parent *Node) *Node
	load = func(s *savedNode, t *Tab, parent *Node) *Node {
		n := &Node{ID: a.id(), Parent: parent}
		if s.A == nil || s.B == nil {
			at := leaf
			leaf++
			if _, ok := live[s.SID]; s.Opened && !s.Agent && t.Host == "" && !ok {
				return nil
			}
			var p *Pane
			if s.Anim != "" {
				p = a.newAnimPane(s.Anim)
			} else if t.Host != "" {
				// The host attaches it once connected, or makes its
				// session anew.
				p = a.remotePane(t.Host, s.Dir, s.SID, s.Cols, s.Rows, s.Opened && !s.Agent)
			} else if in, ok := live[s.SID]; ok && !used[s.SID] {
				used[s.SID] = true
				p = &Pane{ID: a.id(), SID: s.SID, info: in, startDir: s.Dir, opened: s.Opened}
				a.attach(p, in.Cols, in.Rows)
			} else {
				dir := s.Dir
				if st, err := os.Stat(dir); err != nil || !st.IsDir() {
					dir, _ = os.UserHomeDir()
				}
				p = a.localPane(dir, s.SID, s.Cols, s.Rows)
				p.restored = true
			}
			p.Tab, p.Node = t, n
			n.Pane = p
			if at == focused {
				focus = p
			}
			return n
		}
		n.Vertical, n.Ratio = s.Vertical, min(max(s.Ratio, 0.05), 0.95)
		n.A, n.B = load(s.A, t, n), load(s.B, t, n)
		if n.A == nil || n.B == nil {
			// What is left takes the whole room.
			left := n.A
			if left == nil {
				left = n.B
			}
			if left != nil {
				left.Parent = parent
			}
			return left
		}
		return n
	}
	active := l.Active
	for i, st := range l.Tabs {
		if st.Root == nil {
			continue
		}
		t := &Tab{ID: a.id(), Name: st.Name, Host: st.Host}
		leaf, focused, focus = 0, st.Focus, nil
		if t.Root = load(st.Root, t, nil); t.Root == nil {
			if i < l.Active {
				active--
			}
			continue
		}
		ps := t.panes()
		for _, p := range ps {
			t.setFocus(p)
		}
		if focus == nil {
			focus = ps[len(ps)-1]
		}
		t.setFocus(focus)
		if st.Zoom && len(ps) > 1 {
			t.Zoom = t.Focus
		}
		a.tabs = append(a.tabs, t)
	}
	a.active = min(max(active, 0), max(len(a.tabs)-1, 0))
	// Sessions no tab shows, as those the lex command opened meanwhile, or
	// of another window that crashed, get panes rather than running unseen.
	for _, in := range sortedInfos(live) {
		if !used[in.ID] {
			a.adopt("", in)
		}
	}
	if len(a.tabs) == 0 {
		return false
	}
	a.focusReq = a.tab().Focus
	return true
}

func sortedInfos(m map[string]rex.SessionInfo) []rex.SessionInfo {
	out := make([]rex.SessionInfo, 0, len(m))
	for _, in := range m {
		out = append(out, in)
	}
	slices.SortFunc(out, func(a, b rex.SessionInfo) int { return a.Created.Compare(b.Created) })
	return out
}

const lostServer = "Lost the connection to the session server. Open Lex again to start new shells in these panes."

// poll asks the server what runs in each session, every half second,
// until the window closes.
func (a *App) poll(win *mygo.Window, client *rex.Client) {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-client.Closed():
			win.Update(func() {
				if !a.quitting {
					a.err = lostServer
					a.touch()
				}
			})
			return
		case <-tick.C:
		}
		infos, err := client.List()
		if err != nil {
			continue
		}
		byID := make(map[string]rex.SessionInfo, len(infos))
		for _, in := range infos {
			byID[in.ID] = in
		}
		win.Update(func() {
			if a.win == win && a.apply("", byID) {
				a.touch()
			}
		})
	}
}

// apply takes what the server of a host said of its sessions, and tells
// whether it changed what a pane shows.
func (a *App) apply(host string, byID map[string]rex.SessionInfo) (shown bool) {
	shown = a.applyOpened(host, byID)
	var news []*Pane
	for ti, t := range a.tabs {
		for _, p := range t.panes() {
			if p.host != host || p.pending {
				continue
			}
			in, ok := byID[p.SID]
			if !ok {
				continue
			}
			was := p.info
			p.info = in
			if !sameShown(was, in) {
				shown = true
			}
			// A program that ran a while and finished out of sight
			// asks for attention.
			if !was.Idle && was.Program != "" && in.Idle && was.Program != in.Program {
				seen := ti == a.active && t.Focus == p && a.focusedWin()
				if !seen {
					p.attention = true
				}
				if !prefs.NoNotify && !a.focusedWin() && time.Since(was.LastInput) > 8*time.Second && !needsUser(in.Status) {
					a.notify(note{title: programOf(was.Program).Name + " finished", body: "in " + p.place(), pane: p})
				}
			}
			if was.Dir != in.Dir || was.Agent != in.Agent {
				a.changed()
			}
			if a.newsOf(p, in.Status) {
				news = append(news, p)
			}
			if st := in.Status; st != nil && (st.State == rex.StateDone || st.State == rex.StateError) &&
				t.Focus == p && a.inView(p) {
				// The user looks at it: the header drops the word for it.
				p.info.Status, shown = nil, true
				if c := a.clientOf(p); c != nil {
					go c.Seen(p.SID)
				}
			}
		}
	}
	a.tell(host, news)
	if a.saveDue && time.Since(a.lastSave) > time.Second {
		a.save()
	}
	return shown
}

// sameShown tells whether a pane shows the same for both. When a session
// last printed or was typed into, and how much it printed, shows nowhere:
// they would redraw the window at every poll while a program prints.
func sameShown(was, in rex.SessionInfo) bool {
	was.LastOutput, was.LastInput, was.Output = in.LastOutput, in.LastInput, in.Output
	return reflect.DeepEqual(was, in)
}

// focusedWin tells whether the window has the keyboard focus.
func (a *App) focusedWin() bool { return a.win == nil || a.win.IsFocused() }

// bounds returns where the pane's card shows in the window, or nothing
// while it does not.
func (p *Pane) bounds() ui.Rect {
	if !p.card.Valid() {
		return ui.Rect{}
	}
	return p.card.Bounds()
}
