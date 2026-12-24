package rex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Files reach the server's machine over connections of their own: the
// client says what comes (uploadStart), the server that it takes it, then
// the file's bytes go, and the server tells the path it wrote them to. The
// client sends nothing of the file before the first answer, which a server
// that knows no uploads refuses.

// uploadStart is the first line of a connection that brings a file.
type uploadStart struct {
	Op   string `json:"op"` // "upload"
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// uploadAnswer is the server's line once it is ready, and once it has all.
type uploadAnswer struct {
	OK    bool   `json:"ok,omitempty"`
	Path  string `json:"path,omitempty"`
	Error string `json:"error,omitempty"`
}

// ErrNoUpload is the error of uploads to a server of a Lex before them.
var ErrNoUpload = errors.New("the session server is of an older Lex, which takes no files")

// uploadKeep is how long the server keeps the files it was sent.
const uploadKeep = 7 * 24 * time.Hour

// uploadsDir holds the files sent, each in a directory of its own, so that
// they keep their names.
func uploadsDir() string { return filepath.Join(Dir(), "uploads") }

// takeUpload serves a connection that brings a file.
func takeUpload(conn net.Conn, r *bufio.Reader, u uploadStart) {
	defer conn.Close()
	answer := func(a uploadAnswer) {
		b, _ := json.Marshal(a)
		conn.Write(append(b, '\n'))
	}
	dropOldUploads(uploadsDir(), time.Now().Add(-uploadKeep))
	path, f, err := createUpload(u)
	if err != nil {
		answer(uploadAnswer{Error: err.Error()})
		return
	}
	answer(uploadAnswer{OK: true})
	rest := io.LimitReader(r, u.Size)
	n, err := io.Copy(f, rest)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n < u.Size {
		err = io.ErrUnexpectedEOF // canceled, or the link was lost
	}
	if err != nil {
		os.RemoveAll(filepath.Dir(path))
		answer(uploadAnswer{Error: err.Error()})
		// The client may still send, and reads the answer once it stops.
		io.Copy(io.Discard, rest)
		return
	}
	answer(uploadAnswer{OK: true, Path: path})
}

// createUpload makes the file an upload goes to.
func createUpload(u uploadStart) (string, *os.File, error) {
	if u.Size < 0 {
		return "", nil, errors.New("a file of no size")
	}
	if err := os.MkdirAll(uploadsDir(), 0o700); err != nil {
		return "", nil, err
	}
	dir := filepath.Join(uploadsDir(), NewID())
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", nil, err
	}
	path := filepath.Join(dir, uploadName(u.Name))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		os.Remove(dir)
		return "", nil, err
	}
	return path, f, nil
}

// uploadName is the name a file sent as name gets: its last part, without
// what no name may hold or a terminal would take for more than text.
func uploadName(name string) string {
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.Map(func(r rune) rune {
		if r == utf8.RuneError || !unicode.IsPrint(r) && r != ' ' {
			return '_'
		}
		return r
	}, name)
	const most = 200 // bytes, of the 255 file systems take
	if len(name) > most {
		ext := filepath.Ext(name)
		if len(ext) > 20 {
			ext = ""
		}
		name = strings.ToValidUTF8(name[:most-len(ext)], "") + ext
	}
	if strings.Trim(name, ". ") == "" {
		return "file"
	}
	return name
}

// dropOldUploads deletes the uploads in dir made before then.
func dropOldUploads(dir string, then time.Time) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !e.IsDir() || !validID(e.Name()) || !info.ModTime().Before(then) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			log.Printf("rex: deleting an old upload: %v", err)
		}
	}
}

// Upload sends a file of size bytes to the server's machine, and returns
// its path there. progress, when set, is told how much is sent as it goes.
// The server deletes the file after a week.
func (c *Client) Upload(ctx context.Context, name string, size int64, r io.Reader, progress func(sent int64)) (path string, err error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	conn, err := c.dial()
	if err != nil {
		return "", err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	defer func() {
		if err != nil && ctx.Err() != nil {
			path, err = "", ctx.Err()
		}
	}()
	b, _ := json.Marshal(uploadStart{Op: "upload", Name: name, Size: size})
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return "", err
	}
	answers := bufio.NewReader(conn)
	read := func() (a uploadAnswer, err error) {
		line, err := answers.ReadBytes('\n')
		if err != nil {
			return a, fmt.Errorf("%w: %w", ErrLost, err)
		}
		if err := json.Unmarshal(line, &a); err != nil {
			return a, err
		}
		if a.Error != "" {
			if strings.HasPrefix(a.Error, "unknown op") {
				return a, ErrNoUpload
			}
			return a, errors.New(a.Error)
		}
		return a, nil
	}
	if _, err := read(); err != nil {
		return "", err
	}
	// The server may fail before it has all, as with a full disk: its
	// answer then stops the sending.
	type result struct {
		a   uploadAnswer
		err error
	}
	last := make(chan result, 1)
	go func() {
		a, err := read()
		if err != nil {
			conn.Close()
		}
		last <- result{a, err}
	}()
	src := io.LimitReader(r, size)
	buf := make([]byte, 64<<10)
	var sent int64
	for sent < size {
		n, rerr := src.Read(buf)
		if n > 0 {
			if _, werr := conn.Write(buf[:n]); werr != nil {
				conn.Close()
				if res := <-last; res.err != nil {
					return "", res.err
				}
				return "", fmt.Errorf("%w: %w", ErrLost, werr)
			}
			sent += int64(n)
			if progress != nil {
				progress(sent)
			}
		}
		if rerr != nil && sent < size {
			if rerr == io.EOF {
				rerr = errors.New("the file got shorter as it was read")
			}
			return "", rerr
		}
	}
	res := <-last
	return res.a.Path, res.err
}
