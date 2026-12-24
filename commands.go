package main

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lex/internal/rex"
)

// command is an action of the menus and the command palette.
type command struct {
	Title string
	// Accel is the menu item's shortcut, and Keys how the palette shows it.
	Accel, Keys string
	// Other is the shortcut elsewhere than on macOS, which gives Accel and
	// Keys there: Control and a letter are the terminal's, so Shift comes
	// with it, as when copying and pasting; Alt and Control-Alt make
	// characters (AltGr), and Alt and a letter open the menus on Windows.
	Other shortcut
	Run   func(a *App)
	// Hidden keeps it out of the palette.
	Hidden bool
}

var (
	cmdNewTab      = command{Title: "New Tab", Accel: "CmdOrCtrl+T", Keys: "⌘T", Other: ctrlShift(ui.KeyT), Run: func(a *App) { a.newTabHere() }}
	cmdSplitRight  = command{Title: "Split Right", Accel: "CmdOrCtrl+D", Keys: "⌘D", Other: ctrlShift(ui.KeyD), Run: func(a *App) { a.split(false) }}
	cmdSplitDown   = command{Title: "Split Down", Accel: "CmdOrCtrl+Shift+D", Keys: "⇧⌘D", Other: ctrlShift(ui.KeyE), Run: func(a *App) { a.split(true) }}
	cmdClosePane   = command{Title: "Close Pane", Accel: "CmdOrCtrl+W", Keys: "⌘W", Other: ctrlShift(ui.KeyW), Run: func(a *App) { a.closeFocused() }}
	cmdCloseTab    = command{Title: "Close Tab", Accel: "CmdOrCtrl+Shift+W", Keys: "⇧⌘W", Run: func(a *App) { a.closeActiveTab() }}
	cmdZoom        = command{Title: "Zoom Pane", Accel: "CmdOrCtrl+Shift+Enter", Keys: "⇧⌘↩", Other: ctrlShift(ui.KeyEnter), Run: func(a *App) { a.toggleZoom() }}
	cmdEqualize    = command{Title: "Equalize Panes", Accel: "CmdOrCtrl+Ctrl+=", Keys: "⌃⌘=", Run: func(a *App) { a.equalize() }}
	cmdNextTab     = command{Title: "Next Tab", Accel: "CmdOrCtrl+Shift+]", Keys: "⇧⌘]", Other: shortcut{ui.Ctrl, ui.KeyPageDown}, Run: func(a *App) { a.cycleTab(1) }}
	cmdPrevTab     = command{Title: "Previous Tab", Accel: "CmdOrCtrl+Shift+[", Keys: "⇧⌘[", Other: shortcut{ui.Ctrl, ui.KeyPageUp}, Run: func(a *App) { a.cycleTab(-1) }}
	cmdNextWaiting = command{Title: "Next Waiting Pane", Accel: "CmdOrCtrl+Shift+J", Keys: "⇧⌘J", Other: ctrlShift(ui.KeyJ), Run: func(a *App) { a.nextWaiting() }}
	cmdRenameTab   = command{Title: "Rename Tab…", Accel: "CmdOrCtrl+Shift+R", Keys: "⇧⌘R", Other: ctrlShift(ui.KeyR), Run: func(a *App) { a.startRename() }}
	cmdPalette     = command{Title: "Command Palette…", Accel: "CmdOrCtrl+Shift+P", Keys: "⇧⌘P", Other: ctrlShift(ui.KeyP), Run: func(a *App) { a.openPalette() }, Hidden: true}
	cmdPalette2    = command{Title: "Go to Pane…", Accel: "CmdOrCtrl+P", Keys: "⌘P", Run: func(a *App) { a.openPalette() }, Hidden: true}
	cmdFocusLeft   = command{Title: "Focus Pane Left", Accel: "CmdOrCtrl+Alt+Left", Keys: "⌥⌘←", Other: shortcut{ui.Alt, ui.KeyLeft}, Run: func(a *App) { a.moveFocus(-1, 0) }}
	cmdFocusRight  = command{Title: "Focus Pane Right", Accel: "CmdOrCtrl+Alt+Right", Keys: "⌥⌘→", Other: shortcut{ui.Alt, ui.KeyRight}, Run: func(a *App) { a.moveFocus(1, 0) }}
	cmdFocusUp     = command{Title: "Focus Pane Above", Accel: "CmdOrCtrl+Alt+Up", Keys: "⌥⌘↑", Other: shortcut{ui.Alt, ui.KeyUp}, Run: func(a *App) { a.moveFocus(0, -1) }}
	cmdFocusDown   = command{Title: "Focus Pane Below", Accel: "CmdOrCtrl+Alt+Down", Keys: "⌥⌘↓", Other: shortcut{ui.Alt, ui.KeyDown}, Run: func(a *App) { a.moveFocus(0, 1) }}
	cmdGrowLeft    = command{Title: "Move Divider Left", Accel: "CmdOrCtrl+Ctrl+Left", Keys: "⌃⌘←", Other: shortcut{ui.Alt | ui.Shift, ui.KeyLeft}, Run: func(a *App) { a.resizeFocused(-1, 0) }}
	cmdGrowRight   = command{Title: "Move Divider Right", Accel: "CmdOrCtrl+Ctrl+Right", Keys: "⌃⌘→", Other: shortcut{ui.Alt | ui.Shift, ui.KeyRight}, Run: func(a *App) { a.resizeFocused(1, 0) }}
	cmdGrowUp      = command{Title: "Move Divider Up", Accel: "CmdOrCtrl+Ctrl+Up", Keys: "⌃⌘↑", Other: shortcut{ui.Alt | ui.Shift, ui.KeyUp}, Run: func(a *App) { a.resizeFocused(0, -1) }}
	cmdGrowDown    = command{Title: "Move Divider Down", Accel: "CmdOrCtrl+Ctrl+Down", Keys: "⌃⌘↓", Other: shortcut{ui.Alt | ui.Shift, ui.KeyDown}, Run: func(a *App) { a.resizeFocused(0, 1) }}
	cmdFind        = command{Title: "Find in Pane…", Accel: "CmdOrCtrl+F", Keys: "⌘F", Other: ctrlShift(ui.KeyF), Run: func(a *App) { a.find() }}
	cmdFindNext    = command{Title: "Find Older Match", Accel: "CmdOrCtrl+G", Keys: "⌘G", Other: ctrlShift(ui.KeyG), Run: func(a *App) { a.findNext(false) }, Hidden: true}
	cmdFindPrev    = command{Title: "Find Newer Match", Accel: "CmdOrCtrl+Shift+G", Keys: "⇧⌘G", Run: func(a *App) { a.findNext(true) }, Hidden: true}
	cmdClear       = command{Title: "Clear Screen and Scrollback", Accel: "CmdOrCtrl+K", Keys: "⌘K", Other: ctrlShift(ui.KeyK), Run: func(a *App) { a.clearFocused() }, Hidden: true}
	cmdClearScroll = command{Title: "Clear Scrollback", Run: func(a *App) { a.clearFocused() }}
	cmdRestart     = command{Title: "Restart Shell in Pane", Run: func(a *App) { a.restartFocused() }}
	cmdBigger      = command{Title: "Bigger Text", Accel: "CmdOrCtrl+=", Keys: "⌘+", Other: shortcut{ui.Ctrl, ui.KeyEqual}, Run: func(a *App) { a.setFontSize(termFont.Size + 1) }}
	cmdSmaller     = command{Title: "Smaller Text", Accel: "CmdOrCtrl+-", Keys: "⌘−", Other: shortcut{ui.Ctrl, ui.KeyMinus}, Run: func(a *App) { a.setFontSize(termFont.Size - 1) }}
	cmdActualSize  = command{Title: "Actual Size", Accel: "CmdOrCtrl+0", Keys: "⌘0", Other: shortcut{ui.Ctrl, ui.Key0}, Run: func(a *App) { a.setFontSize(defaultFontSize) }}
	cmdTints       = command{Title: "Toggle Pane Tints", Run: func(a *App) { a.changeLook(func(s *settings) { s.NoPaneTints = !s.NoPaneTints }) }}
	cmdFollow      = command{Title: "Theme: Match System Appearance", Run: func(a *App) { a.toggleFollowSystem(mygo.Theme.IsDark()) }}
	cmdSettings    = command{Title: "Settings…", Accel: "CmdOrCtrl+,", Keys: "⌘,", Other: ctrlShift(ui.KeyComma), Run: func(a *App) { a.init(); a.settingsOpen.Set(true) }}
	cmdEndAll      = command{Title: "Quit and End All Sessions", Accel: "CmdOrCtrl+Alt+Q", Keys: "⌥⌘Q", Run: func(a *App) { a.quitAndEnd() }}
)

// paletteCommands are those the command palette lists, before the tabs:
// the themes last.
var paletteCommands = append([]*command{
	&cmdNewTab, &cmdNewTabOnHost, &cmdSplitRight, &cmdSplitDown, &cmdZoom, &cmdEqualize, &cmdClosePane, &cmdCloseTab,
	&cmdNextTab, &cmdPrevTab, &cmdNextWaiting, &cmdRenameTab,
	&cmdFocusLeft, &cmdFocusRight, &cmdFocusUp, &cmdFocusDown,
	&cmdGrowLeft, &cmdGrowRight, &cmdGrowUp, &cmdGrowDown,
	&cmdFind, &cmdSettings, &cmdBigger, &cmdSmaller, &cmdActualSize, &cmdTints,
	&cmdClearScroll, &cmdRestart, &cmdEndAll,
}, append(animationCommands, themeCommands...)...)

// themeCommands choose each theme, as its card in the settings does,
// and the palette lists them after the others.
var themeCommands = func() []*command {
	var cmds []*command
	for _, t := range themes {
		cmds = append(cmds, &command{Title: "Theme: " + t.name, Run: func(a *App) { a.pickTheme(t) }})
	}
	return append(cmds, &cmdFollow)
}()

// commands are all of them.
var commands = append(slices.Clone(paletteCommands), &cmdPalette, &cmdPalette2, &cmdClear, &cmdFindNext, &cmdFindPrev)

func init() {
	if runtime.GOOS == "darwin" {
		return
	}
	for _, cmd := range commands {
		cmd.Accel, cmd.Keys = "", ""
		if cmd.Other != (shortcut{}) {
			cmd.Accel = cmd.Other.String()
			cmd.Keys = cmd.Accel
		}
	}
}

// shortcut is a key with modifiers, elsewhere than on macOS.
type shortcut struct {
	Mods ui.Modifiers
	Key  ui.Key
}

func ctrlShift(k ui.Key) shortcut { return shortcut{ui.Ctrl | ui.Shift, k} }

// showTabKey is the shortcut of the nth tab, from 1 to 9.
func showTabKey(n int) shortcut { return ctrlShift(ui.Key0 + ui.Key(n)) }

// String writes the shortcut as menus take it, and as Windows shows it:
// "Ctrl+Shift+T".
func (s shortcut) String() string {
	var parts []string
	for _, m := range []struct {
		mod  ui.Modifiers
		name string
	}{{ui.Ctrl, "Ctrl"}, {ui.Alt, "Alt"}, {ui.Shift, "Shift"}} {
		if s.Mods&m.mod != 0 {
			parts = append(parts, m.name)
		}
	}
	var key string
	switch k := s.Key; {
	case k >= ui.KeyA && k <= ui.KeyZ:
		key = string(rune('A' + k - ui.KeyA))
	case k >= ui.Key0 && k <= ui.Key9:
		key = string(rune('0' + k - ui.Key0))
	default:
		key = map[ui.Key]string{
			ui.KeyEnter: "Enter", ui.KeyPageUp: "PageUp", ui.KeyPageDown: "PageDown",
			ui.KeyLeft: "Left", ui.KeyRight: "Right", ui.KeyUp: "Up", ui.KeyDown: "Down",
			ui.KeyEqual: "=", ui.KeyMinus: "-", ui.KeyComma: ",",
		}[k]
	}
	return strings.Join(append(parts, key), "+")
}

// menuBar tells whether Lex sets its menus. On Linux the menu bar would
// sit above the title bar, so Lex has none there: the command palette and
// the shortcuts (shortcuts) run the commands.
var menuBar = runtime.GOOS != "linux"

// menu builds the menu bar, whose items run commands in the window.
func (a *App) menu() *mygo.Menu {
	item := func(cmd *command) *mygo.MenuItem {
		return &mygo.MenuItem{Label: cmd.Title, Accelerator: cmd.Accel, Click: func(*mygo.MenuItem, *mygo.Window) {
			a.run(cmd)
		}}
	}
	tabItems := []*mygo.MenuItem{item(&cmdNextTab), item(&cmdPrevTab), item(&cmdNextWaiting), mygo.Separator()}
	for i := 1; i <= 9; i++ {
		i := i
		accel := fmt.Sprintf("CmdOrCtrl+%d", i)
		if runtime.GOOS != "darwin" {
			accel = showTabKey(i).String()
		}
		tabItems = append(tabItems, &mygo.MenuItem{
			Label: fmt.Sprintf("Show Tab %d", i), Accelerator: accel,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.do(func() { a.showTab(i) })
			},
		})
	}
	themeItems := []*mygo.MenuItem{{Label: "Match System Appearance", Type: mygo.MenuItemCheckbox, Checked: prefs.FollowSystem,
		Click: func(*mygo.MenuItem, *mygo.Window) {
			a.do(func() { a.toggleFollowSystem(mygo.Theme.IsDark()) })
		}}, mygo.Separator()}
	for _, t := range themes {
		themeItems = append(themeItems, &mygo.MenuItem{Label: t.name, Type: mygo.MenuItemRadio, Checked: prefs.themeFor(t.dark) == t,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.do(func() { a.pickTheme(t) })
			}})
	}
	var animationItems []*mygo.MenuItem
	for _, cmd := range animationCommands {
		it := item(cmd)
		it.Label = cmd.Title[len("Animation: "):]
		animationItems = append(animationItems, it)
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: "Shell", Submenu: []*mygo.MenuItem{
			item(&cmdNewTab),
			item(&cmdNewTabOnHost),
			mygo.Separator(),
			item(&cmdSplitRight),
			item(&cmdSplitDown),
			{Label: "Split with Animation", Submenu: animationItems},
			mygo.Separator(),
			item(&cmdClosePane),
			item(&cmdCloseTab),
			mygo.Separator(),
			item(&cmdRestart),
			item(&cmdEndAll),
		}},
		{Label: "Edit", Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleUndo},
			{Role: mygo.RoleRedo},
			mygo.Separator(),
			{Role: mygo.RoleCut},
			{Role: mygo.RoleCopy},
			{Role: mygo.RolePaste},
			{Role: mygo.RoleSelectAll},
			mygo.Separator(),
			item(&cmdFind),
			item(&cmdFindNext),
			item(&cmdFindPrev),
			mygo.Separator(),
			item(&cmdClear),
		}},
		{Label: "View", Submenu: []*mygo.MenuItem{
			item(&cmdSettings),
			mygo.Separator(),
			item(&cmdPalette),
			item(&cmdPalette2),
			mygo.Separator(),
			item(&cmdZoom),
			item(&cmdEqualize),
			mygo.Separator(),
			{Label: "Focus", Submenu: []*mygo.MenuItem{item(&cmdFocusLeft), item(&cmdFocusRight), item(&cmdFocusUp), item(&cmdFocusDown)}},
			{Label: "Resize", Submenu: []*mygo.MenuItem{item(&cmdGrowLeft), item(&cmdGrowRight), item(&cmdGrowUp), item(&cmdGrowDown)}},
			mygo.Separator(),
			item(&cmdBigger),
			item(&cmdSmaller),
			item(&cmdActualSize),
			{Label: "Theme", Submenu: themeItems},
			mygo.Separator(),
			{Role: mygo.RoleToggleFullScreen},
			{Role: mygo.RoleToggleDevTools, Label: "Inspector", Hidden: !mygo.IsDev()},
		}},
		{Label: "Tabs", Submenu: append(tabItems, mygo.Separator(), item(&cmdRenameTab))},
		{Role: mygo.RoleWindowMenu},
	})
}

// do changes the state on the main thread, from a menu, and draws.
func (a *App) do(fn func()) {
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		fn()
		a.touch()
	})
}

// run runs a command of the menus, on the main thread. New Tab opens the
// window again when it was closed.
func (a *App) run(cmd *command) {
	if a.win == nil {
		if cmd == &cmdNewTab {
			mygo.RunOnMain(a.open)
		}
		return
	}
	a.do(func() {
		if a.win != nil {
			cmd.Run(a)
		}
	})
}

func (a *App) closeFocused() {
	if t := a.tab(); t != nil && t.Focus != nil {
		a.closePane(t.Focus)
	}
}

func (a *App) closeActiveTab() {
	if t := a.tab(); t != nil {
		a.closeTab(t)
	}
}

// showTab shows the nth tab, from 1; 9 is the last.
func (a *App) showTab(n int) {
	if n == 9 {
		a.selectTab(len(a.tabs) - 1)
	} else {
		a.selectTab(n - 1)
	}
}

func (a *App) cycleTab(d int) {
	if n := len(a.tabs); n > 1 {
		a.selectTab(((a.active+d)%n + n) % n)
	}
}

func (a *App) startRename() {
	if t := a.tab(); t != nil {
		a.renaming = t
		a.focusReq = nil // the field takes the focus
		a.touch()
	}
}

func (a *App) clearFocused() {
	if t := a.tab(); t != nil && t.Focus != nil && t.Focus.term != nil {
		// Clear the scrollback and the screen, and have the shell draw
		// its prompt again, as Command-K does in Terminal.
		t.Focus.term.Feed([]byte("\x1b[H\x1b[2J\x1b[3J"))
		if t.Focus.info.Idle {
			t.Focus.term.Send([]byte{0x0c})
		}
	}
}

// restartFocused ends the focused pane's session and starts a shell in
// its place, in the same directory.
func (a *App) restartFocused() {
	t := a.tab()
	if t == nil || t.Focus == nil {
		return
	}
	old := t.Focus
	cols, rows := 80, 24
	if old.term != nil {
		cols, rows = old.term.Size()
	}
	p := a.newPane(t.Host, a.currentDir(), cols, rows)
	p.Tab, p.Node = t, old.Node
	old.Node.Pane = p
	old.closed = true
	if old.term != nil {
		old.term.Close()
	}
	a.killSession(old)
	if t.Zoom == old {
		t.Zoom = p
	}
	t.recent = slices.DeleteFunc(t.recent, func(q *Pane) bool { return q == old })
	t.Focus = nil
	t.setFocus(p)
	a.focusReq = p
	a.changed()
}

func (a *App) quitAndEnd() {
	a.quitting = true
	for _, t := range a.tabs {
		for _, p := range t.panes() {
			p.closed = true
		}
	}
	// The servers of the hosts end too, those that answer within a
	// few seconds.
	c := a.client
	type host struct {
		name string
		c    *rex.Client
		sids []string
	}
	var hosts []host
	for _, hc := range a.hosts {
		if hc.usable() {
			h := host{hc.name, hc.client, hc.sessions(a)}
			rememberEnded(h.name, h.sids)
			hosts = append(hosts, h)
		}
	}
	go func() {
		done := make(chan struct{}, len(hosts))
		for _, h := range hosts {
			go func() {
				// Those of a host that does not answer end as Lex
				// connects to it the next time.
				if h.c.Shutdown() == nil {
					forgetEnded(h.name, h.sids)
				}
				done <- struct{}{}
			}()
		}
		timeout := time.After(3 * time.Second)
	wait:
		for range hosts {
			select {
			case <-done:
			case <-timeout:
				break wait
			}
		}
		c.Shutdown()
		mygo.App.Quit()
	}()
}

func (a *App) openPalette() {
	a.init()
	a.paletteQuery.Set("")
	a.paletteSel.Set(0)
	a.paletteHosts = false
	a.paletteOpen.Set(true)
	a.focusReq = nil // the palette takes the focus
}

// shortcuts handles the keys the menus do not: Control-Tab between tabs,
// and elsewhere than on macOS those of the commands: on Windows, windows of
// native UI run no menu shortcuts, and on Linux there is no menu bar. The
// terminals take the keys before the window does: they give these to the
// window first (shortcutKey).
func (a *App) shortcuts() {
	for _, k := range a.shortcutKeys() {
		ui.Shortcut(k.Mods, k.Key, func() { a.shortcutKey(k.Mods, k.Key) })
	}
}

// shortcutKeys are the keys of the window's own shortcuts.
func (a *App) shortcutKeys() []shortcut {
	keys := []shortcut{{ui.Ctrl, ui.KeyTab}, {ui.Ctrl | ui.Shift, ui.KeyTab}}
	if runtime.GOOS == "darwin" {
		return keys
	}
	for _, cmd := range commands {
		if cmd.Other != (shortcut{}) {
			keys = append(keys, cmd.Other)
		}
	}
	for i := 1; i <= 9; i++ {
		keys = append(keys, showTabKey(i))
	}
	return keys
}

// takeShortcut is shortcutKey, for the terminals, which the commands
// make.
var takeShortcut func(a *App, mods ui.Modifiers, key ui.Key) bool

func init() { takeShortcut = (*App).shortcutKey }

// shortcutKey runs the shortcut of a key, if it has one, and tells
// whether it did.
func (a *App) shortcutKey(mods ui.Modifiers, key ui.Key) bool {
	k := shortcut{mods, key}
	run := func(fn func()) bool {
		fn()
		a.touch()
		return true
	}
	switch k {
	case shortcut{ui.Ctrl, ui.KeyTab}:
		return run(func() { a.cycleTab(1) })
	case shortcut{ui.Ctrl | ui.Shift, ui.KeyTab}:
		return run(func() { a.cycleTab(-1) })
	}
	if runtime.GOOS == "darwin" {
		return false
	}
	for _, cmd := range commands {
		if cmd.Other != (shortcut{}) && cmd.Other == k {
			return run(func() { cmd.Run(a) })
		}
	}
	for i := 1; i <= 9; i++ {
		if showTabKey(i) == k {
			return run(func() { a.showTab(i) })
		}
	}
	return false
}

// paletteItem is a row of the command palette: a command, or a pane to
// go to.
type paletteItem struct {
	title, detail, keys string
	glyph               string
	run                 func()
}

func (a *App) paletteItems() []paletteItem {
	if a.paletteHosts {
		return a.hostItems(a.paletteQuery.Get())
	}
	var items []paletteItem
	q := strings.ToLower(strings.TrimSpace(a.paletteQuery.Get()))
	match := func(s string) bool { return q == "" || fuzzy(strings.ToLower(s), q) }
	for ti, t := range a.tabs {
		for _, p := range t.panes() {
			name, detail := p.label()
			if !match(fmt.Sprintf("%s %s tab %d", name, detail, ti+1)) {
				continue
			}
			ti, t, p := ti, t, p
			items = append(items, paletteItem{
				title: name, detail: detail, glyph: paneProgram(p).Glyph,
				keys: fmt.Sprintf("Tab %d", ti+1),
				run: func() {
					a.selectTab(ti)
					t.setFocus(p)
					a.focusReq = p
				},
			})
		}
	}
	for _, cmd := range paletteCommands {
		if cmd.Hidden || !match(cmd.Title) {
			continue
		}
		cmd := cmd
		items = append(items, paletteItem{title: cmd.Title, keys: cmd.Keys, glyph: "quickopen", run: func() { cmd.Run(a) }})
	}
	return append(items, a.hostCommands(match)...)
}

// fuzzy reports whether the letters of q appear in s, in order.
func fuzzy(s, q string) bool {
	if strings.Contains(s, q) {
		return true
	}
	i := 0
	for _, r := range s {
		if i < len(q) && byte(r) == q[i] {
			i++
		}
	}
	return i == len(q)
}

// palette draws the command palette, over the window.
func (a *App) palette() {
	a.init()
	items := ui.NewMemoFunc(func() []paletteItem { a.watch(); return a.paletteItems() }, nil)
	sel := func() int { return min(max(a.paletteSel.Get(), 0), max(len(items.Get())-1, 0)) }
	choose := func(i int) {
		its := items.Peek()
		if i < 0 || i >= len(its) {
			return
		}
		a.paletteOpen.Set(false)
		a.paletteHosts = false // the watch below clears it only later
		its[i].run()
		if a.paletteHosts {
			a.paletteOpen.Set(true) // New Tab on Host… turned it to the hosts
		}
		a.touch()
	}
	// The pane focused gets the keyboard back as the palette closes, but
	// for one a command gave it, or its find bar, which asks for it.
	ui.Watch(a.paletteOpen.Get, func(open, was bool) {
		if was && !open {
			a.paletteHosts = false
			if t := a.tab(); t != nil && a.focusReq == nil && !(t.Focus != nil && t.Focus.find.asked) {
				a.focusReq = t.Focus
				a.touch()
			}
		}
	})
	ui.DialogBase(a.paletteOpen, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Justify(s.Start), s.Padding(78, 0, 0, 0), s.Background(func() s.Color { return a.k().backdrop }))
		panel.Style(s.Width(560), s.MaxHeight(440), s.Radius(8), s.BorderWidth(1), s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
			k := a.k()
			return s.Of(s.Background(k.panel), s.BorderColor(k.panelBorder), s.Shadow(s.BoxShadow{Y: 24, Blur: 60, Spread: -8, Color: k.shadow}))
		}))
		// rows are the rows' elements, to scroll the one the keys or the
		// query choose into view, and only that one, so that the wheel
		// scrolls the list.
		rows := map[int]ui.Element{}
		reveal := func() {
			ui.Flush()
			if r, ok := rows[sel()]; ok {
				r.ScrollIntoView(ui.ScrollIntoViewOptions{})
			}
		}
		ui.Row().Style(s.Padding(12, 16), s.Gap(10), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(func() s.Color { return a.k().panelBorder })).Children(func() {
			ui.Icon(icon("edit-find")).Style(s.Width(16), s.Height(16), s.TextColor(func() s.Color { return a.k().textFaint }))
			in := ui.TextInputBase(a.paletteQuery).Placeholder(func() string {
				if a.watch(); a.paletteHosts {
					return "A host to open a tab on, as ssh takes it: name, user@host…"
				}
				return "Type a command, or the name of a pane…"
			}).
				OnChange(func() {
					a.paletteSel.Set(0)
					reveal()
				}).
				OnSubmit(func() { choose(sel()) })
			in.Style(s.Grow(1), s.FontSize(15))
			in.OnShortcut(0, ui.KeyDown, func() {
				a.paletteSel.Set(min(sel()+1, len(items.Peek())-1))
				reveal()
			})
			in.OnShortcut(0, ui.KeyUp, func() {
				a.paletteSel.Set(max(sel()-1, 0))
				reveal()
			})
			in.AutoFocus()
		})
		ui.ScrollView().Style(s.Padding(6), s.Height(func() s.Length {
			return s.Px(float32(min(max(len(items.Get()), 1)*34+12, 384)))
		})).Children(func() {
			ui.Show(func() bool { return len(items.Get()) == 0 }, func() {
				ui.Text("No matches").Style(s.FontSize(13), s.Padding(14), s.TextColor(func() s.Color { return a.k().textFaint }))
			})
			ui.For(func() []int {
				n := make([]int, len(items.Get()))
				for i := range n {
					n[i] = i
				}
				return n
			}, func(i int) int { return i }, func(i int) {
				it := func() paletteItem {
					if its := items.Get(); i < len(its) {
						return its[i]
					}
					return paletteItem{}
				}
				selected := func() bool { return sel() == i }
				row := ui.Row().Style(s.Height(34), s.Padding(0, 10), s.Gap(10), s.Radius(5), s.Align(s.Center),
					s.Cursor(s.CursorPointer), s.Dynamic(func() s.Attr {
						k := a.k()
						if selected() {
							return s.Of(s.Background(k.selFill), s.BorderWidth(1), s.BorderColor(k.selEdge))
						}
						return s.Of(s.BorderWidth(1), s.BorderColor(s.Transparent), s.Hover(s.Background(k.hover)))
					}))
				rows[i] = row
				ui.OnCleanup(func() { delete(rows, i) })
				row.OnClick(func() { choose(i) })
				row.Children(func() {
					ui.Icon(func() *ui.SVG { return icon(it().glyph) }).Style(s.Width(16), s.Height(16), s.TextColor(func() s.Color {
						k := a.k()
						if selected() {
							return k.accent
						}
						return k.textMuted
					}))
					ui.Text(func() string { return it().title }).Style(s.FontSize(13.5), s.FontWeight(500), s.SingleLine(true),
						s.Shrink(0.3), s.MinWidth(0), s.TextColor(func() s.Color { return a.k().text }))
					ui.Show(func() bool { return it().detail != "" }, func() {
						ui.Text(func() string { return it().detail }).Style(s.FontSize(13), s.SingleLine(true), s.Shrink(1), s.MinWidth(0),
							s.TextColor(func() s.Color { return a.k().textFaint }))
					})
					ui.Spacer()
					ui.Show(func() bool { return it().keys != "" }, func() {
						ui.Text(func() string { return it().keys }).Style(s.FontSize(12), s.Padding(2, 7), s.Radius(4), s.NoShrink(true),
							s.BorderWidth(1), s.Dynamic(func() s.Attr {
								k := a.k()
								return s.Of(s.TextColor(k.textFaint), s.BorderColor(k.sep))
							}))
					})
				})
			})
		})
	})
}
