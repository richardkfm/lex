// Lex is a terminal of tabs and split panes, after Superlogical's Rex and
// forked from EGOIST's GoRex, in MyGo's native UI. Its shells run in a
// session server of their own, so that they outlive the app: quit it, open
// it again, and every tab and pane is back as it was, its programs still
// running.
//
//	go tool mygo dev    the app, rebuilt as the code changes
//	go run . -server    the session server alone, in the foreground
//	go run . list       the panes; send, send-key and capture address them (internal/cli)
package main

import (
	"encoding/json"
	"log"
	"os"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"lex/internal/cli"
	"lex/internal/remote"
	"lex/internal/rex"
)

func main() {
	// ssh runs Lex to ask for a password (internal/remote).
	remote.AskpassMain()
	// -server runs the session server; other arguments are AppKit's, as
	// -NSWindowResizeTime, which it reads itself.
	if v := mygo.App.Version(); v != "" {
		rex.AppVersion = v
	}
	if len(os.Args) > 1 && os.Args[1] == "-server" {
		log.SetPrefix("[server] ")
		setServerLibrary()
		if err := rex.Serve(); err != nil {
			log.Fatal(err)
		}
		return
	}
	// list, send, send-key and capture address panes (internal/cli); help
	// prints their usage, as lex in a pane does for anything else.
	if cli.Handles(os.Args[1:]) {
		cliConsole()
		os.Exit(cli.Main(os.Args[1:]))
	}
	// The state of the sessions lives in the app's data directory, which
	// the server it starts takes from LEX_DIR: "Lex", or "Lex Dev" under
	// mygo dev, which keeps the installed app's sessions apart.
	if os.Getenv("LEX_DIR") == "" {
		if dir, _ := mygo.App.Path(mygo.PathUserData); dir != "" {
			os.Setenv("LEX_DIR", dir)
		}
	}
	setProgramName()
	registerAppImage()
	registerFonts()
	loadSettings()
	refreshAgentGuides()
	a := &App{}
	if menuBar {
		mygo.App.SetMenu(a.menu())
	} else {
		mygo.App.SetMenu(nil) // and not MyGo's default menu either
	}
	mygo.App.WhenReady(a.open)
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows && a.win == nil {
			a.open()
		}
	})
	mygo.App.OnWindowAllClosed(func() {
		if runtime.GOOS != "darwin" {
			mygo.App.Quit()
		}
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.saveNow()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// open opens the window, with the tabs the server kept.
func (a *App) open() {
	client, err := rex.Connect()
	if err != nil {
		log.Print(err)
		mygo.Dialog.Error("Lex could not start its session server", err.Error())
		mygo.App.Quit()
		return
	}
	a.client = client
	a.hello, err = client.Hello()
	if err == nil && mygo.IsDev() && staleServer(a.hello) {
		// A server a build before this one started runs that build's
		// code: start one of this build's, ending its sessions.
		if client, err = client.Restart(a.hello.PID); err == nil {
			a.client = client
			a.hello, err = client.Hello()
		} else {
			log.Print(err)
			mygo.Dialog.Error("Lex could not restart its session server", err.Error())
			mygo.App.Quit()
			return
		}
	}
	if err == nil && a.hello.Version != rex.ProtocolVersion {
		a.err = "The session server is of another version of Lex: quit and end all sessions to restart it."
	}
	a.reset()
	opts := mygo.WindowOptions{
		Title:                "Lex",
		Width:                1000,
		Height:               620,
		MinWidth:             560,
		MinHeight:            340,
		StateKey:             "main",
		TitleBarStyle:        mygo.TitleBarHidden,
		TrafficLightPosition: &mygo.Point{X: 16, Y: 15},
		BackgroundColor:      "light-dark(" + prefs.themeFor(false).bg + ", " + prefs.themeFor(true).bg + ")",
		Content:              ui.View(a.view),
	}
	if ownControls {
		// The title bar draws the window's controls (windowControls).
		opts.TitleBarStyle, opts.Frameless = mygo.TitleBarDefault, true
	}
	win := mygo.NewWindow(opts)
	a.win = win
	win.OnFocus(func() { a.update(a.autoLogin) })
	if !a.restore() {
		home, _ := os.UserHomeDir()
		a.newTab("", home)
	}
	a.openMachines()
	a.changed()
	go a.poll(win, client)
	a.debugHook()
	win.OnClosed(func() {
		a.saveNow()
		a.quitting = true
		for _, t := range a.tabs {
			for _, p := range t.panes() {
				p.closed = true
				if p.term != nil {
					p.term.Close() // detaches: the session goes on
				}
			}
		}
		a.closeHosts()
		a.client.Close()
		a.win = nil
	})
}

// saveNow sends the layout to the server and waits for it to be kept.
func (a *App) saveNow() {
	if a.client == nil || len(a.tabs) == 0 && !a.quitting {
		return
	}
	b, err := json.Marshal(a.snapshot())
	if err != nil {
		return
	}
	c, done := a.client, make(chan struct{})
	go func() {
		c.SetLayout(b)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
	}
}

// reset forgets the state of a window that closed, keeping the server's
// connection, for the next window.
func (a *App) reset() {
	a.tabs, a.active, a.focusReq = nil, 0, nil
	a.hosts = nil
	a.renaming = nil
	// The next window's view makes the signals anew, and takes the posts.
	a.postMu.Lock()
	a.ctx = nil
	a.postMu.Unlock()
	a.rev, a.dragging = nil, nil
	// Its save, if one was coming, went with it.
	a.saveDue, a.saveLater, a.quitting, a.lastSnapshot = false, false, false, ""
}

// setServerLibrary gives the session server the libghostty-vt the
// terminals load, which it loads itself, for its sessions' emulators: the
// one among the app's resources, or in the natives cache under go run.
func setServerLibrary() {
	if path, err := terminal.LibraryPath(); err == nil {
		rex.LibraryPath = path
	}
}

// staleServer reports whether the server runs another build of the app
// than this one, as after mygo dev rebuilt it.
func staleServer(h rex.Hello) bool {
	exe, at := rex.Executable()
	return h.Exe != exe || !h.ExeTime.Equal(at)
}
