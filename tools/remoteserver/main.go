// Remoteserver builds the session server Lex puts on other machines
// (docs/remote.md) into resources/remote, which every package of Lex
// ships, whatever its platform:
//
//	go run ./tools/remoteserver
//
// puts the server for Linux x86-64 in resources/remote/linux-amd64: the
// slim lex-server and its libghostty-vt.so, from the natives cache, which
// tools/natives.sh fills. A release ships the arm64 one as a download:
//
//	go run ./tools/remoteserver -fetch arm64 -url https://github.com/o/r/releases/download/v1.2.3 -out dist
//
// also packs it into dist/lex-server-<version>-linux-arm64.tar.gz, to
// upload there, and writes resources/remote/linux-arm64.json, which names
// it and its SHA-256, for Lex to download and check as a machine first
// needs it.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"lex/internal/remote"
)

const out = "resources/remote"

func main() {
	log.SetFlags(0)
	log.SetPrefix("remoteserver: ")
	bundle := flag.String("bundle", "amd64", "architectures whose server the packages ship, comma-separated")
	fetch := flag.String("fetch", "", "architectures whose server Lex downloads, comma-separated")
	url := flag.String("url", "", "with -fetch: where the archives are uploaded, as https://github.com/<owner>/<repo>/releases/download/<tag>")
	dist := flag.String("out", "dist", "with -fetch: the directory to put the archives in")
	version := flag.String("version", "", "the version of Lex the servers are of, also in the archives' names (default: mygo.json's)")
	flag.Parse()
	if *fetch != "" && *url == "" {
		log.Fatal("-fetch needs -url")
	}
	if *version == "" {
		*version = appVersion()
	}
	if err := os.RemoveAll(out); err != nil {
		log.Fatal(err)
	}
	for _, arch := range list(*bundle) {
		dir := filepath.Join(out, "linux-"+arch)
		build(arch, dir, *version)
		fmt.Printf("%s: the server for Linux %s\n", dir, arch)
	}
	for _, arch := range list(*fetch) {
		tmp, err := os.MkdirTemp("", "lex-server-"+arch)
		if err != nil {
			log.Fatal(err)
		}
		defer os.RemoveAll(tmp)
		build(arch, tmp, *version)
		tgz, id, err := remote.Pack(tmp)
		if err != nil {
			log.Fatal(err)
		}
		name := fmt.Sprintf("lex-server-%s-linux-%s.tar.gz", *version, arch)
		if err := os.MkdirAll(*dist, 0o755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(*dist, name), tgz, 0o644); err != nil {
			log.Fatal(err)
		}
		m := remote.Manifest{ID: id, URL: strings.TrimSuffix(*url, "/") + "/" + name, SHA256: sha256Hex(tgz), Size: int64(len(tgz))}
		b, _ := json.MarshalIndent(m, "", "  ")
		manifest := filepath.Join(out, "linux-"+arch+".json")
		if err := os.WriteFile(manifest, append(b, '\n'), 0o644); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("%s: %s, %d bytes, for %s\n", filepath.Join(*dist, name), m.URL, len(tgz), manifest)
	}
}

func list(s string) []string {
	var l []string
	for a := range strings.SplitSeq(s, ",") {
		if a = strings.TrimSpace(a); a != "" {
			if a != "amd64" && a != "arm64" {
				log.Fatalf("no server for Linux %s: amd64 or arm64", a)
			}
			l = append(l, a)
		}
	}
	return l
}

// build puts lex-server for Linux arch, of this version of Lex, and its
// library in dir.
func build(arch, dir, version string) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w -X lex/internal/rex.AppVersion="+version, "-o", filepath.Join(dir, "lex-server"), "./cmd/lex-server")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+arch)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		log.Fatalf("building lex-server for Linux %s: %v", arch, err)
	}
	lib, err := os.ReadFile(library("linux-" + arch))
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "libghostty-vt.so"), lib, 0o644); err != nil {
		log.Fatal(err)
	}
}

// library returns the path of libghostty-vt for target in the natives
// cache, downloading it with tools/natives.sh when it is not there.
func library(target string) string {
	mod, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/egoist/mygo").Output()
	if err != nil {
		log.Fatalf("finding mygo: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(mod)), "plugins", "terminal", "mygo-plugin.json"))
	if err != nil {
		log.Fatal(err)
	}
	var manifest struct {
		Libraries []struct {
			Files map[string]struct{ Name, SHA256 string }
		}
	}
	if err := json.Unmarshal(b, &manifest); err != nil {
		log.Fatalf("mygo's terminal plugin: %v", err)
	}
	for _, l := range manifest.Libraries {
		f, ok := l.Files[target]
		if !ok {
			continue
		}
		cache := os.Getenv("XDG_CACHE_HOME")
		if cache == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				log.Fatal(err)
			}
			cache = filepath.Join(home, ".cache")
		}
		path := filepath.Join(cache, "mygo", "natives", f.SHA256, f.Name)
		if data, err := os.ReadFile(path); err == nil && sha256Hex(data) == f.SHA256 {
			return path
		}
		cmd := exec.Command("sh", "tools/natives.sh", target)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			log.Fatalf("downloading libghostty-vt for %s: %v", target, err)
		}
		return path
	}
	log.Fatalf("mygo's terminal plugin has no library for %s", target)
	return ""
}

func appVersion() string {
	b, err := os.ReadFile("mygo.json")
	if err != nil {
		log.Fatal(err)
	}
	var c struct{ Version string }
	if err := json.Unmarshal(b, &c); err != nil || c.Version == "" {
		log.Fatalf("no version in mygo.json: %v", err)
	}
	return c.Version
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
