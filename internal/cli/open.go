package cli

// lex split, new, close and focus: a pane is a session of the server with
// a place, which the app shows there as it learns of it, at once or when a
// window opens (App.adopt).

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"lex/internal/rex"
)

// self is the session of the pane the command runs in, or "".
func self() string { return os.Getenv("LEX_SESSION") }

// cutCommand splits arguments at the "--" before the command to run.
func cutCommand(args []string) (own, command []string) {
	if i := slices.Index(args, "--"); i >= 0 {
		return args[:i], args[i+1:]
	}
	return args, nil
}

// paneCommand is the command a new pane runs: as given, or a line of
// shell when it is one argument that is no program's name.
func paneCommand(command []string) ([]string, error) {
	if len(command) == 0 {
		return nil, nil
	}
	if _, err := exec.LookPath(command[0]); err != nil && len(command) == 1 && strings.ContainsAny(command[0], " \t\n;&|<>$`") {
		if sh, err := exec.LookPath("sh"); err == nil {
			return []string{sh, "-c", command[0]}, nil
		}
		return nil, errors.New("there is no sh to run this line: give the command and its arguments one by one")
	}
	// Found here: the server's PATH may be another, as the one ssh gives.
	path, err := exec.LookPath(command[0])
	if err != nil {
		return nil, err
	}
	if path, err = filepath.Abs(path); err != nil {
		return nil, err
	}
	return append([]string{path}, command[1:]...), nil
}

// open makes the session of a new pane and prints its ID.
func open(c *rex.Client, place *rex.Place, flags map[string]string, command []string, out io.Writer) error {
	command, err := paneCommand(command)
	if err != nil {
		return err
	}
	dir, err := filepath.Abs(flags["dir"]) // the current one, without --dir
	if err != nil {
		return err
	}
	if st, err := os.Stat(dir); err != nil {
		return err
	} else if !st.IsDir() {
		return fmt.Errorf("%s is no directory", dir)
	}
	place.By = self()
	o := rex.CreateOptions{Command: command, Dir: dir, Place: place, Cols: 100, Rows: 30}
	if p := os.Getenv("PATH"); p != "" && command != nil {
		o.Env = []string{"PATH=" + p}
	}
	// Until a window shows it, it is as large as the one next to it.
	if sessions, err := c.List(); err == nil {
		for _, s := range sessions {
			if s.ID == place.Beside && s.Cols > 0 {
				o.Cols, o.Rows = max(s.Cols, 80), max(s.Rows, 24)
			}
		}
	}
	in, err := c.Create(o)
	if err != nil {
		return err
	}
	if in.Place == nil {
		c.Kill(in.ID)
		return errors.New("the session server is of an older Lex: quit Lex, end all sessions and open it again")
	}
	if flags["focus"] != "" {
		if err := c.Focus(in.ID); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintln(out, in.ID)
	return err
}

func cliSplit(c *rex.Client, args []string, out io.Writer) error {
	args, command := cutCommand(args)
	flags, rest, err := cliArgs(args, []string{"focus"}, []string{"pane", "dir"})
	if err != nil {
		return err
	}
	place := &rex.Place{}
	switch {
	case len(rest) == 0, len(rest) == 1 && rest[0] == "right":
	case len(rest) == 1 && rest[0] == "down":
		place.Down = true
	default:
		return fmt.Errorf("split takes right or down, and a command after --: not %q", strings.Join(rest, " "))
	}
	ref := flags["pane"]
	if ref == "" {
		if ref = "."; self() == "" {
			return errors.New("next to which pane? (lex split --pane <pane>)")
		}
	}
	if place.Beside, err = paneRef(c, ref); err != nil {
		return err
	}
	return open(c, place, flags, command, out)
}

func cliNew(c *rex.Client, args []string, out io.Writer) error {
	args, command := cutCommand(args)
	flags, rest, err := cliArgs(args, []string{"focus"}, []string{"name", "dir"})
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return fmt.Errorf("new takes a command after --: not %q", strings.Join(rest, " "))
	}
	return open(c, &rex.Place{Tab: true, Beside: self(), Name: flags["name"]}, flags, command, out)
}

// onePane is the pane that close and focus name, as find has it.
func onePane(c *rex.Client, name string, find func(*rex.Client, string) (string, error), args, bools []string) (sid string, flags map[string]string, err error) {
	flags, rest, err := cliArgs(args, bools, nil)
	if err != nil {
		return "", nil, err
	}
	if len(rest) != 1 {
		return "", nil, fmt.Errorf("which pane? (lex %s <pane>)", name)
	}
	sid, err = find(c, rest[0])
	return sid, flags, err
}

func cliClose(c *rex.Client, args []string, out io.Writer) error {
	sid, flags, err := onePane(c, "close", targetRef, args, []string{"force"})
	if err != nil {
		return err
	}
	return c.CloseSession(sid, flags["force"] != "")
}

func cliFocus(c *rex.Client, args []string, out io.Writer) error {
	sid, _, err := onePane(c, "focus", paneRef, args, nil)
	if err != nil {
		return err
	}
	return c.Focus(sid)
}
