package rex

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
)

// A port of the server's machine is reached over connections of their own:
// the client names it (forwardStart), the server connects to it there and
// says so, and the two are one connection from then on.

// forwardStart is the first line of a connection to a port.
type forwardStart struct {
	Op   string `json:"op"` // "forward"
	Port int    `json:"port"`
}

// ErrNoForward is the error of reaching ports through a server of a Lex
// before them.
var ErrNoForward = errors.New("the session server is of an older Lex, which forwards no ports")

// PortInfo is a TCP port of the machine a program listens on, reached
// there as localhost.
type PortInfo struct {
	Port int `json:"port"`
	// Program and Dir are those of the program, when it is the user's.
	Program string `json:"program,omitempty"`
	Dir     string `json:"dir,omitempty"`
}

// serveForward connects conn to a port of this machine.
func serveForward(conn net.Conn, port int) {
	to, err := dialPort(port)
	if err != nil {
		b, _ := json.Marshal(map[string]string{"error": err.Error()})
		conn.Write(append(b, '\n'))
		conn.Close()
		return
	}
	// The client sends nothing before this.
	conn.Write([]byte(`{"ok":true}` + "\n"))
	splice(conn, to)
}

// dialPort connects to a port of localhost, which programs listen on as
// 127.0.0.1, ::1 or both.
func dialPort(port int) (net.Conn, error) {
	if port < 1 || port > 65535 {
		return nil, fmt.Errorf("no port %d", port)
	}
	// Not by name, for which net.Dial has a resolver (localDial).
	for _, ip := range []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback} {
		c, err := net.DialTCP("tcp", nil, &net.TCPAddr{IP: ip, Port: port})
		if err == nil {
			return c, nil
		}
	}
	return nil, fmt.Errorf("nothing listens on port %d", port)
}

// DialPort connects to a port of the server's machine, as its localhost.
func (c *Client) DialPort(port int) (net.Conn, error) {
	if !c.Online() {
		return nil, ErrOffline // dialing would wait for the link
	}
	conn, err := c.dial()
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(forwardStart{Op: "forward", Port: port})
	if _, err = conn.Write(append(b, '\n')); err == nil {
		err = readOK(conn)
	}
	if err != nil {
		conn.Close()
		return nil, olderServer(err, ErrNoForward)
	}
	return conn, nil
}

// Ports returns the ports programs listen on at the server's machine.
func (c *Client) Ports() (ports []PortInfo, err error) {
	err = c.call(Request{Op: "ports"}, &ports)
	return ports, olderServer(err, ErrNoForward)
}

// olderServer turns the error of a server that does not know a request
// into older.
func olderServer(err, older error) error {
	if err != nil && strings.HasPrefix(err.Error(), "unknown op") {
		return older
	}
	return err
}
