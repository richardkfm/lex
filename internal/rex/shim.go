package rex

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// The shells of Lex's panes find Lex's command line as "lex" on their
// PATH: a script in the server's directory that runs Lex, which the server
// writes as it starts and puts first on its sessions' PATH. Outside Lex's
// panes nothing changes: on Linux, /usr/bin/lex stays flex's.

// CLIEnv is set by the "lex" command for Lex, which then runs only as the
// command line (internal/cli) and never opens a window: "lex" alone, or
// with a word it does not know, prints the usage.
const CLIEnv = "LEX_CLI"

// shimDir is the directory of the "lex" command of the sessions' shells.
func shimDir() string { return filepath.Join(Dir(), "bin") }

// writeShim writes the "lex" command that runs bin into dir, unless it is
// there already as it would write it.
func writeShim(dir, bin string) error {
	if bin == "" {
		return errors.New("rex: no executable for the lex command")
	}
	name, body, mode := shimScript(bin)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	if b, err := os.ReadFile(path); err == nil && string(b) == body {
		return nil
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(body), mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// shimScript returns the name, the text and the mode of the "lex" command
// that runs bin. On Windows it is a batch file: Lex.exe is a program of the
// GUI subsystem, which shells do not wait for, and start /wait makes them.
func shimScript(bin string) (name, body string, mode os.FileMode) {
	if runtime.GOOS == "windows" {
		return "lex.cmd", "@echo off\r\n" +
			"rem Lex's command line, for the shells of Lex's panes.\r\n" +
			"setlocal\r\n" +
			"set " + CLIEnv + "=1\r\n" +
			"start \"\" /b /wait \"" + bin + "\" %*\r\n" +
			"exit /b %errorlevel%\r\n", 0o644
	}
	return "lex", "#!/bin/sh\n" +
		"# Lex's command line, for the shells of Lex's panes.\n" +
		CLIEnv + "=1\n" +
		"export " + CLIEnv + "\n" +
		"exec " + shQuote(bin) + " \"$@\"\n", 0o755
}

// shQuote quotes s for sh.
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// withShimPath returns env with the "lex" command's directory first on its
// PATH.
func withShimPath(env []string, dir string) []string {
	sep := string(os.PathListSeparator)
	for i, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		if k == "PATH" || runtime.GOOS == "windows" && strings.EqualFold(k, "PATH") {
			if v == "" {
				env[i] = k + "=" + dir
			} else {
				env[i] = k + "=" + dir + sep + v
			}
			return env
		}
	}
	return append(env, "PATH="+dir)
}
