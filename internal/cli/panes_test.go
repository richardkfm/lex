package cli

import (
	"slices"
	"strings"
	"testing"

	"lex/internal/rex"
)

// testLayout is two tabs: in the first, aa11 on the left, and on the right
// bb22 above cc33 (bb22 a third of the height); in the second, dd44 and an
// animation side by side.
const testLayout = `{"active":0,"tabs":[
	{"name":"work","root":{"ratio":0.5,
		"a":{"sid":"aa1100000000"},
		"b":{"vertical":true,"ratio":0.3333,"a":{"sid":"bb2200000000"},"b":{"sid":"cc3300000000"}}}},
	{"root":{"ratio":0.5,"a":{"sid":"dd4400000000"},"b":{"anim":"helix"}}}]}`

var testSessions = []rex.SessionInfo{
	{ID: "aa1100000000", Program: "claude"},
	{ID: "bb2200000000", Program: "zsh", Idle: true},
	{ID: "cc3300000000", Program: "codex"},
	{ID: "dd4400000000", Program: "codex"},
	{ID: "ab9900000000", Program: "lazygit"}, // in no tab yet
	{ID: "ee5500000000", Program: "zsh", Exited: true},
}

func TestNeighbors(t *testing.T) {
	pl := parseLayout([]byte(testLayout), nil)
	for _, tc := range []struct{ self, dir, want string }{
		{"aa1100000000", "right", "cc3300000000"}, // it shares more of aa11's side
		{"aa1100000000", "left", ""},
		{"aa1100000000", "down", ""},
		{"bb2200000000", "left", "aa1100000000"},
		{"bb2200000000", "down", "cc3300000000"},
		{"cc3300000000", "up", "bb2200000000"},
		{"cc3300000000", "left", "aa1100000000"},
		{"dd4400000000", "right", ""}, // an animation has no session
		{"zz", "left", ""},
	} {
		got, _ := pl.neighbor(tc.self, tc.dir)
		if got != tc.want {
			t.Errorf("%s of %s: %q, want %q", tc.dir, tc.self, got, tc.want)
		}
	}
	if w := pl.where("bb2200000000", "aa1100000000"); w != "left" {
		t.Errorf("where %q", w)
	}
	if p := pl.panes["dd4400000000"]; p.tab != 2 || pl.names[1] != "work" || pl.active != 1 {
		t.Errorf("tabs %+v %v", p, pl.names)
	}
}

func TestResolvePane(t *testing.T) {
	pl := parseLayout([]byte(testLayout), nil)
	for _, tc := range []struct{ ref, self, want, err string }{
		{".", "bb2200000000", "bb2200000000", ""},
		{".", "", "", "not one of Lex's"},
		{"RIGHT", "aa1100000000", "cc3300000000", ""},
		{"up", "bb2200000000", "", "no pane above"},
		{"left", "", "", "not one of Lex's"},
		{"left", "ab9900000000", "", "not in the window's layout"},
		// The nearest Codex: in this tab, then in the tab next to it.
		{"codex", "bb2200000000", "cc3300000000", ""},
		{"Codex", "dd4400000000", "cc3300000000", ""}, // not itself, while another runs it
		{"codex", "", "cc3300000000", ""},             // from the tab that shows
		{"codex", "cc3300000000", "dd4400000000", ""},
		{"Claude Code", "bb2200000000", "aa1100000000", ""},
		{"claude-code", "", "aa1100000000", ""},
		{"git-changes", "", "ab9900000000", ""},
		{"zsh", "", "bb2200000000", ""}, // ee55's program exited
		{"dd4400000000", "", "dd4400000000", ""},
		{"cc33", "", "cc3300000000", ""},
		{"a", "", "", "more than one"},
		{"vim", "", "", "no pane"},
		{"", "", "", "no pane"},
	} {
		got, err := resolvePane(tc.ref, tc.self, testSessions, pl)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%q from %q: %q %v, want an error of %q", tc.ref, tc.self, got, err, tc.err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%q from %q: %q %v, want %q", tc.ref, tc.self, got, err, tc.want)
		}
	}
}

func TestProgramLabel(t *testing.T) {
	for prog, want := range map[string]string{"claude": "Claude Code (claude)", "codex": "Codex", "zsh": "zsh", "lazygit": "Git Changes (lazygit)"} {
		if got := programLabel(rex.SessionInfo{Program: prog}); got != want {
			t.Errorf("%s: %q, want %q", prog, got, want)
		}
	}
}

// Typing and closing take a program for one of this tab's panes only, and
// tell the IDs of the others.
func TestResolveTarget(t *testing.T) {
	pl := parseLayout([]byte(testLayout), nil)
	sessions := slices.Clone(testSessions)
	sessions[3].Dir = "/src/other\n  ffff  tab 1"
	for _, tc := range []struct{ ref, self, want, err string }{
		{"codex", "aa1100000000", "cc3300000000", ""}, // this tab's
		{"Claude Code", "bb2200000000", "aa1100000000", ""},
		{"codex", "cc3300000000", "", "dd4400000000  tab 2  /src/other?  ffff  tab 1"},
		{"claude", "dd4400000000", "", "aa1100000000  tab 1 work"},
		{"claude", "aa1100000000", "", "only this pane runs claude"},
		{"git-changes", "aa1100000000", "", "ab9900000000  in no tab yet"},
		{"claude", "ab9900000000", "aa1100000000", ""}, // a pane in no tab yet, and the one that runs it
		{"codex", "ab9900000000", "", "more than one pane runs codex"},
		// From outside Lex: the tab that shows, then the one that runs it.
		{"codex", "", "cc3300000000", ""},
		{"lazygit", "", "ab9900000000", ""},
		// What names one pane does so anywhere.
		{"dd4400000000", "aa1100000000", "dd4400000000", ""},
		{"dd44", "aa1100000000", "dd4400000000", ""},
		{"right", "aa1100000000", "cc3300000000", ""},
		{".", "aa1100000000", "aa1100000000", ""},
		{"vim", "aa1100000000", "", "no pane"},
	} {
		got, err := resolveTarget(tc.ref, tc.self, sessions, pl)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%q from %q: %q %v, want an error of %q", tc.ref, tc.self, got, err, tc.err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%q from %q: %q %v, want %q", tc.ref, tc.self, got, err, tc.want)
		}
	}
}
