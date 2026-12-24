//go:build linux

package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"lex/internal/rex"
)

func TestQuotePath(t *testing.T) {
	if got := quotePath("/home/me/it's (a) $x.png"); got != `/home/me/it\'s\ \(a\)\ \$x.png` {
		t.Errorf("%s", got)
	}
}

// Files dropped on a remote pane, and images pasted there, go to its
// machine, and the shell gets their paths there.
func TestUpload(t *testing.T) {
	a, tt := newRemoteTestApp(t)
	tt.SetFocused(true)
	tt.Frame()
	tab := a.newTab("test-host", "")
	a.touch()
	p := tab.Focus
	waitFor(t, tt, "the remote shell", func() bool { return paneShows(p, testShell.prompt) })
	tt.Advance(time.Second)
	b := p.bounds()
	at := ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}
	sent := filepath.Join(os.Getenv("FAKE_HOME"), ".local/state/lex/uploads")
	arrived := func(pattern string) string {
		files, _ := filepath.Glob(filepath.Join(sent, "*", pattern))
		if len(files) != 1 {
			return ""
		}
		return files[0]
	}

	dir := t.TempDir()
	one, two := filepath.Join(dir, "a file.txt"), filepath.Join(dir, "two.txt")
	os.WriteFile(one, []byte("from here\n"), 0o644)
	os.WriteFile(two, []byte("and this\n"), 0o644)
	// The shell reads what the paths name.
	p.term.Send([]byte("cat "))
	tt.DropFiles(at, one, two)
	waitFor(t, tt, "the path of the dropped files", func() bool { return len(p.uploads) == 0 && strings.Contains(p.term.Text(), "two.txt") })
	p.term.Send([]byte("\r"))
	waitFor(t, tt, "what the files hold", func() bool { return paneShows(p, "from here") && paneShows(p, "and this") })
	if arrived("a file.txt") == "" {
		t.Error("the dropped file is not among the machine's uploads")
	}

	// An image, as of a screenshot.
	var img bytes.Buffer
	png.Encode(&img, tt.Image())
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, img.Bytes()))))
	if err := tt.Focus("Terminal"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyV)
	waitFor(t, tt, "the path of the image", func() bool { return len(p.uploads) == 0 && paneShows(p, "/pasted-") })
	if got, _ := os.ReadFile(arrived("pasted-*.png")); !bytes.Equal(got, img.Bytes()) {
		t.Errorf("%d bytes of the image arrived, of %d", len(got), img.Len())
	}

	// Text is pasted as ever, also with an image beside it.
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, img.Bytes()), transfer.Bytes(transfer.Text, []byte("plain-text")))))
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyV)
	waitFor(t, tt, "the text", func() bool { return paneShows(p, "plain-text") })

	// A folder does not go, and Lex says so.
	tt.DropFiles(at, dir)
	waitFor(t, tt, "why the folder is not sent", func() bool { return strings.Contains(a.err, "is not a file") })
	a.err = ""

	// One canceled leaves nothing, and types nothing.
	big := filepath.Join(dir, "big.bin")
	f, _ := os.Create(big)
	f.Truncate(8 << 30)
	f.Close()
	tt.DropFiles(at, big)
	waitFor(t, tt, "the progress", func() bool { return containsText(tt.Texts(), "Sending big.bin") && arrived("big.bin") != "" })
	if path := os.Getenv("LEX_UPLOAD_SHOT"); path != "" {
		time.Sleep(300 * time.Millisecond)
		tt.Advance(time.Second)
		f, _ := os.Create(path)
		png.Encode(f, tt.Image())
		f.Close()
	}
	if err := tt.Click("Cancel Sending"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "the upload to end", func() bool { return len(p.uploads) == 0 && arrived("big.bin") == "" })
	if a.err != "" || paneShows(p, "big.bin") {
		t.Errorf("after the cancel: error %q", a.err)
	}

	// While the machine is offline, Lex says so.
	t.Setenv("FAKE_SSH_FAIL", "net")
	a.hosts["test-host"].link.Reconnect()
	waitFor(t, tt, "the machine to be offline", func() bool { return !a.hosts["test-host"].usable() })
	a.takeDrop(p, []string{one})
	if !strings.Contains(a.err, "offline") {
		t.Errorf("offline: %q", a.err)
	}
}

func TestUploadError(t *testing.T) {
	if got := uploadError("box", rex.ErrNoUpload); !strings.Contains(got, "End all sessions on box") {
		t.Error(got)
	}
}
