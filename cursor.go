package main

import (
	"math"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The animated cursor (settings ▸ Text): the terminals' cursor moves
// rather than jumps, in one of two ways.
//
//   - Glide slides it on the panes' own curve (paneEase). Typing moves
//     it a cell at a time, quickly and evenly, so that it never lags the
//     keys. A jump (Home, a word back, a new prompt, a clear) leaves a
//     tapering streak that catches up as it lands, and a faint halo
//     shows while it moves.
//   - Phosphor has it ride a spring. Wherever it passes it lights the
//     braille dots of the cells it crosses, eight to a cell, which cool
//     from the cursor's color into the theme's second color and fade,
//     and for a moment after each move a flat glow lights the text
//     around it.
//
// Everything but the cursor itself shows under the text, whose colors
// stay its own; the cursor keeps the shape, color and blinking the
// settings and programs give it. Nothing moves while the system asks for
// less motion. The terminal hands the painting to Lex through its cursor
// painter: under the text, then over it.
const (
	cursorOff      = ""
	cursorGlide    = "glide"
	cursorPhosphor = "phosphor"
)

// cursorMotions are the settings' animated cursors, in the order the
// settings offer them.
var cursorMotions = []string{cursorOff, cursorGlide, cursorPhosphor}

// The motions' timing.
const (
	glideType  = 90 * time.Millisecond  // a slide while typing
	glideJump  = 220 * time.Millisecond // a slide on a jump
	glideTrail = 300 * time.Millisecond // the streak of a jump
	// typeReach is how far, in cells along a row, a move is typing.
	typeReach = 2.5

	springW, springZ = 30, 0.72 // Phosphor's spring: ω and ζ
	dotDecay         = 130 * time.Millisecond
	// dotStep is how far, in cells, the beam goes between two layings
	// of dots.
	dotStep = 0.2
)

// cursorPainter returns a painter of the animated cursor the settings
// ask for, nil for the terminal's own: each terminal has one of its own,
// which keeps where its cursor is.
func cursorPainter() terminal.CursorPainter {
	switch prefs.CursorMotion {
	case cursorGlide, cursorPhosphor:
		m := &cursorMotion{kind: prefs.CursorMotion}
		return m.paint
	}
	return nil
}

// vec is a point or a move, in cells of the grid.
type vec struct{ x, y float32 }

func (a vec) add(b vec) vec             { return vec{a.x + b.x, a.y + b.y} }
func (a vec) sub(b vec) vec             { return vec{a.x - b.x, a.y - b.y} }
func (a vec) scale(k float32) vec       { return vec{a.x * k, a.y * k} }
func (a vec) lerp(b vec, t float32) vec { return a.add(b.sub(a).scale(t)) }
func (a vec) len() float32              { return float32(math.Hypot(float64(a.x), float64(a.y))) }

// cursorMotion is where a terminal's animated cursor is, and what it
// leaves: the state of a painter, which the terminal calls on the main
// thread, twice a frame.
type cursorMotion struct {
	kind string
	// placed tells the cursor has a place; grid and cells are the grid it
	// was placed in, which moves it at once when it changes.
	placed bool
	grid   ui.Rect
	cells  ui.Size
	// target is the cursor's cell; stepped is the frame the motion last
	// stepped to, moved when the cursor last went to another cell.
	target         vec
	stepped, moved time.Time

	// Glide: from where to where it slides, since t0, for dur, and
	// whether the move is a jump.
	from, to vec
	t0       time.Time
	dur      time.Duration
	jump     bool

	// Phosphor: where the beam is and how fast it goes, how far it went
	// since it last laid dots, and the dots, by their place in halves of
	// a cell across and quarters down, with how bright each still is.
	pos, vel vec
	walked   float32
	dots     map[[2]int]float32
}

// paint paints a layer of the cursor: what it leaves under the text,
// the cursor over it.
func (m *cursorMotion) paint(p *ui.Painter, c terminal.CursorPaint) {
	now := p.Now()
	still := p.ReduceMotion()
	m.step(c, now, still)
	if !m.placed {
		return
	}
	busy := false
	if !still {
		if c.Layer == terminal.CursorUnder {
			busy = m.paintUnder(p, c, now)
		} else {
			busy = m.busy(now)
		}
	}
	if c.Layer == terminal.CursorOver {
		m.paintCursor(p, c, m.at(now))
	}
	if busy {
		p.RepaintNext()
	}
}

// step moves the motion on to the frame at now, once a frame, and starts
// a move as the cursor goes to another cell.
func (m *cursorMotion) step(c terminal.CursorPaint, now time.Time, still bool) {
	if c.Cell.W <= 0 || c.CellSize.Width <= 0 || c.CellSize.Height <= 0 {
		return // out of view: it stays where it was
	}
	cell := vec{(c.Cell.X - c.Grid.X) / c.CellSize.Width, (c.Cell.Y - c.Grid.Y) / c.CellSize.Height}
	if !m.placed || still || c.Grid != m.grid || c.CellSize != m.cells {
		// A new grid, or no motion: the cursor is where it is.
		m.placed, m.grid, m.cells = true, c.Grid, c.CellSize
		m.target, m.from, m.to, m.pos, m.vel = cell, cell, cell, cell, vec{}
		m.dur, m.stepped = 0, now
		clear(m.dots)
		return
	}
	if now == m.stepped && cell == m.target {
		return
	}
	dt := float32(min(now.Sub(m.stepped), 50*time.Millisecond).Seconds())
	m.stepped = now
	if cell != m.target {
		m.move(cell, now)
	}
	if m.kind == cursorPhosphor && dt > 0 {
		m.spring(dt, c)
	}
}

// move starts a move of the cursor to cell, from where it shows now. It
// is a jump by how far it goes from there, not from its last cell: a
// program's output may move the cursor many times between two frames, a
// line down and back along it.
func (m *cursorMotion) move(cell vec, now time.Time) {
	m.from = m.at(now)
	m.to, m.target, m.t0, m.moved = cell, cell, now, now
	m.jump = abs(cell.y-m.from.y) >= 0.5 || abs(cell.x-m.from.x) > typeReach
	m.dur = glideType
	if m.jump {
		m.dur = glideJump
	}
}

// head returns how far the glide is along its way at now, past 1 a
// little on a jump's curve.
func (m *cursorMotion) head(now time.Time) float32 {
	if m.dur <= 0 {
		return 1
	}
	u := clamp01(float32(now.Sub(m.t0)) / float32(m.dur))
	if m.jump {
		return paneEase(u)
	}
	return 1 - (1-u)*(1-u)
}

// at returns where the cursor shows at now, in cells.
func (m *cursorMotion) at(now time.Time) vec {
	if m.kind == cursorPhosphor {
		return m.pos
	}
	return m.from.lerp(m.to, m.head(now))
}

// spring moves Phosphor's beam on toward its cell over dt seconds, and
// lays dots where it goes.
func (m *cursorMotion) spring(dt float32, c terminal.CursorPaint) {
	steps := max(1, int(math.Ceil(float64(dt*240))))
	h := dt / float32(steps)
	for range steps {
		was := m.pos
		acc := m.target.sub(m.pos).scale(springW * springW).sub(m.vel.scale(2 * springZ * springW))
		m.vel = m.vel.add(acc.scale(h))
		m.pos = m.pos.add(m.vel.scale(h))
		m.walked += m.pos.sub(was).len()
		if m.walked >= dotStep {
			m.walked = 0
			m.lay(m.pos, c.Style)
		}
	}
	// At rest, it is in its cell.
	if m.pos.sub(m.target).len() < 0.002 && m.vel.len() < 0.01 {
		m.pos, m.vel = m.target, vec{}
	}
	k := float32(math.Exp(-float64(dt) / dotDecay.Seconds()))
	for at, i := range m.dots {
		if i *= k; i < 0.03 {
			delete(m.dots, at)
		} else {
			m.dots[at] = i
		}
	}
}

// lay lights the dots of the cell the beam is over, as much of it as the
// cursor's shape covers.
func (m *cursorMotion) lay(at vec, shape terminal.CursorStyle) {
	if m.dots == nil {
		m.dots = map[[2]int]float32{}
	}
	bx, by := int(math.Round(float64(at.x*2))), int(math.Round(float64(at.y*4)))
	cols, rows := []int{0, 1}, []int{0, 1, 2, 3}
	switch shape {
	case terminal.CursorBar:
		cols = cols[:1]
	case terminal.CursorUnderline:
		rows = rows[3:]
	}
	for _, a := range cols {
		for _, b := range rows {
			m.dots[[2]int{bx + a, by + b}] = 1
		}
	}
}

// busy reports whether anything of the motion still moves or fades at
// now.
func (m *cursorMotion) busy(now time.Time) bool {
	since := now.Sub(m.moved)
	if m.kind == cursorPhosphor {
		return m.pos != m.target || len(m.dots) > 0 || since < 850*time.Millisecond
	}
	return since < m.dur+450*time.Millisecond
}

// paintUnder paints what the motion leaves under the text, and reports
// whether it still moves.
func (m *cursorMotion) paintUnder(p *ui.Painter, c terminal.CursorPaint, now time.Time) bool {
	cw, ch := c.CellSize.Width, c.CellSize.Height
	pos := m.at(now)
	center := ui.Point{X: c.Grid.X + (pos.x+0.5)*cw, Y: c.Grid.Y + (pos.y+0.5)*ch}
	since := float32(now.Sub(m.moved).Seconds())
	if m.kind == cursorPhosphor {
		// The glow around the beam: flat, eight cells across and under two
		// rows tall, held, then let go.
		if lit := 1 - smoothstep(0.35, 0.85, since); lit > 0 {
			glow(p, center, 8*cw, 1.6*ch, c.Color.Alpha(0.16*lit))
		}
		m.paintDots(p, c)
	} else {
		// A faint halo while it moves, gone half a second after.
		if lit := 1 - smoothstep(0.15, 0.45, since-float32(m.dur.Seconds())); lit > 0 {
			glow(p, center, 1.6*ch, 1.6*ch, c.Color.Alpha(0.18*lit))
		}
		// The streak of a jump, whose tail catches up.
		if u := clamp01(since / float32(glideTrail.Seconds())); m.jump && u < 1 {
			tail := m.from.lerp(m.to, min(smootherstep(u), m.head(now)))
			m.streak(p, c, tail, pos)
		}
	}
	return m.busy(now)
}

// paintDots paints Phosphor's dots, cooling from the cursor's color into
// the theme's second one as they fade.
func (m *cursorMotion) paintDots(p *ui.Painter, c terminal.CursorPaint) {
	if len(m.dots) == 0 {
		return
	}
	cw, ch := c.CellSize.Width, c.CellSize.Height
	second := s.Hex(prefs.themeFor(p.Theme().Dark).second)
	r := min(cw/2, ch/4) * 0.34
	var path ui.Path
	for at, i := range m.dots {
		col := c.Color.Mix(second, clamp01(1.15-i*1.15)).Alpha(min(1, i*1.25))
		x := c.Grid.X + (float32(at[0])+0.5)*cw/2
		y := c.Grid.Y + (float32(at[1])+0.5)*ch/4
		p.FillPath(path.Reset().Circle(x, y, r), col)
	}
}

// streak paints Glide's streak from tail to head, in cells: as wide as
// the cursor at the head, a third of it at the tail, and fading toward
// the tail.
func (m *cursorMotion) streak(p *ui.Painter, c terminal.CursorPaint, tail, head vec) {
	body := cursorBody(c, head)
	off := vec{(body.X + body.W/2) - (c.Grid.X + head.x*c.CellSize.Width), (body.Y + body.H/2) - (c.Grid.Y + head.y*c.CellSize.Height)}
	point := func(v vec) vec {
		return vec{c.Grid.X + v.x*c.CellSize.Width + off.x, c.Grid.Y + v.y*c.CellSize.Height + off.y}
	}
	hc, tc := point(head), point(tail)
	d := hc.sub(tc)
	l := d.len()
	if l < 2 {
		return
	}
	d = d.scale(1 / l)
	n := vec{-d.y, d.x}
	hw := 0.5 * (abs(n.x)*body.W + abs(n.y)*body.H)
	tw := hw * 0.35
	var path ui.Path
	path.MoveTo(tc.x+n.x*tw, tc.y+n.y*tw).LineTo(hc.x+n.x*hw, hc.y+n.y*hw).
		LineTo(hc.x-n.x*hw, hc.y-n.y*hw).LineTo(tc.x-n.x*tw, tc.y-n.y*tw).Close()
	// The angle of a gradient is clockwise from upward.
	angle := float32(math.Atan2(float64(d.x), float64(-d.y)) * 180 / math.Pi)
	p.FillPathGradient(&path, ui.LinearGradient{From: c.Color.Alpha(0), To: c.Color.Alpha(0.85), Angle: angle})
}

// paintCursor paints the cursor at pos, in cells, as the terminal would
// in its cell: a block with the text under it in the cursor's text
// color, an outline while the pane does not have the focus, a bar or an
// underline.
func (m *cursorMotion) paintCursor(p *ui.Painter, c terminal.CursorPaint, pos vec) {
	if !c.Shown {
		return
	}
	r := cursorBody(c, pos)
	switch {
	case c.Style != terminal.CursorBlock:
		p.Fill(r, c.Color, 0)
	case !c.Focused:
		p.Border(r, c.Color, 1/p.Scale(), 0)
	default:
		p.Fill(r, c.Color, 0)
		c.DrawText(p, r, c.TextColor)
	}
}

// cursorBody returns what the cursor fills with its cell at pos, in
// cells: the part of its cell the terminal's own fills.
func cursorBody(c terminal.CursorPaint, pos vec) ui.Rect {
	dx := c.Grid.X + pos.x*c.CellSize.Width - c.Cell.X
	dy := c.Grid.Y + pos.y*c.CellSize.Height - c.Cell.Y
	r := c.Rect
	r.X += dx
	r.Y += dy
	return r
}

// glow paints a soft oval of color c around center, w across and h tall,
// fading to nothing at its edge.
func glow(p *ui.Painter, center ui.Point, w, h float32, c s.Color) {
	if w <= 0 || h <= 0 {
		return
	}
	var path ui.Path
	path.Circle(0, 0, h/2)
	g := ui.RadialGradient{Stops: []ui.GradientStop{{Color: c, At: 0}, {Color: c.Alpha(0), At: 1}}, Radius: h / 2}
	m := ui.Matrix{A: w / h, D: 1, X: center.X, Y: center.Y}
	p.Transform(m, func() { p.FillPathRadialGradient(&path, g) })
}

func clamp01(x float32) float32 { return min(max(x, 0), 1) }

// smoothstep goes from 0 at a to 1 at b, smoothly.
func smoothstep(a, b, x float32) float32 {
	t := clamp01((x - a) / (b - a))
	return t * t * (3 - 2*t)
}

// smootherstep goes from 0 to 1 as u does, flat at both ends.
func smootherstep(u float32) float32 {
	u = clamp01(u)
	return u * u * u * (u*(6*u-15) + 10)
}
