package cli

import (
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestCLIArgs(t *testing.T) {
	bools, values := []string{"enter", "all"}, []string{"lines"}
	for _, tc := range []struct {
		args  []string
		flags map[string]string
		rest  []string
		err   bool
	}{
		{[]string{"ab12", "--enter", "hi", "there"}, map[string]string{"enter": "true"}, []string{"ab12", "hi", "there"}, false},
		{[]string{"ab12", "--lines", "5"}, map[string]string{"lines": "5"}, []string{"ab12"}, false},
		{[]string{"ab12", "-lines=7", "-all"}, map[string]string{"lines": "7", "all": "true"}, []string{"ab12"}, false},
		{[]string{"ab12", "--lines", "1", "-n", "2"}, map[string]string{"lines": "2"}, []string{"ab12"}, false},
		{[]string{"ab12", "--", "--enter", "-x"}, map[string]string{}, []string{"ab12", "--enter", "-x"}, false},
		{[]string{"ab12", "-", "x"}, map[string]string{}, []string{"ab12", "-", "x"}, false},
		{[]string{"ab12", "--lines"}, nil, nil, true},
		{[]string{"ab12", "--nope"}, nil, nil, true},
		{[]string{"ab12", "--enter=1"}, nil, nil, true},
	} {
		flags, rest, err := cliArgs(tc.args, bools, values)
		if tc.err {
			if err == nil {
				t.Errorf("%q: no error", tc.args)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(flags, tc.flags) || !reflect.DeepEqual(rest, tc.rest) {
			t.Errorf("%q: %v %q %v", tc.args, flags, rest, err)
		}
	}
}

// TestHandles: Lex runs as the command line for a command or for help,
// and for anything at all from the panes' "lex" command (LEX_CLI), which
// then never opens a window.
func TestHandles(t *testing.T) {
	t.Setenv("LEX_CLI", "")
	for args, want := range map[string]bool{"": false, "list": true, "send-key": true, "help": true,
		"--help": true, "-h": true, "--version": false, "nope": false, "-NSWindowResizeTime": false} {
		if got := Handles(strings.Fields(args)); got != want {
			t.Errorf("%q: %v, want %v", args, got, want)
		}
	}
	t.Setenv("LEX_CLI", "1")
	for _, args := range []string{"", "--version", "nope"} {
		if !Handles(strings.Fields(args)) {
			t.Errorf("%q with LEX_CLI: not handled", args)
		}
	}
}

func TestUsage(t *testing.T) {
	for _, tc := range []struct {
		args      string
		code      int
		out, errs bool
	}{
		{"", 0, true, false},
		{"help", 0, true, false},
		{"--help", 0, true, false},
		{"--version", 2, false, true},
		{"sned right hi", 2, false, true},
	} {
		var out, errOut strings.Builder
		code := usage(strings.Fields(tc.args), &out, &errOut)
		if code != tc.code || strings.Contains(out.String(), "lex send <pane>") != tc.out ||
			strings.Contains(errOut.String(), "lex send <pane>") != tc.errs {
			t.Errorf("%q: exit %d, stdout %q, stderr %q", tc.args, code, out.String(), errOut.String())
		}
	}
	var errOut strings.Builder
	usage([]string{"sned"}, io.Discard, &errOut)
	if !strings.HasPrefix(errOut.String(), `Lex: no command "sned"`) {
		t.Errorf("stderr %q", errOut.String())
	}
}

func TestTrimNewline(t *testing.T) {
	for in, want := range map[string]string{"": "", "hi": "hi", "hi\n": "hi", "hi\r\n": "hi",
		"a\nb\n\n": "a\nb\n", "\n": ""} {
		if got := string(trimNewline([]byte(in))); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
