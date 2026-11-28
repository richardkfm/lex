package main

// The commands that address panes, after Rex's: from a shell in a pane, or
// any other on the machine, list the panes, type into one, press keys in
// it, and read what it shows. They talk to the session server, which has
// every pane's terminal, so they work with the window closed too.
//
//	Lex list [--json]
//	Lex send <pane> [--enter] [--paste] [--] [text…]
//	Lex send-key <pane> <key>…
//	Lex capture <pane> [--lines N | --all] [--json]
//
// A pane is its ID as list shows it, or the start of one, or "." for the
// pane the command runs in (LEX_SESSION).

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"lex/internal/rex"
)

// cliCommands are the commands of the command line.
var cliCommands = map[string]func(c *rex.Client, args []string, out io.Writer) error{
	"list":     cliList,
	"send":     cliSend,
	"send-key": cliSendKey,
	"capture":  cliCapture,
}

const cliUsage = `Usage:
  Lex list [--json]                               the panes, with their IDs
  Lex send <pane> [--enter] [--paste] [text…]     type text into a pane (no text: stdin)
  Lex send-key <pane> <key>…                      press keys: Enter, Esc, Tab, Up, C-c, M-x, F5…
  Lex capture <pane> [--lines N | --all] [--json] the text a pane shows

<pane> is an ID from "Lex list", or the start of one, or "." for this pane.
send --enter presses Enter after the text; --paste sends it as a paste, so
that a program as Claude Code or Codex takes its lines as one message.
capture prints the pane's last lines, as many as it is high, or N, or all
of them with the scrollback; a full-screen program's screen has none.
`

// runCLI runs a command of the command line and returns the exit code.
func runCLI(name string, args []string) int {
	cliConsole()
	for _, a := range args {
		if a == "-h" || a == "--help" || a == "-help" {
			fmt.Fprint(os.Stdout, cliUsage)
			return 0
		}
		if a == "--" {
			break
		}
	}
	c, err := rex.Dial()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Lex: no session server runs: open Lex first")
		return 1
	}
	defer c.Close()
	if err := cliCommands[name](c, args, os.Stdout); err != nil {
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

// paneRef returns the pane a command names: "." is the one it runs in.
func paneRef(ref string) (string, error) {
	if ref != "." {
		return ref, nil
	}
	if id := os.Getenv("LEX_SESSION"); id != "" {
		return id, nil
	}
	return "", errors.New(`"." names the pane a command runs in, and this is not one of Lex's`)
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
	tabs := paneTabs(c)
	self := os.Getenv("LEX_SESSION")
	if flags["json"] != "" {
		type pane struct {
			rex.SessionInfo
			Tab  int  `json:"tab,omitempty"`
			Self bool `json:"self,omitempty"`
		}
		panes := make([]pane, len(sessions))
		for i, s := range sessions {
			panes[i] = pane{SessionInfo: s, Tab: tabs[s.ID].index, Self: s.ID == self}
		}
		e := json.NewEncoder(out)
		e.SetIndent("", "  ")
		return e.Encode(panes)
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PANE\tTAB\tPROGRAM\tSTATE\tDIR")
	for _, s := range sessions {
		id := s.ID
		if id == self {
			id += " *"
		}
		tab := "-"
		if t, ok := tabs[s.ID]; ok {
			tab = strconv.Itoa(t.index)
			if t.name != "" {
				tab += " " + t.name
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", id, tab, s.Program, paneState(s), tildePath(s.Dir))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if self != "" {
		fmt.Fprintln(out, "\n* this pane")
	}
	return nil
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
	}
	if s.Alternate {
		st = append(st, "fullscreen")
	}
	return strings.Join(st, ",")
}

type paneTab struct {
	index int // from 1
	name  string
}

// paneTabs returns the tab of each pane, by its session's ID, as the
// layout the app keeps in the server has them.
func paneTabs(c *rex.Client) map[string]paneTab {
	tabs := map[string]paneTab{}
	b, err := c.Layout()
	if err != nil || len(b) == 0 {
		return tabs
	}
	var l savedLayout
	if json.Unmarshal(b, &l) != nil {
		return tabs
	}
	var walk func(n *savedNode, t paneTab)
	walk = func(n *savedNode, t paneTab) {
		if n == nil {
			return
		}
		if n.SID != "" {
			tabs[n.SID] = t
		}
		walk(n.A, t)
		walk(n.B, t)
	}
	for i, t := range l.Tabs {
		walk(t.Root, paneTab{index: i + 1, name: t.Name})
	}
	return tabs
}

func cliSend(c *rex.Client, args []string, out io.Writer) error {
	flags, rest, err := cliArgs(args, []string{"enter", "paste"}, nil)
	if err != nil {
		return err
	}
	if len(rest) == 0 {
		return errors.New("which pane? (Lex send <pane> [text…])")
	}
	ref, err := paneRef(rest[0])
	if err != nil {
		return err
	}
	var text []byte
	if len(rest) > 1 {
		text = []byte(strings.Join(rest[1:], " "))
	} else if text, err = io.ReadAll(os.Stdin); err != nil {
		return err
	}
	if len(text) > 0 {
		if err := c.Send(ref, text, flags["paste"] != ""); err != nil {
			return err
		}
	}
	if flags["enter"] != "" {
		if len(text) > 0 {
			// Programs as Claude Code take input that arrives at once
			// for a paste, and an Enter in it for a new line: press it
			// a moment after, as a key of its own.
			time.Sleep(enterDelay)
		}
		return c.Send(ref, []byte("\r"), false)
	}
	return nil
}

// enterDelay is how long send --enter waits between the text and Enter.
const enterDelay = 150 * time.Millisecond

func cliSendKey(c *rex.Client, args []string, out io.Writer) error {
	_, rest, err := cliArgs(args, nil, nil)
	if err != nil {
		return err
	}
	if len(rest) < 2 {
		return errors.New("which pane and keys? (Lex send-key <pane> <key>…)")
	}
	ref, err := paneRef(rest[0])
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
	return c.Send(ref, keys, false)
}

func cliCapture(c *rex.Client, args []string, out io.Writer) error {
	flags, rest, err := cliArgs(args, []string{"all", "json"}, []string{"lines", "n"})
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return errors.New("which pane? (Lex capture <pane>)")
	}
	ref, err := paneRef(rest[0])
	if err != nil {
		return err
	}
	lines := 0
	if v := flags["lines"] + flags["n"]; v != "" {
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
