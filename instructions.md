## Live session status

When the user asks to watch the session's status, write
`~/.claude/status/$CLAUDE_CODE_SESSION_ID.md`: a `# Goal` line, a `# Waiting on you` list,
and a `# Steps` checklist of `- [x]` done, `- [>]` in progress, `- [~]` paused (the
current step while the session is idle) and `- [ ]` planned items, one short line each,
with substeps indented under the current step. Mark the current step `[~]` when your turn
ends with work left, and `[>]` again when you resume. Keep finished steps in the
file; the viewer folds them. Show it in a pane beside yours with
`~/.claude/bin/status-pane <session id>`.
Once the file exists, the `status-gate` Stop hook won't let a turn that used tools end until
the file is rewritten after the turn's last tool call (reading files doesn't count). What the
user types in the pane is queued in `<session id>.inbox`; the status-pane-inbox plugin,
status-pane-inbox-wait or the status-gate hook hands it to you and empties the inbox, so turn each
item into plan changes (steps added, changed or ticked, or a question under Waiting on you),
never quoting the user or saying who asked for a step. Without the plugin, keep
`~/.claude/bin/status-pane-inbox-wait <session id>` running with Bash `run_in_background` to be
woken by a request queued after your turn ends; the hook asks for it when it's needed.
The inbox is for what the user types in the pane; to ask another session for something, use
SendMessage, never its inbox file. Update the status at every substep, not only at each
step or at the end, since the user watches it live. A handoff or summary written for a later session ends with the
status file copied word for word, so the agreed steps survive a restart.
