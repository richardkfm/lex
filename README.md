# Lex

A terminal of tabs, split panes and sessions that outlive the app, after
[Superlogical's Rex](https://www.superlogical.com/updates/public-testing-beginning)
and forked from [GoRex](https://github.com/egoist/gorex) by EGOIST. Written in
Go with [MyGo](https://mygo.egoist.dev)'s native UI and its terminal plugin
(Ghostty's libghostty-vt). No webview, no cgo: one ~18 MB app, for Windows,
Linux and macOS.

[![A Claude Code session files a sub-issue in Linear and hands it with lex send to the Claude Code session in the pane below right, which takes it up, beside an Oscilloscope animation](docs/demo.gif)](docs/demo.mp4)

*A Claude Code session files a sub-issue in Linear and hands it with
`lex send` to the Claude Code session below right ([video](docs/demo.mp4)).
Lex and `lex send` are real; the two sessions are staged.*

## What it does

- **Tabs and split panes**, resized by dragging the gaps, zoomed and closed from
  their headers.
- **Persistent sessions**: shells run in a session server, so quitting Lex
  ends nothing, and every tab and pane comes back as it was, full-screen
  programs included.
- **Remote sessions**: a tab can run on another Linux machine over ssh.
  Lex puts its session server there, so programs keep running when the
  link drops, and the panes come back with their screens when it returns
  ([more](docs/remote.md)).
- **Files and screenshots**: drop a file on a remote pane or paste a
  screenshot, and Lex sends it to that machine and types its path, so
  Claude Code there attaches it
  ([more](docs/remote.md#files-and-screenshots)).
- **Port forwarding**: Ctrl+click a `localhost` link in a remote pane, or
  pick a port from the host chip, and that machine's dev server opens in
  your browser ([more](docs/remote.md#ports)).
- **Program activity**: headers and tabs name what runs in each pane, dots
  mark output, finished commands and bells, and a long command finishing
  in the background posts a notification.
- **Agent status**: Lex shows when Claude Code or Codex waits for you, is
  done or failed, on any machine, notifies you when you aren't looking, and
  Ctrl+Shift+J takes you there.
- **Addressable panes**: `lex list`, `send`, `send-key` and `capture` let
  a script or an agent drive a pane, and `lex split`, `new`, `wait` and
  `close` open one, wait for it and close it, on a remote machine while
  your computer is off. A pane is named by its ID, by where it is
  (`right`, `down`…) or by the program it runs (`codex`, `claude`…), and a
  skill, on asking, teaches them to Claude Code, Codex, OpenCode and others,
  on your remote machines too.
- **Find in a pane** (Ctrl+Shift+F), on the screen and in the scrollback.
- **Command palette** (Ctrl+Shift+P) for every command and every pane.
- **Six themes**, a background pattern or image behind translucent panes,
  motion on asking, animation panes, an Oh My Posh prompt, pane tints for
  ssh, root, containers and AI agents, and any monospaced font.

All of it in detail: [Features](docs/features.md) ·
[Addressable panes](docs/addressable-panes.md). In Lex's panes, `lex` is on
the `PATH`:

```sh
lex list                           # the panes: ID, tab, where, program, state
lex send right "npm test" --enter  # type into the pane right of this one
lex capture codex --lines 50       # read the last 50 lines of the pane running Codex
lex split down -- npm test         # open a pane that runs a command, and print its ID
lex wait codex                     # wait until it is done, or needs you
```

## Install

Every [release](https://github.com/richardkfm/lex/releases) has these, for
x86-64, and a disk image for Apple Silicon Macs:

- **Windows 10 1809 or later**: `Lex-Setup-<version>-windows-amd64.exe`, for
  the current user, without administrator rights.
- **Debian, Ubuntu**: `sudo apt install ./lex_<version>_amd64.deb`.
- **Any distribution**: `sh install.sh lex-<version>-linux-amd64.tar.gz` as
  your user, or the AppImage, which needs no installing.
- **macOS 13 or later, Apple Silicon**: open
  `Lex-<version>-macos-arm64.dmg` and drag Lex to Applications. It isn't
  notarized: the first time, macOS refuses to open it, and
  System Settings ▸ Privacy & Security ▸ *Open Anyway* lets it.

Before upgrading, run **Quit and End All Sessions** from the command
palette. Sessions on remote machines can go on: disconnect from those
machines first ([more](docs/remote.md#after-an-update-of-lex)). More in
[Install](docs/install.md).

## Shortcuts

| Keys | |
|---|---|
| Ctrl+Shift+T | New tab |
| Ctrl+Shift+D / Ctrl+Shift+E | Split right / down |
| Ctrl+Shift+W | Close the pane |
| Ctrl+Shift+Enter | Zoom the pane |
| Alt+arrows | Focus the pane in that direction |
| Alt+Shift+arrows | Move the nearest divider |
| Ctrl+Shift+1…9, Ctrl+PageUp/PageDown, Ctrl+Tab | Switch tabs |
| Ctrl+Shift+J | Next pane waiting for you |
| Ctrl+Shift+R | Rename tab |
| Ctrl+Shift+F | Find in the pane: Enter for older, Shift+Enter for newer matches |
| Ctrl+Shift+P | Command palette |
| Ctrl+Shift+K | Clear |
| Ctrl+Shift+, | Settings |
| Ctrl+= Ctrl+- Ctrl+0 | Text size of every pane, kept in the settings |
| Ctrl+wheel | Text size of the pane under the pointer, until Lex restarts |

Lex's shortcuts take Shift, as Control and a letter are the terminal's.
On macOS they take ⌘ instead (⌘T, ⌘D, ⇧⌘P…), and the menus list them all.

## Develop

```sh
go tool mygo dev     # Lex Dev, rebuilt and restarted as the code changes
go test ./...
go tool mygo build   # build/<os>-<arch>/: the app and its packages
```

Building, releasing and the code's layout: [Develop and build](docs/development.md).

## Credits

- **[Superlogical](https://www.superlogical.com)** made
  [Rex](https://www.superlogical.com/updates/public-testing-beginning), the
  terminal whose design and behavior Lex follows. Lex is not affiliated with
  or endorsed by Superlogical. Rex, its name and its design are theirs.
- **[GoRex](https://github.com/egoist/gorex)** by
  [EGOIST](https://github.com/egoist) is the Go replica of Rex that Lex is
  forked from. The session server, the interface and the Windows port are
  EGOIST's work.
- [MyGo](https://mygo.egoist.dev) (MIT), by EGOIST and its contributors, is
  the native UI, the terminal plugin and the build tool.
- [libghostty-vt](https://github.com/ghostty-org/ghostty) (MIT), from
  Ghostty, emulates the terminals.
- [purego](https://github.com/ebitengine/purego) (Apache-2.0),
  [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) and
  [golang.org/x/image](https://pkg.go.dev/golang.org/x/image) (BSD-3-Clause),
  and [go-text/typesetting](https://github.com/go-text/typesetting)
  (BSD-3-Clause or Unlicense).
- [patina](https://github.com/patina-os/patina)'s aurora theme
  (GPL-3.0-or-later), by the patina contributors, gives Lex its colors.
- Icons: KDE's [Breeze icons](https://invent.kde.org/frameworks/breeze-icons)
  (LGPL-3.0-or-later), the
  [Papirus icon theme](https://github.com/PapirusDevelopmentTeam/papirus-icon-theme)
  (GPL-3.0; `assets/icons/README.md` lists which is which) and
  [Simple Icons](https://simpleicons.org) (CC0). Font:
  [JetBrains Mono](https://www.jetbrains.com/lp/mono/) (OFL).
