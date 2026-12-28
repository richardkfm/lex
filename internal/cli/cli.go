// Package cli is the command line that addresses panes, in Lex and in
// lex-server, which runs it in the panes of a remote machine.
package cli

// The commands that address panes, after Rex's: from a shell in a pane, or
// any other on the machine, list the panes, type into one, press keys in
// it, and read what it shows. They talk to the session server, which has
// every pane's terminal, so they work with the window closed too.
//
//	lex list [--json]
//	lex send <pane> [--enter] [--paste] [--answer] [--] [text…]
//	lex send-key <pane> [--answer] <key>…
//	lex capture <pane> [--lines N | --all] [--json]
//	lex wait <pane> [--timeout T] [--quiet T] [--json]       (wait.go)
//	lex split [right|down] [--pane P] [--dir D] [-- cmd…]    (open.go)
//	lex new [--name N] [--dir D] [-- cmd…]
//	lex close <pane> [--force]
//	lex focus <pane>
//
// A pane is named by its ID as list shows it, or the start of one; by "."
// for the pane the command runs in (LEX_SESSION), or left, right, up and
// down for the one next to it; or by the program it runs (panes.go).

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"lex/internal/rex"
)

// cliCommands are the commands of the command line.
var cliCommands = map[string]func(c *rex.Client, args []string, out io.Writer) error{
	"list":     cliList,
	"send":     cliSend,
	"send-key": cliSendKey,
	"capture":  cliCapture,
	"wait":     cliWait,
	"split":    cliSplit,
	"new":      cliNew,
	"close":    cliClose,
	"focus":    cliFocus,
}

const cliUsage = `Usage:
  lex help                                        this text
  lex list [--json]                               the panes, with their IDs
  lex send <pane> [--enter] [--paste] [--answer] [text…]
                                                  type text into a pane (no text: stdin)
  lex send-key <pane> [--answer] <key>…           press keys: Enter, Esc, Tab, Up, C-c, M-x, F5…
  lex capture <pane> [--lines N | --all] [--json] the text a pane shows
  lex wait <pane> [--timeout T] [--quiet T] [--json]
                                                  wait until a pane is done or needs the user
  lex split [right|down] [--pane <pane>] [--dir D] [--focus] [-- command…]
                                                  open a pane next to one (this one), print its ID
  lex new [--name N] [--dir D] [--focus] [-- command…]
                                                  the same in a new tab
  lex close <pane> [--force]                      close a pane that split or new opened (--force: any)
  lex focus <pane>                                show a pane to the user

In Lex's panes, lex is on the PATH; elsewhere, run Lex's executable with
these arguments ($LEX_BIN in a pane).

<pane> is one of:
  .                         this pane
  left, right, up, down     the pane next to this one that way
  codex, claude, "Git Changes"…
                            the pane running that program, as list shows it;
                            the nearest one to this pane when more do;
                            send, send-key and close take it for this tab's
                            only, and tell the IDs of those in others
  0f6273a5b840, 0f62        an ID from list, or the start of one
send --enter presses Enter after the text, without the newline that ends
text from stdin; --paste sends it as a paste, so that a program as Claude
Code or Codex takes its lines as one message.
A program that waits for the user, as for a permission, gets nothing typed
but Esc and C-c: send and send-key say what it asks and exit with 3. Add
--answer when the user wants the text or the keys to be the answer.
capture prints the pane's last lines, as many as it is high, or N, or all
of them with the scrollback; a full-screen program's screen has none.
wait prints the result and exits with 0: done, 3: it waits for the user,
4: it failed or was closed, 124: the time T (90, 90s, 10m) is over, 1: lex
could not wait. A shell is done at its prompt, a command as it ends, and an
agent when it says so; for a program that says nothing of its state, --quiet
T takes it for done once it printed nothing for T.
split and new run your shell, or a command as given after --; one argument
with spaces runs in sh. A command's pane stays after it ended, for wait and
capture, until it is closed. They leave the user's focus where it is.
`

// tildePath writes a path in the home directory from "~".
func tildePath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
		return "~" + string(filepath.Separator) + rest
	}
	return p
}

// Is tells whether name is a command of the command line.
func Is(name string) bool { return cliCommands[name] != nil }

// IsHelp tells whether arg asks for the command line's usage: help, -h
// or --help.
func IsHelp(arg string) bool {
	switch arg {
	case "help", "-h", "--help", "-help":
		return true
	}
	return false
}

// Handles tells whether Lex's arguments args are for the command line: a
// command, or a request for help. With LEX_CLI set, as the panes' "lex"
// command sets it (rex.CLIEnv), all of them are, so that lex in a pane
// prints the usage rather than open a window, as bare or with a word it
// does not know; an agent trying "lex" or "lex --version" learns the
// commands.
func Handles(args []string) bool {
	return os.Getenv(rex.CLIEnv) != "" || len(args) > 0 && (Is(args[0]) || IsHelp(args[0]))
}

// Main runs the command line for the arguments Handles took, and returns
// the exit code.
func Main(args []string) int {
	if len(args) > 0 && Is(args[0]) {
		return Run(args[0], args[1:])
	}
	return usage(args, os.Stdout, os.Stderr)
}

// usage prints the usage for arguments that name no command: on standard
// output for none or a request for help, and on standard error, after
// what it does not know, for others.
func usage(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || IsHelp(args[0]) {
		fmt.Fprint(stdout, cliUsage)
		return 0
	}
	fmt.Fprintf(stderr, "Lex: no command %q\n\n%s", args[0], cliUsage)
	return 2
}

// Run runs a command of the command line and returns the exit code.
func Run(name string, args []string) int {
	words := 0
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			words++
		}
		if name == "send" && words > 1 {
			break // in the text to send, where asking for help is a mistake to tell
		}
		if a == "--" {
			break // a command, or text, comes
		}
		if a == "-h" || a == "--help" || a == "-help" {
			fmt.Fprint(os.Stdout, cliUsage)
			return 0
		}
	}
	c, err := rex.Dial()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Lex: no session server runs: open Lex first")
		return 1
	}
	defer c.Close()
	if err := cliCommands[name](c, args, os.Stdout); err != nil {
		if code, ok := err.(exitCode); ok {
			return int(code)
		}
		if strings.Contains(err.Error(), "unknown op") {
			err = errors.New("the session server is of an older Lex: quit Lex, end all sessions and open it again")
		}
		fmt.Fprintln(os.Stderr, "Lex "+name+": "+err.Error())
		return 1
	}
	return 0
}

// cliArgs splits a command's arguments into its flags, by their names
// without dashes, and the others. A flag in values takes the argument
// after it; one in bools none. "--" ends the flags.
func cliArgs(args []string, bools, values []string) (flags map[string]string, rest []string, err error) {
	flags = map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return flags, append(rest, args[i+1:]...), nil
		}
		if len(a) < 2 || a[0] != '-' {
			rest = append(rest, a)
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if name == "n" {
			name = "lines" // its short name, so that the last one counts
		}
		switch {
		case contains(bools, name) && !hasValue:
			flags[name] = "true"
		case contains(values, name) && hasValue:
			flags[name] = value
		case contains(values, name) && i+1 < len(args):
			i++
			flags[name] = args[i]
		case contains(values, name):
			return nil, nil, fmt.Errorf("%s needs a value", a)
		default:
			return nil, nil, fmt.Errorf("no option %s (see --help)", a)
		}
	}
	return flags, rest, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// paneRef returns the ID of the session of the pane a command names, from
// the pane it runs in (resolvePane).
func paneRef(c *rex.Client, ref string) (string, error) {
	sessions, err := c.List()
	if err != nil {
		return "", err
	}
	return resolvePane(ref, os.Getenv("LEX_SESSION"), sessions, loadLayout(c, sessions))
}

// targetRef is paneRef for a command that types into the pane or closes it
// (resolveTarget).
func targetRef(c *rex.Client, ref string) (string, error) {
	sessions, err := c.List()
	if err != nil {
		return "", err
	}
	return resolveTarget(ref, os.Getenv("LEX_SESSION"), sessions, loadLayout(c, sessions))
}

// typed is the result of typing into a pane: of one that waits for the user,
// how to go on.
func typed(name string, err error) error {
	if !rex.WaitsForUser(err) {
		return err
	}
	fmt.Fprintf(os.Stderr, "Lex %s: %v\nRead it with lex capture. If the user wants this typed as the answer, add --answer.\n", name, err)
	return exitCode(exitBlocked)
}

// loadLayout returns the panes of the layout the app keeps in the server,
// and those of sessions the app has yet to place.
func loadLayout(c *rex.Client, sessions []rex.SessionInfo) *paneLayout {
	b, _ := c.Layout()
	return parseLayout(b, sessions)
}

// exitCode is the error of a command that said what it had to, and ends
// with this code.
type exitCode int

func (e exitCode) Error() string { return "exit code " + strconv.Itoa(int(e)) }

// programLabel is how list names a pane's program: as its header does,
// and by its process too when that differs.
func programLabel(s rex.SessionInfo) string {
	name := ProgramName(s.Program)
	if name == "" {
		return "-"
	}
	if normalName(name) == normalName(s.Program) {
		return name
	}
	return name + " (" + s.Program + ")"
}

func cliList(c *rex.Client, args []string, out io.Writer) error {
	flags, rest, err := cliArgs(args, []string{"json"}, nil)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return fmt.Errorf("list takes no arguments")
	}
	sessions, err := c.List()
	if err != nil {
		return err
	}
	pl := loadLayout(c, sessions)
	self := os.Getenv("LEX_SESSION")
	if flags["json"] != "" {
		type pane struct {
			rex.SessionInfo
			Name  string `json:"name"`
			Tab   int    `json:"tab,omitempty"`
			Where string `json:"where,omitempty"`
			Self  bool   `json:"self,omitempty"`
		}
		panes := make([]pane, len(sessions))
		for i, s := range sessions {
			panes[i] = pane{SessionInfo: s, Name: ProgramName(s.Program), Tab: pl.panes[s.ID].tab,
				Where: pl.where(self, s.ID), Self: s.ID == self}
		}
		e := json.NewEncoder(out)
		e.SetIndent("", "  ")
		return e.Encode(panes)
	}
	rows := [][]string{{"PANE", "TAB", "PROGRAM", "STATE", "DIR"}}
	if self != "" {
		rows = [][]string{{"PANE", "TAB", "WHERE", "PROGRAM", "STATE", "DIR"}}
	}
	for _, s := range sessions {
		tab := "-"
		if p, ok := pl.panes[s.ID]; ok {
			tab = strconv.Itoa(p.tab)
			if name := pl.names[p.tab]; name != "" {
				tab += " " + name
			}
		}
		row := []string{s.ID, tab}
		if self != "" {
			where := pl.where(self, s.ID)
			if where == "" {
				where = "-"
			}
			row = append(row, where)
		}
		rows = append(rows, append(row, programLabel(s), paneState(s), tildePath(s.Dir)))
	}
	return writeTable(out, rows)
}

// writeTable writes rows with their columns lined up, two spaces apart.
// text/tabwriter does the same, for 8 KB of lex-server.
func writeTable(out io.Writer, rows [][]string) error {
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}
	var text strings.Builder
	for _, row := range rows {
		for i, cell := range row {
			text.WriteString(cell)
			if i < len(row)-1 {
				text.WriteString(strings.Repeat(" ", widths[i]-utf8.RuneCountInString(cell)+2))
			}
		}
		text.WriteByte('\n')
	}
	_, err := io.WriteString(out, text.String())
	return err
}

// paneState describes what a pane's program does, for list.
func paneState(s rex.SessionInfo) string {
	var st []string
	switch {
	case s.Exited:
		st = append(st, fmt.Sprintf("exited %d", s.ExitCode))
	case s.Idle:
		st = append(st, "idle")
	default:
		st = append(st, "running")
		if s.Status != nil {
			st = append(st, s.Status.State)
		}
	}
	if s.Alternate {
		st = append(st, "fullscreen")
	}
	return strings.Join(st, ",")
}

func cliSend(c *rex.Client, args []string, out io.Writer) error {
	flags, rest, err := cliArgs(args, []string{"enter", "paste", "answer"}, nil)
	if err != nil {
		return err
	}
	if len(rest) == 0 {
		return errors.New("which pane? (lex send <pane> [text…])")
	}
	ref, err := targetRef(c, rest[0])
	if err != nil {
		return err
	}
	var text []byte
	if len(rest) > 1 {
		text = []byte(strings.Join(rest[1:], " "))
	} else if text, err = io.ReadAll(os.Stdin); err != nil {
		return err
	} else if flags["enter"] != "" {
		// The newline that ends what echo or a heredoc gives would be
		// an Enter before --enter's.
		text = trimNewline(text)
	}
	o := rex.SendOptions{Paste: flags["paste"] != "", Enter: flags["enter"] != "", Answer: flags["answer"] != ""}
	if len(text) == 0 && !o.Enter {
		return nil
	}
	return typed("send", c.SendWith(ref, text, o))
}

// trimNewline returns text without the one newline that ends it, if any.
func trimNewline(text []byte) []byte {
	if n := len(text); n > 0 && text[n-1] == '\n' {
		text = text[:n-1]
		if n := len(text); n > 0 && text[n-1] == '\r' {
			text = text[:n-1]
		}
	}
	return text
}

func cliSendKey(c *rex.Client, args []string, out io.Writer) error {
	flags, rest, err := cliArgs(args, []string{"answer"}, nil)
	if err != nil {
		return err
	}
	if len(rest) < 2 {
		return errors.New("which pane and keys? (lex send-key <pane> <key>…)")
	}
	ref, err := targetRef(c, rest[0])
	if err != nil {
		return err
	}
	var keys []byte
	for _, k := range rest[1:] {
		b, err := rex.KeyBytes(k)
		if err != nil {
			return err
		}
		keys = append(keys, b...)
	}
	return typed("send-key", c.SendWith(ref, keys, rex.SendOptions{Keys: true, Answer: flags["answer"] != ""}))
}

func cliCapture(c *rex.Client, args []string, out io.Writer) error {
	flags, rest, err := cliArgs(args, []string{"all", "json"}, []string{"lines"})
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return errors.New("which pane? (lex capture <pane>)")
	}
	ref, err := paneRef(c, rest[0])
	if err != nil {
		return err
	}
	lines := 0
	if v, ok := flags["lines"]; ok {
		if lines, err = strconv.Atoi(v); err != nil || lines <= 0 {
			return fmt.Errorf("--lines takes a number above 0, not %q", v)
		}
	}
	cp, err := c.Capture(ref, lines, flags["all"] != "")
	if err != nil {
		return err
	}
	if flags["json"] != "" {
		e := json.NewEncoder(out)
		e.SetIndent("", "  ")
		return e.Encode(cp)
	}
	_, err = io.WriteString(out, cp.Text)
	return err
}
