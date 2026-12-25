//go:build darwin || linux

package rex

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The skill goes where the agents of a machine read it, over none the
// user wrote, and leaves with nothing left behind.
func TestSkill(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	c := sendServer(t)
	text := []byte("---\nname: lex-panes\n---\n" + skillMark + " -->\n")
	block := CodexStartMark + " -->\nhow\n" + CodexEnd + "\n"
	all := &Teaching{Skill: text, Codex: block}
	agentsMD := filepath.Join(home, ".codex/AGENTS.md")
	claude, shared := filepath.Join(home, ".claude/skills/lex-panes"), filepath.Join(home, ".agents/skills/lex-panes")
	has := func(dir string) bool {
		b, _ := os.ReadFile(filepath.Join(dir, "SKILL.md"))
		return string(b) == string(text)
	}

	if in, err := c.Skill(); err != nil || len(in.Agents) != 0 || in.Installed {
		t.Fatalf("an empty machine: %+v %v", in, err)
	}
	if err := c.Teach(all); err != nil || has(claude) || has(shared) {
		t.Errorf("installed for no agent: %v", err)
	}
	for _, dir := range []string{".config/opencode", ".local/share/opencode", ".codex"} {
		os.MkdirAll(filepath.Join(home, dir), 0o755)
	}
	if in, _ := c.Skill(); !slices.Equal(in.Agents, []string{"Codex", "OpenCode"}) {
		t.Errorf("agents %q", in.Agents)
	}
	os.WriteFile(agentsMD, []byte("# Mine\n"), 0o644)
	if err := c.Teach(all); err != nil || has(claude) || !has(shared) {
		t.Errorf("without Claude Code: %v", err)
	}
	if b, _ := os.ReadFile(agentsMD); string(b) != "# Mine\n\n"+block {
		t.Errorf("Codex's AGENTS.md: %q", b)
	}
	os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	if err := c.Teach(all); err != nil || !has(claude) {
		t.Errorf("with it: %v", err)
	}
	if in, _ := c.Skill(); !in.Installed || in.Agents[0] != "Claude Code" {
		t.Errorf("installed: %+v", in)
	}
	if err := c.Teach(nil); err != nil {
		t.Error(err)
	}
	if b, _ := os.ReadFile(agentsMD); string(b) != "# Mine\n" {
		t.Errorf("Codex's AGENTS.md after: %q", b)
	}
	for _, dir := range []string{claude, shared} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s stays: %v", dir, err)
		}
	}

	// The user's own stays, and the other place still gets Lex's.
	os.MkdirAll(claude, 0o755)
	mine := filepath.Join(claude, "SKILL.md")
	os.WriteFile(mine, []byte("mine"), 0o644)
	if err := c.Teach(all); err == nil || !has(shared) {
		t.Errorf("beside the user's: %v", err)
	}
	if err := c.Teach(nil); err != nil {
		t.Errorf("removing beside the user's: %v", err)
	}
	if b, _ := os.ReadFile(mine); string(b) != "mine" {
		t.Errorf("the user's became %q", b)
	}
	if err := c.Teach(&Teaching{Skill: []byte("anything")}); err == nil {
		t.Error("it took what is not Lex's skill")
	}
}
