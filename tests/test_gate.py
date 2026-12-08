import json
import os
import subprocess
import sys
from pathlib import Path

import pytest

GATE = Path(__file__).resolve().parent.parent / "hooks" / "pitwall-gate.py"
SESSION = "11111111-2222-3333-4444-555555555555"
FINISHED_STATUS = "# Goal\nShip it\n\n# Waiting on you\n\n# Steps\n- [x] Write the parser\n"


@pytest.fixture
def home(tmp_path: Path) -> Path:
    (tmp_path / ".local" / "state" / "pitwall").mkdir(parents=True)
    return tmp_path


def status_file(home: Path) -> Path:
    return home / ".local" / "state" / "pitwall" / f"{SESSION}.md"


def mark_waiter_running(home: Path) -> None:
    status_file(home).with_suffix(".waiter.pid").write_text(str(os.getpid()))


def claude_transcript(home: Path, *calls: tuple[str, dict]) -> Path:
    """A Claude transcript of one turn: the user's prompt, then a tool call per assistant message."""
    entries = [{"type": "user", "message": {"content": "Write the parser"}}]
    entries += [{"type": "assistant", "message": {"content": [{"type": "tool_use", "name": name, "input": tool_input}]}} for name, tool_input in calls]
    transcript = home / "transcript.jsonl"
    transcript.write_text("".join(json.dumps(entry) + "\n" for entry in entries))
    return transcript


def run_gate(home: Path, hook_input: dict, *args: str) -> subprocess.CompletedProcess:
    env = {key: value for key, value in os.environ.items() if key != "XDG_STATE_HOME"} | {"HOME": str(home)}
    return subprocess.run([sys.executable, str(GATE), *args], input=json.dumps({"session_id": SESSION, **hook_input}), capture_output=True, text=True, env=env)


def claude_block_reason(result: subprocess.CompletedProcess) -> str:
    assert result.returncode == 0, result.stderr
    return json.loads(result.stdout)["reason"] if result.stdout.strip() else ""


def test_a_session_without_a_status_file_is_not_gated(home: Path) -> None:
    transcript = claude_transcript(home, ("Edit", {"file_path": str(home / "parser.py")}))
    assert claude_block_reason(run_gate(home, {"transcript_path": str(transcript)})) == ""


def test_work_after_the_last_status_write_blocks_the_turn(home: Path) -> None:
    status_file(home).write_text(FINISHED_STATUS)
    mark_waiter_running(home)
    transcript = claude_transcript(home, ("Write", {"file_path": str(status_file(home))}), ("Edit", {"file_path": str(home / "parser.py")}))
    assert "is behind this turn's work" in claude_block_reason(run_gate(home, {"transcript_path": str(transcript)}))


def test_a_status_write_after_the_work_lets_the_turn_end(home: Path) -> None:
    status_file(home).write_text(FINISHED_STATUS)
    mark_waiter_running(home)
    transcript = claude_transcript(home, ("Edit", {"file_path": str(home / "parser.py")}), ("Read", {"file_path": str(home / "parser.py")}), ("Write", {"file_path": str(status_file(home))}))
    assert claude_block_reason(run_gate(home, {"transcript_path": str(transcript)})) == ""


def test_a_turn_that_continues_after_a_block_is_not_blocked_again(home: Path) -> None:
    status_file(home).write_text(FINISHED_STATUS)
    transcript = claude_transcript(home, ("Edit", {"file_path": str(home / "parser.py")}))
    assert claude_block_reason(run_gate(home, {"transcript_path": str(transcript), "stop_hook_active": True})) == ""


def test_steps_that_contradict_themselves_block_the_turn(home: Path) -> None:
    status_file(home).write_text("# Goal\nShip it\n\n# Waiting on you\n- Which parser?\n\n# Steps\n- [>] Write the parser\n- [>] Write the tests\n")
    mark_waiter_running(home)
    transcript = claude_transcript(home, ("Write", {"file_path": str(status_file(home))}))
    assert "contradict themselves" in claude_block_reason(run_gate(home, {"transcript_path": str(transcript)}))


def test_a_current_step_with_nothing_under_waiting_on_you_blocks_the_turn(home: Path) -> None:
    status_file(home).write_text("# Goal\nShip it\n\n# Waiting on you\n\n# Steps\n- [>] Write the parser\n")
    mark_waiter_running(home)
    transcript = claude_transcript(home, ("Write", {"file_path": str(status_file(home))}))
    assert "has a current step" in claude_block_reason(run_gate(home, {"transcript_path": str(transcript)}))


def test_queued_requests_are_handed_over_and_the_inbox_emptied(home: Path) -> None:
    status_file(home).write_text(FINISHED_STATUS)
    mark_waiter_running(home)
    status_file(home).with_suffix(".inbox").write_text("also parse dates\n")
    transcript = claude_transcript(home, ("Write", {"file_path": str(status_file(home))}))
    reason = claude_block_reason(run_gate(home, {"transcript_path": str(transcript)}))
    assert "The user queued these requests in the pitwall pane:\nalso parse dates" in reason
    assert not status_file(home).with_suffix(".inbox").exists()
    assert status_file(home).with_suffix(".delivered").read_text() == "also parse dates\n"


def test_without_a_waiter_or_the_plugin_the_turn_is_asked_to_start_the_waiter(home: Path) -> None:
    status_file(home).write_text(FINISHED_STATUS)
    transcript = claude_transcript(home, ("Write", {"file_path": str(status_file(home))}))
    assert f"pitwall-inbox-wait {SESSION}" in claude_block_reason(run_gate(home, {"transcript_path": str(transcript)}))
