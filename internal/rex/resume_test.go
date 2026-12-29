//go:build darwin || linux

package rex

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	conversation = "015d3962-0000-4000-8000-0123456789ab"
	testToken    = "0123456789abcdef0123456789abcdef"
)

// signed is a report as a program with the token prints it.
func signed(body, token string) string {
	return fmt.Sprintf("\x1b]7577;%s:mac=%x\x1b\\", body, sha256.Sum256([]byte(body+":"+token)))
}

func argv(args ...string) string {
	var out []string
	for _, a := range args {
		out = append(out, base64.StdEncoding.EncodeToString([]byte(a)))
	}
	return "argv=" + strings.Join(out, ",")
}

func TestResumeReports(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	head := fmt.Sprintf("pid=77:time=%d:", now.Unix())
	good := head + argv("/opt/bin/codex", "resume", conversation) + ":cwd=" + base64.StdEncoding.EncodeToString([]byte("/work"))
	for _, tc := range []struct{ name, out, want string }{
		{"codex", signed(good, testToken), "codex resume " + conversation + " --ask-for-approval on-request"},
		{"another token", signed(good, "another"), "none"},
		{"no mac", "\x1b]7577;" + good + "\x07", "none"},
		{"changed", strings.Replace(signed(good, testToken), "pid=77", "pid=78", 1), "none"},
		{"old", signed(strings.Replace(good, "time=1800000000", "time=1799999000", 1), testToken), "none"},
		{"cleared", signed(good, testToken) + signed(head+"clear=1", testToken), "nothing"},
		{"another program", signed(head+argv("rm", "resume", conversation), testToken), "nothing"},
		{"another command", signed(head+argv("codex", "exec", "rm -r ~"), testToken), "nothing"},
		{"no conversation", signed(head+argv("codex", "resume", "$(reboot)"), testToken), "nothing"},
		{"needs more", signed(good+":need=env", testToken), "nothing"},
		{"relative directory", signed(head+argv("codex", "resume", conversation)+":cwd=d29yaw==", testToken), "nothing"},
		// Its prompts come back, and what else it was given does not.
		{"claude", signed(head+argv("claude", "--resume", conversation, "--dangerously-skip-permissions", "--permission-mode", "acceptEdits", "--model", "opus[1m]", "--effort=high"), testToken),
			"claude --resume " + conversation + ` --permission-mode default --model "opus[1m]" --effort high`},
		{"claude's model", signed(head+argv("claude", "--resume", conversation, "--model", `x";reboot;"`), testToken), "claude --resume " + conversation + " --permission-mode default"},
		{"opencode", signed(head+argv("opencode", "--session", "ses_4f2a"), testToken), "opencode --session ses_4f2a"},
	} {
		st := statuses{token: testToken}
		st.feed([]byte("a"+tc.out[:9]), now)
		st.feed([]byte(tc.out[9:]+"b"), now)
		got := "none"
		if st.resume != nil {
			got = "nothing"
			if st.resume.record != nil {
				got = st.resume.record.command()
			}
		}
		if got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestInteractive(t *testing.T) {
	for line, want := range map[string]bool{
		"codex": true, "node /usr/bin/codex": true, "codex resume --last": true, "codex -m gpt-5 --search": true,
		"codex exec x": false, "codex login": false, "codex --cd /tmp": false,
		"opencode": true, "opencode .": true, "opencode -c": true, "opencode -m a/b": true,
		"opencode serve": false, "opencode run x": false, "opencode /tmp": false,
	} {
		args := strings.Fields(line)
		if got := interactive(name(line), args); got != want {
			t.Errorf("%s: %v", line, got)
		}
	}
	if !interactive("codex", []string{"codex", "fix the tests"}) {
		t.Error("codex with a prompt")
	}
}

func name(line string) string {
	if strings.Contains(line, "opencode") {
		return "opencode"
	}
	return "codex"
}

// serveAgain runs a server on LEX_DIR, and returns a client of it and what
// ends the server.
func serveAgain(t *testing.T) (*Client, func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { Serve(); close(done) }()
	var c *Client
	for i := 0; ; i++ {
		var err error
		if c, err = Connect(); err == nil {
			break
		} else if i == 200 {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return c, func() {
		c.Shutdown()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("the server runs on")
		}
		c.Close()
	}
}

// TestResume runs agents, as scripts of their names, ends the server under
// them, and goes on with them in the sessions made in place of theirs.
func TestResume(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "rex")
	if err != nil {
		t.Fatal(err)
	}
	dir, _ = filepath.EvalSymlinks(dir) // macOS's /tmp
	defer os.RemoveAll(dir)
	config, bin, work, runs := filepath.Join(dir, "claude"), filepath.Join(dir, "bin"), filepath.Join(dir, "work"), filepath.Join(dir, "runs")
	for _, d := range []string{filepath.Join(config, "sessions"), filepath.Join(config, "projects", "work"), bin, work} {
		os.MkdirAll(d, 0o755)
	}
	t.Setenv("LEX_DIR", filepath.Join(dir, "lex"))
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	t.Setenv("HOME", dir) // whose .profile puts the scripts on the PATH
	os.WriteFile(filepath.Join(dir, ".profile"), []byte("PATH="+bin+":$PATH\nPS1='$ '\n"), 0o644)
	t.Setenv("SHELL", "/bin/bash") // which edits its line
	t.Setenv("ENV", "")
	os.WriteFile(filepath.Join(config, "projects", "work", conversation+".jsonl"), nil, 0o600)
	wait := "echo \"$(basename $0) $*\" >>" + runs + "\ntrap 'exit 0' INT\nwhile :; do sleep 0.1; done\n"
	os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"+
		`echo "{\"pid\":$$,\"kind\":\"interactive\",\"cwd\":\"$PWD\",\"sessionId\":\"`+conversation+`\"}" >`+config+`/sessions/$$.json`+"\n"+wait), 0o755)
	os.WriteFile(filepath.Join(bin, "opencode"), []byte("#!/bin/sh\n"+wait), 0o755)

	session := func(c *Client, id string) SessionInfo {
		all, err := c.List()
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range all {
			if in.ID == id {
				return in
			}
		}
		t.Fatalf("no session %s", id)
		return SessionInfo{}
	}
	until := func(what string, cond func() bool) {
		t.Helper()
		for end := time.Now().Add(8 * time.Second); !cond(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				b, _ := os.ReadFile(resumePath())
				t.Fatalf("no %s; %s", what, b)
			}
		}
	}
	ran := func(line string) func() bool {
		return func() bool { b, _ := os.ReadFile(runs); return strings.Contains(string(b), line+"\n") }
	}

	c, end := serveAgain(t)
	var ids []string
	for _, cmd := range []string{"claude --model opus --dangerously-skip-permissions", "opencode", "opencode", "", "claude"} {
		in, err := c.Create(CreateOptions{Dir: work})
		if err != nil {
			t.Fatal(err)
		}
		if cmd != "" {
			c.SendKeys(in.ID, []byte(cmd+"\r"))
			until(cmd, func() bool { return session(c, in.ID).Agent != "" })
		}
		ids = append(ids, in.ID)
	}
	// The user ends the last one; the server, a while after, forgets it.
	c.SendKeys(ids[4], []byte{3})
	until("prompt", func() bool { return session(c, ids[4]).Idle })
	if b, _ := os.ReadFile(resumePath()); !strings.Contains(string(b), `"gone"`) {
		t.Errorf("the end of an agent is not noted: %s", b)
	}
	end()

	c, end = serveAgain(t)
	offers := make([]SessionInfo, len(ids))
	for i, id := range ids[:4] {
		in, err := c.Create(CreateOptions{Dir: "/", Resumes: id})
		if err != nil {
			t.Fatal(err)
		}
		offers[i] = in
	}
	want := "claude --resume " + conversation + ` --permission-mode default --model "opus"`
	if r := offers[0].Resume; r == nil || r.Agent != "Claude Code" || r.Command != want || offers[0].Dir != work {
		t.Fatalf("Claude Code: %+v in %s", r, offers[0].Dir)
	}
	if r := offers[1].Resume; r == nil || r.Command != "opencode --continue" {
		t.Fatalf("OpenCode: %+v", r)
	}
	if offers[2].Resume != nil || offers[3].Resume != nil {
		t.Errorf("a second pane with the last conversation, and a shell: %+v %+v", offers[2].Resume, offers[3].Resume)
	}
	if in, _ := c.Create(CreateOptions{Resumes: ids[0]}); in.Resume != nil {
		t.Error("offered twice")
	}
	if err := c.Dismiss(offers[1].ID); err != nil || session(c, offers[1].ID).Resume != nil {
		t.Errorf("dismissed: %v", err)
	}
	// Another restart, before the user answers, loses no offer.
	end()
	c, end = serveAgain(t)
	in, err := c.Create(CreateOptions{Resumes: offers[0].ID})
	if err != nil || in.Resume == nil {
		t.Fatalf("after another restart: %+v %v", in.Resume, err)
	}
	until("the prompt", func() bool { cp, _ := c.Capture(in.ID, 0, false); return strings.Contains(cp.Text, "$") })
	// Of what is typed there nothing runs, also after the cursor.
	c.SendKeys(in.ID, []byte("half a line; echo leftover >>"+runs+"\x01"))
	if err := c.Resume(in.ID); err != nil {
		t.Fatal(err)
	}
	until("resumed", ran("claude --resume "+conversation+" --permission-mode default --model opus"))
	until("agent noted", func() bool { in := session(c, in.ID); return in.Agent == "claude" && in.Resume == nil })
	if err := c.Resume(in.ID); err == nil {
		t.Error("typed into a running agent")
	}
	end()

	// By itself.
	c, end = serveAgain(t)
	defer end()
	os.Remove(runs)
	if _, err := c.Create(CreateOptions{Resumes: in.ID, ResumeNow: true}); err != nil {
		t.Fatal(err)
	}
	until("resumed by itself", ran("claude --resume "+conversation+" --permission-mode default --model opus"))
	if st, err := os.Stat(resumePath()); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("%s: %v %v", resumePath(), st, err)
	}
	// Not without its conversation.
	os.RemoveAll(filepath.Join(config, "projects"))
	r := &resumeRecord{Agent: "claude", Session: conversation, Dir: work}
	if r.lasts() {
		t.Error("a conversation that was not saved")
	}
}

// TestCodexRollout finds Codex's last conversation in a directory, and
// brings back the permission prompts of one that did without.
func TestCodexRollout(t *testing.T) {
	home, work := t.TempDir(), t.TempDir()
	t.Setenv("CODEX_HOME", home)
	id := func(n int) string { return fmt.Sprintf("01a2af62-4edc-71c1-b444-%012d", n) }
	turn := func(sandbox string) string {
		return `{"type":"turn_context","payload":{"approval_policy":"never","sandbox_policy":{"type":"` + sandbox + `"}}}` + "\n"
	}
	write := func(n int, dir, originator, turns string) {
		day := filepath.Join(home, "sessions", "2026", "12", "25")
		os.MkdirAll(day, 0o755)
		file := filepath.Join(day, "rollout-2026-12-25T10-00-00-"+id(n)+".jsonl")
		os.WriteFile(file, []byte(fmt.Sprintf(`{"payload":{"cwd":%q,"originator":%q,"thread_source":"user"}}`+"\n", dir, originator)+turns), 0o600)
		at := time.Now().Add(time.Duration(n-100) * time.Minute)
		os.Chtimes(file, at, at)
	}
	cmd := func(r resumeRecord) string {
		if !r.lasts() {
			return ""
		}
		return r.command()
	}
	last := resumeRecord{Agent: "codex", Dir: work}
	if got := cmd(last); got != "" {
		t.Errorf("with none: %s", got)
	}
	write(1, work, "codex-tui", turn("danger-full-access")+turn("workspace-write"))
	write(2, work, "codex-tui", turn("workspace-write")+turn("danger-full-access"))
	write(3, work, "codex_exec", turn("read-only"))
	write(4, "/elsewhere", "codex-tui", turn("read-only"))
	write(5, "/elsewhere", "codex-tui", "")
	const asks = " --ask-for-approval on-request"
	if got, want := cmd(last), "codex resume "+id(2)+asks+" --sandbox workspace-write"; got != want {
		t.Errorf("the last: %s, want %s", got, want)
	}
	for n, want := range map[int]string{1: asks, 4: asks, 5: asks + " --sandbox read-only"} {
		if got := cmd(resumeRecord{Agent: "codex", Session: id(n), Dir: work}); got != "codex resume "+id(n)+want {
			t.Errorf("%d: %s", n, got)
		}
	}
	if got := cmd(resumeRecord{Agent: "codex", Session: id(9), Dir: work}); got != "" {
		t.Errorf("one not saved: %s", got)
	}
}

// Resume types into a shell only, not into what took its place, and next to
// nothing typed there before.
func TestResumeAtShell(t *testing.T) {
	for in, want := range map[[2]string]bool{
		{"bash", "bash"}: true, {"dash", "sh"}: true, {"fish", "myshell"}: true, {"myshell", "myshell"}: true, {"", "zsh"}: true,
		{"python3", "bash"}: false, {"ssh", "zsh"}: false, {"tmux", "bash"}: false,
	} {
		if got := atShell(SessionInfo{Program: in[0], Shell: in[1]}); got != want {
			t.Errorf("%q in a session of %q: %v", in[0], in[1], got)
		}
	}
}
