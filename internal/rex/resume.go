//go:build darwin || linux || windows

package rex

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Agents go on after a reboot: the server notes on disk which agent runs in
// each session, and with which conversation. A session made in place of one
// that is gone (CreateOptions.Resumes) offers to go on with it.
//
// Agents tell of themselves by the Program Resume Protocol (OSC 7577), as
// Codex does: https://www.superlogical.com/rex/docs/build/program-resume
// Lex runs none of the commands reported: it takes the conversation's ID
// from them and makes the command itself. Claude Code tells no terminal, but
// keeps a file for each of its processes that names the conversation. Of
// OpenCode, and of Codex where it tells nothing, as over ssh, Lex knows only
// the directory, and offers the last conversation there.
//
// An agent the user started without its permission prompts comes back with
// them. Claude Code and Codex would else go on as they were, whatever the
// command leaves out.

// resumeRecord is an agent of a session.
type resumeRecord struct {
	Agent string `json:"agent"` // as agentCommands takes it
	// Session is the conversation's ID, or "" for the last in Dir.
	Session string `json:"session,omitempty"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	// Sandbox is what Codex is to run commands in, for a conversation that
	// did without.
	Sandbox string `json:"sandbox,omitempty"`
	Dir     string `json:"dir"`
	// At is when the record was known to be right, and Gone when the agent
	// ended: at a shutdown it may do so just before the server.
	At   time.Time `json:"at"`
	Gone time.Time `json:"gone,omitzero"`
	// Offered tells that the agent does not run: the session offers it.
	Offered bool `json:"offered,omitempty"`
}

const (
	resumeGrace = 10 * time.Second       // from an agent's end to forgetting it
	resumeFresh = 24 * time.Hour         // how old At may get while it runs
	resumeKeep  = 30 * 24 * time.Hour    // how long a record waits for its pane
	autoResume  = 15 * time.Second       // how long a shell may take to start
	shellQuiet  = 600 * time.Millisecond // without output: it is at its prompt
)

// agentCommands returns the name of an agent, and its arguments that
// continue a given conversation, before its ID, and the last one. The name
// is "" for any other program.
func agentCommands(agent string) (name, id, last string) {
	switch agent {
	case "claude":
		return "Claude Code", "--resume", ""
	case "codex":
		return "Codex", "resume", "" // findRollout has the last one's ID
	case "opencode":
		return "OpenCode", "--session", "--continue"
	}
	return
}

// command is what the shell is given to continue r's conversation, or ""
// when r is not one Lex would have written. It has no character that a
// shell takes for more than text.
func (r *resumeRecord) command() string {
	_, id, last := agentCommands(r.Agent)
	how := last
	if r.Session != "" && validConversation(r.Agent, r.Session) {
		how = id + " " + r.Session
	} else if r.Session != "" || last == "" {
		return ""
	}
	cmd := r.Agent + " " + how
	switch r.Agent {
	case "codex":
		cmd += " --ask-for-approval on-request"
		if plainValue(r.Sandbox) {
			cmd += " --sandbox " + r.Sandbox
		}
	case "claude":
		cmd += " --permission-mode default"
		if plainValue(r.Model) {
			cmd += ` --model "` + r.Model + `"` // as opus[1m]
		}
		if plainValue(r.Effort) {
			cmd += " --effort " + r.Effort
		}
	}
	return cmd
}

func plainValue(v string) bool {
	return v != "" && v[0] != '-' && only(v, false, "._:/-[]")
}

func validConversation(agent, id string) bool {
	if agent == "opencode" {
		return strings.HasPrefix(id, "ses_") && len(id) <= 64 && only(id, false, "_")
	}
	b, err := hex.DecodeString(strings.ReplaceAll(id, "-", ""))
	return err == nil && len(b) == 16 && len(id) == 36 &&
		id[8] == '-' && id[13] == '-' && id[18] == '-' && id[23] == '-'
}

// resumeReport is what a program reported last of how to resume it.
type resumeReport struct {
	pid  int
	time int64
	// record is nil for one that is not to be resumed.
	record *resumeRecord
}

// resumed takes a report (OSC 7577). One without the session's token, as
// text shown and programs on other machines have it, changes nothing.
func (st *statuses) resumed(body string, now time.Time) {
	i := strings.LastIndex(body, ":mac=")
	if i < 0 || st.token == "" {
		return
	}
	sum := sha256.Sum256([]byte(body[:i] + ":" + st.token))
	if hex.EncodeToString(sum[:]) != body[i+len(":mac="):] {
		return
	}
	pairs, whole := map[string]string{}, true
	for _, pair := range strings.Split(body[:i], ":") {
		key, value, ok := strings.Cut(pair, "=")
		if _, twice := pairs[key]; twice || !ok || !isStatusKey(key) || !isStatusValue(value) {
			whole = false
			continue
		}
		pairs[key] = value
	}
	at, err1 := strconv.ParseInt(pairs["time"], 10, 64)
	pid, err2 := strconv.ParseInt(pairs["pid"], 10, 32)
	if err1 != nil || err2 != nil || at < now.Unix()-60 || at > now.Unix()+60 {
		return
	}
	if st.resume != nil && st.resume.pid == int(pid) && at < st.resume.time {
		return
	}
	st.resume = &resumeReport{pid: int(pid), time: at}
	if whole && pairs["need"] == "" && pairs["clear"] == "" {
		st.resume.record = reportedAgent(pairs["argv"], pairs["cwd"])
	}
}

// reportedAgent reads the command and the directory of a report: it is nil
// for all but the commands that continue a conversation of an agent.
func reportedAgent(argv, cwd string) *resumeRecord {
	var args []string
	for _, v := range strings.Split(argv, ",") {
		arg, ok := resumeText(v)
		if !ok {
			return nil
		}
		args = append(args, arg)
	}
	dir, ok := resumeText(cwd)
	if !ok || dir != "" && !filepath.IsAbs(dir) {
		return nil
	}
	r := &resumeRecord{Agent: procInfo{args: args[:1]}.agent(), Dir: dir}
	_, how, _ := agentCommands(r.Agent)
	r.Session = argument(args, how)
	if how == "" || !validConversation(r.Agent, r.Session) {
		return nil
	}
	r.options(args)
	return r
}

func resumeText(v string) (string, bool) {
	b, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(v, "="))
	return string(b), err == nil && utf8.Valid(b) && !strings.ContainsFunc(string(b), unicode.IsControl)
}

// options takes what shapes a conversation from the agent's arguments.
func (r *resumeRecord) options(args []string) {
	r.Model, r.Effort = argument(args, "--model"), argument(args, "--effort")
}

// argument returns the value that follows name among args, or is given
// with it as name=value.
func argument(args []string, name string) string {
	for i, a := range args {
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
		if v, ok := strings.CutPrefix(a, name+"="); ok {
			return v
		}
	}
	return ""
}

// agent is the agent a process is, as agentCommands takes it, or "".
func (p procInfo) agent() string {
	name := p.name
	if name == "" && len(p.args) > 0 {
		// Of either kind of path, as reports have them.
		name = p.args[0][strings.LastIndexAny(p.args[0], `/\`)+1:]
		name = strings.TrimSuffix(name, ".exe")
	} else {
		name = p.programName()
	}
	if known, _, _ := agentCommands(name); known == "" {
		return ""
	}
	return name
}

// runningAgent returns the agent that runs in the session, which in
// describes, when it can be resumed.
func (s *session) runningAgent(in *SessionInfo) *resumeRecord {
	if in.Exited {
		return nil
	}
	s.mu.Lock()
	rep := s.status.resume
	s.mu.Unlock()
	if rep != nil && (!processAlive(rep.pid) || rep.record != nil && inspect(rep.pid).agent() != rep.record.Agent) {
		rep = nil
	}
	name := in.Program
	if known, _, _ := agentCommands(name); known == "" || in.Idle {
		name = ""
	}
	if rep != nil && (name == "" || rep.record == nil || rep.record.Agent == name) {
		if rep.record == nil {
			return nil // it has nothing to go on with, as it says
		}
		r := *rep.record
		if r.Dir == "" {
			r.Dir = in.Dir
		}
		return &r
	}
	switch name {
	case "claude":
		return claudeConversation(in)
	case "codex", "opencode":
		if in.Dir == "" || !interactive(name, in.Args) {
			return nil
		}
		return &resumeRecord{Agent: name, Dir: in.Dir}
	}
	return nil
}

// interactive tells an agent the user talks to from its other commands,
// such as codex exec, and from one that works in another directory.
func interactive(name string, args []string) bool {
	args = args[min(1, len(args)):]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") && strings.TrimSuffix(filepath.Base(args[0]), ".js") == name {
		args = args[1:] // node …/bin/codex
	}
	// Those that take a value, which is no command then.
	takes := " -m --model -c --config -p --profile -s --sandbox -a --ask-for-approval -i --image --add-dir --enable --disable "
	if name == "opencode" {
		takes = " -m --model -s --session --agent --prompt --port --hostname "
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-C" || a == "--cd" || strings.HasPrefix(a, "--cd="):
			return false
		case strings.Contains(takes, " "+a+" "):
			i++
		case strings.HasPrefix(a, "-"):
		case name == "codex":
			// A prompt, or resume and fork; any other word is a command.
			return a == "resume" || a == "fork" || strings.ContainsAny(a, " \n")
		default:
			return a == "." // opencode takes a directory, or a command
		}
	}
	return true
}

func claudeDir() string {
	dir, err := ClaudeSkillDir()
	if err != nil {
		return ""
	}
	return filepath.Dir(filepath.Dir(dir))
}

// claudeConversation reads what Claude Code keeps of its process. That file
// is its own, and may change: Lex offers nothing then.
func claudeConversation(in *SessionInfo) *resumeRecord {
	b, err := os.ReadFile(filepath.Join(claudeDir(), "sessions", strconv.Itoa(in.fg)+".json"))
	if err != nil {
		return nil
	}
	var f struct {
		PID       int    `json:"pid"`
		SessionID string `json:"sessionId"`
		Dir       string `json:"cwd"`
		Kind      string `json:"kind"`
	}
	if json.Unmarshal(b, &f) != nil || f.PID != in.fg || f.Kind != "interactive" || !validConversation("claude", f.SessionID) {
		return nil
	}
	r := &resumeRecord{Agent: "claude", Session: f.SessionID, Dir: f.Dir}
	if r.Dir == "" {
		r.Dir = in.Dir
	}
	r.options(in.Args)
	return r
}

// lasts tells whether the conversation can be continued: its directory is
// there, and the agent saved it, which it does with the first message.
func (r *resumeRecord) lasts() bool {
	if !isDir(r.Dir) {
		return false
	}
	switch r.Agent {
	case "claude":
		saved, _ := filepath.Glob(filepath.Join(claudeDir(), "projects", "*", r.Session+".jsonl"))
		if len(saved) == 0 {
			return false
		}
	case "codex":
		if !r.findRollout() {
			return false
		}
	}
	return r.command() != ""
}

// findRollout finds the file Codex keeps of r's conversation, or of the
// last one in r's directory, which r becomes then. It has the permissions
// of each turn: r gets a sandbox when the last one had none.
func (r *resumeRecord) findRollout() bool {
	agents, err := CodexAgentsPath()
	if err != nil {
		return false
	}
	dir, _ := json.Marshal(r.Dir)
	var last time.Time
	var file, found string
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(agents), "sessions", "*", "*", "*", "rollout-*"+r.Session+".jsonl"))
	for _, f := range files {
		st, err := os.Stat(f)
		id := strings.TrimSuffix(f, ".jsonl")
		id = id[max(0, len(id)-36):]
		if err != nil || !st.ModTime().After(last) || !validConversation("codex", id) {
			continue
		}
		if r.Session == "" {
			// The first line tells what it is of.
			head := firstLine(f)
			if !strings.Contains(head, `"cwd":`+string(dir)) || strings.Contains(head, `"originator":"codex_exec`) ||
				strings.Contains(head, `"subagent`) {
				continue
			}
		}
		last, file, found = st.ModTime(), f, id
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return false
	}
	r.Session, r.Sandbox = found, "read-only" // unless it tells
	const policy = `"sandbox_policy":{"type":"`
	if i := bytes.LastIndex(b, []byte(policy)); i >= 0 {
		kind, _, _ := strings.Cut(string(b[i+len(policy):min(len(b), i+len(policy)+64)]), `"`)
		switch kind {
		case "read-only", "workspace-write":
			r.Sandbox = "" // it keeps its own
		case "danger-full-access":
			r.Sandbox = "workspace-write"
		}
	}
	return true
}

func firstLine(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	line, _ := bufio.NewReader(f).ReadString('\n')
	return line
}

func resumePath() string { return filepath.Join(Dir(), "resume.json") }

func loadResumes() map[string]*resumeRecord {
	all := map[string]*resumeRecord{}
	if b, err := os.ReadFile(resumePath()); err == nil {
		if err := json.Unmarshal(b, &all); err != nil {
			log.Printf("rex: %s: %v", resumePath(), err)
			return map[string]*resumeRecord{}
		}
	}
	for id, r := range all {
		if r == nil || time.Since(r.At) > resumeKeep {
			delete(all, id)
		}
	}
	return all
}

// saveResumes writes the records at once, as a crash leaves no time to;
// s.mu is held.
func (s *Server) saveResumes() {
	b, _ := json.Marshal(s.resumes)
	tmp := resumePath() + ".tmp"
	err := os.WriteFile(tmp, b, 0o600)
	if err == nil {
		err = os.Rename(tmp, resumePath())
	}
	if err != nil {
		log.Printf("rex: noting the agents: %v", err)
	}
}

func (s *Server) forgetResume(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resumes[id] != nil {
		delete(s.resumes, id)
		s.saveResumes()
	}
}

// info describes a session, and notes the agent that runs in it.
func (s *Server) info(ss *session) SessionInfo {
	in := ss.info()
	now := time.Now()
	r := ss.runningAgent(&in)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessions[ss.id] != ss {
		return in // it ended meanwhile
	}
	was := s.resumes[ss.id]
	switch {
	case r != nil:
		in.Agent = r.Agent
		if was != nil {
			r.At = was.At
		}
		if was == nil || *r != *was || now.Sub(was.At) > resumeFresh {
			r.At = now
			s.resumes[ss.id] = r
			s.saveResumes()
		}
	case was == nil:
	case was.Offered:
		if !in.Exited {
			name, _, _ := agentCommands(was.Agent)
			in.Resume = &Resume{Agent: name, Command: was.command()}
		}
	case was.Gone.IsZero():
		was.Gone = now
		s.saveResumes()
	case now.Sub(was.Gone) > resumeGrace:
		delete(s.resumes, ss.id)
		s.saveResumes()
	}
	return in
}

// offered returns what the session old, which is gone, had to go on with,
// or nil.
func (s *Server) offered(old string) *resumeRecord {
	s.mu.Lock()
	was := s.resumes[old]
	if was == nil || s.sessions[old] != nil {
		s.mu.Unlock()
		return nil
	}
	r := *was
	s.mu.Unlock()
	if !r.lasts() { // which reads files
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Not two panes with the same conversation.
	for id, o := range s.resumes {
		if s.sessions[id] != nil && o.Agent == r.Agent && o.Session == r.Session && (r.Session != "" || o.Dir == r.Dir) {
			return nil
		}
	}
	return &r
}

// takeOver has the session id offer r, which old had, if not nil.
func (s *Server) takeOver(old, id string, r *resumeRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resumes[old] == nil || s.sessions[old] != nil {
		return
	}
	delete(s.resumes, old)
	if r != nil {
		o := *r
		o.At, o.Gone, o.Offered = time.Now(), time.Time{}, true
		s.resumes[id] = &o
	}
	s.saveResumes()
}

// atShell tells whether an idle session's program is a shell, and not
// another that took its place (exec), which would take the command for input
// of its own.
func atShell(in SessionInfo) bool {
	switch strings.TrimSuffix(strings.ToLower(in.Program), ".exe") {
	case "", "sh", "bash", "dash", "zsh", "ksh", "ash", "busybox", "fish", "nu", "elvish", "xonsh", "pwsh", "powershell", "cmd":
		return true
	}
	return isShell(in.Program, in.Shell)
}

// resume types what the session offers into its shell, at its prompt. It
// offers it no more, whether or not the agent starts.
func (s *Server) resume(ss *session) error {
	if in := ss.info(); !in.Idle || !atShell(in) {
		return errors.New("another program runs in this pane")
	}
	s.mu.Lock()
	r := s.resumes[ss.id]
	if r == nil || !r.Offered {
		s.mu.Unlock()
		return nil // done already, as from another window
	}
	delete(s.resumes, ss.id)
	s.saveResumes()
	s.mu.Unlock()
	text := r.command()
	switch strings.TrimSuffix(strings.ToLower(ss.shell), ".exe") {
	case "cmd", "powershell", "pwsh":
	default:
		// Ctrl+E and Ctrl+U, which takes out what is before the cursor: not
		// next to what is typed there.
		text = "\x05\x15" + text
	}
	return ss.send([]byte(text), SendOptions{Enter: true, Answer: true})
}

// resumeSoon resumes once the session's shell is at its prompt.
func (s *Server) resumeSoon(ss *session) {
	for end := time.Now().Add(autoResume); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		in := ss.info()
		if in.Exited {
			return
		}
		if in.Idle && !in.LastOutput.IsZero() && time.Since(in.LastOutput) > shellQuiet {
			gate.RLock()
			err := s.resume(ss)
			gate.RUnlock()
			if err != nil {
				log.Printf("rex: resuming in %s: %v", ss.id, err)
			}
			return
		}
	}
}
