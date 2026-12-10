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
