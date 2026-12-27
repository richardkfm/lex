## What's new in 0.16.0

**Agents on remote machines.** Lex tells you which agent needs you, brings files and ports across,
lets agents open panes themselves, and keeps their work through a reboot or an update of Lex. The
versions 0.13 to 0.15 of the roadmap come with this one.

**Know which agent needs you**

- Pane headers, tabs and the host chip show whether Claude Code, Codex and others that report it are
  at work, wait for you, are done or failed. A **notification** says so when the pane is out of sight.
- **Next Waiting Pane** (Ctrl+Shift+J, ⇧⌘J on macOS) goes to the one that has waited longest, on any
  machine.
- **Find in a pane** (Ctrl+Shift+F, ⌘F), on the screen and in the scrollback.

**Work on a remote machine as if it were here**

- **Drop files** on a remote pane, or **paste a screenshot**: Lex sends them there and types the path.
- **Open a dev server** of the machine in your own browser: Ctrl+click (⌘-click) its localhost link in
  a pane, or use the host chip's list of ports.

**Agents that run their own panes**

- `lex split`, `new`, `wait`, `close` and `focus` let an agent start another one beside it, wait for it
  and read its answer, also while your computer is off.
- Lex can teach this to agents, also on remote machines, where it asks once for each.

**Survive reboots and updates**

- After a reboot, panes offer to **resume** their Claude Code, Codex or OpenCode conversation.
- After an update of Lex, **Update** puts the new session server on a remote Linux machine without
  ending what runs there. This works from 0.16.0 on, so for the updates after this one.

**After upgrading to this version**, end the sessions of the older Lex once: **Quit and End All
Sessions** from the command palette (Ctrl+Shift+P, ⇧⌘P on macOS) on this computer, and **End All
Sessions** on each remote machine. This ends what runs in them.

## Install

**Windows 10 1809 or later (x64):** run `Lex-Setup-<version>-windows-amd64.exe`. It installs Lex for
the current user, without administrator rights. The installer isn't signed, so SmartScreen may warn:
choose *More info → Run anyway*. Before you upgrade, run **Quit and End All Sessions** from the command
palette (Ctrl+Shift+P), because the session server keeps `Lex.exe` in use. That also ends the sessions
of the remote machines Lex is connected to: from 0.16.0 on, disconnect from them first to keep those.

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
