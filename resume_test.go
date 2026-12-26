package main

import (
	"testing"
	"time"

	"lex/internal/rex"
)

// The bar that offers to resume keeps its buttons in the pane, however
// long the command is.
func TestResumeBarFits(t *testing.T) {
	a, tt := newTestApp(t)
	p := a.tab().Focus
	a.split(false)
	q := a.tab().Focus
	waitFor(t, tt, "the shells", func() bool { return paneShows(p, testShell.prompt) && paneShows(q, testShell.prompt) })
	p.info.Idle = true
	p.info.Resume = &rex.Resume{Agent: "Claude Code", Command: `claude --resume 015d3962-0000-4000-8000-0123456789ab --permission-mode default --model "opus"`}
	a.touch()
	tt.Advance(time.Second) // the panes have their new sizes
	card := p.bounds()
	for _, label := range []string{"Resume", "Don't Resume"} {
		r, ok := tt.Find(label)
		if !ok || r.X < card.X || r.X+r.W > card.X+card.W {
			t.Errorf("%s at %+v, the pane at %+v", label, r, card)
		}
	}
}
