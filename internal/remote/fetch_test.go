//go:build linux

package remote

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lex/internal/rex"
)

// fetchedServers is a directory of servers as a build that downloads
// them has it: linux-<arch>.json, for the server tgz at url.
func fetchedServers(t *testing.T, url string, tgz []byte, id string) string {
	t.Helper()
	dir := t.TempDir()
	b, _ := json.Marshal(Manifest{ID: id, URL: url, SHA256: sum(tgz), Size: int64(len(tgz))})
	if err := os.WriteFile(filepath.Join(dir, "linux-"+runtime.GOARCH+".json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A server Lex does not ship is downloaded as a machine first needs it,
// once allowed, and kept: the next link to a machine without it takes it
// from the cache, without asking.
func TestLinkFetches(t *testing.T) {
	tgz, id, err := Pack(filepath.Join(servers, "linux-"+runtime.GOARCH))
	if err != nil {
		t.Fatal(err)
	}
	var gets atomic.Int32
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets.Add(1)
		w.Write(tgz)
	}))
	defer hs.Close()
	cache := filepath.Join(t.TempDir(), "cache")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(cache, "0123456789abcdef.tar.gz")
	os.WriteFile(stale, []byte("an older build's"), 0o644)
	dir := fetchedServers(t, hs.URL+"/lex-server.tar.gz", tgz, id)

	for i := range 2 {
		m := newMachine(t)
		sts := newStatuses()
		l, err := New("test-host", Options{Servers: dir, Cache: cache, OnStatus: sts.add})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			st := sts.waitFor(t, Stopped)
			if n := st.Need; n == nil || n.Arch != runtime.GOARCH || n.URL != hs.URL+"/lex-server.tar.gz" || n.Size != int64(len(tgz)) || n.Failed {
				t.Fatalf("stopped with %v, need %+v: want a need to download", st.Err, st.Need)
			}
			if n := gets.Load(); n != 0 {
				t.Fatalf("%d downloads before asked", n)
			}
			l.Download()
		}
		sts.waitFor(t, Online)
		c, err := rex.ConnectWith(rex.Options{Dial: l.Dial})
		if err != nil {
			t.Fatal(err)
		}
		c.Shutdown()
		c.Close()
		l.Close()
		if installs := l.installed(); installs != 1 {
			t.Errorf("link %d: %d installs", i, installs)
		}
		if _, err := os.Stat(filepath.Join(m.home, ".local", "share", "lex", "server", id, "lex-server")); err != nil {
			t.Errorf("link %d: not on the machine: %v", i, err)
		}
	}
	if n := gets.Load(); n != 1 {
		t.Errorf("%d downloads, want 1", n)
	}
	if _, err := os.Stat(filepath.Join(cache, id+".tar.gz")); err != nil {
		t.Errorf("not kept: %v", err)
	}
	if _, err := os.Stat(stale); err == nil {
		t.Error("an older build's archive stayed in the cache")
	}
}

// A server not published yet, or not the one named, stops the link.
func TestLinkFetchFails(t *testing.T) {
	tgz, id, err := Pack(filepath.Join(servers, "linux-"+runtime.GOARCH))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		w.Write(append(tgz[:len(tgz):len(tgz)], 0))
	}))
	defer hs.Close()
	for _, tc := range []struct{ path, want string }{
		{"/missing", "this build's release is not published"},
		{"/other", "is not the one this Lex expects"},
	} {
		m := newMachine(t)
		sts := newStatuses()
		l, err := New("test-host", Options{Servers: fetchedServers(t, hs.URL+tc.path, tgz, id), OnStatus: sts.add})
		if err != nil {
			t.Fatal(err)
		}
		sts.waitFor(t, Stopped)
		l.Download()
		st := sts.waitFor(t, Stopped)
		if st.Auth || st.Need == nil || !st.Need.Failed || !strings.Contains(st.Err.Error(), tc.want) {
			t.Errorf("%s: stopped with %v, need %+v", tc.path, st.Err, st.Need)
		}
		l.Close()
		if all := m.runs(); all != 2 {
			t.Errorf("%s: %d runs of ssh", tc.path, all)
		}
		if _, err := os.Stat(filepath.Join(m.home, ".local", "share", "lex", "server", id)); err == nil {
			t.Errorf("%s: installed", tc.path)
		}
	}
}

// Closing a link does not wait for a download that hangs.
func TestLinkCloseFetching(t *testing.T) {
	got, end := make(chan struct{}, 1), make(chan struct{})
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- struct{}{}
		<-end
	}))
	defer hs.Close()
	defer close(end)
	newMachine(t)
	sts := newStatuses()
	l, err := New("test-host", Options{Servers: fetchedServers(t, hs.URL, nil, "0123456789abcdef"), OnStatus: sts.add})
	if err != nil {
		t.Fatal(err)
	}
	sts.waitFor(t, Stopped)
	l.Download()
	<-got
	closed := make(chan struct{})
	go func() { l.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Error("Close waits")
	}
}

// A server can be given as an archive, where Lex has none to download:
// it is checked, put on the machine, and kept for the next links of the
// same build.
func TestLinkOwnArchive(t *testing.T) {
	tgz, id, err := Pack(filepath.Join(servers, "linux-"+runtime.GOARCH))
	if err != nil {
		t.Fatal(err)
	}
	none := t.TempDir() // a build from source, without servers
	cache := filepath.Join(t.TempDir(), "cache")
	arm := append([]byte("\x7fELF"), make([]byte, 60)...)
	arm[18] = 40 // e_machine, of 32-bit ARM
	for i := range 2 {
		m := newMachine(t)
		sts := newStatuses()
		l, err := New("test-host", Options{Servers: none, Cache: cache, OnStatus: sts.add})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			st := sts.waitFor(t, Stopped)
			if n := st.Need; n == nil || n.Arch != runtime.GOARCH || n.URL != "" {
				t.Fatalf("stopped with %v, need %+v: want a need with nothing to download", st.Err, st.Need)
			}
			for _, bad := range []struct {
				tgz  []byte
				want string
			}{
				{[]byte("not gzip"), "not an archive of Lex's server"},
				{gzipTar(t, map[string][]byte{"lex-server": []byte("x")}), "it has no libghostty-vt.so"},
				{gzipTar(t, map[string][]byte{"lex-server": []byte("#!/bin/sh"), "libghostty-vt.so": nil}), "not a Linux program"},
				{gzipTar(t, map[string][]byte{"lex-server": arm, "libghostty-vt.so": nil}), "is for ARM, not for " + runtime.GOARCH},
			} {
				if err := l.UseArchive(bad.tgz); err == nil || !strings.Contains(err.Error(), bad.want) {
					t.Errorf("a bad archive: %v, want %q", err, bad.want)
				}
			}
			if err := l.UseArchive(tgz); err != nil {
				t.Fatal(err)
			}
		}
		sts.waitFor(t, Online)
		c, err := rex.ConnectWith(rex.Options{Dial: l.Dial})
		if err != nil {
			t.Fatal(err)
		}
		c.Shutdown()
		c.Close()
		l.Close()
		if _, err := os.Stat(filepath.Join(m.home, ".local", "share", "lex", "server", id, "lex-server")); err != nil {
			t.Errorf("link %d: not on the machine: %v", i, err)
		}
	}
	// Another build asks again.
	other := t.TempDir()
	b, _ := json.Marshal(Manifest{ID: "0123456789abcdef", URL: "http://127.0.0.1:1/x", SHA256: strings.Repeat("0", 64)})
	os.WriteFile(filepath.Join(other, "linux-"+runtime.GOARCH+".json"), b, 0o644)
	newMachine(t)
	sts := newStatuses()
	l, err := New("test-host", Options{Servers: other, Cache: cache, OnStatus: sts.add})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if st := sts.waitFor(t, Stopped); st.Need == nil || st.Need.URL == "" {
		t.Errorf("another build: stopped with %v, need %+v", st.Err, st.Need)
	}
}

// gzipTar packs files, in no order, as a gzipped tar.
func gzipTar(t *testing.T, files map[string][]byte) []byte {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for name, data := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write(data)
	}
	tw.Close()
	zw.Close()
	return buf.Bytes()
}
