package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Lex keeps its state in plain Go values, the tabs, their panes and the
// settings, which its handlers, its terminals' callbacks and the server's
// answers change. MyGo's views run once and follow signals: rev is the
// signal of that state, which every change bumps (touch), and which the
// bindings showing the state read (watch), so that they run again after a
// change. Structure that changes, as the tabs and the panes, is made by
// ui.For keyed by their ids, so that what stays keeps its elements, and a
// terminal its view.

// revSignal returns the signal of the state, made as first asked for.
func (a *App) revSignal() *ui.Signal[int] {
	a.init()
	return a.rev
}

// init makes the signals of the state, as first asked for: the state's
// own and those of the palette, the popovers and the inputs, which MyGo's
// widgets take.
func (a *App) init() {
	if a.rev != nil {
		return
	}
	a.rev = ui.NewSignal(0)
	a.dragging = ui.NewSignal(false)
	a.paletteOpen, a.hostOpen, a.settingsOpen = ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false)
	a.paletteQuery, a.fontQuery = ui.NewSignal(""), ui.NewSignal("")
	a.paletteSel = ui.NewSignal(0)
}

// watch reads the state, in a binding: the binding runs again after the
// next change.
func (a *App) watch() { a.revSignal().Get() }

// touch tells the bindings that the state changed. It is called by what
// changes it, in a handler or between frames, never as a view is made.
func (a *App) touch() { a.revSignal().Update(func(n int) int { return n + 1 }) }

// act returns a handler running fn, then showing what it changed.
func (a *App) act(fn func()) func() {
	return func() {
		fn()
		a.touch()
	}
}

// k returns the colors of the window's theme, in a binding, which then
// follows the state and the theme. It notes whether a background image
// shows, which the panes' faces follow (overImage).
func (a *App) k() *colors {
	a.watch()
	a.background()
	return colorsFor(a.dark())
}

// dark tells whether the window shows a dark theme, in a binding, which
// then follows it.
func (a *App) dark() bool {
	if a.ctx == nil {
		return true
	}
	return a.ctx.Theme().Dark
}

// update runs fn on the main thread, as a handler, from any goroutine,
// and shows what it changed. Before the view starts, it waits for it.
func (a *App) update(fn func()) {
	a.postMu.Lock()
	c := a.ctx
	if c == nil {
		a.posted = append(a.posted, fn)
	}
	a.postMu.Unlock()
	if c != nil {
		c.Post(func() {
			fn()
			a.touch()
		})
	}
}

// later runs fn after the handler running now, as update does.
func (a *App) later(fn func()) { a.update(fn) }

// laterService is later, for the menus' actions.
func (a *App) laterService(fn func()) { a.update(fn) }

// post is update.
func (a *App) post(fn func()) { a.update(fn) }

// start takes the window's context, which the goroutines then post to,
// and runs what they posted before it.
func (a *App) start(c *ui.Context) {
	a.postMu.Lock()
	a.ctx = c
	a.postMu.Unlock()
	a.runPosted()
}

// runPosted runs what was posted while no view ran.
func (a *App) runPosted() {
	a.postMu.Lock()
	fns := a.posted
	a.posted = nil
	a.postMu.Unlock()
	for _, fn := range fns {
		fn()
	}
	if len(fns) > 0 {
		a.touch()
	}
}

// changed notes that the layout changed, to save it soon, and shows it.
func (a *App) changed() {
	a.saveDue = true
	a.touch()
	if a.ctx != nil && !a.saveLater {
		a.saveLater = true
		a.ctx.After(time.Second, func() {
			a.saveLater = false
			if a.saveDue {
				a.save()
			}
		})
	}
}

// now is the window's clock, or the system's before it opens.
func (a *App) now() time.Time {
	if a.ctx != nil {
		return a.ctx.Now()
	}
	return time.Now()
}

// printed notes that a pane's program printed, from the goroutine
// reading its session: the pane shows that it prints for activeFor after
// the last of it.
func (a *App) printed(p *Pane) {
	p.lastData.Store(time.Now().UnixNano())
	if p.printing.Swap(true) {
		return
	}
	a.update(func() {
		p.busy = true
		a.settle(p)
	})
}

// settle ends a pane's printing once it printed nothing for activeFor.
func (a *App) settle(p *Pane) {
	since := time.Since(time.Unix(0, p.lastData.Load()))
	if since >= activeFor || a.ctx == nil {
		if since >= activeFor {
			p.busy = false
			p.printing.Store(false)
			a.touch()
		}
		return
	}
	a.ctx.After(activeFor-since, func() { a.settle(p) })
}
