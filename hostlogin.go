package main

// Logging in to hosts. Lex runs ssh as it does in a terminal, so keys, the
// agent and ~/.ssh/config work as there; what ssh asks (a password, a code
// of an authenticator app, whether to trust a host key) shows in the
// host's panes. Only a try the user starts asks: opening a tab, Log In, or
// coming back to a tab whose host dropped, once. The tries Lex makes by
// itself, as the network comes back, ask nothing, so that no question pops
// up while the user is away. After a password, Lex offers to set up a key
// of its own on the host, so that it asks no more.

import (
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lex/internal/remote"
	"lex/internal/rex"
)

// keyPath is the private key Lex sets up on hosts.
func keyPath() string { return filepath.Join(rex.Dir(), "ssh", "id_ed25519") }

// hostStatus takes what a host's link says.
func (a *App) hostStatus(hc *hostConn, st remote.Status) {
	if q := st.Question; q != nil && (hc.status.Question == nil || hc.status.Question.ID != q.ID) {
		hc.answer.Set("")
	}
	hc.status = st
	switch st.State {
	case remote.Waiting:
		a.countDown(hc)
	case remote.Online:
		hc.prompted = false
		if st.Password {
			f := hostsFile()
			hc.offerKey = !f.keyed(hc.name) && !slices.Contains(f.NoKey, hc.name)
		}
	}
	a.autoLogin()
}

// autoLogin logs in to the active tab's host, asking the user, when the
// tries Lex made by itself could not log in without asking, as after a
// password: once, while the window has the focus.
func (a *App) autoLogin() {
	t := a.tab()
	if t == nil || t.Host == "" || !a.focusedWin() {
		return
	}
	hc := a.hosts[t.Host]
	if hc == nil || hc.link == nil || hc.prompted {
		return
	}
	if st := hc.status; st.State == remote.Stopped && st.Auth && st.Need == nil && !st.Interactive {
		hc.prompted = true
		hc.link.Login()
	}
}

// logIn has a host's link log in, asking the user.
func (a *App) logIn(name string) {
	if hc := a.hosts[name]; hc != nil && hc.link != nil {
		hc.prompted = true
		hc.link.Login()
	}
}

// questionOf is what a pane's host asks, in the pane that asks it: the
// focused one of its tab.
func (a *App) questionOf(p *Pane) *remote.Question {
	a.watch()
	hc := a.hosts[p.host]
	if hc == nil || hc.status.State != remote.Asking || p.Tab == nil || p.Tab.Focus != p {
		return nil
	}
	return hc.status.Question
}

// questionForm asks what ssh asks, for a pane's host.
func (a *App) questionForm(p *Pane) {
	hc := a.hosts[p.host]
	if hc == nil {
		return
	}
	name, link, answer := hc.name, hc.link, hc.answer
	q := func() remote.Question {
		if q := a.questionOf(p); q != nil {
			return *q
		}
		return remote.Question{}
	}
	submit := func() {
		cur := q()
		if cur.ID == 0 {
			return
		}
		v := answer.Peek()
		answer.Set("")
		if cur.Kind == remote.Confirm {
			v = "yes"
		}
		link.Answer(cur.ID, v)
	}
	cancel := func() {
		if cur := q(); cur.ID != 0 {
			answer.Set("")
			link.Cancel(cur.ID)
		}
	}
	muted := s.TextColor(func() s.Color { return a.k().text.Alpha(0.85) })
	ui.Column().Style(s.Align(s.Center), s.Gap(10), s.MaxWidth(440)).Children(func() {
		ui.Icon(icon("network-workgroup")).Style(s.Width(22), s.Height(22), a.mutedColor())
		ui.Text(func() string { return questionTitle(name, q()) }).Style(s.FontSize(13), s.FontWeight(600), s.TextAlign(s.Center),
			a.textColor())
		ui.Text(func() string { return strings.TrimSpace(q().Prompt) }).Style(s.FontSize(12), s.LineHeight(1.4),
			s.TextAlign(s.Center), muted)
		ui.Show(func() bool { return q().Again }, func() {
			ui.Text("ssh asks again: the last answer may have been wrong.").Style(s.FontSize(12), s.TextAlign(s.Center),
				s.TextColor(func() s.Color { return a.k().danger }))
		})
		field := func(kind remote.Kind, label string) {
			ui.Show(func() bool { return q().Kind == kind }, func() {
				in := ui.TextInput(answer).Password(kind == remote.Secret).OnSubmit(a.act(submit))
				in.Placeholder(label).Label(label).AutoFocus()
				in.Style(s.Width(260), s.Height(26), s.FontSize(13))
				in.OnShortcut(0, ui.KeyEscape, a.act(cancel))
			})
		}
		field(remote.Secret, "Password")
		field(remote.Code, "Code")
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Show(func() bool { return q().Kind == remote.Confirm }, func() {
				a.textButton("Trust and Connect").OnClick(a.act(submit))
			})
			ui.Show(func() bool { return q().Kind != remote.Confirm }, func() {
				a.textButton("Log In").OnClick(a.act(submit))
			})
			a.textButton("Cancel").OnClick(a.act(cancel))
		})
	})
}

// questionTitle says what a host asks for.
func questionTitle(name string, q remote.Question) string {
	switch q.Kind {
	case remote.Confirm:
		return "Trust " + name + "?"
	case remote.Code:
		return "Enter the code for " + name
	}
	if strings.Contains(strings.ToLower(q.Prompt), "passphrase") {
		return "Unlock your key for " + name
	}
	return "Log in to " + name
}

// offerOn is the active tab's host, when it can be used and Lex offers
// something for it, as offered tells.
func (a *App) offerOn(offered func(*hostConn) bool) string {
	if hc := a.hosts[a.shownHost()]; hc != nil && offered(hc) && hc.usable() {
		return hc.name
	}
	return ""
}

// keyOffer is the active tab's host, when Lex offers to set up a key on
// it.
func (a *App) keyOffer() string {
	return a.offerOn(func(hc *hostConn) bool { return hc.offerKey })
}

// keyBanner offers to log in to the active tab's host with a key of
// Lex's from now on, after logging in took a password.
func (a *App) keyBanner() {
	a.offerBanner(a.keyOffer, func(host string) string {
		return "Log in to " + host + " with a key from now on? Lex makes a key of its own and adds it to ~/.ssh/authorized_keys there."
	}, func(host func() string) {
		a.textButton("Use a Key").OnClick(a.act(func() { a.useKey(host()) }))
		a.textButton("Don't Ask Again").OnClick(a.act(func() { a.declineKey(host()) }))
	}, func(hc *hostConn) { hc.offerKey = false })
}

// offerBanner asks the user something of the active tab's host, which
// offer gives, over the panes, with buttons for the answers, and one more
// that has drop end the offer for now.
func (a *App) offerBanner(offer func() string, question func(host string) string, buttons func(host func() string), drop func(*hostConn)) {
	host := func() string { a.watch(); return offer() }
	a.banner(func() {
		ui.Icon(icon("network-workgroup")).Style(s.Width(16), s.Height(16), a.mutedColor())
		ui.Text(func() string { return question(host()) }).
			Style(s.FontSize(12.5), s.MaxWidth(440), s.LineHeight(1.35), a.textColor())
		buttons(host)
		a.iconButton("window-close", "Not Now", 22, 14).OnClick(a.act(func() {
			if hc := a.hosts[host()]; hc != nil {
				drop(hc)
			}
		}))
	})
}

// useKey sets up Lex's key on a host: made as first needed, added to the
// host's authorized_keys by its session server, and offered by the link
// from then on.
func (a *App) useKey(name string) {
	hc := a.hosts[name]
	if hc == nil || !hc.usable() {
		return
	}
	hc.offerKey = false
	c, link := hc.client, hc.link
	go func() {
		pub, err := remote.EnsureKey(keyPath(), "lex@"+thisMachine())
		if err == nil {
			err = c.AuthorizeKey(pub)
		}
		a.update(func() {
			if err != nil {
				a.err = "Lex could not set up a key on " + name + ": " + err.Error()
				return
			}
			editHostsFile(func(f *recentFile) bool {
				if f.keyed(name) {
					return false
				}
				f.Keyed = append(f.Keyed, name)
				return true
			})
			link.SetIdentity(keyPath())
		})
	}()
}

// declineKey has Lex not offer a key for a host again.
func (a *App) declineKey(name string) {
	if hc := a.hosts[name]; hc != nil {
		hc.offerKey = false
	}
	editHostsFile(func(f *recentFile) bool {
		if slices.Contains(f.NoKey, name) {
			return false
		}
		f.NoKey = append(f.NoKey, name)
		return true
	})
}
