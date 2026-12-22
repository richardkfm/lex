package main

import (
	_ "embed"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// Lex teaches Codex its command line, with the setting CodexAgents: a part
// of Codex's AGENTS.md, which Codex reads in every session, between two
// lines that mark it as Lex's (codexStart, codexEnd). Lex adds the part
// after the user's own text, writes it again as it starts, so that it
// follows Lex's updates, and takes it out as the setting is turned off.
// The rest of the file stays as it is.

//go:embed agents/codex/AGENTS.md
var codexText string

// The lines around Lex's part of AGENTS.md. Lex finds its part by the
// start of codexStart, so that a later Lex may say more in it.
const (
	codexStartMark = "<!-- lex-panes: start"
	codexStart     = codexStartMark + ". Written by Lex (Settings, General: Codex instructions): Lex keeps this part up to date, and removes it when the setting is turned off. -->"
	codexEnd       = "<!-- lex-panes: end -->"
)

// codexAgentsPath is Codex's AGENTS.md: in ~/.codex, or in the directory
// CODEX_HOME names.
func codexAgentsPath() (string, error) {
	base := os.Getenv("CODEX_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".codex")
	}
	return filepath.Join(base, "AGENTS.md"), nil
}

// errCodexUnended is the error for Lex's start line in AGENTS.md without
// its end, which Lex does not guess.
var errCodexUnended = errors.New("AGENTS.md has the line that starts Lex's part, but not the one that ends it: Lex leaves the file as it is")

// codexBlock is Lex's part of AGENTS.md, with its lines around it.
func codexBlock() string {
	return codexStart + "\n" + strings.TrimRight(codexText, "\n") + "\n" + codexEnd + "\n"
}

// codexPart returns where Lex's part is in text: from i to j, with the
// line break that ends it. ok is false when text has none.
func codexPart(text string) (i, j int, ok bool, err error) {
	i = strings.Index(text, codexStartMark)
	if i < 0 {
		return 0, 0, false, nil
	}
	e := strings.Index(text[i:], codexEnd)
	if e < 0 {
		return 0, 0, false, errCodexUnended
	}
	j = i + e + len(codexEnd)
	if strings.HasPrefix(text[j:], "\r\n") {
		j += 2
	} else if strings.HasPrefix(text[j:], "\n") {
		j++
	}
	return i, j, true, nil
}

// withCodexBlock returns text with Lex's part as this Lex writes it: in
// place of the one there, or after the text, a blank line between them.
func withCodexBlock(text string) (string, error) {
	i, j, ok, err := codexPart(text)
	if err != nil {
		return "", err
	}
	if ok {
		return text[:i] + codexBlock() + text[j:], nil
	}
	switch {
	case strings.TrimSpace(text) == "":
		return codexBlock(), nil
	case strings.HasSuffix(text, "\n\n"):
	case strings.HasSuffix(text, "\n"):
		text += "\n"
	default:
		text += "\n\n"
	}
	return text + codexBlock(), nil
}

// withoutCodexBlock returns text without Lex's part, and without the
// blank line withCodexBlock put before it.
func withoutCodexBlock(text string) (string, error) {
	i, j, ok, err := codexPart(text)
	if err != nil || !ok {
		return text, err
	}
	before, after := text[:i], text[j:]
	if strings.HasSuffix(before, "\n\n") {
		before = before[:len(before)-1]
	} else if strings.HasSuffix(before, "\r\n\r\n") {
		before = before[:len(before)-2]
	}
	return before + after, nil
}

// installCodexBlock writes Lex's part into the AGENTS.md at path, unless
// it is there already as Lex would write it.
func installCodexBlock(path string) error {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	text, err := withCodexBlock(string(b))
	if err != nil || text == string(b) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return replaceFile(path, []byte(text), 0o644)
}

// removeCodexBlock takes Lex's part out of the AGENTS.md at path, and
// removes the file when nothing else was in it.
func removeCodexBlock(path string) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	text, err := withoutCodexBlock(string(b))
	if err != nil || text == string(b) {
		return err
	}
	if strings.TrimSpace(text) == "" {
		return os.Remove(path)
	}
	return replaceFile(path, []byte(text), 0o644)
}

// replaceFile replaces the file at path with b, at once, so that a write
// cut short leaves the one it was, with the permissions it had, or mode for
// a new one. A link stays a link, as dotfiles keep AGENTS.md:
// the file it leads to changes, or is made.
func replaceFile(path string, b []byte, mode os.FileMode) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	} else if to, err := os.Readlink(path); err == nil {
		if !filepath.IsAbs(to) {
			to = filepath.Join(filepath.Dir(path), to)
		}
		path = to
	}
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	tmp := path + ".lex.tmp"
	err := os.WriteFile(tmp, b, mode)
	if err == nil {
		err = os.Chmod(tmp, mode) // which the umask took from
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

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
	path, err := codexAgentsPath()
	if err != nil {
		return err
	}
	if on {
		return installCodexBlock(path)
	}
	return removeCodexBlock(path)
}
