package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lex/internal/rex"
)

// settingsButton draws the gear of the title bar, and below it, while it
// is open, the settings panel. Every change shows at once in every pane
// and is kept in settings.json.
func (a *App) settingsButton() {
	a.init()
	c := ui.Current()
	gear := a.iconButton("configure", "Settings", 30, 16).Tooltip(tip("Settings", &cmdSettings))
	gear.Style(s.Dynamic(func() s.Attr {
		if a.settingsOpen.Get() {
			return s.Background(a.k().hover)
		}
		return s.Of()
	}))
	gear.OnClick(func() { a.settingsOpen.Set(!a.settingsOpen.Peek()) })
	ui.PopoverBase(gear, a.settingsOpen, func(panel ui.Element) {
		panel.Style(s.Width(360), s.Radius(8), s.BorderWidth(1), s.Overflow(s.Clip), a.panelFace(12, 32, 0)).Role(ui.RoleDialog).Label("Settings")
		// The panel scrolls in a window too low for all of it.
		ui.ScrollView().Style(s.Padding(14), s.Gap(14), s.MaxHeight(func() s.Length {
			return s.Px(max(c.Size().Get().Height-titleH-24, 200))
		})).Children(a.settingsPanel)
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 8})
	// The focus goes back to the pane the panel took it from.
	ui.Watch(a.settingsOpen.Get, func(open, was bool) {
		if was && !open {
			a.fontOpen = ""
			a.machineDraft = nil
			if t := a.tab(); t != nil {
				a.focusReq = t.Focus
			}
			a.touch()
		}
	})
}

// lineSpacings are the rows' heights the panel offers.
var lineSpacings = []struct {
	label  string
	height float32
}{{"Compact", 1}, {"Normal", 1.1}, {"Relaxed", 1.2}}

// settingsTabs are the panel's sections.
var settingsTabs = []struct{ id, label string }{{"look", "Look"}, {"panes", "Panes"}, {"text", "Text"}, {"machines", "Machines"}, {"general", "General"}}

func (a *App) settingsPanel() {
	// The sections take a row of their own, under the title: five do not
	// fit beside it.
	ui.Column().Style(s.Gap(10)).Children(func() {
		ui.Text("Settings").Style(s.FontSize(14), s.FontWeight(700), a.textColor())
		labels := make([]string, len(settingsTabs))
		for i, t := range settingsTabs {
			labels[i] = t.label
		}
		a.optionRow("Sections", labels, func() int {
			a.watch()
			for i, t := range settingsTabs {
				if t.id == a.settingsTab {
					return i
				}
			}
			return 0
		}, func(i int) {
			a.settingsTab = settingsTabs[i].id
			a.fontOpen = ""
			a.touch()
		}, 26, 12, false)
	})
	ui.DynamicOn(func() string { a.watch(); return a.settingsTab }, func(tab string) {
		switch tab {
		case "panes":
			a.paneSettings()
		case "text":
			a.textSettings()
		case "machines":
			a.machineSettings()
			a.toggleRow("Update servers on other machines", "Without asking first. Their sessions go on either way.",
				func() bool { return prefs.UpdateServers }, func() { a.changeSettings(func(s *settings) { s.UpdateServers = !s.UpdateServers }) })
		case "general":
			a.toggleRow("Notifications", "When an agent needs you or a long command finishes, out of sight",
				func() bool { return !prefs.NoNotify }, func() { a.changeSettings(func(s *settings) { s.NoNotify = !s.NoNotify }) })
			a.separator()
			a.agentSettings()
			a.separator()
			a.about()
		default:
			a.themeSettings()
			a.separator()
			a.backgroundSettings()
			a.separator()
			a.motionSettings()
		}
	})
	a.separator()
	ui.Text("Saved in "+tildePath(settingsPath())).Style(s.FontSize(11), s.SingleLine(true), s.MinWidth(0), a.faintColor())
}

// agentSettings draws the switches of the skills and of
// the Codex instructions, and why Lex could not install or remove one.
func (a *App) agentSettings() {
	where := "~/.claude/skills/lex-panes"
	if dir, err := rex.ClaudeSkillDir(); err == nil {
		where = tildePath(dir)
	}
	a.toggleRow("Claude Code skill", "Teaches Claude Code in your panes to work with the others through lex: send to one, open one, wait for it, as \"have Codex review this in a new pane\" asks. Lex installs it in "+where+", and removes it when off.",
		func() bool { return prefs.AgentSkill }, func() {
			a.changeSettings(func(s *settings) { s.AgentSkill = !s.AgentSkill })
			claudeGuide.switchTo(prefs.AgentSkill, func(msg string) { a.update(func() { a.skillErr = msg }) })
		})
	a.agentGuideError(&a.skillErr)
	a.toggleRow("Skill for other agents", "Teaches OpenCode, Gemini CLI, Copilot CLI and others the same, in ~/.agents/skills/lex-panes, which they share.",
		func() bool { return prefs.SharedSkill }, func() {
			a.changeSettings(func(s *settings) { s.SharedSkill = !s.SharedSkill })
			sharedGuide.switchTo(prefs.SharedSkill, func(msg string) { a.update(func() { a.sharedErr = msg }) })
		})
	a.agentGuideError(&a.sharedErr)
	agents := "~/.codex/AGENTS.md"
	if path, err := rex.CodexAgentsPath(); err == nil {
		agents = tildePath(path)
	}
	a.toggleRow("Codex instructions", "Teaches Codex in your panes the same, in a part of "+agents+" that Lex marks, keeps up to date and removes when off. The rest of the file stays as it is.",
		func() bool { return prefs.CodexAgents }, func() {
			a.changeSettings(func(s *settings) { s.CodexAgents = !s.CodexAgents })
			codexGuide.switchTo(prefs.CodexAgents, func(msg string) { a.update(func() { a.codexErr = msg }) })
		})
	a.agentGuideError(&a.codexErr)
	a.toggleRow("Resume agents after a restart", "Without asking first. When off, each pane has a button for it.",
		func() bool { return prefs.ResumeAgents }, func() { a.changeSettings(func(s *settings) { s.ResumeAgents = !s.ResumeAgents }) })
}

// agentGuideError shows why Lex could not install or remove a guide for
// an agent, while it could not.
func (a *App) agentGuideError(msg *string) {
	ui.Show(func() bool { a.watch(); return *msg != "" }, func() {
		ui.Text(func() string { a.watch(); return *msg }).Style(s.FontSize(11.5), s.TextColor(func() s.Color { return a.k().attention }))
	})
}

// repoURL is where Lex's code, issues and releases are.
const repoURL = "https://github.com/richardkfm/lex"

// about names the app and its version, with a link to its repository.
func (a *App) about() {
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text("Lex").Style(s.FontSize(12.5), s.FontWeight(600), a.textColor())
		ui.Text(versionLabel(rex.AppVersion)).Style(s.FontSize(12), s.Grow(1), s.MinWidth(0), s.SingleLine(true), a.mutedColor())
		ui.Link("GitHub", repoURL).Style(s.FontSize(12), s.NoShrink(true),
			s.TextColor(func() s.Color { return a.k().accent })).Tooltip("github.com/richardkfm/lex")
	})
}

// versionLabel is how the panel shows the app's version: a build from
// source, which no release named, has none.
func versionLabel(v string) string {
	if v == "" || v == "0.0.0" {
		return "development build"
	}
	return "Version " + v
}

// separator is a hairline between the panel's groups.
func (a *App) separator() {
	ui.Box().Style(s.Height(1), s.Background(func() s.Color { return a.k().sep }))
}

// textColor, mutedColor and faintColor color text as the theme does.
func (a *App) textColor() s.Attr  { return s.TextColor(func() s.Color { return a.k().text }) }
func (a *App) mutedColor() s.Attr { return s.TextColor(func() s.Color { return a.k().textMuted }) }
func (a *App) faintColor() s.Attr { return s.TextColor(func() s.Color { return a.k().textFaint }) }

// panelFace is the face of a panel over the window: the theme's, its rim's
// color, and a shadow y down, blurred and spread so much.
func (a *App) panelFace(y, blur, spread float32) s.Attr {
	return s.Dynamic(func() s.Attr {
		k := a.k()
		return s.Of(s.Background(k.panel), s.BorderColor(k.panelBorder), s.Shadow(s.BoxShadow{Y: y, Blur: blur, Spread: spread, Color: k.shadow}))
	})
}

// themeSettings draws the themes, three to a row, and the choice to
// follow the system's appearance with a dark and a light one.
func (a *App) themeSettings() {
	ui.Column().Style(s.Gap(8)).Children(func() {
		ui.Text("Theme").Style(s.FontSize(12.5), a.textColor())
		for row := 0; row < len(themes); row += 3 {
			ui.Row().Style(s.Gap(8)).Role(ui.RoleRadioGroup).Label("Theme").Children(func() {
				for _, t := range themes[row:min(row+3, len(themes))] {
					a.themeCard(t)
				}
			})
		}
		ui.Text(func() string {
			a.watch()
			dark := a.dark()
			shown := prefs.themeFor(dark)
			if !prefs.FollowSystem {
				return shown.mood
			}
			side := map[bool]string{true: "dark", false: "light"}
			return fmt.Sprintf("The system is %s now, so %s; %s while it is %s. A theme you click takes its side.",
				side[dark], shown.name, prefs.themeFor(!dark).name, side[!dark])
		}).Style(s.FontSize(11.5), a.faintColor())
	})
	a.toggleRow("Match system appearance", "A dark theme while the system is dark, a light one while it is light",
		func() bool { return prefs.FollowSystem }, func() { a.toggleFollowSystem(a.dark()) })
}

// themeCard draws a theme's card: a little window in its colors over its
// name, in the selection while it is the theme shown.
func (a *App) themeCard(t *theme) {
	tk := themeColors[t.id]
	on := func() bool { a.watch(); return prefs.themeFor(a.dark()) == t }
	// Following the system, the theme of the other side is marked too, in
	// a dashed rim.
	paired := func() bool { a.watch(); return prefs.FollowSystem && !on() && prefs.themeFor(!a.dark()) == t }
	card := ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Radius(8), s.Overflow(s.Clip), s.Cursor(s.CursorPointer),
		s.BorderWidth(1), buttonFade, s.Dynamic(func() s.Attr {
			k := a.k()
			switch {
			case on():
				return s.Of(s.BorderColor(k.selEdge), s.Background(k.selFill))
			case paired():
				return s.Of(s.BorderColor(k.selEdge), s.BorderStyle(s.Dashed))
			}
			return s.Of(s.BorderColor(k.sep), s.Hover(s.BorderColor(k.cardBorderFocused), s.Background(k.hover)))
		})).Role(ui.RoleRadio).Label(t.name).Checked(on)
	card.OnClick(func() {
		if !on() {
			a.pickTheme(t)
		}
	})
	card.Children(func() {
		ui.Box().Style(s.Height(46)).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, tk.bg, 0)
			in := ui.Rect{X: r.X + 6, Y: r.Y + 6, W: r.W - 12, H: r.H - 12}
			p.Fill(in, tk.cardBorderFocused, 4)
			p.Fill(ui.Rect{X: in.X + 1, Y: in.Y + 1, W: in.W - 2, H: in.H - 2}, tk.card, 3)
			x, w := in.X+7, in.W-14
			for i, bar := range []struct {
				c s.Color
				w float32
			}{{tk.accent, 0.7}, {s.Hex(t.second), 0.46}, {tk.text.Alpha(0.45), 0.84}} {
				p.Fill(ui.Rect{X: x, Y: in.Y + 6 + float32(i)*7, W: w * bar.w, H: 3}, bar.c, 1.5)
			}
		})
		ui.Row().Style(s.Padding(6, 8), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(t.name).Style(s.FontSize(12), s.SingleLine(true), s.Grow(1), s.MinWidth(0), a.textColor(),
				s.FontWeight(func() s.Weight {
					if on() {
						return s.Semibold
					}
					return s.Regular
				}))
			ui.Show(on, func() {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.NoShrink(true), s.Background(func() s.Color { return a.k().accent }))
			})
		})
	})
}

// backgroundSettings draws the background: none, Lex's patterns or the
// user's own picture, as thumbnails, the button choosing a picture, and
// while there is a background, the panes' opacity over it, how dim and
// how blurred it is, and for a picture, its fit.
func (a *App) backgroundSettings() {
	ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Text("Background").Style(s.FontSize(12.5), s.Grow(1), a.textColor())
		a.textButton("Choose Image…").OnClick(a.chooseBackground)
	})
	type thumb struct{ id, name, value string }
	ui.Row().Style(s.Gap(6), s.Wrap(true)).Role(ui.RoleRadioGroup).Label("Background").Children(func() {
		ui.For(func() []thumb {
			a.watch()
			list := []thumb{{"none", "None", ""}}
			for _, p := range patterns {
				list = append(list, thumb{p.id, p.name, patternPrefix + p.id})
			}
			if own := prefs.CustomBackground; own != "" {
				list = append(list, thumb{"own:" + own, filepath.Base(own), own})
			}
			return list
		}, func(t thumb) string { return t.id }, func(t thumb) {
			pic := func() *ui.Bitmap {
				if t.id == "none" {
					return nil
				}
				if p, ok := patternOf(t.value); ok {
					return a.patternThumb(p)
				}
				return a.customThumb(t.value)
			}
			a.bgThumb(t.id, t.name, pic, func() bool { a.watch(); return prefs.Background == t.value }).
				OnClick(func() { a.setBackground(t.value) })
		})
	})
	// What the background is: a pattern, a picture and its fit, or none.
	ui.DynamicOn(func() string {
		a.watch()
		if _, ok := patternOf(prefs.Background); ok || prefs.Background == "" {
			return prefs.Background
		}
		return "file"
	}, func(kind string) {
		switch pat, isPattern := patternOf(kind); {
		case kind == "":
			ui.Text("A pattern of Lex's, or an image of yours, behind the title bar and the panes, which turn translucent over it.").
				Style(s.FontSize(11.5), a.faintColor())
		case isPattern:
			ui.Text(pat.name+", drawn by Lex").Style(s.FontSize(11.5), a.faintColor())
		default:
			a.pictureSettings()
		}
	})
	ui.Show(func() bool { a.watch(); return prefs.Background != "" }, func() {
		a.sliderRow("Pane opacity", func() string { return fmt.Sprintf("%.0f %%", prefs.paneOpacity()*100) },
			func() string { return "How much the panes hide the image" },
			prefs.paneOpacity, func(v float32) { a.changeLook(func(s *settings) { s.PaneOpacity = v }) }, 0.3, 1)
		dark := func() bool { a.watch(); return a.dark() }
		a.sliderRow(func() string {
			if dark() {
				return "Dim image"
			}
			return "Fade image"
		}, func() string { return fmt.Sprintf("%.0f %%", prefs.backgroundDim()*100) },
			func() string {
				if dark() {
					return "Darkens the image, so that text stays readable"
				}
				return "Lightens the image toward the theme"
			},
			prefs.backgroundDim, func(v float32) { a.changeLook(func(s *settings) { s.BackgroundDim = v }) }, 0, 0.8)
		a.sliderRow("Blur", func() string { return fmt.Sprintf("%d px", prefs.backgroundBlur()) },
			func() string { return "Softens a busy image" },
			func() float32 { return float32(prefs.backgroundBlur()) },
			func(v float32) { a.changeLook(func(s *settings) { s.BackgroundBlur = float32(int(v + 0.5)) }) }, 0, 24)
	})
}

// pictureSettings tells of the user's picture, and offers its fits.
func (a *App) pictureSettings() {
	ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Text(func() string { a.watch(); return filepath.Base(prefs.Background) }).
			Style(s.FontSize(11.5), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), a.textColor()).
			Tooltip(func() string { a.watch(); return prefs.Background })
		ui.Text(func() string {
			a.watch()
			switch bg := a.background(); {
			case bg == nil:
				return "Loading…"
			case bg.err != "":
				return bg.err
			default:
				return fmt.Sprintf("%d × %d", bg.w, bg.h)
			}
		}).Style(s.FontSize(11.5), s.NoShrink(true), s.TextColor(func() s.Color {
			k := a.k()
			if bg := a.background(); bg != nil && bg.err != "" {
				return k.danger
			}
			return k.textFaint
		}))
	})
	fits := []string{"fill", "fit", "tile", "center"}
	a.segmented("Fit", []string{"Fill", "Fit", "Tile", "Center"}, func() int {
		a.watch()
		for i, f := range fits {
			if prefs.BackgroundFit == f {
				return i
			}
		}
		return 0
	}, func(i int) { a.changeLook(func(s *settings) { s.BackgroundFit = fits[i] }) })
}

// motionSettings draws the switch of the window's animations, off unless
// asked for: panes and tabs moving into place.
func (a *App) motionSettings() {
	c := ui.Current()
	ui.Text("Motion").Style(s.FontSize(12.5), a.textColor())
	a.toggleRow("Animate panes and tabs", "Panes glide into place as they split, close and zoom, and tabs slide in and out",
		func() bool { return prefs.Animate }, func() { a.changeLook(func(s *settings) { s.Animate = !s.Animate }) })
	a.toggleRow("Scenes in theme colors", "Animation panes paint their places in the colors of the theme. Off, each keeps its own.",
		func() bool { return !prefs.NaturalScenes }, func() { a.changeLook(func(s *settings) { s.NaturalScenes = !s.NaturalScenes }) })
	ui.Show(func() bool { a.watch(); return prefs.Animate && c.Preferences().ReduceMotion }, func() {
		ui.Text("The system asks for less motion, so Lex keeps still: what comes and goes fades.").
			Style(s.FontSize(11.5), a.faintColor())
	})
}

// paneSettings draws the pane tints: the switch of them all, how
// strongly they show, and the switch of each kind, in its color.
func (a *App) paneSettings() {
	a.toggleRow("Tint panes by program", "Color panes by what runs in them, as a remote or a root shell. Off, every pane looks the same.",
		func() bool { return !prefs.NoPaneTints }, func() { a.changeLook(func(s *settings) { s.NoPaneTints = !s.NoPaneTints }) })
	on := func() bool { a.watch(); return !prefs.NoPaneTints }
	// The choices keep their places, faded, while tints are off.
	body := ui.Column().Style(s.Gap(14), s.Opacity(func() float64 {
		if on() {
			return 1
		}
		return 0.45
	}))
	body.Children(func() {
		labels := make([]string, len(tintStrengths))
		for i, t := range tintStrengths {
			labels[i] = t.label
		}
		at := func() int {
			a.watch()
			for i, t := range tintStrengths {
				if t.id == prefs.paneTintStrength() {
					return i
				}
			}
			return 0
		}
		a.segmented("Strength", labels, at, func(i int) {
			if on() {
				a.changeLook(func(s *settings) { s.PaneTint = tintStrengths[i].id })
			}
		})
		ui.Text(func() string { return tintStrengths[at()].hint }).Style(s.FontSize(11.5), s.Margin(-8, 0, 0, 0), a.faintColor())
		for _, tk := range tintKinds {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(10), s.Height(10), s.Radius(5), s.NoShrink(true),
					s.Background(func() s.Color { return tintColor(a.k(), tk.id) }))
				ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					a.toggleRow(tk.label, tk.hint, func() bool { return prefs.tintOn(tk.id) }, func() {
						if on() {
							a.changeLook(func(s *settings) { s.toggleTint(tk.id) })
						}
					})
				})
			})
		}
		ui.Text("A pane takes its tint while the program runs, and loses it once the program ends. The colors are the theme's.").
			Style(s.FontSize(11.5), a.faintColor())
	})
}

// textSettings draws the fonts, the text's size, the rows' height, the
// cursor and the ligatures.
func (a *App) textSettings() {
	a.fontPicker("term", "Terminal font")
	a.fontPicker("ui", "Interface font")

	// Text size: smaller, the size, bigger, and back to the default.
	a.settingRow("Text size", func() {
		a.iconButton("list-remove", "Smaller Text", 26, 16).Tooltip(tip("Smaller Text", &cmdSmaller)).
			OnClick(func() { a.setFontSize(prefs.FontSize - 1) })
		ui.Text(func() string { a.watch(); return fmt.Sprintf("%g", prefs.FontSize) }).
			Style(s.FontSize(13), s.FontWeight(600), s.Width(38), s.TextAlign(s.Center), a.textColor())
		a.iconButton("list-add", "Bigger Text", 26, 16).Tooltip(tip("Bigger Text", &cmdBigger)).
			OnClick(func() { a.setFontSize(prefs.FontSize + 1) })
		changed := func() bool { a.watch(); return prefs.FontSize != defaultFontSize }
		reset := ui.Text("Reset").Style(s.FontSize(12), s.Padding(3, 7), s.Radius(4), s.Margin(0, 0, 0, 4), s.Dynamic(func() s.Attr {
			k := a.k()
			if !changed() {
				return s.TextColor(k.textFaint.Alpha(0.5))
			}
			return s.Of(s.TextColor(k.textMuted), s.Cursor(s.CursorPointer), s.Hover(s.Background(k.hover)))
		})).Role(ui.RoleButton).Label("Reset")
		reset.OnClick(func() {
			if changed() {
				a.setFontSize(defaultFontSize)
			}
		})
	})

	// Line spacing: the option nearest the rows' height.
	labels := make([]string, len(lineSpacings))
	for i, l := range lineSpacings {
		labels[i] = l.label
	}
	a.segmented("Line spacing", labels, func() int {
		a.watch()
		at := 0
		for i, l := range lineSpacings {
			if abs(l.height-prefs.lineHeight()) < abs(lineSpacings[at].height-prefs.lineHeight()) {
				at = i
			}
		}
		return at
	}, func(i int) { a.changeSettings(func(s *settings) { s.LineHeight = lineSpacings[i].height }) })

	// The cursor: its shape, and whether it blinks.
	shapes := []string{"block", "bar", "underline"}
	a.segmented("Cursor", []string{"Block", "Bar", "Underline"}, func() int { a.watch(); return int(prefs.cursorStyle()) },
		func(i int) { a.changeSettings(func(s *settings) { s.Cursor = shapes[i] }) })
	a.toggleRow("Blinking cursor", "", func() bool { return !prefs.NoBlink },
		func() { a.changeSettings(func(s *settings) { s.NoBlink = !s.NoBlink }) })
	a.segmented("Animated cursor", []string{"Off", "Glide", "Phosphor"},
		func() int { a.watch(); return max(slices.Index(cursorMotions, prefs.CursorMotion), 0) },
		func(i int) { a.changeSettings(func(s *settings) { s.CursorMotion = cursorMotions[i] }) })
	ui.Text(func() string {
		a.watch()
		switch prefs.CursorMotion {
		case cursorGlide:
			return "The cursor slides from cell to cell, and leaves a streak on a jump."
		case cursorPhosphor:
			return "The cursor rides a spring, leaves a trail of glowing dots, and lights the text around it."
		}
		return "The cursor moves as you type, and holds still while the system asks for less motion."
	}).Style(s.FontSize(11.5), s.Margin(-6, 0, 0, 0), a.faintColor())
	a.toggleRow("Ligatures", "The font's coding ligatures, as → ≠ ≥, where it has them", func() bool { return !prefs.NoLigatures },
		func() { a.changeSettings(func(s *settings) { s.NoLigatures = !s.NoLigatures }) })
	a.separator()
	a.promptSettings()
}

// promptSettings draws the switch of the Oh My Posh prompt, and whether
// Lex finds oh-my-posh.
func (a *App) promptSettings() {
	a.toggleRow("Oh My Posh prompt", "New panes style the prompt in Lex's theme, two lines with the folder, the git branch and the time, after your shell's own configuration. Bash, zsh, fish and PowerShell; your files stay as they are.",
		func() bool { return prefs.OhMyPosh }, func() {
			a.changeLook(func(s *settings) { s.OhMyPosh = !s.OhMyPosh })
			a.ompAsked = false
		})
	// Lex looks for oh-my-posh as the prompt is asked for.
	ui.Watch(func() bool { a.watch(); return prefs.OhMyPosh && !a.ompAsked }, func(ask, _ bool) {
		if !ask {
			return
		}
		a.ompAsked = true
		go func() {
			path := findOhMyPosh()
			a.update(func() { a.ompPath = path })
		}()
	})
	ui.Show(func() bool { a.watch(); return prefs.OhMyPosh }, func() {
		missing := func() bool { a.watch(); return a.ompPath == "" }
		ui.Text(func() string {
			if missing() {
				return "Lex does not find oh-my-posh. Install it (ohmyposh.dev): until a shell finds it on its PATH, the shell keeps its own prompt."
			}
			return "Panes open now keep their prompt: new ones take it."
		}).Style(s.FontSize(11.5), s.TextColor(func() s.Color {
			k := a.k()
			if missing() {
				return k.attention
			}
			return k.textFaint
		}))
	})
}

// fontPicker draws the font of the terminals ("term") or of the rest of
// the window ("ui"): a button with its name in its face, which opens the
// list of the system's fonts under it.
func (a *App) fontPicker(which, label string) {
	font := func() (current, shown, tag string) {
		a.watch()
		current, shown, tag = prefs.Font, prefs.Font, "Installed"
		if which == "ui" {
			current, shown = prefs.UIFont, prefs.UIFont
		}
		if shown == "" || shown == builtinFont && which == "term" {
			shown, tag = builtinFont, "Built in"
			if which == "ui" {
				shown, tag = "System", "Default"
			}
		}
		return
	}
	open := func() bool { a.watch(); return a.fontOpen == which }
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text(label).Style(s.FontSize(12.5), a.textColor())
		b := ui.Row().Style(s.Height(32), s.Padding(0, 10), s.Gap(8), s.Align(s.Center), s.Radius(6), s.Cursor(s.CursorPointer),
			s.BorderWidth(1), s.Dynamic(func() s.Attr {
				k := a.k()
				if open() {
					return s.BorderColor(k.selEdge)
				}
				return s.Of(s.BorderColor(k.sep), s.Hover(s.BorderColor(k.cardBorderFocused), s.Background(k.hover)))
			})).Role(ui.RoleComboBox).Label(label).Checked(open)
		b.Children(func() {
			ui.Text(func() string { _, shown, _ := font(); return shown }).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0),
				s.SingleLine(true), a.textColor(), s.Dynamic(func() s.Attr {
					if current, shown, _ := font(); which == "term" || current != "" {
						return s.Font(shown)
					}
					return s.Of()
				}))
			ui.Text(func() string { _, _, tag := font(); return tag }).Style(s.FontSize(11), s.NoShrink(true), a.faintColor())
			a.chevron(open)
		})
		b.OnClick(func() {
			if open() {
				a.fontOpen = ""
			} else {
				a.fontOpen = which
				a.fontQuery.Set("")
				a.askFonts()
			}
			a.touch()
		})
		ui.Show(open, func() { a.fontList(which) })
	})
}

// fontEntry is a font the list offers: its name, the value the settings
// keep for it, and what to say of it.
type fontEntry struct {
	name, value, tag string
	on               bool
}

// fontList lists the system's fonts, which a search narrows: the
// monospaced ones for the terminals, unless asked for all, and all of them,
// and the system's own, for the window.
func (a *App) fontList(which string) {
	ui.Column().Style(s.Radius(6), s.BorderWidth(1), s.Overflow(s.Clip), s.BorderColor(func() s.Color { return a.k().sep })).Children(func() {
		ui.TextInput(a.fontQuery).Placeholder("Search fonts").AutoFocus().Label("Search fonts").
			Style(s.Height(28), s.FontSize(12.5), s.Margin(6, 6, 2, 6))
		ui.Show(func() bool { a.watch(); return a.fonts == nil }, func() {
			ui.Text("Looking for the system's fonts…").Style(s.FontSize(12), s.Padding(8, 10), a.faintColor())
		}, func() {
			// So many rows, each in its own face, would cost more than
			// they help: a search finds the others.
			const most = 300
			list := ui.NewMemoFunc(func() []fontEntry {
				a.watch()
				list := a.fontEntries(which, a.fontQuery.Get())
				return list[:min(len(list), most)]
			}, nil)
			count := func() string {
				a.watch()
				n := len(a.fontEntries(which, a.fontQuery.Get()))
				if which == "term" && !a.fontAll {
					return fmt.Sprintf("%d monospaced fonts", n)
				}
				return fmt.Sprintf("%d fonts", n)
			}
			ui.Text(count).Style(s.FontSize(11), s.Padding(4, 10, 2, 10), a.faintColor())
			ui.ScrollView().Style(s.MaxHeight(208), s.Padding(2, 4, 4, 4), s.Gap(1)).Role(ui.RoleList).Label("Fonts").Children(func() {
				ui.For(list, func(e fontEntry) string { return e.name }, func(e fontEntry) {
					row := ui.Row().Style(s.Height(28), s.Padding(0, 8), s.Gap(8), s.Align(s.Center), s.Radius(4), s.NoShrink(true),
						s.Cursor(s.CursorPointer), s.BorderWidth(1), s.Dynamic(func() s.Attr {
							k := a.k()
							if e.on {
								return s.Of(s.Background(k.selFill), s.BorderColor(k.selEdge))
							}
							return s.Of(s.BorderColor(s.Transparent), s.Hover(s.Background(k.hover)))
						})).Role(ui.RoleListItem).Label(e.name).Checked(e.on)
					row.Children(func() {
						name := ui.Text(e.name).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0), s.SingleLine(true), a.textColor())
						if e.value != "" || which == "term" {
							name.Style(s.Font(e.name))
						}
						if e.tag != "" {
							ui.Text(e.tag).Style(s.FontSize(10.5), s.NoShrink(true), a.faintColor())
						}
					})
					row.OnClick(func() { a.pickFont(which, e.value) })
				})
				ui.Show(func() bool { return len(list.Get()) == 0 }, func() {
					ui.Text(func() string { return "No font matches “" + a.fontQuery.Get() + "”" }).
						Style(s.FontSize(12), s.Padding(8), a.faintColor())
				})
			})
		})
		if which == "term" {
			a.separator()
			ui.Box().Style(s.Padding(8, 10)).Children(func() {
				a.toggleRow("Show proportional fonts", "", func() bool { return a.fontAll }, func() { a.fontAll = !a.fontAll })
			})
		}
	})
}

// fontEntries returns the fonts the list offers for which, as the search
// q narrows them.
func (a *App) fontEntries(which, query string) []fontEntry {
	current := prefs.Font
	if which == "ui" {
		current = prefs.UIFont
	}
	q := strings.ToLower(strings.TrimSpace(query))
	var list []fontEntry
	if which == "ui" && strings.Contains("system", q) {
		list = append(list, fontEntry{"System", "", "Default", current == ""})
	}
	for _, f := range a.fonts {
		if which == "term" && !f.Monospaced && !a.fontAll || q != "" && !strings.Contains(strings.ToLower(f.Name), q) {
			continue
		}
		if f.Name == symbolsFont {
			continue // icons only, which every font falls back on
		}
		e := fontEntry{name: f.Name, value: f.Name}
		switch {
		case f.Name == builtinFont:
			e.tag = "Built in"
		case which == "term" && !f.Monospaced:
			e.tag = "Proportional"
		}
		if which == "term" && f.Name == builtinFont {
			e.value = ""
		}
		e.on = e.value == current
		list = append(list, e)
	}
	return list
}

// askFonts asks the system for its fonts, once, off the main thread.
func (a *App) askFonts() {
	if a.fontsAsked {
		return
	}
	a.fontsAsked = true
	go func() {
		fonts := ui.FontFamilies()
		a.update(func() { a.fonts = fonts })
	}()
}

// pickFont makes a font the terminals' or the window's, and closes the
// list.
func (a *App) pickFont(which, value string) {
	a.fontOpen = ""
	if which == "ui" {
		a.changeLook(func(s *settings) { s.UIFont = value })
		return
	}
	a.changeSettings(func(s *settings) { s.Font = value })
}

// chevron draws the arrow of a list that opens under its button.
func (a *App) chevron(open func() bool) {
	b := ui.Box().Style(s.Width(10), s.Height(10), s.NoShrink(true))
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		y0, y1 := r.Y+3, r.Y+7
		if ui.Untrack(open) {
			y0, y1 = y1, y0
		}
		p.StrokePolyline([][2]float32{{r.X + 1, y0}, {r.X + 5, y1}, {r.X + 9, y0}}, 1.3, colorsFor(p.Theme().Dark).textMuted)
	})
	ui.Effect(func() {
		open()
		b.Repaint()
	})
}

// bgThumb draws a background the settings offer: its little picture, or
// its name when it has none, in the accent's rim while it is the one shown.
func (a *App) bgThumb(id, name string, pic func() *ui.Bitmap, on func() bool) ui.Element {
	b := ui.Box().Style(s.Width(52), s.Height(36), s.Radius(6), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center),
		s.Cursor(s.CursorPointer), s.Dynamic(func() s.Attr {
			k := a.k()
			if on() {
				return s.Of(s.Background(k.card), s.BorderWidth(2), s.BorderColor(k.accent))
			}
			return s.Of(s.Background(k.card), s.BorderWidth(1), s.BorderColor(k.sep), s.Hover(s.BorderColor(k.cardBorderFocused)))
		})).Role(ui.RoleRadio).Label(name).Checked(on).Tooltip(name)
	if id == "none" {
		b.Children(func() {
			ui.Text("None").Style(s.FontSize(11), a.faintColor())
		})
		return b
	}
	// Inside the rim, which it would hide.
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		bmp := pic()
		if bmp == nil {
			return
		}
		rim := float32(1)
		if ui.Untrack(on) {
			rim = 2
		}
		p.Image(bmp, ui.Rect{X: r.X + rim, Y: r.Y + rim, W: r.W - 2*rim, H: r.H - 2*rim}, ui.Cover)
	})
	ui.Effect(func() {
		a.watch()
		b.Repaint()
	})
	return b
}

// textButton is a small button of a word, in a hairline rim.
func (a *App) textButton(label string) ui.Element {
	b := ui.Box().Style(s.Height(26), s.Padding(0, 10), s.Align(s.Center), s.Justify(s.Center), s.Radius(buttonR),
		s.BorderWidth(1), s.Cursor(s.CursorPointer), buttonFade, a.buttonFace(),
		s.BorderColor(func() s.Color { return a.k().sep })).Role(ui.RoleButton).Label(label)
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.SingleLine(true), a.textColor())
	})
	return b
}

// sliderRow draws a setting of a value between lo and hi: its label and
// the value shown on a line, the slider, and a hint under it. The slider
// follows value, and set takes what it moves to. label and hint are
// strings or functions giving them.
func (a *App) sliderRow(label any, shown, hint func() string, value func() float32, set func(float32), lo, hi float32) {
	text := func(v any) func() string {
		switch v := v.(type) {
		case func() string:
			return v
		}
		return func() string { return fmt.Sprint(v) }
	}
	name := text(label)
	v := ui.NewSignal(float64(ui.Untrack(value)))
	ui.Watch(func() float32 { a.watch(); return value() }, func(x, _ float32) { v.Set(float64(x)) })
	ui.Watch(v.Get, func(x, _ float64) {
		if float32(x) != value() {
			set(float32(x))
		}
	})
	ui.Column().Style(s.Gap(4)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string { a.watch(); return name() }).Style(s.FontSize(12.5), s.Grow(1), a.textColor())
			ui.Text(func() string { a.watch(); return shown() }).Style(s.FontSize(12), s.FontWeight(600), a.mutedColor())
		})
		ui.Slider(v, float64(lo), float64(hi)).Style(s.Width(s.Fill)).Label(func() string { a.watch(); return name() })
		ui.Text(func() string { a.watch(); return hint() }).Style(s.FontSize(11), a.faintColor())
	})
}

// settingRow lays out a setting: its label on the left, its control on
// the right.
func (a *App) settingRow(label string, control func()) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.FontSize(12.5), s.Grow(1), s.MinWidth(0), a.textColor())
		ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(control)
	})
}

// segmented draws a label over a row of options, one of which is chosen
// (at), in patina's selection: choose takes the option clicked.
func (a *App) segmented(label string, options []string, at func() int, choose func(int)) {
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text(label).Style(s.FontSize(12.5), a.textColor())
		a.optionRow(label, options, at, choose, 30, 12.5, true)
	})
}

// optionRow draws a row of options, one of which is chosen (at), in
// patina's selection: choose takes the option clicked. The options share
// the row's width evenly when even, else each is as wide as its word.
func (a *App) optionRow(label string, options []string, at func() int, choose func(int), height, size float32, even bool) {
	group := ui.Row().Style(s.Height(height), s.Padding(2), s.Gap(2), s.Radius(6), s.BorderWidth(1), s.Align(s.Stretch),
		s.BorderColor(func() s.Color { return a.k().sep })).Role(ui.RoleRadioGroup).Label(label)
	group.Children(func() {
		for i, o := range options {
			chosen := func() bool { return at() == i }
			fit := s.NoShrink(true)
			if even {
				fit = s.Of(s.Grow(1), s.Basis(0))
			}
			b := ui.Box().Group().Style(s.Align(s.Center), s.Justify(s.Center), s.Padding(0, 8), s.Radius(4), s.Cursor(s.CursorPointer),
				s.BorderWidth(1), fit, buttonFade, s.Dynamic(func() s.Attr {
					k := a.k()
					if chosen() {
						return s.Of(s.Background(k.selFill), s.BorderColor(k.selEdge))
					}
					return s.Of(s.BorderColor(s.Transparent), s.Hover(s.Background(k.hover)))
				})).Role(ui.RoleRadio).Label(o).Checked(chosen)
			b.Children(func() {
				ui.Text(o).Style(s.FontSize(size), s.SingleLine(true), s.Dynamic(func() s.Attr {
					k := a.k()
					if chosen() {
						return s.Of(s.TextColor(k.text), s.FontWeight(600))
					}
					return s.Of(s.TextColor(k.textMuted), s.GroupHover(s.TextColor(k.text)))
				}))
			})
			b.OnClick(func() {
				if !chosen() {
					choose(i)
					a.touch()
				}
			})
		}
	})
}

// toggleRow draws a setting that is on or off, with a hint under its
// label, and a switch in the accent while on: a click runs toggle.
func (a *App) toggleRow(label, hint string, on func() bool, toggle func()) {
	isOn := func() bool { a.watch(); return on() }
	hovered := ui.NewSignal(false)
	row := ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Cursor(s.CursorPointer)).Role(ui.RoleSwitch).Label(label).Checked(isOn)
	row.OnHover(hovered.Set)
	row.OnClick(func() {
		toggle()
		a.touch()
	})
	row.Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(label).Style(s.FontSize(12.5), a.textColor())
			if hint != "" {
				ui.Text(hint).Style(s.FontSize(11.5), a.faintColor())
			}
		})
		track := ui.Box().Style(s.Width(34), s.Height(20), s.Radius(10), s.NoShrink(true), s.Dynamic(func() s.Attr {
			k := a.k()
			if isOn() {
				return s.Background(k.accent)
			}
			return s.Of(s.Background(k.switchOff), s.BorderWidth(1), s.BorderColor(k.sep))
		}))
		track.Draw(func(p *ui.Painter, r ui.Rect) {
			k := colorsFor(p.Theme().Dark)
			knob, x := k.textFaint, float32(3)
			if ui.Untrack(isOn) {
				knob, x = k.onAccent, 34-14-3
			} else if hovered.Peek() {
				knob = k.text
			}
			p.Fill(ui.Rect{X: r.X + x, Y: r.Y + 3, W: 14, H: 14}, knob, 7)
		})
		ui.Effect(func() {
			isOn()
			hovered.Get()
			a.k()
			track.Repaint()
		})
	})
}

// tildePath writes a path in the home directory from "~".
func tildePath(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
		return "~" + string(filepath.Separator) + rest
	}
	return path
}
