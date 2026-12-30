## What's new in 0.16.1

**Fixes for work on remote machines**, for text that `lex send` types, and for security. Lex on Linux
also needs far less installed.

**Remote machines**

- Lex keeps the panes and sessions of a machine that is offline, also when you quit Lex meanwhile, and
  a link that drops as a pane first attaches no longer ends its session.
- Connecting works to more hosts: those with a `RemoteCommand` in `~/.ssh/config`, those whose login
  prints text, and busy ones, without a long wait. A link that stalls is tried again, and so is one that
  waited while your laptop slept.
- Passwords stay hidden whatever the host is called, and after a wrong one Lex asks again.
- **Update** of a machine's session server keeps what you type meanwhile and the exit codes of programs
  that end during it, and is no longer refused without need.

**Agents and the `lex` command**

- `lex send` and `send-key` type nothing into a program that waits for your answer, such as an agent
  asking for a permission. `--answer` does so on purpose.
- They also wait while you type in the pane, so that their text does not end up in the middle of yours.
- `send`, `send-key` and `close` find a program by its name in their own tab only. For a pane of another
  tab, use its ID from `lex list`.
- **Resume** types into a shell only, and clears the line first.

**Security**

- Ctrl+click (⌘-click) opens only web and mail links, as a program can show one address and link to
  another. `file:` links no longer open.
- Where the session server's socket is in `/tmp`, Lex checks that no other user is behind it.

**The window**

- Changing a setting keeps the cursor shape a program chose.
- Typing goes on after you close a machine's popover or click a banner's button.
- Lex redraws only what changed.

**On Linux**, the packages no longer pull in WebKitGTK, about 92 MB, which Lex never used.

**Once upgraded from 0.16.0**, choose **Update** on each remote Linux machine: its sessions go on.
From an older Lex, choose **End All Sessions** there once instead, which ends what runs in them. On this
computer, run **Quit and End All Sessions** before you upgrade, as below.

## Install

**Before you upgrade**, run **Quit and End All Sessions** from the command palette (Ctrl+Shift+P, ⇧⌘P on
macOS), because the session server runs from the Lex you replace. That also ends the sessions of the
remote machines Lex is connected to: disconnect from them first to keep those.

**Windows 10 1809 or later (x64):** run `Lex-Setup-<version>-windows-amd64.exe`. It installs Lex for
the current user, without administrator rights. The installer isn't signed, so SmartScreen may warn:
choose *More info → Run anyway*.

**Linux (x86-64, GTK 4.14 or later):**

- Debian or Ubuntu: `sudo apt install ./lex_<version>_amd64.deb`
- Any distribution, without root: `sh install.sh lex-<version>-linux-amd64.tar.gz`
- Any distribution, without installing: `chmod +x Lex-<version>-x86_64.AppImage`, then run it

**macOS 13 or later, Apple Silicon:** open `Lex-<version>-macos-arm64.dmg` and drag Lex to
Applications. It isn't notarized, so macOS refuses to open it the first time: choose *Open Anyway* in
System Settings ▸ Privacy & Security.

`lex-server-<version>-linux-arm64.tar.gz` is the session server for arm64 Linux machines that Lex opens
tabs on over ssh. Lex downloads it from here when it first needs it: you don't need to download it
yourself.

`SHA256SUMS` lists the checksums of the files.

Lex is forked from [GoRex](https://github.com/egoist/gorex) by EGOIST, after
[Superlogical's Rex](https://www.superlogical.com). See the Credits in the README.
