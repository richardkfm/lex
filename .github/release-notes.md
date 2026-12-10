## What's new in 0.10.0

**Remote sessions.** A tab can now run on another Linux machine over ssh. Lex puts its session
server there, under your home directory, without root or an open port. The shells keep running
when the link drops, as when the laptop sleeps or the Wi-Fi changes, and when it comes back the panes
reattach with their screens as they are, full-screen programs included. Run **New Tab on Host…** from
the command palette. [How it works](https://github.com/richardkfm/lex/blob/main/docs/remote.md).

- **A steady link**: Lex pings the machine every 10 seconds, notices a dead link within 30, and
  reconnects on its own, sooner than ssh would.
- **Passwords and codes in the tab**: when ssh asks for a password, a code or whether to trust a
  host key, the question shows in the tab. After a password login, Lex offers to use a key from then on.
- **Saved machines** in Settings ▸ Machines, each with a label, a color for its panes, a start
  directory, and an option to open it at launch.
- The server for x86-64 machines is in every package. The one for arm64 machines is downloaded
  from this release the first time it is needed, or taken from a file you choose.

Also: Settings ▸ General shows Lex's version and a link to this repository.

## Install

**Windows 10 1809 or later (x64):** run `Lex-Setup-<version>-windows-amd64.exe`. It installs Lex for
the current user, without administrator rights. The installer isn't signed, so SmartScreen may warn:
choose *More info → Run anyway*. Before you upgrade, run **Quit and End All Sessions** from the command
palette (Ctrl+Shift+P), because the session server keeps `Lex.exe` in use.

**Linux (x86-64, glibc 2.28 or later, GTK 3):**

- Debian or Ubuntu: `sudo apt install ./lex_<version>_amd64.deb`
- Any distribution, without root: `sh install.sh lex-<version>-linux-amd64.tar.gz`
- Any distribution, without installing: `chmod +x Lex-<version>-x86_64.AppImage`, then run it

**macOS 13 or later, Apple Silicon (experimental):** open `Lex-<version>-macos-arm64.dmg` and drag Lex to
Applications. It isn't notarized, so macOS refuses to open it the first time: choose *Open Anyway* in
System Settings ▸ Privacy & Security. It is built and tested by CI but not yet tried on a Mac by hand;
please report what doesn't work.

`lex-server-<version>-linux-arm64.tar.gz` is the session server for arm64 Linux machines that Lex opens
tabs on over ssh. Lex downloads it from here when it first needs it: you don't need to download it
yourself.

`SHA256SUMS` lists the checksums of the files.

Lex is forked from [GoRex](https://github.com/egoist/gorex) by EGOIST, after
[Superlogical's Rex](https://www.superlogical.com). See the Credits in the README.
