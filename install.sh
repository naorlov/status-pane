#!/bin/sh
# curl -fsSL https://raw.githubusercontent.com/naorlov/status-pane/main/install.sh | sh
set -e
dir=${PITWALL_CLONE_DIR:-$HOME/.local/share/pitwall}

if [ -d "$dir/.git" ]; then
    git -C "$dir" pull -q --ff-only
else
    git clone -q https://github.com/naorlov/status-pane "$dir"
fi

mkdir -p ~/.claude/bin ~/.claude/hooks "${XDG_STATE_HOME:-$HOME/.local/state}/pitwall"
ln -sf "$dir/bin/pitwall" "$dir/bin/pitwall-inbox-wait" ~/.claude/bin/
ln -sf "$dir/hooks/pitwall-gate.py" "$dir/hooks/pitwall-start.sh" ~/.claude/hooks/

# Also on PATH, so `pitwall` runs from anywhere: the first of these that is on PATH and
# writable, never with sudo.
bin_dir=
for candidate in /usr/local/bin "$HOME/.local/bin" "$HOME/bin"; do
    case ":$PATH:" in *":$candidate:"*) [ -w "$candidate" ] && bin_dir=$candidate && break ;; esac
done
if [ -n "$bin_dir" ]; then
    ln -sf "$dir/bin/pitwall" "$dir/bin/pitwall-inbox-wait" "$bin_dir/"
else
    echo "No writable directory on PATH among /usr/local/bin, ~/.local/bin and ~/bin; run pitwall as ~/.claude/bin/pitwall, or add ~/.claude/bin to PATH."
fi

python3 - <<'EOF'
import json
from pathlib import Path

path = Path.home() / ".claude" / "settings.json"
settings = json.loads(path.read_text()) if path.exists() else {}
for event, command in (("Stop", "~/.claude/hooks/pitwall-gate.py"), ("SessionStart", "~/.claude/hooks/pitwall-start.sh")):
    groups = settings.setdefault("hooks", {}).setdefault(event, [])
    if not any(hook.get("command") == command for group in groups for hook in group.get("hooks", [])):
        groups.append({"hooks": [{"type": "command", "command": command}]})
path.write_text(json.dumps(settings, indent=2) + "\n")
EOF

# Claude Code reads an @<path> line in CLAUDE.md as an import, so updating the clone updates
# the instructions without reinstalling. Add none when CLAUDE.md already imports a
# clone's instructions.md (written with ~ or another path; the repo is still named status-pane,
# so a clone may be too), or still has the
# `## Live session status` section an earlier install copied in, so the rules aren't loaded twice.
if ! grep -qsE '^@.*(pitwall|status-pane).*/instructions\.md$' ~/.claude/CLAUDE.md \
    && ! grep -qs "^## Live session status" ~/.claude/CLAUDE.md; then
    printf '\n@%s\n' "$dir/instructions.md" >> ~/.claude/CLAUDE.md
fi

if command -v claude >/dev/null; then
    claude plugin marketplace add "$dir" >/dev/null 2>&1 || true
    claude plugin install pitwall-inbox@pitwall >/dev/null
    claude plugin install pitwall-request-view@pitwall >/dev/null
else
    echo "Claude Code not found; install the plugins later with: claude plugin install pitwall-inbox@pitwall pitwall-request-view@pitwall"
fi

echo "pitwall installed. Ask the agent to watch the status, then run: pitwall"
