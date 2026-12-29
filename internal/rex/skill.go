package rex

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The skill that teaches agents the lex command (agents/lex-panes): the
// app installs it on its own machine as the settings ask, and has the
// session server install it on another once the user said yes there. The
// text comes from the app.

// skillMark is in the skill Lex writes, and tells it from one the user
// wrote in its place.
const skillMark = "<!-- Written by Lex"

// ErrForeignSkill is the error for a SKILL.md in the skill's place that
// Lex did not write.
var ErrForeignSkill = errors.New("a lex-panes skill that Lex did not write is there: Lex leaves it as it is")

// ErrNoSkill is the error of a server of a Lex before skills.
var ErrNoSkill = errors.New("the session server is of an older Lex, which installs no skills")

// SkillInfo is what a machine has of agents and of the skill.
type SkillInfo struct {
	// Agents are the names of the agents that ran there.
	Agents []string `json:"agents,omitempty"`
	// Installed tells that Lex's skill, or its part for Codex, is there.
	Installed bool `json:"installed,omitempty"`
}

// ClaudeSkillDir is the skill's directory for Claude Code: lex-panes in
// the skills of ~/.claude, or of the directory CLAUDE_CONFIG_DIR names.
func ClaudeSkillDir() (string, error) {
	if base := os.Getenv("CLAUDE_CONFIG_DIR"); base != "" {
		return filepath.Join(base, "skills", "lex-panes"), nil
	}
	return homePath(".claude/skills/lex-panes")
}

// SharedSkillDir is the skill's directory for the agents that share
// ~/.agents/skills, as OpenCode, Gemini CLI and Copilot CLI do.
func SharedSkillDir() (string, error) { return homePath(".agents/skills/lex-panes") }

func homePath(path string) (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, filepath.FromSlash(path)), err
}

// InstallSkill writes the skill text into dir, unless it is there already.
func InstallSkill(dir string, text []byte) error {
	path := filepath.Join(dir, "SKILL.md")
	b, err := os.ReadFile(path)
	switch {
	case err == nil && bytes.Equal(b, text):
		return nil
	case err == nil && !bytes.Contains(b, []byte(skillMark)):
		return ErrForeignSkill
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return err // it cannot tell whose it is
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return writeOver(path, text, 0o644)
}

// RemoveSkill removes the skill Lex wrote into dir, and dir once it is
// empty.
func RemoveSkill(dir string) error {
	path := filepath.Join(dir, "SKILL.md")
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !bytes.Contains(b, []byte(skillMark)) {
		return ErrForeignSkill
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	os.Remove(dir) // only when empty: the user's own files there stay
	return nil
}

// agentTraces are directories that agents make in the home directory as
// they run, which tell that they are used on a machine.
var agentTraces = []struct{ name, path string }{
	{"OpenCode", ".config/opencode"},
	{"OpenCode", ".local/share/opencode"},
	{"Gemini CLI", ".gemini"},
	{"Copilot CLI", ".copilot"},
}

// Teaching is what teaches agents the lex command: Skill for Claude Code
// and those that share ~/.agents/skills, and Codex, Lex's part of its
// AGENTS.md. Codex reads that in every session, where of a skill it may
// see no more than the name.
type Teaching struct {
	Skill []byte `json:"skill"`
	Codex string `json:"codex"`
}

// place is where a kind of agents reads what teaches them.
type place struct {
	agents    []string // of them, those used on this machine
	installed bool
	install   func(t Teaching) error
	remove    func() error
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

func places() ([]place, error) {
	claude, err1 := ClaudeSkillDir()
	shared, err2 := SharedSkillDir()
	codex, err3 := CodexAgentsPath()
	if err := errors.Join(err1, err2, err3); err != nil {
		return nil, err
	}
	holds := func(path, mark string) bool {
		b, _ := os.ReadFile(path)
		return bytes.Contains(b, []byte(mark))
	}
	skill := func(dir string) place {
		return place{
			installed: holds(filepath.Join(dir, "SKILL.md"), skillMark),
			install:   func(t Teaching) error { return InstallSkill(dir, t.Skill) },
			remove: func() error {
				if err := RemoveSkill(dir); !errors.Is(err, ErrForeignSkill) {
					return err
				}
				return nil // one the user wrote was never Lex's to remove
			},
		}
	}
	c, x, s := skill(claude), place{
		installed: holds(codex, CodexStartMark),
		install:   func(t Teaching) error { return InstallCodexBlock(codex, t.Codex) },
		remove:    func() error { return RemoveCodexBlock(codex) },
	}, skill(shared)
	if isDir(filepath.Dir(filepath.Dir(claude))) {
		c.agents = []string{"Claude Code"}
	}
	if isDir(filepath.Dir(codex)) {
		x.agents = []string{"Codex"}
	}
	for _, t := range agentTraces {
		if path, err := homePath(t.path); err == nil && isDir(path) && !slices.Contains(s.agents, t.name) {
			s.agents = append(s.agents, t.name)
		}
	}
	return []place{c, x, s}, nil
}

func skillInfo() (in SkillInfo, err error) {
	ps, err := places()
	for _, p := range ps {
		in.Agents = append(in.Agents, p.agents...)
		in.Installed = in.Installed || p.installed
	}
	return in, err
}

// teach installs t for the agents used on this machine, or for nil
// removes it from wherever Lex put it.
func teach(t *Teaching) error {
	if t != nil && (!bytes.Contains(t.Skill, []byte(skillMark)) || !strings.HasPrefix(t.Codex, CodexStartMark)) {
		return errors.New("that is not Lex's skill")
	}
	ps, err := places()
	errs := []error{err}
	for _, p := range ps {
		if t == nil {
			errs = append(errs, p.remove())
		} else if len(p.agents) > 0 {
			errs = append(errs, p.install(*t))
		}
	}
	return errors.Join(errs...)
}

// Skill returns what the server's machine has of agents and of the skill.
func (c *Client) Skill() (in SkillInfo, err error) {
	err = c.call(Request{Op: "skill"}, &in)
	return in, olderServer(err, ErrNoSkill)
}

// Teach installs t for the agents of the server's machine, or for nil
// removes it.
func (c *Client) Teach(t *Teaching) error {
	return olderServer(c.call(Request{Op: "teach", Teaching: t}, nil), ErrNoSkill)
}
