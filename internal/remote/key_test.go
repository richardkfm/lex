package remote

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureKey(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	path := filepath.Join(t.TempDir(), "ssh", "id_ed25519")
	pub, err := EnsureKey(path, "lex@test")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(pub, "ssh-ed25519 ") || !strings.HasSuffix(pub, " lex@test") {
		t.Errorf("public key %q", pub)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	again, err := EnsureKey(path, "lex@other")
	if err != nil || again != pub {
		t.Errorf("second EnsureKey gave %q, %v; want the same key", again, err)
	}
}
