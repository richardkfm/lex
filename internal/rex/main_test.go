//go:build darwin || linux || windows

package rex

import (
	"fmt"
	"os"
	"testing"

	"github.com/egoist/mygo/plugins/terminal"
)

// TestMain points the server at the libghostty-vt MyGo's terminal finds,
// downloading it to the natives cache under go test, as the app does
// before it serves (main.go).
func TestMain(m *testing.M) {
	path, err := terminal.LibraryPath()
	if err != nil {
		fmt.Fprintln(os.Stderr, "rex:", err)
		os.Exit(1)
	}
	LibraryPath = path
	code := m.Run()
	for _, dir := range builtIn {
		os.RemoveAll(dir)
	}
	os.Exit(code)
}

// builtIn are the directories of what tests build once for them all.
var builtIn []string
