package rex

import (
	"bytes"
	"encoding/base64"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The states a program reports of itself.
const (
	StateIdle    = "idle"    // at rest, waiting for input
	StateWorking = "working" // at work
	StateBlocked = "blocked" // waiting for the user: Kind says why
	StateDone    = "done"    // finished, which the user has yet to see
	StateError   = "error"   // failed and stopped
)

// ProgramStatus is what the program of a session says it does, by the
// Program Status Protocol (OSC 7501), which Claude Code and Codex speak:
// https://www.superlogical.com/rex/docs/build/program-status
type ProgramStatus struct {
	State string `json:"state"`
	// Kind is what a blocked program waits for: "permission", "question",
	// "auth", or "" when it does not say.
	Kind string `json:"kind,omitempty"`
	// Progress is how far a working or blocked program is, in percent.
	Progress *int `json:"progress,omitempty"`
	// App names the program, as "claude-code"; Title and Message are for
	// the user to read.
	App     string `json:"app,omitempty"`
	Title   string `json:"title,omitempty"`
	Message string `json:"message,omitempty"`
	// Since is when the program got into the state.
	Since time.Time `json:"since"`
}

// The protocol's limits, in bytes, and maxRecords, how many records a
// session keeps: over it, the one updated longest ago goes.
const (
	maxReport    = 4096
	maxStatusKey = 16
	maxMessage   = 2732
	maxTitle     = 256
	maxApp       = 32
	maxStatusID  = 128
	maxIDName    = 32
	maxIDLevels  = 8
	maxRecords   = 256
)

// statusReply answers a program asking whether the terminal knows the
// protocol: without lists, it knows all the states and kinds.
const statusReply = "\x1b]7501;?\x1b\\"

// only tells whether a text has only lowercase letters, when plain, or
// letters, digits and the others.
func only(text string, plain bool, others string) bool {
	for _, c := range []byte(text) {
		switch {
		case c >= 'a' && c <= 'z':
		case !plain && (c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'):
		case strings.IndexByte(others, c) >= 0:
		default:
			return false
		}
	}
	return true
}

func isStatusKey(v string) bool   { return v != "" && only(v, true, "") }
func isStatusValue(v string) bool { return only(v, false, "_.,+/=-") }
func isStatusName(v string) bool  { return v != "" && only(v, false, "_.+-") }

// isStatusID tells whether v is an ID: names, separated by slashes.
func isStatusID(v string) bool {
	parts := strings.Split(v, "/")
	if len(v) > maxStatusID || len(parts) > maxIDLevels {
		return false
	}
	for _, p := range parts {
		if len(p) > maxIDName || !isStatusName(p) {
			return false
		}
	}
	return true
}

// statusRecord is what a program said last of one of its parts, or of
// itself, under the ID "".
type statusRecord struct {
	ProgramStatus
	updated time.Time
	seq     uint64
}

// statuses follows the status reports in what a session prints.
type statuses struct {
	records map[string]*statusRecord
	// seen is the "done" or "error" that the user saw last (see), until
	// the program works again: for "lex wait", which may ask later.
	seen *ProgramStatus
	seq  uint64
	// osc holds a sequence under way, from after its "ESC ]", while in is
	// set; esc tells that an ESC came last.
	osc     []byte
	in, esc bool
	// token is what programs sign reports of how to resume them with, and
	// resume the last such report (resume.go).
	token  string
	resume *resumeReport
}

// feed takes what the session printed at now, and returns how many times
// a program asked whether the terminal knows the protocol.
func (st *statuses) feed(p []byte, now time.Time) (asked int) {
	for i := 0; i < len(p); {
		switch {
		case st.esc:
			st.esc = false
			c := p[i]
			i++
			if st.in {
				st.in = false
				if c == '\\' {
					asked += st.sequence(now)
					continue
				}
				// Another sequence cut this one short.
			}
			switch c {
			case ']':
				st.in, st.osc = true, st.osc[:0]
			case 'c': // RIS, a full reset
				clear(st.records)
			case 0x1b:
				st.esc = true
			}
		case st.in:
			c := p[i]
			i++
			switch {
			case c == 0x1b:
				st.esc = true
			case c == 0x07:
				st.in = false
				asked += st.sequence(now)
			case c == 0x18, c == 0x1a: // CAN and SUB cancel it
				st.in = false
			case len(st.osc) < maxReport:
				st.osc = append(st.osc, c)
				if !ourOSC(st.osc) {
					st.in = false
				}
			default:
				st.in = false // too long
			}
		default:
			j := bytes.IndexByte(p[i:], 0x1b)
			if j < 0 {
				return asked
			}
			i += j + 1
			st.esc = true
		}
	}
	return asked
}

// ourOSC tells whether a sequence is, or may become as the rest arrives,
// one that says something of the status or of how to resume.
func ourOSC(b []byte) bool {
	for _, pre := range []string{"7501;", "7577;", "133;A"} {
		n := min(len(b), len(pre))
		if string(b[:n]) == pre[:n] {
			return true
		}
	}
	return false
}

// sequence takes a whole sequence.
func (st *statuses) sequence(now time.Time) (asked int) {
	if body, ok := strings.CutPrefix(string(st.osc), "7577;"); ok {
		st.resumed(body, now)
		return 0
	}
	body, ok := strings.CutPrefix(string(st.osc), "7501;")
	switch {
	case !ok:
		if s := string(st.osc); s == "133;A" || strings.HasPrefix(s, "133;A;") {
			// The shell's prompt: what ran before it does no more.
			st.drop(now)
		}
	case strings.TrimSpace(body) == "?":
		return 1
	default:
		st.report(body, now)
	}
	return 0
}

// report takes a report: pairs of key=value, separated by colons. One
// that breaks a limit, or whose text does not decode, changes nothing.
func (st *statuses) report(body string, now time.Time) {
	pairs := map[string]string{}
	for _, pair := range strings.Split(body, ":") {
		key, value, ok := strings.Cut(pair, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if len(key) > maxStatusKey {
			return
		}
		if !ok || !isStatusKey(key) {
			continue
		}
		if !isStatusValue(value) {
			if key == "id" {
				return // not the whole program's report in its place
			}
			continue
		}
		pairs[key] = value
	}
	id, hasID := pairs["id"]
	if hasID && !isStatusID(id) {
		return
	}
	title, ok1 := statusText(pairs["title"], maxTitle)
	msg, ok2 := statusText(pairs["msg"], maxMessage)
	if !ok1 || !ok2 || len(pairs["app"]) > maxApp {
		return
	}
	r := &statusRecord{ProgramStatus: ProgramStatus{State: pairs["state"], Title: title, Message: msg, Since: now}, updated: now}
	switch r.State {
	case "clear":
		for k := range st.records {
			if !hasID || k == id || strings.HasPrefix(k, id+"/") {
				delete(st.records, k)
			}
		}
		return
	case StateBlocked:
		switch kind := pairs["kind"]; kind {
		case "permission", "question", "auth":
			r.Kind = kind
		}
		r.Progress = statusProgress(pairs["progress"])
	case StateWorking:
		r.Progress = statusProgress(pairs["progress"])
	case StateIdle, StateDone, StateError:
	default:
		return
	}
	if app := pairs["app"]; isStatusName(app) {
		r.App = app
	}
	if was := st.records[id]; was != nil && was.State == r.State {
		r.Since = was.Since
	}
	if r.State != StateIdle {
		st.seen = nil
	}
	st.seq++
	r.seq = st.seq
	if st.records == nil {
		st.records = map[string]*statusRecord{}
	}
	st.records[id] = r
	if len(st.records) > maxRecords {
		oldest := id
		for k, o := range st.records {
			if o.seq < st.records[oldest].seq {
				oldest = k
			}
		}
		delete(st.records, oldest)
	}
}

func statusProgress(v string) *int {
	n, err := strconv.ParseUint(v, 10, 8)
	if err != nil || n > 100 {
		return nil
	}
	p := int(n)
	return &p
}

// statusText decodes a text of a report, and reports whether it is one to
// take: no longer than most, and without control characters. Characters
// that show nothing but may turn or hide the text around them are left out.
func statusText(v string, most int) (string, bool) {
	if len(v) > most {
		return "", false
	}
	b, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(v, "="))
	if err != nil || !utf8.Valid(b) {
		return "", false
	}
	text := string(b)
	if strings.ContainsFunc(text, unicode.IsControl) {
		return "", false
	}
	const joiner = '\u200d' // joins emoji
	return strings.Map(func(r rune) rune {
		if r != joiner && unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return r
	}, text), true
}

// drop drops what programs that ended said they were doing: the records
// last updated by then. That they are done or failed stays, for the user
// to see.
func (st *statuses) drop(then time.Time) {
	for id, r := range st.records {
		if r.State != StateDone && r.State != StateError && !r.updated.After(then) {
			delete(st.records, id)
		}
	}
}

// see notes that the user saw that the program is done or failed: it is
// idle then.
func (st *statuses) see(now time.Time) {
	if cur := st.current(); cur != nil && (cur.State == StateDone || cur.State == StateError) {
		st.seen = cur
	}
	for _, r := range st.records {
		if r.State == StateDone || r.State == StateError {
			r.ProgramStatus = ProgramStatus{State: StateIdle, App: r.App, Title: r.Title, Since: now}
		}
	}
}

// rank orders the states of a program's parts by how much they tell of
// the whole: one blocked part needs the user, whatever the others do, and
// the program is not done while a part is at work.
var rank = map[string]int{StateIdle: 1, StateDone: 2, StateWorking: 3, StateError: 4, StateBlocked: 5}

// current returns the status of the whole: of the records of the highest
// rank, the one updated last; nil when there is none.
func (st *statuses) current() *ProgramStatus {
	var id string
	var best *statusRecord
	for k, r := range st.records {
		if best == nil || rank[r.State] > rank[best.State] || rank[r.State] == rank[best.State] && r.seq > best.seq {
			id, best = k, r
		}
	}
	if best == nil {
		return nil
	}
	out := best.ProgramStatus
	// A part without a name of its app has that of the part it is of.
	for out.App == "" && id != "" {
		id = id[:max(0, strings.LastIndexByte(id, '/'))]
		if r := st.records[id]; r != nil {
			out.App = r.App
		}
	}
	return &out
}
