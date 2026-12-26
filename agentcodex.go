package main

import (
	_ "embed"
	"log"
	"os"
	"path/filepath"
	"strings"

	"lex/internal/rex"
)

// Lex teaches Codex its command line, with the setting CodexAgents: a part
// of Codex's AGENTS.md, which Codex reads in every session, between two
// lines that mark it as Lex's (codexStart, CodexEnd). Lex adds the part
// after the user's own text, writes it again as it starts, so that it
// follows Lex's updates, and takes it out as the setting is turned off.
// The rest of the file stays as it is.

//go:embed agents/codex/AGENTS.md
var codexText string

// codexStart is the line that starts Lex's part of AGENTS.md; the rest of
// how it is written is in internal/rex/codex.go, as other machines get it
// too (hostskill.go).
const codexStart = rex.CodexStartMark + ". Written by Lex (Settings, General: Codex instructions, or for a remote machine its host chip): Lex keeps this part up to date, and removes it when it is turned off there. -->"

// codexBlock is Lex's part of AGENTS.md, with its lines around it.
func codexBlock() string {
	return codexStart + "\n" + strings.TrimRight(codexText, "\n") + "\n" + rex.CodexEnd + "\n"
}

// replaceFile replaces the file at path at once.
var replaceFile = rex.ReplaceFile

// keepDamaged keeps a copy of a file of Lex's that is not the JSON it
// should be, which the next change would replace.
func keepDamaged(path string, b []byte, err error) {
	log.Printf("%s is damaged, a copy is in %s.bad: %v", path, filepath.Base(path), err)
	if err := os.WriteFile(path+".bad", b, 0o600); err != nil {
		log.Print(err)
	}
}

// syncCodexBlock installs Lex's part of AGENTS.md, or takes it out, as on
// says.
func syncCodexBlock(on bool) error {
	path, err := rex.CodexAgentsPath()
	if err != nil {
		return err
	}
	if on {
		return rex.InstallCodexBlock(path, codexBlock())
	}
	return rex.RemoveCodexBlock(path)
}
