package main

import (
	"bytes"
	_ "embed"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
)

// Lex teaches Claude Code its command line, with the setting AgentSkill:
// a skill in Claude Code's skills directory, lex-panes, which tells an
// agent in a pane how to list the panes and send to one, as "send it to
// the pane on the right" asks. Lex writes the skill as the setting is
// turned on and again as it starts, so that it follows Lex's updates, and
// removes it as the setting is turned off. It leaves alone a file there
// that it did not write (agentSkillMark).

//go:embed agents/lex-panes/SKILL.md
var agentSkill []byte

// agentSkillMark is in the skill Lex writes, and tells it from one the
// user wrote in its place.
const agentSkillMark = "<!-- Written by Lex"

// agentSkillDir is the skill's directory: lex-panes in the skills of
// Claude Code's directory, ~/.claude or the one CLAUDE_CONFIG_DIR names.
func agentSkillDir() (string, error) {
	base := os.Getenv("CLAUDE_CONFIG_DIR")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".claude")
	}
	return filepath.Join(base, "skills", "lex-panes"), nil
}

// errForeignSkill is the error for a SKILL.md in the skill's place that
// Lex did not write.
var errForeignSkill = errors.New("a lex-panes skill that Lex did not write is there: Lex leaves it as it is")

// installAgentSkill writes the skill into dir, unless it is there already
// as Lex would write it.
func installAgentSkill(dir string) error {
	path := filepath.Join(dir, "SKILL.md")
	b, err := os.ReadFile(path)
	switch {
	case err == nil && bytes.Equal(b, agentSkill):
		return nil
	case err == nil && !bytes.Contains(b, []byte(agentSkillMark)):
		return errForeignSkill
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, agentSkill, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// removeAgentSkill removes the skill Lex wrote into dir, and dir once it
// is empty.
func removeAgentSkill(dir string) error {
	path := filepath.Join(dir, "SKILL.md")
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !bytes.Contains(b, []byte(agentSkillMark)) {
		return errForeignSkill
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	os.Remove(dir) // only when empty: the user's own files there stay
	return nil
}

// syncAgentSkill installs the skill, or removes it, as on says.
func syncAgentSkill(on bool) error {
	dir, err := agentSkillDir()
	if err != nil {
		return err
	}
	if on {
		return installAgentSkill(dir)
	}
	return removeAgentSkill(dir)
}

// refreshAgentSkill writes the skill again as Lex starts, when the
// setting is on, so that an update of Lex updates it too.
func refreshAgentSkill() {
	if !prefs.AgentSkill {
		return
	}
	go func() {
		if err := syncAgentSkill(true); err != nil {
			log.Printf("the Claude Code skill: %v", err)
		}
	}()
}
