// Command lex-server is Lex's session server without the app: what Lex
// runs on a remote machine, where no window opens.
//
//	lex-server -server    the session server, in the foreground
package main

import (
	"fmt"
	"log"
	"os"

	"lex/internal/rex"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "-server" {
		log.SetPrefix("[server] ")
		if err := rex.Serve(); err != nil {
			log.Fatal(err)
		}
		return
	}
	fmt.Fprintln(os.Stderr, "usage: lex-server -server")
	os.Exit(2)
}
