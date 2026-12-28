package main

// The session server on other machines after an update of Lex: the one that
// runs there is still the older Lex's, as its sessions go on. Lex puts its
// own in that one's place, under the sessions, once the user says so, or by
// itself with a setting.

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lex/internal/rex"
)

// ownVersion is this Lex's version, which a test changes.
var ownVersion = func() string { return rex.AppVersion }

// checkServer looks whether a host runs the server of an older Lex, after
// it said hello.
func (a *App) checkServer(hc *hostConn) {
	// One of a newer Lex, as on another computer of the user's, stays.
	age := compareVersions(hc.hello.App, ownVersion())
	hc.oldServer = hc.link != nil && hc.hello.Upgrades && age <= 0 && !hc.link.Ours(hc.hello.Exe)
	if !hc.oldServer {
		hc.offerUpdate = false
		return
	}
	if hc.updateAsked {
		return
	}
	hc.updateAsked = true
	// By itself only to a newer version: two builds of one would take
	// turns.
	if prefs.UpdateServers && age < 0 {
		a.updateServer(hc.name)
	} else {
		hc.offerUpdate = true
	}
}

// compareVersions compares two versions as 1.2.3: below 0 when v is older
// than w. What follows the numbers does not count.
func compareVersions(v, w string) int {
	vs, ws := strings.Split(v, "."), strings.Split(w, ".")
	number := func(parts []string, i int) int {
		if i >= len(parts) {
			return 0
		}
		digits, _, _ := strings.Cut(parts[i], "-")
		n, _ := strconv.Atoi(digits)
		return n
	}
	for i := range max(len(vs), len(ws)) {
		if d := number(vs, i) - number(ws, i); d != 0 {
			return d
		}
	}
	return 0
}

// updateServer puts this Lex's session server in place of the one on a
// host.
func (a *App) updateServer(name string) {
	hc := a.hosts[name]
	if hc == nil || hc.link == nil || hc.client == nil || hc.updating {
		return
	}
	hc.offerUpdate, hc.updating, hc.ending = false, true, false
	link, c := hc.link, hc.client
	hc.busy++
	go func() {
		err := link.Upgrade()
		hello, herr := c.Hello()
		a.update(func() {
			hc.busy--
			hc.updating = false
			if err != nil && !hc.ending {
				a.err = "Lex could not update the session server on " + name + ": " + err.Error()
			}
			if herr == nil {
				a.takeHello(hc, hello, nil)
			}
			a.releaseHosts()
			a.touch()
		})
	}()
}

// updateOffer is the active tab's host, when Lex offers to update its
// session server.
func (a *App) updateOffer() string {
	t := a.tab()
	if t == nil || t.Host == "" {
		return ""
	}
	if hc := a.hosts[t.Host]; hc != nil && hc.offerUpdate && hc.usable() {
		return t.Host
	}
	return ""
}

// updateBanner asks whether to update the server of the active tab's host.
func (a *App) updateBanner() {
	host := func() string { a.watch(); return a.updateOffer() }
	a.offerBanner(func() string {
		return host() + " still runs the session server of an older Lex. Update it? What runs in its panes goes on."
	}, func() {
		a.textButton("Update").OnClick(a.act(func() { a.updateServer(host()) }))
		a.iconButton("window-close", "Not Now", 22, 14).OnClick(a.act(func() {
			if hc := a.hosts[host()]; hc != nil {
				hc.offerUpdate = false
			}
		}))
	})
}

// updateRow is the server's line in the host chip's popover, while it is
// of an older Lex.
func (a *App) updateRow(hc *hostConn) {
	ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text("Session server").Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(func() s.Color { return a.k().text }))
			ui.Text(func() string {
				a.watch()
				switch {
				case hc.updating:
					return "Updating…"
				case hc.oldServer:
					return "Of an older Lex. An update ends no session."
				}
				return "Up to date."
			}).Style(s.FontSize(11.5), s.LineHeight(1.35), s.TextColor(func() s.Color { return a.k().textFaint }))
		})
		ui.Show(func() bool { a.watch(); return hc.oldServer && !hc.updating }, func() {
			a.textButton("Update Server").OnClick(a.act(func() { a.updateServer(hc.name) }))
		})
	})
}
