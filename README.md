# claude-status

Claude Code works for minutes at a time, and the plan lives only in its head and a scrolling
transcript. You can't see at a glance where it is, what it's waiting on you for, or what
comes next, and steering it means interrupting.

claude-status gives a session a live plan you can see and talk to. Claude keeps a short
Markdown file with the goal, what waits on you, and a checklist of steps. A terminal pane
beside the session redraws it whenever it changes. Type a request into the pane and it is
queued for Claude: picked up at the end of the current turn, or at once if the session is
idle. A Stop hook keeps Claude honest: a turn can't end while the plan is stale or
contradicts itself.

![The status pane: a request typed into it is delivered to Claude and becomes a step in the plan](demo/demo.gif)

<sub>The recording replays a scripted session; `demo/demo.tape` records it again with [vhs](https://github.com/charmbracelet/vhs).</sub>

Works with any terminal multiplexer (tmux, Rex, a second terminal window); needs Python 3.10+
and Claude Code. MIT licensed.

```
  Fix the login redirect

  ? WAITING ON YOU
    • Redirect to the home page or the last visited page?

  ✓ 1 done: Reproduce the bug
  ✓ Write a failing test
  ▶ Patch the redirect
      ○ Keep the query string
  ○ Run the full test suite
 ┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄
 ▸ also check the logout redirect
 ────────────────────────────────────────
 ❯
 ────────────────────────────────────────
   updated 12s ago
```

## Files

- `bin/claude-status <session id>` is the viewer, written with Python's curses. It shows
  `~/.claude/status/<session id>.md` and folds finished steps into one line. It scrolls with
  the mouse wheel and PgUp/PgDn. A line you type is appended to `<session id>.inbox`, and ↑/↓
  bring back earlier lines.
- `bin/claude-inbox-wait <session id>` exits as soon as the inbox has something in it, taking
  the requests out and printing them. Claude runs it as a background command, so Claude Code
  wakes the session with the requests when the command ends.
- `hooks/status-gate.py` is a Stop hook. Once a session has a status file, the hook blocks the
  end of a turn in three cases:
  - the turn did more than read files and the status file wasn't rewritten after the turn's last non-reading tool call;
  - the inbox holds requests, which the hook then hands to Claude and removes from the inbox;
  - `claude-inbox-wait` isn't running;
  - the steps contradict themselves: more than one top-level step is `[>]`, a step isn't `[x]`
    although all its substeps are, or a step is `[x]` while a substep is still `[>]`. The viewer
    marks such steps with a red `!`.

## Status file

```markdown
# Goal
One line.

# Waiting on you
- A question or decision for you
  - An option, nested under it

# Steps
- [x] Done
- [>] Current
  - [ ] A substep
- [ ] Planned
```

## Install

Clone the repo and link the files into `~/.claude`:

```sh
git clone https://github.com/naorlov/claude-status ~/Personal/claude-status
mkdir -p ~/.claude/bin ~/.claude/hooks ~/.claude/status
ln -s ~/Personal/claude-status/bin/claude-status ~/.claude/bin/
ln -s ~/Personal/claude-status/bin/claude-inbox-wait ~/.claude/bin/
ln -s ~/Personal/claude-status/hooks/status-gate.py ~/.claude/hooks/
```

Register the hook in `~/.claude/settings.json`:

```json
{
  "hooks": {
    "Stop": [{ "hooks": [{ "type": "command", "command": "~/.claude/hooks/status-gate.py" }] }]
  }
}
```

Optionally, install the `status-pane-inbox` plugin. It hands what you type in the pane to the
session as a prompt the moment the session is idle, so Claude no longer has to keep
`claude-inbox-wait` running in the background, and the hook stops asking for it. In a
terminal session:

```
/plugin install status-pane-inbox --marketplace naorlov/claude-status
```

Tell Claude how to use it in `~/.claude/CLAUDE.md`:

```markdown
## Live session status

When the user asks to watch the session's status, write
`~/.claude/status/$CLAUDE_CODE_SESSION_ID.md`: a `# Goal` line, a `# Waiting on you` list,
and a `# Steps` checklist of `- [x]` done, `- [>]` current and `- [ ]` planned items, one
short line each, with substeps indented under the current step. Keep finished steps in the
file; the viewer folds them. Show it in a pane beside yours with
`~/.claude/bin/claude-status <session id>`.
Once the file exists, the `status-gate` Stop hook won't let a turn that used tools end until
the file is rewritten after the turn's last tool call (reading files doesn't count). What the
user types in the pane is queued in `<session id>.inbox`; claude-inbox-wait or the status-gate hook hands it to
you and empties the inbox, so move each item into the status and ask the user about it in
your reply. To be woken by a request queued after your turn ends, keep
`~/.claude/bin/claude-inbox-wait <session id>`
running with Bash `run_in_background`: it exits when the inbox fills, and the hook won't let
a turn end without it. If the status-pane-inbox plugin is installed, it does this itself, so start
`claude-inbox-wait` only when the hook asks for it. The inbox is for what the user types in the pane; to ask another Claude
session for something, use SendMessage, never its inbox file. Write the status at each step,
not only at the end, since the user watches it live. A handoff or summary written for a later
session ends with the status file copied word for word, so the agreed steps survive a restart.
```

Open the pane in any terminal multiplexer, for example `tmux split-window -h
~/.claude/bin/claude-status <session id>`. With no session ID, the viewer follows the most
recently updated status file.

## Starting Claude with its status pane from Rex

In [Rex](https://www.superlogical.com/rex), `rex/claude-with-status.lua` defines an action
that starts Claude in the focused pane and opens its status pane to the right. If the pane
already runs Claude, for example after you closed its status pane, it only reopens the status
pane. Claude is
told to keep the status from its first reply. Load it in `~/.config/rex/init.lua`, bind a
key, and run `rex config reload`:

```lua
dofile(os.getenv("HOME") .. "/Personal/claude-status/rex/claude-with-status.lua")

rex.bind("cmd+u", "claude_with_status")
```
