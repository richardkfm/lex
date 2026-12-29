package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// cursorAt is the cursor as a terminal paints it in cell (x, y) of a grid
// of 10 × 20 DIP cells.
func cursorAt(x, y float32) terminal.CursorPaint {
	cell := ui.Rect{X: 4 + x*10, Y: 4 + y*20, W: 10, H: 20}
	return terminal.CursorPaint{Shown: true, Focused: true, Cell: cell, Rect: cell,
		Grid: ui.Rect{X: 4, Y: 4, W: 800, H: 400}, CellSize: ui.Size{Width: 10, Height: 20}}
}

func near(a, b vec) bool { return a.sub(b).len() < 0.01 }

// Glide slides the cursor a cell at a time as one types, quickly, and on
// the panes' curve on a jump, which lands in its time.
func TestGlide(t *testing.T) {
	m := &cursorMotion{kind: cursorGlide}
	t0 := time.Unix(1000, 0)
	m.step(cursorAt(5, 0), t0, false)
	if got := m.at(t0); !near(got, vec{5, 0}) {
		t.Fatalf("the first place shows the cursor at %v", got)
	}
	// Typing: a cell along the row.
	t1 := t0.Add(16 * time.Millisecond)
	m.step(cursorAt(6, 0), t1, false)
	if m.jump {
		t.Error("a cell along the row is a jump")
	}
	if got := m.at(t1.Add(30 * time.Millisecond)); got.x <= 5 || got.x >= 6 {
		t.Errorf("30 ms into typing a cell the cursor is at %v, not on its way", got)
	}
	if got := m.at(t1.Add(glideType)); !near(got, vec{6, 0}) {
		t.Errorf("a typed cell's slide ends at %v", got)
	}
	// A jump to another row.
	t2 := t1.Add(time.Second)
	m.step(cursorAt(0, 3), t2, false)
	if !m.jump {
		t.Error("another row is not a jump")
	}
	if got := m.at(t2.Add(glideJump / 2)); near(got, vec{6, 0}) || near(got, vec{0, 3}) {
		t.Errorf("halfway through a jump the cursor is at %v", got)
	}
	if got := m.at(t2.Add(glideJump)); !near(got, vec{0, 3}) {
		t.Errorf("a jump lands at %v", got)
	}
	if !m.busy(t2.Add(glideJump)) || m.busy(t2.Add(2*time.Second)) {
		t.Error("the halo fades at the wrong time")
	}
	// Less motion: the cursor is where it is at once.
	t3 := t2.Add(time.Second)
	m.step(cursorAt(20, 1), t3, true)
	if got := m.at(t3); !near(got, vec{20, 1}) {
		t.Errorf("with less motion the cursor is at %v", got)
	}
}

// Phosphor's beam rides a spring to the cursor's cell, lights dots on its
// way, and they fade.
func TestPhosphor(t *testing.T) {
	m := &cursorMotion{kind: cursorPhosphor}
	now := time.Unix(1000, 0)
	m.step(cursorAt(0, 0), now, false)
	now = now.Add(16 * time.Millisecond)
	m.step(cursorAt(30, 2), now, false)
	for range 30 { // half a second of frames
		now = now.Add(16 * time.Millisecond)
		m.step(cursorAt(30, 2), now, false)
	}
	if got := m.at(now); !near(got, vec{30, 2}) {
		t.Errorf("half a second after a jump the beam is at %v", got)
	}
	if len(m.dots) == 0 {
		t.Error("the beam lit no dots on its way")
	}
	for range 120 {
		now = now.Add(16 * time.Millisecond)
		m.step(cursorAt(30, 2), now, false)
	}
	if len(m.dots) > 0 || m.busy(now) {
		t.Errorf("2 seconds later %d dots still show", len(m.dots))
	}
	// A new grid, as the font grows, places the cursor at once.
	c := cursorAt(3, 1)
	c.CellSize.Width = 12
	c.Cell.X = c.Grid.X + 3*12
	m.step(c, now.Add(16*time.Millisecond), false)
	if got := m.at(now); !near(got, vec{3, 1}) {
		t.Errorf("in a new grid the beam is at %v", got)
	}
}

// The settings offer the animated cursor under the blinking one, and
// keep it.
func TestCursorSetting(t *testing.T) {
	saved, font := prefs, termFont
	t.Cleanup(func() { prefs, termFont = saved, font })
	prefs = settings{FontSize: defaultFontSize}
	applyFont()
	_, tt := newTestApp(t)
	tt.Frame()
	click := clicker(t, tt)
	click("Settings")
	click("Text")
	click("Glide")
	if prefs.CursorMotion != cursorGlide {
		t.Fatalf("Glide made the cursor %q", prefs.CursorMotion)
	}
	tt.Advance(time.Second)
	click("Phosphor")
	if prefs.CursorMotion != cursorPhosphor {
		t.Fatalf("Phosphor made the cursor %q", prefs.CursorMotion)
	}
	tt.Advance(time.Second)
	click("Off")
	if prefs.CursorMotion != cursorOff {
		t.Fatalf("Off left the cursor %q", prefs.CursorMotion)
	}
}

// Output that moves the cursor a line down and back along it between two
// frames makes a jump from where the cursor showed, not a typed cell.
func TestGlideBurst(t *testing.T) {
	m := &cursorMotion{kind: cursorGlide}
	t0 := time.Unix(1000, 0)
	m.step(cursorAt(14, 0), t0, false)
	t1 := t0.Add(time.Second)
	m.step(cursorAt(0, 1), t1, false)
	m.step(cursorAt(9, 1), t1, false)
	m.step(cursorAt(0, 2), t1, false)
	m.step(cursorAt(2, 2), t1, false)
	if !m.jump || m.dur != glideJump {
		t.Errorf("a new prompt two lines down glides as typing (jump %v, %v)", m.jump, m.dur)
	}
	if got := m.at(t1); !near(got, vec{14, 0}) {
		t.Errorf("the burst starts from %v, not where the cursor showed", got)
	}
}

// The shape a program gave the cursor stays as other settings change, and
// gives way to one chosen in the settings.
func TestCursorShapeStays(t *testing.T) {
	saved, font := prefs, termFont
	t.Cleanup(func() { prefs, termFont = saved, font })
	prefs = settings{FontSize: defaultFontSize}
	applyFont()
	a, tt := newTestApp(t)
	term := a.tab().Focus.term
	shape := terminal.CursorStyle(-1)
	term.SetCursorPainter(func(_ *ui.Painter, c terminal.CursorPaint) { shape = c.Style })
	term.Feed([]byte("\x1b[6 q"))
	waitFor(t, tt, "the program's bar", func() bool { return shape == terminal.CursorBar })
	a.setFontSize(defaultFontSize + 1)
	tt.Advance(time.Second)
	if shape != terminal.CursorBar {
		t.Errorf("larger text made the program's bar %v", shape)
	}
	a.changeSettings(func(s *settings) { s.Cursor = "underline" })
	waitFor(t, tt, "the underline chosen", func() bool { return shape == terminal.CursorUnderline })
}
