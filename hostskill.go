package main

// The skill on other machines: agents there learn the lex command from it
// too. Lex asks once for each machine before it writes anything there,
// keeps the skill up to date after a yes, and removes it from the host
// chip's popover or the palette.

import (
	"errors"
	"log"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lex/internal/rex"
)

// teaching is what this Lex teaches agents on another machine.
func teaching() *rex.Teaching {
	return &rex.Teaching{Skill: agentSkill, Codex: codexBlock()}
}

// checkSkill asks a host that can be used what agents it has, once for
// each connection made: it offers them the skill, or updates it where the
// user said yes.
func (a *App) checkSkill(hc *hostConn) {
	if hc.skillAsked {
		return
	}
	hc.skillAsked = true
	c := hc.client
	yes, answered := hostsFile().Skill[hc.name]
	hc.busy++
	go func() {
		in, err := c.Skill()
		if err == nil && yes {
			// What fails is for the log: the user did not just ask.
			if err := c.Teach(teaching()); err != nil {
				log.Printf("%s: the skill: %v", hc.name, err)
			}
			in, err = c.Skill()
		}
		a.update(func() {
			hc.busy--
			switch {
			case err == nil:
				hc.skill = &in
				// One that another computer's Lex put there stays its.
				hc.offerSkill = !answered && !in.Installed && len(in.Agents) > 0
			case !errors.Is(err, rex.ErrNoSkill):
				hc.skillAsked = false // the link was lost: again as it is back
			}
			a.releaseHosts()
			a.touch()
		})
	}()
}

// skillOffer is the active tab's host, when Lex offers to teach its agents.
func (a *App) skillOffer() string {
	t := a.tab()
	if t == nil || t.Host == "" {
		return ""
	}
	if hc := a.hosts[t.Host]; hc != nil && hc.offerSkill && hc.usable() {
		return t.Host
	}
	return ""
}

// skillBanner asks whether to teach the agents of the active tab's host.
func (a *App) skillBanner() {
	host := func() string { a.watch(); return a.skillOffer() }
	a.offerBanner(func() string {
		var agents []string
		if hc := a.hosts[host()]; hc != nil && hc.skill != nil {
			agents = hc.skill.Agents
		}
		what := "a skill there, lex-panes,"
		if slices.Equal(agents, []string{"Codex"}) {
			what = "a marked part to ~/.codex/AGENTS.md there"
		} else if slices.Contains(agents, "Codex") {
			what = "a skill there, lex-panes, and a marked part to ~/.codex/AGENTS.md,"
		}
		return "Teach " + listWords(agents) + " on " + host() + " to work with other panes? Lex adds " + what + " and keeps it up to date."
	}, func() {
		a.textButton("Install").OnClick(a.act(func() { a.setSkill(host(), true) }))
		a.textButton("Don't Install").OnClick(a.act(func() { a.declineSkill(host()) }))
		a.iconButton("window-close", "Not Now", 22, 14).OnClick(a.act(func() {
			if hc := a.hosts[host()]; hc != nil {
				hc.offerSkill = false
			}
		}))
	})
}

// listWords joins words as a sentence does: "a, b and c".
func listWords(words []string) string {
	if n := len(words); n > 1 {
		return strings.Join(words[:n-1], ", ") + " and " + words[n-1]
	}
	return strings.Join(words, "")
}

// setSkill installs the skill on a host, or removes it, and remembers
// that as the answer for the host.
func (a *App) setSkill(name string, on bool) {
	hc := a.hosts[name]
	if hc == nil || !hc.usable() {
		return
	}
	hc.offerSkill = false
	c := hc.client
	var text *rex.Teaching
	if on {
		text = teaching()
	}
	hc.busy++
	go func() {
		err := c.Teach(text)
		in, ierr := c.Skill()
		a.update(func() {
			hc.busy--
			if ierr == nil {
				hc.skill = &in
			}
			if err != nil {
				a.err = "Lex could not " + map[bool]string{true: "install", false: "remove"}[on] + " the skill on " + name + ": " + err.Error()
			} else {
				rememberSkill(name, on)
			}
			a.releaseHosts()
			a.touch()
		})
	}()
}

// declineSkill has Lex not offer the skill for a host again.
func (a *App) declineSkill(name string) {
	if hc := a.hosts[name]; hc != nil {
		hc.offerSkill = false
	}
	rememberSkill(name, false)
}

func rememberSkill(name string, yes bool) {
	editHostsFile(func(f *recentFile) bool {
		if was, ok := f.Skill[name]; ok && was == yes {
			return false
		}
		if f.Skill == nil {
			f.Skill = map[string]bool{}
		}
		f.Skill[name] = yes
		return true
	})
}

// skillRow is the skill's line in the host chip's popover.
func (a *App) skillRow(hc *hostConn) {
	installed := func() bool { a.watch(); return hc.skill != nil && hc.skill.Installed }
	ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text("Skill for agents").Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(func() s.Color { return a.k().text }))
			ui.Text(func() string {
				switch {
				case installed():
					return "Agents there know the lex command."
				case len(hc.skill.Agents) == 0:
					return "No agent Lex knows has run there yet."
				}
				return "Teaches " + listWords(hc.skill.Agents) + " to work with other panes."
			}).Style(s.FontSize(11.5), s.LineHeight(1.35), s.TextColor(func() s.Color { return a.k().textFaint }))
		})
		ui.Show(installed, func() {
			a.textButton("Remove Skill").OnClick(a.act(func() { a.setSkill(hc.name, false) }))
		})
		ui.Show(func() bool { return !installed() && len(hc.skill.Agents) > 0 }, func() {
			a.textButton("Install Skill").OnClick(a.act(func() { a.setSkill(hc.name, true) }))
		})
	})
}
