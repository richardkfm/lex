//go:build darwin || linux

package rex

import (
	"bufio"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// longDir is a state directory whose path is too long for a socket.
func longDir(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "rex")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	if err := os.Chmod(tmp, 0o777|os.ModeSticky); err != nil { // as /tmp
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tmp)
	t.Setenv("LEX_DIR", filepath.Join(tmp, strings.Repeat("d", 100)))
}

// The server works from the temporary directory for the user, and for nobody
// else.
func TestSharedSocket(t *testing.T) {
	longDir(t)
	sock, shared := socketPath()
	if !shared || filepath.Dir(sock) != os.Getenv("TMPDIR") {
		t.Fatalf("the socket is %s, shared %t", sock, shared)
	}
	served := make(chan error, 1)
	go func() { served <- Serve() }()
	var c *Client
	for i := 0; ; i++ {
		var err error
		if c, err = Dial(); err == nil {
			break
		}
		if i == 200 {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := c.List(); err != nil {
		t.Error(err)
	}

	conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := checkPeer(conn, os.Geteuid()); err != nil {
		t.Errorf("the user's own server: %v", err)
	}
	if err := checkPeer(conn, os.Geteuid()+1); !errors.Is(err, errForeign) {
		t.Errorf("another user's server: %v", err)
	}

	if os.Geteuid() == 0 {
		// Another user, though the socket were open to all, is refused.
		os.Chmod(sock, 0o666)
		if got := asNobody(t, "dial", sock); got != "closed" {
			t.Errorf("another user's request: %s", got)
		}
	}
	c.Shutdown()
	c.Close()
	select {
	case <-served:
	case <-time.After(10 * time.Second):
		t.Error("the server did not end")
	}
}

// A socket that another user made first gets nothing from Lex.
func TestSquattedSocket(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root, to run a program as another user")
	}
	longDir(t)
	if got := asNobody(t, "listen", SocketPath()); got != "listening" {
		t.Fatal(got)
	}
	if _, err := Dial(); !errors.Is(err, errForeign) {
		t.Errorf("Dial: %v", err)
	}
	if _, err := Connect(); !errors.Is(err, errForeign) {
		t.Errorf("Connect: %v", err)
	}
}

// asNobody runs beNobody as another user, and returns the line it says.
func asNobody(t *testing.T, do, sock string) string {
	t.Helper()
	// The test's binary is in a directory that only its user may enter.
	b, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(os.Getenv("TMPDIR"), "nobody-"+do)
	if err := os.WriteFile(exe, b, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe)
	cmd.Dir = "/"
	cmd.Env = append(os.Environ(), "REX_NOBODY="+do, "REX_NOBODY_SOCK="+sock)
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 65534, Gid: 65534}}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Skipf("running a program as another user: %v", err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	line, _ := bufio.NewReader(out).ReadString('\n')
	return strings.TrimSpace(line)
}

// Before TestMain, which needs files that another user can't read.
func init() {
	if do := os.Getenv("REX_NOBODY"); do != "" {
		beNobody(do, os.Getenv("REX_NOBODY_SOCK"))
		os.Exit(0)
	}
}

// beNobody is what asNobody runs.
func beNobody(do, sock string) {
	switch do {
	case "listen":
		ln, err := net.Listen("unix", sock)
		if err != nil {
			os.Stdout.WriteString(err.Error() + "\n")
			return
		}
		os.Chmod(sock, 0o777)
		os.Stdout.WriteString("listening\n")
		for {
			if _, err := ln.Accept(); err != nil {
				return
			}
		}
	case "dial":
		conn, err := net.Dial("unix", sock)
		if err != nil {
			os.Stdout.WriteString(err.Error() + "\n")
			return
		}
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		conn.Write([]byte(`{"id":1,"op":"list"}` + "\n"))
		if line, err := bufio.NewReader(conn).ReadString('\n'); line != "" {
			os.Stdout.WriteString("answered " + line)
		} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
			os.Stdout.WriteString("no answer\n")
		} else {
			os.Stdout.WriteString("closed\n")
		}
	}
}
