package rex

import "testing"

func TestKeyBytes(t *testing.T) {
	for name, want := range map[string]string{
		"Enter": "\r", "esc": "\x1b", "Up": "\x1b[A", "F5": "\x1b[15~",
		"C-c": "\x03", "Ctrl+D": "\x04", "ctrl-[": "\x1b", "C-space": "\x00",
		"M-x": "\x1bx", "Alt+Enter": "\x1b\r", "y": "y", "ä": "ä",
	} {
		got, err := KeyBytes(name)
		if err != nil || string(got) != want {
			t.Errorf("%s: %q %v, want %q", name, got, err, want)
		}
	}
	for _, name := range []string{"", "Enterr", "C-", "C-ab", "M-nokey"} {
		if got, err := KeyBytes(name); err == nil {
			t.Errorf("%s: %q, want an error", name, got)
		}
	}
}
