#!/usr/bin/env python3
"""
Stop hook: in a session with a live status file (~/.local/state/pitwall/<session id>.md), a turn
that did work beyond reading may not end until that file has been rewritten after the turn's
last non-reading tool call, or without pitwall-inbox-wait or the pitwall-inbox plugin
running to deliver what the user queues in <session id>.inbox. It also hands over the requests
already queued and empties the inbox. Sessions without the file are not gated.
"""

from __future__ import annotations

import importlib.machinery
import importlib.util
import json
import os
import sys
from pathlib import Path

PITWALL_STATE_DIR = Path(os.environ.get("XDG_STATE_HOME") or Path.home() / ".local" / "state") / "pitwall"
WAITER = "pitwall-inbox-wait"
READING_TOOLS = {"Read", "Grep", "Glob"}


def load_viewer():
    """The viewer script, whose parser and consistency rules this hook shares."""
    path = Path(__file__).resolve().parent.parent / "bin" / "pitwall"
    loader = importlib.machinery.SourceFileLoader("pitwall", str(path))
    module = importlib.util.module_from_spec(importlib.util.spec_from_loader(loader.name, loader))
    # Dataclasses look their module up here to resolve postponed annotations.
    sys.modules[loader.name] = module
    loader.exec_module(module)
    return module


def typed_by_user(entry: dict) -> bool:
    if entry.get("type") != "user" or entry.get("isMeta"):
        return False
    content = entry.get("message", {}).get("content")
    if isinstance(content, str):
        return True
    return isinstance(content, list) and not any(
        isinstance(block, dict) and block.get("type") == "tool_result" for block in content
    )


def is_status_upkeep(tool_input: dict) -> bool:
    return tool_input.get("file_path", "").startswith(str(PITWALL_STATE_DIR)) or WAITER in tool_input.get(
        "command", ""
    )


def take_inbox_requests(inbox: Path) -> str:
    taken = inbox.with_suffix(".inbox.taken")
    try:
        inbox.rename(taken)
    except FileNotFoundError:
        return ""
    queued = taken.read_text().strip()
    with inbox.with_suffix(".delivered").open("a") as delivered:
        delivered.write(taken.read_text())
    taken.unlink()
    return queued


def waiter_running(path: Path) -> bool:
    try:
        os.kill(int(path.with_suffix(".waiter.pid").read_text()), 0)
    except (OSError, ValueError):
        return False
    return True


def block_reasons(hook_input: dict, path: Path) -> list[str]:
    try:
        with open(hook_input["transcript_path"]) as f:
            entries = [json.loads(line) for line in f if line.strip()]
    except (KeyError, OSError, json.JSONDecodeError):
        return []

    last_prompt_index = max((i for i, e in enumerate(entries) if typed_by_user(e)), default=0)
    last_work_index = last_status_index = -1
    for i, entry in enumerate(entries[last_prompt_index:], last_prompt_index):
        if entry.get("type") != "assistant":
            continue
        for block in entry.get("message", {}).get("content", []):
            if not isinstance(block, dict) or block.get("type") != "tool_use":
                continue
            if is_status_upkeep(block.get("input", {})):
                last_status_index = i
            elif block.get("name") not in READING_TOOLS:
                last_work_index = i

    reasons = []
    if last_work_index > last_status_index:
        reasons.append(
            f"The live status file {path} is behind this turn's work. Rewrite it with Write or "
            "Edit so its steps and Waiting on you match where things stand."
        )
    viewer = load_viewer()
    if contradictions := viewer.contradictions(viewer.parse(path.read_text())):
        reasons.append(
            f"The steps in the live status file {path} contradict themselves:\n"
            + "\n".join(f"- {line}" for line in contradictions)
            + "\nRead the file and rewrite it whole with Write, so each step agrees with its "
            "substeps and at most one top-level step is [>] or [~]."
        )
    status = viewer.parse(path.read_text())
    current_steps = [step.text for step in status.steps if step.state in viewer.CURRENT_STEP_STATES]
    if current_steps and not status.waiting_on_you:
        reasons.append(
            f"The live status file {path} has a current step, `{current_steps[0]}`, and no question "
            "under Waiting on you, so nothing explains why the turn is ending. Carry on with the step. "
            "If you need something from the user, ask it under Waiting on you, as a question with its "
            "options; if the step waits on background work, say so in its substep and finish. Never "
            "write under Waiting on you that nothing is needed."
        )
    # Taken here even with a waiter running: the plugin delivers only once the session goes idle,
    # which a run of back-to-back turns can put off for long. The chat draws a Stop hook's reason
    # as a hook message with the inbox header, not as typed, which is the price of not waiting.
    waiter_is_running = waiter_running(path)
    if queued := take_inbox_requests(path.with_suffix(".inbox")):
        reasons.append(
            "The user queued these requests in the pitwall pane:\n"
            f"{queued}\n"
            "Turn each into plan changes in the status file: steps added, changed or ticked, or a "
            "question under Waiting on you. Never quote the user or say who asked for a step."
        )
    if not waiter_is_running:
        reasons.append(
            f"Nothing will wake this session when the user queues a request. Run "
            f"`~/.claude/bin/{WAITER} {hook_input.get('session_id')}` with Bash and "
            "run_in_background, then finish. (Not needed once the pitwall-inbox plugin runs in this session.)"
        )
    return reasons


def main() -> None:
    hook_input = json.load(sys.stdin)
    if hook_input.get("stop_hook_active"):
        return
    path = PITWALL_STATE_DIR / f"{hook_input.get('session_id')}.md"
    if not path.exists():
        return
    if reasons := block_reasons(hook_input, path):
        print(json.dumps({"decision": "block", "reason": "\n\n".join(reasons)}, ensure_ascii=False))


main()
