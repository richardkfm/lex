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
`LEX_DIR`, and Lex's executable as `LEX_BIN` (on a remote machine, that
script). The commands talk to the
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
lex split down -- npm test         # open a pane below this one that runs a command, and print its ID
lex new --name docs --dir ../docs  # open a tab with a shell in a directory
lex wait 0f62 --timeout 10m        # wait until a pane is done, or needs you
lex focus 0f62                     # show a pane to the user
lex close 0f62                     # close a pane that split or new opened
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

What types into a pane or closes it takes care not to reach the wrong one:

- `send`, `send-key` and `close` take a program's name for a pane of this
  tab only. When none there runs it, as after the Codex next to you ended,
  they do nothing and list the panes of other tabs that do, with their IDs:
  name one by its ID to mean it. From outside Lex, a name also finds the only
  pane that runs the program.
- `send` and `send-key` type nothing into a program that says it waits for
  you (`blocked` in `list`), as an agent that asks for a permission, since the
  Enter after a text would allow what it asks. They print what it waits for
  and exit with 3. `--answer` types it all the same, as the answer. `Esc` and
  `C-c`, which stop or decline, always go through. What you type in the
  window is never held back, and neither is a program that does not report
  its state.
- While you type in a pane's window, `send` and `send-key` wait until you
  ended the line or typed nothing for two seconds, so that a text does not
  end up in the middle of yours. After 30 seconds they give up, and nothing
  was sent.

## Opening panes and waiting for them

`split` opens a pane right of the one it runs in, or below it with `down`,
or next to another with `--pane`; `new` opens a tab after this one. Both
start in the current directory, or in `--dir`, run your shell, or the
command after `--`, and print the new pane's ID. One argument with spaces
is a line for `sh`: `lex split -- "npm ci && npm test"`. The focus stays
where you type, unless `--focus` is given.

They work while no window is open, on a remote machine too: the panes run
in the session server at once, and Lex shows them where they belong when it
connects.

A pane opened with a command stays when the command ended, with what it
printed, so that `wait` and `capture` can read it: its header says *Ended*,
or *Exit 1*. It goes when you close it, with `lex close`, or a day later
while no window shows it. One with a shell closes as its shell ends, like
your own.

`wait` prints how the pane ended up, and exits with a code for scripts:

| Exit code | |
|---|---|
| 0 | `done`: the shell is back at its prompt, the command ended, or the agent says it is done or idle |
| 3 | `blocked`: the agent waits for you, with what it asks for, such as `permission` |
| 4 | `failed`: the command ended with another code than 0, the agent says it failed, or the pane was closed |
| 124 | `timeout`: the time given with `--timeout` (`90`, `90s`, `10m`) is over |
| 1 | `lex` could not wait, such as for a pane that is not there |

What a program said before it was last typed into doesn't count, so you can
`send` a prompt and `wait` right after. How a program in the foreground is
doing, `wait` knows only from those that report it, as Claude Code, Codex
and OpenCode from 2.1 do. For others, `--quiet 20s` takes a program for done
once it has printed nothing for that long. `--json` gives the result with
all that `lex list --json` says of the pane.

`focus` shows a pane's tab and gives it the focus, once you haven't typed
for two seconds, or when Lex opens next. `close` ends only panes that
`split` and `new` opened: for one of yours it takes `--force`. When a
session of theirs is gone, as after a reboot, the pane goes too, unless an
agent ran in it: your own panes and those come back with a new shell
([more](features.md#agents-after-a-reboot)).

So an agent has another do some work, and reads its answer:

```sh
id=$(lex split -- claude "Review the last commit. Answer here.")
lex wait "$id" --timeout 15m && lex capture "$id" --all
lex close "$id"
```

## Teaching the agents

An agent knows nothing of `lex` until something tells it. Three switches in
the General section of the settings do on this computer, so that agents
take up "send it to the pane on the right" or "have Codex review this in a
new pane" as you would. Lex writes what they read again as it starts, so that it
follows Lex's updates, and removes it when the switch is turned off. An
agent session that started before may need a restart to see it.

- **Claude Code skill** installs a skill, `lex-panes`, in
  `~/.claude/skills` (or the `skills` of the directory `CLAUDE_CONFIG_DIR`
  names): [agents/lex-panes/SKILL.md](../agents/lex-panes/SKILL.md). A
  `lex-panes` skill of your own there stays as it is.
- **Skill for other agents** installs the same skill in `~/.agents/skills`,
  which OpenCode, Gemini CLI, Copilot CLI and others read. Lex writes no
  `AGENTS.md` for OpenCode, as with one in its directory OpenCode no longer
  reads your `~/.claude/CLAUDE.md`.
- **Codex instructions** adds a part to Codex's `AGENTS.md`, in `~/.codex`
  or `CODEX_HOME`, which Codex reads in every session:
  [agents/codex/AGENTS.md](../agents/codex/AGENTS.md), between two
  comments that mark it as Lex's. The rest of the file stays as it is, and
  a link stays a link; a file that held only Lex's part goes with it.

Another agent learns `lex` from these files too, or from `lex help`.

On a remote machine, Lex asks once, when a tab there first finds an agent:
*Install* puts the skill in `~/.claude/skills` if Claude Code ran there, Lex's
part in Codex's `AGENTS.md` if Codex did, and the skill in
`~/.agents/skills` if OpenCode, Gemini CLI or Copilot CLI did. Lex updates
them as it connects. After *Don't Install* it doesn't ask again for that machine. The
host chip's popover and the command palette install or remove it at any
time. Lex finds agents by the directories they keep in your home directory,
such as `~/.codex`, and doesn't ask about a machine that has the skill
already, as from your other computer.

The `lex` of the panes runs Lex as its command line only: `lex` alone or
`lex --version` prints the usage rather than open a window, so that an
agent trying it learns the commands. After upgrading from a Lex before
this, run **Quit and End All Sessions** once for that `lex`.

## Agents handing each other work

So one agent can hand another work, as in this loop: Claude Code plans in
the left pane, and has Codex review the plan in the right one.

```sh
lex send codex --paste --enter "Review plan.md. Write your findings to review.md, and SHIP or HOLD to status.md."
lex wait codex                       # until it is done, or asks you something
cat review.md status.md              # the whole review, which outlives the screen
```

On Windows Lex is a program of the GUI subsystem, which starts without a
console: the commands attach to the console they run in to print, and
scripts and agents, which read their output from a pipe, get it as on
Linux.
