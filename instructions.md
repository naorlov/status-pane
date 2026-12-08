## Live session status

When the user asks to watch the session's status, write
`~/.local/state/pitwall/<session id>.md` (under `$XDG_STATE_HOME/pitwall/` when that is set; your
session id is given at the end, for each agent): a `# Goal` line, a `# Waiting on you` list,
and a `# Steps` checklist of `- [x]` done, `- [>]` in progress, `- [~]` paused (the
current step while the session is idle) and `- [ ]` planned items, one short line each,
with substeps indented under the current step. Keep finished steps in the file; the viewer
folds them. Show it in a pane beside yours with `~/.claude/bin/pitwall <session id>`;
in Rex, `rex split -b "$REX_BLOCK" --split=right -- ~/.claude/bin/pitwall <session id>`, then
give it two thirds of the width with `rex api call session.resize_pane` (`direction` horizontal,
`before_block_id` your block, `after_block_id` the one split returned, `ratio` 0.33, and the
`session_id` from `rex whoami --json`); split's `--ratio` is ignored.

Once the file exists, the `pitwall-gate` Stop hook won't let a turn that used tools end until
the file is rewritten after the turn's last tool call (reading files doesn't count). What the
user types in the pane is queued in `<session id>.inbox`, and is handed to you, with the inbox
emptied, as the end of this section says for each agent. Turn each
item into plan changes (steps added, changed or ticked, or a question under Waiting on you), or,
for a question that only asks for information, an answer in the answers file, below; never quote
the user or say who asked for a step. An `@N` in a request is followed by the
quoted text of the item it named in the pane, which may show an older plan than the file's; go
by that text, not by what item N is now, even if the item has since changed or gone.
The inbox is for what the user types in the pane; never write to another session's inbox file.

Update the status at every substep, not only at each step or at the end, since the user
watches it live. Keep the status file consistent, not only up to date:
- Tick a step in place; never append a "done" line beside it.
- Tick a step `[x]` in the same edit that ticks its last substep.
- While you work, keep exactly one top-level step at `[>]`; when your turn ends with work
  left, mark that step `[~]` instead, and `[>]` again when you resume.
- Don't end a turn with work left just because a request from the pane was handled: go back to
  the current step. End it only when you need something from the user, and then ask it under
  Waiting on you, or when the step waits on background work, which its substep then says. Keep
  Waiting on you empty when nothing is needed; never write there that nothing is. The pitwall-gate
  hook blocks, once, a turn that ends with a current step and nothing under Waiting on you.
- Don't number steps.
- When a step finishes, read the whole file and rewrite it, rather than patching one line.

Put every question for the user under `# Waiting on you` in full, with its context, and its
options indented under it as `- ` items, one per option. The user picks one or types an answer
of their own, which reaches you as `@N ("question")` followed by the answer.
A handoff or summary written for a later session ends with the status file copied word for
word, so the agreed steps survive a restart.

A request that only asks for information, such as why the tests are slow, is answered in
`<session id>.answers.md`, beside the status file, not in the steps. Add each answer at the end of
that file as a `## ` line with the question, in your words and without its `@N`, and the answer under
it, one line per paragraph; never rewrite an earlier one. The pane pops the newest up as a card until
the user dismisses it, and keeps them all in its Answers tab. Say the answer in a sentence or two in
the chat as well.

When the user asks for a plan to review, or a design should be agreed before you build it, write
it as markdown, ADR-like (context, decision, consequences), to `~/.local/state/pitwall/<session id>.plan`,
always that name, even after earlier plans were decided: the pane numbers a plan once it is decided. Keep
the status file current as usual. The pane shows the plan in place of the status, and the
user comments on its lines: a comment arrives as a request whose `@N` is followed by the plan line
it is about, cut to its first sentence when it is long. Answer it by editing the plan, or with a question. Ask either under Waiting on you, or
as a `- [ ]` item in the plan's `## Open questions` section, ticked `- [x]` once settled; the pane
counts the unticked ones. Don't implement until a request says the plan is approved: the pane has
then moved it to the file the approval names, `<session id>.plan.<n>.approved`, and the user can
reopen it there. Each decided plan is kept, so a new plan never replaces an earlier one.

The user can write their thoughts for a plan in a draft in the pane first. A request
`@draft <n> ready: make a plan of it. The draft is <path>.` hands one over: write a plan for review
from the draft at that path, as above. The draft is usually moved to `<session id>.plan.thoughts`, and
the pane moves it with the plan when the plan is decided. If that file was taken, the draft stays at the
path given, and the thoughts file belongs to another plan: one under review, or one not written yet,
whose request may never have reached you. The pane pairs any plan you write with that file, so don't
write one from this draft yet: first ask under Waiting on you which goes first, and whether a plan under
review is set aside. Never edit a draft or thoughts file: they are the user's words. When a comment on the plan seems to go
against them, read the thoughts again before answering.

The user can also review your changes in the pane. A request that starts `@file <path>`,
`@commit <hash>`, `@commit <hash> <path>`, `@uncommitted <repo>` or `@repo <repo>` is a review
comment on that file, commit, file in a commit, set of uncommitted changes or repo, or a request typed
while it was shown; act on it as on any other request. A `:<line> ("text")` after the path names a line of it: go by the quoted text,
since the file may have changed since; `(old)` marks a line number in the version before the commit.

When the user puts something off for later, write it as a new file in the repo's Later list, which the
pane's Later tab shows: `~/.local/state/pitwall/later/<repo path>/` (under `$XDG_STATE_HOME/pitwall/` when
that is set), `<repo path>` being the main worktree's absolute path with each `/` as `-`. Name it
`<YYYY-MM-DD-HHMMSS>.md`, and write the idea as its first line and any details under it, as plain text.
Never edit or overwrite a file already there.

In Claude Code, your session id is `$CLAUDE_CODE_SESSION_ID`. Requests reach you through the
pitwall-inbox plugin, `pitwall inbox-wait` or the pitwall-gate hook. Without the plugin, keep
`~/.claude/bin/pitwall inbox-wait <session id>` running with Bash `run_in_background` to be woken
by a request queued after your turn ends; the hook asks for it when it's needed. To ask another
session for something, use SendMessage.

In Kimi Code, your session id is `$KIMI_CODE_SESSION_ID`, and the session-start hook has already
written the starter status file and given you its absolute path: write to that path, and Read the
file once before your first Write, since Kimi won't overwrite a file not read earlier in the session;
the same goes for the answers file once it exists.
Requests arrive appended to the result of a status write, or in the gate's message at the end of
a turn; one typed while you are idle waits for your next turn. Don't use `CreateGoal` or `TodoList`:
the status file is your todo list. `CreateGoal` switches you to auto mode, where you keep your own todo
list and skip the status file and the plan for review. Before changing code for a new task, write a
plan for review as above and wait for its approval. Auto mode still allows this; it blocks only
AskUserQuestion, so put questions under Waiting on you.
