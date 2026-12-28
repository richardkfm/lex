package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lex/internal/rex"
)

// Ports of a host open on this computer, as ssh -L has them: Lex listens
// on localhost here, and connects what comes to localhost there over the
// host's link (rex.Client.DialPort). Only the user opens one, from the host
// chip or a link in a pane; Lex opens those again as it connects to the
// host, until the user stops them.

// forward is a port of a host open here.
type forward struct {
	port int
	// local is the port here: the same, unless that was taken; 0 while
	// Lex looks for one. ready is what waits for it.
	local   int
	ready   []func(local int)
	stopped bool
	tunnel  *tunnel
}

// address is where the port is reached here.
func (f *forward) address() string { return "localhost:" + strconv.Itoa(f.local) }

// openPort opens a host's port here, unless it is, remembers it, and then
// runs ready, if set, with the port it has here.
func (a *App) openPort(host string, port int, ready func(local int)) {
	hc := a.hosts[host]
	if hc == nil || !hc.usable() {
		a.err = "Lex could not forward port " + strconv.Itoa(port) + ": " + hostLabel(host) + " is offline."
		a.touch()
		return
	}
	rememberForward(host, port, true)
	a.startForward(hc, port, ready)
}

// startForward listens for a host's port.
func (a *App) startForward(hc *hostConn, port int, ready func(local int)) {
	f := hc.forward(port)
	if f != nil {
		if ready != nil {
			if f.local != 0 {
				ready(f.local)
			} else {
				f.ready = append(f.ready, ready)
			}
		}
		return
	}
	f = &forward{port: port}
	if ready != nil {
		f.ready = append(f.ready, ready)
	}
	hc.forwards = append(hc.forwards, f)
	c := hc.client
	a.touch()
	go func() {
		lns, local, err := listenHere(port)
		a.update(func() {
			if f.stopped {
				for _, ln := range lns {
					ln.Close()
				}
				return
			}
			if err != nil {
				hc.forwards = slices.DeleteFunc(hc.forwards, func(o *forward) bool { return o == f })
				a.err = "Lex could not forward port " + strconv.Itoa(port) + ": " + err.Error()
				return
			}
			f.local = local
			f.tunnel = newTunnel(lns, func() (net.Conn, error) { return c.DialPort(port) })
			for _, fn := range f.ready {
				fn(local)
			}
			f.ready = nil
		})
	}()
}

// stopPort closes a host's port here, and forgets it.
func (a *App) stopPort(hc *hostConn, f *forward) {
	rememberForward(hc.name, f.port, false)
	f.stop()
	hc.forwards = slices.DeleteFunc(hc.forwards, func(o *forward) bool { return o == f })
	a.touch()
}

func (f *forward) stop() {
	f.stopped = true
	if f.tunnel != nil {
		f.tunnel.close()
	}
}

// forward returns the host's port, if it is open here.
func (hc *hostConn) forward(port int) *forward {
	for _, f := range hc.forwards {
		if f.port == port {
			return f
		}
	}
	return nil
}

// restoreForwards opens the ports the user had open on a host.
func (a *App) restoreForwards(hc *hostConn) {
	for _, port := range hostsFile().Forwards[hc.name] {
		a.startForward(hc, port, nil)
	}
}

// rememberForward notes that a host's port is to be open here, or not.
func rememberForward(host string, port int, open bool) {
	editHostsFile(func(f *recentFile) bool {
		if slices.Contains(f.Forwards[host], port) == open {
			return false
		}
		if open {
			if f.Forwards == nil {
				f.Forwards = map[string][]int{}
			}
			f.Forwards[host] = append(f.Forwards[host], port)
			return true
		}
		left := slices.DeleteFunc(f.Forwards[host], func(p int) bool { return p == port })
		if len(left) == 0 {
			delete(f.Forwards, host)
		} else {
			f.Forwards[host] = left
		}
		return true
	})
}

// listenHere listens on localhost for a port of a host: on the same port,
// or when that is taken or the system's, on one near it.
func listenHere(port int) (lns []net.Listener, local int, err error) {
	tries := []int{port}
	if port < 1024 {
		tries = append(tries, port+8000) // 80 on 8080, 443 on 8443
	}
	last := tries[len(tries)-1]
	for i := 1; i <= 20 && last+i <= 65535; i++ {
		tries = append(tries, last+i)
	}
	for _, p := range append(tries, 0) {
		if lns, err = listenOn(p); err == nil {
			return lns, lns[0].Addr().(*net.TCPAddr).Port, nil
		}
	}
	return nil, 0, err
}

// listenOn listens on a port of localhost, 127.0.0.1 and ::1: a browser
// may take either.
func listenOn(port int) ([]net.Listener, error) {
	hosts := []string{"127.0.0.1", "::1"}
	if port != 0 {
		// Some systems let one listen on 127.0.0.1 where another program
		// has the port on every address, whose connections it would take.
		for _, h := range hosts {
			c, err := net.DialTimeout("tcp", net.JoinHostPort(h, strconv.Itoa(port)), 200*time.Millisecond)
			if err == nil {
				c.Close()
				return nil, fmt.Errorf("port %d is taken", port)
			}
		}
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(hosts[0], strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	lns := []net.Listener{ln}
	port = ln.Addr().(*net.TCPAddr).Port
	if ln, err := net.Listen("tcp", net.JoinHostPort(hosts[1], strconv.Itoa(port))); err == nil { // or a system without IPv6
		lns = append(lns, ln)
	}
	return lns, nil
}

// tunnel connects what comes to its listeners to what dial reaches.
type tunnel struct {
	lns  []net.Listener
	dial func() (net.Conn, error)

	mu     sync.Mutex
	closed bool
	conns  map[net.Conn]bool
}

func newTunnel(lns []net.Listener, dial func() (net.Conn, error)) *tunnel {
	t := &tunnel{lns: lns, dial: dial, conns: map[net.Conn]bool{}}
	for _, ln := range lns {
		go t.serve(ln)
	}
	return t
}

func (t *tunnel) serve(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			// Such as too many open files, which may pass.
			log.Printf("forwarding: %v", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go t.connect(conn)
	}
}

// keep has close end conn too, and reports whether it is not closed yet.
func (t *tunnel) keep(conn net.Conn) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.closed {
		t.conns[conn] = true
	}
	return !t.closed
}

func (t *tunnel) drop(conn net.Conn) {
	conn.Close()
	t.mu.Lock()
	delete(t.conns, conn)
	t.mu.Unlock()
}

// lingers is how long an answer may pause after the asking side said that
// it sends no more: the link can't pass that on without ending the answer.
const lingers = 30 * time.Second

// connect carries one connection.
func (t *tunnel) connect(here net.Conn) {
	defer t.drop(here)
	if !t.keep(here) {
		return
	}
	there, err := t.dial()
	if err != nil {
		return // the browser says that nothing answers
	}
	defer t.drop(there)
	if !t.keep(there) {
		return
	}
	answers := &watched{Writer: here}
	go func() {
		if _, err := io.Copy(there, here); err != nil {
			there.Close()
			return
		}
		answers.closeIdle(there, lingers)
	}()
	io.Copy(answers, there)
}

// watched is a writer that can end what feeds it once it was idle.
type watched struct {
	io.Writer
	mu    sync.Mutex
	timer *time.Timer
	after time.Duration
}

func (w *watched) Write(p []byte) (int, error) {
	w.mu.Lock()
	if w.timer != nil {
		w.timer.Reset(w.after)
	}
	w.mu.Unlock()
	return w.Writer.Write(p)
}

func (w *watched) closeIdle(c io.Closer, after time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.after, w.timer = after, time.AfterFunc(after, func() { c.Close() })
}

func (t *tunnel) close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	for _, ln := range t.lns {
		ln.Close()
	}
	for c := range t.conns {
		c.Close()
	}
}

// localURL tells whether a link printed on a host names a port of its
// localhost, and which.
func localURL(link string) (u *url.URL, port int, ok bool) {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return nil, 0, false
	}
	switch h := strings.ToLower(u.Hostname()); {
	case h == "localhost" || strings.HasSuffix(h, ".localhost"):
	case h == "127.0.0.1" || h == "0.0.0.0" || h == "::1" || h == "::":
	default:
		return nil, 0, false
	}
	switch p := u.Port(); {
	case p != "":
		port, err = strconv.Atoi(p)
	case u.Scheme == "https":
		port = 443
	default:
		port = 80
	}
	return u, port, err == nil && port > 0 && port <= 65535
}

// linkKind tells what a link printed in a pane is: its scheme, "" for a path
// or anything else without one, and whether it may open: the web's and mail
// addresses do. The system would also open the rest, and run programs: files,
// those of a share (\\host\share, file://host), other apps' own links.
func linkKind(link string) (scheme string, opens bool) {
	scheme, rest, ok := strings.Cut(link, ":")
	scheme = strings.ToLower(scheme)
	// One letter is a drive of Windows.
	if !ok || len(scheme) < 2 || strings.Trim(scheme, "abcdefghijklmnopqrstuvwxyz0123456789+-.") != "" {
		return "", false
	}
	if strings.ContainsFunc(link, unicode.IsControl) {
		return scheme, false
	}
	switch scheme {
	case "http", "https":
		return scheme, strings.HasPrefix(rest, "//")
	case "mailto":
		return scheme, true
	}
	return scheme, false
}

// openLink takes a link clicked in a pane, unless the system may open it. Of
// a remote pane, one that names a port of its machine opens through a port
// here.
func (a *App) openLink(p *Pane, link string) bool {
	if scheme, opens := linkKind(link); !opens {
		if scheme != "" {
			a.err = "Lex opens web and mail links only, and this is a “" + shorten(scheme, 20) + ":” link."
			a.touch()
		}
		return true
	}
	if p.host == "" {
		return false
	}
	u, port, ok := localURL(link)
	if !ok {
		return false
	}
	a.openPort(p.host, port, func(local int) {
		h := u.Hostname()
		if !strings.HasSuffix(strings.ToLower(h), ".localhost") {
			h = "localhost"
		}
		u.Host = net.JoinHostPort(h, strconv.Itoa(local))
		a.ctx.OpenURL(u.String())
	})
	return true
}

// browsePort opens a host's port here, and in the browser.
func (a *App) browsePort(host string, port int) {
	a.openPort(host, port, func(local int) {
		a.ctx.OpenURL("http://localhost:" + strconv.Itoa(local))
	})
}

// portRow is a port of a host: open here, listened on there, or both.
type portRow struct {
	rex.PortInfo
	fwd    *forward
	listed bool
}

// portRows are the ports of a host: those open here, then the programs of
// its user, then others.
func (hc *hostConn) portRows() []portRow {
	var rows []portRow
	for _, f := range hc.forwards {
		rows = append(rows, portRow{PortInfo: rex.PortInfo{Port: f.port}, fwd: f})
	}
	for _, p := range hc.ports {
		if i := slices.IndexFunc(rows, func(r portRow) bool { return r.Port == p.Port }); i >= 0 {
			rows[i].PortInfo, rows[i].listed = p, true
		} else {
			rows = append(rows, portRow{PortInfo: p, listed: true})
		}
	}
	rank := func(r portRow) int {
		switch {
		case r.fwd != nil:
			return 0
		case r.Program != "":
			return 1
		}
		return 2
	}
	slices.SortStableFunc(rows, func(x, y portRow) int {
		return cmp.Or(cmp.Compare(rank(x), rank(y)), cmp.Compare(x.Port, y.Port))
	})
	return rows
}

// detail says what a port is.
func (r portRow) detail(home string, known bool) string {
	var parts []string
	switch {
	case r.Program != "":
		parts = append(parts, r.Program)
		if d := shortDirIn(r.Dir, home, '/', func(a, b string) bool { return a == b }); d != "" {
			parts = append(parts, d)
		}
	case r.listed:
		parts = append(parts, "another user's program")
	case known:
		parts = append(parts, "nothing listens there now")
	}
	return strings.Join(parts, " · ")
}

// watchPorts asks a host which ports it has, every two seconds while the
// host chip's popover shows it.
func (a *App) watchPorts(hc *hostConn) {
	hc.watch++
	run := hc.watch
	var ask func()
	ask = func() {
		if hc.watch != run || a.hosts[hc.name] != hc || !a.hostOpen.Peek() || a.shownHost() != hc.name {
			return
		}
		next := func() { a.ctx.After(2*time.Second, ask) }
		if !hc.usable() {
			next()
			return
		}
		c := hc.client
		go func() {
			ports, err := c.Ports()
			a.update(func() {
				if !connectionLost(err) {
					hc.ports, hc.portsErr, hc.portsKnown = ports, err, err == nil
				}
				next()
			})
		}()
	}
	ask()
}

// portsPanel lists a host's ports in the host chip's popover, to open here.
func (a *App) portsPanel(hc *hostConn) {
	if a.ctx != nil {
		a.watchPorts(hc)
	}
	faint := s.TextColor(func() s.Color { return a.k().textFaint })
	note := func(text func() string) {
		ui.Text(text).Style(s.FontSize(11.5), s.LineHeight(1.35), faint)
	}
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text("Ports").Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(func() s.Color { return a.k().text }))
		ui.Show(func() bool { a.watch(); return len(hc.portRows()) > 0 }, func() {
			ui.ScrollView().Style(s.MaxHeight(190), s.Gap(4)).Role(ui.RoleList).Label("Ports").Children(func() {
				ui.For(func() []int {
					a.watch()
					var ports []int
					for _, r := range hc.portRows() {
						ports = append(ports, r.Port)
					}
					return ports
				}, func(port int) int { return port }, func(port int) { a.portLine(hc, port) })
			})
		}, func() {
			note(func() string {
				a.watch()
				switch {
				case errors.Is(hc.portsErr, rex.ErrNoForward):
					return "The session server there is of an older Lex. End all sessions on " + hostLabel(hc.name) + " to restart it."
				case hc.portsErr != nil:
					return hc.portsErr.Error()
				case hc.portsKnown:
					return "No program listens on a port there."
				}
				return "Looking for ports…"
			})
		})
		ui.Show(func() bool { a.watch(); return hc.portsErr == nil }, func() {
			in := ui.TextInput(hc.portField).OnSubmit(a.act(func() {
				port, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(hc.portField.Peek()), ":"))
				if err != nil || port < 1 || port > 65535 {
					a.err = "A port is a number from 1 to 65535."
					return
				}
				hc.portField.Set("")
				a.openPort(hc.name, port, nil)
			}))
			in.Placeholder("Another port").Label("Another port").Style(s.Height(26), s.FontSize(12.5))
		})
	})
}

// portLine is a port in the host chip's popover.
func (a *App) portLine(hc *hostConn, port int) {
	row := func() portRow {
		a.watch()
		for _, r := range hc.portRows() {
			if r.Port == port {
				return r
			}
		}
		return portRow{PortInfo: rex.PortInfo{Port: port}}
	}
	title := func() string {
		r := row()
		if r.fwd == nil {
			return strconv.Itoa(port)
		}
		if r.fwd.local != 0 && r.fwd.local != port {
			return fmt.Sprintf("%d → :%d", port, r.fwd.local)
		}
		return "localhost:" + strconv.Itoa(port)
	}
	n := strconv.Itoa(port)
	ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Shrink(0), s.MinHeight(32)).Children(func() {
		ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Shrink(0), s.Background(func() s.Color {
			if row().fwd != nil {
				return a.k().busy
			}
			return a.k().sep
		}))
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(title).Style(s.FontSize(12.5), s.SingleLine(true), s.TextColor(func() s.Color { return a.k().text }))
			ui.Show(func() bool { return row().detail(hc.hello.Host.Home, hc.portsKnown) != "" }, func() {
				ui.Text(func() string { return row().detail(hc.hello.Host.Home, hc.portsKnown) }).
					Style(s.FontSize(11), s.SingleLine(true), s.TextColor(func() s.Color { return a.k().textFaint }))
			})
		})
		ui.Show(func() bool { return row().fwd != nil }, func() {
			a.textButton("Stop").Label("Stop forwarding port " + n).Tooltip("Close the port on this computer").OnClick(a.act(func() {
				if f := hc.forward(port); f != nil {
					a.stopPort(hc, f)
				}
			}))
		}, func() {
			a.textButton("Forward").Label("Forward port " + n).Tooltip("Make it localhost:" + n + " on this computer").OnClick(a.act(func() {
				a.openPort(hc.name, port, nil)
			}))
		})
		a.textButton("Open").Label("Open port " + n).Tooltip("Open it in your browser").OnClick(a.act(func() { a.browsePort(hc.name, port) }))
	})
}
