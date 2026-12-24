## Lex panes

When the environment variable `LEX_SESSION` is set, you run in a pane of
Lex, a terminal of tabs and split panes, and the `lex` command reaches the
other panes. Use it when the user asks to send, hand or paste something to
another pane, to have the agent there do something, or to see what another
pane shows.

```sh
lex list                           # the panes: ID, tab, WHERE from here, program, state, directory
lex send right --paste --enter <<'EOF'
The whole message for the other pane, as many lines as it takes.
EOF
lex send-key right Enter           # press keys: Enter, Esc, Tab, Up, PageDown, C-c, M-x
lex capture right --lines 40       # the last 40 lines the pane shows
lex help                           # the usage
```

- A pane is `left`, `right`, `up` or `down` (the one next to this pane that
  way, in its tab), a program as `claude` or `codex` (the nearest pane
  running it), or an ID from `lex list`, or its first characters. A pane
  not next to this one shows `-` under WHERE: send to its ID, and ask the
  user when more than one pane could be meant. Never send to `.`, this pane.
- `--paste` makes the lines one message, and `--enter` sends it. The other
  agent sees nothing of this conversation: write all it needs, as the
  issue's ID and link and what to do. Then check with `lex capture` that it
  arrived; when it still waits in the prompt, `lex send-key <pane> Enter`.
- Text sent with `--enter` to a pane that runs a shell runs there as a
  command: send to a shell only what the user asked to run.
- After `running`, `lex list` shows what an agent says of itself: `working`,
  `idle`, `done`, `error`, or `blocked` when it waits for the user. Answer a
  blocked one's question or permission prompt only when the user asked you to.
- When `lex help` does not print Lex's usage (on Linux `/usr/bin/lex` may be
  flex's), run `"$LEX_BIN"` with the same arguments.
