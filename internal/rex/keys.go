package rex

import (
	"fmt"
	"strings"
)

// keyNames are the keys "send-key" knows by name, as a terminal sends
// them.
var keyNames = map[string]string{
	"enter": "\r", "return": "\r",
	"tab": "\t", "backtab": "\x1b[Z",
	"escape": "\x1b", "esc": "\x1b",
	"backspace": "\x7f", "space": " ",
	"up": "\x1b[A", "down": "\x1b[B", "right": "\x1b[C", "left": "\x1b[D",
	"home": "\x1b[H", "end": "\x1b[F",
	"pageup": "\x1b[5~", "pagedown": "\x1b[6~",
	"insert": "\x1b[2~", "delete": "\x1b[3~",
	"f1": "\x1bOP", "f2": "\x1bOQ", "f3": "\x1bOR", "f4": "\x1bOS",
	"f5": "\x1b[15~", "f6": "\x1b[17~", "f7": "\x1b[18~", "f8": "\x1b[19~",
	"f9": "\x1b[20~", "f10": "\x1b[21~", "f11": "\x1b[23~", "f12": "\x1b[24~",
}

// applicationKeys returns keys with the cursor keys as terminals send them
// to a program that asked for application cursor keys (DEC mode 1), as
// curses programs do: ESC O A for ESC [ A.
var applicationKeys = func() func([]byte) []byte {
	var pairs []string
	for _, k := range "ABCDHF" {
		pairs = append(pairs, "\x1b["+string(k), "\x1bO"+string(k))
	}
	r := strings.NewReplacer(pairs...)
	return func(keys []byte) []byte { return []byte(r.Replace(string(keys))) }
}()

// KeyBytes returns what a terminal sends for a key named as "send-key"
// takes it: Enter, Tab, Escape, Up, F5… in any case, Ctrl+C (or C-c),
// Alt+X (or M-x), or a single character.
func KeyBytes(name string) ([]byte, error) {
	lower := strings.ToLower(name)
	if s, ok := keyNames[lower]; ok {
		return []byte(s), nil
	}
	for _, p := range []string{"ctrl+", "ctrl-", "c-"} {
		if rest, ok := strings.CutPrefix(lower, p); ok {
			if b, ok := ctrlKey(rest); ok {
				return []byte{b}, nil
			}
			return nil, fmt.Errorf("no key %q", name)
		}
	}
	for _, p := range []string{"alt+", "alt-", "m-"} {
		if len(lower) > len(p) && strings.HasPrefix(lower, p) {
			b, err := KeyBytes(name[len(p):])
			if err != nil {
				return nil, err
			}
			return append([]byte{0x1b}, b...), nil
		}
	}
	if r := []rune(name); len(r) == 1 {
		return []byte(name), nil
	}
	return nil, fmt.Errorf("no key %q", name)
}

// ctrlKey returns the control character of Ctrl and a key.
func ctrlKey(k string) (byte, bool) {
	switch {
	case k == "space" || k == "@" || k == "2":
		return 0, true
	case len(k) != 1:
		return 0, false
	case k[0] >= 'a' && k[0] <= 'z':
		return k[0] - 'a' + 1, true
	}
	switch k {
	case "[":
		return 0x1b, true
	case "\\":
		return 0x1c, true
	case "]":
		return 0x1d, true
	case "^":
		return 0x1e, true
	case "_", "/":
		return 0x1f, true
	case "?":
		return 0x7f, true
	}
	return 0, false
}
