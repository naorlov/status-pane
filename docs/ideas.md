# Ideas

Proposed but not scheduled. Each says what it is, why, and roughly what it costs.

## Agents line: who else is working

A request typed in the pane once reached a background subagent instead of the main Claude
(fixed in plugin 0.6.1), and nothing in the pane showed that the subagent existed.

- One line under the header while subagents or background tasks run, such as
  `2 agents: naming-reviewer (25s) · tests (1m)`
- The plugin writes `<session id>.agents` from `$.agent.list()` whenever an agent starts or stops;
  the viewer reads it like the other session files
- Select an agent and press Enter, and a request asks Claude how it is going
- Cost: small in the plugin, small in the viewer

## Answering questions typed in the pane

What the user types in the pane reaches Claude as a request, and the instructions tell Claude to turn
each into plan changes: a step added, changed or ticked, or a question under Waiting on you. A question
the user asks, such as why the tests are slow, fits none of these: its answer goes in the chat, which
the user may not be watching, and nothing in the pane shows it was answered.

- Open: where an answer shows in the pane, under the request it answers, or in an Answers section
  of the status; how long it stays; and how the instructions tell Claude to put it there

## Changes since review, commit by commit

The Changes tab shows each file's total diff since its last review. Some reviews read better as the
history went: the same files, but one diff per commit made since the review, then the uncommitted
rest.

- A toggle in the since-review scope between the total diff and per-commit diffs, each commit's part
  of the file under its subject
- Cost: small; the commits since the base are already read for the commits scope
