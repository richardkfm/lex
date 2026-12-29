package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lex/internal/rex"
)

// hostChip shows the machine the active tab's sessions run on; a click
// shows more of it, and of its session server.
func (a *App) hostChip() {
	a.init()
	host := func() (name, model, glyph string) {
		a.watch()
		if t := a.tab(); t != nil && t.Host != "" {
			word, _, ok := a.hostState(t.Host)
			model = word
			if hc := a.hosts[t.Host]; ok && hc != nil {
				model = hc.hello.Host.OS
			}
			return hostLabel(t.Host), model, "network-workgroup"
		}
		h := a.hello.Host
		name, model = h.Name, h.Model
		if name == "" {
			name, _ = os.Hostname()
			name = strings.TrimSuffix(name, ".local")
		}
		glyph = "computer"
		if h.Portable || strings.Contains(model, "MacBook") {
			glyph = "computer-laptop"
		}
		return
	}
	chip := ui.Row().Style(s.Gap(9), s.Padding(3, 8, 3, 6), s.Radius(buttonR), s.Align(s.Center), s.Cursor(s.CursorPointer),
		s.MaxWidth(190), s.NoShrink(true), s.Dynamic(func() s.Attr {
			k := a.k()
			if a.hostOpen.Get() {
				return s.Background(k.hover)
			}
			return s.Hover(s.Background(k.hover))
		})).Role(ui.RoleButton).Label(func() string {
		name, _, _ := host()
		if n := a.blockedOn(a.shownHost()); n > 0 {
			name += ", " + waitingFor(n)
		}
		return "Host " + name
	})
	chip.OnClick(func() { a.hostOpen.Set(!a.hostOpen.Peek()) })
	chip.Children(func() {
		ui.Icon(func() *ui.SVG { _, _, glyph := host(); return icon(glyph) }).Style(s.Width(18), s.Height(18),
			a.mutedColor())
		ui.Column().Style(s.MinWidth(0)).Children(func() {
			ui.Text(func() string { name, _, _ := host(); return name }).Style(s.FontSize(13.5), s.FontWeight(700),
				s.TextColor(func() s.Color { return a.k().text.Alpha(0.85) }), s.SingleLine(true))
			ui.Show(func() bool { _, model, _ := host(); return model != "" }, func() {
				ui.Text(func() string { _, model, _ := host(); return model }).Style(s.FontSize(11.5),
					a.faintColor(), s.SingleLine(true))
			})
		})
		type mark struct{ blocked, dark bool }
		ui.DynamicOn(func() mark { a.watch(); return mark{a.blockedOn(a.shownHost()) > 0, a.dark()} }, func(m mark) {
			if m.blocked {
				statusMark(colorsFor(m.dark), statusBlocked)
			}
		})
	})
	ui.PopoverBase(chip, a.hostOpen, func(panel ui.Element) {
		panel.Style(s.Margin(8, 0, 0, 0), s.Width(300), s.Radius(8), s.BorderWidth(1), s.Overflow(s.Clip),
			a.panelFace(12, 32, 0))
		name := ui.Untrack(func() string { n, _, _ := host(); return n })
		glyph := ui.Untrack(func() string { _, _, g := host(); return g })
		popoverScroll(12, func() { a.hostPanel(name, glyph) })
	})
	a.onPopoverClose(a.hostOpen, func() {})
}

// hostPanel tells of the machine and of the session server, as they are
// when it opens: of the active tab's host, when it runs on another.
func (a *App) hostPanel(name, glyph string) {
	if t := a.tab(); t != nil && t.Host != "" {
		a.remotePanel(t.Host)
		return
	}
	k := ui.Untrack(a.k)
	h := a.hello.Host
	hostHead(k, glyph, name, k.busy, thisMachine()+" · connected")
	ui.Divider()
	ui.Column().Style(s.Gap(7)).Children(func() { hostRows(k, h) })
	ui.Divider()
	sessions, running := 0, 0
	for _, t := range a.tabs {
		if t.Host != "" {
			continue
		}
		for _, p := range t.panes() {
			sessions++
			if !p.info.Idle && p.info.Program != "" {
				running++
			}
		}
	}
	ui.Column().Style(s.Gap(7)).Children(func() {
		infoRow(k, "Server", fmt.Sprintf("pid %d · up %s", a.hello.PID, roundDur(time.Since(a.hello.Started))))
		infoRow(k, "Sessions", fmt.Sprintf("%d open, %d running a program", sessions, running))
		infoRow(k, "Agents", a.agentsLine(""))
	})
	ui.Text("Sessions live in the server: quit Lex and they keep running, and come back as they were when it opens again.").
		Style(s.FontSize(11.5), s.TextColor(k.textFaint), s.LineHeight(1.35))
}

// hostHead heads the popover of a machine: its glyph on a tile, its name,
// and a line on how it is reached, after a dot of a color.
func hostHead(k *colors, glyph, name string, dot s.Color, line string) {
	ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(38), s.Height(38), s.Radius(6), s.Background(k.tile), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(icon(glyph)).Style(s.Width(22), s.Height(22), s.TextColor(k.tileFg))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(name).Style(s.FontSize(14), s.FontWeight(700), s.TextColor(k.text), s.SingleLine(true))
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(dot))
				ui.Text(line).Style(s.FontSize(12), s.TextColor(k.textFaint), s.SingleLine(true))
			})
		})
	})
}

// hostRows are the popover's rows of what a machine is.
func hostRows(k *colors, h rex.HostInfo) {
	infoRow(k, "Model", h.Model)
	infoRow(k, "Chip", h.Chip)
	if h.Memory > 0 {
		infoRow(k, "Memory", fmt.Sprintf("%d GB", h.Memory>>30))
	}
	infoRow(k, "System", h.OS)
	infoRow(k, "User", h.User)
}

// infoRow is a row of the popover, unless there is no value to show.
func infoRow(k *colors, label, value string) {
	if value == "" {
		return
	}
	ui.Row().Style(s.Gap(12)).Children(func() {
		ui.Text(label).Style(s.FontSize(12.5), s.TextColor(k.textFaint), s.Width(78))
		ui.Text(value).Style(s.FontSize(12.5), s.TextColor(k.text), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
	})
}

func roundDur(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// thisMachine names the machine the app runs on, as its system does.
func thisMachine() string {
	switch runtime.GOOS {
	case "darwin":
		return "This Mac"
	case "windows":
		return "This PC"
	}
	return "This computer"
}
