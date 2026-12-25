package cli

// lex wait: blocks until a pane is done with what it was given, or needs
// the user. It asks the session server again and again, so it goes on
// while no window is open and the user's computer is off.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"

	"lex/internal/rex"
)

// The exit codes of wait, besides 0, done, and 1, that lex could not wait.
const (
	exitBlocked = 3
	exitFailed  = 4
	exitTimeout = 124 // as timeout(1)'s
)

const (
	// waitPoll is how often wait looks.
	waitPoll = 400 * time.Millisecond
	// waitSettles is how long a state must hold that also shows for a
	// moment between two others: a shell at its prompt between two
	// commands of a line, or an idle agent between two steps.
	waitSettles = 1500 * time.Millisecond
	// waitTakesUp is how long a program may take to say that it took up
	// what was typed: until then, what it last said is of before.
	waitTakesUp = 10 * time.Second
)

// waiter follows a pane.
type waiter struct {
	quiet time.Duration // a program that says nothing is done after it, unless 0
	// worked tells that the program said it works, and atPrompt since when
	// the shell is at its prompt.
	worked   bool
	atPrompt time.Time
}

// result is how a pane's wait ended.
type result struct {
	Result  string `json:"result"` // done, blocked, failed or timeout
	code    int
	message string
}

func (r result) String() string {
	if r.message != "" {
		return r.Result + ": " + r.message
	}
	return r.Result
}

// look takes how the pane is at now, and tells whether the wait is over.
func (w *waiter) look(in rex.SessionInfo, now time.Time) (result, bool) {
	// What the pane was given last: what was typed, or its command.
	given := in.Created
	if in.LastInput.After(given) {
		given = in.LastInput
	}
	st := in.Status
	if in.Seen != nil && (st == nil || st.State == rex.StateIdle) {
		st = in.Seen // idle only since the user saw how it ended
	}
	switch {
	case in.Exited && in.ExitCode != 0:
		return result{"failed", exitFailed, fmt.Sprintf("exited with code %d", in.ExitCode)}, true
	case in.Exited:
		return result{Result: "done"}, true
	case in.Idle:
		if w.atPrompt.IsZero() {
			w.atPrompt = now
		}
		if now.Sub(w.atPrompt) < waitSettles || now.Sub(given) < waitSettles {
			return result{}, false
		}
		if st != nil && st.State == rex.StateError && !st.Since.Before(given) {
			return result{"failed", exitFailed, st.Message}, true
		}
		return result{Result: "done"}, true
	}
	w.atPrompt = time.Time{}
	if st == nil {
		last := given
		if in.LastOutput.After(last) {
			last = in.LastOutput
		}
		if w.quiet > 0 && now.Sub(last) >= w.quiet {
			return result{"done", 0, "it printed nothing for " + w.quiet.String()}, true
		}
		return result{}, false
	}
	if st.State == rex.StateWorking {
		w.worked = true
		return result{}, false
	}
	if st.Since.Before(given) && now.Sub(given) < waitTakesUp {
		return result{}, false
	}
	switch st.State {
	case rex.StateBlocked:
		msg := st.Message
		if st.Kind != "" {
			msg = st.Kind
			if st.Message != "" {
				msg += ", " + st.Message
			}
		}
		return result{"blocked", exitBlocked, msg}, true
	case rex.StateError:
		return result{"failed", exitFailed, st.Message}, true
	case rex.StateIdle:
		// An agent is idle as it starts, before it takes up its prompt,
		// and some say so in place of done.
		settles := waitTakesUp
		if w.worked {
			settles = waitSettles
		}
		if now.Sub(st.Since) < settles {
			return result{}, false
		}
	}
	return result{"done", 0, st.Message}, true
}

// waitTime reads a time as 90, 90s or 10m.
func waitTime(flags map[string]string, name string) (time.Duration, error) {
	v, ok := flags[name]
	if !ok {
		return 0, nil
	}
	d, err := time.ParseDuration(v)
	if n, nerr := strconv.Atoi(v); nerr == nil {
		d, err = time.Duration(n)*time.Second, nil
	}
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("--%s takes a time as 90, 90s or 10m, not %q", name, v)
	}
	return d, nil
}

func cliWait(c *rex.Client, args []string, out io.Writer) error {
	flags, rest, err := cliArgs(args, []string{"json"}, []string{"timeout", "quiet"})
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return errors.New("which pane? (lex wait <pane>)")
	}
	timeout, err := waitTime(flags, "timeout")
	if err != nil {
		return err
	}
	w := &waiter{}
	if w.quiet, err = waitTime(flags, "quiet"); err != nil {
		return err
	}
	sid, err := paneRef(c, rest[0])
	if err != nil {
		return err
	}
	if rest[0] == "." || sid == self() {
		return errors.New("this pane runs the wait itself: name another")
	}
	begun := time.Now()
	var in rex.SessionInfo
	var res result
	for over := false; !over; {
		sessions, err := c.List()
		if err != nil {
			return err
		}
		found := false
		for _, s := range sessions {
			if s.ID == sid {
				in, found = s, true
			}
		}
		if !found {
			res = result{"failed", exitFailed, "the pane was closed"}
			break
		}
		if res, over = w.look(in, time.Now()); over {
			break
		}
		if timeout > 0 && time.Since(begun) >= timeout {
			res = result{"timeout", exitTimeout, "still " + paneState(in)}
			break
		}
		time.Sleep(waitPoll)
	}
	if flags["json"] != "" {
		e := json.NewEncoder(out)
		e.SetIndent("", "  ")
		err = e.Encode(struct {
			result
			Message string          `json:"message,omitempty"`
			Pane    rex.SessionInfo `json:"pane"`
		}{res, res.message, in})
	} else {
		_, err = fmt.Fprintln(out, res)
	}
	if err != nil {
		return err
	}
	if res.code != 0 {
		return exitCode(res.code)
	}
	return nil
}
