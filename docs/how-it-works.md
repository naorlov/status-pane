# How pitwall works

pitwall has four parts that share one set of files under `~/.local/state/pitwall/` (`$XDG_STATE_HOME/pitwall/` when that is set):

- `bin/pitwall` is the viewer, a curses program that draws the status and takes what you type.
- `hooks/pitwall-gate.py` is a Stop hook that keeps the status file current, for Claude Code and Kimi Code alike.
- `plugin/` (`pitwall-inbox`) and `bin/pitwall-inbox-wait` hand what you type to Claude. Kimi Code has no plugin, and the Stop hook does what it can in their place.
- `request-view-plugin/` (`pitwall-request-view`) draws a delivered request in the chat as you typed it.

## The files

All are named after the Claude session id.

| File | Written by | Holds |
| --- | --- | --- |
| `<id>.md` | Claude | The status: `# Goal`, `# Waiting on you`, `# Steps` |
| `<id>.inbox` | viewer | Requests you sent that Claude hasn't been given yet, one per line, with each `@N` already followed by its item's text |
| `<id>.delivered` | plugin or waiter | Requests handed to Claude, shown dimmed until Claude next rewrites the status; the viewer then deletes the file |
| `<id>.history` | viewer | What you sent, as typed, for ↑/↓ |
| `<id>.draft` | viewer | A half-typed line, saved on every key |
| `<id>.images/N.png` | viewer | Pasted images; a request carries their paths |
| `<id>.times` | viewer | When each step was first seen current and finished, for the durations in the right margin |
| `<id>.plan` | Claude | A plan under review, in Markdown; while it exists the pane shows it in place of the status |
| `<id>.plan.<n>.approved`, `<id>.plan.<n>.rejected` | viewer | A plan once decided, renamed from `<id>.plan` and numbered so none replaces another; Esc in the plan view lists them |
| `<id>.pause` | viewer | Asks Claude to stop after the tool call it is running; `/pause` writes it, and `/resume` cancels it |
| `<id>.paused` | plugin or viewer | The pause took effect: the plugin renames `<id>.pause` to it as it ends the turn, the viewer when the turn ended without a tool call; `/resume` deletes it and queues a request to carry on |
| `<id>.waiter.pid` | plugin or waiter | The pid of whatever delivers the inbox, so the hook knows something will |

## Delivering a request

1. You type a line in the pane and press Enter. The viewer replaces each `@N` with `@N ("item text")`, so the reference still means the same item after the plan changes, and appends the line to `<id>.inbox`.
2. The `pitwall-inbox` plugin checks the inbox. Only when the session is idle does it rename the inbox to `<id>.inbox.taken`, submit its lines as a prompt, and append them to `<id>.delivered`. Renaming first means a line typed meanwhile goes into a fresh inbox instead of being lost.
3. Without the plugin, `pitwall-inbox-wait`, run in the background, does the same: it waits until the inbox has something in it, prints it, and exits, which wakes the session.
4. Whenever a turn ends with requests in the inbox, `pitwall-gate.py` hands them over itself, even with the plugin running. The plugin waits for an idle session, and a run of back-to-back turns, such as subagent reports arriving one after another, can put that off for long. The chat then shows them as a Stop hook message rather than as typed.

5. While Claude works, the plugin's `tool.call` hook takes the inbox after every tool call and hands its requests to Claude as context on that call's result, which Claude reads on its next step. The plugin keeps them by the call's `tool_use_id` and draws them under that call's result in the chat. With nothing queued, it leaves the result alone.

Each way moves the requests to `<id>.delivered`, so the pane can tell what Claude has: a request still in the inbox shows `▶` and counts in the footer as not yet seen by Claude, and a delivered one shows `▷`, dimmed, with `✓` in the right margin.

## The Stop hook

`pitwall-gate.py` blocks the end of a turn, and says why, when the turn did more than read files and any of these is true:

- The status file wasn't rewritten with Write or Edit after the turn's last tool call that did more than read.
- Nothing will deliver the inbox.
- The steps contradict themselves.

It loads the viewer script as a module, so it uses the viewer's `parse` and `contradictions` rather than copies of them.

The checks are the same for every agent. `--agent` picks the adapter that reads the turn's tool calls and gives the block: `Claude` reads the transcript Claude Code names and prints `{"decision":"block"}`, and `Kimi` reads Kimi Code's `wire.jsonl` and exits with code 2 and the reasons on stderr. A turn the user paused from the pane is not gated.

## Kimi Code

Kimi Code runs the hooks `install.sh` appends to `~/.kimi-code/config.toml`, each with `--agent kimi`. With no plugin, the gate does three jobs, by the payload's `hook_event_name`:

- `Stop`: the checks above, on the `tool.call` records of `wire.jsonl` since the last `turn.prompt` the user typed. A Stop hook's continuation is a turn of its own there, with `origin.kind` `system_trigger`, but no new prompt. The path of a Write or Edit is the call's `display.path`, which Kimi has resolved; `args.path` is as the model passed it, often relative. Kimi also fires Stop for a subagent, with the subagent's transcript, `agents/<name>/wire.jsonl`, which the gate ignores. It never asks for `pitwall-inbox-wait`: nothing wakes an idle Kimi session.
- `PostToolUse`, for Write and Edit: when the call wrote this session's status file, it takes the inbox and appends its requests to the call's result as `updatedToolOutput`. The hook is given only a result's first 2000 characters, so a longer result is left alone. The payload doesn't say which agent made the call, which is why only status writes carry requests: only the main agent writes the status file.
- `PreToolUse`: while `<id>.pause` exists, it denies every call, subagents' too, with a reason that tells Kimi to end its turn. The viewer renames the file to `<id>.paused` once the session is idle.

`pitwall-start.sh --agent kimi` answers Kimi's `SessionStart` with JSON. Kimi fires it at a TUI session's first prompt, when the session is created, and in `kimi -p` too, so a print-mode run gets a status file as well. A Kimi session id starts with `session_`, and so do its files.

## The viewer, from file to screen

Each pass of the main loop in `main()` runs these stages, then waits up to half a second for a key:

```
<id>.md ──parse──▶ Status ──render──▶ lines ──wrapped──▶ rows ──visible_rows──▶ shown rows ──draw──▶ screen
                                                                                     ▲
                       inbox, delivered, draft, times, folds opened ─────────────────┘
```

### parse: text to `Status`

`parse()` reads the file line by line and keeps the current section from the last `#` heading.

- **Goal** collects lines.
- **Waiting on you** keeps each `- ` item. An indented one is an option of the item above, and a line that isn't an item continues the one above.
- **Steps** matches `- [x]`, `- [>]`, `- [~]` and `- [ ]`. An indented step becomes a substep of the last top-level step.

While the input line holds an `@`, the viewer doesn't reparse, so the `@N` labels keep pointing at the same items.

### render: `Status` to lines

`render()` turns the status into a list of `Row`s: `text`, `attr` (curses colour and style), `label` (the `@N`, or empty) and `margin_note` (a duration or fold arrow, or empty). Indentation is part of `text`. Along the way it builds:

- **`numbered_items`**: the text of every question, option, step and substep shown, in screen order. `@N` refers to item N in this list, and an option's entry is `question › option`.
- **`fold_key_by_line`**: which fold a click on a given line toggles.

What it emits, in order:

1. The goal, bold, then a blank line.
2. `? WAITING ON YOU`, then each question as `• text` at column 0 and its options as `◦ text` three columns in. A blank line follows a question that has options.
3. The steps, through `add_steps()`:
   - A run of finished steps folds into one `✓ N done: a · b…` line, cut to fit one row with `▶` in its margin. The fold covers every step of the run but its last. Top-level runs fold from two steps, substep runs from three.
   - An opened fold (its key is in `opened_folds`) has no line of its own. Its steps show with `▼` beside the first, and a click on any of them folds the run again.
   - Each other step gets its mark (`✓ ▶ ▷ ○`, or a red `!` when it contradicts itself) and its duration from `StepTimes`.
   - Only the current step, `[>]` or `[~]`, shows its substeps, three columns in.
4. Under any item that a pending request names with `@N`, the words of that request, in cyan: `▶` while queued, `▷` dimmed with `✓` in the margin once delivered. A request that only picks an option (`picked_option()`) draws no line: its question shows that option alone, underlined, with the `✓` once delivered.

### wrapped: lines to rows

`wrapped()` breaks each line to the width of the text area. Continuation rows are indented two columns past the line's own indent. The label and margin note stay on the first row only.

Each row also carries, in `links`, the URLs it shows, found by `urls_in()` and placed by `wrapped_links()`: a URL wrapped onto several rows is in each row as the whole URL, with the columns of its piece. The draft and Later editors do the same in their own layout.

### visible_rows: what fits, and what stays pinned

Given the scroll offset and the height available, `visible_rows()` decides what to show:

- Once the top of the Waiting on you section scrolls to the top of the pane, the whole section stays pinned there, provided it takes less than half the height. The rest of the status scrolls under it.
- The last heading scrolled past (an unindented line, such as the current step above its substeps) is pinned too, underlined.
- A dotted rule ends the pinned rows. Pinned rows take rows of their own and never cover the rows below them.

`scroll_limit()` finds the furthest scroll that still brings the last row into view.

### draw: rows to columns

```
col 0      4                                                 W-4      W-1
    │ @12 │ ▶ Current step text, wrapped within the text area  │  │  3m │
    └─┬───┘                                                    └──┬────┘
   label gutter (LABEL_GUTTER_WIDTH = 4):                  right margin (RIGHT_MARGIN_WIDTH = 4):
   @N right-aligned in 3 columns, then a blank one          a blank column, then the margin note,
   ↑/↓ scroll arrows at column 0 when no label is there     right-aligned in 3 columns
```

- Text starts at column 4 and stops four columns short of the right edge, so the labels and margin notes appear or disappear without moving any text.
- `usable_size()` returns the width less the right margin, and every other width is worked out from it.

### Links

curses can't write OSC 8 hyperlinks: it would print the escape as text. So each frame, after everything is drawn:

1. `draw()` has listed each URL piece of the body it drew. `links_shown()` reads the screen's rows back and keeps the parts still shown, since a box may cover them, and adds any other URL on screen, such as one in a box, as a link of its own. The input area is left out.
2. `underline_links()` underlines them, keeping their colours, and returns their attributes cell by cell. These curses calls move its cursor, so it is put back before the refresh.
3. After `screen.refresh()`, `write_hyperlinks()` writes each piece's text again over itself, with the same attributes, inside `ESC ]8;id=…;<url> ESC \`. The characters don't change, so curses' picture of the screen stays true, and the terminal opens the whole URL from any piece. The cursor and attributes are saved and restored around it (`ESC 7`, `ESC 8`), with the cursor hidden meanwhile.

Underlining also keeps a link from outliving its text: a cell that stops being a link loses its underline, so curses writes it again, without the link.

Below the status is the bottom area, fixed to the foot of the pane:

1. Requests that name no item on screen, if any, under a dotted rule.
2. A rule, the input line (`❯`), wrapped as you type, and another rule.
3. The footer: how long ago the status changed, whether Claude is working, waiting on a dialog or idle, and a hint. The hint depends on what is open: the answer box's keys, "not updating while the input has @", or "Tab to answer · type @…".

### The answer box

When the last `@N` before the cursor names a question, `answer_box_at_cursor()` returns an `AnswerBox`. It is drawn over the bottom of the status, just above the input line, from the pane's left edge. The box shows the question, its options with `❯` at the chosen one, and a hint:

- `@N` of a question: ↑/↓ choose an option, and Enter sends the line with that option's text after the `@N`. Typing on hides the box, and what you type becomes an answer of your own.
- `@N` of an option: the box opens with that option chosen, and words after the `@N` are a comment on it. ↑/↓ rewrite the `@N` to another option's number, so the comment stays.
- Tab types `@N ` of the first question, and Tab or Shift+Tab right after it moves to the next or previous question.
- Esc hides the box until the line is edited. `ESCDELAY` is set to 25 ms, so a bare Esc doesn't hold back the keys typed after it.

### Keys and the mouse

The viewer turns on SGR mouse reports itself, because the curses some Pythons link lacks wheel-down. `read_mouse_report()` reads a report and `parse_mouse_report()` turns it into rows to scroll or a clicked row. A click on a row that `fold_key_by_line` knows opens or folds that run of steps. Ctrl+O opens every fold, or folds them all when all are open.

A press of the left button on a link drawn in the last frame is noted rather than handled; a release on the same cell opens the link with `open`, or `xdg-open` on Linux, as Kimi Code does. `link_opener()` finds that command only where the pane runs on the user's own machine: not over SSH, and on Linux only with a display. In an editor, a click places the caret instead.

The rest goes to `InputLine.press()`: editing keys, ↑/↓ through history, Ctrl+V to paste an image, and Enter to queue the line.

### Selection in the status view

With selection on (Ctrl+R, `/select`, or `PITWALL_SELECTION=on`), `main()` keeps `selected_key`, the text of the selected item, or `FOLD_SELECTION_PREFIX` and a fold key for a fold line, so the selection stays on its item when the status is rewritten; an item that is gone gives way to its question, if it was an option, or to the current step. `render()` takes it as `selected`, draws that line in reverse video and leaves the comment placeholder under it, and returns the keys that can be selected in screen order, which ↑/↓ walk. The placeholder and the comment typed in its place work as in plan mode, below.

### Tabs

`tab_bar()` draws the top line, Status, Plan, Changes and Later, and returns where each tab sits so a click on row 0 can open it; `draw()` takes a header row as a list of segments, each with its own attributes. Which tab is shown is `plan_shown`, `changes_shown` and `later_shown`; Ctrl+T steps from the one shown to the next. A rule follows the header in every tab.

### Later tab

`repo_ideas_dir()` names the list after the main worktree of the session's working directory, from `git rev-parse --git-common-dir`, so every worktree of a repo shares it; the working directory comes from `SessionChanges`, which reads it from either agent's records. `IdeasEditor` is a `DraftEditor` whose lines show each idea's file through `idea_editor_lines()`, its first line as a `- ` bullet and the rest indented. `save()` cuts the lines into ideas with `idea_blocks()` and matches them to the ideas as last saved with `difflib`, so an edit rewrites only its own idea's file, a bullet with new text gets a file from `add_idea()`, named by the time and created without overwriting, and an emptied or merged idea's file goes to `dropped/` through `drop_idea()`. `read_if_changed()` compares `ideas_listing()`, each file's name and mtime, with the one last read or written, and reads the list again when another writer changed it, the caret staying on its idea. Ctrl+A renames the caret's idea to the next `<id>.plan.draft.<n>` and writes the idea's name beside it in `<draft>.idea`, by which `/discard` and `/stash` put it back under that name; `/ready` forgets it. `move_to_unused_name()` does every move, so none replaces a file. Drafts in Claude Code's old `plan-drafts/` move into the list once per project the pane sees.

### Changes tab

`SessionChanges.read()` runs in a background thread at most once a second. Its repos are the working directory's, touched from the transcript's first record since Claude often edits through Bash, and those of the files `Write` and `Edit` touched outside `PITWALL_STATE_DIR`; a repo with nothing changed is left out. For each repo it finds the uncommitted files, the session's commits since the base kept in `<id>.repos`, and `read_files_since_review()`: every file changed since that base, each a `ChangesTabFile` whose `base` is the blob recorded in `<id>.reviewed` by Ctrl+Y (`mark_reviewed()`, with `git hash-object -w`) or else the base commit. `file_diff()` diffs one file from its base, or against HEAD in the uncommitted scope, and `file_diff_document()` turns it into Markdown for `render_plan()`, with `add_hunks()` shared with `diff_document()` for a whole commit. Ctrl+Y on a hunk applies just that hunk to the file's base (`base_content()`, `with_hunk_applied()`) and records the result as the file's reviewed blob, so the diff from it shows the hunks left; `reviewed_at` keeps when each file was reviewed in this pane, and the main loop leaves a reviewed file out of Since review `REVIEWED_FILE_LINGER_SECONDS` after. Shift+↑↓ move between `### ` hunk headings, setting `pending_hunk_index` when they cross into another file. `file_list_rows()` draws the file list as the tree `directory_tree()` makes of each repo's files, which the main loop sorts by path so Ctrl+N follows the tree; `draw()` takes a `left` offset so the diff can sit beside it when `wide_changes_layout()` says so. With `diff_colours`, `render_plan()` gives each added or removed line its colour in the row's attributes, so the rows `wrapped()` breaks it into keep it, and `changed_spans_by_line()` pairs each run of removed lines with as many added ones after it: `changed_spans()` diffs a pair's `WORD_PATTERN` words with `difflib` for the spans that differ, each of which goes in the row's text between `CHANGED_SPAN_START` and `CHANGED_SPAN_END`, which `wrapped()` closes and reopens at a row break and `draw()` turns into bright reversed text on the dimmed line. The Commits scope is `commit_graph_document()`: per repo, from the start commit kept in `SessionChanges.start_commits`, the rows `jj_graph_rows()` reads from `jj log` with a template that splits each id at its `shortest()` prefix, or in a repo without `.jj` the rows `git_graph_rows()` reads from `git log --graph --boundary` with `--abbrev=4` for the shortest unique hash, its characters mapped to jj's. `draw()` bolds each id's prefix from the `unique_prefix_lengths` it returns; `opened_commits` holds the commits → has opened to list their files, and the graph is rebuilt only when it or the read changes. Below `NARROWEST_SPLIT_WIDTH` columns no list sits beside the diff or the plan, whatever `/split` says. The pane turns off the terminal's XON/XOFF so Ctrl+S reaches it.

### Plan mode

While `<id>.plan` exists, or on the Plan tab, the body is `render_plan()`'s lines in place of the goal and steps. The Waiting on you section shows only in the Status tab, but `render()` still numbers its questions first, so an `@N` names the same line in every tab:

- `style_plan_line()` styles one Markdown line at a time: a heading bold at the left edge without its `#`s, list items with `•`, `○` or `✓`, quotes with `│`, code dimmed; everything but headings is two columns in, so `visible_rows()` pins the last heading scrolled past. Code fences are dropped.
- Each non-blank line is an item after the questions in `numbered_items`, so a comment is an ordinary request: Enter puts `@N` of the selected line before the typed words, and `words_by_item()` draws them under that line.
- The selected line is in reverse video. Under it `render_plan()` leaves a row labelled `COMMENT_DRAFT_LABEL`, which `main()` replaces after wrapping with the line being typed, if any, and the cursor goes there. There is no input line at the bottom.
- An `@N` of plan lines in the line being typed selects them all (`mentioned_plan_lines()`), and the comment goes under the first. A line starting with `/` is a command, so it is typed in the input line at the bottom instead.
- Shift+← adds the heading of the selected line's section to `folded_sections`, and `render_plan()` then skips the section's lines up to the next heading of its level or above, with ▶ in the heading's margin; Shift+→ removes it. Plain ← moves to the list of plans: beside the plan when `left` leaves room for it (`plan_list_focused`), else `plan_list_shown` in its place. Shift+↑↓ move between headings.
- `scroll_to_show()` keeps the selected line and the comment under it in view after ↑/↓ or a key.
- `plan_status_rows()` makes the line fixed above the plan: under review or approved, the unanswered questions (Waiting on you and the plan's unticked Open questions), the open comments and how to approve. `draw()` takes it as `top`.
- `/approve` renames `<id>.plan` to `<id>.plan.<n>.approved` and queues the approval; `slash_commands()` lists the commands that apply, `/help` and `/shortcuts` in either view, which `command_rows()` draws above the footer while the line is a bare `/word`.

### Following the session

`ClaudeProcess` reads `~/.claude/sessions/<pid>.json`, which is undocumented, to learn the session's current id and whether Claude is busy, waiting or idle. After `/clear` or `/resume` the id changes, and the viewer switches to that session's files. `SessionTitle` reads the transcript for the session's title and puts it in the pane's title bar.

For a Kimi Code session, `KimiProcess` does the same from Kimi's files, as undocumented. A process with a session open keeps `presence/<pid>-<uuid>.json` in the session's directory, listed in `~/.kimi-code/session_index.jsonl`; the session's lock file is no use, as it is there only while a turn runs. When the process's presence file turns up in another session's directory, after `/new` or resuming, the viewer follows it there. Busy, waiting or idle come from `wire.jsonl`: `turn.prompt` and `turn.ended`, `interaction.request` and `interaction.resolved`. The title is `title` in the session's `state.json`, and the Changes tab reads the files Kimi edited from `wire.jsonl`. In Rex, a pane's Kimi is found by its foreground pid's presence file, not by name: the npm install's process names itself `kimi-code`.
