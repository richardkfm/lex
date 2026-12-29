package main

import (
	"os"
	"testing"

	"lex/internal/remote"
)

// remoteDir is where the tests of hosts keep what they build once, if they
// ran.
var remoteDir string

// TestMain answers for ssh when the tests run this binary as its askpass
// program, as Lex does.
func TestMain(m *testing.M) {
	remote.AskpassMain()
	code := m.Run()
	if remoteDir != "" {
		os.RemoveAll(remoteDir)
	}
	os.Exit(code)
}
