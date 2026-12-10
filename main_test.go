package main

import (
	"os"
	"testing"

	"lex/internal/remote"
)

// TestMain answers for ssh when the tests run this binary as its askpass
// program, as Lex does.
func TestMain(m *testing.M) {
	remote.AskpassMain()
	os.Exit(m.Run())
}
