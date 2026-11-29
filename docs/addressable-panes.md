# Addressable panes

[![A Claude Code session files a sub-issue in Linear and hands it to the Claude Code session in the pane below right with Lex send, which takes it up, beside an Oscilloscope animation](demo.jpg)](demo.mp4)

*In the [video](demo.mp4) (25 s), a Claude Code session files a
sub-issue in Linear, then hands it with `Lex send claude --paste --enter`
to the Claude Code session in the pane below right, which takes it up.
Lex, its panes and `Lex send` are real; the two sessions are staged.*

Every pane has an ID, and Lex's command line addresses panes by it. The
shell of every pane knows its own ID as `LEX_SESSION`, the session
server's directory as `LEX_DIR`, and Lex itself as `LEX_BIN`, so that a
command finds Lex where it is not on the `PATH`. The commands talk to
the session server, so they work while the window is closed too.

```sh
Lex list                           # the panes: ID, tab, where, program, state, directory
Lex send right "npm test" --enter  # type into the pane right of this one, then Enter
Lex send codex --paste < plan.md   # paste text from stdin into the pane running Codex
Lex send-key 0f62 C-c              # press keys: Enter, Esc, Tab, Up, PageDown, F5, C-c, M-x…
Lex capture right                  # its last lines, as many as the pane is high
Lex capture codex --lines 200      # or the last 200, or --all with the scrollback
Lex capture . --json               # this pane, with whether a full-screen program shows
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
screen, as Codex, vim or htop do: their screen has no scrollback, so that
`capture` reads only what they show now. A long line is one line in
`capture`, however many rows it wraps to. `send --paste` sends text in
the brackets of a paste when the program asked for them, so that Claude
Code or Codex take a prompt of several lines as one message, and
`--enter` presses Enter a moment after the text, as a key of its own.
`list --json` and `capture --json` give everything as JSON, for scripts.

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
