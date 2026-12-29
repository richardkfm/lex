package main

// How remote hosts show: the palette that opens a tab on one, the
// commands of the hosts tabs run on, the host chip's panel of one, and the
// face of a pane while its host cannot be used.

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lex/internal/remote"
	"lex/internal/rex"
)

var cmdNewTabOnHost = command{Title: "New Tab on Host…", Run: func(a *App) { a.openHostPalette() }}

// openHostPalette opens the palette on the hosts: those tabs ran on last
// and those of ~/.ssh/config, or any ssh takes, as typed.
func (a *App) openHostPalette() {
	a.openPalette()
	a.paletteHosts = true
	a.hostList = hostChoices()
	a.touch()
}

// hostItems are the rows of the palette on the hosts.
func (a *App) hostItems(query string) []paletteItem {
	q := strings.TrimSpace(query)
	lq := strings.ToLower(q)
	match := func(s string) bool { return lq == "" || fuzzy(strings.ToLower(s), lq) }
	var items []paletteItem
	saved := func(q string) bool {
		return slices.ContainsFunc(prefs.Machines, func(m machine) bool { return m.Host == q || m.Label == q })
	}
	for _, m := range prefs.Machines {
		if !match(m.Label) && !match(m.Host) {
			continue
		}
		detail := m.Host
		if hc := a.hosts[m.Host]; hc != nil {
			word, _, _ := a.hostState(m.Host)
			detail += " · " + word
		}
		items = append(items, paletteItem{title: m.Label, detail: detail, glyph: "network-workgroup", run: func() { a.newHostTab(m.Host) }})
	}
	for _, h := range a.hostList {
		if !match(h) || prefs.machine(h) != nil {
			continue
		}
		detail := ""
		if hc := a.hosts[h]; hc != nil {
			detail, _, _ = a.hostState(h)
		}
		items = append(items, paletteItem{title: h, detail: detail, glyph: "network-workgroup", run: func() { a.newHostTab(h) }})
	}
	// What is typed comes after the hosts it matches, first when it
	// matches none.
	if q != "" && !slices.Contains(a.hostList, q) && !saved(q) && checkHostName(q) {
		items = append(items, paletteItem{title: "Connect to " + q, detail: "over ssh", glyph: "network-workgroup",
			run: func() { a.newHostTab(q) }})
	}
	if local := thisMachine(); match(local + " local") {
		items = append(items, paletteItem{title: local, detail: "a tab here", glyph: "computer",
			run: func() { a.newTab("", a.localDir()) }})
	}
	return items
}

// checkHostName tells whether ssh would take s for a host.
func checkHostName(s string) bool {
	return s != "" && !strings.HasPrefix(s, "-") && !strings.ContainsAny(s, " \t'\"")
}

// hostCommands are the palette's commands of the hosts tabs run on.
func (a *App) hostCommands(match func(string) bool) []paletteItem {
	var names []string
	for name := range a.hosts {
		names = append(names, name)
	}
	slices.Sort(names)
	var items []paletteItem
	add := func(title string, run func()) {
		if match(title) {
			items = append(items, paletteItem{title: title, glyph: "network-workgroup", run: run})
		}
	}
	for _, name := range names {
		hc := a.hosts[name]
		if !hc.usable() {
			add("Reconnect to "+name, func() { a.retryHost(name) })
		}
		if hc.status.State == remote.Stopped && hc.status.Auth {
			add("Log In to "+name, func() { a.logIn(name) })
			add("Log In to "+name+" in a Terminal…", func() { a.loginHost(name) })
		}
		for _, f := range hc.forwards {
			port := strconv.Itoa(f.port)
			add("Open Port "+port+" of "+name, func() { a.browsePort(name, f.port) })
			add("Stop Forwarding Port "+port+" of "+name, func() { a.stopPort(hc, f) })
		}
		if hc.usable() && hc.oldServer && !hc.updating {
			add("Update the Session Server on "+name, func() { a.updateServer(name) })
		}
		if hc.usable() && hc.skill != nil {
			if hc.skill.Installed {
				add("Remove the Agent Skill from "+name, func() { a.setSkill(name, false) })
			} else if len(hc.skill.Agents) > 0 {
				add("Install the Agent Skill on "+name, func() { a.setSkill(name, true) })
			}
		}
		add("Disconnect from "+name, func() { a.disconnectHost(name) })
		add("End All Sessions on "+name, func() { a.endHost(name) })
	}
	return items
}

// retryHost has a host's link try again at once.
func (a *App) retryHost(name string) {
	if hc := a.hosts[name]; hc != nil && hc.link != nil {
		hc.link.Retry()
	}
}

// countDown redraws every second until a waiting host's link tries again,
// for the seconds its panes count down.
func (a *App) countDown(hc *hostConn) {
	at := hc.status.RetryAt
	if a.ctx == nil || !time.Now().Before(at) {
		return
	}
	a.ctx.After(time.Second, func() {
		if a.hosts[hc.name] != hc || hc.status.State != remote.Waiting || !hc.status.RetryAt.Equal(at) {
			return // it waits no more, or for another try
		}
		a.touch()
		a.countDown(hc)
	})
}

// hostOverlay covers a pane on a host that cannot be used, or whose
// session could not be made: it says why, and offers what can be done.
func (a *App) hostOverlay(p *Pane) {
	ui.Show(func() bool {
		a.watch()
		if p.host == "" {
			return false
		}
		_, _, ok := a.hostState(p.host)
		return !ok || p.failed != "" || p.pending
	}, func() {
		box := ui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.ZIndex(1),
			s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(16),
			s.Background(func() s.Color { return a.overImage(a.k().card).Alpha(0.86) }))
		box.OnPress(func(bool) {}) // the terminal under it takes no clicks
		box.Children(func() {
			ui.Show(func() bool { return a.questionOf(p) != nil }, func() { a.questionForm(p) })
			ui.Show(func() bool { return a.questionOf(p) == nil }, func() { a.hostStateBox(p) })
		})
	})
}

// hostStateBox says why a pane's host cannot be used, and offers what
// can be done.
func (a *App) hostStateBox(p *Pane) {
	ui.Column().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
		text := func() string {
			a.watch()
			if p.failed != "" {
				return "Lex could not start a session on " + p.host + ": " + p.failed
			}
			_, sentence, ok := a.hostState(p.host)
			if ok {
				return "Starting a session on " + p.host + "…"
			}
			return sentence
		}
		ui.Icon(icon("network-workgroup")).Style(s.Width(22), s.Height(22), a.mutedColor())
		ui.Text(text).Style(s.FontSize(12.5), s.MaxWidth(420), s.LineHeight(1.4), s.TextAlign(s.Center),
			s.TextColor(func() s.Color { return a.k().text.Alpha(0.85) }))
		ui.Row().Style(s.Gap(8)).Children(func() {
			need := func() *remote.Need {
				a.watch()
				if hc := a.hosts[p.host]; hc != nil && hc.status.State == remote.Stopped {
					return hc.status.Need
				}
				return nil
			}
			ui.Show(func() bool { n := need(); return n != nil && n.URL != "" && !n.Failed }, func() {
				a.textButton("Download").OnClick(a.act(func() { a.downloadServer(p.host) }))
			})
			ui.Show(func() bool { return need() != nil }, func() {
				a.textButton("Choose File…").OnClick(a.act(func() { a.chooseServer(p.host) }))
			})
			ui.Show(func() bool {
				a.watch()
				hc := a.hosts[p.host]
				if n := need(); n != nil && n.URL != "" && !n.Failed {
					return false // Download goes on
				}
				return hc != nil && (hc.status.State == remote.Waiting || hc.status.State == remote.Stopped)
			}, func() {
				a.textButton("Reconnect").OnClick(a.act(func() { a.retryHost(p.host) }))
			})
			auth := func() *remote.Status {
				a.watch()
				if hc := a.hosts[p.host]; hc != nil && hc.status.State == remote.Stopped && hc.status.Auth {
					return &hc.status
				}
				return nil
			}
			ui.Show(func() bool { return auth() != nil }, func() {
				a.textButton("Log In").OnClick(a.act(func() { a.logIn(p.host) }))
			})
			ui.Show(func() bool { st := auth(); return st != nil && st.Interactive && !st.Asked }, func() {
				a.textButton("Log In in a Terminal…").OnClick(a.act(func() { a.loginHost(p.host) }))
			})
		})
	})
}

// needSentence tells what a host needs a server for, and how to give it.
func needSentence(name string, n *remote.Need, why string) string {
	arch := map[string]string{"amd64": "x86-64", "arm64": "arm64"}[n.Arch]
	if arch == "" {
		arch = n.Arch
	}
	archive := "lex-server-<version>-linux-" + n.Arch + ".tar.gz"
	switch {
	case n.URL == "":
		return why + "\n\nThis build of Lex has no server for Linux " + arch + " machines. Choose its archive, " +
			archive + ", from a release of Lex."
	case n.Failed:
		return why + "\n\nChoose the archive yourself, " + archive + ", or try again."
	}
	from := n.URL
	if u, err := url.Parse(n.URL); err == nil && u.Host != "" {
		from = u.Host
	}
	size := ""
	if n.Size > 0 {
		size = fmt.Sprintf(" (%.1f MB)", float64(n.Size)/1e6)
	}
	return name + " is a Linux " + arch + " machine. Lex's packages carry the server for x86-64 machines only: " +
		"Lex can download the one for " + arch + size + " from " + from + ", and keep it for the next machines."
}

// downloadServer lets a host's link download the server it needs.
func (a *App) downloadServer(name string) {
	if hc := a.hosts[name]; hc != nil {
		hc.link.Download()
	}
}

// chooseServer asks for an archive of the server a host needs, with the
// system's dialog, and gives it to the host's link.
func (a *App) chooseServer(name string) {
	hc := a.hosts[name]
	if hc == nil {
		return
	}
	link, win := hc.link, a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      win,
			Title:       "Choose Lex's Server for " + name,
			ButtonLabel: "Choose",
			Filters:     []mygo.FileFilter{{Name: "Archives", Extensions: []string{"gz", "tgz"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		if err := useServer(link, paths[0]); err != nil {
			mygo.Dialog.Error("Lex cannot use this file", err.Error())
		}
	}()
}

// useServer gives link the archive at path.
func useServer(link *remote.Link, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	tgz, err := io.ReadAll(io.LimitReader(f, 64<<20))
	if err != nil {
		return err
	}
	return link.UseArchive(tgz)
}

// remotePanel tells of a host and its session server, in the host chip's
// popover, as they are when it opens.
func (a *App) remotePanel(name string) {
	k := ui.Untrack(a.k)
	hc := a.hosts[name]
	word, _, ok := a.hostState(name)
	var h rex.HostInfo
	if hc != nil && hc.client != nil {
		h = hc.hello.Host
	}
	dot := k.attention
	if ok {
		dot = k.busy
	}
	where := "over ssh"
	if hostLabel(name) != name {
		where = name + " · over ssh"
	}
	if h.Name != "" && h.Name != name {
		where = h.Name + " · " + where
	}
	hostHead(k, "network-workgroup", hostLabel(name), dot, where+" · "+strings.ToLower(word))
	ui.Divider()
	sessions := 0
	for _, t := range a.tabs {
		if t.Host == name {
			sessions += len(t.panes())
		}
	}
	ui.Column().Style(s.Gap(7)).Children(func() {
		hostRows(k, h)
		if hc != nil && hc.client != nil {
			infoRow(k, "Server", fmt.Sprintf("pid %d · up %s", hc.hello.PID, roundDur(time.Since(hc.hello.Started))))
		}
		infoRow(k, "Sessions", fmt.Sprintf("%d open here", sessions))
		infoRow(k, "Agents", a.agentsLine(name))
	})
	if hc != nil && hc.usable() {
		ui.Divider()
		a.portsPanel(hc)
		ui.Divider()
		if hc.oldServer {
			a.updateRow(hc)
			ui.Divider()
		}
		if hc.skill != nil {
			a.skillRow(hc)
			ui.Divider()
		}
	}
	ui.Text("Sessions run on "+name+": they go on when the network goes, the computer sleeps or Lex quits, and their panes come back as Lex connects again.").
		Style(s.FontSize(11.5), s.TextColor(k.textFaint), s.LineHeight(1.35))
	ui.Row().Style(s.Gap(8)).Children(func() {
		if !ok {
			a.textButton("Reconnect").OnClick(a.act(func() {
				a.hostOpen.Set(false)
				a.retryHost(name)
			}))
		}
		a.textButton("Disconnect").Tooltip("Close its tabs; its sessions go on").OnClick(a.act(func() {
			a.hostOpen.Set(false)
			a.disconnectHost(name)
		}))
	})
}

// hostRow is a line of a host's popover on something Lex has there: what
// it is, how it stands, and the buttons for it.
func (a *App) hostRow(title string, state func() string, buttons func()) {
	ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(s.FontSize(12.5), s.FontWeight(600), a.textColor())
			ui.Text(state).Style(s.FontSize(11.5), s.LineHeight(1.35), a.faintColor())
		})
		buttons()
	})
}
