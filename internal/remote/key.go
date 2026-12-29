package remote

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// EnsureKey returns the public key line of Lex's own ssh key at path, and
// makes the key first, with ssh-keygen, when there is none: an ed25519 key
// without a passphrase, which only Lex uses, to log in to the hosts whose
// users chose to, after logging in with a password once. comment names
// the key in the hosts' authorized_keys.
func EnsureKey(path, comment string) (string, error) {
	pub := path + ".pub"
	if b, err := os.ReadFile(pub); err == nil {
		return strings.TrimSpace(string(b)), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	os.Remove(path) // a private key without its public one: make both anew
	cmd := exec.Command(keygenPath(), "-q", "-t", "ed25519", "-N", "", "-C", comment, "-f", path)
	cmd.SysProcAttr = hidden()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("ssh-keygen: %v: %s", err, strings.TrimSpace(string(out)))
	}
	b, err := os.ReadFile(pub)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// keygenPath is the ssh-keygen that comes with the ssh Lex runs.
func keygenPath() string {
	if p := sshPath(); filepath.IsAbs(p) {
		k := filepath.Join(filepath.Dir(p), "ssh-keygen"+filepath.Ext(p))
		if _, err := os.Stat(k); err == nil {
			return k
		}
	}
	return "ssh-keygen"
}
