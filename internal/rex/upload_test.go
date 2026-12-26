package rex

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestUploadName(t *testing.T) {
	for in, want := range map[string]string{
		"shot.png": "shot.png", "My Shot (2).png": "My Shot (2).png", "日本.txt": "日本.txt",
		"/etc/passwd": "passwd", `C:\a\b.txt`: "b.txt", "../../x": "x", "a/": "file",
		"": "file", ".": "file", "..": "file", ".env": ".env",
		"a\nrm -rf\x1b.txt": "a_rm -rf_.txt", "a\u202egnp.exe": "a_gnp.exe", "\xff.txt": "_.txt",
	} {
		if got := uploadName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := uploadName(strings.Repeat("é", 200) + ".png"); len(got) > 200 || !strings.HasSuffix(got, "é.png") {
		t.Errorf("a long name became %q", got)
	}
}

// uploadClient is a client whose connections the server's upload serves.
func uploadClient(t *testing.T, serve func(net.Conn)) *Client {
	t.Setenv("LEX_DIR", t.TempDir())
	return &Client{dial: func() (net.Conn, error) {
		a, b := net.Pipe()
		go serve(b)
		return a, nil
	}}
}

func serveUpload(conn net.Conn) { handleAlone(conn) }

// handleAlone serves a connection, with no server around it.
func handleAlone(conn net.Conn) {
	s := &Server{conns: map[*lineConn]struct{}{}}
	s.handle(s.lines(conn, nil))
}

func uploads(t *testing.T) (files []string) {
	files, err := filepath.Glob(filepath.Join(uploadsDir(), "*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestUpload(t *testing.T) {
	var serving sync.WaitGroup
	c := uploadClient(t, func(conn net.Conn) { defer serving.Done(); serveUpload(conn) })
	dial := c.dial
	c.dial = func() (net.Conn, error) { serving.Add(1); return dial() }
	data := bytes.Repeat([]byte("line\n{\"op\":\"shutdown\"}\n"), 20000)
	var told int64
	path, err := c.Upload(context.Background(), "a b.txt", int64(len(data)), bytes.NewReader(data), func(n int64) { told = n })
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, data) || told != int64(len(data)) {
		t.Errorf("%d bytes arrived and %d were told, of %d", len(got), told, len(data))
	}
	if filepath.Base(path) != "a b.txt" || !strings.HasPrefix(path, uploadsDir()) {
		t.Errorf("the path is %q", path)
	}
	// Another of the name takes a path of its own, and one may be empty.
	other, err := c.Upload(context.Background(), "a b.txt", 0, strings.NewReader(""), nil)
	if err != nil || other == path {
		t.Errorf("the second one: %q, %v", other, err)
	}

	// What does not arrive whole leaves nothing.
	if _, err := c.Upload(context.Background(), "short", 10, strings.NewReader("abc"), nil); err == nil {
		t.Error("a file shorter than told was taken")
	}
	ctx, cancel := context.WithCancel(context.Background())
	_, err = c.Upload(ctx, "canceled", 1<<30, endless{}, func(n int64) {
		if n > 1<<20 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
	serving.Wait() // it deletes what it has after the client is gone
	if got := uploads(t); len(got) != 2 {
		t.Errorf("files left: %q", got)
	}
}

type endless struct{}

func (endless) Read(p []byte) (int, error) { return len(p), nil }

func TestUploadRefused(t *testing.T) {
	// A server before uploads answers as to any request it does not know.
	c := uploadClient(t, func(conn net.Conn) {
		defer conn.Close()
		bufio.NewReader(conn).ReadBytes('\n')
		conn.Write([]byte(`{"id":0,"error":"unknown op \"upload\""}` + "\n"))
	})
	if _, err := c.Upload(context.Background(), "a", 3, strings.NewReader("abc"), nil); !errors.Is(err, ErrNoUpload) {
		t.Errorf("an older server: %v", err)
	}
	// One whose disk is full says so in the middle.
	c = uploadClient(t, func(conn net.Conn) {
		defer conn.Close()
		r := bufio.NewReader(conn)
		r.ReadBytes('\n')
		conn.Write([]byte(`{"ok":true}` + "\n"))
		io.CopyN(io.Discard, r, 100<<10)
		conn.Write([]byte(`{"error":"no space left on device"}` + "\n"))
		io.Copy(io.Discard, r)
	})
	if _, err := c.Upload(context.Background(), "a", 1<<40, endless{}, nil); err == nil || err.Error() != "no space left on device" {
		t.Errorf("a full disk: %v", err)
	}
}

func TestDropOldUploads(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-uploadKeep - time.Hour)
	for _, name := range []string{"0123456789ab", "ba9876543210", "mine"} {
		os.Mkdir(filepath.Join(dir, name), 0o700)
		os.WriteFile(filepath.Join(dir, name, "f"), nil, 0o600)
	}
	os.Chtimes(filepath.Join(dir, "0123456789ab"), old, old)
	os.Chtimes(filepath.Join(dir, "mine"), old, old)
	dropOldUploads(dir, time.Now().Add(-uploadKeep))
	var left []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if got := strings.Join(left, " "); got != "ba9876543210 mine" {
		t.Errorf("left %q", got)
	}
}
