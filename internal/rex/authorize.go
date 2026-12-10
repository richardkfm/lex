package rex

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// authorize adds the public key line key to the user's
// ~/.ssh/authorized_keys, so that ssh lets in whoever holds its private
// key: the app sets up a key of its own this way, over a link that a
// password opened, so that it needs no password from then on. A key that
// is there already is not added again.
func authorize(key string) error {
	f := strings.Fields(key)
	if len(f) < 2 || !strings.HasPrefix(f[0], "ssh-") && !strings.HasPrefix(f[0], "ecdsa-") ||
		strings.ContainsAny(key, "\r\n") {
		return errors.New("not a public key")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, "authorized_keys")
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	sc := bufio.NewScanner(bytes.NewReader(old))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		for _, w := range strings.Fields(sc.Text()) {
			if w == f[1] {
				return nil
			}
		}
	}
	line := strings.Join(f, " ") + "\n"
	if len(old) > 0 && old[len(old)-1] != '\n' {
		line = "\n" + line
	}
	w, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if _, err := w.WriteString(line); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}
