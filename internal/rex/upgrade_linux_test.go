package rex

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

var serverBuilds struct {
	once sync.Once
	dir  string
	err  error
}

// buildServers builds lex-server as two versions of Lex, each with its
// library, and returns their paths.
func buildServers(t *testing.T) (one, two string) {
	t.Helper()
	b := &serverBuilds
	b.once.Do(func() {
		b.dir, b.err = os.MkdirTemp("", "lex-upgrade")
		builtIn = append(builtIn, b.dir)
		for _, v := range []string{"1.0.0", "2.0.0"} {
			if b.err != nil {
				return
			}
			cmd := exec.Command("go", "build", "-ldflags=-X lex/internal/rex.AppVersion="+v, "-o", filepath.Join(b.dir, v)+"/", "lex/cmd/lex-server")
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
			if out, err := cmd.CombinedOutput(); err != nil {
				b.err = fmt.Errorf("%w: %s", err, out)
				return
			}
			b.err = os.Symlink(LibraryPath, filepath.Join(b.dir, v, "libghostty-vt.so"))
		}
	})
	if b.err != nil {
		t.Fatal(b.err)
	}
	return filepath.Join(b.dir, "1.0.0", "lex-server"), filepath.Join(b.dir, "2.0.0", "lex-server")
}

// startServer runs the server exe in a directory of its own.
func startServer(t *testing.T, exe string) *Client {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "rex")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEX_DIR", dir)
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("PS1", "$ ")
	t.Setenv("ENV", "")
	t.Setenv("MYGO_GHOSTTY_VT", "")
	t.Setenv("HOME", dir)
	logs, err := os.Create(filepath.Join(dir, "log"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-server")
	cmd.Stdout, cmd.Stderr = logs, logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { cmd.Wait(); close(ended) }()
	var c *Client
	for i := 0; ; i++ {
		if c, err = Dial(); err == nil {
			break
		} else if i == 200 {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Cleanup(func() {
		c.Shutdown()
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			cmd.Process.Kill()
			t.Error("the server runs on")
		}
		c.Close()
		logs.Close()
		if b, _ := os.ReadFile(logs.Name()); t.Failed() {
			t.Logf("the server's log:\n%s", b)
		}
		os.RemoveAll(dir)
	})
	return c
}

// askUpgrade asks the server for exe in its place, as the bridge does.
func askUpgrade(t *testing.T, exe string) error {
	t.Helper()
	conn, err := localDial()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	return requestUpgrade(conn, exe)
}

func untilShows(t *testing.T, c *Client, sid, want string) {
	t.Helper()
	var text string
	for range 200 {
		cp, err := c.Capture(sid, 0, true)
		if text = cp.Text; err == nil && strings.Contains(text, want) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("no %q in %q", want, text)
}

func sessionInfo(t *testing.T, c *Client, sid string) SessionInfo {
	t.Helper()
	all, err := c.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range all {
		if in.ID == sid {
			return in
		}
	}
	t.Fatalf("no session %s in %+v", sid, all)
	return SessionInfo{}
}

// Another build takes the place of the server, under sessions of all
// kinds: what runs goes on, with its screen, and so do connections.
func TestUpgrade(t *testing.T) {
	one, two := buildServers(t)
	c := startServer(t, one)
	before, err := c.Hello()
	if err != nil || before.App != "1.0.0" || !before.Upgrades {
		t.Fatalf("%+v, %v", before, err)
	}
	create := func(o CreateOptions) string {
		t.Helper()
		o.Cols, o.Rows = 60, 10
		in, err := c.Create(o)
		if err != nil {
			t.Fatal(err)
		}
		return in.ID
	}
	run := func(script string) string { return create(CreateOptions{Command: []string{"/bin/sh", "-c", script}}) }

	shell := create(CreateOptions{})
	c.SendEnter(shell, []byte("V=kept; for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do echo line-$i; done"), false)
	untilShows(t, c, shell, "line-15")
	// Prints on through it all, faster than any one read takes.
	counter := run("i=0; while [ ! -e $LEX_DIR/enough ]; do i=$((i+1)); echo n$i; done; echo counted; exec sleep 600")
	// A full-screen program over the shell's screen, whose output stopped
	// in the middle of a sequence.
	full := run(`stty -echo; printf 'below\r\n\033]2;the title\007\033[?1049h\033[?2004h\033[2J\033[Habove\033[3'; read x; printf '1mred'; read y; printf '\033[?1049l'; echo "got $x"; exec sleep 600`)
	// One that reports, and ends with a code.
	agent := run(`printf '\033]7501;state=working:app=test\033\\'; read x; exit 7`)
	kept := create(CreateOptions{Command: []string{"/bin/sh", "-c", "echo result; exit 3"}, Place: &Place{Beside: shell}})
	// One that ends while nobody watches: as the program is replaced, or
	// just before or after.
	var brief []string
	for i := range 8 {
		brief = append(brief, create(CreateOptions{Command: []string{"/bin/sh", "-c", fmt.Sprintf("sleep 1.%d; exit 5", i)}, Place: &Place{Beside: shell}}))
	}
	untilShows(t, c, full, "above")
	untilShows(t, c, kept, "result")
	untilShows(t, c, counter, "\nn")
	stream := readAll(c.Stream(shell, 60, 10))
	stream.waitFor(t, 0, "line-15")
	pids := map[string]int{}
	for _, id := range []string{shell, counter, full, agent} {
		pids[id] = sessionInfo(t, c, id).PID
	}
	// A line of which half was sent, and a connection that said nothing.
	half, _ := localDial()
	defer half.Close()
	half.Write([]byte(`{"id":7,"op":"li`))
	silent, _ := localDial()
	defer silent.Close()
	time.Sleep(100 * time.Millisecond)

	start := time.Now()
	if err := askUpgrade(t, two); err != nil {
		t.Fatal(err)
	}
	t.Logf("it took %v", time.Since(start))
	after, err := c.Hello() // on the connection it had
	if err != nil || after.App != "2.0.0" || after.Exe != two || after.PID != before.PID || !after.Started.Equal(before.Started) {
		t.Fatalf("%+v, %v; before %+v", after, err, before)
	}
	answers := func(conn net.Conn, send string) {
		t.Helper()
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		conn.Write([]byte(send))
		line, err := bufio.NewReader(conn).ReadBytes('\n')
		var res Response
		if err != nil || json.Unmarshal(line, &res) != nil || res.ID != 7 || res.Error != "" {
			t.Errorf("%q, %v", line, err)
		}
	}
	answers(half, "st\"}\n")
	answers(silent, `{"id":7,"op":"list"}`+"\n")
	for id, pid := range pids {
		if in := sessionInfo(t, c, id); in.PID != pid || in.Exited {
			t.Errorf("%+v, not process %d", in, pid)
		}
	}
	if in := sessionInfo(t, c, full); in.Title != "the title" || !in.Alternate {
		t.Errorf("%+v", in)
	}
	if in := sessionInfo(t, c, agent); in.Status == nil || in.Status.State != StateWorking || in.Status.App != "test" {
		t.Errorf("the status is %+v", in.Status)
	}
	if in := sessionInfo(t, c, kept); !in.Exited || in.ExitCode != 3 {
		t.Errorf("%+v", in)
	}
	untilShows(t, c, kept, "result")

	// The shell has its variables, its scrollback and its window.
	untilShows(t, c, shell, "line-1\n")
	c.SendEnter(shell, []byte("echo still-$V"), false)
	untilShows(t, c, shell, "still-kept")
	stream.waitFor(t, 0, "still-kept")
	// The full-screen program ends its sequence, and leaves its screen.
	untilShows(t, c, full, "above")
	c.SendEnter(full, []byte("it"), false)
	untilShows(t, c, full, "red")
	if cp, _ := c.Capture(full, 0, true); strings.Contains(cp.Text, "1mred") {
		t.Errorf("the sequence broke: %q", cp.Text)
	}
	c.SendEnter(full, nil, false)
	untilShows(t, c, full, "got it")
	if cp, _ := c.Capture(full, 0, true); !strings.HasPrefix(cp.Text, "below\n") || cp.Alternate {
		t.Errorf("the shell's screen: %q", cp.Text)
	}
	// Not a line is missing or broken.
	os.WriteFile(filepath.Join(Dir(), "enough"), nil, 0o600)
	untilShows(t, c, counter, "counted")
	cp, _ := c.Capture(counter, 0, true)
	lines := strings.Split(strings.TrimSpace(cp.Text), "\n")
	lines = lines[:len(lines)-1]
	var first int
	fmt.Sscanf(lines[0], "n%d", &first)
	for i, l := range lines {
		if want := fmt.Sprintf("n%d", first+i); l != want {
			t.Fatalf("line %d is %q, not %q", i, l, want)
		}
	}
	if len(lines) < 1000 {
		t.Errorf("only %d lines", len(lines))
	}
	// The processes are the server's children: it learns how they end.
	c.SendEnter(agent, nil, false)
	time.Sleep(1500 * time.Millisecond)
	if in := sessionInfo(t, c, agent); !in.Exited || in.ExitCode != 7 {
		t.Errorf("%+v", in)
	}
	for _, id := range brief {
		if in := sessionInfo(t, c, id); !in.Exited || in.ExitCode != 5 {
			t.Errorf("%+v", in)
		}
	}
	// New sessions run, get no descriptor of the others, and find lex.
	other := create(CreateOptions{})
	c.SendEnter(other, []byte("ls -l /proc/$$/fd | grep -c -e ptmx -e memfd -e socket; lex list | grep -c PANE"), false)
	untilShows(t, c, other, "\n0\n1\n")
	// And back, as with the Lex of another computer.
	if err := askUpgrade(t, one); err != nil {
		t.Fatal(err)
	}
	c.SendEnter(shell, []byte("echo again-$V"), false)
	stream.waitFor(t, 0, "again-kept")
}

// A server that does not run, or fails once it took over, leaves the one
// before as it was.
func TestUpgradeFails(t *testing.T) {
	one, two := buildServers(t)
	c := startServer(t, one)
	in, err := c.Create(CreateOptions{Cols: 60, Rows: 10})
	if err != nil {
		t.Fatal(err)
	}
	c.SendEnter(in.ID, []byte("V=kept; echo here"), false)
	untilShows(t, c, in.ID, "\nhere")
	full, _ := c.Create(CreateOptions{Cols: 60, Rows: 10, Command: []string{"/bin/sh", "-c", `printf 'below\033[?1049h\033[Habove'; read x; printf '\033[?1049l'; exec sleep 600`}})
	untilShows(t, c, full.ID, "above")

	dir := t.TempDir()
	script := func(name, text string) string {
		path := filepath.Join(dir, name)
		os.WriteFile(path, []byte("#!/bin/sh\n"+text+"\n"), 0o755)
		return path
	}
	data, _ := os.ReadFile(two)
	bare := filepath.Join(dir, "lex-server") // without its library
	os.WriteFile(bare, data, 0o755)
	for _, tt := range []struct{ exe, want string }{
		{filepath.Join(dir, "none"), "does not run"},
		{"lex-server", "no server"},
		{script("bad", "echo broken; exit 1"), "broken"},
		{bare, "libghostty-vt"},
		// Fails to start after a good trial, and takes over only to fail.
		{script("late", `[ "$1" = try ] && rm "$0"; exit 0`), "no such file"},
		{script("worse", `[ "$1" = try ] && exit 0; exec `+bare+` "$@"`), "libghostty-vt"},
	} {
		if err := askUpgrade(t, tt.exe); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v, not %q", tt.exe, err, tt.want)
		}
		if h, err := c.Hello(); err != nil || h.App != "1.0.0" {
			t.Fatalf("%s: %+v, %v", tt.exe, h, err)
		}
		if now := sessionInfo(t, c, in.ID); now.PID != in.PID || now.Exited {
			t.Fatalf("%s: %+v", tt.exe, now)
		}
	}
	c.SendEnter(in.ID, []byte("echo still-$V"), false)
	untilShows(t, c, in.ID, "still-kept")
	untilShows(t, c, full.ID, "above")
	c.SendEnter(full.ID, nil, false)
	untilShows(t, c, full.ID, "below")

	// Not while a program leaves what is typed unread; then the server
	// goes on, and takes the next.
	c.SendEnter(in.ID, []byte("stty raw -echo; sleep 6; stty sane"), false)
	time.Sleep(500 * time.Millisecond)
	go c.Send(in.ID, []byte(strings.Repeat("x", 200000)), false)
	time.Sleep(300 * time.Millisecond)
	if err := askUpgrade(t, two); err == nil || !strings.Contains(err.Error(), "try again") {
		t.Errorf("while something is typed: %v", err)
	}
	if err := c.Kill(in.ID); err != nil {
		t.Error(err)
	}
	if err := askUpgrade(t, two); err != nil {
		t.Error(err)
	}
	if h, err := c.Hello(); err != nil || h.App != "2.0.0" {
		t.Errorf("%+v, %v", h, err)
	}
}

func TestUnfinished(t *testing.T) {
	for in, want := range map[string]string{
		"":                             "",
		"text":                         "",
		"a\x1b":                        "\x1b",
		"a\x1b[":                       "\x1b[",
		"a\x1b[1;3":                    "\x1b[1;3",
		"a\x1b[1;31m":                  "",
		"\x1b[1mb\x1b[?20":             "\x1b[?20",
		"\x1b]2;title":                 "\x1b]2;title",
		"\x1b]2;title\x07":             "",
		"\x1b]2;title\x1b":             "\x1b]2;title\x1b",
		"\x1b]2;title\x1b\\":           "",
		"\x1b]2;title\x1b\\\x1b]8;;ht": "\x1b]8;;ht",
		"\x1bP1$r\x07":                 "\x1bP1$r\x07",
		"\x1bPq\x18x":                  "",
		"\x1b(":                        "\x1b(",
		"\x1b(B":                       "",
		"\x1b\x1b[":                    "\x1b[",
		"\x1b[3\x1b[4":                 "\x1b[4",
		"é":                            "",
		"a\xc3":                        "\xc3",
		"\xf0\x9f\x98":                 "\xf0\x9f\x98",
		"😀":                            "",
		"\xc3a":                        "",
		"\x80\x80\x80\x80":             "",
	} {
		if got := string(unfinished([]byte(in))); got != want {
			t.Errorf("%q: %q, not %q", in, got, want)
		}
	}
}

// Programs that end while servers take over from each other: how they ended
// is known. The scrollback makes the handover take its time.
func TestUpgradeExitCodes(t *testing.T) {
	one, two := buildServers(t)
	c := startServer(t, one)
	create := func(script string) string {
		t.Helper()
		in, err := c.Create(CreateOptions{Command: []string{"/bin/sh", "-c", script}, Cols: 100, Rows: 30, Place: &Place{}})
		if err != nil {
			t.Fatal(err)
		}
		return in.ID
	}
	for range 6 {
		id := create("seq 1 60000; echo filled; exec sleep 600")
		defer untilShows(t, c, id, "filled")
	}
	time.Sleep(time.Second)
	var brief []string
	for i := range 60 {
		brief = append(brief, create(fmt.Sprintf("sleep %d.%02d; exit 5", 1+i/20, i%20*5)))
	}
	for i := range 40 {
		exe := two
		if i%2 == 1 {
			exe = one
		}
		if err := askUpgrade(t, exe); err != nil {
			t.Error(err)
		}
		if i%5 == 4 && !slices.ContainsFunc(brief, func(id string) bool { return !sessionInfo(t, c, id).Exited }) {
			break
		}
	}
	for _, id := range brief {
		if in := waitExited(t, c, id); in.ExitCode != 5 {
			t.Errorf("pane %s: exited %t with %d", id, in.Exited, in.ExitCode)
		}
	}
}

func waitExited(t *testing.T, c *Client, sid string) (in SessionInfo) {
	t.Helper()
	for range 200 {
		if in = sessionInfo(t, c, sid); in.Exited {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	return in
}

// What a window types as servers take over from each other arrives in order,
// but for what the server before had not read yet. The other panes make the
// handover take its time.
func TestUpgradeWhileTyping(t *testing.T) {
	one, two := buildServers(t)
	c := startServer(t, one)
	create := func(script string) string {
		t.Helper()
		in, err := c.Create(CreateOptions{Command: []string{"/bin/sh", "-c", script}, Cols: 100, Rows: 30})
		if err != nil {
			t.Fatal(err)
		}
		return in.ID
	}
	for range 6 {
		id := create("seq 1 60000; echo filled; exec sleep 600")
		stream := readAll(c.Stream(id, 100, 30))
		defer stream.waitFor(t, 0, "filled")
	}
	got := filepath.Join(Dir(), "got")
	reads := create("stty raw -echo; echo ready; exec cat > " + got)
	untilShows(t, c, reads, "ready")
	window := c.Stream(reads, 100, 30)
	go io.Copy(io.Discard, window)

	typed := 0
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for ; ; typed++ {
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
				fmt.Fprintf(window, "%d ", typed)
			}
		}
	}()
	time.Sleep(300 * time.Millisecond)
	for i := range 8 {
		if err := askUpgrade(t, []string{two, one}[i%2]); err != nil {
			t.Error(err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	close(stop)
	<-stopped
	window.Write([]byte("end\n"))
	var has []string
	for range 200 {
		b, _ := os.ReadFile(got)
		if has = strings.Fields(string(b)); strings.HasSuffix(string(b), "end\n") {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(has) == 0 || has[len(has)-1] != "end" {
		t.Fatalf("the last typed did not arrive after %d", len(has))
	}
	last := -1
	for _, h := range has[:len(has)-1] {
		n, err := strconv.Atoi(h)
		if err != nil || n <= last {
			t.Fatalf("%q arrived after %d", h, last)
		}
		last = n
	}
	t.Logf("%d of %d arrived", len(has)-1, typed)
}

// A client that asks something as an upgrade begins does not keep that from
// going on, and is answered once the server goes on after all.
func TestUpgradeWhileAsking(t *testing.T) {
	t.Setenv("LEX_DIR", t.TempDir())
	Upgradable = true
	defer func() { Upgradable = false }()
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: SocketPath(), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	lock, err := os.Create(filepath.Join(Dir(), "server.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	s := newServer(ln, lock, time.Now())
	client, err := net.Dial("unix", SocketPath())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	conn, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	c := s.lines(conn, nil)
	go s.handle(c)

	// It passes its trial and is gone then, so that this process stays.
	exe := filepath.Join(t.TempDir(), "gone")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nrm \"$0\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	upgraded := make(chan error, 1)
	go func() { upgraded <- s.upgrade(exe, nil, 0) }()
	for gate.TryRLock() {
		gate.RUnlock()
		time.Sleep(time.Millisecond)
	}
	// The upgrade waits for the one who accepts, whom the test stands in for.
	client.Write([]byte(`{"id":1,"op":"list"}` + "\n"))
	for len(c.parked) == 0 {
		time.Sleep(time.Millisecond)
	}
	tell(s.parked, *holding.Load())
	if err := <-upgraded; !errors.Is(err, unix.ENOENT) {
		t.Errorf("the upgrade failed otherwise: %v", err)
	}
	client.SetReadDeadline(time.Now().Add(5 * time.Second))
	if line, err := bufio.NewReader(client).ReadString('\n'); err != nil || !strings.Contains(line, `"id":1`) {
		t.Errorf("the answer is %q: %v", line, err)
	}
}

// All sessions ended while another server is to take over: they end, or
// the server says that it did not.
func TestShutdownWhileUpgrading(t *testing.T) {
	one, two := buildServers(t)
	for i := range 12 {
		c := startServer(t, one)
		for range 3 {
			if _, err := c.Create(CreateOptions{Command: []string{"/bin/sh", "-c", "seq 1 60000; exec sleep 600"}, Cols: 100, Rows: 30}); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(200 * time.Millisecond)
		hello, err := c.Hello()
		if err != nil {
			t.Fatal(err)
		}
		upgraded := make(chan struct{})
		go func() {
			defer close(upgraded)
			if conn, err := localDial(); err == nil {
				requestUpgrade(conn, two)
				conn.Close()
			}
		}()
		time.Sleep(time.Duration(i) * 15 * time.Millisecond)
		if err := c.Shutdown(); err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
		<-upgraded
		for end := time.Now().Add(4 * time.Second); processRuns(hello.PID); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("round %d: the server said that it ends, and goes on", i)
			}
		}
	}
}

// A handover cut short is none, rather than one of no sessions whose lock
// and socket are descriptor 0.
func TestHandoverCutShort(t *testing.T) {
	path := filepath.Join(t.TempDir(), "handover")
	if err := os.WriteFile(path, []byte(`{"from":"/lex-server","sess`), 0o600); err != nil {
		t.Fatal(err)
	}
	fd, err := unix.Open(path, unix.O_RDONLY, 0) // takeHandover closes it
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(upgradeEnv, strconv.Itoa(fd))
	if h := takeHandover(); h != nil {
		t.Errorf("it was taken for %+v", h)
	}
}

// processRuns tells whether a process runs, and is no zombie.
func processRuns(pid int) bool {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	return err == nil && !strings.Contains(string(b), ") Z ")
}
