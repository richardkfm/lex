//go:build linux

package remote

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"lex/internal/rex"
)

// fetchedServers is a directory of servers as a build that downloads
// them has it: linux-<arch>.json, for the server tgz at url.
func fetchedServers(t *testing.T, url string, tgz []byte, id string) string {
	t.Helper()
	dir := t.TempDir()
	b, _ := json.Marshal(Manifest{ID: id, URL: url, SHA256: sum(tgz)})
	if err := os.WriteFile(filepath.Join(dir, "linux-"+runtime.GOARCH+".json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A server Lex does not ship is downloaded as a machine first needs it,
// and kept: the next link to a machine without it takes it from the
// cache.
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
		sts.waitFor(t, Online)
		c, err := rex.ConnectWith(rex.Options{Dial: l.Dial})
		if err != nil {
			t.Fatal(err)
		}
		c.Shutdown()
		c.Close()
		l.Close()
		if _, installs := m.runs(); installs != 1 {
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
		st := sts.waitFor(t, Stopped)
		if st.Auth || !strings.Contains(st.Err.Error(), tc.want) {
			t.Errorf("%s: stopped with %v", tc.path, st.Err)
		}
		l.Close()
		if _, installs := m.runs(); installs != 0 {
			t.Errorf("%s: %d installs", tc.path, installs)
		}
	}
}
