package main

// Remote hosts. A tab runs on a machine: this one, whose session server
// the app starts, or another reached over ssh (internal/remote), whose
// server Lex puts there and which runs the tab's sessions. Every pane split
// from a tab runs where the tab does. A link to a host is lost and made
// again, as the network goes and comes back: its panes stay, dimmed, and
// attach again, with what their programs printed meanwhile.

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lex/internal/remote"
	"lex/internal/rex"
)

// hostConn is the app's connection to the session server of another
// machine.
type hostConn struct {
	name string
	link *remote.Link
	// client is the control connection, once the link was up a first
	// time; it connects again by itself as the link does. online tells
	// that it is connected.
	client *rex.Client
	hello  rex.Hello
	online bool
	// ready tells that the server said what it is and which sessions it
	// has, which a link lost at once may keep it from: panes wait for it.
	ready bool
	// status is the link's, as it last said.
	status remote.Status
	// err is what keeps the app from using the host's server, as its
	// being of another Lex.
	err string
	// live are the sessions the server had when the client connected, for
	// the panes of a restored layout to attach to.
	live map[string]rex.SessionInfo
	// gone are panes whose sessions "lex close" ended while no window was
	// open, to close.
	gone []*Pane
	// waiting runs once the host can be used: what panes wait for to make
	// or attach their sessions.
	waiting []func(*rex.Client)
	// kills are sessions closed while the host was offline, to end once it
	// is back; busy counts requests that keep the link open meanwhile.
	// They are in the hosts file too until they ended (Ended), for the
	// next launch when Lex quits before.
	kills []string
	busy  int
	// lastLayout is the layout the server was sent last, since it connected.
	lastLayout string
	// sids are the sessions the server had when asked last.
	sids []string
	// prompted tells that Lex had the link log in, asking the user, since
	// the host was last online: it does so once, as the user comes back to
	// its tab, never again by itself after a Cancel.
	prompted bool
	// answer is what the user types for the link's question.
	answer *ui.Signal[string]
	// offerKey tells that logging in took a password: Lex offers to set up
	// a key for the next times.
	offerKey bool
	// skill is what the host has of agents and of the skill for them, once
	// asked (hostskill.go); offerSkill tells that Lex offers to install it.
	skill      *rex.SkillInfo
	skillAsked bool
	offerSkill bool
	// oldServer tells that the host runs the session server of an older
	// Lex, which this one's can replace, updating that it does, and
	// offerUpdate that Lex asks for it (hostupdate.go).
	oldServer, updating, offerUpdate, updateAsked bool
	// ending tells that the user ended all sessions of the host, and with
	// them an update under way.
	ending bool
	// forwards are the host's ports open here (forward.go). ports are
	// those programs listen on there, as asked last, unless portsErr;
	// watch counts the popovers that asked, and portField is theirs.
	forwards   []*forward
	ports      []rex.PortInfo
	portsErr   error
	portsKnown bool
	watch      int
	portField  *ui.Signal[string]
}

// usable tells whether the host's server can take requests.
func (hc *hostConn) usable() bool {
	return hc.client != nil && hc.online && hc.ready && hc.err == "" && hc.client.Refused() == nil
}

// remoteServers is the directory of the servers Lex puts on other
// machines: among the app's resources, or $LEX_REMOTE_SERVERS.
func remoteServers() string {
	if d := os.Getenv("LEX_REMOTE_SERVERS"); d != "" {
		return d
	}
	dir, err := mygo.App.Path(mygo.PathResources)
	if err != nil {
		return "remote"
	}
	return filepath.Join(dir, "remote")
}

// remoteCache is where Lex keeps the servers it downloads, for the
// machines its packages have none for (arm64).
func remoteCache() string {
	dir, err := mygo.App.Path(mygo.PathCache)
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "servers")
}

// host returns the connection to a host, made and started as first asked
// for.
func (a *App) host(name string) *hostConn { return a.openHost(name, false) }

// openHost is host; a link it makes logs in as ssh does when ask is set,
// asking the user (a password, a code), for a tab the user opens: a tab
// restored as Lex starts asks nothing until it shows (autoLogin).
func (a *App) openHost(name string, ask bool) *hostConn {
	if hc := a.hosts[name]; hc != nil {
		return hc
	}
	if a.hosts == nil {
		a.hosts = map[string]*hostConn{}
	}
	f := hostsFile()
	hc := &hostConn{name: name, answer: ui.NewSignal(""), portField: ui.NewSignal(""), kills: slices.Clone(f.Ended[name])}
	a.hosts[name] = hc
	identity := ""
	if f.keyed(name) {
		identity = keyPath()
	}
	link, err := remote.New(name, remote.Options{
		Servers:  remoteServers(),
		Cache:    remoteCache(),
		Ask:      ask,
		Identity: identity,
		OnStatus: func(st remote.Status) {
			a.update(func() {
				if hc.link != nil && a.hosts[name] == hc {
					a.hostStatus(hc, st)
				}
			})
		},
	})
	if err != nil {
		hc.status = remote.Status{State: remote.Stopped, Err: err}
		return hc
	}
	hc.link = link
	hc.status = link.Status()
	go a.connectHost(hc, link)
	a.rememberHost(name)
	return hc
}

// connectHost makes the host's client, once its link is up, and tries
// again after the link stopped and was told to try again.
func (a *App) connectHost(hc *hostConn, link *remote.Link) {
	for {
		c, err := rex.ConnectWith(rex.Options{
			Dial:      link.Dial,
			Reconnect: true,
			OnStatus: func(on bool) {
				a.update(func() {
					hc.online = on
					if on {
						a.hostBack(hc)
					}
				})
			},
		})
		if err == nil {
			hello, herr := c.Hello()
			var infos []rex.SessionInfo
			if herr == nil {
				infos, herr = c.List()
			}
			a.update(func() { a.hostReady(hc, link, c, hello, herr, infos) })
			return
		}
		if errors.Is(err, remote.ErrClosed) {
			return
		}
		// The link stopped: wait for it to try again.
		for link.Status().State == remote.Stopped {
			time.Sleep(300 * time.Millisecond)
		}
		if link.Status().State == remote.Closed {
			return
		}
	}
}

// hostReady takes the host's client: the panes waiting for it make or
// attach their sessions, and its sessions no tab shows get tabs of their
// own, as the local server's do when Lex opens.
func (a *App) hostReady(hc *hostConn, link *remote.Link, c *rex.Client, hello rex.Hello, herr error, infos []rex.SessionInfo) {
	if a.hosts[hc.name] != hc || hc.link != link {
		c.Close() // disconnected meanwhile
		return
	}
	hc.client, hc.online = c, c.Online()
	go a.pollHost(hc, c)
	if connectionLost(herr) {
		// It connects again: hostBack goes on then, unless it did before
		// this ran.
		if hc.online {
			a.hostBack(hc)
		}
		a.touch()
		return
	}
	a.hostSessions(hc, hello, herr, infos)
}

// connectionLost tells an error of the link from one of the server's.
func connectionLost(err error) bool {
	return errors.Is(err, rex.ErrLost) || errors.Is(err, rex.ErrOffline)
}

// hostSessions takes what the host's server first said.
func (a *App) hostSessions(hc *hostConn, hello rex.Hello, herr error, infos []rex.SessionInfo) {
	hc.ready = herr == nil
	hc.live, hc.sids = map[string]rex.SessionInfo{}, nil
	for _, in := range infos {
		hc.sids = append(hc.sids, in.ID)
		// Not those closed while the host was away, which end now.
		if (!in.Exited || in.Kept()) && !slices.Contains(hc.kills, in.ID) {
			hc.live[in.ID] = in
		}
	}
	a.takeHello(hc, hello, herr)
	if !hc.usable() {
		a.touch()
		return
	}
	hc.lastLayout = ""
	a.runWaiting(hc)
	shown := map[string]bool{}
	for _, t := range a.tabs {
		for _, p := range t.panes() {
			if p.host == hc.name && p.SID != "" {
				shown[p.SID] = true
			}
		}
	}
	for _, in := range sortedInfos(hc.live) {
		if shown[in.ID] {
			continue
		}
		a.adopt(hc.name, in)
	}
	a.changed()
}

// takeHello takes what the host's server says of itself: a server of
// another Lex keeps the host from being used until its sessions end.
func (a *App) takeHello(hc *hostConn, hello rex.Hello, err error) {
	hc.hello, hc.err = hello, ""
	switch {
	case err != nil:
		hc.err = "Lex could not talk to the session server on " + hc.name + ": " + err.Error()
	case hello.Version != rex.ProtocolVersion:
		hc.err = "The session server on " + hc.name + " is of another version of Lex: end all sessions on " + hc.name + " to restart it."
	default:
		a.checkServer(hc)
	}
}

// hostBack runs as the host's client connects again: what waited for it
// runs, and the sessions closed meanwhile end. The server may be another
// than before, as one of another Lex the user restarted.
func (a *App) hostBack(hc *hostConn) {
	c := hc.client
	if c == nil {
		return
	}
	go func() {
		hello, err := c.Hello()
		var infos []rex.SessionInfo
		if err == nil {
			infos, err = c.List()
		}
		a.update(func() {
			if a.hosts[hc.name] != hc || hc.client != c || connectionLost(err) {
				return // or lost again: this runs again as it is back
			}
			if !hc.ready {
				a.hostSessions(hc, hello, err, infos)
				return
			}
			a.takeHello(hc, hello, err)
			if hc.usable() {
				hc.lastLayout = "" // it may be another server
				a.saveDue = true
				a.runWaiting(hc)
			}
		})
	}()
}

// runWaiting runs what waited for the host, and ends the sessions closed
// while it was offline.
func (a *App) runWaiting(hc *hostConn) {
	fns := hc.waiting
	hc.waiting = nil
	for _, fn := range fns {
		fn(hc.client)
	}
	a.restoreForwards(hc)
	a.checkSkill(hc)
	if kills := hc.kills; len(kills) > 0 {
		hc.kills = nil
		c := hc.client
		hc.busy++
		go func() {
			var failed, ended []string
			for _, sid := range kills {
				if c.Kill(sid) != nil {
					failed = append(failed, sid)
				} else {
					ended = append(ended, sid)
				}
			}
			forgetEnded(hc.name, ended)
			if failed != nil {
				time.Sleep(killAgain)
			}
			a.update(func() {
				hc.busy--
				a.killLater(hc, failed)
				a.releaseHosts()
			})
		}()
	}
	a.releaseHosts()
}

// whenHost runs fn with the host's client, at once when it can be used,
// or once it can.
func (a *App) whenHost(name string, fn func(*rex.Client)) {
	hc := a.host(name)
	if hc.usable() {
		fn(hc.client)
		return
	}
	hc.waiting = append(hc.waiting, fn)
}

// pollHost asks the host's server what runs in its sessions, every
// second, until its client is closed.
func (a *App) pollHost(hc *hostConn, c *rex.Client) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-c.Closed():
			return
		case <-tick.C:
		}
		if !c.Online() {
			continue
		}
		infos, err := c.List()
		if err != nil {
			continue
		}
		byID := make(map[string]rex.SessionInfo, len(infos))
		var sids []string
		for _, in := range infos {
			byID[in.ID] = in
			sids = append(sids, in.ID)
		}
		a.update(func() {
			if a.hosts[hc.name] == hc {
				hc.sids = sids
				a.apply(hc.name, byID)
			}
		})
	}
}

// remotePane makes a pane on a host, whose session it makes, or attaches
// to sid's when the host still has it, once the host can be used.
func (a *App) remotePane(host, dir, sid string, cols, rows int, opened bool) *Pane {
	p := &Pane{ID: a.id(), host: host, startDir: dir, pending: true, opened: opened, wants: sid, info: rex.SessionInfo{Dir: dir, Cols: cols, Rows: rows}}
	a.whenHost(host, func(c *rex.Client) {
		if p.closed {
			return
		}
		hc := a.hosts[host]
		if in, ok := hc.live[sid]; ok && sid != "" && !a.shows(host, sid) {
			p.SID, p.wants, p.info, p.pending, p.home = sid, "", in, false, hc.hello.Host.Home
			p.opened = in.Place != nil
			a.attach(p, in.Cols, in.Rows)
			a.changed()
			return
		}
		if opened && (len(a.tabs) > 1 || len(p.Tab.panes()) > 1) {
			hc.gone = append(hc.gone, p)
			return
		}
		p.restored, p.resumes = sid != "", sid
		a.createRemote(p, c, rex.NewID(), dir, cols, rows)
	})
	return p
}

// shows tells whether a pane shows a session of a host.
func (a *App) shows(host, sid string) bool {
	for _, t := range a.tabs {
		for _, p := range t.panes() {
			if p.host == host && p.SID == sid {
				return true
			}
		}
	}
	return false
}

// createRemote makes the session of a pane on a host, off the main
// thread, and attaches the pane to it.
func (a *App) createRemote(p *Pane, c *rex.Client, id, dir string, cols, rows int) {
	if cols <= 0 {
		cols, rows = 80, 24
	}
	go func() {
		info, err := c.Create(rex.CreateOptions{ID: id, Dir: dir, Cols: cols, Rows: rows, Prompt: prefs.prompt(),
			Resumes: p.resumes, ResumeNow: prefs.ResumeAgents})
		a.update(func() {
			hc := a.hosts[p.host]
			if p.closed || hc == nil || hc.client != c {
				// It has no pane to show it, if it was made, which a lost
				// link leaves open.
				if err == nil || connectionLost(err) {
					sid := id
					if err == nil {
						sid = info.ID // an older server's own
					}
					rememberEnded(p.host, []string{sid})
					if hc != nil {
						a.killLater(hc, []string{sid})
					}
				}
				return
			}
			if connectionLost(err) {
				a.whenHost(p.host, func(c *rex.Client) { a.createRemote(p, c, id, dir, cols, rows) })
				return
			}
			if err != nil {
				p.failed = err.Error()
				a.touch()
				return
			}
			p.SID, p.wants, p.info, p.pending, p.home = info.ID, "", info, false, hc.hello.Host.Home
			if p.info.Dir == "" {
				p.info.Dir = dir
			}
			a.attach(p, cols, rows)
			a.changed()
		})
	}()
}

// clientOf returns the client of the server a pane's session runs in.
func (a *App) clientOf(p *Pane) *rex.Client {
	if p.host == "" {
		return a.client
	}
	if hc := a.hosts[p.host]; hc != nil {
		return hc.client
	}
	return nil
}

// killAgain is how long after a session could not be ended it is tried
// again, on a host that is there.
const killAgain = 500 * time.Millisecond

// killLater ends sessions that could not be, as the link was lost before
// the server answered: once the host is back, or now if it is.
func (a *App) killLater(hc *hostConn, sids []string) {
	if len(sids) == 0 {
		return
	}
	hc.kills = append(hc.kills, sids...)
	if a.hosts[hc.name] == hc && hc.usable() {
		a.runWaiting(hc)
	}
}

// killSession ends a pane's session: on a host that is offline, once it
// is back.
func (a *App) killSession(p *Pane) {
	sid := p.SID
	if sid == "" {
		sid = p.wants // its host has yet to attach it
	}
	if sid == "" {
		return
	}
	if a.killed == nil {
		a.killed = map[string]bool{}
	}
	a.killed[sid] = true
	if p.host == "" {
		c := a.client
		go c.Kill(sid)
		return
	}
	hc := a.hosts[p.host]
	if hc == nil {
		return
	}
	rememberEnded(p.host, []string{sid})
	if !hc.usable() {
		hc.kills = append(hc.kills, sid)
		return
	}
	c := hc.client
	hc.busy++ // the link stays until the session ended
	go func() {
		var failed []string
		if c.Kill(sid) != nil {
			failed = []string{sid}
			time.Sleep(killAgain)
		} else {
			forgetEnded(hc.name, []string{sid})
		}
		a.update(func() {
			hc.busy--
			a.killLater(hc, failed)
			a.releaseHosts()
		})
	}()
}

// releaseHosts closes the links of the hosts no tab runs on, once their
// closed sessions ended: their other sessions go on.
func (a *App) releaseHosts() {
	used := map[string]bool{}
	for _, t := range a.tabs {
		used[t.Host] = true
	}
	for name, hc := range a.hosts {
		if !used[name] && len(hc.kills) == 0 && hc.busy == 0 {
			a.dropHost(hc)
		}
	}
}

// dropHost closes a host's client and link; its sessions go on.
func (a *App) dropHost(hc *hostConn) {
	delete(a.hosts, hc.name)
	for _, f := range hc.forwards {
		f.stop()
	}
	c, link := hc.client, hc.link
	hc.client, hc.link = nil, nil
	go func() {
		if c != nil {
			c.Close()
		}
		if link != nil {
			link.Close()
		}
	}()
}

// closeHosts closes every host's link, as the window closes.
func (a *App) closeHosts() {
	for _, hc := range a.hosts {
		a.dropHost(hc)
	}
}

// disconnectHost closes the tabs of a host and its link: its sessions go
// on, and come back as tabs when a tab opens on it again.
func (a *App) disconnectHost(name string) {
	if hc := a.hosts[name]; hc != nil {
		hc.kills = nil
	}
	for _, t := range slices.Clone(a.tabs) {
		if t.Host != name {
			continue
		}
		for _, p := range t.panes() {
			p.closed = true
			if p.term != nil {
				p.term.Close() // detaches
			}
		}
		a.removeTab(t)
	}
	if hc := a.hosts[name]; hc != nil {
		a.dropHost(hc)
	}
	a.changed()
}

// sessions are the IDs of the sessions of a host that Lex knows of.
func (hc *hostConn) sessions(a *App) []string {
	sids := slices.Clone(hc.sids)
	for _, t := range a.tabs {
		for _, p := range t.panes() {
			sid := p.SID
			if sid == "" {
				sid = p.wants
			}
			if p.host == hc.name && sid != "" && !slices.Contains(sids, sid) {
				sids = append(sids, sid)
			}
		}
	}
	return sids
}

// endHost ends every session of a host, and its server, and closes its
// tabs.
func (a *App) endHost(name string) {
	hc := a.hosts[name]
	if hc == nil {
		return
	}
	if hc.client == nil || !hc.online {
		a.err = "Lex is not connected to " + name + ": it can end its sessions once it is."
		return
	}
	c := hc.client
	hc.kills, hc.ending = nil, true
	hc.busy++
	// When the link is lost before the server answers, the sessions it had
	// end one by one once it is back, and not one made meanwhile.
	sids := hc.sessions(a)
	rememberEnded(name, sids)
	go func() {
		err := c.Shutdown()
		if err == nil {
			forgetEnded(name, sids)
		} else {
			time.Sleep(killAgain)
		}
		a.update(func() {
			hc.busy--
			if err != nil {
				a.killLater(hc, sids)
			}
			a.releaseHosts()
		})
	}()
	for _, t := range slices.Clone(a.tabs) {
		if t.Host != name {
			continue
		}
		for _, p := range t.panes() {
			p.closed = true
			if p.term != nil {
				p.term.Close()
			}
		}
		a.removeTab(t)
	}
	// A tab opened on the host meanwhile gets the next server, of this
	// Lex, which the bridge starts as the client connects again.
	a.changed()
}

// newHostTab opens a tab on a host, after the active tab: in the host's
// home directory, as ssh does.
func (a *App) newHostTab(name string) {
	if name = strings.TrimSpace(name); name != "" {
		if hc := a.hosts[name]; hc != nil {
			if hc.status.State == remote.Stopped && hc.status.Auth {
				a.logIn(name)
			}
		} else {
			a.openHost(name, true)
		}
		dir := ""
		if m := prefs.machine(name); m != nil {
			dir = m.Dir
		}
		a.newTab(name, dir)
	}
}

// hostState is how a host shows: a word for its chip, and a sentence for
// its panes while they cannot be used.
func (a *App) hostState(name string) (word, sentence string, ok bool) {
	hc := a.hosts[name]
	if hc == nil {
		return "Disconnected", "Lex is not connected to " + name + ".", false
	}
	if hc.err != "" {
		return "Error", hc.err, false
	}
	if hc.usable() {
		return "Connected", "", true
	}
	st := hc.status
	if hc.client != nil && st.State == remote.Online {
		if err := hc.client.Refused(); err != nil {
			return "Error", "Lex reaches " + name + ", but its session server does not start there: " + err.Error() +
				"\n\nLex keeps trying. The server's log there is ~/.local/state/lex/server.log.", false
		}
	}
	why := ""
	if st.Err != nil {
		why = st.Err.Error()
	}
	switch st.State {
	case remote.Stopped:
		if n := st.Need; n != nil {
			return "Needs server", needSentence(name, n, why), false
		}
		if st.Auth {
			if st.Interactive && !st.Asked {
				return "Needs login", "ssh could not log in to " + name + ": " + why +
					"\n\nIt asked nothing that Lex could show: an ssh before OpenSSH 8.4 may ask only in a terminal. " +
					"Log In in a Terminal runs ssh in a pane, which asks there; a key with a passphrase goes in the agent (ssh-add).", false
			}
			return "Needs login", "Log in to " + name + " to connect again: ssh asks for a password or a code, which Lex does not keep.", false
		}
		return "Stopped", why, false
	case remote.Asking:
		return "Logging in", "Logging in to " + name + "…", false
	case remote.Waiting:
		in := max(time.Until(st.RetryAt).Round(time.Second), 0)
		return "Offline", "Lex cannot reach " + name + ": " + why + "\n\nTrying again in " + in.String() + ".", false
	}
	if hc.client != nil {
		return "Reconnecting", "Reconnecting to " + name + "…", false
	}
	return "Connecting", "Connecting to " + name + "…", false
}

// recentHosts is how many hosts the palette remembers.
const recentHosts = 8

// recentPath is the file of the hosts tabs were opened on last, the
// latest first.
func recentPath() string { return filepath.Join(rex.Dir(), "hosts.json") }

type recentFile struct {
	Recent []string `json:"recent"`
	// Keyed are the hosts Lex set up its key on (keyPath); NoKey those
	// whose user declined.
	Keyed []string `json:"keyed,omitempty"`
	NoKey []string `json:"noKey,omitempty"`
	// Ended are the sessions closed on each host that have yet to end
	// there, as the host was away: they do as Lex connects to it again.
	Ended map[string][]string `json:"ended,omitempty"`
	// Skill has the user's answer on each host asked about: whether Lex
	// installs its skill for agents there.
	Skill map[string]bool `json:"skill,omitempty"`
	// Forwards are the ports of each host the user has open here.
	Forwards map[string][]int `json:"forwards,omitempty"`
}

// hostsFileMu is held to change the hosts file.
var hostsFileMu sync.Mutex

// editHostsFile changes the hosts file: edit tells whether it did.
func editHostsFile(edit func(f *recentFile) bool) {
	hostsFileMu.Lock()
	defer hostsFileMu.Unlock()
	if f := hostsFile(); edit(&f) {
		f.save()
	}
}

// rememberEnded notes sessions of a host that are to end.
func rememberEnded(host string, sids []string) {
	if len(sids) == 0 {
		return
	}
	editHostsFile(func(f *recentFile) bool {
		if f.Ended == nil {
			f.Ended = map[string][]string{}
		}
		for _, sid := range sids {
			if !slices.Contains(f.Ended[host], sid) {
				f.Ended[host] = append(f.Ended[host], sid)
			}
		}
		return true
	})
}

// forgetEnded takes out sessions that ended.
func forgetEnded(host string, sids []string) {
	if len(sids) == 0 {
		return
	}
	editHostsFile(func(f *recentFile) bool {
		left := slices.DeleteFunc(f.Ended[host], func(sid string) bool { return slices.Contains(sids, sid) })
		if len(left) == 0 {
			delete(f.Ended, host)
		} else {
			f.Ended[host] = left
		}
		return true
	})
}

func hostsFile() recentFile {
	var f recentFile
	if b, err := os.ReadFile(recentPath()); err == nil {
		if err := json.Unmarshal(b, &f); err != nil {
			keepDamaged(recentPath(), b, err)
		}
	}
	return f
}

func (f recentFile) keyed(name string) bool { return slices.Contains(f.Keyed, name) }

func (f recentFile) save() {
	b, _ := json.MarshalIndent(f, "", "  ")
	if err := replaceFile(recentPath(), append(b, '\n'), 0o600); err != nil {
		log.Printf("hosts: %v", err)
	}
}

func loadRecentHosts() []string { return hostsFile().Recent }

// rememberHost puts a host first among the recent ones.
func (a *App) rememberHost(name string) {
	editHostsFile(func(f *recentFile) bool {
		hosts := append([]string{name}, slices.DeleteFunc(slices.Clone(f.Recent), func(h string) bool { return h == name })...)
		if len(hosts) > recentHosts {
			hosts = hosts[:recentHosts]
		}
		if slices.Equal(hosts, f.Recent) {
			return false
		}
		f.Recent = hosts
		return true
	})
}

// hostChoices are the hosts the palette offers to open a tab on: the
// recent ones, then those of ~/.ssh/config.
func hostChoices() []string {
	hosts := loadRecentHosts()
	for _, h := range remote.ConfigHosts() {
		if !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

// loginHost opens a tab on this machine running ssh to the host, which
// can ask what Lex's ssh cannot, as whether to trust its host key; the
// link tries again as it ends.
func (a *App) loginHost(name string) {
	ssh := "ssh"
	if p := os.Getenv("LEX_SSH"); p != "" {
		ssh = strings.Fields(p)[0]
	}
	cmd := []string{ssh}
	if hc := a.hosts[name]; hc != nil && hc.link != nil {
		cmd = append(cmd, hc.link.Options()...)
	}
	info, err := a.client.Create(rex.CreateOptions{Command: append(cmd, name, "true"), Dir: a.localDir(), Cols: 80, Rows: 24})
	if err != nil {
		log.Printf("logging in to %s: %v", name, err)
		a.err = err.Error()
		return
	}
	p := &Pane{ID: a.id(), SID: info.ID, info: info, loginFor: name}
	a.attach(p, 80, 24)
	t := &Tab{ID: a.id(), Name: "Log in to " + name}
	t.Root = &Node{ID: a.id(), Pane: p}
	p.Tab, p.Node = t, t.Root
	t.setFocus(p)
	at := min(a.active+1, len(a.tabs))
	a.tabs = slices.Insert(a.tabs, at, t)
	a.active = at
	a.focusReq = p
	a.changed()
}

// loggedIn has a host's link try again, as its login pane ends.
func (a *App) loggedIn(name string) {
	if hc := a.hosts[name]; hc != nil && hc.link != nil {
		hc.link.Retry()
	}
}

// localDir is the directory a pane on this machine opens in: the focused
// pane's, when it is on this machine, or the home directory.
func (a *App) localDir() string {
	if t := a.tab(); t != nil && t.Host == "" {
		return a.currentDir()
	}
	home, _ := os.UserHomeDir()
	return home
}
