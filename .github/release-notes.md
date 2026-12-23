## What's new in 0.12.0

**Sessions that hold on.** This release fixes what an end-to-end check of Lex found, above all in
tabs on other machines and in the `lex` command.

- **Remote tabs** come back after more kinds of dropped and hung links, with their panes as they were.
- Sessions you close while their machine is offline now end once Lex connects to it again, also after
  a restart of Lex. **End All Sessions** does the same when the link drops before the machine answers.
- When a machine is reached but its session server does not start, the pane says why.
- Closing a pane no longer freezes the window when ssh hangs.
- **When the session server is lost**, Lex stays open and says so, instead of closing the panes.
- **A pane closes when its shell exits**, also when a job left in the background holds the terminal.
- **`lex send`, `send-key`, `capture` and `list`** have a round of fixes. A send to a program that
  reads nothing now ends with an error instead of waiting for good.

After upgrading, run **Quit and End All Sessions** from the command palette (Ctrl+Shift+P) once, so
that the session server is the new one too.

## Install

**Windows 10 1809 or later (x64):** run `Lex-Setup-<version>-windows-amd64.exe`. It installs Lex for
the current user, without administrator rights. The installer isn't signed, so SmartScreen may warn:
choose *More info → Run anyway*. Before you upgrade, run **Quit and End All Sessions** from the command
palette (Ctrl+Shift+P), because the session server keeps `Lex.exe` in use.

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
