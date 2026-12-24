---
name: lex-panes
description: Reach the other panes of the Lex terminal with its lex command - list them, send text, a prompt or a task to one (the pane left, right, above or below, or the one running Claude Code or Codex), press keys in it, and read what it shows. Use when LEX_SESSION is set and the user asks to send, hand, pass or paste something to another pane, to have the agent in another pane do something, or to check what another pane shows.
---

# Lex panes

<!-- Written by Lex (Settings, General: Claude Code skill). Lex keeps it up to date and removes it when the setting is turned off. -->

You run in a pane of Lex, a terminal of tabs and split panes, when the
environment variable `LEX_SESSION` is set: it holds this pane's ID. Then the
`lex` command on the `PATH` reaches the other panes. When `LEX_SESSION` is
empty you are not in Lex: say so, and do not use this skill.

## Commands

```sh
lex list                                # the panes: ID, tab, WHERE from here, program, state, directory
lex send <pane> --paste --enter "text"  # type text into a pane as one paste, then press Enter
lex send <pane> --paste --enter < file  # the same, with the text from stdin
lex send-key <pane> Enter               # press keys: Enter, Esc, Tab, Up, PageDown, F5, C-c, M-x
lex capture <pane> --lines 40           # the last 40 lines the pane shows
lex help                                # the usage
```

## Naming a pane

- `left`, `right`, `up`, `down`: the pane next to this one that way, in this
  tab. "The pane on the right" is `right`, "the pane below" is `down`.
- `claude`, `codex`, `"Claude Code"`, or any program as `lex list` names it:
  the nearest pane running it, other than this one.
- An ID from `lex list`, or its first few characters.
- `.` is this pane: never send to it.

A pane that is not next to this one, as "the pane below right", shows `-`
under WHERE in `lex list`. Pick it by its tab, program and directory, and
send to its ID. When more than one pane could be meant, ask the user which.

## Handing work to another agent

First write the whole message for the other agent: it sees nothing of this
conversation. Name the issue (ID and link), what to do, and where to write
what it finds. Then send it with `--paste --enter`, the text in a quoted
heredoc so that the shell leaves it as it is:

```sh
lex send right --paste --enter <<'EOF'
Take up LIN-123 (https://linear.app/...): ...
EOF
```

`--paste` makes the lines one message: without it each newline is an Enter,
which sends a line at a time. `--enter` sends the message, a moment after
the text.

Then check that it arrived: `lex capture right --lines 30`. When the text
still waits in the other agent's prompt, press `lex send-key right Enter`.

Text sent with `--enter` to a pane that runs a shell runs there as a command:
send to a shell only what the user asked to run, and look at `lex list`'s
PROGRAM first when unsure what a pane runs.

After `running`, `lex list` shows what an agent says of itself: `working`,
`idle` or `done` when it takes a new message, `error`, or `blocked` when it
waits for the user. Tell the user of a blocked one, and answer its question
or permission prompt only when the user asked you to.

## When lex does not answer as Lex

- On Linux, `/usr/bin/lex` may be flex's. When `lex help` does not print
  Lex's usage, run `"$LEX_BIN"` with the same arguments.
- "no session server runs" or "the session server is of an older Lex": tell
  the user to run Quit and End All Sessions in Lex once, then open it again.
