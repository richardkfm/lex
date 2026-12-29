package main

import (
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// debugHook lets a script drive the app while LEX_DEBUG names a
// directory: each line of its file "do" is run, and "shot" captures the
// window into shot.png.
func (a *App) debugHook() {
	dir := os.Getenv("LEX_DEBUG")
	if dir == "" {
		return
	}
	log.SetFlags(log.Ltime | log.Lmicroseconds)
	go func() {
		for range time.Tick(150 * time.Millisecond) {
			req := filepath.Join(dir, "do")
			b, err := os.ReadFile(req)
			if err != nil {
				continue
			}
			os.Remove(req)
			for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
				a.debug(dir, strings.TrimSpace(line))
			}
		}
	}()
}

func (a *App) debug(dir, line string) {
	verb, arg, _ := strings.Cut(line, " ")
	win := a.win
	if win == nil {
		return
	}
	switch verb {
	case "shot":
		time.Sleep(100 * time.Millisecond)
		if png, err := win.CapturePage(); err == nil {
			name := "shot.png"
			if arg != "" {
				name = arg
			}
			os.WriteFile(filepath.Join(dir, name), png, 0o644)
		}
	case "sleep":
		d, _ := time.ParseDuration(arg)
		time.Sleep(d)
	case "type":
		arg = strings.ReplaceAll(arg, `\r`, "\r")
		arg = strings.ReplaceAll(arg, `\e`, "\x1b")
		a.update(func() {
			if t := a.tab(); t != nil && t.Focus != nil && t.Focus.term != nil {
				t.Focus.term.Send([]byte(arg))
			}
		})
	case "size":
		w, h, _ := strings.Cut(arg, " ")
		win.SetSize(atoi(w), atoi(h))
	default:
		for _, cmd := range commands {
			if strings.EqualFold(strings.ReplaceAll(cmd.Title, " ", "-"), verb) {
				a.run(cmd)
			}
		}
		switch verb {
		case "tab":
			a.update(func() { a.selectTab(atoi(arg) - 1) })
		case "focus":
			a.update(func() {
				if t := a.tab(); t != nil {
					if ps, i := t.panes(), atoi(arg)-1; i >= 0 && i < len(ps) {
						t.setFocus(ps[i])
						a.focusReq = t.Focus
					}
				}
			})
		case "name":
			a.update(func() {
				if t := a.tab(); t != nil {
					t.Name = arg
				}
			})
		case "close":
			win.Close()
		case "zoom":
			a.update(func() {
				if win.IsMaximized() {
					win.Unmaximize()
				} else {
					win.Maximize()
				}
			})
		}
	}
}

// atoi is a number of a script's, 0 for anything else.
func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}
