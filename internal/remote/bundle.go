package remote

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// bundleFiles are what Lex puts on a machine, in the order the install
// moves them into place: lex-server last, as the probe looks for it.
var bundleFiles = []string{"libghostty-vt.so", "lex-server"}

// arches are the architectures Lex has servers for.
var arches = []string{"amd64", "arm64"}

// bundle is the server for one architecture.
type bundle struct {
	arch string
	// dir holds the server's files, for a server the app has.
	dir string
	// fetch names the archive of the server, for one Lex downloads.
	fetch *Manifest
	// file is an archive of the server given with UseArchive, kept in
	// Options.Cache; data is one given without a cache.
	file string
	data []byte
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
	// URL is where the archive is, SHA256 its hash, hex, and Size its
	// length.
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size,omitempty"`
}

// Need tells that a machine needs a server this Lex does not have at
// hand: the link stops with it, and goes on once Download allows the
// download, or UseArchive gives the server.
type Need struct {
	// Arch is the machine's architecture, as Go names it: arm64.
	Arch string
	// URL is where the server would be downloaded from, and Size its
	// length (0 when unknown); "" when this Lex has none to download, as
	// a build from source.
	URL  string
	Size int64
	// Failed tells that the download was allowed, and failed: Err says
	// why.
	Failed bool
}

// maxArchive bounds a download: the server's archive is a few MB.
const maxArchive = 64 << 20

// fetchClient downloads servers.
var fetchClient = &http.Client{Timeout: 5 * time.Minute}

// servers finds the server for each architecture in Options.Servers, and
// hashes it, and the archives given with UseArchive for this build of
// Lex. An architecture without one is missing from the map.
func (l *Link) servers() (map[string]*bundle, error) {
	l.mu.Lock()
	m := l.bundles
	l.mu.Unlock()
	if m != nil {
		return m, nil
	}
	// Without l.mu, which the app's main thread takes for the status: it
	// would wait for the disk.
	m = map[string]*bundle{}
	for _, arch := range arches {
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
	build := buildKey(m)
	for _, arch := range arches {
		if b := m[arch]; b == nil || b.fetch != nil {
			if own := l.ownArchive(arch, build); own != nil {
				m[arch] = own
			}
		}
	}
	l.mu.Lock()
	l.bundles, l.build = m, build
	l.mu.Unlock()
	return m, nil
}

// buildKey names this build of Lex by the servers it has: an archive
// given with UseArchive serves the build it was given to.
func buildKey(m map[string]*bundle) string {
	h := sha256.New()
	for _, arch := range arches {
		if b := m[arch]; b != nil {
			fmt.Fprintf(h, "%s %s\n", arch, b.id)
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// ownRecord is own-linux-<arch>.json in Options.Cache: the archive given
// for an architecture, own-<id>.tar.gz there, and the build it serves.
type ownRecord struct {
	Build string `json:"build"`
	ID    string `json:"id"`
}

// ownArchive returns the server given with UseArchive for arch, for this
// build, or nil.
func (l *Link) ownArchive(arch, build string) *bundle {
	if l.o.Cache == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(l.o.Cache, "own-linux-"+arch+".json"))
	if err != nil {
		return nil
	}
	var r ownRecord
	if json.Unmarshal(b, &r) != nil || r.Build != build || r.ID == "" {
		return nil
	}
	file := filepath.Join(l.o.Cache, "own-"+r.ID+".tar.gz")
	if _, err := os.Stat(file); err != nil {
		return nil
	}
	return &bundle{arch: arch, file: file, id: r.ID}
}

// UseArchive gives the link the server for the machine it needs one for
// (Status.Need), as an archive of lex-server and libghostty-vt.so, as
// Pack makes and a release of Lex has, and has it try again. The archive
// is kept in Options.Cache, for the next links of this build of Lex.
func (l *Link) UseArchive(tgz []byte) error {
	l.mu.Lock()
	need, build := l.status.Need, l.build
	l.mu.Unlock()
	if need == nil {
		return errors.New("the machine needs no server")
	}
	files, err := unpack(tgz)
	if err != nil {
		return fmt.Errorf("not an archive of Lex's server: %w", err)
	}
	if err := checkArch(files["lex-server"], need.Arch); err != nil {
		return err
	}
	id := hashData(files)
	b := &bundle{arch: need.Arch, id: id}
	if l.o.Cache == "" {
		b.data = tgz
	} else {
		b.file = filepath.Join(l.o.Cache, "own-"+id+".tar.gz")
		if err := keepOwn(l.o.Cache, need.Arch, b.file, tgz, ownRecord{Build: build, ID: id}); err != nil {
			return err
		}
	}
	l.mu.Lock()
	m := maps.Clone(l.bundles) // the link's connect reads the old one
	m[need.Arch] = b
	l.bundles = m
	l.mu.Unlock()
	l.Retry()
	return nil
}

// Download allows the link to download the server the machine needs
// (Status.Need), and has it try again.
func (l *Link) Download() {
	l.mu.Lock()
	l.download = true
	l.mu.Unlock()
	l.Retry()
}

// unpack returns the server's files in the archive tgz.
func unpack(tgz []byte) (map[string][]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(tgz))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(zr)
	files := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		name := strings.TrimPrefix(h.Name, "./")
		if h.Typeflag != tar.TypeReg || !slices.Contains(bundleFiles, name) {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, maxArchive))
		if err != nil {
			return nil, err
		}
		files[name] = data
	}
	for _, name := range bundleFiles {
		if files[name] == nil {
			return nil, fmt.Errorf("it has no %s", name)
		}
	}
	return files, nil
}

// checkArch tells whether exe is a Linux program for arch, by the start of
// its ELF header: debug/elf would do, for 170 KB of Lex.
func checkArch(exe []byte, arch string) error {
	if len(exe) < 64 || string(exe[:4]) != "\x7fELF" {
		return errors.New("its lex-server is not a Linux program")
	}
	// Little-endian, as both arches' programs are.
	machine := binary.LittleEndian.Uint16(exe[18:])
	name := map[uint16]string{62: "X86_64", 183: "AARCH64", 3: "386", 40: "ARM", 243: "RISCV"}[machine]
	if want := map[string]uint16{"amd64": 62, "arm64": 183}[arch]; machine != want {
		return fmt.Errorf("its lex-server is for %s, not for %s", cmp.Or(name, fmt.Sprintf("machine %d", machine)), arch)
	}
	return nil
}

func hashFiles(dir string) (string, error) {
	files := map[string][]byte{}
	for _, name := range bundleFiles {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		files[name] = b
	}
	return hashData(files), nil
}

func hashData(files map[string][]byte) string {
	h := sha256.New()
	for _, name := range bundleFiles {
		b := files[name]
		fmt.Fprintf(h, "%s %d\n", name, len(b))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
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

// cached returns the archive the bundle names to download, or nil when it
// is not in cache.
func (b *bundle) cached(cache string) []byte {
	if cache == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(cache, b.fetch.ID+".tar.gz"))
	if err != nil || sum(data) != b.fetch.SHA256 {
		return nil
	}
	return data
}

// archive returns the bundle's files as a gzipped tar, executable: from
// its directory, the archive given, or downloaded, then kept in
// Options.Cache.
func (l *Link) archive(b *bundle) ([]byte, error) {
	switch {
	case b.data != nil:
		return b.data, nil
	case b.file != "":
		tgz, err := os.ReadFile(b.file)
		if err != nil {
			return nil, &stopError{err: err}
		}
		return tgz, nil
	case b.fetch != nil:
		// Close ends the download too, rather than wait for it.
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			select {
			case <-l.done:
				cancel()
			case <-ctx.Done():
			}
		}()
		return b.download(ctx, l.o.Cache)
	}
	tgz, err := b.pack()
	if err != nil {
		return nil, &stopError{err: err}
	}
	return tgz, nil
}

func (b *bundle) pack() ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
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
// not the one named, stops, as a Need that failed.
func (b *bundle) download(ctx context.Context, cache string) ([]byte, error) {
	f := b.fetch
	if data := b.cached(cache); data != nil {
		return data, nil
	}
	failed := func(err error) error {
		return &stopError{err: err, need: &Need{Arch: b.arch, URL: f.URL, Size: f.Size, Failed: true}}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if err != nil {
		return nil, fmt.Errorf("downloading Lex's server for Linux %s: %w", b.arch, err)
	}
	resp, err := fetchClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("downloading Lex's server for Linux %s: %w", b.arch, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, failed(fmt.Errorf("Lex's server for Linux %s is not available from %s: this build's release is not published", b.arch, f.URL))
	case resp.StatusCode >= 500:
		return nil, fmt.Errorf("downloading Lex's server for Linux %s: %s", b.arch, resp.Status)
	case resp.StatusCode != http.StatusOK:
		return nil, failed(fmt.Errorf("downloading Lex's server for Linux %s from %s: %s", b.arch, f.URL, resp.Status))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxArchive+1))
	if err != nil {
		return nil, fmt.Errorf("downloading Lex's server for Linux %s: %w", b.arch, err)
	}
	if len(data) > maxArchive || sum(data) != f.SHA256 {
		return nil, failed(fmt.Errorf("the server downloaded from %s is not the one this Lex expects", f.URL))
	}
	if cache != "" {
		keep(cache, filepath.Join(cache, f.ID+".tar.gz"), data)
	}
	return data, nil
}

// keep writes the archive downloaded to path in cache, and deletes the
// other archives downloaded there, as best it can.
func keep(cache, path string, data []byte) {
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return
	}
	old, _ := filepath.Glob(filepath.Join(cache, "*.tar.gz"))
	if err := writeFile(path, data); err != nil {
		return
	}
	for _, o := range old {
		if o != path && !strings.HasPrefix(filepath.Base(o), "own-") {
			os.Remove(o)
		}
	}
}

// keepOwn writes an archive given for arch to path in cache, with its
// record, in place of the one given before.
func keepOwn(cache, arch, path string, data []byte, r ownRecord) error {
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return err
	}
	rec := filepath.Join(cache, "own-linux-"+arch+".json")
	var before ownRecord
	if b, err := os.ReadFile(rec); err == nil && json.Unmarshal(b, &before) == nil && before.ID != "" && before.ID != r.ID {
		defer os.Remove(filepath.Join(cache, "own-"+before.ID+".tar.gz"))
	}
	if err := writeFile(path, data); err != nil {
		return err
	}
	b, _ := json.Marshal(r)
	return writeFile(rec, b)
}

func writeFile(path string, data []byte) error {
	tmp := path + ".part"
	err := os.WriteFile(tmp, data, 0o644)
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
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
// architecture: "lex-ok", then the bridge's streams. When the server is
// not there, it says "lex-install <uname -m>", reads "<id> <length>" and
// the server's archive, as Pack makes it, and installs it: it unpacks
// it, checks that it runs, moves it into place, deletes the servers of
// other builds that no process runs from (/proc has their paths without
// links, as the home may have), then runs its bridge, all in the one ssh,
// which logs in once. A machine other than Linux says
// "lex-unsupported <uname -sm>".
func probeScript(srv map[string]*bundle) string {
	id := func(arch string) string {
		if b := srv[arch]; b != nil {
			return b.id
		}
		return "none"
	}
	// Each answer starts a line, after what the login may have printed
	// without ending its own, as the window's title.
	bridge := `echo; echo lex-ok; LEX_DIR=` + stateDir + ` exec "$d/lex-server" bridge`
	return strings.Join([]string{
		`b=` + serverBase,
		`case "$(uname -sm)" in "Linux x86_64") d="$b/` + id("amd64") + `";; "Linux aarch64"|"Linux arm64"|"Linux armv8l") d="$b/` + id("arm64") + `";; *) echo; echo "lex-unsupported $(uname -sm)"; exit 0;; esac`,
		`if [ -x "$d/lex-server" ] && [ -s "$d/lex-server" ] && [ -s "$d/libghostty-vt.so" ]; then ` + bridge + `; fi`,
		`echo; echo "lex-install $(uname -m)"`,
		`read -r id n || exit 1`,
		`[ -n "$id" ] && [ -z "$(printf %s "$id" | tr -d 0-9a-f)" ] && [ -z "$(printf %s "$n" | tr -d 0-9)" ] || exit 1`,
		`d="$b/$id"`,
		`mkdir -p "$b" && t=$(mktemp -d "$b/.new.XXXXXX") || exit 1`,
		`head -c "$n" | gzip -dc | tar -xf - -C "$t" || { rm -rf "$t"; exit 1; }`,
		`"$t/lex-server" check >/dev/null || { rm -rf "$t"; exit ` + fmt.Sprint(exitNoRun) + `; }`,
		`{ mkdir -p "$d" && mv -f "$t/libghostty-vt.so" "$d/" && mv -f "$t/lex-server" "$d/"; } || { rm -rf "$t"; exit 1; }`,
		`rm -rf "$t"`,
		// One ls has the programs of all processes: a readlink for each made
		// a busy machine with many wait for seconds. A build in use is told
		// by its ID, as some ls change other letters of a path, and where the
		// list lacks this shell's own ls failed, and every build stays.
		`r=$(cd "$b" && pwd -P) && { p=$(ls -ln /proc/[0-9]*/exe 2>/dev/null); for o in "$r"/*; do [ "$o" = "$r/$id" ] && continue; case "$p" in *"/${o##*/}/"*) ;; *"/proc/$$/exe -> "*) rm -rf "$o";; esac; done; }`,
		bridge,
	}, "; ")
}

// exitNoRun is the probe's exit code when the server it put on the
// machine does not run there, as with a C library older than the
// terminal library's.
const exitNoRun = 3
