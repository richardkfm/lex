package main

import (
	"testing"

	"lex/internal/cli"
)

// The command line names programs as the app does, in lex-server too,
// from a table of its own.
func TestCLIProgramNames(t *testing.T) {
	names := []string{"Claude", "-zsh", "/usr/bin/python3", "nonesuch"}
	for k := range programs {
		names = append(names, k)
	}
	for k := range shells {
		names = append(names, k)
	}
	for _, n := range names {
		if got, want := cli.ProgramName(n), programOf(n).Name; got != want {
			t.Errorf("%q: the command line says %q, the app %q", n, got, want)
		}
	}
}

// The palette finds the letters typed in order, those beyond ASCII too.
func TestFuzzy(t *testing.T) {
	for _, tc := range []struct {
		s, q string
		want bool
	}{
		{"split right", "spr", true}, {"split right", "rs", false},
		{"büro über", "bü", true}, {"büro über", "büü", true}, {"šum", "a", false},
	} {
		if got := fuzzy(tc.s, tc.q); got != tc.want {
			t.Errorf("fuzzy(%q, %q) = %v", tc.s, tc.q, got)
		}
	}
}
