#!/bin/sh
# SessionStart hook: gives every new interactive session a status file, so the pitwall pane
# accepts requests from the first moment, and tells the agent to keep it. With --agent kimi it
# answers Kimi Code, which takes the text as JSON and fires it at a session's first prompt.
agent=claude
[ "$1" = --agent ] && agent=$2
[ "$agent" = kimi ] || [ "$CLAUDE_CODE_ENTRYPOINT" = cli ] || exit 0
input=$(cat)
case $input in *'"source":"resume"'* | *'"source": "resume"'*) exit 0 ;; esac
session_id=$(printf '%s' "$input" | sed -n 's/.*"session_id" *: *"\([^"]*\)".*/\1/p')
[ -n "$session_id" ] || exit 0

pitwall_state_dir="${XDG_STATE_HOME:-$HOME/.local/state}/pitwall"
status_file=$pitwall_state_dir/$session_id.md
mkdir -p "$pitwall_state_dir"
[ -e "$status_file" ] || printf '# Goal\nNo goal yet: the agent sets it on its first reply.\n' > "$status_file"

if [ "$agent" = kimi ]; then
  printf '{"hookSpecificOutput":{"additionalContext":"This session, %s, has a live status file, %s, which the user can watch and type requests into with `pitwall %s`. Keep it updated as the Live session status section of ~/.kimi-code/AGENTS.md describes, starting with your first reply: Read the file once, then write to that path."}}\n' "$session_id" "$status_file" "$session_id"
else
  echo "This session has a live status file, $status_file, which the user can watch and type requests into with \`pitwall $session_id\`. Keep it updated as the Live session status section of ~/.claude/CLAUDE.md describes, starting with your first reply."
fi
