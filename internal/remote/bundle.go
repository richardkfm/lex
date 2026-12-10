package remote

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// bundleFiles are what Lex puts on a machine, in the order the install
// moves them into place: lex-server last, as the probe looks for it.
var bundleFiles = []string{"libghostty-vt.so", "lex-server"}

// bundle is the server for one architecture.
type bundle struct {
	arch string
	// dir holds the server's files, for a server the app has.
	dir string
	// fetch names the archive of the server, for one Lex downloads.
	fetch *Manifest
	// id names the server on the machine: a hash of its files, so that
	// each build of Lex has its own, and a build put there once is not
	// put there again.
	id string
}

// Manifest names a server Lex downloads as a machine first needs it,
// rather than ship it: linux-<arch>.json in Options.Servers, where
// linux-<arch>/ is not. Pack makes the archive and gives its ID.
type Manifest struct {
	// ID is the server's id, as Pack gives it.
	ID string `json:"id"`
	// URL is where the archive is, and SHA256 its hash, hex.
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
}

// maxArchive bounds a download: the server's archive is a few MB.
const maxArchive = 64 << 20

// fetchClient downloads servers.
var fetchClient = &http.Client{Timeout: 5 * time.Minute}

// servers finds the server for each architecture in Options.Servers, and
// hashes it. An architecture without one is missing from the map.
func (l *Link) servers() (map[string]*bundle, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.bundles != nil {
		return l.bundles, nil
	}
	m := map[string]*bundle{}
	for _, arch := range []string{"amd64", "arm64"} {
		dir := filepath.Join(l.o.Servers, "linux-"+arch)
		id, err := hashFiles(dir)
		if err == nil {
			m[arch] = &bundle{arch: arch, dir: dir, id: id}
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("Lex's server for linux-%s: %w", arch, err)
		}
		b, err := os.ReadFile(dir + ".json")
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		var f Manifest
		if err == nil {
			err = json.Unmarshal(b, &f)
		}
		if err == nil && (f.ID == "" || f.URL == "" || len(f.SHA256) != 64) {
			err = errors.New("it lacks the id, url or sha256")
		}
		if err != nil {
			return nil, fmt.Errorf("Lex's server for linux-%s: %s.json: %w", arch, dir, err)
		}
		m[arch] = &bundle{arch: arch, fetch: &f, id: f.ID}
	}
	if len(m) == 0 {
		return nil, fmt.Errorf("this Lex has no server to put on other machines (in %s)", l.o.Servers)
	}
	l.bundles = m
	return m, nil
}

func hashFiles(dir string) (string, error) {
	h := sha256.New()
	for _, name := range bundleFiles {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s %d\n", name, len(b))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))[:16], nil
}

// Pack returns the server in dir, its lex-server and libghostty-vt.so,
// as the gzipped tar Lex puts on machines, and the server's id: what a
// Manifest names.
func Pack(dir string) (tgz []byte, id string, err error) {
	id, err = hashFiles(dir)
	if err != nil {
		return nil, "", err
	}
	tgz, err = (&bundle{dir: dir}).pack()
	return tgz, id, err
}

// archive returns the bundle's files as a gzipped tar, executable: from
// its directory, or downloaded, then kept in Options.Cache.
func (l *Link) archive(b *bundle) ([]byte, error) {
	if b.fetch == nil {
		tgz, err := b.pack()
		if err != nil {
			return nil, &stopError{err: err}
		}
		return tgz, nil
	}
	return b.download(l.o.Cache)
}

func (b *bundle) pack() ([]byte, error) {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	tw := tar.NewWriter(zw)
	for _, name := range bundleFiles {
		data, err := os.ReadFile(filepath.Join(b.dir, name))
		if err != nil {
			return nil, err
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(data); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// download returns the archive the bundle names: the one in cache, or
// downloaded and put there, in place of those of other builds. A failure
// to reach the server tries again; one the server answers, or an archive
// not the one named, stops.
func (b *bundle) download(cache string) ([]byte, error) {
	f := b.fetch
	path := ""
	if cache != "" {
		path = filepath.Join(cache, f.ID+".tar.gz")
		if data, err := os.ReadFile(path); err == nil && sum(data) == f.SHA256 {
			return data, nil
		}
	}
	resp, err := fetchClient.Get(f.URL)
	if err != nil {
		return nil, fmt.Errorf("downloading Lex's server for Linux %s: %w", b.arch, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, &stopError{err: fmt.Errorf("Lex's server for Linux %s is not available from %s: this build's release is not published", b.arch, f.URL)}
	case resp.StatusCode >= 500:
		return nil, fmt.Errorf("downloading Lex's server for Linux %s: %s", b.arch, resp.Status)
	case resp.StatusCode != http.StatusOK:
		return nil, &stopError{err: fmt.Errorf("downloading Lex's server for Linux %s from %s: %s", b.arch, f.URL, resp.Status)}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxArchive+1))
	if err != nil {
		return nil, fmt.Errorf("downloading Lex's server for Linux %s: %w", b.arch, err)
	}
	if len(data) > maxArchive || sum(data) != f.SHA256 {
		return nil, &stopError{err: fmt.Errorf("the server downloaded from %s is not the one this Lex expects", f.URL)}
	}
	if path != "" {
		keep(cache, path, data)
	}
	return data, nil
}

// keep writes the archive to path in cache, and deletes the other
// archives there, as best it can.
func keep(cache, path string, data []byte) {
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return
	}
	old, _ := filepath.Glob(filepath.Join(cache, "*.tar.gz"))
	tmp := path + ".part"
	if err := os.WriteFile(tmp, data, 0o644); err != nil || os.Rename(tmp, path) != nil {
		os.Remove(tmp)
		return
	}
	for _, o := range old {
		if o != path {
			os.Remove(o)
		}
	}
}

func sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// The scripts run with sh on the machine, inside single quotes: they hold
// none, nor "!" (csh), and are one line.
//
// Lex's files there:
//
//	~/.local/share/lex/server/<id>/   lex-server and libghostty-vt.so
//	~/.local/state/lex/               the server's: its socket, log,
//	                                  layout, and the lex command
const (
	serverBase = `"$HOME/.local/share/lex/server"`
	stateDir   = `"$HOME/.local/state/lex"`
)

// probeScript runs the bridge of the server for the machine's
// architecture, when it is there: "lex-ok", then the bridge's streams.
// Otherwise it says "lex-install <uname -m>", or "lex-unsupported
// <uname -sm>" on a machine other than Linux.
func probeScript(srv map[string]*bundle) string {
	id := func(arch string) string {
		if b := srv[arch]; b != nil {
			return b.id
		}
		return "none"
	}
	return strings.Join([]string{
		`b=` + serverBase,
		`case "$(uname -sm)" in "Linux x86_64") d="$b/` + id("amd64") + `";; "Linux aarch64"|"Linux arm64"|"Linux armv8l") d="$b/` + id("arm64") + `";; *) echo "lex-unsupported $(uname -sm)"; exit 0;; esac`,
		`if [ -x "$d/lex-server" ] && [ -f "$d/libghostty-vt.so" ]; then echo lex-ok; LEX_DIR=` + stateDir + ` exec "$d/lex-server" bridge; fi`,
		`echo "lex-install $(uname -m)"`,
	}, "; ")
}

// exitNoRun is the install script's exit code when the server it put on
// the machine does not run there, as with a C library older than the
// terminal library's.
const exitNoRun = 3

// installScript unpacks the tar on its standard input as the server id,
// checks that it runs, moves it into place, deletes the servers of other
// builds that no process runs from, and says "lex-installed".
func installScript(id string) string {
	return strings.Join([]string{
		`b=` + serverBase,
		`d="$b/` + id + `"`,
		`mkdir -p "$b" && t=$(mktemp -d "$b/.new.XXXXXX") || exit 1`,
		`gzip -dc | tar -xf - -C "$t" || { rm -rf "$t"; exit 1; }`,
		`"$t/lex-server" check >/dev/null || { rm -rf "$t"; exit ` + fmt.Sprint(exitNoRun) + `; }`,
		`{ mkdir -p "$d" && mv -f "$t/libghostty-vt.so" "$d/" && mv -f "$t/lex-server" "$d/"; } || { rm -rf "$t"; exit 1; }`,
		`rm -rf "$t"`,
		`for o in "$b"/*; do [ "$o" = "$d" ] && continue; u=; for p in /proc/[0-9]*/exe; do case "$(readlink "$p" 2>/dev/null)" in "$o"/*) u=1; break;; esac; done; [ -n "$u" ] || rm -rf "$o"; done`,
		`echo lex-installed`,
	}, "; ")
}
