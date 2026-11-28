package main

import (
	"reflect"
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
