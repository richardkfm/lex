//go:build !windows

package rex

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAuthorize(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	const key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJx lex@laptop"
	for _, bad := range []string{"", "hello", "ssh-ed25519", "ssh-ed25519 AAAA\nssh-rsa BBBB"} {
		if authorize(bad) == nil {
			t.Errorf("authorize(%q) took it", bad)
		}
	}
	path := filepath.Join(home, ".ssh", "authorized_keys")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("ssh-rsa BBBB old"), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := authorize(key); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(path)
	if want := "ssh-rsa BBBB old\n" + key + "\n"; string(b) != want {
		t.Errorf("authorized_keys is %q, want %q", b, want)
	}
	os.RemoveAll(filepath.Join(home, ".ssh"))
	if err := authorize(key); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("authorized_keys: %v, mode %v", err, fi.Mode())
	}
	if fi, _ := os.Stat(filepath.Dir(path)); fi.Mode().Perm() != 0o700 {
		t.Errorf(".ssh mode %v", fi.Mode())
	}
}
