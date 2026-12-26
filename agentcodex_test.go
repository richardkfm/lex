package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"lex/internal/cli"
	"lex/internal/rex"
)

// TestCodexBlock adds Lex's part to the user's text, updates it in place,
// and takes it out, leaving the text as it was.
func TestCodexBlock(t *testing.T) {
	block := codexBlock()
	old := rex.CodexStartMark + ". An earlier Lex. -->\nold\n" + rex.CodexEnd + "\n"
	for _, tc := range []struct{ name, in, with string }{
		{"no file", "", block},
		{"blank", "\n\n", block},
		{"text", "# Mine\n", "# Mine\n\n" + block},
		{"text without a newline", "# Mine", "# Mine\n\n" + block},
		{"text and a blank line", "# Mine\n\n", "# Mine\n\n" + block},
		{"an earlier part, after", "# Mine\n\n" + old, "# Mine\n\n" + block},
		{"an earlier part, between", "# Mine\n\n" + old + "\n# More\n", "# Mine\n\n" + block + "\n# More\n"},
	} {
		with, err := rex.WithCodexBlock(tc.in, codexBlock())
		if err != nil || with != tc.with {
			t.Errorf("%s: with %q, %v; want %q", tc.name, with, err, tc.with)
			continue
		}
		if again, _ := rex.WithCodexBlock(with, codexBlock()); again != with {
			t.Errorf("%s: again %q", tc.name, again)
		}
		without, err := rex.WithoutCodexBlock(with)
		want := tc.in
		switch tc.name {
		case "no file", "blank":
			want = ""
		case "text without a newline", "text and a blank line":
			// Lex does not keep how the text ended: with a newline.
			want = "# Mine\n"
		case "an earlier part, after":
			want = "# Mine\n"
		case "an earlier part, between":
			want = "# Mine\n\n# More\n"
		}
		if err != nil || without != want {
			t.Errorf("%s: without %q, %v; want %q", tc.name, without, err, want)
		}
	}
	unended := "# Mine\n\n" + rex.CodexStartMark + " -->\nhalf\n"
	if _, err := rex.WithCodexBlock(unended, codexBlock()); !errors.Is(err, rex.ErrCodexUnended) {
		t.Errorf("with, unended: %v", err)
	}
	if _, err := rex.WithoutCodexBlock(unended); !errors.Is(err, rex.ErrCodexUnended) {
		t.Errorf("without, unended: %v", err)
	}
}

// TestCodexFile installs Lex's part in AGENTS.md and takes it out: the
// user's text stays, and a file that held only Lex's part goes.
func TestCodexFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".codex")
	path := filepath.Join(dir, "AGENTS.md")
	if err := rex.InstallCodexBlock(path, codexBlock()); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != codexBlock() {
		t.Fatalf("AGENTS.md: %q", b)
	}
	if err := rex.RemoveCodexBlock(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("AGENTS.md of Lex's part alone stays: %v", err)
	}
	if err := rex.RemoveCodexBlock(path); err != nil {
		t.Errorf("removing it again: %v", err)
	}

	mine := "# My rules\n\nUse tabs.\n"
	os.WriteFile(path, []byte(mine), 0o600)
	if err := rex.InstallCodexBlock(path, codexBlock()); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(b), mine) || !strings.Contains(string(b), "lex send") {
		t.Errorf("AGENTS.md: %q", b)
	}
	if st, _ := os.Stat(path); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode().Perm())
	}
	if err := rex.RemoveCodexBlock(path); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != mine {
		t.Errorf("after: %q, want %q", b, mine)
	}
}

// TestCodexLink changes the file a linked AGENTS.md leads to, and keeps
// the link.
func TestCodexLink(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "dotfiles", "AGENTS.md")
	os.MkdirAll(filepath.Dir(real), 0o755)
	os.WriteFile(real, []byte("# Mine\n"), 0o644)
	path := filepath.Join(base, ".codex", "AGENTS.md")
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.Symlink(real, path); err != nil {
		t.Skip("no symbolic links:", err)
	}
	if err := rex.InstallCodexBlock(path, codexBlock()); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Lstat(path); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Errorf("not a link anymore: %v", err)
	}
	if b, _ := os.ReadFile(real); !strings.Contains(string(b), "lex send") {
		t.Errorf("the linked file: %q", b)
	}
}

// TestCodexAgentsPath follows CODEX_HOME, and ~/.codex without it.
func TestCodexAgentsPath(t *testing.T) {
	t.Setenv("CODEX_HOME", filepath.FromSlash("/c/codex"))
	if got, _ := rex.CodexAgentsPath(); got != filepath.FromSlash("/c/codex/AGENTS.md") {
		t.Errorf("with CODEX_HOME: %s", got)
	}
	t.Setenv("CODEX_HOME", "")
	home, _ := os.UserHomeDir()
	if got, _ := rex.CodexAgentsPath(); got != filepath.Join(home, ".codex", "AGENTS.md") {
		t.Errorf("without: %s", got)
	}
}

// TestCodexText names every command of the command line, and holds no
// line of Lex's own around it.
func TestCodexText(t *testing.T) {
	for _, c := range []string{"list", "send", "send-key", "capture", "split", "wait", "close"} {
		if !cli.Is(c) || !strings.Contains(codexText, "lex "+c+" ") {
			t.Errorf("the instructions do not show lex %s", c)
		}
	}
	if !strings.Contains(codexText, "lex help") {
		t.Error("no lex help")
	}
	if strings.Contains(codexText, rex.CodexStartMark) || strings.Contains(codexText, rex.CodexEnd) || strings.Contains(codexText, "\r") {
		t.Errorf("the text has Lex's lines or CRs")
	}
}

// TestCodexSetting turns the instructions on and off in the settings.
func TestCodexSetting(t *testing.T) {
	saved := prefs
	t.Cleanup(func() { prefs = saved })
	prefs = settings{FontSize: defaultFontSize}
	codex := t.TempDir()
	t.Setenv("CODEX_HOME", codex)
	path := filepath.Join(codex, "AGENTS.md")
	mine := "# Mine\n"
	os.WriteFile(path, []byte(mine), 0o644)
	a, tt := newTestApp(t)
	tt.Resize(1000, 1600)
	tt.Frame()
	click := clicker(t, tt)
	click("Settings")
	click("General")
	read := func() string { b, _ := os.ReadFile(path); return string(b) }
	click("Codex instructions")
	if !prefs.CodexAgents || prefs.AgentSkill {
		t.Fatalf("after the switch: %+v", prefs)
	}
	waitFor(t, tt, "the instructions installed", func() bool { return strings.Contains(read(), rex.CodexEnd) })
	click("Codex instructions")
	waitFor(t, tt, "the instructions removed", func() bool { return read() == mine })

	os.WriteFile(path, []byte(mine+"\n"+rex.CodexStartMark+" -->\nhalf\n"), 0o644)
	click("Codex instructions")
	waitFor(t, tt, "the error", func() bool { tt.Frame(); return strings.Contains(a.codexErr, "Lex leaves the file as it is") })
}
