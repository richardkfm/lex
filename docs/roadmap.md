# Roadmap

Lex is mainly for **agents working on remote machines**: you start Claude
Code or Codex there, close the laptop, and come back to them. This plan
puts first what that needs. It follows a look at Rex, herdr, cmux, Zellij
and workmux in December 2026.

The versions give the order, not dates. Sizes are guesses: **S** is one
pull request, **M** a few, **L** a project of phases.

| Version | You can then… |
|---|---|
| **0.13** | see which agent on which machine waits for you, and go there |
| **0.14** | give a remote agent a screenshot, and open the site it runs |
| **0.15** | let agents open panes, start other agents and wait for them |
| **0.16** | lose nothing to a reboot or an upgrade of Lex |
| **0.17** | start a task on its own branch in one step |

## 0.13: Know which agent needs you

Today Lex shows that a program prints, finished or rang the bell. It can't
tell an agent at work from one that waits for a permission.

1. **Read program status (OSC 7501)**: done. Programs report `working`,
   `blocked`, `done`, `idle` or `error`. The session server reads it and
   answers the query, so that the state is kept on the machine while your
   computer is away. *(Rex, Zellij)*
2. **Show it**: done, in the pane's header, on the tab, where the most
   urgent state wins, and on the host chip. *(Rex, herdr, cmux)*
3. **Notify**: done, when an agent is blocked, failed or done out of sight,
   with the machine's name. After a reconnect, one notification sums up
   what happened meanwhile. *(Rex, herdr, cmux)*
4. **Next Waiting Pane**: done, a shortcut to the pane that has waited
   longest, on any machine. *(cmux, Zellij)*
5. **Find in a pane**: done, on the screen and in the scrollback. *(cmux)*

**Done when** Claude Code asks for a permission on a remote machine, Lex
notifies you, one shortcut takes you there, and the same holds after the
laptop slept in between.

## 0.14: Work on a remote machine as if it were here

1. **Files and screenshots**: done. Drop a file on a remote pane or paste an
   image, and Lex uploads it over its link and types the path. *(Rex, cmux)*
2. **Port forwarding**: done. Open a dev server of the machine on localhost,
   from the host chip or its link in a pane, over the same link; it returns
   with the link. *(Rex)*

**Done when** you paste a screenshot into Claude Code on a remote machine
and open the page it changed in your own browser, without `scp` or
`ssh -L`.

## 0.15: Let agents run their own panes

`lex` works in remote panes, and now opens panes there too.

1. **`lex wait`**: done. Block until a pane is done, blocked or exits, with the
   result as the exit code, and the state in `lex list`. *(Rex, herdr, Zellij)*
2. **`lex split`, `new`, `close`, `focus`**: done. Open a pane with a command in
   a directory, and print its ID. They work while no window is open: Lex
   shows the panes when it connects. *(Rex, herdr, Zellij)*
3. **Teach the agents**: done. The Claude Code skill and Codex's instructions
   cover both, a shared skill teaches OpenCode, Gemini CLI and Copilot CLI, and
   Lex asks once for each remote machine whether to install them there.

**Done when** an agent on a remote machine starts a second one beside it,
waits for it and reads its answer, while your computer is off.

## 0.16: Survive reboots and upgrades

1. **Resume agents**, M: when a machine restarted, its panes come back as
   new shells in their directories. Each then offers to go on with its
   agent's session (`claude --resume <id>`, `codex resume <id>`): a button
   first, by itself only if you turn that on. Rex's Program Resume Protocol
   (OSC 7577) is worth a look for this. *(Rex, herdr, cmux)*
2. **Upgrade without ending sessions**, L: today you run *Quit and End All
   Sessions* before an upgrade, which ends the agents' work. A new server
   would take over the old one's terminals. herdr has this as an
   experiment; try it on Linux servers first. *(herdr)*

**Done when** a remote machine reboots and its agents go on after a click
each, and an upgrade of Lex ends no session on a Linux machine.

## 0.17: One task, one branch, one tab

1. **Saved layouts**, M: keep a tab's splits, directories and commands under
   a name, and open it on any machine. *(Zellij, workmux)*
2. **Worktree tabs**, M: a tab on a new git worktree and branch, with an
   agent in it. Cleaning up never deletes the branch or work that isn't
   committed. *(herdr, workmux)*

**Done when** two agents work on two branches of one repository on one
machine, each started from the palette in one step.

## Later, when needed

- **More remote machines**: macOS, then Alpine and other musl systems. (M each)
- **A message to your phone** when an agent is blocked and your computer is
  off: the server runs a command of yours, such as a push service's. (S)
- **Custom shortcuts.** (S–M, Rex)
- **Jump between prompts, copy the last command's output** (OSC 133). (M, Zellij)
- **Click a file path** to open it. (S here, M for remote files, Zellij)
- **Branch and pull request** of a pane in its header or tab. (M, cmux)
- **Images in panes** (Kitty graphics): refused now, as the snapshot that
  brings a pane back has none. (L, Zellij)
- **Builds for Intel Macs and arm64 Linux.** (S–M)

## Not planned

- **A browser in a pane** (cmux): Lex is small because it has no webview.
  Port forwarding covers the need with your own browser.
- **Plugins or a scripting language** (herdr, Rex): `lex` and the shell do
  most of it.
- **A phone app or web client** (Rex, Zellij): a product of its own, with
  its own security questions.

## To check by hand, before 0.13

Remote sessions are tested automatically, but these need real machines:

- [ ] A host with a password and a one-time code, from Linux and macOS.
- [ ] The same from Windows: whether its `ssh.exe` asks in the tab, or the
  terminal fallback shows.
- [ ] A saved machine with a color and *Open at launch*, after a restart.
- [ ] The fixes of 0.12.0 on a real Windows computer: a stalled window, a
  lost server, a dropped link.
- [x] That Claude Code sends OSC 7501: 2.1.357 does, once the terminal
  answered its query.
- [ ] That Codex does, and that both do in panes on Windows, whose console
  stands between them and Lex.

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
