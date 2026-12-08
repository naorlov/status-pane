#!/usr/bin/env python3
"""
Stop hook: in a session with a live status file (~/.local/state/pitwall/<session id>.md), a turn
that did work beyond reading may not end until that file has been rewritten after the turn's
last non-reading tool call, or without pitwall-inbox-wait or the pitwall-inbox plugin
running to deliver what the user queues in <session id>.inbox. It also hands over the requests
already queued and empties the inbox. Sessions without the file are not gated, nor is a turn the
user paused from the pane.

The checks are the same for every agent. How the turn's tool calls are read and how a block is
given are the agent's own, chosen with --agent: Claude Code's or Kimi Code's. Kimi Code, having no
plugin, also runs this hook before and after tool calls, as PreToolUse and PostToolUse: to deny
every call while a pause waits, and to hand over the inbox with the result of a status write.
"""

from __future__ import annotations

import importlib.machinery
import importlib.util
import json
import os
import re
import sys
from pathlib import Path
from typing import NamedTuple

PITWALL_STATE_DIR = Path(os.environ.get("XDG_STATE_HOME") or Path.home() / ".local" / "state") / "pitwall"
WAITER = "pitwall-inbox-wait"
INBOX_HEADER = "The user queued these requests in the pitwall pane:"
REQUEST_INSTRUCTIONS = (
    "Turn each into plan changes in the status file: steps added, changed or ticked, or a "
    "question under Waiting on you. Never quote the user or say who asked for a step."
)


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


class ToolCall(NamedTuple):
    # Calls made together share an index, as they count as made at once.
    index: int
    name: str
    file_path: str
    command: str


def is_status_upkeep(call: ToolCall) -> bool:
    return call.file_path.startswith(str(PITWALL_STATE_DIR)) or WAITER in call.command


class ClaudeAdapter:
    """Claude Code: the turn's tool calls from its transcript, and a block as JSON on stdout."""

    reading_tools = {"Read", "Grep", "Glob"}
    builtin_task_tracking_tools: set[str] = set()

    @staticmethod
    def turn_tool_calls(hook_input: dict) -> list[ToolCall] | None:
        """The tool calls since the user's last prompt, indexed by their message; None when the transcript can't be read."""
        try:
            with open(hook_input["transcript_path"]) as f:
                entries = [json.loads(line) for line in f if line.strip()]
        except (KeyError, OSError, json.JSONDecodeError):
            return None
        last_prompt_index = max((i for i, e in enumerate(entries) if typed_by_user(e)), default=0)
        return [
            ToolCall(i, block.get("name"), block.get("input", {}).get("file_path", ""), block.get("input", {}).get("command", ""))
            for i, entry in enumerate(entries[last_prompt_index:], last_prompt_index)
            if entry.get("type") == "assistant"
            for block in entry.get("message", {}).get("content", [])
            if isinstance(block, dict) and block.get("type") == "tool_use"
        ]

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


class KimiAdapter:
    """Kimi Code: the turn's tool calls from its wire.jsonl, and a block as the reasons on stderr with exit code 2."""

    reading_tools = {"Read", "Grep", "Glob", "ReadMediaFile"}
    # CreateGoal switches Kimi to auto mode, where it keeps its own todo list, stops updating the status file and skips the plan for review.
    builtin_task_tracking_tools = {"CreateGoal", "TodoList"}

    @staticmethod
    def turn_tool_calls(hook_input: dict) -> list[ToolCall] | None:
        """
        The tool calls since the user's last prompt, indexed by their step; a Stop hook's
        continuation is a turn of its own in wire.jsonl, but no new prompt. None when the
        transcript can't be read, or is a subagent's, which Kimi Code also runs Stop hooks for.
        """
        transcript = Path(hook_input.get("transcript_path", ""))
        if transcript.parent.name != "main":
            return None
        try:
            with transcript.open() as f:
                records = [json.loads(line) for line in f if line.strip()]
        except (OSError, json.JSONDecodeError):
            return None
        last_prompt_index = max(
            (i for i, r in enumerate(records) if r.get("type") == "turn.prompt" and (r.get("origin") or {}).get("kind") == "user"),
            default=0,
        )
        steps: dict[tuple, int] = {}
        calls = []
        for record in records[last_prompt_index:]:
            event = record.get("event")
            if record.get("type") != "context.append_loop_event" or not isinstance(event, dict) or event.get("type") != "tool.call":
                continue
            # display holds the path resolved; args.path is as the model passed it, often relative.
            display = event.get("display") or {}
            index = steps.setdefault((event.get("turnId"), event.get("step")), len(steps))
            calls.append(ToolCall(index, event.get("name"), display.get("path", ""), (event.get("args") or {}).get("command", "")))
        return calls

    @staticmethod
    def waiter_reason(session_id: str) -> None:
        """Nothing wakes an idle Kimi Code session yet, so none is asked for: requests wait for its next turn."""
        return None

    @staticmethod
    def block(reasons: list[str]) -> None:
        sys.stderr.write("\n\n".join(reasons))
        sys.exit(2)


AGENT_ADAPTERS = {"claude": ClaudeAdapter, "kimi": KimiAdapter}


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
    for call in calls:
        if is_status_upkeep(call):
            last_status_index = call.index
        elif call.name not in agent.reading_tools:
            last_work_index = call.index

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
    # A plan named as the pane names decided ones, <id>.plan.<n>, which it never shows for review.
    for misnamed in sorted(file for file in path.parent.glob(f"{path.stem}.plan.*") if re.fullmatch(rf"{re.escape(path.stem)}\.plan\.\d+", file.name)):
        reasons.append(
            f"The plan {misnamed} has a name the pane doesn't show. A plan for review always goes in "
            f"{path.with_suffix('.plan')}, even after other plans were decided: the pane numbers a plan "
            "itself once it is decided. Move it there with Bash mv, unless a plan is already under review there."
        )
    if status.nothing_waits_lines:
        reasons.append(
            f"The live status file {path} says under Waiting on you that nothing waits "
            f"(`{status.nothing_waits_lines[0]}`). Leave the section empty when nothing is needed: "
            "the pane counts each item there as a question for the user."
        )
    # Taken here even with a waiter running: the plugin delivers only once the session goes idle,
    # which a run of back-to-back turns can put off for long. The chat draws a Stop hook's reason
    # as a hook message with the inbox header, not as typed, which is the price of not waiting.
    waiter_is_running = waiter_running(path)
    if queued := take_inbox_requests(path.with_suffix(".inbox")):
        reasons.append(f"{INBOX_HEADER}\n{queued}\n{REQUEST_INSTRUCTIONS}")
    if not waiter_is_running and (waiter_reason := agent.waiter_reason(hook_input.get("session_id"))):
        reasons.append(waiter_reason)
    return reasons


def deny_while_paused(path: Path) -> bool:
    """PreToolUse: a pause asked for in the pane denies every call until the turn ends, when the pane marks it paused."""
    if not path.with_suffix(".pause").exists():
        return False
    print(json.dumps({"hookSpecificOutput": {
        "permissionDecision": "deny",
        "permissionDecisionReason": "The user paused this session from the pitwall pane. Make no more tool calls, and end your turn now.",
    }}))
    return True


def deny_builtin_task_tracking_tools(agent, hook_input: dict, path: Path) -> None:
    if hook_input.get("tool_name") in agent.builtin_task_tracking_tools:
        print(json.dumps({"hookSpecificOutput": {
            "permissionDecision": "deny",
            "permissionDecisionReason": (
                f"Track the work in the live status file {path} instead. For a new task, write a plan for "
                f"review to {path.with_suffix('.plan')} and wait for its approval before changing code."
            ),
        }}))


def deliver_inbox_with_status_write(hook_input: dict, path: Path) -> None:
    """PostToolUse: the queued requests, appended to the result of a write to the status file."""
    edited = Path(os.path.normpath(Path(hook_input.get("cwd") or "/") / (hook_input.get("tool_input") or {}).get("path", "")))
    output = hook_input.get("tool_output")
    # The hook is given only the first 2000 characters of a result, so a longer one would come back cut.
    if edited != path or not isinstance(output, str) or len(output) >= 2000:
        return
    if queued := take_inbox_requests(path.with_suffix(".inbox")):
        print(json.dumps({"hookSpecificOutput": {"updatedToolOutput": f"{output}\n\n{INBOX_HEADER}\n{queued}\n{REQUEST_INSTRUCTIONS}"}}, ensure_ascii=False))


def main() -> None:
    agent = AGENT_ADAPTERS[sys.argv[sys.argv.index("--agent") + 1]] if "--agent" in sys.argv else ClaudeAdapter
    hook_input = json.load(sys.stdin)
    path = PITWALL_STATE_DIR / f"{hook_input.get('session_id')}.md"
    if not path.exists():
        return
    event = hook_input.get("hook_event_name")
    if event == "PreToolUse":
        if not deny_while_paused(path):
            deny_builtin_task_tracking_tools(agent, hook_input, path)
    elif event == "PostToolUse":
        deliver_inbox_with_status_write(hook_input, path)
    elif hook_input.get("stop_hook_active") or path.with_suffix(".pause").exists():
        return
    elif reasons := block_reasons(agent, hook_input, path):
        agent.block(reasons)


main()
