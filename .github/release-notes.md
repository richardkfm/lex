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
