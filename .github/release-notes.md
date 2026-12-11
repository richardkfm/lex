## What's new in 0.11.0

**Agents that know Lex's panes.** Ask Claude Code or Codex in one pane to "file a sub-issue and send
it to the pane on the right", and it now knows how. Two switches in Settings ▸ General teach them
Lex's `lex` command, which lists the panes, types into one and reads what it shows. Both are off until
you turn them on. [How it works](https://github.com/richardkfm/lex/blob/main/docs/addressable-panes.md#claude-code-and-codex).

- **Claude Code skill** installs a skill, `lex-panes`, in `~/.claude/skills`. A skill of your own by
  that name is left alone.
- **Codex instructions** adds a marked section to `~/.codex/AGENTS.md`. The rest of the file stays as
  it is, and turning the switch off takes the section out again.
- Lex updates both as it starts, so they follow new versions of Lex. An agent session that was
  already running may need a restart to see them.
- `lex` alone, `lex help` or `lex --help` in a pane now prints the usage instead of opening a Lex
  window, so an agent that tries it learns the commands.
- `lex send --enter` no longer presses Enter twice when the text comes from a heredoc or `echo`.

After upgrading, run **Quit and End All Sessions** from the command palette (Ctrl+Shift+P) once, so
that the panes get the new `lex`.

## Install

**Windows 10 1809 or later (x64):** run `Lex-Setup-<version>-windows-amd64.exe`. It installs Lex for
the current user, without administrator rights. The installer isn't signed, so SmartScreen may warn:
choose *More info → Run anyway*. Before you upgrade, run **Quit and End All Sessions** from the command
palette (Ctrl+Shift+P), because the session server keeps `Lex.exe` in use.

**Linux (x86-64, glibc 2.28 or later, GTK 3):**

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
