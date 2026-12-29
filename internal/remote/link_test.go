//go:build linux

package remote

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"

	"lex/internal/rex"
)

// servers is a directory of the server, as the app has it: linux-<arch>/
// with lex-server, built for this machine, and libghostty-vt.so.
var servers string

// fakeSSH is the tests' ssh: it runs the command on this machine, as a
// user whose home is $FAKE_HOME, and notes each run in $FAKE_SSH_LOG.
// $FAKE_SSH_FAIL makes it fail as ssh does when it cannot log in (auth)
// or reach the host (net), or as ~/.ssh/config has a RemoteCommand
// (command); $FAKE_SSH_JUNK has the login print before the command, as a
// .bashrc may, last a title without a new line; $FAKE_SSH_STALL has it ask
// for the server and take nothing; $FAKE_SSH_UNAME puts a uname of that answer
// on the PATH. $FAKE_SSH_ASK has it ask, through $SSH_ASKPASS, whether to
// trust the host's key (hostkey), the password (password, which is
// $FAKE_SSH_PASSWORD, for which it asks three times) and a one-time code (code, $FAKE_SSH_CODE), in
// that order, and fail without asking under BatchMode.
const fakeSSH = `#!/bin/sh
echo "$*" >> "$FAKE_SSH_LOG"
case "$FAKE_SSH_FAIL $*" in
command*RemoteCommand=none*) ;;
command*) echo "Cannot execute command-line and remote command." >&2; exit 255;;
esac
case "$FAKE_SSH_FAIL" in
auth) echo "me@host: Permission denied (publickey)." >&2; exit 255;;
net) echo "ssh: connect to host host port 22: Connection refused" >&2; exit 255;;
esac
if [ -n "$FAKE_SSH_ASK" ]; then
	case " $* " in *" BatchMode=yes "*) echo "me@host: Permission denied (publickey,password,keyboard-interactive)." >&2; exit 255;; esac
	ask() {
		echo "asked $1" >> "$FAKE_SSH_LOG"
		a=$("$SSH_ASKPASS" "$2") || { echo "me@host: Permission denied (keyboard-interactive)." >&2; exit 255; }
		[ "$a" = "$3" ] || { echo "me@host: Permission denied (keyboard-interactive)." >&2; exit 255; }
	}
	case ",$FAKE_SSH_ASK," in *,hostkey,*) ask hostkey "The authenticity of host 'host (127.0.0.1)' can't be established.
ED25519 key fingerprint is SHA256:abc.
Are you sure you want to continue connecting (yes/no/[fingerprint])? " yes;; esac
	case ",$FAKE_SSH_ASK," in *,password,*)
		for try in 1 2 3; do
			echo "asked password" >> "$FAKE_SSH_LOG"
			a=$("$SSH_ASKPASS" "me@host's password: ") && [ "$a" = "$FAKE_SSH_PASSWORD" ] && break
			[ -n "$a" ] && [ $try != 3 ] || { echo "me@host: Permission denied (password)." >&2; exit 255; }
		done;;
	esac
	case ",$FAKE_SSH_ASK," in *,code,*) ask code "(me@host) Verification code: " "$FAKE_SSH_CODE";; esac
fi
while [ "$1" != "--" ]; do shift; done
shift 2
[ -n "$FAKE_SSH_JUNK" ] && echo "Welcome, from .bashrc" && printf '\033]0;a title\007'
[ -n "$FAKE_SSH_STALL" ] && { echo "lex-install $(uname -m)"; exec sleep 600; }
if [ -n "$FAKE_SSH_UNAME" ]; then
	mkdir -p "$FAKE_HOME/fakebin"
	printf '#!/bin/sh\ncase "$1" in -m) echo "%s";; *) echo "%s";; esac\n' "${FAKE_SSH_UNAME#* }" "$FAKE_SSH_UNAME" > "$FAKE_HOME/fakebin/uname"
	chmod +x "$FAKE_HOME/fakebin/uname"
	PATH="$FAKE_HOME/fakebin:$PATH"
fi
HOME="$FAKE_HOME" exec /bin/sh -c "$1"
`

func TestMain(m *testing.M) {
	AskpassMain() // ssh runs this test as its askpass
	code, err := setup(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, "remote:", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func setup(m *testing.M) (int, error) {
	dir, err := os.MkdirTemp("", "lex-remote")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	servers = filepath.Join(dir, "servers")
	arch := filepath.Join(servers, "linux-"+runtime.GOARCH)
	if err := os.MkdirAll(arch, 0o755); err != nil {
		return 0, err
	}
	gobin, err := exec.LookPath("go")
	if err != nil {
		gobin = filepath.Join(runtime.GOROOT(), "bin", "go")
	}
	build := exec.Command(gobin, "build", "-o", filepath.Join(arch, "lex-server"), "lex/cmd/lex-server")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		return 0, fmt.Errorf("building lex-server: %v\n%s", err, out)
	}
	lib, err := terminal.LibraryPath()
	if err != nil {
		return 0, err
	}
	b, err := os.ReadFile(lib)
	if err != nil {
		return 0, err
	}
	if err := os.WriteFile(filepath.Join(arch, "libghostty-vt.so"), b, 0o644); err != nil {
		return 0, err
	}
	ssh := filepath.Join(dir, "ssh")
	if err := os.WriteFile(ssh, []byte(fakeSSH), 0o755); err != nil {
		return 0, err
	}
	os.Setenv("LEX_SSH", ssh)
	return m.Run(), nil
}

// machine is a fake machine: a home, and the log of the ssh runs to it.
type machine struct {
	home, log string
}

func newMachine(t *testing.T) *machine {
	// Under /tmp, for the server's socket path to be short.
	home, err := os.MkdirTemp("/tmp", "lexhome")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	m := &machine{home: home, log: filepath.Join(home, "ssh.log")}
	t.Setenv("FAKE_HOME", home)
	t.Setenv("FAKE_SSH_LOG", m.log)
	for _, k := range []string{"FAKE_SSH_FAIL", "FAKE_SSH_JUNK", "FAKE_SSH_STALL", "FAKE_SSH_UNAME", "FAKE_SSH_ASK", "FAKE_SSH_PASSWORD", "FAKE_SSH_CODE"} {
		t.Setenv(k, "")
	}
	return m
}

// runs returns how many times ssh ran.
func (m *machine) runs() (all int) {
	b, _ := os.ReadFile(m.log)
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l != "" && !strings.HasPrefix(l, "asked ") {
			all++
		}
	}
	return
}

// installed returns how many times the link sent the server.
func (l *Link) installed() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.installs
}

// shutdown ends the machine's server, with a client of its own: one that
// connects again would at times start another server as this one ends.
func shutdown(t *testing.T, l *Link) {
	t.Helper()
	defer time.AfterFunc(10*time.Second, func() { l.Close() }).Stop() // when it is not online
	c, err := rex.ConnectWith(rex.Options{Dial: l.Dial})
	if err != nil {
		t.Error(err)
		return
	}
	c.Shutdown()
	c.Close()
}

// statuses collects a link's statuses.
type statuses struct{ ch chan Status }

func newStatuses() *statuses { return &statuses{ch: make(chan Status, 100)} }

func (s *statuses) add(st Status) { s.ch <- st }

// waitFor waits for a status of a state, and returns it.
func (s *statuses) waitFor(t *testing.T, want State) Status {
	t.Helper()
	timeout := time.After(20 * time.Second)
	for {
		select {
		case st := <-s.ch:
			if st.State == want {
				return st
			}
		case <-timeout:
			t.Fatalf("no status %v", want)
		}
	}
}

// output collects what a stream reads.
type output struct {
	mu  sync.Mutex
	b   bytes.Buffer
	end chan struct{}
}

func readAll(s *rex.Stream) *output {
	o := &output{end: make(chan struct{})}
	go func() {
		defer close(o.end)
		buf := make([]byte, 4096)
		for {
			n, err := s.Read(buf)
			o.mu.Lock()
			o.b.Write(buf[:n])
			o.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return o
}

func (o *output) len() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.Len()
}

func (o *output) waitFor(t *testing.T, mark int, want string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		o.mu.Lock()
		got := o.b.String()[mark:]
		o.mu.Unlock()
		if strings.Contains(got, want) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	t.Fatalf("no %q in %q", want, o.b.String()[mark:])
}

// The first link to a machine puts the server there and runs a session
// in it, whose pane has the lex command; once the link drops, it connects
// again, without putting the server there again, and the pane comes back
// with what the session printed meanwhile.
func TestLink(t *testing.T) { testLink(t, newMachine(t)) }

// The same where the home is reached through a link, as with /home on
// another disk: the servers in use are known by their paths without it.
func TestLinkLinkedHome(t *testing.T) {
	m := newMachine(t)
	link := m.home + "-link"
	if err := os.Symlink(m.home, link); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(link) })
	t.Setenv("FAKE_HOME", link)
	testLink(t, m)
}

func testLink(t *testing.T, m *machine) {
	t.Setenv("FAKE_SSH_JUNK", "1")
	sts := newStatuses()
	l, err := New("test-host", Options{Servers: servers, OnStatus: sts.add})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c, err := rex.ConnectWith(rex.Options{Dial: l.Dial, Reconnect: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		c.Close()
		shutdown(t, l)
	}()
	sts.waitFor(t, Online)
	if all, installs := m.runs(), l.installed(); all != 1 || installs != 1 {
		t.Errorf("%d runs of ssh, %d installs: want one probe that installs", all, installs)
	}
	srv, _ := l.servers()
	dir := filepath.Join(m.home, ".local", "share", "lex", "server", srv[runtime.GOARCH].id)
	for _, f := range bundleFiles {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("not on the machine: %v", err)
		}
	}

	info, err := c.Create(rex.CreateOptions{Command: []string{"/bin/sh"}, Dir: m.home, Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	s := c.Stream(info.ID, 80, 24)
	s.Resize(80, 24)
	out := readAll(s)
	s.Write([]byte("lex list >/dev/null && echo cli-o''k; echo he''llo; sleep 1; echo af''ter\n"))
	out.waitFor(t, 0, "cli-ok")
	out.waitFor(t, 0, "hello")

	// The network goes: ssh ends.
	l.mu.Lock()
	cmd := l.cmd
	l.mu.Unlock()
	mark := out.len()
	cmd.stop()
	sts.waitFor(t, Connecting)
	sts.waitFor(t, Online)
	out.waitFor(t, mark, "\x1bc") // the pane attached again
	out.waitFor(t, mark, "after")
	mark = out.len()
	s.Write([]byte("echo ba''ck\n"))
	out.waitFor(t, mark, "back")
	if all, installs := m.runs(), l.installed(); all != 2 || installs != 1 {
		t.Errorf("%d runs of ssh, %d installs: want one more probe", all, installs)
	}

	// Another build of Lex connects, as after an update: it puts its
	// server next to this one, which the server still runs from, and
	// deletes the builds no process runs from. The session goes on.
	old := filepath.Join(m.home, ".local", "share", "lex", "server", "0000000000000000")
	os.MkdirAll(old, 0o755)
	os.WriteFile(filepath.Join(old, "lex-server"), nil, 0o755)
	l.mu.Lock()
	l.bundles[runtime.GOARCH].id = "1111111111111111"
	cmd = l.cmd
	l.mu.Unlock()
	mark = out.len()
	cmd.stop()
	sts.waitFor(t, Online)
	out.waitFor(t, mark, "\x1bc") // the pane attached again
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the unused build is still there: %v", err)
	}
	for _, d := range []string{dir, filepath.Join(filepath.Dir(dir), "1111111111111111")} {
		if _, err := os.Stat(filepath.Join(d, "lex-server")); err != nil {
			t.Errorf("a build in use is gone: %v", err)
		}
	}
	mark = out.len()
	s.Write([]byte("echo sti''ll here\n"))
	out.waitFor(t, mark, "still here")
}

// Putting the server on a machine starts no program for each process that
// runs there: on a busy machine with many, that took seconds for each
// server of another build.
func TestInstallManyProcesses(t *testing.T) {
	m := newMachine(t)
	const processes = 60
	sleep := exec.Command("sh", "-c", fmt.Sprintf("for i in $(seq %d); do sleep 600 & done; echo; exec cat", processes))
	in, _ := sleep.StdinPipe()
	out, _ := sleep.StdoutPipe()
	sleep.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := sleep.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		in.Close()
		syscall.Kill(-sleep.Process.Pid, syscall.SIGKILL)
		sleep.Wait()
	}()
	out.Read(make([]byte, 1))

	old := filepath.Join(m.home, ".local", "share", "lex", "server", "0000000000000000")
	os.MkdirAll(old, 0o755)
	// The programs the script starts, each of which notes that it ran.
	bin, ran := t.TempDir(), filepath.Join(m.home, "ran")
	for _, name := range []string{"uname", "tr", "mkdir", "mktemp", "head", "gzip", "tar", "mv", "rm", "ls", "readlink", "cat", "grep", "find"} {
		if path, err := exec.LookPath(name); err == nil {
			os.WriteFile(filepath.Join(bin, name), fmt.Appendf(nil, "#!/bin/sh\necho %s >>%s\nexec %s \"$@\"\n", name, ran, path), 0o755)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	l, err := New("test-host", Options{Servers: servers})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	shutdown(t, l)
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the unused build is still there: %v", err)
	}
	b, _ := os.ReadFile(ran)
	if n := strings.Count(string(b), "\n"); n == 0 || n >= processes {
		t.Errorf("the install started %d programs, beside %d processes", n, processes)
	}
}

// A link that cannot log in stops, until told to try again.
func TestLinkAuth(t *testing.T) {
	m := newMachine(t)
	t.Setenv("FAKE_SSH_FAIL", "auth")
	sts := newStatuses()
	l, err := New("test-host", Options{Servers: servers, OnStatus: sts.add})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	st := sts.waitFor(t, Stopped)
	if !st.Auth || !strings.Contains(st.Err.Error(), "Permission denied") {
		t.Errorf("stopped with %+v", st)
	}
	if _, err := l.Dial(); err == nil || !strings.Contains(err.Error(), "Permission denied") {
		t.Errorf("dial: %v", err)
	}
	time.Sleep(1500 * time.Millisecond)
	if all := m.runs(); all != 1 {
		t.Errorf("%d runs of ssh: a stopped link tried again", all)
	}
	t.Setenv("FAKE_SSH_FAIL", "")
	l.Retry()
	sts.waitFor(t, Online)
	shutdown(t, l)
}

// A link to a machine it cannot reach tries again, less and less often,
// and Dial waits meanwhile.
func TestLinkWaits(t *testing.T) {
	m := newMachine(t)
	t.Setenv("FAKE_SSH_FAIL", "net")
	sts := newStatuses()
	l, err := New("test-host", Options{Servers: servers, OnStatus: sts.add})
	if err != nil {
		t.Fatal(err)
	}
	st := sts.waitFor(t, Waiting)
	if !strings.Contains(st.Err.Error(), "Connection refused") || time.Until(st.RetryAt) > minWait {
		t.Errorf("waiting with %+v", st)
	}
	st = sts.waitFor(t, Waiting)
	if d := time.Until(st.RetryAt); d < minWait || d > 2*minWait {
		t.Errorf("waiting %v the second time", d)
	}
	if all := m.runs(); all != 2 {
		t.Errorf("%d runs of ssh", all)
	}
	dialed := make(chan error, 1)
	go func() {
		_, err := l.Dial()
		dialed <- err
	}()
	select {
	case err := <-dialed:
		t.Fatalf("dial did not wait: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	l.Close()
	if err := <-dialed; !errors.Is(err, ErrClosed) {
		t.Errorf("dial on a closed link: %v", err)
	}
	if st := l.Status(); st.State != Closed {
		t.Errorf("closed link %v", st.State)
	}
}

// A machine that is not Linux, or of an architecture Lex has no server
// for, stops the link.
func TestLinkUnsupported(t *testing.T) {
	other := "Linux aarch64"
	if runtime.GOARCH == "arm64" {
		other = "Linux x86_64"
	}
	for _, tc := range []struct{ uname, want string }{
		{"Darwin arm64", "test-host is Darwin arm64: Lex's server runs on Linux"},
		{"Linux riscv64", "test-host is Linux riscv64: Lex's server runs on Linux"},
		{other, "this Lex has no server for test-host, a " + other + " machine"},
	} {
		newMachine(t)
		t.Setenv("FAKE_SSH_UNAME", tc.uname)
		sts := newStatuses()
		l, err := New("test-host", Options{Servers: servers, OnStatus: sts.add})
		if err != nil {
			t.Fatal(err)
		}
		st := sts.waitFor(t, Stopped)
		if st.Auth || !strings.Contains(st.Err.Error(), tc.want) {
			t.Errorf("%s: stopped with %v", tc.uname, st.Err)
		}
		l.Close()
	}
}

// A host with a RemoteCommand in ~/.ssh/config, next to which ssh runs no
// other command: the link leaves it out, there only.
func TestLinkRemoteCommand(t *testing.T) {
	m := newMachine(t)
	t.Setenv("FAKE_SSH_FAIL", "command")
	sts := newStatuses()
	l, err := New("test-host", Options{Servers: servers, OnStatus: sts.add})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if o := l.Options(); len(o) != 0 && m.runs() < 1 {
		t.Errorf("options %q before ssh said so", o)
	}
	sts.waitFor(t, Online)
	if m.runs() != 2 || !slices.Contains(l.Options(), "RemoteCommand=none") {
		t.Errorf("%d runs of ssh, options %q", m.runs(), l.Options())
	}
	shutdown(t, l)
}

// A link that stalls as it sends the server is given up and tried again, and
// ends at once when it is to.
func TestLinkStalls(t *testing.T) {
	newMachine(t)
	t.Setenv("FAKE_SSH_STALL", "1")
	was := stallTimeout
	t.Cleanup(func() { stallTimeout = was })
	stallTimeout = 500 * time.Millisecond
	sts := newStatuses()
	l, err := New("test-host", Options{Servers: servers, OnStatus: sts.add})
	if err != nil {
		t.Fatal(err)
	}
	if st := sts.waitFor(t, Waiting); !errors.Is(st.Err, errStalled) {
		t.Errorf("it says %v", st.Err)
	}
	l.Close()

	stallTimeout = time.Hour
	stalled := func() *Link {
		t.Helper()
		l, err := New("test-host", Options{Servers: servers, OnStatus: sts.add})
		if err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(10 * time.Second); l.installed() == 0; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("it sends nothing")
			}
		}
		time.Sleep(200 * time.Millisecond)
		return l
	}
	l = stalled()
	t.Setenv("FAKE_SSH_STALL", "")
	l.Reconnect()
	sts.waitFor(t, Online)
	shutdown(t, l)
	l.Close()

	t.Setenv("FAKE_SSH_STALL", "1")
	l = stalled()
	start := time.Now()
	l.Close()
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("Close took %v", d)
	}
}
