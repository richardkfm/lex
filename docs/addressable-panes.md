# Addressable panes

[![A Claude Code session files a sub-issue in Linear and hands it to the Claude Code session in the pane below right with lex send, which takes it up, beside an Oscilloscope animation](demo.jpg)](demo.mp4)

*In the [video](demo.mp4) (25 s), a Claude Code session files a
sub-issue in Linear, then hands it with `lex send claude --paste --enter`
to the Claude Code session in the pane below right, which takes it up.
Lex, its panes and `lex send` are real; the two sessions are staged.*

Every pane has an ID, and Lex's command line addresses panes by it. In
the shell of every pane, Lex's command line is `lex`, first on the
`PATH`: a script in the data directory's `bin`, which the session server
writes as it starts (`lex.cmd` on Windows). Outside Lex's panes there is
no `lex` command (on Linux, `/usr/bin/lex` stays flex's): run Lex's
executable with the same arguments. The shell of every pane also knows
its own ID as `LEX_SESSION`, the session server's directory as
`LEX_DIR`, and Lex's executable as `LEX_BIN`. The commands talk to the
session server, so they work while the window is closed too, and a
session server of an older Lex gives panes no `lex`: run **Quit and End
All Sessions** once after upgrading.

```sh
lex list                           # the panes: ID, tab, where, program, state, directory
lex send right "npm test" --enter  # type into the pane right of this one, then Enter
lex send codex --paste < plan.md   # paste text from stdin into the pane running Codex
lex send-key 0f62 C-c              # press keys: Enter, Esc, Tab, Up, PageDown, F5, C-c, M-x…
lex capture right                  # its last lines, as many as the pane is high
lex capture codex --lines 200      # or the last 200, or --all with the scrollback
lex capture . --json               # this pane, with whether a full-screen program shows
lex help                           # the usage: lex alone, or with a word it does not know, prints it too
```

A command names a pane in one of these ways:

| | |
|---|---|
| `.` | the pane the command runs in |
| `left`, `right`, `up`, `down` | the pane next to it that way, in its tab: of those beyond its edge, the one sharing most of it |
| `codex`, `claude`, `"Claude Code"`, `git-changes`… | the pane running that program now, by its process or as its header names it, in any case; when more do, the nearest one: another than this one, in this tab, then in the tabs next to it (from outside Lex, from the tab that shows) |
| `0f6273a5b840`, `0f62` | a pane's ID, or the start of one no other pane's starts with |

`list` tells where each pane is from the one it runs in (`here`, `left`,
`right`…), and `fullscreen` for a program that shows the alternate
screen, as Codex, vim or htop do (and after `running` what the program
says of itself, if it does: `idle`, `working`, `blocked`, `done` or
`error`; `--json` has the whole of it in `status`): their screen has no scrollback, so that
`capture` reads only what they show now. A long line is one line in
`capture`, however many rows it wraps to. `send --paste` sends text in
the brackets of a paste when the program asked for them, so that Claude
Code or Codex take a prompt of several lines as one message, and
`--enter` presses Enter a moment after the text, as a key of its own,
and drops the newline that ends text from stdin, as a heredoc's.
`list --json` and `capture --json` give everything as JSON, for scripts.

## Claude Code and Codex

An agent knows nothing of `lex` until something tells it. Two switches in
the General section of the settings tell Claude Code and Codex, so that
they take up "file a sub-issue and send it to the pane on the right" as
you would. Lex writes what they read again as it starts, so that it
follows Lex's updates, and removes it when the switch is turned off. An
agent session that started before may need a restart to see it.

- **Claude Code skill** installs a skill, `lex-panes`, in
  `~/.claude/skills` (or the `skills` of the directory `CLAUDE_CONFIG_DIR`
  names): [agents/lex-panes/SKILL.md](../agents/lex-panes/SKILL.md). A
  `lex-panes` skill of your own there stays as it is.
- **Codex instructions** adds a part to Codex's `AGENTS.md`, in `~/.codex`
  or `CODEX_HOME`, which Codex reads in every session:
  [agents/codex/AGENTS.md](../agents/codex/AGENTS.md), between two
  comments that mark it as Lex's. The rest of the file stays as it is, and
  a link stays a link; a file that held only Lex's part goes with it.

Another agent learns `lex` from these files too, or from `lex help`.

The `lex` of the panes runs Lex as its command line only: `lex` alone or
`lex --version` prints the usage rather than open a window, so that an
agent trying it learns the commands. After upgrading from a Lex before
this, run **Quit and End All Sessions** once for that `lex`.

## Agents handing each other work

So one agent can hand another work, as in this loop: Claude Code plans in
the left pane, and has Codex review the plan in the right one.

```sh
"$LEX_BIN" send codex --paste --enter "Review plan.md. Write your findings to review.md, and SHIP or HOLD to status.md."
"$LEX_BIN" capture codex --lines 20   # how far it got
cat review.md status.md              # the whole review, which outlives the screen
```

On Windows Lex is a program of the GUI subsystem, which starts without a
console: the commands attach to the console they run in to print, and
scripts and agents, which read their output from a pipe, get it as on
Linux.
