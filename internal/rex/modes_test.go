package rex

import "testing"

func TestModes(t *testing.T) {
	for _, tc := range []struct {
		name       string
		feeds      []string
		alt, paste bool
		cursor     bool
	}{
		{"nothing", []string{"hello\r\n"}, false, false, false},
		{"alternate", []string{"\x1b[?1049h"}, true, false, false},
		{"and back", []string{"\x1b[?1049h", "x\x1b[?1049l"}, false, false, false},
		{"47 and 1047", []string{"\x1b[?47h", "\x1b[?1047l\x1b[?47h"}, true, false, false},
		{"paste", []string{"\x1b[?2004h$ "}, false, true, false},
		{"several in one", []string{"\x1b[?1049;2004h"}, true, true, false},
		{"split", []string{"ab\x1b", "[?10", "49h"}, true, false, false},
		{"split after the bracket", []string{"\x1b[", "?2004h"}, false, true, false},
		{"split after two escapes", []string{"\x1b\x1b", "[?1049h"}, true, false, false},
		{"cursor keys", []string{"\x1b[?1h"}, false, false, true},
		{"and back", []string{"\x1b[?1h", "\x1b[?1l"}, false, false, false},
		{"reset", []string{"\x1b[?1049h\x1b[?2004h", "\x1bc"}, false, false, false},
		{"other modes", []string{"\x1b[?25l\x1b[?12h\x1b[2J"}, false, false, false},
		{"not private", []string{"\x1b[1049h"}, false, false, false},
	} {
		var m modes
		for _, f := range tc.feeds {
			m.feed([]byte(f))
		}
		if m.alt != tc.alt || m.paste != tc.paste || m.appCursor != tc.cursor {
			t.Errorf("%s: alt %v paste %v cursor %v, want %v %v %v", tc.name, m.alt, m.paste, m.appCursor, tc.alt, tc.paste, tc.cursor)
		}
	}
}
