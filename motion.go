package main

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The window's animations, which the settings turn on (settings.Animate):
// panes move to their places as a tab splits, closes and zooms, coming in
// and going out a little smaller and faded, and the tab chosen slides in
// as the one before slides out, the way of the tab bar. Off, every change
// shows at once. MyGo keeps them still while the system asks for less
// motion (Preferences.ReduceMotion), fading what comes and goes in place.

// paneEase is how panes move: quickly at first, a hint past their place,
// and back.
var paneEase = ui.CubicBezier(0.2, 1.12, 0.3, 1)

// paneDuration is how long panes take to move.
const paneDuration = 280 * time.Millisecond

// paneMotion moves a pane to its cell, and brings a new one in, or a
// closed one out, from a little smaller. Its colors change as they do
// still (paneStill).
var paneMotion = s.Of(
	ui.Animate(&ui.Transition{
		Position:     true,
		Size:         true,
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		Animation:    ui.Animation{Duration: paneDuration, Ease: paneEase},
		ExitDuration: 160 * time.Millisecond,
		ExitEase:     ui.CubicBezier(0.4, 0, 1, 1),
	}),
	s.Enter(s.Opacity(0), s.Scale(0.94)),
	s.Exit(s.Opacity(0), s.Scale(0.94)),
)

// paneStill is how a pane changes with the animations off, or while a
// divider is dragged: its colors fade, and it is where it goes at once.
var paneStill = ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 160 * time.Millisecond}})

// dividerMotion moves a divider with the panes on either side of it.
var dividerMotion = s.Of(
	ui.Animate(&ui.Transition{
		Position:  true,
		Size:      true,
		Opacity:   true,
		Animation: ui.Animation{Duration: paneDuration, Ease: paneEase},
	}),
	s.Enter(s.Opacity(0)),
)

// panesMove tells, in a binding, whether panes and dividers move to their
// places: with the animations on, unless a divider is dragged, when the
// panes follow the pointer, rather than trail it.
func (a *App) panesMove() bool {
	a.watch()
	return prefs.Animate && !a.draggingSignal().Get()
}

// draggingSignal returns the signal telling that a divider is dragged.
func (a *App) draggingSignal() *ui.Signal[bool] {
	a.init()
	return a.dragging
}

// tabSlide is how far, in DIPs, the panes of a tab coming in or going out
// slide.
const tabSlide = 36

// tabMotion brings the panes of the tab chosen in from dir, 1 from the
// right and -1 from the left, faded, as those of the tab before leave
// the other way (tabExitFor), quicker, so that the two hardly show at once.
func tabMotion(dir float32) s.Attr {
	return s.Of(
		ui.Animate(tabTransition),
		s.Enter(s.X(tabSlide*dir), s.Opacity(0)),
		s.Exit(s.Opacity(0)),
	)
}

var tabTransition = &ui.Transition{
	Opacity:      true,
	Pose:         true,
	Animation:    ui.Animation{Duration: 240 * time.Millisecond},
	ExitDuration: 110 * time.Millisecond,
	ExitEase:     ui.CubicBezier(0.4, 0, 1, 1),
}

// tabExitFor returns where the panes of the tab before go, as the tab
// chosen comes from dir: the way of the tab bar, half as far as those
// coming in come.
func tabExitFor(dir float32) s.Attr {
	return s.Of(s.X(-tabSlide/2*dir), s.Opacity(0))
}

// tabItemMotion is how a tab of the tab bar moves: to its place as tabs
// open, close and reorder, and, animated, opening from nothing and
// closing to nothing.
func tabItemMotion(animate bool) s.Attr {
	if !animate {
		return tabItemStill
	}
	return tabItemMoving
}

var (
	tabItemStill  = ui.Animate(&ui.Transition{Colors: true, Position: true, Animation: ui.Animation{Duration: 160 * time.Millisecond}})
	tabItemMoving = s.Of(
		ui.Animate(&ui.Transition{Colors: true, Position: true, Size: true, Opacity: true,
			Animation: ui.Animation{Duration: 160 * time.Millisecond}, ExitDuration: 140 * time.Millisecond}),
		s.Enter(s.Collapse(true), s.Opacity(0)),
		s.Exit(s.Collapse(true), s.Opacity(0)),
	)
)

// followTab notes the tab shown, and the way it comes from when it is
// another than the one shown before: from the right when it is right of
// that one, or takes the place of one closed, and from the left else.
func (a *App) followTab() {
	t := a.tab()
	if t == a.shownTab {
		a.shownAt = a.active
		return
	}
	switch {
	case a.active > a.shownAt:
		a.tabDir = 1
	case a.active < a.shownAt:
		a.tabDir = -1
	case slices.Contains(a.tabs, a.shownTab):
		// The tab shown moved: the one now in its place came from where
		// that one went.
		a.tabDir = -1
		if slices.Index(a.tabs, a.shownTab) < a.active {
			a.tabDir = 1
		}
	default:
		a.tabDir = 1
	}
	a.shownTab, a.shownAt = t, a.active
}
