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

## Changes since review, commit by commit

The Changes tab shows each file's total diff since its last review. Some reviews read better as the
history went: the same files, but one diff per commit made since the review, then the uncommitted
rest.

- A toggle in the since-review scope between the total diff and per-commit diffs, each commit's part
  of the file under its subject
- Cost: small; the commits since the base are already read for the commits scope
