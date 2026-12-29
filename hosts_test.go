//go:build linux

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"lex/internal/remote"
	"lex/internal/rex"
)

// fakeSSH runs the command on this machine, as a user whose home is
// $FAKE_HOME; $FAKE_SSH_FAIL=net has it fail as ssh does when the host
// cannot be reached (internal/remote's tests have the same).
// $FAKE_SSH_ASK has it ask for the password $FAKE_SSH_PASSWORD and the
// code $FAKE_SSH_CODE, through $SSH_ASKPASS, counting in $FAKE_HOME/asked,
// unless the key given with -i is in $FAKE_HOME/.ssh/authorized_keys; and
// fail under BatchMode.
const fakeSSH = `#!/bin/sh
case "$FAKE_SSH_FAIL" in
net) echo "ssh: connect to host host port 22: Connection refused" >&2; exit 255;;
esac
key= prev=
for x in "$@"; do
	[ "$x" = -- ] && break
	[ "$prev" = -i ] && key=$x
	prev=$x
done
keyed() {
	[ -n "$key" ] && [ -f "$key.pub" ] && grep -qF "$(cut -d' ' -f2 "$key.pub")" "$FAKE_HOME/.ssh/authorized_keys" 2>/dev/null
}
if [ -n "$FAKE_SSH_ASK" ] && ! keyed; then
	case " $* " in *" BatchMode=yes "*) echo "me@host: Permission denied (publickey,password,keyboard-interactive)." >&2; exit 255;; esac
	echo asked >> "$FAKE_HOME/asked"
	for try in 1 2 3; do
		a=$("$SSH_ASKPASS" "me@host's password: ") && [ "$a" = "$FAKE_SSH_PASSWORD" ] && break
		[ -n "$a" ] && [ $try != 3 ] || { echo "me@host: Permission denied (password)." >&2; exit 255; }
	done
	a=$("$SSH_ASKPASS" "(me@host) Verification code: ") && [ "$a" = "$FAKE_SSH_CODE" ] ||
		{ echo "me@host: Permission denied (keyboard-interactive)." >&2; exit 255; }
fi
while [ "$1" != "--" ]; do shift; done
shift 2
HOME="$FAKE_HOME" exec /bin/sh -c "$1"
`

var (
	remoteOnce sync.Once
	remoteErr  error
)

// remoteSetup builds the server Lex puts on machines, for this one, and
// writes the fake ssh, once.
func remoteSetup(t *testing.T) (servers, ssh string) {
	t.Helper()
	remoteOnce.Do(func() {
		remoteDir, remoteErr = os.MkdirTemp("", "lex-servers")
		if remoteErr != nil {
			return
		}
		arch := filepath.Join(remoteDir, "servers", "linux-"+runtime.GOARCH)
		os.MkdirAll(arch, 0o755)
		gobin, err := exec.LookPath("go")
		if err != nil {
			gobin = filepath.Join(runtime.GOROOT(), "bin", "go")
		}
		build := exec.Command(gobin, "build", "-o", filepath.Join(arch, "lex-server"), "lex/cmd/lex-server")
		build.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := build.CombinedOutput(); err != nil {
			remoteErr = fmt.Errorf("building lex-server: %v\n%s", err, out)
			return
		}
		lib, err := terminal.LibraryPath()
		if err != nil {
			remoteErr = err
			return
		}
		b, err := os.ReadFile(lib)
		if err == nil {
			err = os.WriteFile(filepath.Join(arch, "libghostty-vt.so"), b, 0o644)
		}
		if err == nil {
			err = os.WriteFile(filepath.Join(remoteDir, "ssh"), []byte(fakeSSH), 0o755)
		}
		remoteErr = err
	})
	if remoteErr != nil {
		t.Fatal(remoteErr)
	}
	return filepath.Join(remoteDir, "servers"), filepath.Join(remoteDir, "ssh")
}

// newRemoteTestApp is newTestApp, with a fake machine to open tabs on.
func newRemoteTestApp(t *testing.T) (*App, *ui.Tester) {
	servers, ssh := remoteSetup(t)
	home := testDir(t)
	t.Setenv("LEX_SSH", ssh)
	t.Setenv("LEX_REMOTE_SERVERS", servers)
	t.Setenv("FAKE_HOME", home)
	t.Setenv("FAKE_SSH_FAIL", "")
	t.Setenv("FAKE_SSH_ASK", "")
	a, tt := newTestApp(t)
	t.Cleanup(func() {
		a.closeHosts()
		endMachine(t, servers)
		os.RemoveAll(home)
	})
	return a, tt
}

// endMachine ends the fake machine's server, through a link of its own
// once the window's are closed: a window that still shows panes would
// connect again, and start another server with new shells for them.
func endMachine(t *testing.T, servers string) {
	os.Setenv("FAKE_SSH_FAIL", "")
	os.Setenv("FAKE_SSH_ASK", "")
	link, err := remote.New("test-host", remote.Options{Servers: servers})
	if err != nil {
		t.Error(err)
		return
	}
	defer link.Close()
	c, err := rex.ConnectWith(rex.Options{Dial: link.Dial})
	if err != nil {
		t.Errorf("the machine's server goes on: %v", err)
		return
	}
	defer c.Close()
	c.Shutdown()
	select {
	case <-c.Closed():
	case <-time.After(5 * time.Second):
		t.Error("the machine's server does not end")
	}
}

// A tab opened on a host runs its panes there: they show that they wait
// for it, then a shell; one split from it runs there too; as the link
// drops they say so, and come back with their screens; and the next
// launch attaches to them again.
func TestRemoteTab(t *testing.T) {
	a, tt := newRemoteTestApp(t)
	tt.Frame()

	// The palette's New Tab on Host… asks for a host, and opens a tab on
	// the one typed.
	a.openPalette()
	tt.Frame()
	tt.Type("new tab on host")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !a.paletteHosts || !a.paletteOpen.Peek() {
		t.Fatal("New Tab on Host… did not ask for a host")
	}
	tt.Type("test-host")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tab := a.tab()
	if tab.Host != "test-host" {
		t.Fatalf("the new tab is on %q", tab.Host)
	}
	p := tab.Focus
	waitFor(t, tt, "the remote shell", func() bool { return paneShows(p, testShell.prompt) })
	if _, detail := p.label(); !strings.HasPrefix(detail, "test-host") {
		t.Errorf("the remote pane's label %q names no host", detail)
	}
	if tn := p.tint(colorsFor(true)); !tn.on || tn.chip != "Remote" {
		t.Errorf("the remote pane's tint %+v", tn)
	}
	p.stream.Write([]byte("echo fi''rst\n"))
	waitFor(t, tt, "the remote shell's output", func() bool { return paneShows(p, "first") })

	// A pane split from it runs on the host too.
	a.split(false)
	q := tab.Focus
	waitFor(t, tt, "the split's shell", func() bool { return paneShows(q, testShell.prompt) })
	if q.host != "test-host" || q.SID == "" || q.SID == p.SID {
		t.Fatalf("the split pane: host %q, session %q", q.host, q.SID)
	}
	tt.Advance(time.Second) // the panes settle in their new places

	// The network goes, and stays away a while: the panes say so.
	hc := a.hosts["test-host"]
	t.Setenv("FAKE_SSH_FAIL", "net")
	hc.link.Reconnect()
	waitFor(t, tt, "the panes to say the host is offline", func() bool {
		return containsText(tt.Texts(), "Lex cannot reach test-host")
	})
	if word, _, ok := a.hostState("test-host"); ok || word != "Offline" {
		t.Errorf("host state %q while offline", word)
	}
	// It comes back, and the panes with what printed meanwhile.
	t.Setenv("FAKE_SSH_FAIL", "")
	if err := tt.Click("Reconnect"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "the host to come back", func() bool { _, _, ok := a.hostState("test-host"); return ok })
	// What is typed while the pane attaches again is dropped: type until
	// it shows.
	typed := time.Time{}
	waitFor(t, tt, "the shell after the link came back", func() bool {
		if time.Since(typed) > 500*time.Millisecond {
			p.stream.Write([]byte("echo ag''ain\n"))
			typed = time.Now()
		}
		return paneShows(p, "again")
	})
	waitFor(t, tt, "the overlay to go", func() bool { return !containsText(tt.Texts(), "Lex cannot reach") })

	// The next launch attaches to the host's sessions.
	a.saveNow()
	b := &App{client: a.client}
	t.Cleanup(b.closeHosts)
	if !b.restore() {
		t.Fatal("nothing restored")
	}
	var rt *Tab
	for _, bt := range b.tabs {
		if bt.Host == "test-host" {
			rt = bt
		}
	}
	if rt == nil {
		t.Fatal("the remote tab was not restored")
	}
	bt := ui.NewTester(b.view, 1000, 620)
	defer bt.Close()
	rp := rt.panes()
	waitFor(t, bt, "the restored panes", func() bool {
		return len(rp) == 2 && rp[0].SID == p.SID && rp[1].SID == q.SID && paneShows(rp[0], "again")
	})
	if rp[0].restored || len(b.tabs) != len(a.tabs) {
		t.Errorf("restored %d tabs, the pane made anew: %v", len(b.tabs), rp[0].restored)
	}

	// Closing the tab ends its sessions, and the link once no tab is on
	// the host.
	b.closeHosts()
	a.closeTab(tab)
	waitFor(t, tt, "the link to go", func() bool { return a.hosts["test-host"] == nil })
	link, err := remote.New("test-host", remote.Options{Servers: os.Getenv("LEX_REMOTE_SERVERS")})
	if err != nil {
		t.Fatal(err)
	}
	defer link.Close()
	c, err := rex.ConnectWith(rex.Options{Dial: link.Dial})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		c.Shutdown()
		c.Close()
	}()
	if infos, err := c.List(); err != nil || len(infos) != 0 {
		t.Errorf("the host's sessions after closing their tab: %v %v", infos, err)
	}
}

// A host whose server is of another Lex says so, and is not used.
func TestHostOfAnotherLex(t *testing.T) {
	hc := &hostConn{name: "h"}
	a := &App{}
	a.takeHello(hc, rex.Hello{Version: rex.ProtocolVersion + 1}, nil)
	if hc.err == "" || !strings.Contains(hc.err, "another version of Lex") {
		t.Errorf("err %q", hc.err)
	}
}

// A host whose server Lex does not ship (arm64, for a package) asks
// before Lex downloads it, then runs as any.
func TestRemoteTabDownloads(t *testing.T) {
	servers, _ := remoteSetup(t)
	tgz, id, err := remote.Pack(filepath.Join(servers, "linux-"+runtime.GOARCH))
	if err != nil {
		t.Fatal(err)
	}
	var gets atomic.Int32
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets.Add(1)
		w.Write(tgz)
	}))
	defer hs.Close()
	fetched := t.TempDir()
	h := sha256.Sum256(tgz)
	b, _ := json.Marshal(remote.Manifest{ID: id, URL: hs.URL + "/lex-server.tar.gz", SHA256: hex.EncodeToString(h[:]), Size: int64(len(tgz))})
	if err := os.WriteFile(filepath.Join(fetched, "linux-"+runtime.GOARCH+".json"), b, 0o644); err != nil {
		t.Fatal(err)
	}

	a, tt := newRemoteTestApp(t)
	t.Setenv("LEX_REMOTE_SERVERS", fetched)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	tab := a.newTab("test-host", "")
	p := tab.Focus
	waitFor(t, tt, "the pane to ask", func() bool { return containsText(tt.Texts(), "Lex can download the one for") })
	if word, _, _ := a.hostState("test-host"); word != "Needs server" {
		t.Errorf("host state %q", word)
	}
	if n := gets.Load(); n != 0 {
		t.Fatalf("%d downloads before asked", n)
	}
	if err := tt.Click("Download"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "the remote shell", func() bool { return paneShows(p, testShell.prompt) })
	if n := gets.Load(); n != 1 {
		t.Errorf("%d downloads", n)
	}
	waitFor(t, tt, "the notice to go", func() bool { return !containsText(tt.Texts(), "Lex can download") })
}

// bridgeOf returns the process of the bridge that runs for the home of the
// tests' ssh.
func bridgeOf(t *testing.T, home string) *os.Process {
	t.Helper()
	files, _ := filepath.Glob("/proc/[0-9]*/cmdline")
	for _, f := range files {
		b, _ := os.ReadFile(f)
		if s := string(b); strings.HasPrefix(s, home) && strings.Contains(s, "lex-server\x00bridge") {
			pid, _ := strconv.Atoi(filepath.Base(filepath.Dir(f)))
			p, err := os.FindProcess(pid)
			if err != nil {
				t.Fatal(err)
			}
			return p
		}
	}
	t.Fatal("no bridge runs")
	return nil
}

// A pane closed, and one made, while the link hangs and nobody noticed
// yet: the session ends and the pane gets its own once the link is back.
func TestRemoteHungLink(t *testing.T) {
	a, tt := newRemoteTestApp(t)
	home := os.Getenv("FAKE_HOME")
	tab := a.newTab("test-host", "")
	first := tab.Focus
	waitFor(t, tt, "the shell", func() bool { return paneShows(first, testShell.prompt) })
	a.split(false)
	closed := tab.Focus
	waitFor(t, tt, "the split", func() bool { return paneShows(closed, testShell.prompt) })

	bridge := bridgeOf(t, home)
	bridge.Signal(syscall.SIGSTOP)
	a.closePane(closed)
	a.split(false)
	made := tab.Focus
	time.Sleep(300 * time.Millisecond) // both requests are on their way
	tt.Frame()
	bridge.Kill()
	waitFor(t, tt, "the new pane", func() bool { return made.failed != "" || paneShows(made, testShell.prompt) })
	if made.failed != "" {
		t.Errorf("the new pane failed: %s", made.failed)
	}
	waitFor(t, tt, "the closed pane's session to end", func() bool {
		infos, err := a.hosts["test-host"].client.List()
		return err == nil && !slices.ContainsFunc(infos, func(in rex.SessionInfo) bool { return in.ID == closed.SID })
	})
}

// A link that drops while a pane attaches to a session that runs already, as
// one restored does: the session goes on, and the pane shows it once the link
// is back.
func TestRemoteDropAsAttaching(t *testing.T) {
	a, tt := newRemoteTestApp(t)
	home := os.Getenv("FAKE_HOME")
	first := a.newTab("test-host", "").Focus
	waitFor(t, tt, "the shell", func() bool { return paneShows(first, testShell.prompt) })
	hc := a.hosts["test-host"]
	in, err := hc.client.Create(rex.CreateOptions{Command: []string{testShell.path}, Dir: "/tmp", Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	hc.live[in.ID] = in

	bridge := bridgeOf(t, home)
	bridge.Signal(syscall.SIGSTOP)
	var p *Pane
	a.splitWith(false, func(cols, rows int) *Pane {
		p = a.remotePane("test-host", "", in.ID, cols, rows, false)
		return p
	})
	if p.SID != in.ID {
		t.Fatalf("the pane has session %q, not %s", p.SID, in.ID)
	}
	time.Sleep(600 * time.Millisecond) // its attach is on its way
	tt.Frame()
	bridge.Kill()
	waitFor(t, tt, "the pane to show its session, or close", func() bool { return p.closed || paneShows(p, testShell.prompt) })
	if p.closed {
		t.Error("the pane closed")
	}
	if !slices.Contains(liveOn(a, "test-host"), in.ID) {
		t.Error("its session ended")
	}
}

// A link that drops as Lex opens, before the host's server said which
// sessions it has: the restored pane gets its own back, not a new one.
func TestRemoteRestoreFlaky(t *testing.T) {
	a, tt := newRemoteTestApp(t)
	home := os.Getenv("FAKE_HOME")
	p := a.newTab("test-host", "").Focus
	waitFor(t, tt, "the shell", func() bool { return paneShows(p, testShell.prompt) })
	a.saveNow()

	flaky := filepath.Join(home, "ssh")
	script := "#!/bin/sh\nif [ ! -e '" + home + "/dropped' ]; then touch '" + home + "/dropped'; echo lex-ok; sleep 0.2; exit 255; fi\nexec '" + os.Getenv("LEX_SSH") + "' \"$@\"\n"
	if err := os.WriteFile(flaky, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEX_SSH", flaky)
	b := &App{client: a.client}
	t.Cleanup(b.closeHosts)
	if !b.restore() {
		t.Fatal("nothing restored")
	}
	bt := ui.NewTester(b.view, 1000, 620)
	defer bt.Close()
	var restored *Pane
	for _, tab := range b.tabs {
		if tab.Host == "test-host" {
			restored = tab.panes()[0]
		}
	}
	waitFor(t, bt, "the pane's session", func() bool { return restored.SID != "" })
	if restored.SID != p.SID {
		t.Errorf("the pane got session %s, not its own, %s", restored.SID, p.SID)
	}
}

// liveOn lists the live sessions of a host.
func liveOn(a *App, name string) (ids []string) {
	infos, err := a.hosts[name].client.List()
	if err != nil {
		return []string{err.Error()}
	}
	for _, in := range infos {
		if !in.Exited {
			ids = append(ids, in.ID)
		}
	}
	return ids
}

// A pane closed while its host is offline, before Lex quits: its session
// ends as the next Lex connects to the host, and gets no tab there.
func TestRemoteCloseThenQuit(t *testing.T) {
	a, tt := newRemoteTestApp(t)
	tab := a.newTab("test-host", "")
	kept := tab.Focus
	waitFor(t, tt, "the shell", func() bool { return paneShows(kept, testShell.prompt) })
	a.split(false)
	closed := tab.Focus
	waitFor(t, tt, "the split", func() bool { return paneShows(closed, testShell.prompt) })

	t.Setenv("FAKE_SSH_FAIL", "net")
	a.hosts["test-host"].link.Reconnect()
	waitFor(t, tt, "the host to be offline", func() bool { return !a.hosts["test-host"].usable() })
	a.closePane(closed)
	a.saveNow()
	a.closeHosts()

	t.Setenv("FAKE_SSH_FAIL", "")
	b := &App{client: a.client}
	t.Cleanup(b.closeHosts)
	if !b.restore() {
		t.Fatal("nothing restored")
	}
	bt := ui.NewTester(b.view, 1000, 620)
	defer bt.Close()
	waitFor(t, bt, "the host", func() bool { hc := b.hosts["test-host"]; return hc != nil && hc.usable() })
	waitFor(t, bt, "the closed session to end", func() bool {
		ids := liveOn(b, "test-host")
		return len(ids) == 1 && ids[0] == kept.SID
	})
	waitFor(t, bt, "nothing left to end", func() bool { return len(hostsFile().Ended) == 0 })
	for _, tab := range b.tabs {
		for _, p := range tab.panes() {
			if p.SID == closed.SID {
				t.Error("the closed session got a tab")
			}
		}
	}
}

// End All Sessions while the link hangs and nobody noticed: they end once
// it is back.
func TestRemoteEndHung(t *testing.T) {
	a, tt := newRemoteTestApp(t)
	home := os.Getenv("FAKE_HOME")
	p := a.newTab("test-host", "").Focus
	waitFor(t, tt, "the shell", func() bool { return paneShows(p, testShell.prompt) })
	bridge := bridgeOf(t, home)
	bridge.Signal(syscall.SIGSTOP)
	a.endHost("test-host")
	time.Sleep(200 * time.Millisecond)
	bridge.Kill()
	waitFor(t, tt, "the sessions to end", func() bool { return len(hostsFile().Ended) == 0 && a.hosts["test-host"] == nil })

	// A look at the host by another Lex.
	q := a.newTab("test-host", "").Focus
	waitFor(t, tt, "a new shell", func() bool { return paneShows(q, testShell.prompt) })
	if ids := liveOn(a, "test-host"); len(ids) != 1 || ids[0] != q.SID {
		t.Errorf("sessions %v, want %s only", ids, q.SID)
	}
}

// A machine whose server cannot start says why in the pane.
func TestRemoteServerRefused(t *testing.T) {
	a, tt := newRemoteTestApp(t)
	home := os.Getenv("FAKE_HOME")
	state := filepath.Join(home, ".local", "state")
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "lex"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	p := a.newTab("test-host", "").Focus
	waitFor(t, tt, "the reason", func() bool { return containsText(tt.Texts(), "not a directory") })

	// And goes on once it can.
	if err := os.Remove(filepath.Join(state, "lex")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for !paneShows(p, testShell.prompt) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		tt.Frame()
	}
	if !paneShows(p, testShell.prompt) {
		t.Errorf("no shell: %q", tt.Texts())
	}
}

// On a remote machine, with no window open, a pane opens another beside
// it, waits for it, reads what it says and closes it; the next one it
// opens shows as the window opens.
func TestAgentOpensPane(t *testing.T) {
	a, tt := newRemoteTestApp(t)
	home := os.Getenv("FAKE_HOME")
	p := a.newTab("test-host", "").Focus
	waitFor(t, tt, "the remote pane", func() bool { return !p.pending && p.term != nil && p.SID != "" })
	a.saveNow()
	time.Sleep(200 * time.Millisecond) // it goes to the servers

	script := `set -x
id=$(lex split down -- sh -c 'sleep 1; echo the answer is 42; exit 5')
lex wait $id --timeout 20 > result; echo $? > code
lex capture $id > answer
lex close "$LEX_SESSION" 2> refused
lex close $id
lex split -- sleep 60 > left
echo over > over
`
	if err := os.WriteFile(filepath.Join(home, "agent.sh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	c := a.hosts["test-host"].client
	if err := c.SendEnter(p.SID, []byte("cd "+home+" && sh agent.sh"), false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	a.closeHosts() // the window closes, and the user's computer is off
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(home, name))
		return strings.TrimSpace(string(b))
	}
	for end := time.Now().Add(20 * time.Second); read("over") == "" && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
	if read("result") != "failed: exited with code 5" || read("code") != "4" || !strings.Contains(read("answer"), "the answer is 42") ||
		!strings.Contains(read("refused"), "--force") || read("left") == "" {
		t.Fatalf("result %q, code %q, answer %q, refused %q, left %q", read("result"), read("code"), read("answer"), read("refused"), read("left"))
	}

	b := &App{client: a.client}
	t.Cleanup(b.closeHosts)
	if !b.restore() {
		t.Fatal("nothing restored")
	}
	bt := ui.NewTester(b.view, 1000, 620)
	defer bt.Close()
	waitFor(t, bt, "the pane it left", func() bool {
		q := b.paneOf("test-host", read("left"))
		return q != nil && len(q.Tab.panes()) == 2 && b.paneOf("test-host", p.SID) == q.Tab.Root.A.Pane
	})
}

// Lex asks once for each machine with agents whether to install the skill
// there, writes nothing before a yes, and updates it from then on.
func TestHostSkill(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "") // before the machine starts
	a, tt := newRemoteTestApp(t)
	home := os.Getenv("FAKE_HOME")
	os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	os.MkdirAll(filepath.Join(home, ".config/opencode"), 0o755)
	read := func(dir string) string {
		b, _ := os.ReadFile(filepath.Join(home, dir, "skills/lex-panes/SKILL.md"))
		return string(b)
	}
	const question = "Teach Claude Code and OpenCode on test-host"
	asks := func() bool { return containsText(tt.Texts(), question) }
	p := a.newTab("test-host", "").Focus
	waitFor(t, tt, "the question", func() bool { return p.SID != "" && asks() })
	if read(".claude") != "" || read(".agents") != "" {
		t.Error("written before the answer")
	}
	a.selectTab(0)
	tt.Frame()
	if asks() {
		t.Error("asked in a tab of this computer")
	}
	a.selectTab(1)
	tt.Frame()
	click := clicker(t, tt)
	click("Install")
	waitFor(t, tt, "the skill", func() bool { return read(".claude") == string(agentSkill) && read(".agents") == string(agentSkill) })
	waitFor(t, tt, "the answer kept", func() bool { return hostsFile().Skill["test-host"] && !asks() })

	// The next launch asks nothing, and writes the skill of its Lex.
	os.WriteFile(filepath.Join(home, ".claude/skills/lex-panes/SKILL.md"), []byte(agentSkillMark+" an earlier one -->"), 0o644)
	a.saveNow()
	a.closeHosts()
	b := &App{client: a.client}
	t.Cleanup(b.closeHosts)
	if !b.restore() {
		t.Fatal("nothing restored")
	}
	bt := ui.NewTester(b.view, 1000, 620)
	defer bt.Close()
	waitFor(t, bt, "the update", func() bool { return read(".claude") == string(agentSkill) })
	waitFor(t, bt, "the state", func() bool { hc := b.hosts["test-host"]; return hc.skill != nil && hc.skill.Installed })
	if containsText(bt.Texts(), question) {
		t.Error("asked again")
	}

	// The host chip's popover removes it, for good.
	b.hostOpen.Set(true)
	bt.Frame()
	if !containsText(bt.Texts(), "Skill for agents") {
		t.Fatalf("no row in the popover: %q", bt.Texts())
	}
	b.setSkill("test-host", false)
	waitFor(t, bt, "the removal", func() bool { return read(".claude") == "" && read(".agents") == "" })
	waitFor(t, bt, "the answer", func() bool { yes, ok := hostsFile().Skill["test-host"]; return ok && !yes })
}

// After Don't Install, a machine is not asked about again.
func TestDeclineSkill(t *testing.T) {
	t.Setenv("CODEX_HOME", "")
	a, tt := newRemoteTestApp(t)
	home := os.Getenv("FAKE_HOME")
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	a.newTab("test-host", "")
	waitFor(t, tt, "the question", func() bool { return containsText(tt.Texts(), "Teach Codex on test-host") })
	clicker(t, tt)("Don't Install")
	if yes, ok := hostsFile().Skill["test-host"]; !ok || yes || a.skillOffer() != "" {
		t.Error("the answer is not kept")
	}
	hc := a.hosts["test-host"]
	hc.skillAsked, hc.skill = false, nil
	a.checkSkill(hc)
	waitFor(t, tt, "the state", func() bool { return hc.skill != nil })
	if a.skillOffer() != "" {
		t.Error("asked again")
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "AGENTS.md")); !os.IsNotExist(err) {
		t.Error("something was written")
	}
}

// After an update of Lex, the session server a machine runs is replaced
// once the user says so, under what runs there.
func TestHostUpdate(t *testing.T) {
	saved, version := prefs, ownVersion
	t.Cleanup(func() { prefs, ownVersion = saved, version })
	prefs = settings{FontSize: defaultFontSize}
	a, tt := newRemoteTestApp(t)
	servers := os.Getenv("LEX_REMOTE_SERVERS")
	os.WriteFile(filepath.Join(os.Getenv("FAKE_HOME"), ".profile"), []byte("PS1='$ '\n"), 0o644)
	a.newHostTab("test-host")
	p := a.tab().Focus
	waitFor(t, tt, "the shell", func() bool { return !p.pending && paneShows(p, "$") })
	if hc := a.hosts["test-host"]; hc.oldServer || hc.offerUpdate {
		t.Fatalf("an update offered to its own server, %s", hc.hello.Exe)
	}
	p.stream.Write([]byte("V=kept; echo here\n"))
	waitFor(t, tt, "the output", func() bool { return paneShows(p, "\nhere") })
	sid := p.SID

	// update has Lex come with another server, which a byte at the end
	// makes it, and connect again.
	update := func(name string) {
		t.Helper()
		arch := "linux-" + runtime.GOARCH
		next := filepath.Join(t.TempDir(), name)
		os.MkdirAll(filepath.Join(next, arch), 0o755)
		for _, f := range []string{"lex-server", "libghostty-vt.so"} {
			b, err := os.ReadFile(filepath.Join(servers, arch, f))
			if err != nil {
				t.Fatal(err)
			}
			if f == "lex-server" {
				b = append(b, name...)
			}
			os.WriteFile(filepath.Join(next, arch, f), b, 0o755)
		}
		t.Setenv("LEX_REMOTE_SERVERS", next)
		a.disconnectHost("test-host")
		waitFor(t, tt, "the host to go", func() bool { return a.hosts["test-host"] == nil })
		a.newHostTab("test-host")
		waitFor(t, tt, "the session", func() bool {
			for i, tab := range a.tabs {
				for _, q := range tab.panes() {
					if q.SID == sid && !q.pending && paneShows(q, "$") {
						p, a.active = q, i
						return true
					}
				}
			}
			return false
		})
	}
	goesOn := func(word string) {
		t.Helper()
		p.stream.Write([]byte("echo " + word + "-$V\n"))
		waitFor(t, tt, word, func() bool { return paneShows(p, word+"-kept") })
		if p.closed || p.SID != sid || !a.hosts["test-host"].usable() {
			t.Errorf("the pane: %+v", p)
		}
	}
	update("two")
	hc := a.hosts["test-host"]
	waitFor(t, tt, "the offer", func() bool {
		return containsText(tt.Texts(), "test-host still runs the session server of an older Lex")
	})
	old := hc.hello
	goesOn("before")
	clicker(t, tt)("Update")
	waitFor(t, tt, "the update", func() bool { return !hc.updating && !hc.oldServer })
	if h := hc.hello; a.err != "" || h.Exe == old.Exe || h.PID != old.PID || !hc.link.Ours(h.Exe) {
		t.Fatalf("%q, %+v; before %+v", a.err, h, old)
	}
	if containsText(tt.Texts(), "older Lex") {
		t.Error("the offer stays")
	}
	goesOn("after")

	// By itself with the setting, but only to a newer version.
	prefs.UpdateServers = true
	update("three")
	hc = a.hosts["test-host"]
	waitFor(t, tt, "the offer again", func() bool { return hc.offerUpdate })
	ownVersion = func() string { return "99.0.0" }
	update("four")
	hc = a.hosts["test-host"]
	waitFor(t, tt, "the update by itself", func() bool { return hc.hello.PID != 0 && !hc.updating && !hc.oldServer })
	goesOn("last")
}

func TestCompareVersions(t *testing.T) {
	for _, tt := range []struct {
		v, w string
		want int
	}{{"1.2.3", "1.2.3", 0}, {"1.2.3", "1.10.0", -1}, {"0.13.0", "0.12.9", 1}, {"", "0.0.0", 0}, {"1.2", "1.2.1", -1}, {"1.2.3-dev", "1.2.3", 0}} {
		if got := compareVersions(tt.v, tt.w); max(-1, min(got, 1)) != tt.want {
			t.Errorf("%q and %q: %d", tt.v, tt.w, got)
		}
	}
}

// A machine that restarts while the window shows its panes: they come back
// as new shells where they were, and offer to go on with their agents.
func TestHostReboots(t *testing.T) {
	saved := prefs
	t.Cleanup(func() { prefs = saved })
	prefs = settings{FontSize: defaultFontSize}
	a, tt := newRemoteTestApp(t)
	home := os.Getenv("FAKE_HOME")
	work, runs := filepath.Join(home, "work"), filepath.Join(home, "runs")
	os.MkdirAll(filepath.Join(home, "bin"), 0o755)
	os.MkdirAll(work, 0o755)
	os.WriteFile(filepath.Join(home, "bin", "opencode"), []byte("#!/bin/sh\necho \"run $*\" >>"+runs+"\nwhile :; do sleep 0.1; done\n"), 0o755)
	os.WriteFile(filepath.Join(home, ".profile"), []byte("PATH=$HOME/bin:$PATH\nPS1='$ '\n"), 0o644)

	a.newHostTab("test-host")
	tab := a.tab()
	p := tab.Focus
	waitFor(t, tt, "the shell", func() bool { return !p.pending && paneShows(p, "$") })
	a.split(false)
	q := tab.Focus
	waitFor(t, tt, "the other shell", func() bool { return !q.pending && paneShows(q, "$") })
	p.stream.Write([]byte("cd " + work + " && opencode\n"))
	waitFor(t, tt, "the agent", func() bool { return p.info.Agent == "opencode" })
	// One the lex command opened, in which no agent runs, goes.
	c := a.hosts["test-host"].client
	if _, err := c.Create(rex.CreateOptions{Command: []string{"sleep", "600"}, Place: &rex.Place{Beside: q.SID}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "the opened pane", func() bool { return len(tab.panes()) == 3 })
	time.Sleep(500 * time.Millisecond) // it attaches

	reboot := func() {
		t.Helper()
		h, err := a.hosts["test-host"].client.Hello()
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Kill(h.PID, syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
	}
	was, other := p.SID, q.SID
	reboot()
	waitFor(t, tt, "the panes to come back", func() bool {
		return !p.pending && !q.pending && p.SID != was && q.SID != other && paneShows(p, "$") && paneShows(q, "$")
	})
	waitFor(t, tt, "the opened pane to go", func() bool { return len(tab.panes()) == 2 })
	if a.tab() != tab || p.closed || q.closed {
		t.Fatal("the tab went")
	}
	waitFor(t, tt, "the offer", func() bool { return containsText(tt.Texts(), "OpenCode ran here before the restart") })
	if !containsText(tt.Texts(), "opencode --continue") || p.info.Dir != work || q.info.Resume != nil {
		t.Errorf("in %s; the other pane %+v; texts %q", p.info.Dir, q.info.Resume, tt.Texts())
	}
	clicker(t, tt)("Resume")
	waitFor(t, tt, "the agent again", func() bool {
		b, _ := os.ReadFile(runs)
		return string(b) == "run \nrun --continue\n" && p.info.Agent == "opencode"
	})
	if containsText(tt.Texts(), "ran here before") {
		t.Error("the offer stays")
	}

	// With the setting on, it goes on by itself.
	prefs.ResumeAgents = true
	reboot()
	waitFor(t, tt, "the agent by itself", func() bool {
		b, _ := os.ReadFile(runs)
		return strings.Count(string(b), "--continue") == 2 && p.info.Agent == "opencode"
	})

	// Closing the pane forgets it.
	a.closePane(p)
	waitFor(t, tt, "the agent forgotten", func() bool {
		var b []byte
		filepath.WalkDir(home, func(path string, _ fs.DirEntry, _ error) error {
			if filepath.Base(path) == "resume.json" {
				b, _ = os.ReadFile(path)
			}
			return nil
		})
		return string(b) == "{}"
	})
}

// Lex opened and quit while a host is away forgets none of its sessions, and
// a pane closed meanwhile ends its own: the next launch shows the others
// where they were.
func TestRemoteRestoreOffline(t *testing.T) {
	a, tt := newRemoteTestApp(t)
	tab := a.newTab("test-host", "")
	tab.Name = "work"
	left := tab.Focus
	waitFor(t, tt, "the shell", func() bool { return paneShows(left, testShell.prompt) })
	a.split(true)
	right := tab.Focus
	waitFor(t, tt, "the split", func() bool { return paneShows(right, testShell.prompt) })
	a.split(false)
	closed := tab.Focus
	waitFor(t, tt, "the other split", func() bool { return paneShows(closed, testShell.prompt) })
	a.saveNow()
	a.closeHosts()

	t.Setenv("FAKE_SSH_FAIL", "net")
	b := &App{client: a.client}
	if !b.restore() {
		t.Fatal("nothing restored")
	}
	bt := ui.NewTester(b.view, 1000, 620)
	defer bt.Close()
	bt.Frame()
	away := func(x *App) *Tab { return x.tabs[slices.IndexFunc(x.tabs, func(t *Tab) bool { return t.Host != "" })] }
	ps := away(b).panes()
	if len(ps) != 3 || !ps[2].pending {
		t.Fatalf("restored %d panes", len(ps))
	}
	b.closePane(ps[2])
	b.saveNow()
	b.closeHosts()

	t.Setenv("FAKE_SSH_FAIL", "")
	d := &App{client: a.client}
	t.Cleanup(d.closeHosts)
	if !d.restore() {
		t.Fatal("nothing restored")
	}
	dt := ui.NewTester(d.view, 1000, 620)
	defer dt.Close()
	waitFor(t, dt, "the panes", func() bool {
		ps := away(d).panes()
		return len(ps) == 2 && !ps[0].pending && !ps[1].pending
	})
	waitFor(t, dt, "the closed session to end", func() bool { return len(liveOn(d, "test-host")) == 2 })
	if ps := away(d).panes(); ps[0].SID != left.SID || ps[1].SID != right.SID || ps[0].restored || !away(d).Root.Vertical || away(d).Name != "work" {
		t.Errorf("other sessions, or elsewhere: %s %s, not %s %s", ps[0].SID, ps[1].SID, left.SID, right.SID)
	}
	if len(d.tabs) != len(a.tabs) {
		t.Errorf("%d tabs, not %d", len(d.tabs), len(a.tabs))
	}
}

// A pane closed while its host is away, which comes back to the same window.
func TestRemoteCloseWhilePending(t *testing.T) {
	a, tt := newRemoteTestApp(t)
	tab := a.newTab("test-host", "")
	kept := tab.Focus
	waitFor(t, tt, "the shell", func() bool { return paneShows(kept, testShell.prompt) })
	a.split(false)
	split := tab.Focus
	waitFor(t, tt, "the split", func() bool { return paneShows(split, testShell.prompt) })
	a.saveNow()
	a.closeHosts()

	t.Setenv("FAKE_SSH_FAIL", "net")
	b := &App{client: a.client}
	t.Cleanup(b.closeHosts)
	if !b.restore() {
		t.Fatal("nothing restored")
	}
	bt := ui.NewTester(b.view, 1000, 620)
	defer bt.Close()
	bt.Frame()
	var p *Pane
	for _, t := range b.tabs {
		if t.Host != "" {
			p = t.panes()[1]
		}
	}
	tabs := len(b.tabs)
	b.closePane(p)
	t.Setenv("FAKE_SSH_FAIL", "")
	b.hosts["test-host"].link.Retry()
	waitFor(t, bt, "the host", func() bool { return b.hosts["test-host"].usable() })
	waitFor(t, bt, "its session to end", func() bool {
		ids := liveOn(b, "test-host")
		return len(ids) == 1 && ids[0] == kept.SID
	})
	if p.term != nil || len(b.tabs) != tabs {
		t.Errorf("the closed pane has a terminal: %v; %d tabs, not %d", p.term != nil, len(b.tabs), tabs)
	}
}

// A machine is told where its own panes are, and nothing of what runs
// elsewhere.
func TestLayoutForHost(t *testing.T) {
	a, tt := newRemoteTestApp(t)
	a.tab().Name = "secret plans"
	local := a.tab().Focus.SID
	tab := a.newTab("test-host", "")
	tab.Name = "there"
	p := tab.Focus
	waitFor(t, tt, "the shell", func() bool { return paneShows(p, testShell.prompt) })
	// The other machine stays away: here it would have the same home, and so
	// the same server, which keeps one layout.
	t.Setenv("FAKE_SSH_FAIL", "net")
	a.newTab("admin@bank.internal", "/srv/customers")
	hc := a.hosts["test-host"]
	var raw json.RawMessage
	waitFor(t, tt, "the layout", func() bool {
		a.save()
		raw, _ = hc.client.Layout()
		return strings.Contains(string(raw), p.SID) && strings.Count(string(raw), `"root"`) == 3
	})
	for _, s := range []string{"secret", local, "bank", "customers"} {
		if strings.Contains(string(raw), s) {
			t.Errorf("the machine is told %q: %s", s, raw)
		}
	}
	var l savedLayout
	if json.Unmarshal(raw, &l) != nil || len(l.Tabs) != 3 || l.Tabs[1].Name != "there" || l.Tabs[1].Root.SID != p.SID || l.Active != 2 {
		t.Errorf("its own tab is not where the window has it: %s", raw)
	}
	// The window's own keeps it all.
	a.saveNow()
	if raw, _ := a.client.Layout(); !strings.Contains(string(raw), "secret plans") || !strings.Contains(string(raw), "bank.internal") {
		t.Errorf("the window's layout: %s", raw)
	}
}

// The find bar goes with the terminal it looked in, as the machine restarts.
func TestFindAsHostReboots(t *testing.T) {
	a, tt := newRemoteTestApp(t)
	tt.SetFocused(true)
	tab := a.newTab("test-host", "")
	p := tab.Focus
	waitFor(t, tt, "the shell", func() bool { return paneShows(p, testShell.prompt) })
	a.find()
	tt.Frame()
	tt.Frame()
	tt.Type("needle")
	was := p.SID
	h, err := a.hosts["test-host"].client.Hello()
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(h.PID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "the pane to lose its session", func() bool { return p.SID != was })
	if p.find.open {
		t.Error("the bar stays")
	}
	// Keys that were on their way, and the menu's, find no terminal yet.
	none := &Pane{}
	none.findNext(true)
	a.closeFind(none)
	a.findNext(false)
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEscape)
	waitFor(t, tt, "the new shell", func() bool { return p.SID != "" && p.SID != was && paneShows(p, testShell.prompt) })
	a.find()
	tt.Frame()
	if !p.find.open {
		t.Error("the bar does not open again")
	}
}

// A host's countdown redraws the window while its link waits, and no
// longer.
func TestCountDownEnds(t *testing.T) {
	a, tt := newTestApp(t)
	hc := &hostConn{name: "box", status: remote.Status{State: remote.Waiting, RetryAt: time.Now().Add(time.Hour)}}
	a.hosts = map[string]*hostConn{"box": hc}
	counts := func() bool {
		was := a.rev.Peek()
		for range 3 {
			tt.Advance(time.Second)
		}
		return a.rev.Peek() >= was+3
	}
	tt.Advance(3 * time.Second) // what the shell printed settles
	a.countDown(hc)
	if !counts() {
		t.Error("a waiting host does not count down")
	}
	hc.status.State = remote.Online
	if counts() {
		t.Error("a host that is back counts on")
	}
}
