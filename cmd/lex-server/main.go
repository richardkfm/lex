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
package main

import (
	"fmt"
	"log"
	"os"

	"lex/internal/rex"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-server":
			log.SetPrefix("[server] ")
			if err := rex.Serve(); err != nil {
				log.Fatal(err)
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
	fmt.Fprintln(os.Stderr, "usage: lex-server -server | bridge")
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
