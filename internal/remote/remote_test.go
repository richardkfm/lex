package remote

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestConfigLine(t *testing.T) {
	for _, tc := range []struct {
		line string
		key  string
		args []string
	}{
		{"Host a b", "host", []string{"a", "b"}},
		{"  host\tweb-1   db.example.com ", "host", []string{"web-1", "db.example.com"}},
		{"Host=a", "host", []string{"a"}},
		{"Host = a", "host", []string{"a"}},
		{`Include "conf d/*.conf" other`, "include", []string{"conf d/*.conf", "other"}},
		{"# Host commented", "", nil},
		{"", "", nil},
	} {
		key, args := configLine(tc.line)
		if key != tc.key || !reflect.DeepEqual(args, tc.args) {
			t.Errorf("%q: %q %q, want %q %q", tc.line, key, args, tc.key, tc.args)
		}
	}
}

func TestConfigHosts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	ssh := filepath.Join(home, ".ssh")
	os.MkdirAll(filepath.Join(ssh, "conf.d"), 0o700)
	os.WriteFile(filepath.Join(ssh, "config"), []byte(`
Host build
  HostName build.example.com
Host *.internal !secret
Include conf.d/*
Host dev staging build
Host self
  Include config
`), 0o600)
	os.WriteFile(filepath.Join(ssh, "conf.d", "a"), []byte("Host from-include pi?\n"), 0o600)
	want := []string{"build", "from-include", "dev", "staging", "self"}
	if got := ConfigHosts(); !reflect.DeepEqual(got, want) {
		t.Errorf("hosts %q, want %q", got, want)
	}
}

func TestCheckHost(t *testing.T) {
	for _, h := range []string{"web", "me@web", "web.example.com", "[::1]"} {
		if err := checkHost(h); err != nil {
			t.Errorf("%q: %v", h, err)
		}
	}
	for _, h := range []string{"", "-oProxyCommand=x", "a b", "a'b", "a\nb"} {
		if checkHost(h) == nil {
			t.Errorf("%q taken for a host", h)
		}
	}
}

func TestAuthFailure(t *testing.T) {
	for _, msg := range []string{
		"me@web: Permission denied (publickey).",
		"Host key verification failed.",
		"@    WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!     @",
	} {
		if !authFailure(msg) {
			t.Errorf("%q: not an authentication failure", msg)
		}
	}
	for _, msg := range []string{
		"ssh: connect to host web port 22: Connection refused",
		"ssh: Could not resolve hostname web: Name or service not known",
		"Connection timed out during banner exchange",
	} {
		if authFailure(msg) {
			t.Errorf("%q: an authentication failure", msg)
		}
	}
}

func TestTail(t *testing.T) {
	var tl tail
	tl.Write([]byte("one\n\ntwo\nthree\n"))
	tl.Write([]byte("four"))
	if got := tl.String(); got != "two three four" {
		t.Errorf("tail %q", got)
	}
	tl.Write([]byte(strings.Repeat("x", 5000)))
	if n := len(tl.String()); n > 4<<10 {
		t.Errorf("tail of %d bytes", n)
	}
}

// The scripts go inside single quotes, through any login shell.
func TestScriptsQuote(t *testing.T) {
	srv := map[string]*bundle{"amd64": {id: "0123456789abcdef"}}
	for _, s := range []string{probeScript(srv), installScript("0123456789abcdef")} {
		if strings.ContainsAny(s, "'!\n") {
			t.Errorf("a script with a quote, ! or a line break: %s", s)
		}
	}
}
