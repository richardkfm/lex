// Command lex-server is Lex's session server without the app: what Lex
// runs on a remote machine, where no window opens. It binds libghostty-vt
// itself (internal/vt) and links nothing of MyGo's UI, so that it stays
// small; the library is the one next to it, or the one $MYGO_GHOSTTY_VT
// names.
//
//	lex-server -server    the session server, in the foreground
//	lex-server bridge     the app's streams on standard input and output,
//	                      as ssh runs it: each a connection to the server,
//	                      which it starts when none runs
//	lex-server check      loads the library and makes a terminal: what Lex
//	                      runs once it put the server on a machine
//	lex-server try        restores the sessions on standard input for a
//	                      trial: what a running server has another build
//	                      do before that takes its place
//	lex-server list …     the command line of the panes (internal/cli), as
//	                      "lex" in the panes it runs; help prints its usage
package main

import (
	"fmt"
	"log"
	"os"

	"lex/internal/cli"
	"lex/internal/rex"
	"lex/internal/vt"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-server":
			log.SetPrefix("[server] ")
			rex.Upgradable = true
			if err := rex.Serve(); err != nil {
				log.Fatal(err)
			}
			return
		case "check":
			if err := check(); err != nil {
				fmt.Fprintln(os.Stderr, "lex-server:", err)
				os.Exit(1)
			}
			fmt.Println("ok")
			return
		case "try":
			if err := rex.TryHandover(os.Stdin); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "bridge":
			// Standard output carries the streams: what the bridge logs
			// goes to standard error, which ssh hands the app.
			log.SetPrefix("[bridge] ")
			if err := rex.Bridge(stdio{}); err != nil {
				log.Fatal(err)
			}
			return
		}
	}
	if cli.Handles(os.Args[1:]) {
		os.Exit(cli.Main(os.Args[1:]))
	}
	fmt.Fprintln(os.Stderr, "usage: lex-server -server | bridge | check | list | send | send-key | capture")
	os.Exit(2)
}

// stdio is the bridge's connection: standard input and output.
type stdio struct{}

func (stdio) Read(p []byte) (int, error)  { return os.Stdin.Read(p) }
func (stdio) Write(p []byte) (int, error) { return os.Stdout.Write(p) }
func (stdio) Close() error {
	os.Stdin.Close()
	return os.Stdout.Close()
}

// check loads the terminal library next to lex-server and makes a
// terminal of it: it fails as the server would, on a machine whose C
// library is too old for it.
func check() error {
	path, err := vt.Find()
	if err != nil {
		return err
	}
	if err := vt.Load(path); err != nil {
		return err
	}
	t, err := vt.New(80, 24, 0, nil)
	if err != nil {
		return err
	}
	t.Feed([]byte("ok"))
	t.Close()
	return nil
}
