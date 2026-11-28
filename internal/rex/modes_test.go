package rex

import "testing"

func TestModes(t *testing.T) {
	for _, tc := range []struct {
		name       string
		feeds      []string
		alt, paste bool
	}{
		{"nothing", []string{"hello\r\n"}, false, false},
		{"alternate", []string{"\x1b[?1049h"}, true, false},
		{"and back", []string{"\x1b[?1049h", "x\x1b[?1049l"}, false, false},
		{"47 and 1047", []string{"\x1b[?47h", "\x1b[?1047l\x1b[?47h"}, true, false},
		{"paste", []string{"\x1b[?2004h$ "}, false, true},
		{"several in one", []string{"\x1b[?1049;2004h"}, true, true},
		{"split", []string{"ab\x1b", "[?10", "49h"}, true, false},
		{"split after the bracket", []string{"\x1b[", "?2004h"}, false, true},
		{"reset", []string{"\x1b[?1049h\x1b[?2004h", "\x1bc"}, false, false},
		{"other modes", []string{"\x1b[?25l\x1b[?1h\x1b[2J"}, false, false},
		{"not private", []string{"\x1b[1049h"}, false, false},
	} {
		var m modes
		for _, f := range tc.feeds {
			m.feed([]byte(f))
		}
		if m.alt != tc.alt || m.paste != tc.paste {
			t.Errorf("%s: alt %v paste %v, want %v %v", tc.name, m.alt, m.paste, tc.alt, tc.paste)
		}
	}
}
