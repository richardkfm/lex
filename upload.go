package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"lex/internal/rex"
)

// Files dropped or pasted on a remote pane, and pasted images, go to its
// machine first (rex.Client.Upload): the program gets their paths there,
// as one on this computer gets those here.

// upload is files on their way to a pane's machine.
type upload struct {
	// what names them; sent and total are bytes.
	what        string
	sent, total int64
	cancel      context.CancelFunc
}

// uploadItem is a file to send: one of this computer, or data with a name.
type uploadItem struct {
	name string
	path string
	data []byte
}

// takePaste takes a paste into a remote pane of what its program could not
// reach: files, or an image without text.
func (a *App) takePaste(p *Pane, d transfer.Data) bool {
	if files, err := d.Files(); err == nil && len(files) > 0 {
		return a.takeDrop(p, files)
	}
	formats := d.Formats()
	if slices.Contains(formats, transfer.Text) || !slices.Contains(formats, transfer.PNG) {
		return false
	}
	png, err := d.Read(transfer.PNG)
	if err != nil || len(png) == 0 {
		return false
	}
	name := "pasted-" + time.Now().Format("20060102-150405") + ".png"
	a.upload(p, name, []uploadItem{{name: name, data: png}})
	return true
}

// takeDrop takes files dropped on a remote pane.
func (a *App) takeDrop(p *Pane, paths []string) bool {
	if len(paths) == 0 {
		return false
	}
	var items []uploadItem
	for _, path := range paths {
		items = append(items, uploadItem{name: filepath.Base(path), path: path})
	}
	what := items[0].name
	if len(items) > 1 {
		what = fmt.Sprintf("%d files", len(items))
	}
	a.upload(p, what, items)
	return true
}

// upload sends files to a pane's machine, then pastes their paths there.
func (a *App) upload(p *Pane, what string, items []uploadItem) {
	failed := func(err error) {
		a.err = "Lex could not send " + what + " to " + hostLabel(p.host) + ": " + uploadError(p.host, err)
		a.touch()
	}
	hc := a.hosts[p.host]
	if hc == nil || !hc.usable() || p.pending {
		failed(rex.ErrOffline)
		return
	}
	c := hc.client
	ctx, cancel := context.WithCancel(context.Background())
	u := &upload{what: what, cancel: cancel}
	p.uploads = append(p.uploads, u)
	a.touch()
	go func() {
		defer cancel()
		paths, err := sendFiles(ctx, c, items, func(sent, total int64) {
			a.update(func() { u.sent, u.total = sent, total })
		})
		a.update(func() {
			p.uploads = slices.DeleteFunc(p.uploads, func(o *upload) bool { return o == u })
			switch {
			case p.closed || errors.Is(err, context.Canceled):
			case err != nil:
				failed(err)
			case p.term != nil:
				for i, path := range paths {
					paths[i] = quotePath(path)
				}
				p.term.Paste(strings.Join(paths, " "))
			}
		})
	}()
}

// sendFiles sends files to a client's machine, one after the other, and
// returns their paths there. It tells how far it is ten times a second at
// most.
func sendFiles(ctx context.Context, c *rex.Client, items []uploadItem, progress func(sent, total int64)) ([]string, error) {
	// All are looked at first, so that nothing goes when one can't.
	var total int64
	sizes := make([]int64, len(items))
	for i, it := range items {
		sizes[i] = int64(len(it.data))
		if it.path != "" {
			info, err := os.Stat(it.path)
			if err != nil {
				return nil, err
			}
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("%s is not a file; send a folder as an archive", it.name)
			}
			sizes[i] = info.Size()
		}
		total += sizes[i]
	}
	progress(0, total)
	var before int64
	told := time.Now()
	send := func(it uploadItem, size int64) (string, error) {
		var r io.Reader = bytes.NewReader(it.data)
		if it.path != "" {
			f, err := os.Open(it.path)
			if err != nil {
				return "", err
			}
			defer f.Close()
			r = f
		}
		return c.Upload(ctx, it.name, size, r, func(sent int64) {
			if time.Since(told) > 100*time.Millisecond {
				told = time.Now()
				progress(before+sent, total)
			}
		})
	}
	var paths []string
	for i, it := range items {
		path, err := send(it, sizes[i])
		if err != nil {
			return nil, err
		}
		before += sizes[i]
		paths = append(paths, path)
	}
	return paths, nil
}

// uploadError says why files could not be sent.
func uploadError(host string, err error) string {
	switch {
	case errors.Is(err, rex.ErrNoUpload):
		return "its session server is of an older Lex. End all sessions on " + hostLabel(host) + " to restart it."
	case errors.Is(err, rex.ErrOffline):
		return "it is offline."
	case errors.Is(err, rex.ErrLost):
		return "the link was lost."
	}
	return err.Error()
}

// quotePath quotes a path for a POSIX shell with backslashes, as programs
// that take dropped files expect; the server leaves no control characters
// in it.
func quotePath(path string) string {
	var b strings.Builder
	for _, r := range path {
		if strings.ContainsRune("\\ ()[]{}<>\"'`!#$&;|*?~", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// uploadText says how an upload goes.
func uploadText(u *upload) string {
	text := "Sending " + shorten(u.what, 40)
	if u.total > 0 {
		text += fmt.Sprintf(" · %d%%", u.sent*100/u.total)
	}
	return text
}

// uploadBar shows the files on their way to a pane's machine.
func (a *App) uploadBar(p *Pane) {
	ui.Show(func() bool { a.watch(); return len(p.uploads) > 0 }, func() {
		ui.Column().Style(s.Position(s.Absolute), s.Bottom(10), s.Right(12), s.ZIndex(1), s.MaxWidth(s.Percent(94)),
			s.Gap(6), s.Align(s.End)).Children(func() {
			ui.For(func() []*upload { a.watch(); return slices.Clone(p.uploads) }, func(u *upload) *upload { return u }, func(u *upload) {
				ui.Row().Style(s.Height(30), s.Padding(0, 4, 0, 12), s.Gap(6), s.Align(s.Center), s.Radius(6), s.BorderWidth(1),
					s.MaxWidth(s.Percent(100)), s.Dynamic(func() s.Attr {
						k := a.k()
						return s.Of(s.Background(k.panel), s.BorderColor(k.panelBorder), s.Shadow(s.BoxShadow{Y: 6, Blur: 18, Spread: -4, Color: k.shadow}))
					})).Children(func() {
					ui.Text(func() string { a.watch(); return uploadText(u) }).Style(s.FontSize(12), s.SingleLine(true), s.MinWidth(0),
						s.TextColor(func() s.Color { return a.k().text }))
					a.iconButton("window-close", "Cancel Sending", 22, 13).Tooltip("Cancel").OnClick(u.cancel)
				})
			})
		})
	})
}
