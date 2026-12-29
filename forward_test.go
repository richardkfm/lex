//go:build linux

package main

import (
	"fmt"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lex/internal/rex"
)

func TestLocalURL(t *testing.T) {
	for link, want := range map[string]int{
		"http://localhost:5173/": 5173, "http://127.0.0.1:8000/a?b=c#d": 8000, "https://0.0.0.0:8443": 8443,
		"http://[::1]:3000/x": 3000, "http://localhost": 80, "https://localhost/": 443, "http://app.localhost:3000": 3000,
		"https://example.com:3000": 0, "http://192.168.1.5:5173": 0, "file:///etc/hosts": 0, "src/main.go:12": 0,
		"/home/me/x": 0, "http://localhost:99999": 0, "http://localhost.example.com:3000": 0,
	} {
		_, port, ok := localURL(link)
		if ok != (want != 0) || ok && port != want {
			t.Errorf("%s: %d, %t", link, port, ok)
		}
	}
}

func TestLinkKind(t *testing.T) {
	for link, want := range map[string]bool{
		"https://example.com/a?b=c#d": true, "HTTP://example.com": true, "https://example.com/100%": true,
		"http://localhost:5173/": true, "mailto:me@example.com": true,
		"file:///etc/passwd": false, "file://evil.example/share/x.exe": false, "smb://evil.example/share": false,
		`\\evil.example\share\x.exe`: false, `C:\Windows\x.exe`: false, "//evil.example/share": false,
		"/usr/bin/xcalc": false, "src/main.go:12": false, "-oX=1": false, "javascript:alert(1)": false,
		"vscode://file/x": false, "ms-msdt:/id x": false, "http:x.exe": false, " file:///x": false,
		"https://example.com/\nfile:///x": false, "": false,
	} {
		if _, opens := linkKind(link); opens != want {
			t.Errorf("%q opens: %t", link, opens)
		}
	}
}

// A link that shows a web address and holds something else opens nothing,
// and Lex says what it was.
func TestDisguisedLink(t *testing.T) {
	a, tt := newTestApp(t)
	tt.SetFocused(true)
	tt.Frame()
	p := a.tab().Focus
	waitFor(t, tt, "the shell", func() bool { return paneShows(p, testShell.prompt) })
	click := func(target string) {
		t.Helper()
		p.term.Feed([]byte("\x1b[H\x1b[2J" + strings.Repeat("\x1b]8;;"+target+"\x1b\\https://github.com/egoist/lex\x1b]8;;\x1b\\\r\n", 10)))
		tt.Advance(100 * time.Millisecond)
		b := p.bounds()
		at := ui.Point{X: b.X + 60, Y: b.Y + 100}
		tt.HoldModifiers(ui.Cmd)
		tt.MoveTo(at)
		tt.Press(at, ui.Cmd)
		tt.Release(at)
		tt.HoldModifiers(0)
		tt.Advance(100 * time.Millisecond)
	}
	for _, target := range []string{"file://evil.example/share/x.exe", `\\evil.example\share\x.exe`, "/usr/bin/xcalc", "vscode://file/x"} {
		a.err = ""
		click(target)
		if got := tt.OpenedURLs(); len(got) != 0 {
			t.Fatalf("%s opened %q", target, got)
		}
		if scheme, _ := linkKind(target); scheme != "" && !strings.Contains(a.err, scheme+":") {
			t.Errorf("%s: Lex says %q", target, a.err)
		}
	}
	click("https://example.com/")
	if got := tt.OpenedURLs(); !slices.Equal(got, []string{"https://example.com/"}) {
		t.Errorf("a web link opened %q", got)
	}
}

func TestListenHere(t *testing.T) {
	// A free port is taken as it is.
	probe, _ := net.Listen("tcp", "127.0.0.1:0")
	port := probe.Addr().(*net.TCPAddr).Port
	probe.Close()
	lns, local, err := listenHere(port)
	if err != nil || local != port {
		t.Fatalf("port %d is %d here: %v", port, local, err)
	}
	// One taken makes room for another.
	more, other, err := listenHere(port)
	if err != nil || other == port {
		t.Errorf("the taken port %d is %d here: %v", port, other, err)
	}
	for _, ln := range append(lns, more...) {
		ln.Close()
	}
}

// A tunnel passes the whole answer also to one that says it sends no more.
func TestTunnelHalfClose(t *testing.T) {
	lns, port, err := listenHere(20000 + os.Getpid()%20000)
	if err != nil {
		t.Fatal(err)
	}
	tn := newTunnel(lns, func() (net.Conn, error) {
		a, b := net.Pipe()
		go func() {
			b.Read(make([]byte, 100))
			time.Sleep(50 * time.Millisecond)
			b.Write([]byte("answer"))
			b.Close()
		}()
		return a, nil
	})
	defer tn.close()
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	c.Write([]byte("question"))
	c.(*net.TCPConn).CloseWrite()
	if got, _ := io.ReadAll(c); string(got) != "answer" {
		t.Errorf("got %q", got)
	}
}

// Ports of a host open here from a link in a pane and from the host chip,
// come back with the link and with the next Lex, and close when stopped.
func TestForward(t *testing.T) {
	a, tt := newRemoteTestApp(t)
	tt.SetFocused(true)
	tt.Frame()
	tab := a.newTab("test-host", "")
	a.touch()
	p := tab.Focus
	waitFor(t, tt, "the remote shell", func() bool { return paneShows(p, testShell.prompt) })
	tt.Advance(time.Second)
	hc := a.hosts["test-host"]

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "page %s", r.URL)
	}))
	defer site.Close()
	port := site.Listener.Addr().(*net.TCPAddr).Port
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	get := func(u string) string {
		res, err := client.Get(u)
		if err != nil {
			return err.Error()
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}

	// A link to the machine's localhost opens through a port here, another
	// one as this test's machine is the same.
	link := fmt.Sprintf("http://127.0.0.1:%d/a?b=c", port)
	p.term.Send([]byte("clear; for i in 1 2 3 4 5 6 7 8; do echo '" + link + "'; done\r"))
	waitFor(t, tt, "the link", func() bool { return strings.Count(p.term.Text(), link+"\n") >= 8 })
	b := p.bounds()
	at := ui.Point{X: b.X + 60, Y: b.Y + 100} // on one of the lines
	tt.HoldModifiers(ui.Cmd)
	tt.MoveTo(at)
	tt.Press(at, ui.Cmd)
	tt.Release(at)
	tt.HoldModifiers(0)
	waitFor(t, tt, "the browser", func() bool { return len(tt.OpenedURLs()) == 1 })
	opened := tt.OpenedURLs()[0]
	f := hc.forward(port)
	if want := "http://localhost:" + strconv.Itoa(f.local) + "/a?b=c"; opened != want || f.local == port {
		t.Errorf("opened %s, want %s", opened, want)
	}
	if got := get(opened); got != "page /a?b=c" {
		t.Errorf("the page: %q", got)
	}
	if a.openLink(p, "https://example.com/") {
		t.Error("a link of another site was taken")
	}

	// The host chip lists the port with its program, and stops it.
	a.hostOpen.Set(true)
	n := strconv.Itoa(port)
	waitFor(t, tt, "the port in the popover", func() bool {
		return slices.ContainsFunc(hc.portRows(), func(r portRow) bool { return r.Port == port && r.fwd != nil && r.Program != "" }) &&
			containsText(tt.Texts(), fmt.Sprintf("%d → :%d", port, f.local))
	})
	if path := os.Getenv("LEX_FORWARD_SHOT"); path != "" {
		hc.ports = []rex.PortInfo{{Port: port, Program: "vite", Dir: hc.hello.Host.Home + "/src/web"},
			{Port: 8080, Program: "python3", Dir: hc.hello.Host.Home + "/src/api"}, {Port: 5432}}
		a.touch()
		tt.Advance(time.Second)
		out, _ := os.Create(path)
		png.Encode(out, tt.Image())
		out.Close()
	}

	// The link drops and returns: the port is there again.
	t.Setenv("FAKE_SSH_FAIL", "net")
	hc.link.Reconnect()
	waitFor(t, tt, "the link to drop", func() bool { return !hc.usable() })
	if got := get(opened); strings.HasPrefix(got, "page") {
		t.Errorf("while offline: %q", got)
	}
	t.Setenv("FAKE_SSH_FAIL", "")
	hc.link.Retry()
	waitFor(t, tt, "the link to return", func() bool { return hc.usable() })
	if got := get(opened); got != "page /a?b=c" {
		t.Errorf("after the link returned: %q", got)
	}

	// The next connection opens it by itself.
	a.hostOpen.Set(false)
	a.disconnectHost("test-host")
	tt.Frame()
	if _, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(f.local)); err == nil {
		t.Error("the port is open after Disconnect")
	}
	a.newTab("test-host", "")
	a.touch()
	waitFor(t, tt, "the port to open again", func() bool {
		hc = a.hosts["test-host"]
		f = hc.forward(port)
		return f != nil && f.local != 0
	})
	if got := get("http://localhost:" + strconv.Itoa(f.local) + "/again"); got != "page /again" {
		t.Errorf("after connecting again: %q", got)
	}

	a.hostOpen.Set(true)
	waitFor(t, tt, "the popover", func() bool { return containsText(tt.Texts(), fmt.Sprintf("%d → :%d", port, f.local)) })
	tt.Advance(time.Second) // the popover settles
	if err := tt.Click("Stop forwarding port " + n); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "the port to close", func() bool { return hc.forward(port) == nil })
	if got := get("http://localhost:" + strconv.Itoa(f.local)); !strings.Contains(got, "refused") {
		t.Errorf("after Stop: %q", got)
	}
	if got := hostsFile().Forwards; len(got) != 0 {
		t.Errorf("still remembered: %v", got)
	}

	// Another port, typed.
	if err := tt.Focus("Another port"); err != nil {
		t.Fatal(err)
	}
	tt.Type(n)
	tt.Key(0, ui.KeyEnter)
	waitFor(t, tt, "the typed port", func() bool { f := hc.forward(port); return f != nil && f.local != 0 })
}
