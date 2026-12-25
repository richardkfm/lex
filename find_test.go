package main

import (
	"fmt"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

func TestFindCount(t *testing.T) {
	for _, tc := range []struct {
		st   terminal.SearchStatus
		want string
	}{
		{terminal.SearchStatus{}, ""},
		{terminal.SearchStatus{Text: "a", Searching: true}, "…"},
		{terminal.SearchStatus{Text: "a"}, "No matches"},
		{terminal.SearchStatus{Text: "a", Total: 3, Selected: 1}, "1 of 3"},
		{terminal.SearchStatus{Text: "a", Total: 3, Selected: 2, Searching: true}, "2 of 3…"},
		{terminal.SearchStatus{Text: "a", Total: 3}, "3"},
	} {
		if got := findCount(tc.st); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.st, got, tc.want)
		}
	}
}

func TestFind(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetFocused(true)
	tab := a.tab()
	p := tab.Focus
	waitFor(t, tt, "the shell", func() bool { return p.term != nil && strings.Contains(p.term.Text(), testShell.prompt) })
	// Three matches, the oldest far up in the scrollback.
	var out strings.Builder
	out.WriteString("\r\nNeedle one\r\n")
	for i := range 200 {
		fmt.Fprintf(&out, "line %d\r\n", i)
	}
	out.WriteString("a needle two\r\nneedle three\r\n")
	p.term.Feed([]byte(out.String()))

	count := func(want string) {
		t.Helper()
		waitFor(t, tt, want, func() bool { return tt.HasExactText(want) })
	}
	press := func(cmd *command) { cmd.Run(a); a.touch(); tt.Frame(); tt.Frame() }
	press(&cmdFind)
	if !tt.Focused("Find") {
		t.Fatalf("the field does not have the focus; texts %q", tt.Texts())
	}
	tt.Type("needle")
	count("1 of 3")
	if path := os.Getenv("LEX_FIND_SHOT"); path != "" {
		tt.Advance(time.Second)
		f, _ := os.Create(path)
		png.Encode(f, tt.Image())
		f.Close()
	}
	tt.Key(0, ui.KeyEnter)
	count("2 of 3")
	tt.Key(0, ui.KeyUp)
	count("3 of 3")
	if !strings.Contains(p.term.Text(), "Needle one") {
		t.Error("the oldest match does not show")
	}
	tt.Key(ui.Shift, ui.KeyEnter)
	count("2 of 3")
	press(&cmdFindNext)
	count("3 of 3")
	tt.Click("Newer Match")
	count("2 of 3")

	// Going back to the bar selects its text, to type another over it.
	tt.Focus("Terminal")
	press(&cmdFind)
	tt.Type("nowhere")
	count("No matches")

	// Another pane has its own, and does not take the first one's keys.
	a.split(false)
	tt.Frame()
	q := tab.Focus
	waitFor(t, tt, "the second shell", func() bool { return q.term != nil && strings.Contains(q.term.Text(), testShell.prompt) })
	if q.find.open {
		t.Error("the bar is open in a new pane")
	}
	tt.Advance(time.Second)
	at, ok := tt.Find("No matches")
	if !ok {
		t.Fatal("the first pane's bar is gone")
	}
	// A click on its field takes the focus there.
	tt.ClickAt(ui.Point{X: at.X - 40, Y: at.Y + at.H/2})
	tt.Frame()
	if tab.Focus != p || !tt.Focused("Find") {
		t.Errorf("a click on the bar did not focus it, pane %v", tab.Focus == p)
	}

	// Escape closes it, and the terminal takes the keys again.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if p.find.open || !tt.Focused("Terminal") || p.term.SearchStatus().Text != "" {
		t.Errorf("after Escape: open %v, search %+v", p.find.open, p.term.SearchStatus())
	}
	// It opens again with what it looked for.
	press(&cmdFindNext)
	if !p.find.open || p.find.text.Peek() != "nowhere" {
		t.Errorf("opened again: %v %q", p.find.open, p.find.text.Peek())
	}
	a.closeFind(p)
	tt.Frame()

	// From the palette, which gives the focus back as it closes.
	a.openPalette()
	tt.Frame()
	tt.Type("find in pane")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if !p.find.open || !tt.Focused("Find") {
		t.Errorf("from the palette: open %v, the field focused %v", p.find.open, tt.Focused("Find"))
	}
}
