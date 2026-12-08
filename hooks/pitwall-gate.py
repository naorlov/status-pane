#!/usr/bin/env python3
"""
Stop hook: in a session with a live status file (~/.local/state/pitwall/<session id>.md), a turn
that did work beyond reading may not end until that file has been rewritten after the turn's
last non-reading tool call, or without pitwall-inbox-wait or the pitwall-inbox plugin
running to deliver what the user queues in <session id>.inbox. It also hands over the requests
already queued and empties the inbox. Sessions without the file are not gated.

The checks are the same for every agent. How the turn's tool calls are read and how a block is
given are the agent's own: Claude Code's below, chosen with --agent.
"""

from __future__ import annotations

import importlib.machinery
import importlib.util
import json
import os
import sys
from pathlib import Path
from typing import Iterable

PITWALL_STATE_DIR = Path(os.environ.get("XDG_STATE_HOME") or Path.home() / ".local" / "state") / "pitwall"
WAITER = "pitwall-inbox-wait"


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


def is_status_upkeep(file_path: str, command: str) -> bool:
    return file_path.startswith(str(PITWALL_STATE_DIR)) or WAITER in command


class ClaudeAdapter:
    """Claude Code: the turn's tool calls from its transcript, and a block as JSON on stdout."""

    reading_tools = {"Read", "Grep", "Glob"}

    @staticmethod
    def turn_tool_calls(hook_input: dict) -> Iterable[tuple[int, str, dict]] | None:
        """
        The tool calls since the user's last prompt, each with its message's place in the
        transcript, so calls made together count as made at once; None when it can't be read.
        """
        try:
            with open(hook_input["transcript_path"]) as f:
                entries = [json.loads(line) for line in f if line.strip()]
        except (KeyError, OSError, json.JSONDecodeError):
            return None
        last_prompt_index = max((i for i, e in enumerate(entries) if typed_by_user(e)), default=0)
        return [
            (i, block.get("name"), block.get("input", {}))
            for i, entry in enumerate(entries[last_prompt_index:], last_prompt_index)
            if entry.get("type") == "assistant"
            for block in entry.get("message", {}).get("content", [])
            if isinstance(block, dict) and block.get("type") == "tool_use"
        ]

    @staticmethod
    def file_path(tool_input: dict) -> str:
        return tool_input.get("file_path", "")

    @staticmethod
    def waiter_reason(session_id: str) -> str:
        return (
            f"Nothing will wake this session when the user queues a request. Run "
            f"`~/.claude/bin/{WAITER} {session_id}` with Bash and "
            "run_in_background, then finish. (Not needed once the pitwall-inbox plugin runs in this session.)"
        )

    @staticmethod
    def block(reasons: list[str]) -> None:
        print(json.dumps({"decision": "block", "reason": "\n\n".join(reasons)}, ensure_ascii=False))


AGENT_ADAPTERS = {"claude": ClaudeAdapter}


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


def block_reasons(agent, hook_input: dict, path: Path) -> list[str]:
    calls = agent.turn_tool_calls(hook_input)
    if calls is None:
        return []

    last_work_index = last_status_index = -1
    for i, name, tool_input in calls:
        if is_status_upkeep(agent.file_path(tool_input), tool_input.get("command", "")):
            last_status_index = i
        elif name not in agent.reading_tools:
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
    if not waiter_is_running and (waiter_reason := agent.waiter_reason(hook_input.get("session_id"))):
        reasons.append(waiter_reason)
    return reasons


def main() -> None:
    agent = AGENT_ADAPTERS[sys.argv[sys.argv.index("--agent") + 1]] if "--agent" in sys.argv else ClaudeAdapter
    hook_input = json.load(sys.stdin)
    if hook_input.get("stop_hook_active"):
        return
    path = PITWALL_STATE_DIR / f"{hook_input.get('session_id')}.md"
    if not path.exists():
        return
    if reasons := block_reasons(agent, hook_input, path):
        agent.block(reasons)


main()
