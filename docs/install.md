# Install

Every release has a Windows installer, and Linux packages and an AppImage,
for x86-64 (amd64), and a disk image for Apple Silicon Macs (arm64). Download them from the release page, or with the
[GitHub CLI](https://cli.github.com):

```sh
gh release download --repo richardkfm/lex --pattern '*'
```

## Windows

Windows 10 1809 or later. Run `Lex-Setup-<version>-windows-amd64.exe`: it
installs Lex for the current user in `%LOCALAPPDATA%\Programs\Lex`, without
administrator rights, with a Start menu shortcut and an uninstaller in
Settings. The installer isn't signed, so SmartScreen may warn about it:
choose *More info → Run anyway*.

Before you install a new version, run **Quit and End All Sessions** from the
command palette (Ctrl+Shift+P). The session server keeps `Lex.exe` in use,
and the installer can't replace it while the server runs.

Sessions on remote machines can go on through the upgrade: choose
**Disconnect** in their host chip's popover first
([more](remote.md#after-an-update-of-lex)).

## Linux

x86-64 with GTK 4.14 or later (Debian 13, Ubuntu 24.04, Fedora 40 and later)
and OpenGL. On Debian and Ubuntu, install the package, which puts Lex in
`/opt/lex` and in the applications menu:

```sh
sudo apt install ./lex_<version>_amd64.deb
```

On other distributions, or without root, run the install script as your
user. It installs the archive in `~/.local/lex.app` with its desktop entry
and icon:

```sh
sh install.sh lex-<version>-linux-amd64.tar.gz
```

`sh install.sh --uninstall` removes Lex again, and keeps its settings and
sessions. Neither method adds a `lex` command, because `/usr/bin/lex`
belongs to flex's `lex`; Lex's own panes have one, for its
[command line](addressable-panes.md). Start Lex from the applications menu, or run
`/opt/lex/lex`.

Or run the AppImage, one file that needs no installing, on any
distribution:

```sh
chmod +x Lex-<version>-x86_64.AppImage
./Lex-<version>-x86_64.AppImage
```

It uses the system's GTK and graphics drivers, as the packages do, and
FUSE to mount itself (`fusermount`, from the `fuse` or `fuse3` package,
which most desktops have). It adds no menu entry by itself: Gear Lever or
AppImageLauncher integrate it, and update it from the `.zsync` of the
latest release. For its icon in the taskbar, it registers a hidden
`lex.desktop` and its icon in `~/.local/share`, as KDE and GNOME look a
Wayland window's icon up by that name, unless a package or `install.sh`
put a `lex.desktop` there. The session server runs from the AppImage too, so keep the
file in one place: replacing it with a new version, or running another
copy, ends the sessions of the one before, as installing a new version
does. `SHA256SUMS` lists the checksums of the files.

## macOS

macOS 13 or later, on Apple Silicon (M1 and later); there is no build for
Intel Macs. Built and tested by CI, and tried on a Mac since v0.9.0.

Open `Lex-<version>-macos-arm64.dmg` and drag Lex to Applications. Lex is
signed ad hoc, not with an Apple Developer ID, and isn't notarized, so the
first time you open it macOS says it can't check it for malware and
refuses. Open **System Settings ▸ Privacy & Security**, choose *Open Anyway*
under the message about Lex, and confirm. From then on it opens as any
app. A new version asks once again.

Before you install a new version, run **Quit and End All Sessions** from
the command palette (⇧⌘P): the session server runs from the app you
replace. Lex keeps its settings and sessions in
`~/Library/Application Support/Lex`.

Sessions on remote machines can go on through the upgrade: choose
**Disconnect** in their host chip's popover first
([more](remote.md#after-an-update-of-lex)).
