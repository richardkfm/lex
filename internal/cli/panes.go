package cli

// How the command line finds the pane a command names (cli.go): by its
// ID, by where it is from the pane the command runs in, or by the program
// it runs, from the layout the app keeps in the session server.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"

	"lex/internal/rex"
)

// paneRect is where a pane is in its tab, in shares of the tab's room.
type paneRect struct{ x0, y0, x1, y1 float64 }

func (r paneRect) center() (float64, float64) { return (r.x0 + r.x1) / 2, (r.y0 + r.y1) / 2 }

// placedPane is a pane of the layout: its session, tab and room.
type placedPane struct {
	sid   string
	tab   int // from 1
	order int // in its tab, from its top left
	rect  paneRect
}

// paneLayout is the panes of the layout, by their sessions' IDs.
type paneLayout struct {
	panes  map[string]placedPane
	names  map[int]string // the tabs' names, by their numbers
	active int            // the tab that shows, from 1
}

// layoutJSON is what the command line reads of the layout the app keeps
// in the server: the app's savedLayout (state.go), whose JSON it shares.
type layoutJSON struct {
	Active int       `json:"active"`
	Tabs   []tabJSON `json:"tabs"`
}

type tabJSON struct {
	Name string    `json:"name"`
	Root *nodeJSON `json:"root"`
}

type nodeJSON struct {
	SID      string    `json:"sid"`
	Vertical bool      `json:"vertical"`
	Ratio    float32   `json:"ratio"`
	A        *nodeJSON `json:"a"`
	B        *nodeJSON `json:"b"`
}

// place adds the panes of the sessions that have a place and no pane, as
// the app will (App.adopt). The server lists sessions from the oldest, so
// that one placed beside another comes after it.
func (l *layoutJSON) place(sessions []rex.SessionInfo) {
	find := func(sid string) (tab int, n *nodeJSON) {
		var walk func(n *nodeJSON) *nodeJSON
		walk = func(n *nodeJSON) *nodeJSON {
			if n == nil || n.A == nil && n.B == nil {
				if n != nil && n.SID == sid && sid != "" {
					return n
				}
				return nil
			}
			if m := walk(n.A); m != nil {
				return m
			}
			return walk(n.B)
		}
		for i, t := range l.Tabs {
			if m := walk(t.Root); m != nil {
				return i, m
			}
		}
		return -1, nil
	}
	for _, s := range sessions {
		if s.Place == nil || s.Exited && !s.Kept() {
			continue
		}
		if _, n := find(s.ID); n != nil {
			continue
		}
		tab, n := find(s.Place.Beside)
		if n != nil && !s.Place.Tab {
			old := *n
			*n = nodeJSON{Vertical: s.Place.Down, Ratio: 0.5, A: &old, B: &nodeJSON{SID: s.ID}}
			continue
		}
		if n == nil {
			tab = len(l.Tabs) - 1
		}
		l.Tabs = slices.Insert(l.Tabs, tab+1, tabJSON{Name: s.Place.Name, Root: &nodeJSON{SID: s.ID}})
		if tab+1 <= l.Active && len(l.Tabs) > 1 {
			l.Active++
		}
	}
}

// parseLayout reads the layout the app keeps in the server,
// with the sessions the lex command opened that the app has yet to give
// their panes, as while no window is open.
func parseLayout(b []byte, sessions []rex.SessionInfo) *paneLayout {
	pl := &paneLayout{panes: map[string]placedPane{}, names: map[int]string{}}
	var l layoutJSON
	if len(b) > 0 && json.Unmarshal(b, &l) != nil {
		l = layoutJSON{}
	}
	l.place(sessions)
	if len(l.Tabs) == 0 {
		return pl
	}
	pl.active = l.Active + 1
	for i, t := range l.Tabs {
		tab, order := i+1, 0
		pl.names[tab] = t.Name
		var walk func(n *nodeJSON, r paneRect)
		walk = func(n *nodeJSON, r paneRect) {
			if n == nil {
				return
			}
			if n.A == nil && n.B == nil {
				if n.SID != "" {
					pl.panes[n.SID] = placedPane{sid: n.SID, tab: tab, order: order, rect: r}
				}
				order++
				return
			}
			ratio := float64(n.Ratio)
			if ratio <= 0 || ratio >= 1 {
				ratio = 0.5
			}
			a, b := r, r
			if n.Vertical {
				a.y1 = r.y0 + (r.y1-r.y0)*ratio
				b.y0 = a.y1
			} else {
				a.x1 = r.x0 + (r.x1-r.x0)*ratio
				b.x0 = a.x1
			}
			walk(n.A, a)
			walk(n.B, b)
		}
		walk(t.Root, paneRect{0, 0, 1, 1})
	}
	return pl
}

// directions are the words that name a pane by where it is.
var directions = []string{"left", "right", "up", "down"}

// neighbor returns the pane next to the pane self in a direction, in its
// tab: of the panes beyond its edge that share some of its side, the
// nearest, then the one sharing the most of it.
func (pl *paneLayout) neighbor(self, dir string) (string, bool) {
	s, ok := pl.panes[self]
	if !ok {
		return "", false
	}
	const eps = 1e-6
	best, bestGap, bestShare := "", math.Inf(1), 0.0
	for _, p := range pl.panes {
		if p.sid == self || p.tab != s.tab {
			continue
		}
		var gap, share float64
		switch dir {
		case "left":
			gap, share = s.rect.x0-p.rect.x1, overlap(s.rect.y0, s.rect.y1, p.rect.y0, p.rect.y1)
		case "right":
			gap, share = p.rect.x0-s.rect.x1, overlap(s.rect.y0, s.rect.y1, p.rect.y0, p.rect.y1)
		case "up":
			gap, share = s.rect.y0-p.rect.y1, overlap(s.rect.x0, s.rect.x1, p.rect.x0, p.rect.x1)
		case "down":
			gap, share = p.rect.y0-s.rect.y1, overlap(s.rect.x0, s.rect.x1, p.rect.x0, p.rect.x1)
		}
		if gap < -eps || share <= eps {
			continue
		}
		if gap < bestGap-eps || math.Abs(gap-bestGap) <= eps && (share > bestShare+eps ||
			math.Abs(share-bestShare) <= eps && p.order < pl.panes[best].order) {
			best, bestGap, bestShare = p.sid, gap, share
		}
	}
	return best, best != ""
}

func overlap(a0, a1, b0, b1 float64) float64 { return min(a1, b1) - max(a0, b0) }

// where names the pane sid from the pane self: "here", the direction it
// is next to it in, or "" for neither.
func (pl *paneLayout) where(self, sid string) string {
	if self == "" {
		return ""
	}
	if sid == self {
		return "here"
	}
	for _, d := range directions {
		if n, ok := pl.neighbor(self, d); ok && n == sid {
			return d
		}
	}
	return ""
}

// programMatches reports whether a pane's program is the one a command
// names: by the name of its process, or as its header names it, in any
// case, and with or without spaces and dashes ("claude", "Claude Code",
// "claude-code"; "lazygit", "git-changes").
func programMatches(s rex.SessionInfo, ref string) bool {
	want := normalName(ref)
	return want != "" && (normalName(s.Program) == want || normalName(ProgramName(s.Program)) == want)
}

func normalName(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '_' {
			return -1
		}
		return r
	}, strings.TrimSuffix(strings.ToLower(s), ".exe"))
}

// resolvePane returns the ID of the session a command names, from the
// pane self ("" outside Lex):
//
//   - "." is self;
//   - left, right, up and down the pane next to self that way;
//   - a session's ID is that session;
//   - a program, the pane running it, the nearest one to self when more
//     do: in its tab first, then in the tabs nearest to it;
//   - the start of an ID, the session whose ID alone starts so.
func resolvePane(ref, self string, sessions []rex.SessionInfo, pl *paneLayout) (string, error) {
	lower := strings.ToLower(ref)
	switch {
	case ref == "":
		return "", errors.New("no pane given")
	case ref == ".":
		if self == "" {
			return "", errors.New(`"." names the pane a command runs in, and this is not one of Lex's`)
		}
		return self, nil
	case slices.Contains(directions, lower):
		if self == "" {
			return "", fmt.Errorf("%q is a pane next to the one a command runs in, and this is not one of Lex's", ref)
		}
		if _, ok := pl.panes[self]; !ok {
			return "", errors.New("this pane is not in the window's layout yet: try again in a moment")
		}
		if id, ok := pl.neighbor(self, lower); ok {
			return id, nil
		}
		return "", fmt.Errorf("no pane %s of this one", map[string]string{"left": "left", "right": "right", "up": "above", "down": "below"}[lower])
	}
	for _, s := range sessions {
		if s.ID == ref {
			return s.ID, nil
		}
	}
	if running := runningPanes(ref, sessions); len(running) > 0 {
		return pl.nearest(self, running).ID, nil
	}
	var found []string
	for _, s := range sessions {
		if strings.HasPrefix(s.ID, lower) {
			found = append(found, s.ID)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return "", fmt.Errorf("no pane %q: name one by its ID, ., left, right, up, down, or the program it runs, as lex list shows them", ref)
	}
	return "", fmt.Errorf("more than one pane's ID starts with %q", ref)
}

// runningPanes are the panes that run the program ref names.
func runningPanes(ref string, sessions []rex.SessionInfo) (running []rex.SessionInfo) {
	for _, s := range sessions {
		if !s.Exited && programMatches(s, ref) {
			running = append(running, s)
		}
	}
	return running
}

// resolveTarget is resolvePane for a pane to type into or close, where the
// wrong one does harm: a program names one of self's tab only, and not self.
// Once the one there ended, the nearest may be at work on something else. Of
// the panes in other tabs the error tells the IDs. From outside Lex, a
// program also names the one pane that runs it.
func resolveTarget(ref, self string, sessions []rex.SessionInfo, pl *paneLayout) (string, error) {
	running := runningPanes(ref, sessions)
	byID := slices.ContainsFunc(sessions, func(s rex.SessionInfo) bool { return s.ID == ref })
	if len(running) == 0 || byID || ref == "." || slices.Contains(directions, strings.ToLower(ref)) {
		return resolvePane(ref, self, sessions, pl)
	}
	others := slices.DeleteFunc(slices.Clone(running), func(s rex.SessionInfo) bool { return s.ID == self })
	if len(others) == 0 {
		return "", fmt.Errorf("only this pane runs %s: to mean it, name it .", ref)
	}
	tab := pl.active
	if self != "" {
		tab = pl.panes[self].tab // 0 while the layout lacks it
	}
	here := slices.DeleteFunc(slices.Clone(others), func(s rex.SessionInfo) bool { return tab == 0 || pl.panes[s.ID].tab != tab })
	switch {
	case len(here) > 0:
		return pl.nearest(self, here).ID, nil
	case len(others) == 1 && tab == 0, len(others) == 1 && self == "":
		return others[0].ID, nil
	}
	var text strings.Builder
	if tab == 0 || self == "" {
		fmt.Fprintf(&text, "more than one pane runs %s. Name one by its ID:", ref)
	} else {
		fmt.Fprintf(&text, "no other pane of this tab runs %s. To mean one of another tab, name it by its ID:", ref)
	}
	for _, s := range others {
		where := "in no tab yet"
		if p, ok := pl.panes[s.ID]; ok {
			where = strings.TrimSpace(fmt.Sprintf("tab %d %s", p.tab, pl.names[p.tab]))
		}
		text.WriteString("\n" + printable("  "+s.ID+"  "+where+"  "+tildePath(s.Dir)))
	}
	return "", errors.New(text.String())
}

// printable is a line of text that others chose part of, as a directory's
// name, without what would move the cursor or start another line.
func printable(line string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return '?'
		}
		return r
	}, line)
}

// nearest returns the pane of panes nearest to the pane self: another
// than self, when there is one; in self's tab, the tab that shows when
// self is none, by the distance of their centers, then in the tabs
// nearest to it, from their top left; panes the layout lacks last.
func (pl *paneLayout) nearest(self string, panes []rex.SessionInfo) rex.SessionInfo {
	if len(panes) > 1 {
		panes = slices.DeleteFunc(slices.Clone(panes), func(s rex.SessionInfo) bool { return s.ID == self })
	}
	tab, cx, cy := pl.active, -1.0, -1.0
	if s, ok := pl.panes[self]; ok {
		tab = s.tab
		cx, cy = s.rect.center()
	}
	key := func(s rex.SessionInfo) (int, float64, int) {
		p, ok := pl.panes[s.ID]
		if !ok {
			return math.MaxInt, 0, 0
		}
		// The tab to the right before the one as far to the left.
		d := p.tab - tab
		if d > 0 {
			d = d*2 - 1
		} else {
			d *= -2
		}
		dist := 0.0
		if p.tab == tab && cx >= 0 {
			x, y := p.rect.center()
			dist = math.Hypot(x-cx, y-cy)
		}
		return d, dist, p.order
	}
	return slices.MinFunc(panes, func(a, b rex.SessionInfo) int {
		ta, da, oa := key(a)
		tb, db, ob := key(b)
		switch {
		case ta != tb:
			return ta - tb
		case da != db:
			if da < db {
				return -1
			}
			return 1
		}
		return oa - ob
	})
}
