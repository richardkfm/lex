package rex

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func osc(body string) string { return "\x1b]7501;" + body + "\x1b\\" }

// describe tells a status in a line.
func describe(st *ProgramStatus) string {
	if st == nil {
		return "none"
	}
	out := st.State
	for _, s := range []string{st.Kind, st.App, st.Title, st.Message} {
		if s != "" {
			out += " " + s
		}
	}
	if st.Progress != nil {
		out += fmt.Sprintf(" %d%%", *st.Progress)
	}
	return out
}

func TestStatusReports(t *testing.T) {
	long := strings.Repeat("a", 33)
	for _, tc := range []struct {
		name  string
		feeds []string
		want  string
	}{
		{"nothing", []string{"hello\r\n"}, "none"},
		// As Claude Code 2.1.357 prints them.
		{"idle", []string{"\x1b]7501;state=idle:app=claude-code\x07"}, "idle claude-code"},
		{"blocked", []string{"\x1b]7501;state=blocked:app=claude-code:kind=permission:msg=YXBwcm92ZSBCYXNoOiB0b3VjaCBwcm9iZS50eHQ=\x07"},
			"blocked permission claude-code approve Bash: touch probe.txt"},
		{"clear", []string{osc("state=done:app=a"), osc("state=clear")}, "none"},

		{"among output", []string{"a" + osc("state=working") + "b\x1b[1mc"}, "working"},
		{"split", []string{"x\x1b", "]75", "01;state=wor", "king\x1b", "\\y"}, "working"},
		{"other sequences", []string{"\x1b]0;7501;state=done\x07\x1b]75;state=done\x07"}, "none"},
		{"cut short", []string{"\x1b]7501;state=done\x1b[0m\x07"}, "none"},
		{"cut short by another", []string{"\x1b]7501;state=done" + osc("state=working")}, "working"},
		{"canceled", []string{"\x1b]7501;state=done\x18\x07"}, "none"},
		{"replaced whole", []string{osc("state=blocked:kind=auth:app=x"), osc("state=blocked")}, "blocked"},

		{"no state", []string{osc("state=working"), osc("app=x")}, "working"},
		{"unknown state", []string{osc("state=working"), osc("state=paused")}, "working"},
		{"unknown key", []string{osc("state=done:color=red")}, "done"},
		{"malformed pair", []string{osc("nonsense:=x:state=done")}, "done"},
		{"last of two", []string{osc("state=done:state=error")}, "error"},
		{"spaces", []string{osc(" state = done ")}, "done"},
		{"unknown kind", []string{osc("state=blocked:kind=lunch")}, "blocked"},
		{"kind of working", []string{osc("state=working:kind=auth")}, "working"},
		{"progress", []string{osc("state=working:progress=42")}, "working 42%"},
		{"bad progress", []string{osc("state=working:progress=101")}, "working"},
		{"progress of done", []string{osc("state=done:progress=42")}, "done"},
		{"no padding", []string{osc("state=done:msg=" + strings.TrimRight(b64("hey!"), "="))}, "done hey!"},
		{"not base64", []string{osc("state=done:msg=a")}, "none"},
		{"control character", []string{osc("state=done:msg=" + b64("a\x1b[2J"))}, "none"},
		{"not UTF-8", []string{osc("state=done:msg=" + b64("\xff"))}, "none"},
		{"text turned around", []string{osc("state=done:msg=" + b64("a\u202eb"))}, "done ab"},
		{"title too long", []string{osc("state=done:title=" + b64(strings.Repeat("a", 193)))}, "none"},
		{"report too long", []string{osc("state=done:x=" + strings.Repeat("a", maxReport))}, "none"},
		{"app too long", []string{osc("state=done:app=" + long)}, "none"},

		{"a part blocked", []string{osc("state=blocked:id=build/eu:kind=question"), osc("state=working:app=x")}, "blocked question x"},
		{"a part done", []string{osc("state=working"), osc("state=done:id=a")}, "working"},
		{"parts cleared", []string{osc("state=idle"), osc("state=blocked:id=a/b"), osc("state=error:id=a"), osc("state=clear:id=a")}, "idle"},
		{"not its sibling", []string{osc("state=blocked:id=ab"), osc("state=clear:id=a")}, "blocked"},
		{"bad ID", []string{osc("state=idle"), osc("state=blocked:id=a//b"), osc("state=blocked:id=" + long), osc("state=blocked:id=a b"), osc("state=blocked:id=")}, "idle"},
		{"ID too deep", []string{osc("state=done:id=a/a/a/a/a/a/a/a/a")}, "none"},

		{"prompt", []string{osc("state=working"), "\x1b]133;A\x07"}, "none"},
		{"prompt with options", []string{osc("state=blocked"), "\x1b]133;A;cl=m\x1b\\"}, "none"},
		{"done at the prompt", []string{osc("state=done"), "\x1b]133;A\x07"}, "done"},
		{"a command's output", []string{osc("state=working"), "\x1b]133;C\x07"}, "working"},
		{"alternate screen", []string{osc("state=working"), "\x1b[?1049h\x1b[?1049l"}, "working"},
		{"reset", []string{osc("state=done"), "\x1bc"}, "none"},
		{"soft reset", []string{osc("state=done"), "\x1b[!p"}, "done"},
	} {
		// Whole, and byte by byte.
		var st, bytewise statuses
		for _, f := range tc.feeds {
			st.feed([]byte(f), time.Now())
			for i := range len(f) {
				bytewise.feed([]byte(f[i:i+1]), time.Now())
			}
		}
		if got := describe(st.current()); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
		if got := describe(bytewise.current()); got != tc.want {
			t.Errorf("%s, byte by byte: %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestStatusAsked(t *testing.T) {
	var st statuses
	if n := st.feed([]byte("\x1b]7501;?\x07\x1b[c"+osc("?")+osc("state=idle")), time.Now()); n != 2 {
		t.Errorf("asked %d times, want 2", n)
	}
}

func TestStatusRecords(t *testing.T) {
	var st statuses
	start := time.Now()
	st.feed([]byte(osc("state=working")), start)
	st.feed([]byte(osc("state=working:progress=5")), start.Add(time.Second))
	if got := st.current(); !got.Since.Equal(start) {
		t.Errorf("at work since %v, want %v", got.Since, start)
	}
	// What a program said after the shell was seen at its prompt stays.
	st.drop(start)
	if got := describe(st.current()); got != "working 5%" {
		t.Errorf("after an earlier prompt: %s", got)
	}
	st.feed([]byte(osc("state=done:app=x:msg="+b64("ok"))), start)
	st.see(start)
	if got := describe(st.current()); got != "idle x" {
		t.Errorf("once seen: %s", got)
	}
	for i := range maxRecords + 10 {
		st.feed([]byte(osc(fmt.Sprintf("state=idle:id=n%d", i))), start)
	}
	if n := len(st.records); n != maxRecords {
		t.Errorf("%d records, want %d", n, maxRecords)
	}
	if st.records[fmt.Sprintf("n%d", maxRecords+9)] == nil || st.records["n0"] != nil {
		t.Error("the records updated last are not the ones kept")
	}
}

// TestStatusSession runs a program that asks for the protocol, reports,
// and ends without a word, as one that crashed.
func TestStatusSession(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	t.Run("sh", func(t *testing.T) { testStatusSession(t, false) })
	// As macOS's /bin/sh, which runs as bash.
	t.Run("sh that is bash", func(t *testing.T) { testStatusSession(t, true) })
}

func testStatusSession(t *testing.T, bash bool) {
	dir, err := os.MkdirTemp("/tmp", "rex")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	t.Setenv("LEX_DIR", dir)
	script := filepath.Join(dir, "agent")
	os.WriteFile(script, []byte(`#!/bin/sh
stty raw -echo
printf '\033]7501;?\007'
reply=$(dd bs=1 count=10 2>/dev/null | od -An -c | tr -d ' \n')
stty sane
case $reply in *7501*) printf '\033]7501;state=blocked:kind=permission\007' ;; esac
read line
printf '\033]7501;state='$line'\007'
read line
`), 0o755)
	go Serve()
	for range 100 {
		if _, err := os.Stat(SocketPath()); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	c, err := Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown()
	shell := "/bin/sh"
	if bash {
		path, err := exec.LookPath("bash")
		if err != nil {
			t.Skip("no bash")
		}
		shell = filepath.Join(dir, "sh")
		os.WriteFile(shell, []byte("#!/bin/sh\nexec "+path+" --norc\n"), 0o755)
	}
	in, err := c.Create(CreateOptions{Command: []string{shell}, Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	// No window is attached: the server answers by itself.
	wait := func(want string) {
		t.Helper()
		var got string
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			list, err := c.List()
			if err != nil || len(list) != 1 {
				t.Fatalf("list %+v %v", list, err)
			}
			if got = describe(list[0].Status); got == want {
				return
			}
		}
		cp, _ := c.Capture(in.ID, 0, true)
		t.Fatalf("status %s, want %s; screen %q", got, want, cp.Text)
	}
	c.Send(in.ID, []byte(script+"\n"), false)
	wait("blocked permission")
	// What is not meant as the answer is not typed, but for what stops.
	for _, o := range []SendOptions{{}, {Enter: true}, {Paste: true, Enter: true}, {Keys: true}} {
		if err := c.SendWith(in.ID, []byte("error"), o); !WaitsForUser(err) || !strings.Contains(err.Error(), "(permission)") {
			t.Errorf("%+v: %v", o, err)
		}
	}
	if err := c.SendEnter(in.ID, nil, false); !WaitsForUser(err) {
		t.Errorf("Enter alone: %v", err)
	}
	wait("blocked permission")
	if err := c.SendWith(in.ID, []byte("working\n"), SendOptions{Answer: true}); err != nil {
		t.Error(err)
	}
	wait("working")
	c.Send(in.ID, []byte("\n"), false)
	wait("none") // the shell is back
	c.Send(in.ID, []byte("printf '\\033]7501;state=done\\007'\n"), false)
	wait("done")
	if err := c.Seen(in.ID); err != nil {
		t.Fatal(err)
	}
	wait("none")
}
