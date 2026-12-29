# Develop and build

Lex needs [Go](https://go.dev/dl/) 1.27+ and MyGo, whose CLI
`go.mod` pins as a tool:

```sh
go tool mygo dev     # Lex Dev, rebuilt and restarted as the code changes
go test ./...        # the server, and the view without a window
go tool mygo build   # build/<os>-<arch>/: the app and its packages
go run ./tools/mkicon  # redraw resources/icon.png
go run ./tools/remoteserver  # build the server for remote machines into resources/remote
sh tools/appimage.sh   # pack the Linux build as an AppImage
sh tools/natives.sh linux-amd64 windows-amd64  # fetch the terminal library ahead, as CI does
```

`go tool mygo build -platform windows/amd64,linux/amd64` builds the Windows
installer and the Linux packages on any machine, without cgo, and
`-platform darwin/arm64` builds `Lex.app` too, but its disk image (`.dmg`)
only on macOS, with `hdiutil`. `sh tools/natives.sh darwin-arm64` fetches
its terminal library.
`tools/appimage.sh` then packs `build/linux-amd64` as an AppImage on an
x86-64 Linux machine, with appimagetool and the AppImage runtime at the
versions and checksums it pins, and its `.zsync` when `zsyncmake` is
installed (`apt install zsync`). The Windows
installer needs [NSIS](https://nsis.sourceforge.io) (`apt install nsis`,
`brew install makensis`) off Windows. CI builds with
`GOFLAGS=-tags=mygo_nowebview`, which leaves out MyGo's code for web pages;
Lex shows none.

`go get -tool github.com/egoist/mygo/cmd/mygo@latest` updates MyGo and its
CLI together.

## Remote sessions

Lex puts `lex-server` on the machines its remote tabs run on
([remote.md](remote.md)), from `resources/remote/` among its resources:
`linux-amd64/` holds the server and its `libghostty-vt.so`, and
`linux-arm64.json`, in a release, names the archive of the arm64 one to
download. `go run ./tools/remoteserver` builds them; `resources/remote/`
is not in git, and without it `mygo dev` and a local build open no remote
tab. It builds `lex-server` with `CGO_ENABLED=0 -trimpath -ldflags="-s -w"`
and takes the library from the natives cache (`tools/natives.sh`). CI
builds it in a job of its own, which every package's build takes, and
the release adds `lex-server-<version>-linux-arm64.tar.gz`, made with
`-fetch arm64 -url <release download URL>`. `lex-server` stays under
4 MiB and without MyGo: CI checks both.

The tests run ssh as a script (`LEX_SSH`) that runs the command on this
machine with another home, so they cover a whole remote tab on Linux
without an ssh server. `LEX_REMOTE_SERVERS` names another directory of
servers.

The app keeps its state in its data directory: the server's socket and
log, `layout.json` and `settings.json`, `bin/` with the `lex` command of the
panes' shells, and with the Oh My Posh prompt on,
`prompt/`, the theme and the files that start the shells with it. That is `~/Library/Application
Support/Lex` on macOS, `%AppData%\Lex` on Windows and `~/.config/Lex` on
Linux, and `Lex Dev` for `mygo dev`'s, so that developing never touches the
sessions of the app you use. `LEX_DIR` names another directory. The
sessions outlive the app, but not a rebuild: a development build replaces
a server that an older build started, ending its sessions, which then start
again in the same directories.

## Windows

Lex runs on Windows 10 1809 or later, whose ConPTY runs the shells. Panes
run `$SHELL` when it names a Windows program (`nu`,
`C:\Program Files\Git\bin\bash.exe`), else PowerShell (`pwsh`, then
`powershell`), else `cmd`. PowerShell's `cd` leaves its process's directory
where it was, so Lex starts it with a prompt that sets it, wrapping the
profile's own prompt: the header then follows it, and new panes open there.
The window is frameless and its title bar draws minimize, maximize and close
with the other buttons; it resizes from its sides and bottom, not its top.

## Linux

Lex runs on GTK 4.14 or later and draws with OpenGL (or on the CPU without a GPU). Panes
run your login shell, `$SHELL`, else `/bin/sh`; fish starts without its
greeting, which some distributions make a system summary (CachyOS runs
fastfetch). As on Windows, the window
is frameless and its title bar draws minimize, maximize and close on its
right, beside the other buttons. A Wayland compositor that decorates windows
(KWin, Sway…) is told not to. There is no menu bar: the command palette
(Ctrl+Shift+P) and the shortcuts run every command. The host popover reads the model
from the firmware (`/sys/class/dmi/id`, or the device tree), and the
processor and memory from `/proc`.

## Releasing

Push a tag of the version, or create it with a new release on GitHub
(*Draft a new release*, then a new tag):

```sh
git tag v0.2.0
git push origin v0.2.0
```

[`.github/workflows/release.yml`](../.github/workflows/release.yml) checks that
the tag is a version (`vX.Y.Z`), tests Lex on Linux, Windows and macOS, builds the
Windows installer, the Linux packages and the AppImage on Ubuntu, and the
macOS disk image on a macOS runner (Apple Silicon, signed ad hoc), at the
tag's version, and uploads them with `SHA256SUMS` to the tag's release,
with the server for arm64 machines, which Lex downloads from there.
When the tests or the build fail on Linux or Windows, nothing is uploaded.
macOS holds up nothing: its tests only report, and when its build fails or
GitHub has no Mac free, the release goes out without the disk image, with
a warning in the run. Re-running the failed jobs adds it.
When the tag has no release yet, it makes a draft: review it and publish
it. Builds without a tag, such as pull requests and local builds, take
`version` from `mygo.json`, so bump it now and then to keep it near the
releases. The same
build runs for every pull request, and its packages are kept as an artifact
of the run ([`.github/workflows/ci.yml`](../.github/workflows/ci.yml)).

## Layout

| | |
|---|---|
| `main.go` | the app, its window, and `-server` |
| `state.go` | tabs, the tree of splits, panes, saving and restoring the layout |
| `view.go`, `tabs.go`, `host.go`, `commands.go`, `settingsview.go` | the interface: title bar, tabs, panes, host popover, menus, palette and settings panel |
| `motion.go` | how panes and tabs move, when the settings animate them |
| `animations.go`, `animscenes.go`, `animcolors.go` | animation panes: the grid they are drawn on, the scenes, and their theme colors |
| `programs.go` | how programs show: names and glyphs |
| `style.go`, `settings.go` | colors, fonts, terminal themes; the settings and how they apply |
| `internal/rex` | the session server and its client: PTYs, foreground processes, headless screens, the socket protocol, the modes and keys of addressable panes (`modes.go`, `keys.go`), the files sent to a machine (`upload.go`), its ports (`forward.go`, `ports_linux.go`), the skill for its agents (`skill.go`), which agents to go on with after a reboot (`resume.go`), how another build's server takes its place under the sessions (`hold.go`, `upgrade_linux.go`), and the shells' Oh My Posh prompt (`prompt.go`, `prompt/`) |
| `internal/cli` | the command line of addressable panes: `list`, `send`, `send-key`, `capture`, opening and closing panes (`open.go`), `wait` (`wait.go`), and how it finds the pane a command names; in Lex and in `lex-server` |
| `internal/mux` | the streams of one connection: what carries a machine's control connection and panes over ssh |
| `hosts.go`, `hostsview.go` | remote tabs: a connection per host, its panes waiting while it is offline, recent hosts, and the palette's hosts, the notice over waiting panes and the host chip's popover |
| `resume.go` | panes whose machine restarted, and the bar that offers to resume their agents |
| `hostupdate.go` | updating a host's session server after an update of Lex |
| `agentskill.go`, `agentcodex.go`, `hostskill.go` | teaching agents the `lex` command: the skill and Codex's `AGENTS.md` here, and the skill on other machines |
| `opened.go` | the panes the `lex` command opened, closed or asked to show |
| `forward.go` | ports of a host open on this computer: the listeners and their connections, the links of remote panes that name localhost, and the host chip's list of ports |
| `upload.go` | files and images dropped or pasted on a remote pane: sent to its machine, then their paths typed |
| `internal/remote` | a link to another machine: runs the system's `ssh` and `lex-server bridge` there, puts the server there first (downloading it for arm64), and connects again when the link is lost |
| `internal/vt` | the server's binding of libghostty-vt, without MyGo: the sessions' screens, their snapshots and text; its tests hold it to MyGo's terminal |
| `cmd/lex-server` | the session server alone, without the app (under 4 MiB, for remote machines): `-server`, `bridge`, `check`, `try`, and the command line |
| `tools/remoteserver` | builds `lex-server` and its library into `resources/remote`, and packs the arm64 one for a release |
