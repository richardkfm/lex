# Roadmap

What Lex could do next, in order, after a look at Rex, herdr, cmux, Zellij
and workmux in December 2026. It is a plan, not a promise: versions are
an order, not dates. Sizes are guesses: **S** is one pull request, **M** a
few, **L** a project of phases, as remote sessions were.

Lex is a terminal whose sessions outlive it, on Windows, Linux and macOS,
where people and agents work side by side. What fits that comes first.

## Next: know which pane needs you

Lex shows that a program prints, finished or rang the bell. It cannot tell
an agent at work from one waiting for a permission. The other tools can.

| | Size | From |
|---|---|---|
| **Program status (OSC 7501).** Programs report `working`, `blocked`, `done`, `idle` or `error`, and why they are blocked. Claude Code and Codex are reported to send it already. The session server reads it from the pane's output and answers the query, so it works for remote panes and while the window is closed. | M | Rex, Zellij |
| **Show it**: in the pane's header and the tab, the most urgent state of a tab's panes first, and a notification when a pane is blocked or done out of sight. | S | Rex, herdr, cmux |
| **Next Waiting Pane**: a shortcut and a palette command that jump to the pane that waits longest, across tabs and machines. | S | cmux, Zellij |
| **`lex wait`**: block until a pane is done, blocked or exits, with its result as the exit code, and `status` in `lex list`. Agents then stop polling `capture`. Update the Claude Code skill and Codex's instructions with it. | M | Rex, herdr, Zellij |
| **Find in a pane** (screen and scrollback). MyGo's terminal has the search already (`Search`, `SearchNext`, `SearchPrevious`); Lex needs the bar and the shortcuts. | S | cmux |

An agent that sends no status keeps today's dots. Reading its screen for
known prompts, as herdr does, needs rules that follow every agent's
updates, so it waits until OSC 7501 proves not enough.

## Then: agents build their own workspace, and survive a reboot

| | Size | From |
|---|---|---|
| **`lex split`, `lex new`, `lex close`, `lex focus`**: open a pane beside another with a command in a directory, and print its ID. Today `lex` only drives panes that exist. | M | Rex, herdr, Zellij |
| **Resume agents after a reboot.** The layout and directories come back today, with new shells. Offer to start the agent's own session again (`claude --resume <id>`, `codex resume <id>`), by a button in the pane and never unasked at first. Look at Rex's Program Resume Protocol (OSC 7577) for how a program reports its command. | M | Rex, herdr, cmux |
| **Saved layouts**: save a tab's splits, directories and commands under a name, and open it from the palette or `lex`. | M | Zellij, workmux |
| **Worktree tabs**: a tab on a new git worktree and branch, with an agent in it, and a cleanup that never deletes the branch or uncommitted work. Builds on the two above. | M | herdr, workmux |

## After that: remote work without a second tool

| | Size | From |
|---|---|---|
| **Port forwarding**: open a remote dev server on localhost, from the host chip, over the link that is there. | M | Rex |
| **Files and screenshots into remote panes**: drop a file or paste an image, Lex uploads it and types its path. This is what sharing a screenshot with a remote agent lacks. | M | Rex, cmux |
| **More remote machines**: macOS first, then Alpine and other musl systems. | M each | |

## Later, when asked for

- **Custom shortcuts.** (S–M, Rex)
- **Commands as units**: jump between prompts, copy the last command's
  output, by the marks of OSC 133. (M, Zellij)
- **Click a file path** to open it in your editor. MyGo's terminal has the
  hook (`OpenLink`); remote paths need thought. (S, Zellij)
- **Branch and pull request** of a pane's directory in its header or tab. (M, cmux)
- **Images in panes** (Kitty graphics). Lex refuses them now, because the
  snapshot that brings a pane back has none. (L, Zellij)
- **Builds for Intel Macs and arm64 Linux.** (S–M)

## Not planned

- **A browser in a pane** (cmux): Lex is small because it has no webview.
- **Plugins, or a scripting language** (herdr, Rex): the `lex` command and
  the shell do most of it. To be looked at again once `lex split` and
  `lex wait` are there.
- **A phone app or web client** (Rex, Zellij): a product of its own, with
  its own security questions.

## To check by hand

Remote sessions are tested automatically, but these need real machines:

- [ ] A host with a password and a one-time code, from Linux and macOS.
- [ ] The same from Windows: whether its `ssh.exe` asks in the tab, or the
  terminal fallback shows.
- [ ] A saved machine with a color and *Open at launch*, after a restart.
- [ ] The fixes of 0.12.0 on a real Windows computer: a stalled window, a
  lost server, a dropped link.

## Sources

- Rex: [release](https://www.superlogical.com/updates/rex-available-to-everyone),
  [command line](https://www.superlogical.com/rex/docs/reference/cli),
  [Program Status Protocol](https://www.superlogical.com/rex/docs/build/program-status),
  [Program Resume Protocol](https://www.superlogical.com/rex/docs/build/program-resume)
- herdr: [README](https://github.com/herdrdev/herdr),
  [agents](https://herdr.dev/docs/agents/),
  [session state](https://herdr.dev/docs/session-state/)
- cmux: [README](https://github.com/manaflow-ai/cmux)
- Zellij: [0.44](https://zellij.dev/news/remote-sessions-windows-cli/),
  [0.45](https://zellij.dev/news/nested-sessions-kitty-graphics-new-ui/),
  [0.46](https://zellij.dev/news/terminal-inbox-session-previews/),
  [who sends OSC 7501](https://zellij.dev/documentation/inbox-integrations.html)
- [workmux](https://github.com/raine/workmux)
