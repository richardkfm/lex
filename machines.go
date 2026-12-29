package main

// Saved machines: the hosts the user named in the settings, each with a
// label, the ssh target Lex connects to, a color for its panes, the
// directory its tabs open in, and whether Lex opens a tab on it as it
// starts. The palette offers them first, and their label stands for the
// host wherever Lex names it. A tab runs on the ssh target, not on the
// machine: renaming one leaves its tabs as they are.

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type machine struct {
	Label string `json:"label"`
	Host  string `json:"host"`
	// Color is one of machineColors' ids: "" takes the tint of remote
	// panes.
	Color    string `json:"color,omitempty"`
	Dir      string `json:"dir,omitempty"`
	AtLaunch bool   `json:"atLaunch,omitempty"`
}

// machineColors are the colors a machine's panes can take: the theme's,
// so that they suit it, light or dark.
var machineColors = []struct{ id, label string }{
	{"", "Red"}, {"amber", "Amber"}, {"green", "Green"}, {"blue", "Blue"}, {"magenta", "Magenta"},
}

// machineColor is a machine's color in the theme.
func machineColor(k *colors, id string) s.Color {
	switch id {
	case "amber":
		return k.attention
	case "green":
		return k.busy
	case "blue":
		return k.blue
	case "magenta":
		return k.magenta
	}
	return tintColor(k, "remote")
}

// machine returns the saved machine whose ssh target is host, or nil.
func (st settings) machine(host string) *machine {
	if host == "" {
		return nil
	}
	for i := range st.Machines {
		if st.Machines[i].Host == host {
			return &st.Machines[i]
		}
	}
	return nil
}

// hostLabel is how Lex names a host: the label of its saved machine, or
// its ssh target.
func hostLabel(host string) string {
	if m := prefs.machine(host); m != nil && m.Label != "" {
		return m.Label
	}
	return host
}

// hostTint is the tint of a pane on a saved machine, whose label its
// header shows, in the machine's color; ok is false for a pane on no
// saved machine.
func hostTint(k *colors, host string) (t tint, ok bool) {
	m := prefs.machine(host)
	if m == nil {
		return tint{}, false
	}
	// A color the user chose shows even with remote panes' tint off.
	if prefs.NoPaneTints || m.Color == "" && !prefs.tintOn("remote") {
		return tint{}, true
	}
	t = tint{on: true, col: machineColor(k, m.Color), chip: hostLabel(host)}
	strength := prefs.paneTintStrength()
	t.header, t.wash = strength != "rim", strength == "wash"
	return t, true
}

// openMachines opens a tab on each machine to open at launch that no
// restored tab runs on, after the others; the active tab stays.
func (a *App) openMachines() {
	for _, m := range prefs.Machines {
		if !m.AtLaunch || m.Host == "" || slices.ContainsFunc(a.tabs, func(t *Tab) bool { return t.Host == m.Host }) {
			continue
		}
		t := &Tab{ID: a.id(), Host: m.Host}
		p := a.newPane(m.Host, m.Dir, 0, 0)
		t.Root = &Node{ID: a.id(), Pane: p}
		p.Tab, p.Node = t, t.Root
		t.setFocus(p)
		a.tabs = append(a.tabs, t)
	}
	a.changed()
}

// machineDraft is the form of a machine being added or edited.
type machineDraft struct {
	// at is the machine's index in the settings, -1 for a new one.
	at               int
	label, host, dir *ui.Signal[string]
	color            string
	atLaunch         bool
	err              string
}

// editMachine opens the form on the machine at i, or on a new one for -1.
func (a *App) editMachine(i int) {
	d := &machineDraft{at: i, label: ui.NewSignal(""), host: ui.NewSignal(""), dir: ui.NewSignal("")}
	if i >= 0 && i < len(prefs.Machines) {
		m := prefs.Machines[i]
		d.label.Set(m.Label)
		d.host.Set(m.Host)
		d.dir.Set(m.Dir)
		d.color, d.atLaunch = m.Color, m.AtLaunch
	}
	a.machineDraft = d
	a.touch()
}

// saveMachine keeps the form's machine, unless its ssh target is not one
// ssh takes, or another machine has it.
func (a *App) saveMachine() {
	d := a.machineDraft
	if d == nil {
		return
	}
	m := machine{
		Label: strings.TrimSpace(d.label.Peek()), Host: strings.TrimSpace(d.host.Peek()),
		Dir: strings.TrimSpace(d.dir.Peek()), Color: d.color, AtLaunch: d.atLaunch,
	}
	d.err = "" // of the last try
	switch {
	case !checkHostName(m.Host):
		d.err = "Enter the host as ssh takes it: a name of ~/.ssh/config, host or user@host."
	case slices.ContainsFunc(prefs.Machines, func(o machine) bool { return o.Host == m.Host }) &&
		(d.at < 0 || prefs.Machines[d.at].Host != m.Host):
		d.err = "A saved machine has this host already."
	}
	if d.err != "" {
		a.touch()
		return
	}
	if m.Label == "" {
		m.Label = m.Host
	}
	a.changeLook(func(st *settings) {
		if d.at >= 0 && d.at < len(st.Machines) {
			st.Machines[d.at] = m
		} else {
			st.Machines = append(st.Machines, m)
		}
	})
	a.machineDraft = nil
}

// removeMachine forgets the machine at i; its tabs stay.
func (a *App) removeMachine(i int) {
	a.changeLook(func(st *settings) {
		if i >= 0 && i < len(st.Machines) {
			st.Machines = slices.Delete(st.Machines, i, i+1)
		}
	})
	a.machineDraft = nil
}

// machineSettings lists the saved machines, and edits one.
func (a *App) machineSettings() {
	ui.Text("Saved machines open from New Tab on Host… by their label, in their directory, and their panes take their color.").
		Style(s.FontSize(11.5), s.LineHeight(1.35), a.faintColor())
	ui.DynamicOn(func() int { a.watch(); return len(prefs.Machines) }, func(n int) {
		ui.Column().Style(s.Gap(6)).Children(func() {
			for i := range n {
				a.machineRow(i)
			}
		})
	})
	ui.Show(func() bool { a.watch(); return a.machineDraft != nil }, a.machineForm)
	ui.Show(func() bool { a.watch(); return a.machineDraft == nil }, func() {
		ui.Row().Children(func() {
			a.textButton("Add Machine").OnClick(a.act(func() { a.editMachine(-1) }))
		})
	})
}

// machineRow shows the saved machine at i.
func (a *App) machineRow(i int) {
	m := func() machine {
		a.watch()
		if i < len(prefs.Machines) {
			return prefs.Machines[i]
		}
		return machine{}
	}
	ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Padding(6, 8), s.Radius(6), s.BorderWidth(1),
		s.BorderColor(func() s.Color { return a.k().sep })).Children(func() {
		ui.Box().Style(s.Width(10), s.Height(10), s.Radius(5), s.NoShrink(true),
			s.Background(func() s.Color { return machineColor(a.k(), m().Color) }))
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(func() string { return m().Label }).Style(s.FontSize(12.5), s.FontWeight(600), s.SingleLine(true), a.textColor())
			ui.Text(func() string {
				mm := m()
				detail := mm.Host
				if mm.Dir != "" {
					detail += " · " + mm.Dir
				}
				if mm.AtLaunch {
					detail += " · at launch"
				}
				return detail
			}).Style(s.FontSize(11.5), s.SingleLine(true), a.faintColor())
		})
		a.textButton("Edit").OnClick(a.act(func() { a.editMachine(i) }))
	})
}

// machineForm edits the machine of the draft.
func (a *App) machineForm() {
	d := a.machineDraft
	field := func(label, placeholder string, v *ui.Signal[string], focus bool) {
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text(label).Style(s.FontSize(12), a.mutedColor())
			in := ui.TextInput(v).OnSubmit(a.act(a.saveMachine))
			in.Placeholder(placeholder).Label("Machine's " + strings.ToLower(label))
			in.Style(s.Height(26), s.FontSize(12.5))
			if focus {
				in.AutoFocus()
			}
		})
	}
	ui.Column().Style(s.Gap(10), s.Padding(10), s.Radius(6), s.BorderWidth(1),
		s.BorderColor(func() s.Color { return a.k().sep })).Children(func() {
		field("Label", "Build box", d.label, true)
		field("Host", "user@host, or a name of ~/.ssh/config", d.host, false)
		field("Start directory", "~ (the home directory)", d.dir, false)
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text("Color").Style(s.FontSize(12), a.mutedColor())
			ui.Row().Style(s.Gap(8)).Role(ui.RoleRadioGroup).Label("Color").Children(func() {
				for _, c := range machineColors {
					chosen := func() bool { a.watch(); return d.color == c.id }
					sw := ui.Box().Style(s.Width(20), s.Height(20), s.Radius(10), s.BorderWidth(2), s.Cursor(s.CursorPointer),
						s.Background(func() s.Color { return machineColor(a.k(), c.id) }),
						s.BorderColor(func() s.Color {
							if chosen() {
								return a.k().text
							}
							return s.Color{}
						})).Role(ui.RoleRadio).Label(c.label).Checked(chosen).Tooltip(c.label)
					sw.OnClick(a.act(func() { d.color = c.id }))
				}
			})
		})
		a.toggleRow("Open at launch", "Lex opens a tab on it as it starts", func() bool { return d.atLaunch },
			func() { d.atLaunch = !d.atLaunch; a.touch() })
		ui.Show(func() bool { a.watch(); return d.err != "" }, func() {
			ui.Text(func() string { a.watch(); return d.err }).Style(s.FontSize(11.5), s.LineHeight(1.35),
				s.TextColor(func() s.Color { return a.k().danger }))
		})
		ui.Row().Style(s.Gap(8)).Children(func() {
			a.textButton("Save").OnClick(a.act(a.saveMachine))
			a.textButton("Cancel").OnClick(a.act(func() { a.machineDraft = nil }))
			if d.at >= 0 {
				ui.Box().Style(s.Grow(1))
				a.textButton("Remove").OnClick(a.act(func() { a.removeMachine(d.at) }))
			}
		})
	})
}
