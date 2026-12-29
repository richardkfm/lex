package rex

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Lex's part of Codex's AGENTS.md, between two lines that mark it: the app
// writes it on its own machine, and has the session server write it on
// another (skill.go). The rest of the file stays as it is.

// The lines around Lex's part of AGENTS.md. Lex finds its part by the
// start of the first, so that a later Lex may say more in it.
const (
	CodexStartMark = "<!-- lex-panes: start"
	CodexEnd       = "<!-- lex-panes: end -->"
)

// CodexAgentsPath is Codex's AGENTS.md: in ~/.codex, or in the directory
// CODEX_HOME names.
func CodexAgentsPath() (string, error) {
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

// ErrCodexUnended is the error for Lex's start line in AGENTS.md without
// its end, which Lex does not guess.
var ErrCodexUnended = errors.New("AGENTS.md has the line that starts Lex's part, but not the one that ends it: Lex leaves the file as it is")

// codexPart returns where Lex's part is in text: from i to j, with the
// line break that ends it. ok is false when text has none.
func codexPart(text string) (i, j int, ok bool, err error) {
	i = strings.Index(text, CodexStartMark)
	if i < 0 {
		return 0, 0, false, nil
	}
	e := strings.Index(text[i:], CodexEnd)
	if e < 0 {
		return 0, 0, false, ErrCodexUnended
	}
	j = i + e + len(CodexEnd)
	if strings.HasPrefix(text[j:], "\r\n") {
		j += 2
	} else if strings.HasPrefix(text[j:], "\n") {
		j++
	}
	return i, j, true, nil
}

// WithCodexBlock returns text with block as Lex's part: in
// place of the one there, or after the text, a blank line between them.
func WithCodexBlock(text, block string) (string, error) {
	i, j, ok, err := codexPart(text)
	if err != nil {
		return "", err
	}
	if ok {
		return text[:i] + block + text[j:], nil
	}
	switch {
	case strings.TrimSpace(text) == "":
		return block, nil
	case strings.HasSuffix(text, "\n\n"):
	case strings.HasSuffix(text, "\n"):
		text += "\n"
	default:
		text += "\n\n"
	}
	return text + block, nil
}

// WithoutCodexBlock returns text without Lex's part, and without the
// blank line WithCodexBlock put before it.
func WithoutCodexBlock(text string) (string, error) {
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

// InstallCodexBlock writes block, Lex's part, into the AGENTS.md at path,
// unless it is there already.
func InstallCodexBlock(path, block string) error {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	text, err := WithCodexBlock(string(b), block)
	if err != nil || text == string(b) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return ReplaceFile(path, []byte(text), 0o644)
}

// RemoveCodexBlock takes Lex's part out of the AGENTS.md at path, and
// removes the file when nothing else was in it.
func RemoveCodexBlock(path string) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	text, err := WithoutCodexBlock(string(b))
	if err != nil || text == string(b) {
		return err
	}
	if strings.TrimSpace(text) == "" {
		return os.Remove(path)
	}
	return ReplaceFile(path, []byte(text), 0o644)
}

// ReplaceFile replaces the file at path with b, at once, so that a write
// cut short leaves the one it was, with the permissions it had, or mode for
// a new one. A link stays a link, as dotfiles keep AGENTS.md:
// the file it leads to changes, or is made.
func ReplaceFile(path string, b []byte, mode os.FileMode) error {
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
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// writeOver writes a file of Lex's own at once, so that a write cut short
// leaves the one it was. Unlike ReplaceFile, it follows no link and gives
// the file mode.
func writeOver(path string, b []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	err := os.WriteFile(tmp, b, mode)
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}
