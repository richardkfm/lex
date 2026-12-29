# Remote sessions

A tab can run on another machine: Lex reaches it over ssh, runs its session
server there and shows that machine's sessions in the tab. The shells, and
the programs in them, run on the other machine and keep running when the
link drops. That happens when the laptop sleeps, the Wi-Fi changes or Lex
quits. When the link comes back, the panes reattach and show their screens
as they are.

## Open a tab on another machine

Run **New Tab on Host…** from the command palette (Ctrl+Shift+P; on
macOS also the Shell menu). The palette then lists:

- your saved machines, by their label (see below),
- the hosts you opened tabs on lately,
- the `Host` entries of `~/.ssh/config`,
- **Connect to …** with what you type, as you would type it after `ssh`:
  a name from your config, `host` or `user@host`. For another port, give
  the host a `Port` in `~/.ssh/config`.

A remote tab shows the host in its panes' headers (`host:~/src`) and takes
the *remote* tint. Panes split from it, and the tabs **New Tab**
(Ctrl+Shift+T, ⌘T) opens from it, run on the same host. **This computer** in the same list
opens a local tab again.

The host chip in the title bar follows the active tab: it shows the
machine's name and its state (*Connecting*, *Offline*…), and once
connected, its OS. Its popover has **Reconnect** and **Disconnect**.

### Saved machines

**Settings ▸ Machines** keeps the machines you use often. Each has:

- a **label**, which Lex shows for it: in the palette, the panes' headers
  and the host chip (`Build box:~/src`);
- its **host**, as you would type it after `ssh`;
- a **start directory** for its new tabs, as `~/src`; the home directory
  when empty;
- a **color**, which its panes take instead of the remote tint, so that
  production and staging look apart (it shows even with the remote tint
  off);
- **Open at launch**, for a tab on it each time Lex starts, unless one
  was restored.

A tab belongs to the host, not to the machine: changing or removing a
saved machine leaves its open tabs on that host.

## What you need

On the other machine:

- **Linux on x86-64 or arm64**, with glibc 2.27 or later (Debian 10,
  Ubuntu 18.04, RHEL 8 and later). Not Alpine or other musl systems, and
  not macOS or BSD yet.
- `sh`, `gzip` and `tar`, which every such system has. No root, no
  daemon, no open port: Lex installs nothing outside your home directory.

On this computer:

- **OpenSSH's `ssh`**: on Linux and macOS it is there, and Windows 10 1809
  and later ship it (*Settings ▸ Apps ▸ Optional features ▸ OpenSSH Client*
  when it was removed).
- **A way to log in**: a key, your ssh agent, or a password, with or
  without a code from an authenticator app.

Lex runs ssh as you would, so `~/.ssh/config` applies: `User`, `Port`,
`IdentityFile`, `ProxyJump` and the rest. Only a `RemoteCommand`, as to attach
to tmux, does not run on Lex's own connection.

### Passwords and codes

With a key or an agent, nothing asks. When ssh asks something instead (a
password, a code from your phone, the passphrase of a key, whether to
trust a host key it does not know), the question shows in the tab, and
Lex sends ssh your answer. Lex keeps no password. When ssh asks the same
again, as after a mistyped password, so does the tab, and it says so.

Lex asks only when you act: as you open a tab on the host, click
**Log In**, or come back to a tab whose link dropped. The tries Lex makes
by itself as the network comes back ask nothing, so no question waits for
you while you are away: when one would ask, the host waits until you come
back to its tab, then asks once. After **Cancel**, it waits for **Log In**.

After you log in with a password, Lex offers to **Use a Key** from then on:
it makes a key of its own (`ssh/id_ed25519` in Lex's data directory,
without a passphrase), and adds it to `~/.ssh/authorized_keys` on the host
over the open link. Its next logins ask nothing, unless the host asks for a
code as well. **Don't Ask Again** keeps it from offering for that host.

Questions in the tab need an ssh that runs the program named by
`SSH_ASKPASS` when it has no terminal, as OpenSSH 8.4 and later do; the
one some versions of Windows ship may not. When ssh asks nothing Lex can
show, the tab offers
**Log In in a Terminal…**, which opens a pane running `ssh <host> true`:
answer ssh there, and Lex connects as that pane ends.

## Files and screenshots

Drop files on a remote pane, or paste files or an image you copied, as a
screenshot: Lex sends them to the machine over its link and types their
paths there. Claude Code then attaches an image as it does on this
computer. Nothing is submitted: you press Enter.

- The pane shows how far the files are, and can cancel them. You can go on
  typing meanwhile; the paths land where the cursor is once all files
  arrived.
- Pasted text stays text, also when the clipboard holds an image of it, as
  after copying from a spreadsheet.
- Folders are not sent: pack them into an archive first.
- The files are for you alone to read (`~/.local/state/lex/uploads/`), and
  Lex deletes them once they are a week old, as the next file arrives.
  Move what you want to keep.
- A machine whose sessions started under an older Lex takes no files yet.
  Lex says so; it works once you [updated the server](#after-an-update-of-lex)
  or ended the sessions there.

## Ports

A dev server on the machine listens on that machine's `localhost`, which
your browser can't reach. Lex opens its port on this computer, over the
same link:

- **From a link**: Ctrl+click (⌘+click on macOS) the address a program
  printed in a remote pane, as `http://localhost:5173/`. Lex forwards the
  port and opens the page in your browser. It takes `localhost`,
  `127.0.0.1`, `0.0.0.0` and `[::1]`; other web and mail links open as
  they are.
- **From the host chip**: its popover lists the ports programs listen on
  there. **Open** forwards one and opens your browser, **Forward** only
  forwards it, as for a database, and **Stop** ends that. For a port that
  isn't listed, type its number.

No port opens unless you ask. One you opened stays: it works again when the
link returns, and Lex opens it again as it connects to that machine, also
after a restart, until you **Stop** it. **Disconnect**, or closing the last
tab on the machine, closes its ports meanwhile.

The port has the same number here, so `localhost` addresses inside the page
work. When a program on this computer has that number, Lex takes the next
free one, and the popover shows both (`5173 → :5174`). Ports below 1024 may
move up by 8000, as 80 to 8080.

Only this computer reaches a forwarded port, not others on your network, but
every program and user on it can, as with `ssh -L`. A machine whose sessions
started under an older Lex forwards nothing until you
[updated the server](#after-an-update-of-lex) or ended the sessions there.

## When the link drops

Lex pings the other machine every 10 seconds, and takes the link for lost
after 30 seconds without an answer: sooner than ssh, whose connection may
hang for minutes after the laptop wakes. The panes of that host then wait
under a notice that says why and when Lex tries again: at once, then
after longer and longer waits, up to two minutes. **Reconnect** tries
now. What you type while a pane waits is dropped.

When the link is back, every pane of the host shows its screen as it is,
full-screen programs included, and goes on. When the machine restarted
meanwhile, its panes come back as new shells, and offer to
[go on with their agents](features.md#agents-after-a-reboot).

## Disconnect, end, quit

- **Disconnect from host** (palette, or the host chip) closes the host's
  tabs and the link. Its sessions keep running: the next tab you open on
  it shows them again, each in a tab of its own.
- **End All Sessions on host** ends them.
- Closing a pane or a tab ends its sessions, as on this computer. While
  the host is offline, they end once Lex connects to it again, also after
  a restart of Lex.
- **Quit** leaves them running, and the next launch reopens the remote
  tabs and reattaches. **Quit and End All Sessions** ends the sessions of
  the hosts Lex is connected to as well.

## After an update of Lex

The sessions on a machine go on as you update Lex, and so does the session
server they run in, which is still the older Lex's. As you open a tab
there, Lex offers to update it: **Update** puts the new server in its
place, while shells and agents run on. The panes show their screens again
after a moment, and a `lex wait` under way goes on. Until then, and after
**Not Now**, all works as before the update of Lex. The host chip's popover
and the palette have it too, and *Settings ▸ Machines ▸ Update servers on
other machines* does it without asking.

- The new server first tries, beside the old one, whether it runs on the
  machine and can show the sessions. If it can't, the old one stays, and
  Lex says why. The sessions would end only if the new one crashed as it
  takes over.
- Connections to forwarded ports are cut, and a key pressed in that moment
  may be lost. While a file is being sent, or a program doesn't read what
  was typed, Lex asks you to try again later.
- When you use the machine from two computers, the one with the older Lex
  leaves the newer server as it is.
- Servers from before Lex could do this can't be updated: **End All
  Sessions on host** once, and the next tab starts the new one.
- **Quit and End All Sessions** also ends the sessions of machines Lex is
  connected to. When you need it to upgrade Lex on this computer, choose
  **Disconnect** in the host chip's popover first.

## On the other machine

Lex keeps everything under your home directory:

| | |
|---|---|
| `~/.local/share/lex/server/<id>/` | the server: `lex-server`, about 4 MB, and `libghostty-vt.so`. Each build of Lex has its own `<id>`; as Lex installs one, it deletes the others that nothing runs from. |
| `~/.local/state/lex/` | the server's socket and log, where its panes are in the window (nothing of what runs on your computer or other machines), which agents run (`resume.json`), `bin/lex`, the `lex` command of its shells, and `uploads/`, the files you sent |
| `~/.claude/skills/lex-panes/`, `~/.agents/skills/lex-panes/` | the skill for agents, only if you said yes to it; for Codex a marked part of `~/.codex/AGENTS.md` instead |

The server starts with the first tab and ends on its own once it has had
no session for 10 minutes. The `lex` command works in its panes, on its own
sessions: an agent there can open panes, wait for them and read them while
your computer is off
([more](addressable-panes.md#opening-panes-and-waiting-for-them)). Lex asks
once for each machine whether to install the skill that teaches them this
([more](addressable-panes.md#teaching-the-agents)).

To remove Lex from a machine, remove the skill in the host chip's popover,
end its sessions, then delete the first two directories.

### Sessions that end at logout

Some distributions have systemd end your processes when your last login
ends (`KillUserProcesses=yes` in `/etc/systemd/logind.conf`). Then the
sessions end when the link drops, as with plain ssh. Allow your processes
to outlive the login on that machine:

```sh
loginctl enable-linger
```

## Where the server comes from

Every package of Lex carries the server for Linux x86-64, and Lex copies
it to a machine over ssh the first time, compressed, about 2.5 MB.

The server for **arm64** is not in the packages, to keep them small. The
first time a tab opens on an arm64 machine, its panes say so and ask:

- **Download** gets it from Lex's release on GitHub (about 2.5 MB),
  checks it against the SHA-256 the build pinned, and keeps it in Lex's
  cache: the next arm64 machines take it from there, without asking.
- **Choose File…** takes the archive yourself:
  `lex-server-<version>-linux-arm64.tar.gz`, from the assets of a
  release of Lex. Lex checks that it holds `lex-server` and
  `libghostty-vt.so`, and that `lex-server` is a Linux program for that
  machine, then keeps it for this build of Lex.

When the download fails, as while the build's release is not published,
the panes say why and offer **Choose File…** and **Reconnect**. A build
of Lex from source has nothing to download, and offers **Choose File…**;
`go run ./tools/remoteserver -bundle amd64,arm64` before building puts
both servers in it instead.
