package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"lex/internal/cli"
)

// TestAgentSkill installs the skill, again as Lex starts, and removes it,
// with the user's own files beside it, and leaves one Lex did not write.
func TestAgentSkill(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "skills", "lex-panes")
	path := filepath.Join(dir, "SKILL.md")
	if err := installAgentSkill(dir); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != string(agentSkill) {
		t.Fatalf("SKILL.md: %q, %v", b, err)
	}
	// An earlier Lex's skill is written over.
	os.WriteFile(path, []byte(agentSkillMark+" an earlier one -->\n"), 0o644)
	if err := installAgentSkill(dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != string(agentSkill) {
		t.Errorf("not updated: %q", b)
	}
	if err := removeAgentSkill(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the directory stays: %v", err)
	}
	if err := removeAgentSkill(dir); err != nil {
		t.Errorf("removing it again: %v", err)
	}

	// A file of the user's beside the skill stays, and its directory.
	installAgentSkill(dir)
	notes := filepath.Join(dir, "notes.md")
	os.WriteFile(notes, []byte("mine"), 0o644)
	if err := removeAgentSkill(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(notes); err != nil {
		t.Errorf("the user's file: %v", err)
	}

	// A skill Lex did not write stays as it is.
	os.WriteFile(path, []byte("my own lex-panes"), 0o644)
	for name, f := range map[string]func(string) error{"install": installAgentSkill, "remove": removeAgentSkill} {
		if err := f(dir); !errors.Is(err, errForeignSkill) {
			t.Errorf("%s over the user's skill: %v", name, err)
		}
		if b, _ := os.ReadFile(path); string(b) != "my own lex-panes" {
			t.Errorf("%s changed the user's skill: %q", name, b)
		}
	}
}

// TestAgentSkillDir follows CLAUDE_CONFIG_DIR, and ~/.claude without it.
func TestAgentSkillDir(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.FromSlash("/c/claude"))
	if got, _ := agentSkillDir(); got != filepath.FromSlash("/c/claude/skills/lex-panes") {
		t.Errorf("with CLAUDE_CONFIG_DIR: %s", got)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	home, _ := os.UserHomeDir()
	if got, _ := agentSkillDir(); got != filepath.Join(home, ".claude", "skills", "lex-panes") {
		t.Errorf("without: %s", got)
	}
}

// TestAgentSkillText: the skill is one Claude Code takes, by the name of
// its directory, marked as Lex's, and names every command of the command
// line.
func TestAgentSkillText(t *testing.T) {
	text := string(agentSkill)
	if !strings.HasPrefix(text, "---\nname: lex-panes\ndescription: ") || !strings.Contains(text, "\n---\n") {
		t.Errorf("front matter:\n%.200s", text)
	}
	if !strings.Contains(text, agentSkillMark) {
		t.Error("no mark")
	}
	for _, c := range []string{"list", "send", "send-key", "capture", "help"} {
		if c != "help" && !cli.Is(c) || c == "help" && !cli.IsHelp(c) {
			t.Errorf("%s is no command", c)
		}
		if !strings.Contains(text, "lex "+c+" ") && !strings.Contains(text, "lex "+c+"\n") && !strings.Contains(text, "lex "+c+"`") {
			t.Errorf("the skill does not show lex %s", c)
		}
	}
}

// TestAgentSkillSetting turns the skill on and off in the settings, and
// shows why Lex leaves one it did not write.
func TestAgentSkillSetting(t *testing.T) {
	saved := prefs
	t.Cleanup(func() { prefs = saved })
	prefs = settings{FontSize: defaultFontSize}
	claude := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	path := filepath.Join(claude, "skills", "lex-panes", "SKILL.md")
	a, tt := newTestApp(t)
	tt.Resize(1000, 1600)
	tt.Frame()
	click := clicker(t, tt)
	click("Settings")
	click("General")
	exists := func() bool { _, err := os.Stat(path); return err == nil }
	click("Claude Code skill")
	if !prefs.AgentSkill {
		t.Fatal("the switch did not turn the skill on")
	}
	waitFor(t, tt, "the skill installed", exists)
	click("Claude Code skill")
	// The removal ends with the skill's directory.
	waitFor(t, tt, "the skill removed", func() bool { _, err := os.Stat(filepath.Dir(path)); return os.IsNotExist(err) })

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("my own"), 0o644); err != nil {
		t.Fatal(err)
	}
	click("Claude Code skill")
	waitFor(t, tt, "the error", func() bool { tt.Frame(); return strings.Contains(a.skillErr, "Lex did not write") })
	if b, _ := os.ReadFile(path); string(b) != "my own" {
		t.Errorf("the user's skill became %q", b)
	}
}

// TestSwitchAgentSkill turns the skill on and off at once, many times:
// the skill ends as the last switch was.
func TestSwitchAgentGuide(t *testing.T) {
	claude := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	path := filepath.Join(claude, "skills", "lex-panes", "SKILL.md")
	for _, last := range []bool{true, false} {
		var wg sync.WaitGroup
		for i := range 20 {
			wg.Add(1)
			claudeGuide.switchTo((i%2 == 1) == last, func(string) { wg.Done() })
		}
		wg.Wait()
		if _, err := os.Stat(path); (err == nil) != last {
			t.Errorf("last switched %v: the skill is there %v", last, err == nil)
		}
	}
}
