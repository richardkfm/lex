package main

import (
	_ "embed"
	"log"
	"sync"
	"sync/atomic"

	"lex/internal/rex"
)

// Lex teaches Claude Code its command line, with the setting AgentSkill:
// a skill in Claude Code's skills directory, lex-panes, which tells an
// agent in a pane how to list the panes and send to one, as "send it to
// the pane on the right" asks. Lex writes the skill as the setting is
// turned on and again as it starts, so that it follows Lex's updates, and
// removes it as the setting is turned off. It leaves alone a file there
// that it did not write. The setting SharedSkill does the same for the
// agents that share ~/.agents/skills. How the skill is written is in
// internal/rex/skill.go, as other machines get it too (hostskill.go).

//go:embed agents/lex-panes/SKILL.md
var agentSkill []byte

// agentGuide is what Lex writes to teach an agent its command line, as a
// switch in the settings asks: the skill, or the Codex part of
// AGENTS.md (agentcodex.go). Its work runs away from the UI, one install
// or removal at a time, after what the switch asked for last, so that
// turning it on and off quickly leaves it as the switch was last.
type agentGuide struct {
	what  string // in messages: "the skill"
	apply func(on bool) error

	mu sync.Mutex
	on atomic.Bool
}

var (
	claudeGuide = &agentGuide{what: "the skill", apply: func(on bool) error { return syncSkill(rex.ClaudeSkillDir, on) }}
	sharedGuide = &agentGuide{what: "the skill", apply: func(on bool) error { return syncSkill(rex.SharedSkillDir, on) }}
	codexGuide  = &agentGuide{what: "the Codex instructions", apply: syncCodexBlock}
)

// switchTo installs the guide, or removes it, as on says, and then calls
// done with why it could not, or "".
func (g *agentGuide) switchTo(on bool, done func(msg string)) {
	g.on.Store(on)
	go func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		on := g.on.Load()
		msg := ""
		if err := g.apply(on); err != nil {
			msg = "Lex could not " + map[bool]string{true: "install", false: "remove"}[on] + " " + g.what + ": " + err.Error()
		}
		done(msg)
	}()
}

// syncSkill installs the skill in a place, or removes it, as on says.
func syncSkill(place func() (string, error), on bool) error {
	dir, err := place()
	if err != nil {
		return err
	}
	if on {
		return rex.InstallSkill(dir, agentSkill)
	}
	return rex.RemoveSkill(dir)
}

// refreshAgentGuides writes the guides the settings turned on again as
// Lex starts, so that an update of Lex updates them too.
func refreshAgentGuides() {
	logErr := func(msg string) {
		if msg != "" {
			log.Print(msg)
		}
	}
	if prefs.AgentSkill {
		claudeGuide.switchTo(true, logErr)
	}
	if prefs.SharedSkill {
		sharedGuide.switchTo(true, logErr)
	}
	if prefs.CodexAgents {
		codexGuide.switchTo(true, logErr)
	}
}
