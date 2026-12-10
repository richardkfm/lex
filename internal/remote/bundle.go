package remote

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// bundleFiles are what Lex puts on a machine, in the order the install
// moves them into place: lex-server last, as the probe looks for it.
var bundleFiles = []string{"libghostty-vt.so", "lex-server"}

// bundle is the server for one architecture.
type bundle struct {
	dir string
	// id names the server on the machine: a hash of its files, so that
	// each build of Lex has its own, and a build put there once is not
	// put there again.
	id string
}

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
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("Lex's server for linux-%s: %w", arch, err)
		}
		m[arch] = &bundle{dir: dir, id: id}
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

// archive returns the bundle's files as a gzipped tar, executable.
func (b *bundle) archive() ([]byte, error) {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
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
