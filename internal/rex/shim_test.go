package rex

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestWithShimPath(t *testing.T) {
	sep := string(os.PathListSeparator)
	got := withShimPath([]string{"HOME=/h", "PATH=/usr/bin" + sep + "/bin"}, "/lex/bin")
	if want := []string{"HOME=/h", "PATH=/lex/bin" + sep + "/usr/bin" + sep + "/bin"}; !reflect.DeepEqual(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if got := withShimPath([]string{"HOME=/h"}, "/lex/bin"); got[len(got)-1] != "PATH=/lex/bin" {
		t.Errorf("no PATH: %q", got)
	}
	if got := withShimPath([]string{"PATH="}, "/lex/bin"); got[0] != "PATH=/lex/bin" {
		t.Errorf("empty PATH: %q", got)
	}
	if runtime.GOOS == "windows" {
		if got := withShimPath([]string{`Path=C:\Windows`}, `C:\lex\bin`); got[0] != `Path=C:\lex\bin;C:\Windows` {
			t.Errorf("Windows' Path: %q", got)
		}
	}
}

// TestShim runs the "lex" command a session finds on its PATH, with a
// stand-in for Lex in a directory whose name needs quoting.
func TestShim(t *testing.T) {
	if runtime.GOOS == "windows" {
		name, body, _ := shimScript(`C:\Program Files\Lex\Lex.exe`)
		if name != "lex.cmd" || !strings.Contains(body, "setlocal\r\nset LEX_CLI=1\r\n") ||
			!strings.Contains(body, `start "" /b /wait "C:\Program Files\Lex\Lex.exe" %*`) {
			t.Errorf("%s:\n%s", name, body)
		}
		return
	}
	base := t.TempDir()
	odd := filepath.Join(base, "it's a dir")
	if err := os.MkdirAll(odd, 0o755); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(odd, "Lex")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nprintf '<%s>' \"$LEX_CLI\"\nfor a in \"$@\"; do printf '[%s]' \"$a\"; done\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "bin")
	if err := writeShim(dir, fake); err != nil {
		t.Fatal(err)
	}
	if err := writeShim(dir, fake); err != nil { // again, as a server starting again does
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(dir, "lex"), "list", "two words", "it's")
	out, err := cmd.Output()
	if string(out) != "<1>[list][two words][it's]" {
		t.Errorf("output %q", out)
	}
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 3 {
		t.Errorf("exit %v, want 3", err)
	}
	if err := writeShim(dir, ""); err == nil {
		t.Error("a shim of no executable")
	}
}
