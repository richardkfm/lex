package remote

// How ssh asks: Lex runs it with SSH_ASKPASS naming a program of Lex's,
// which ssh runs with each question it would ask in a terminal (a
// password, a key's passphrase, a one-time code, whether to trust a host
// key) and whose output is the answer. That program passes the question
// to the link, over a connection on the loopback with a token of the
// link's, and the link to the app, which asks the user in the panes.
//
// ssh asks only on the tries the user starts (Login, and the first with
// Options.Ask): a link that tries again by itself runs ssh with
// BatchMode, which asks nothing and fails, so that a question never comes
// out of the blue.

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"time"
	"unicode"
)

// askpassEnv carries the address and the token of the link's questions
// to the askpass program.
const askpassEnv = "LEX_ASKPASS"

// Kind is what a question asks for.
type Kind int

const (
	// Secret is a password or a passphrase: typed hidden.
	Secret Kind = iota
	// Code is a one-time code, as an authenticator app gives: shown.
	Code
	// Confirm asks yes or no: whether to trust a host's key.
	Confirm
)

// Question is what ssh asks, on an Asking link: Answer or Cancel it.
type Question struct {
	ID     int
	Prompt string
	Kind   Kind
	// Again tells that this try asked the same before: ssh does so when it
	// could not log in with the answer.
	Again bool
}

type askRequest struct {
	Token  string `json:"token"`
	Prompt string `json:"prompt"`
}

type askReply struct {
	OK     bool   `json:"ok"`
	Answer string `json:"answer,omitempty"`
}

// AskpassMain answers for ssh when this process is the askpass program
// of a link: it asks the link, prints the answer and exits. It returns
// at once otherwise. Programs whose links ask (Options.Askpass) call it
// first thing.
func AskpassMain() {
	v := os.Getenv(askpassEnv)
	if v == "" {
		return
	}
	addr, token, _ := strings.Cut(v, " ")
	c, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		os.Exit(1)
	}
	if json.NewEncoder(c).Encode(askRequest{Token: token, Prompt: strings.Join(os.Args[1:], " ")}) != nil {
		os.Exit(1)
	}
	var r askReply
	if json.NewDecoder(c).Decode(&r) != nil || !r.OK {
		os.Exit(1)
	}
	fmt.Println(r.Answer)
	os.Exit(0)
}

// kindOf tells what a prompt of ssh's asks for: a secret, unless the words
// of the prompt say that it is a code. The names in it do not count: of the
// user and the host, which may be "codebox", and of a key's file.
func kindOf(prompt string) Kind {
	p := strings.ToLower(strings.TrimSpace(prompt))
	if strings.Contains(p, "(yes/no") {
		return Confirm
	}
	if strings.HasPrefix(p, "enter passphrase for ") || strings.HasSuffix(p, "'s password:") {
		return Secret // ssh's own
	}
	// The host's own, after "(user@host) ".
	if rest, ok := strings.CutPrefix(p, "("); ok {
		if who, rest, ok := strings.Cut(rest, ") "); ok && strings.Contains(who, "@") {
			p = rest
		}
	}
	var password, code bool
	for _, field := range strings.Fields(p) {
		if strings.ContainsAny(field, "@/\\") {
			continue
		}
		for _, w := range strings.FieldsFunc(field, func(r rune) bool { return !unicode.IsLetter(r) }) {
			switch {
			case w == "password" || w == "passphrase":
				password = true
			case w == "otp" || w == "totp" || w == "hotp" || w == "verification":
				return Code // "OTP password", "Verification password"
			case w == "token" || w == "tokens" || w == "codes" || w == "authenticator" || strings.HasSuffix(w, "code"):
				code = true // "passcode" and "Bestätigungscode" too
			}
		}
	}
	if strings.Contains(p, "one-time") || strings.Contains(p, "one time") || code && !password {
		return Code
	}
	return Secret
}

// isPassword tells whether a question asked the user's password on the
// machine, which a key would spare.
func (q *Question) isPassword() bool {
	return q.Kind == Secret && strings.Contains(strings.ToLower(q.Prompt), "password")
}

// asker is the link's end of its questions.
type asker struct {
	ln    net.Listener
	token string
	// pending is the question waiting, and where its answer goes.
	pending *Question
	reply   chan askReply
	nextID  int
	// answered are the prompts the user answered in this try.
	answered map[string]bool
	// asked and password tell what this try asked.
	asked, password bool
}

// askEnv returns the environment of an ssh that may ask: the link's
// questions, started as first needed.
func (l *Link) askEnv() ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ask == nil {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		b := make([]byte, 16)
		rand.Read(b)
		l.ask = &asker{ln: ln, token: hex.EncodeToString(b), answered: map[string]bool{}}
		go l.serveAsk(ln)
	}
	exe := l.o.Askpass
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return nil, err
		}
	}
	env := os.Environ()
	if os.Getenv("DISPLAY") == "" {
		// An ssh before OpenSSH 8.4 knows no SSH_ASKPASS_REQUIRE: it runs
		// the askpass program when it has no terminal and DISPLAY is set.
		env = append(env, "DISPLAY=lex:0")
	}
	return append(env,
		"SSH_ASKPASS="+exe,
		"SSH_ASKPASS_REQUIRE=force",
		askpassEnv+"="+l.ask.ln.Addr().String()+" "+l.ask.token,
	), nil
}

func (l *Link) serveAsk(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go l.answer(c)
	}
}

// answer asks the user what the askpass program on c asks, and gives it
// the answer.
func (l *Link) answer(c net.Conn) {
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	var req askRequest
	if json.NewDecoder(c).Decode(&req) != nil {
		return
	}
	l.mu.Lock()
	a := l.ask
	l.mu.Unlock()
	if subtle.ConstantTimeCompare([]byte(req.Token), []byte(a.token)) != 1 {
		return
	}
	c.SetReadDeadline(time.Time{})
	r := l.ask1(strings.TrimSpace(req.Prompt))
	json.NewEncoder(c).Encode(r)
}

// ask1 puts the question to the user, and waits for the answer.
func (l *Link) ask1(prompt string) askReply {
	q := &Question{Prompt: prompt, Kind: kindOf(prompt)}
	reply := make(chan askReply, 1)
	var a *asker
	l.change(func() bool {
		if !l.tryAsks {
			return false // the try of the ssh that asks is over
		}
		a = l.ask
		q.Again = a.answered[prompt]
		if a.reply != nil {
			a.reply <- askReply{} // one question at a time: the one before is dropped
		}
		a.nextID++
		q.ID = a.nextID
		a.pending, a.reply = q, reply
		a.asked = true
		l.status.State, l.status.Question = Asking, q
		return true
	})
	if a == nil {
		return askReply{}
	}

	var r askReply
	select {
	case r = <-reply:
	case <-l.done:
	}
	l.change(func() bool {
		if a.pending == q {
			a.pending, a.reply = nil, nil
		}
		if l.status.Question != q {
			return false
		}
		l.status.State, l.status.Question = Connecting, nil
		return true
	})
	return r
}

// Answer answers the question id the link asks (Status.Question).
func (l *Link) Answer(id int, answer string) { l.reply(id, askReply{OK: true, Answer: answer}) }

// Cancel declines the question id: ssh then fails to log in, and the
// link stops.
func (l *Link) Cancel(id int) { l.reply(id, askReply{}) }

func (l *Link) reply(id int, r askReply) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if a := l.ask; a != nil && a.pending != nil && a.pending.ID == id {
		// Noted here, while the try that asked goes on (endTry).
		if r.OK {
			a.answered[a.pending.Prompt] = true
			a.password = a.password || a.pending.isPassword()
		}
		a.reply <- r
		a.pending, a.reply = nil, nil
	}
}

// asking tells whether a question waits for the user.
func (l *Link) asking() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.ask != nil && l.ask.pending != nil
}

// endTry forgets what the try asked, and returns it. It takes no more
// questions, as of an askpass program that outlives its ssh.
func (l *Link) endTry() (asked, password bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.tryAsks = false
	a := l.ask
	if a == nil {
		return false, false
	}
	asked, password = a.asked, a.password
	clear(a.answered)
	a.asked, a.password = false, false
	if a.reply != nil {
		a.reply <- askReply{}
		a.pending, a.reply = nil, nil
	}
	return asked, password
}

// closeAsk stops taking questions.
func (l *Link) closeAsk() {
	l.mu.Lock()
	a := l.ask
	l.mu.Unlock()
	if a != nil {
		a.ln.Close()
	}
}
