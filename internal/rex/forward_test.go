package rex

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// forwardClient is a client, connected, whose connections serve gets.
func forwardClient(serve func(net.Conn)) *Client {
	up := make(chan struct{})
	close(up)
	return &Client{up: up, dial: func() (net.Conn, error) {
		a, b := net.Pipe()
		go serve(b)
		return a, nil
	}}
}

func TestDialPort(t *testing.T) {
	c := forwardClient(func(conn net.Conn) { (&Server{}).handle(conn) })
	for _, addr := range []string{"127.0.0.1:0", "[::1]:0"} {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			t.Logf("%s: %v", addr, err) // a machine without IPv6
			continue
		}
		defer ln.Close()
		data := bytes.Repeat([]byte("0123456789"), 100000)
		go func() {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(conn).ReadString('\n')
			conn.Write([]byte(line))
			conn.Write(data)
			conn.Close()
		}()
		port := ln.Addr().(*net.TCPAddr).Port
		conn, err := c.DialPort(port)
		if err != nil {
			t.Fatal(err)
		}
		conn.Write([]byte("hello\n"))
		// All it answered comes, also as it hangs up at once.
		if got, _ := io.ReadAll(conn); string(got) != "hello\n"+string(data) {
			t.Errorf("%s: %d bytes came, of %d", addr, len(got), len(data)+6)
		}
		conn.Close()
		ln.Close()
		if _, err := c.DialPort(port); err == nil || !strings.Contains(err.Error(), "nothing listens") {
			t.Errorf("a port nothing listens on: %v", err)
		}
	}
	if _, err := c.DialPort(70000); err == nil {
		t.Error("port 70000 was taken")
	}
	old := forwardClient(func(conn net.Conn) {
		defer conn.Close()
		bufio.NewReader(conn).ReadBytes('\n')
		conn.Write([]byte(`{"id":0,"error":"unknown op \"forward\""}` + "\n"))
	})
	if _, err := old.DialPort(80); !errors.Is(err, ErrNoForward) {
		t.Errorf("an older server: %v", err)
	}
}

func TestListPorts(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("found on Linux only")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	ports := listPorts()
	i := slices.IndexFunc(ports, func(p PortInfo) bool { return p.Port == port })
	if i < 0 {
		t.Fatalf("port %d is not among %+v", port, ports)
	}
	if p := ports[i]; p.Program != "rex.test" && !strings.Contains(p.Program, "test") || p.Dir == "" {
		t.Errorf("the port's program: %+v", p)
	}
}
