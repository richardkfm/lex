# Features

Everything Lex does, in detail. The [README](../README.md) has the short list.

![Lex](screenshot.png)

- **Tabs and split panes.** Every pane is a flat card in a hairline rim, the
  focused one in a brighter rim, with its program's icon, name and directory
  in its header, and buttons to split right, split down, zoom and close.
  Drag the gaps between panes to resize them (double-click resets a split
  to half).
- **Persistent sessions.** Shells run in a session server, a background
  process of the same binary (`Lex -server`). Quit Lex and everything
  keeps running; open it again and every tab, split and pane comes back as
  it was, programs still running. The server keeps each session's screen in
  a headless libghostty-vt emulator and sends a snapshot on attach, so
  full-screen programs (lazygit, vim, htop…) come back exactly.
- **Remote sessions.** A tab can belong to another machine: **New Tab on
  Host…** opens one over ssh, from your saved machines, recent hosts,
  `~/.ssh/config` or what you type. Lex copies its session server there the first time
  (about 2.5 MB, into your home directory) and runs it, so the shells and
  their programs live on that machine: a dropped link, a sleeping laptop
  or quitting Lex ends nothing, and the panes reattach with their screens.
  One ssh connection per host carries all its panes; while it is down,
  the panes say why and when Lex tries again, with **Reconnect**. Remote
  panes show `host:dir` and take the remote tint, and the host chip
  follows the active tab. Saved machines (Settings ▸ Machines) have a
  label, a color, a start directory and can open at launch. Linux machines
  on x86-64 or arm64; keys, the agent, or a password and a code from an
  authenticator app. See [Remote sessions](remote.md).
- **Program activity.** The server watches each terminal's foreground
  process (`tcgetpgrp`, `/proc`, `sysctl`, `proc_pidinfo`; on Windows, the
  shell's newest child, its command line and directory): headers and tabs
  name the program (`Node`, `Git Changes` for lazygit, `Codex`, `SSH host`…)
  and its working directory, a green dot shows a program printing, and an
  orange dot marks a pane whose program finished or rang the bell out of
  sight. When the window is in the background, a long command finishing
  posts a notification.
- **Agent status.** Claude Code, Codex and other programs that speak the
  [Program Status Protocol](https://www.superlogical.com/rex/docs/build/program-status)
  (OSC 7501) tell Lex what they do. The pane's header says when one waits
  for your permission, an answer or a login, is done or failed, and its
  tooltip what for (*approve Bash: npm test*). The tab shows the pane that
  needs you most: **!** waits for you, **×** failed, **✓** done, and a green
  dot at work. The host chip shows **!** while an agent on the active tab's
  machine waits, and its popover counts them. Done and failed go once you
  look at the pane. A notification says so too, with the directory and the
  machine, unless the pane is before you: a click shows the pane, and it
  goes once the agent goes on. After a lost link, one sums up what happened
  meanwhile (Settings ▸ General ▸ *Notifications* turns them off).
  **Next Waiting Pane** (Ctrl+Shift+J, ⇧⌘J on macOS) goes to the pane that
  has waited longest on any machine, those that can't go on without you
  first, and pressed again to the next. The session server keeps the status, so it is right
  also after the window was closed or the link was down. There is nothing
  to turn on, but sessions of an older Lex don't have it: run **Quit and
  End All Sessions** once after upgrading, and
  [update the server](remote.md#after-an-update-of-lex) of your remote
  machines, or end their sessions.
- **Tab icons** stack the tiles of a tab's programs, the focused pane's in
  front, as Rex does: little rimmed cards in their programs' colors, the
  others peeking out behind. Tabs reorder by dragging, rename by double-click, and
  have a context menu.
- **Host chip** with the machine's name and model; its popover shows the
  chip, memory, OS and the session server.
- **Find in a pane** (Ctrl+Shift+F, ⌘F on macOS) looks for text on the
  screen and in the scrollback, whatever the case of its letters, marks
  every match and counts them. Enter or ↑ goes to older ones, Shift+Enter
  or ↓ to newer, Esc closes the bar. Ctrl+Shift+G (⌘G and ⇧⌘G) goes on from
  the terminal. A program that fills the screen, as vim, keeps no
  scrollback, so there it finds only what shows.
- **Links**: Ctrl+click (⌘+click on macOS) opens a web or mail address in a
  pane. Lex opens no other links, such as `file:` ones, as a program can
  show one address and link to another.
- **Files and screenshots**: files dropped or pasted on a remote pane, and
  images pasted there, go to its machine, and Lex types their paths
  ([more](remote.md#files-and-screenshots)).
- **Port forwarding**: ports of a remote machine open on this computer's
  localhost, from a link in a pane or the host chip
  ([more](remote.md#ports)).
- **Command palette** (Ctrl+Shift+P, or the ⚡ button): every command, and
  every pane to jump to, fuzzy-matched.
- **Six themes**, each coloring the window, the panes and the terminals'
  sixteen colors: **Aurora**, the look of
  [patina](https://github.com/patina-os/patina), true black with neon
  green as the accent and violet as the second color, and **Aurora
  Light** on lavender white; **Ember**, warm amber on charcoal;
  **Tidepool**, aqua on deep ink; **Orchid**, soft rose and lilac; and
  **Paper**, ink on warm paper. Pick one, or match the system's
  appearance with a dark theme and a light one. The theme cards are in
  the settings, and every theme is in the command palette and the View ▸
  Theme menu. KDE's thin Breeze icons on the buttons and
  [Papirus](https://github.com/PapirusDevelopmentTeam/papirus-icon-theme)'s
  glyphs for programs.
- **A background** behind the title bar and the panes, which turn
  translucent over it: one of four patterns Lex draws itself (Nebula,
  Dunes, Dots, Lines), or an image of your own, chosen with the system's
  file dialog, which you fill, fit, tile or center. Set the panes'
  opacity, and how much the background is dimmed (faded in a light
  theme) and blurred. Lex keeps your image's path.
- **Motion, on asking**: off until you turn on *Animate panes and tabs*
  in the Look section of the settings. Panes then glide into place as
  they split, close and zoom, a new pane uncovered by the one making room
  for it, and tabs slide in the way of the tab bar; a pane's terminal
  keeps its size on the way and takes the new one once there, so that its
  program redraws once. Nothing moves while the system asks for less
  motion.
- **Animation panes**: a pane that plays a scene in place of a terminal.
  To open one, open the command palette (Ctrl+Shift+P, or the ⚡ button),
  type the scene's name, as `helix`, and press Enter: *Animation: Dune
  Sea*, *Neon Grid*, *Garden City*, *Helix*, *Aurora*, *Oscilloscope*
  (Lissajous figures on a scope's screen), *Traceroute* (a network
  being scanned, packets running along its links) or *Night Build* (a
  build log patching, testing and committing by itself) opens beside
  the focused pane (on macOS, Shell ▸ Split with Animation too). The arrows
  in its header switch scenes, it closes and zooms as any pane, and the
  layout keeps it. Lex draws the scenes on the terminal's grid, eight
  pixels to a cell, as braille's dots, and characters for the details,
  as terminal art does; a larger pane shows more of the place: more sky,
  more dunes, more towers, a larger screen, more of the network, more of the log. The places take the colors of the theme: sky
  and shade its second color, their subject its accent, lamps its
  yellow, each keeping its own light, so they stay dark in a light theme
  too (Settings ▸ Look ▸ Motion ▸ *Scenes in theme colors*, on unless
  turned off; Helix is in the theme's colors either way). A scene plays
  while it shows, and holds still while the system asks for less
  motion.
- **An Oh My Posh prompt**, on asking (Text section): new panes'
  shells load your own configuration, and then
  [Oh My Posh](https://ohmyposh.dev), which you install, in Lex's theme:
  two lines, the folder in a pill of the accent, the git branch and its
  state, a long command's time, the user and the clock, past prompts
  shrunk to the folder. Its colors are the terminal's sixteen, so it
  takes the theme of the window and changes with it. Bash, zsh, fish and
  PowerShell; Lex starts them with files of its own (`prompt/` in the
  data directory) that load yours, and changes none of yours.
- **Pane tints**: a pane takes a color of the theme while what runs in
  it is worth keeping in mind: a remote session (ssh, mosh), root (sudo,
  su, doas), a container (docker or podman exec, kubectl exec), or, on
  asking, an AI agent (Claude Code, Codex). The color shows in the rim,
  in the header too with a word naming the kind, or over the whole
  pane, and goes once the program ends. The Panes section of the
  settings turns tints off, all at once or by kind.
- **Fonts**: JetBrains Mono embedded for the terminals, or any of the
  system's monospaced fonts (or all of them, on asking), searchable; the
  rest of the window in the system's font or another. The icons of
  prompts, file listings and editors' status lines come from
  [Nerd Fonts](https://www.nerdfonts.com)' symbols, embedded too, where
  your font has none of its own.
- **Settings** behind the gear of the title bar (Ctrl+Shift+, or
  View ▸ Settings…), in four sections: Look (theme, background and
  motion), Panes (pane tints), Text (fonts, text size (Ctrl+= Ctrl+-
  Ctrl+0), line spacing, the cursor's shape and blinking, the animated
  cursor, ligatures, the Oh My Posh prompt), and General
  (notifications of agents that need you and of long commands finishing
  in the background). They show in every pane at once and are kept in `settings.json`, in the data directory.
- **An animated cursor**, off unless asked for (Settings ▸ Text): *Glide*
  slides the cursor from cell to cell on the panes' curve, with a
  tapering streak when it jumps; *Phosphor* has it ride a spring and
  leave a trail of braille dots that cool into the theme's second color,
  with a soft glow around it. Either glows under the text, keeps the
  cursor's shape, color and blinking, and holds still while the system
  asks for less motion.

  | Glide | Phosphor |
  | --- | --- |
  | ![The cursor glides to a new prompt and leaves a streak](cursor-glide.gif) | ![The cursor springs to a new prompt and leaves glowing dots](cursor-phosphor.gif) |
- **Addressable panes**, as Rex has them: a command in one pane, or a
  script or an agent such as Claude Code, lists the panes, types into
  one, presses keys in it and reads what it shows ([Addressable panes](addressable-panes.md)).
  It also opens panes with a command in them, waits until one is done or
  needs you, and closes them, while no window is open too.
  On asking, Lex installs a skill that teaches them to Claude Code, Codex,
  OpenCode and others, here and on remote machines
  ([more](addressable-panes.md#teaching-the-agents)), and `lex` alone prints
  the usage.

## Agents after a reboot

A reboot ends every program. Your panes come back as new shells in their
directories, also in a window that stayed open while a remote machine
restarted. Where Claude Code, Codex or OpenCode ran, the pane offers to go on
with its conversation: **Resume** types the command it shows. With **Resume
agents after a restart** in the General section of the settings, they go on
by themselves. The same holds after **Quit and End All Sessions**.

- **Claude Code**: the pane's own conversation, with the model and effort it
  was started with.
- **Codex**: the pane's own conversation. Over ssh Codex doesn't tell which
  one that is, and Lex takes the last one in the directory.
- **OpenCode**: the last conversation in the directory.

Two panes never get the same conversation: the second is a plain shell.
Claude Code and Codex come back asking for permission, also when they were
started without that, such as with `--dangerously-skip-permissions`. Other
options, such as `--mcp-config`, are not kept: Resume leaves them out, and
you can start the agent yourself instead.

Each machine's session server keeps what it needs for this, conversation IDs
and directories, in `resume.json` beside its layout, which only you can read.
Programs that speak the
[Program Resume Protocol](https://www.superlogical.com/rex/docs/build/program-resume)
(OSC 7577) tell Lex their conversation; Lex takes only these three agents'
IDs from it, and never runs a command that a program sent.

## Shortcuts

The [README](../README.md#shortcuts) lists them.

Ctrl+wheel zooms one pane for a while: changing the text size with
Ctrl+= Ctrl+- Ctrl+0, or another setting the terminals show, sets every
pane back to the settings' size.

Close Tab, Equalize Panes and Quit and End All Sessions are in the command
palette. Control and a letter are the terminal's (Ctrl+C, Ctrl+D,
Ctrl+W…), so Lex's shortcuts take Shift too, as copying and pasting do
(Ctrl+Shift+C, Ctrl+Shift+V), and none take Control and Alt, which type
characters (AltGr) on many keyboards.

On macOS the shortcuts take ⌘ instead (⌘T, ⌘D, ⇧⌘P…), and the menus
list them all.
