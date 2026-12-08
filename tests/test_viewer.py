"""
Runs the viewer inside tmux, sends it keys and the mouse reports a terminal sends, and reads
the screen back. Needs tmux. Run: uv run --no-project --with pytest pytest tests
"""

from __future__ import annotations

import fcntl
import json
import os
import pty
import re
import shlex
import select
import shutil
import signal
import struct
import subprocess
import termios
import time
import uuid
from pathlib import Path

import pytest

from pitwall_binary import REPO, pitwall_binary

SESSION = "test"
WIDTH, HEIGHT = 60, 17

WHEEL_UP, WHEEL_DOWN = "\x1b[<64;10;5M", "\x1b[<65;10;5M"
CLICK = "\x1b[<0;10;5M\x1b[<0;10;5m"
# On the rule under the tabs, where a click selects nothing.
CLICK_ON_DIVIDER = "\x1b[<0;10;2M\x1b[<0;10;2m"
DRAG = "\x1b[<32;11;5M\x1b[<32;12;6M"


class Pane:
    def __init__(self, home: Path, session: str = SESSION, extra_env: str = "REX_BLOCK=", viewer: Path | None = None) -> None:
        self.socket = f"pitwall-test-{uuid.uuid4().hex[:8]}"
        # Commands in the test's $HOME/bin, such as a fake osascript, come before the real ones.
        # PITWALL_NOTIFY=off keeps the tests' questions and plans from reaching the real notification centre.
        program = shlex.quote(str(viewer or pitwall_binary()))
        command = f"env -u XDG_STATE_HOME HOME={shlex.quote(str(home))} PATH={shlex.quote(str(home / 'bin'))}:\"$PATH\" TERM=xterm-256color PITWALL_NOTIFY=off {extra_env} {program} {session}"
        self.tmux("new-session", "-d", "-x", str(WIDTH), "-y", str(HEIGHT), command)
        self.wait_for(lambda text: "updated" in text)

    def tmux(self, *args: str) -> str:
        return subprocess.run(
            ["tmux", "-L", self.socket, "-f", "/dev/null", *args], capture_output=True, text=True, check=True
        ).stdout

    def rows(self) -> list[str]:
        # curses sometimes moves the cursor with a tab, which the capture keeps as one.
        # The changes view glues counts together with no-break spaces, which read as spaces here.
        return self.tmux("capture-pane", "-p").expandtabs().replace("\u00a0", " ").rstrip("\n").split("\n")

    def text(self) -> str:
        return "\n".join(self.rows())

    def wait_for(self, condition, seconds: float = 5) -> str:
        deadline = time.time() + seconds
        while time.time() < deadline:
            if condition(self.text()):
                return self.text()
            time.sleep(0.1)
        raise AssertionError(f"screen never matched:\n{self.text()}")

    def type(self, text: str) -> None:
        before = self.text()
        self.tmux("send-keys", "-l", text)
        self.settle(before)

    def press(self, *keys: str) -> None:
        before = self.text()
        self.tmux("send-keys", *keys)
        self.settle(before)

    def settle(self, before: str) -> None:
        """Waits for keys just sent to show: until the screen differs from before and holds still for one
        capture, or 0.4 s for keys that change nothing on it."""
        deadline = time.time() + 0.4
        last = before
        while time.time() < deadline:
            time.sleep(0.03)
            now = self.text()
            if now != before and now == last:
                return
            last = now

    def input_line(self) -> str:
        return next(row for row in self.rows() if row.startswith("❯")).rstrip()

    def cursor_shown(self) -> bool:
        return self.tmux("display-message", "-p", "#{cursor_flag}").strip() == "1"

    def cursor(self) -> tuple[int, int]:
        x, y = self.tmux("display-message", "-p", "#{cursor_x} #{cursor_y}").split()
        return int(x), int(y)

    def text_with_styles(self) -> str:
        return self.tmux("capture-pane", "-p", "-e")

    def title(self) -> str:
        return self.tmux("display-message", "-p", "#{pane_title}").strip()

    def close(self) -> None:
        subprocess.run(["tmux", "-L", self.socket, "kill-server"], capture_output=True)


@pytest.fixture(scope="session", autouse=True)
def pitwall_binary_built() -> None:
    """Built before any test writes a status, so the build's time doesn't age it: "updated 0s ago" stays so."""
    pitwall_binary()


@pytest.fixture
def home(tmp_path: Path) -> Path:
    (tmp_path / ".local" / "state" / "pitwall").mkdir(parents=True)
    (tmp_path / ".claude").mkdir()
    return tmp_path


def status_file(home: Path) -> Path:
    return home / ".local" / "state" / "pitwall" / f"{SESSION}.md"


def write_steps(home: Path, count: int, waiting: str = "") -> None:
    waiting_section = f"# Waiting on you\n- {waiting}\n\n" if waiting else ""
    steps = "\n".join(f"- [ ] Step {n}" for n in range(1, count + 1))
    status_file(home).write_text(f"# Goal\nTest\n\n{waiting_section}# Steps\n- [>] Step 0\n{steps}\n")


@pytest.fixture
def pane(home: Path):
    write_steps(home, 30)
    opened = Pane(home)
    yield opened
    opened.close()


def last_step(pane: Pane) -> int:
    """The highest step on screen: rows pinned at the top don't move it."""
    return max(int(row.split("Step ")[1].split()[0]) for row in pane.rows() if "Step " in row)


def test_wheel_down_and_up_scroll_three_rows(pane: Pane) -> None:
    top = last_step(pane)
    pane.type(WHEEL_DOWN)
    assert "Status" in pane.rows()[0] and pane.rows()[2].startswith("↑")
    bottom = last_step(pane)
    pane.type(WHEEL_DOWN)
    assert last_step(pane) == bottom + 3
    pane.type(WHEEL_UP)
    assert last_step(pane) == bottom
    pane.type(WHEEL_UP)
    assert last_step(pane) == top
    assert not pane.rows()[0].startswith("↑")


def test_scrolling_shows_every_row_of_a_long_waiting_on_you_option(home: Path) -> None:
    long_option = " ".join(f"word{n}" for n in range(80))
    status_file(home).write_text(f"# Goal\nG\n\n# Waiting on you\n- Pick one:\n  - {long_option}\n  - second\n\n# Steps\n- [>] S\n" + "".join(f"- [ ] Step {n}\n" for n in range(30)))
    pane = Pane(home)
    try:
        for _ in range(8):
            shown = sorted(int(word[4:]) for row in pane.rows() for word in row.split() if word.startswith("word"))
            assert shown == list(range(shown[0], shown[-1] + 1)) if shown else True, pane.text()
            pane.type(WHEEL_DOWN)
    finally:
        pane.close()


def test_page_keys_scroll_half_a_screen(pane: Pane) -> None:
    bottom = last_step(pane)
    pane.press("PageDown")
    assert last_step(pane) - bottom >= 4
    pane.press("PageUp")
    assert last_step(pane) == bottom


def test_scrolling_stops_at_the_last_step(pane: Pane) -> None:
    pane.type(WHEEL_DOWN * 30)
    assert last_step(pane) == 30
    assert "↓" not in pane.text()
    pane.type(WHEEL_UP * 30)
    assert "Test" in pane.rows()[2]


def without_ages(text: str) -> str:
    """The screen less the footer's age and the current step's time in the margin, which tick on while a test acts."""
    return re.sub(r" \d+s$", "", re.sub(r"updated \d+s ago", "updated", text), flags=re.MULTILINE)


def test_scrolling_above_the_top_stays_at_the_top(pane: Pane) -> None:
    before = pane.text()
    pane.type(WHEEL_UP * 3)
    pane.press("PageUp")
    assert without_ages(pane.text()) == without_ages(before)


def test_wheel_does_not_recall_input_history(home: Path) -> None:
    write_steps(home, 30)
    status_file(home).with_suffix(".history").write_text("an earlier request\n")
    pane = Pane(home)
    try:
        pane.type(WHEEL_UP * 3 + WHEEL_DOWN)
        assert pane.input_line() == "❯"
        pane.press("Up")
        assert pane.input_line() == "❯ an earlier request"
    finally:
        pane.close()


def test_clicks_and_drags_neither_scroll_nor_type(pane: Pane) -> None:
    before = pane.text()
    pane.type(CLICK_ON_DIVIDER + DRAG)
    assert without_ages(pane.text()) == without_ages(before)
    assert pane.input_line() == "❯"


FINISHED_SUBSTEPS_STATUS = "# Goal\nG\n\n# Steps\n- [x] A\n- [x] B\n- [>] C\n" + "".join(f"  - [x] sub {n}\n" for n in range(1, 6)) + "  - [ ] next\n"


def click_row(row: int) -> str:
    return f"\x1b[<0;10;{row + 1}M\x1b[<0;10;{row + 1}m"


def test_a_run_of_finished_substeps_folds_all_but_its_last(home: Path) -> None:
    status_file(home).write_text(FINISHED_SUBSTEPS_STATUS)
    pane = Pane(home)
    try:
        text = pane.wait_for(lambda text: "✓ 4 done: sub 1 · sub 2 · sub 3 · sub 4" in text)
        assert "✓ sub 5" in text and "✓ sub 1" not in text
    finally:
        pane.close()


def test_a_click_on_a_fold_line_opens_it_and_a_click_on_its_step_folds_it(home: Path) -> None:
    status_file(home).write_text(FINISHED_SUBSTEPS_STATUS)
    pane = Pane(home)
    try:
        row = next(i for i, text in enumerate(pane.rows()) if "4 done" in text)
        pane.type(click_row(row))
        text = pane.wait_for(lambda text: all(f"✓ sub {n}" in text for n in range(1, 6)))
        assert "4 done" not in text and "1 done: A" in text
        pane.type(click_row(row + 2))
        pane.wait_for(lambda text: "✓ 4 done: sub 1" in text and "✓ sub 1" not in text)
    finally:
        pane.close()


def test_a_click_on_a_status_line_selects_it_and_a_click_on_a_fold_selects_its_first_step(home: Path) -> None:
    status_file(home).write_text(FINISHED_SUBSTEPS_STATUS)
    pane = Pane(home)
    try:
        row = next(i for i, text in enumerate(pane.rows()) if "▶ C" in text)
        pane.type(click_row(row))
        pane.wait_for(lambda text: any("C" in highlighted for highlighted in highlighted_rows(pane)))
        row = next(i for i, text in enumerate(pane.rows()) if "4 done" in text)
        pane.type(click_row(row))
        pane.wait_for(lambda text: "✓ sub 1" in text)
        assert [highlighted for highlighted in highlighted_rows(pane) if "sub" in highlighted] and all("sub 1" in highlighted for highlighted in highlighted_rows(pane))
    finally:
        pane.close()


def test_ctrl_o_opens_every_fold_and_then_closes_them(home: Path) -> None:
    status_file(home).write_text(FINISHED_SUBSTEPS_STATUS)
    pane = Pane(home)
    try:
        pane.press("C-o")
        text = pane.wait_for(lambda text: "✓ A" in text and "✓ sub 1" in text)
        assert "done" not in text
        pane.press("C-o")
        pane.wait_for(lambda text: "1 done: A" in text and "4 done: sub 1" in text)
    finally:
        pane.close()


def test_fold_line_shows_right_arrow_and_opened_fold_shows_down_arrow(home: Path) -> None:
    status_file(home).write_text(FINISHED_SUBSTEPS_STATUS)
    pane = Pane(home)
    try:
        row = next(i for i, text in enumerate(pane.rows()) if "4 done" in text)
        assert pane.rows()[row].endswith("▶")
        pane.type(click_row(row))
        pane.wait_for(lambda text: "✓ sub 1" in text)
        assert pane.rows()[row].endswith("▼")
    finally:
        pane.close()


def test_a_step_shows_how_long_it_ran_once_it_was_seen_current(home: Path) -> None:
    status_file(home).write_text("# Goal\nG\n\n# Steps\n- [x] Before\n- [>] Work\n- [ ] Next\n")
    pane = Pane(home)
    try:
        pane.wait_for(lambda text: re.search(r"▶ Work +\d+s$", text, re.M))
        assert re.search(r"✓ Before$", pane.text(), re.M)
        status_file(home).write_text("# Goal\nG\n\n# Steps\n- [x] Before\n- [x] Work\n- [>] Next\n")
        pane.wait_for(lambda text: re.search(r"✓ Work +\d+s$", text, re.M) and re.search(r"▶ Next +\d+s$", text, re.M))
        assert "Work" in status_file(home).with_suffix(".times").read_text()
    finally:
        pane.close()


def test_waiting_on_you_section_stays_pinned_while_scrolled(home: Path) -> None:
    write_steps(home, 30, waiting="Pick a colour")
    pane = Pane(home)
    try:
        pane.type(WHEEL_DOWN * 4)
        assert "Pick a colour" in pane.rows()[3]
        assert last_step(pane) > 15
    finally:
        pane.close()


def test_click_and_wheel_keep_typed_text_and_enter_queues_it(pane: Pane, home: Path) -> None:
    pane.type("hello")
    pane.type(CLICK_ON_DIVIDER + WHEEL_DOWN)
    pane.type(" there")
    assert pane.input_line() == "❯ hello there"
    pane.press("Enter")
    assert status_file(home).with_suffix(".inbox").read_text() == "hello there\n"
    pane.wait_for(lambda text: "▶ hello there" in text)


def test_a_half_typed_request_comes_back_after_a_restart(home: Path) -> None:
    write_steps(home, 3)
    pane = Pane(home)
    pane.type("half typed")
    pane.close()
    reopened = Pane(home)
    try:
        assert reopened.input_line() == "❯ half typed"
    finally:
        reopened.close()


def test_the_pane_redraws_when_the_status_changes(pane: Pane, home: Path) -> None:
    status_file(home).write_text("# Goal\nChanged goal\n\n# Steps\n- [>] Only step\n")
    pane.wait_for(lambda text: "Changed goal" in text and "Only step" in text)


def test_a_paused_step_shows_an_open_triangle_and_its_substeps(pane: Pane, home: Path) -> None:
    status_file(home).write_text(
        "# Goal\nTest\n\n# Steps\n- [x] Done step\n- [~] Paused step\n  - [ ] Its substep\n- [ ] Later step\n"
    )
    pane.wait_for(lambda text: "▷ Paused step" in text and "Its substep" in text and "○ Later step" in text)


def test_an_in_progress_step_beside_a_paused_one_is_a_contradiction(pane: Pane, home: Path) -> None:
    status_file(home).write_text("# Goal\nTest\n\n# Steps\n- [>] In-progress step\n- [~] Paused step\n")
    pane.wait_for(lambda text: "! In-progress step" in text and "! Paused step" in text)


def kimi_session(home: Path, session_id: str, title: str) -> Path:
    """A Kimi Code session as ~/.kimi-code keeps it, open in this process: its index line, state.json and presence file; its transcript's path."""
    kimi = home / ".kimi-code"
    session_dir = kimi / "sessions" / "wd_repo_0" / session_id
    (session_dir / "agents" / "main").mkdir(parents=True)
    with (kimi / "session_index.jsonl").open("a") as index:
        index.write(json.dumps({"sessionId": session_id, "sessionDir": str(session_dir), "workDir": str(home)}) + "\n")
    (session_dir / "state.json").write_text(json.dumps({"id": session_id, "title": title, "cwd": str(home), "createdAt": 1796700000000}))
    (session_dir / "presence").mkdir()
    (session_dir / "presence" / f"{os.getpid()}-{session_id[8:]}.json").write_text(json.dumps({"version": 1, "pid": os.getpid(), "hostname": "test", "startedAt": 1796700000000}))
    return session_dir / "agents" / "main" / "wire.jsonl"


def test_a_kimi_session_is_followed_through_its_presence_file_and_transcript_and_on_to_a_new_session(home: Path) -> None:
    first, second = "session_11111111-1111-1111-1111-111111111111", "session_22222222-2222-2222-2222-222222222222"
    (home / ".local" / "state" / "pitwall" / f"{first}.md").write_text("# Goal\nParse the logs\n\n# Steps\n- [>] Read them\n")
    transcript = kimi_session(home, first, "Log parser")
    transcript.write_text(json.dumps({"type": "turn.prompt", "turnId": 1, "origin": {"kind": "user"}}) + "\n")
    pane = Pane(home, session=first)
    try:
        pane.wait_for(lambda text: "Parse the logs" in text and "Kimi is working" in text)
        assert pane.title() == "Log parser"
        with transcript.open("a") as file:
            file.write(json.dumps({"type": "turn.ended", "turnId": 1}) + "\n")
        pane.wait_for(lambda text: "Kimi is idle" in text)
        # The pane's text names the session's agent.
        pane.type("/pa")
        pane.wait_for(lambda text: "Stop Kimi after the tool call" in text)
        pane.press("Escape")
        # /new moves the process's presence file to the new session.
        (home / ".local" / "state" / "pitwall" / f"{second}.md").write_text("# Goal\nWrite the report\n\n# Steps\n- [>] Outline it\n")
        kimi_session(home, second, "Report")
        next((home / ".kimi-code").glob(f"sessions/*/{first}/presence/*.json")).unlink()
        pane.wait_for(lambda text: "Write the report" in text and "Parse the logs" not in text)
    finally:
        pane.close()


def test_the_pane_takes_the_sessions_title_and_a_rename_overrides_it(pane: Pane, home: Path) -> None:
    transcript = home / ".claude" / "projects" / "-some-project" / f"{SESSION}.jsonl"
    transcript.parent.mkdir(parents=True)
    transcript.write_text('{"type":"ai-title","aiTitle":"Generated title","sessionId":"test"}\n')
    pane.wait_for(lambda _: pane.title() == "Generated title")
    with transcript.open("a") as file:
        file.write('{"type":"custom-title","customTitle":"Renamed","sessionId":"test"}\n')
        file.write('{"type":"ai-title","aiTitle":"Newer generated title","sessionId":"test"}\n')
    pane.wait_for(lambda _: pane.title() == "Renamed")


def test_the_pane_follows_the_transcript_when_it_moves_to_another_project(pane: Pane, home: Path) -> None:
    projects = home / ".claude" / "projects"
    transcript = projects / "-some-project" / f"{SESSION}.jsonl"
    transcript.parent.mkdir(parents=True)
    transcript.write_text('{"type":"custom-title","customTitle":"Before cd","sessionId":"test"}\n')
    pane.wait_for(lambda _: pane.title() == "Before cd")
    moved = projects / "-other-project" / f"{SESSION}.jsonl"
    moved.parent.mkdir()
    transcript.rename(moved)
    with moved.open("a") as file:
        file.write('{"type":"custom-title","customTitle":"After cd","sessionId":"test"}\n')
    pane.wait_for(lambda _: pane.title() == "After cd")


def test_the_pane_and_its_inbox_switch_to_the_new_session_after_clear(home: Path) -> None:
    write_steps(home, 3)
    record = home / ".claude" / "sessions" / "123.json"
    record.parent.mkdir()
    record.write_text('{"pid":123,"sessionId":"test"}')
    pane = Pane(home)
    try:
        record.write_text('{"pid":123,"sessionId":"cleared"}')
        pane.wait_for(lambda text: "waiting for" in text)
        cleared = home / ".local" / "state" / "pitwall" / "cleared.md"
        cleared.write_text("# Goal\nAfter clear\n\n# Steps\n- [>] Only step\n")
        pane.wait_for(lambda text: "After clear" in text)
        pane.type("to the new session")
        pane.press("Enter")
        assert cleared.with_suffix(".inbox").read_text() == "to the new session\n"
    finally:
        pane.close()


def test_left_and_right_move_the_cursor_and_edits_happen_at_it(pane: Pane) -> None:
    pane.type("hllo big wrld")
    pane.press("Left", "Left", "Left")
    pane.type("o")
    assert pane.input_line() == "❯ hllo big world"
    assert pane.cursor()[0] == len("❯ hllo big wo")
    pane.press(*["Left"] * 20, "Right")
    pane.type("e")
    assert pane.input_line() == "❯ hello big world"
    pane.press(*["Right"] * 8, "BSpace", "C-w")
    assert pane.input_line() == "❯ hello world"
    assert pane.cursor()[0] == len("❯ hello ")
    pane.press("C-e")
    assert pane.cursor()[0] == len("❯ hello world")


def test_the_cursor_moves_back_onto_an_earlier_row_of_a_wrapped_line(pane: Pane) -> None:
    pane.type("a" * (WIDTH + 10))
    first_row = next(y for y, row in enumerate(pane.rows()) if row.startswith("❯"))
    pane.press(*["Left"] * 20)
    assert pane.cursor() == (len("❯ ") + WIDTH + 10 - 20, first_row)


def test_typing_an_at_sign_numbers_the_questions_and_steps_until_it_is_deleted(home: Path) -> None:
    write_steps(home, 2, waiting="Pick a colour")
    pane = Pane(home)
    try:
        pane.type("@")
        pane.wait_for(lambda text: all(re.search(rf"{label} +{item}", text) for label, item in (("@1", "• Pick a colour"), ("@2", "▶ Step 0"), ("@4", "○ Step 2"))))
        assert "\x1b[34m @1" in pane.text_with_styles()
        pane.press("BSpace")
        pane.wait_for(lambda text: "• Pick a colour" in text and "@1" not in text and "@2" not in text)
    finally:
        pane.close()


def test_typing_an_at_sign_does_not_move_the_items_text(home: Path) -> None:
    write_steps(home, 2, waiting="Pick a colour")
    pane = Pane(home)
    try:
        columns = lambda: [row.find(text) for text in ("Pick a colour", "Step 0") for row in pane.rows() if text in row]
        before = columns()
        pane.type("@")
        pane.wait_for(lambda text: re.search("@1 +• Pick a colour", text))
        assert columns() == before
    finally:
        pane.close()


def test_a_sent_at_number_is_followed_by_its_items_text(home: Path) -> None:
    write_steps(home, 2, waiting="Pick a colour")
    pane = Pane(home)
    try:
        pane.type("@1 red, then @3, not @9")
        pane.press("Enter")
        inbox = status_file(home).with_suffix(".inbox")
        assert inbox.read_text() == '@1 ("Pick a colour") red, then @3 ("Step 1"), not @9\n'
        assert inbox.with_suffix(".history").read_text() == "@1 red, then @3, not @9\n"
    finally:
        pane.close()


def test_a_waiting_on_you_item_keeps_its_continuation_lines(home: Path) -> None:
    status_file(home).write_text("# Goal\nG\n\n# Waiting on you\n- Pick one:\n  (a) red\n  (b) blue\n\n# Steps\n- [>] S\n")
    pane = Pane(home)
    try:
        pane.wait_for(lambda text: "• Pick one: (a) red (b) blue" in text)
    finally:
        pane.close()


OPTIONS_STATUS = "# Goal\nG\n\n# Waiting on you\n- Pick one:\n  - red\n  - blue\n- Push?\n\n# Steps\n- [>] S\n"


def test_a_sent_at_number_on_an_option_includes_its_question(home: Path) -> None:
    status_file(home).write_text(OPTIONS_STATUS)
    pane = Pane(home)
    try:
        pane.type("@3 please")
        pane.press("Enter")
        assert status_file(home).with_suffix(".inbox").read_text() == '@3 ("Pick one: › blue") please\n'
    finally:
        pane.close()


def test_a_request_naming_items_shows_its_words_under_each_of_them(home: Path) -> None:
    status_file(home).write_text(OPTIONS_STATUS)
    pane = Pane(home)
    try:
        pane.type("@2 too dark, @4 yes")
        pane.press("Enter")
        rows = pane.wait_for(lambda text: "▶ too dark" in text).split("\n")
        red = next(i for i, row in enumerate(rows) if "◦ red" in row)
        push = next(i for i, row in enumerate(rows) if "• Push?" in row)
        assert "▶ too dark" in rows[red + 1] and "▶ yes" in rows[push + 1]
        assert not any(row.startswith("▶") for row in rows)
    finally:
        pane.close()


def test_a_delivered_request_shows_a_check_and_the_footer_counts_queued_ones(home: Path) -> None:
    status_file(home).write_text(OPTIONS_STATUS)
    status_file(home).with_suffix(".delivered").write_text('@4 ("Push?") yes\n')
    status_file(home).with_suffix(".inbox").write_text("and the colours\n")
    pane = Pane(home)
    try:
        rows = pane.wait_for(lambda text: "▷ yes" in text and "▶ and the colours" in text).split("\n")
        assert next(row for row in rows if "▷ yes" in row).endswith("✓")
        assert not next(row for row in rows if "▶ and the colours" in row).endswith("✓")
        assert "1 not yet seen by Claude" in pane.text()
    finally:
        pane.close()


def test_a_request_that_only_picks_an_option_shows_that_option_alone_underlined(home: Path) -> None:
    status_file(home).write_text(OPTIONS_STATUS)
    status_file(home).with_suffix(".delivered").write_text('@3 ("Pick one: › blue")\n')
    pane = Pane(home)
    try:
        text = pane.wait_for(lambda text: "▷ blue" in text and "◦ red" not in text)
        assert next(row for row in pane.rows() if "▷ blue" in row).endswith("✓")
        assert re.search(r"\x1b\[[\d;]*\b4m", next(row for row in pane.text_with_styles().split("\n") if "blue" in row))
    finally:
        pane.close()


def test_a_wrapped_picked_option_is_underlined_from_the_first_column_of_its_next_row(home: Path) -> None:
    long_option = "blue " + "and a long tail " * 6
    status_file(home).write_text(OPTIONS_STATUS.replace("  - blue", f"  - {long_option.strip()}"))
    status_file(home).with_suffix(".delivered").write_text(f'@3 ("Pick one: › {long_option.strip()}")\n')
    pane = Pane(home)
    try:
        pane.wait_for(lambda text: "▷ blue" in text)
        rows = pane.text_with_styles().split("\n")
        first = next(i for i, row in enumerate(rows) if "blue" in row)
        assert re.match(r"(\x1b\[[\d;]*m|\s)*\x1b\[[\d;]*\b4m\w", rows[first + 1])
    finally:
        pane.close()


def test_an_option_picked_in_the_answer_box_hides_the_other_options(home: Path) -> None:
    status_file(home).write_text(OPTIONS_STATUS)
    pane = Pane(home)
    try:
        pane.type("@1")
        pane.press("Down")
        pane.press("Enter")
        pane.wait_for(lambda text: "▶ blue" in text and "◦ red" not in text)
    finally:
        pane.close()


def test_a_request_naming_an_item_no_longer_shown_keeps_the_quoted_item_text(home: Path) -> None:
    status_file(home).write_text(OPTIONS_STATUS)
    status_file(home).with_suffix(".inbox").write_text('@1 ("Which colour?") red, see [Image #1] (/tmp/1.png)\n')
    pane = Pane(home)
    try:
        pane.wait_for(lambda text: '▶ @1 ("Which colour?") red, see [Image #1]' in text)
    finally:
        pane.close()


def test_an_item_that_mentions_an_image_is_quoted_as_written(home: Path) -> None:
    status_file(home).write_text("# Goal\nG\n\n# Waiting on you\n- Paste: you should see [Image #1]\n\n# Steps\n- [>] S\n")
    images = status_file(home).with_suffix(".images")
    images.mkdir()
    (images / "1.png").write_bytes(b"png")
    pane = Pane(home)
    try:
        pane.type("@1 done")
        pane.press("Enter")
        assert status_file(home).with_suffix(".inbox").read_text() == '@1 ("Paste: you should see [Image #1]") done\n'
        rows = pane.wait_for(lambda text: "▶ done" in text).split("\n")
        item = next(i for i, row in enumerate(rows) if "• Paste" in row)
        assert "▶ done" in rows[item + 1]
    finally:
        pane.close()


def test_a_question_with_options_is_set_apart_from_the_next(home: Path) -> None:
    status_file(home).write_text(OPTIONS_STATUS)
    pane = Pane(home)
    try:
        rows = pane.wait_for(lambda text: "◦ blue" in text and "• Push?" in text).split("\n")
        blue = next(i for i, row in enumerate(rows) if "◦ blue" in row)
        assert rows[blue + 1].strip() == "" and "• Push?" in rows[blue + 2]
    finally:
        pane.close()


def test_an_at_number_of_a_question_shows_its_answers_and_enter_sends_the_chosen_one(home: Path) -> None:
    status_file(home).write_text(OPTIONS_STATUS)
    pane = Pane(home)
    try:
        pane.type("@1")
        pane.wait_for(lambda text: "Answers" in text and "❯ red" in text and "or type an answer of your own" in text)
        pane.press("Down")
        pane.wait_for(lambda text: "❯ blue" in text)
        pane.press("Enter")
        pane.wait_for(lambda text: "Answers" not in text)
        inbox = status_file(home).with_suffix(".inbox")
        assert inbox.read_text() == '@1 ("Pick one:") blue\n'
        assert inbox.with_suffix(".history").read_text() == "@1 blue\n"
    finally:
        pane.close()


def test_an_at_number_of_an_option_shows_it_chosen_and_takes_a_comment(home: Path) -> None:
    status_file(home).write_text(OPTIONS_STATUS)
    pane = Pane(home)
    try:
        pane.type("@2")
        pane.wait_for(lambda text: "❯ red" in text and "type on to add a comment" in text)
        pane.type(" but darker")
        pane.press("Down")
        pane.wait_for(lambda text: "❯ blue" in text)
        assert pane.input_line() == "❯ @3 but darker"
        pane.press("Enter")
        assert status_file(home).with_suffix(".inbox").read_text() == '@3 ("Pick one: › blue") but darker\n'
    finally:
        pane.close()


def test_typing_after_the_at_number_sends_an_answer_of_ones_own(home: Path) -> None:
    status_file(home).write_text(OPTIONS_STATUS)
    pane = Pane(home)
    try:
        pane.type("@1 green")
        pane.wait_for(lambda text: "Answers" not in text)
        pane.press("Enter")
        assert status_file(home).with_suffix(".inbox").read_text() == '@1 ("Pick one:") green\n'
    finally:
        pane.close()


def test_tab_types_the_at_number_of_each_question_in_turn(home: Path) -> None:
    status_file(home).write_text(OPTIONS_STATUS)
    pane = Pane(home)
    try:
        pane.wait_for(lambda text: "Tab answers" in text)
        pane.press("Tab")
        pane.wait_for(lambda text: "❯ red" in text)
        assert pane.input_line() == "❯ @1"
        pane.press("Tab")
        pane.wait_for(lambda text: "Push?" in text and "  type an answer" in text)
        assert pane.input_line() == "❯ @4"
        pane.press("BTab")
        pane.wait_for(lambda text: "❯ red" in text)
        assert pane.input_line() == "❯ @1"
    finally:
        pane.close()


def test_escape_hides_the_answers_until_the_line_changes(home: Path) -> None:
    status_file(home).write_text(OPTIONS_STATUS)
    pane = Pane(home)
    try:
        pane.type("@1")
        pane.wait_for(lambda text: "Answers" in text)
        pane.press("Escape")
        pane.wait_for(lambda text: "Answers" not in text)
        pane.press("BSpace")
        pane.type("1")
        pane.wait_for(lambda text: "Answers" in text)
        assert not status_file(home).with_suffix(".inbox").exists()
    finally:
        pane.close()


def test_the_footer_suggests_at_when_a_status_is_shown(pane: Pane) -> None:
    pane.wait_for(lambda text: "@N names an item" in text)


def test_the_status_stops_updating_while_the_line_has_an_at_sign(pane: Pane, home: Path) -> None:
    pane.type("@")
    status_file(home).write_text("# Goal\nChanged goal\n\n# Steps\n- [>] Only step\n")
    time.sleep(1.5)
    assert "Changed goal" not in pane.text()
    assert "not updating while the input has @" in pane.text()
    pane.press("BSpace")
    pane.wait_for(lambda text: "Changed goal" in text and "not updating" not in text)


def test_the_footer_says_whether_claude_is_working_or_idle(pane: Pane, home: Path) -> None:
    record = home / ".claude" / "sessions" / "123.json"
    record.parent.mkdir()
    record.write_text('{"pid":123,"sessionId":"test","status":"busy"}')
    pane.wait_for(lambda text: "Claude is working" in text)
    record.write_text('{"pid":123,"sessionId":"test","status":"idle"}')
    pane.wait_for(lambda text: "Claude is idle" in text)


def fake_command(home: Path, name: str, script: str) -> None:
    command = home / "bin" / name
    command.parent.mkdir(exist_ok=True)
    command.write_text(f"#!/bin/sh\n{script}\n")
    command.chmod(0o755)


# What a pane needs to read the fake clipboard on Linux, where wl-paste reads it only under Wayland.
CLIPBOARD_ENV = "REX_BLOCK= WAYLAND_DISPLAY=wayland-0"


def fake_clipboard(home: Path, image: bytes | None) -> None:
    """A clipboard holding the PNG ``image``, or none: osascript printing it as AppleScript prints PNG data, or
    failing; and wl-paste offering it, or only text."""
    fake_command(home, "osascript", f"echo '«data PNGf{image.hex().upper()}»'" if image else "exit 1")
    octal = "".join(f"\\{byte:03o}" for byte in image or b"")
    fake_command(home, "wl-paste", f'if [ "$1" = --list-types ]; then echo {"image/png" if image else "text/plain"}; else printf \'{octal}\'; fi')


def test_ctrl_v_pastes_the_clipboard_image_and_sends_its_path(home: Path) -> None:
    write_steps(home, 2)
    fake_clipboard(home, b"\x89PNG fake")
    pane = Pane(home, extra_env=CLIPBOARD_ENV)
    try:
        pane.type("look at ")
        pane.press("C-v")
        pane.wait_for(lambda text: "❯ look at [Image #1]" in text)
        pane.press("C-v")
        pane.press("Enter")
        images = status_file(home).with_suffix(".images")
        assert (images / "2.png").read_bytes() == b"\x89PNG fake"
        inbox = status_file(home).with_suffix(".inbox")
        assert inbox.read_text() == f"look at [Image #1] ({images / '1.png'})[Image #2] ({images / '2.png'})\n"
        pane.wait_for(lambda text: "▶ look at [Image #1][Image #2]" in text)
    finally:
        pane.close()


def test_a_pasted_image_file_path_becomes_an_image_placeholder(home: Path) -> None:
    write_steps(home, 2)
    image = home / "rex-clipboard-1.png"
    image.write_bytes(b"\x89PNG from rex")
    pane = Pane(home)
    try:
        pane.type(f"see {image} here")
        pane.wait_for(lambda text: "❯ see [Image #1] here" in text)
        assert (status_file(home).with_suffix(".images") / "1.png").read_bytes() == b"\x89PNG from rex"
    finally:
        pane.close()


def test_ctrl_v_without_an_image_on_the_clipboard_types_nothing(home: Path) -> None:
    write_steps(home, 2)
    fake_clipboard(home, None)
    pane = Pane(home)
    try:
        pane.press("C-v")
        assert pane.input_line() == "❯"
    finally:
        pane.close()


FAKE_REX = """#!/bin/sh
case "$*" in
  "whoami --json") echo '{"block_id": "block:pane", "window_id": "window:1", "session_id": "session:1"}' ;;
  "block ls --window window:1 --json --short=false") echo '{"blocks": [{"block_id": "block:pane"}, {"block_id": "block:shell"}, {"block_id": "block:claude"}]}' ;;
  "block call --block block:shell process") echo '{"foreground": {"pid": 1, "argv0": "-zsh"}}' ;;
  "block call --block block:claude process") echo '{"foreground": {"pid": 4242, "argv0": "claude"}}' ;;
  *) exit 1 ;;
esac
"""


def test_without_a_session_id_inside_rex_it_follows_the_claude_in_its_tab(home: Path) -> None:
    (home / "bin").mkdir()
    (home / "bin" / "rex").write_text(FAKE_REX)
    (home / "bin" / "rex").chmod(0o755)
    (home / ".claude" / "sessions").mkdir()
    (home / ".claude" / "sessions" / "4242.json").write_text('{"sessionId": "same-tab", "pid": 4242}')
    (home / ".local" / "state" / "pitwall" / "same-tab.md").write_text("# Goal\nThe session in the same tab\n\n# Steps\n- [>] S\n")
    time.sleep(0.05)
    (home / ".local" / "state" / "pitwall" / "elsewhere.md").write_text("# Goal\nA newer session elsewhere\n\n# Steps\n- [>] S\n")
    pane = Pane(home, session="", extra_env="REX_BLOCK=block:pane")
    try:
        assert "elsewhere" not in pane.wait_for(lambda text: "The session in the same tab" in text)
    finally:
        pane.close()


PLAN = """# Plan

## Decision
Keep the plan apart from the status.

## Open questions
- [ ] Keep every approved plan?
- [x] Name of the file
"""


def open_plan(home: Path) -> Pane:
    write_steps(home, 2)
    pane = Pane(home)
    status_file(home).with_suffix(".plan").write_text(PLAN)
    try:
        pane.wait_for(lambda text: "Under review · Plan" in text)
    except AssertionError:
        pane.close()
        raise
    return pane


def test_a_plan_for_review_replaces_the_status_and_counts_its_open_questions(home: Path) -> None:
    pane = open_plan(home)
    try:
        text = pane.text()
        assert "Decision" in text and "## Decision" not in text
        assert "○ Keep every approved plan?" in text and "✓ Name of the file" in text
        assert "Under review · Plan" in text and "1 unanswered question · Ctrl+A" in text
        assert "Step 1" not in text
    finally:
        pane.close()


def test_a_comment_is_typed_under_the_selected_line_and_queued_with_its_text(home: Path) -> None:
    pane = open_plan(home)
    try:
        pane.press("Down", "Down")
        pane.type("why apart?")
        rows = pane.rows()
        comment = next(i for i, row in enumerate(rows) if "❯ why apart?" in row)
        assert "Keep the plan apart from the status." in rows[comment - 1]
        pane.press("Enter")
        rows = pane.wait_for(lambda text: "▶ why apart?" in text).split("\n")
        sent = next(i for i, row in enumerate(rows) if "▶ why apart?" in row)
        assert "Keep the plan apart from the status." in rows[sent - 1]
        assert status_file(home).with_suffix(".inbox").read_text() == '@3 ("Keep the plan apart from the status.") why apart?\n'
    finally:
        pane.close()


def test_typing_a_slash_lists_the_commands(home: Path) -> None:
    pane = open_plan(home)
    try:
        pane.type("/")
        pane.wait_for(lambda text: "/approve" in text and "/status" in text and "/plan" not in text)
        pane.type("st")
        text = pane.wait_for(lambda text: "/approve" not in text)
        assert "❯ /status" in text
        pane.press("Enter")
        pane.wait_for(lambda text: "Step 1" in text)
    finally:
        pane.close()


def test_ctrl_a_and_enter_approve_the_plan_and_ctrl_t_reopens_it(home: Path) -> None:
    pane = open_plan(home)
    try:
        pane.press("C-a")
        pane.type(" looks good")
        pane.press("Enter")
        pane.wait_for(lambda text: "Step 1" in text)
        plan = status_file(home).with_suffix(".plan")
        assert not plan.exists() and status_file(home).with_suffix(".plan.1.approved").read_text() == PLAN
        assert status_file(home).with_suffix(".inbox").read_text().startswith("The plan is approved")
        assert "looks good" in status_file(home).with_suffix(".inbox").read_text()
        pane.press("C-t")
        pane.wait_for(lambda text: "✓ Approved ·" in text and "Decision" in text)
    finally:
        pane.close()


def test_slash_help_and_slash_shortcuts_open_a_box_that_any_key_closes(pane: Pane, home: Path) -> None:
    pane.type("/sh")
    pane.wait_for(lambda text: "❯ /shortcuts" in text and "/help" not in text)
    pane.press("Enter")
    pane.wait_for(lambda text: "Shortcuts" in text and "Ctrl+V" in text)
    pane.type("x")
    pane.wait_for(lambda text: "Shortcuts" not in text)
    assert pane.input_line() == "❯"
    pane.type("/help")
    pane.press("Enter")
    pane.wait_for(lambda text: "─ Help" in text)
    assert not status_file(home).with_suffix(".inbox").exists()


def test_at_numbers_of_plan_lines_select_them_and_the_comment_goes_under_the_first(home: Path) -> None:
    pane = open_plan(home)
    try:
        pane.type("@5 and @3 both")
        rows = pane.rows()
        comment = next(i for i, row in enumerate(rows) if "❯ @5 and @3 both" in row)
        assert "Keep the plan apart from the status." in rows[comment - 1]
        highlighted = [row for row in pane.text_with_styles().split("\n") if "\x1b[7m" in row]
        assert len(highlighted) == 2 and "Keep every approved plan?" in highlighted[1]
        pane.press("Enter")
        pane.wait_for(lambda text: "❯ @5" not in text)
        assert status_file(home).with_suffix(".inbox").read_text() == '@5 ("- [ ] Keep every approved plan?") and @3 ("Keep the plan apart from the status.") both\n'
    finally:
        pane.close()


def test_ctrl_t_without_a_plan_offers_a_new_plan(pane: Pane) -> None:
    pane.press("C-t")
    pane.wait_for(lambda text: "opens a new draft" in text and "No plan ·" not in text)
    pane.type("/")
    pane.wait_for(lambda text: "/status" in text)


def test_up_from_the_first_line_selects_the_tabs_and_left_and_right_pick_one(home: Path) -> None:
    write_steps(home, 2)
    session_with_changes(home)
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t")
        pane.wait_for(lambda text: "+three" in text)
        pane.press("Up")
        pane.wait_for(lambda text: "Changes" in pane.text_with_styles().split("\n")[0] and re.search(r"\x1b\[(\d+;)*7m\s*Changes", pane.text_with_styles().split("\n")[0]))
        assert not any(re.search(r"\x1b\[(\d+;)*7m", row) for row in pane.text_with_styles().split("\n")[1:])
        pane.press("Left")
        pane.wait_for(lambda text: "opens a new draft" in text)
        pane.press("Right", "Down")
        pane.wait_for(lambda text: "+three" in text and not re.search(r"\x1b\[(\d+;)*7m\s*Changes", pane.text_with_styles().split("\n")[0]))
        pane.press("Down")
        time.sleep(0.5)
        assert "+three" in pane.text()
    finally:
        pane.close()


def test_a_click_takes_the_focus_off_the_tabs_and_selects_the_line_clicked(home: Path) -> None:
    write_steps(home, 2)
    pane = Pane(home)
    status_file(home).with_suffix(".plan").write_text(PLAN)
    try:
        pane.wait_for(lambda text: "Under review · Plan" in text)
        pane.press("Up")
        pane.wait_for(lambda text: re.search(r"\x1b\[(\d+;)*7m\s*Plan", pane.text_with_styles().split("\n")[0]))
        row = next(i for i, row in enumerate(pane.rows()) if "Keep the plan apart from the status." in row)
        pane.type(click_row(row))
        pane.wait_for(lambda text: not re.search(r"\x1b\[(\d+;)*7m\s*Plan", pane.text_with_styles().split("\n")[0]))
        assert re.search(r"\x1b\[(\d+;)*7m", pane.text_with_styles().split("\n")[row])
    finally:
        pane.close()


def test_the_questions_show_only_in_the_status_tab(home: Path) -> None:
    write_steps(home, 2, waiting="Which colour?")
    pane = Pane(home)
    status_file(home).with_suffix(".plan").write_text(PLAN.replace("- [ ] Keep every approved plan?", "- [x] Keep every approved plan?"))
    try:
        text = pane.wait_for(lambda text: "Under review · Plan" in text)
        assert "Which colour?" not in text and "unanswered" not in text
        pane.type("/status")
        pane.press("Enter")
        pane.wait_for(lambda text: "Which colour?" in text)
    finally:
        pane.close()


def test_a_command_typed_in_a_plan_goes_in_the_input_line_at_the_bottom(home: Path) -> None:
    pane = open_plan(home)
    try:
        pane.type("/he")
        pane.wait_for(lambda text: "❯ /help" in text)
        assert pane.cursor() == (5, [row.rstrip() for row in pane.rows()].index("❯ /he"))
    finally:
        pane.close()


def test_slash_reject_saves_the_plan_as_rejected_and_shows_the_status(home: Path) -> None:
    pane = open_plan(home)
    try:
        pane.type("/reject too big")
        pane.press("Enter")
        pane.wait_for(lambda text: "Step 1" in text)
        assert status_file(home).with_suffix(".plan.1.rejected").read_text() == PLAN
        assert status_file(home).with_suffix(".inbox").read_text().startswith("The plan is rejected: don't implement it.")
        pane.press("C-t")
        pane.wait_for(lambda text: "✗ Rejected ·" in text)
    finally:
        pane.close()


def test_each_view_shows_only_its_own_requests(home: Path) -> None:
    pane = open_plan(home)
    status_file(home).with_suffix(".inbox").write_text('@3 ("Keep the plan apart from the status.") why apart?\nunrelated request\n')
    try:
        text = pane.wait_for(lambda text: "why apart?" in text)
        assert "unrelated request" not in text
        pane.press("C-t", "C-t", "C-t")
        text = pane.wait_for(lambda text: "unrelated request" in text)
        assert "why apart?" not in text
    finally:
        pane.close()


def test_a_selected_heading_keeps_the_blank_line_after_it(home: Path) -> None:
    pane = open_plan(home)
    try:
        rows = [row.removeprefix("◀").strip() for row in pane.rows()]
        assert rows[rows.index("● Under review · Plan") + 1] == ""
    finally:
        pane.close()


def test_shift_left_folds_the_selected_lines_section_and_right_unfolds_it(home: Path) -> None:
    pane = open_plan(home)
    try:
        pane.press("Down", "Down")
        pane.press("S-Left")
        text = pane.wait_for(lambda text: "Keep the plan apart" not in text)
        assert next(row for row in text.split("\n") if "Decision" in row).endswith("▶")
        pane.press("Right")
        pane.wait_for(lambda text: "Keep the plan apart" in text)
    finally:
        pane.close()


def test_a_plan_draws_bold_and_code_without_their_marks(home: Path) -> None:
    write_steps(home, 2)
    pane = Pane(home)
    status_file(home).with_suffix(".plan").write_text("# Plan\n\n1. **Keep it** in `<id>.plan`, as `**` reads.\n")
    try:
        pane.wait_for(lambda text: "1. Keep it in <id>.plan, as ** reads." in text)
    finally:
        pane.close()


def test_shift_arrows_in_a_plan_go_from_section_to_section(home: Path) -> None:
    pane = open_plan(home)
    try:
        pane.press("S-Down")
        pane.wait_for(lambda text: selected_row(pane) == "Decision")
        pane.press("S-Down")
        pane.wait_for(lambda text: selected_row(pane) == "Open questions")
        pane.press("S-Up")
        pane.wait_for(lambda text: selected_row(pane) == "Decision")
    finally:
        pane.close()


def test_left_focuses_the_list_of_plans_beside_a_plan(home: Path) -> None:
    write_steps(home, 2)
    pane = Pane(home, extra_env="PITWALL_DIFF=wide")
    status_file(home).with_suffix(".plan.1.approved").write_text("# Earlier plan\n\nDone before.\n")
    status_file(home).with_suffix(".plan").write_text(PLAN)
    try:
        rows = pane.wait_for(lambda text: "Under review · Plan" in text and "✓ Earlier plan" in text).split("\n")
        assert any("● Plan" in row and "│" in row for row in rows)
        pane.press("Left", "Down")
        pane.wait_for(lambda text: "Done before." in text)
        pane.press("Enter", "S-Up")
        pane.wait_for(lambda text: selected_row(pane).endswith("Earlier plan"))
        pane.press("Left", "Up", "Up", "Up")
        pane.wait_for(lambda text: re.search(r"\x1b\[(\d+;)*7m\s*Plan", pane.text_with_styles().split("\n")[0]))
    finally:
        pane.close()


def test_left_or_a_click_on_the_arrow_on_a_narrow_pane_shows_the_list_of_plans_in_place_of_the_plan(home: Path) -> None:
    pane = open_plan(home)
    try:
        pane.press("Left")
        pane.wait_for(lambda text: "● Plan" in text and "Keep the plan apart" not in text)
        pane.press("Enter")
        pane.tmux("resize-window", "-x", "45")
        rows = pane.wait_for(lambda text: "Keep the plan apart" in text and "◀" in text).split("\n")
        hint_row = next(i for i, row in enumerate(rows) if row.startswith("◀"))
        pane.tmux("send-keys", "-l", f"\x1b[<0;1;{hint_row + 1}M\x1b[<0;1;{hint_row + 1}m")
        pane.wait_for(lambda text: "● Plan" in text and "Keep the plan apart" not in text)
    finally:
        pane.close()


def test_ctrl_f_moves_to_the_list_of_plans_and_back(home: Path) -> None:
    pane = open_plan(home)
    try:
        pane.press("C-f")
        pane.wait_for(lambda text: "● Plan" in text and "Keep the plan apart" not in text)
        pane.press("C-f")
        pane.wait_for(lambda text: "Keep the plan apart" in text)
    finally:
        pane.close()


def test_right_or_a_click_on_a_plan_in_the_list_of_plans_opens_it(home: Path) -> None:
    pane = open_plan(home)
    try:
        pane.press("Left")
        pane.wait_for(lambda text: "● Plan" in text and "Keep the plan apart" not in text)
        pane.press("Right")
        pane.wait_for(lambda text: "Keep the plan apart" in text)
        pane.press("Left")
        plan_row = next(i for i, row in enumerate(pane.wait_for(lambda text: "Keep the plan apart" not in text).split("\n")) if "● Plan" in row)
        pane.tmux("send-keys", "-l", click_row(plan_row))
        pane.wait_for(lambda text: "Keep the plan apart" in text)
    finally:
        pane.close()


def test_new_plan_opens_a_draft_in_the_editor_and_an_empty_draft_is_dropped_when_left(home: Path) -> None:
    pane = open_plan(home)
    status = status_file(home)
    try:
        pane.press("Left", "Up")
        pane.wait_for(lambda text: "+ New plan" in text)
        pane.type("ignored")
        pane.press("Enter")
        pane.wait_for(lambda text: "Draft · Ctrl+A or /ready" in text and "Write your thoughts here" in text)
        assert not any(row.startswith("❯") for row in pane.rows())
        pane.press("Left")
        pane.wait_for(lambda text: "+ New plan" in text and "✎" not in text)
        assert not list(status.parent.glob("test.plan.draft.*"))
        pane.press("Enter")
        pane.wait_for(lambda text: "Write your thoughts here" in text)
        pane.type("First thought")
        pane.press("Enter")
        draft = status.with_suffix(".plan.draft.1")
        pane.wait_for(lambda text: draft.exists())
        pane.type("* an item")
        pane.wait_for(lambda text: "an item" in draft.read_text())
        assert draft.read_text() == "First thought\n\n* an item\n"
        pane.press("Up", "Up", "Home")
        pane.type("My ")
        pane.wait_for(lambda text: draft.read_text() == "My First thought\n\n* an item\n")
    finally:
        pane.close()


def test_enter_continues_a_list_and_on_an_empty_item_ends_it_and_tab_indents_an_item(home: Path) -> None:
    write_steps(home, 2)
    pane = Pane(home)
    draft = status_file(home).with_suffix(".plan.draft.1")
    try:
        pane.type("/new-plan")
        pane.press("Enter")
        pane.wait_for(lambda text: "Write your thoughts here" in text)
        pane.type("1. one")
        pane.press("Enter")
        pane.type("two")
        pane.press("Enter", "Tab")
        pane.type("sub")
        pane.press("Enter", "BTab", "Enter", "Enter")
        pane.type("after")
        pane.wait_for(lambda text: draft.exists() and "after" in draft.read_text())
        assert draft.read_text() == "1. one\n2. two\n  3. sub\n\nafter\n"
    finally:
        pane.close()


def test_up_and_down_move_the_caret_through_a_wrapped_paragraph_row_by_row(home: Path) -> None:
    write_steps(home, 2)
    draft = status_file(home).with_suffix(".plan.draft.1")
    draft.write_text("word " * 30 + "end\n")
    pane = Pane(home)
    try:
        pane.press("C-t")
        pane.press("Left", "Down", "Enter")
        pane.wait_for(lambda text: "Draft · Ctrl+A or /ready" in text)
        x, y = pane.cursor()
        pane.press("Up")
        assert pane.cursor()[1] == y - 1
        pane.press("Down")
        assert pane.cursor() == (x, y)
        pane.press("Up")
        pane.type("X")
        pane.wait_for(lambda text: "X" in draft.read_text())
        # A row up from the end of the last row: on the row before, the paragraph's third.
        assert 100 <= draft.read_text().index("X") < 150 and draft.read_text().endswith("end\n")
    finally:
        pane.close()


def test_ready_moves_the_draft_to_plan_thoughts_and_approving_moves_them_with_the_plan(home: Path) -> None:
    write_steps(home, 2)
    status = status_file(home)
    status.with_suffix(".plan.draft.2").write_text("# Cache\n\nAn idea\n")
    pane = Pane(home)
    try:
        pane.press("C-t")
        pane.wait_for(lambda text: "opens a new draft" in text)
        pane.press("Left", "Down", "Enter")
        pane.wait_for(lambda text: "✎ Draft · Cache" in text)
        pane.press("C-a")
        pane.wait_for(lambda text: "Hand the draft to Claude" in text)
        pane.press("Enter")
        thoughts = status.with_suffix(".plan.thoughts")
        inbox = status.with_suffix(".inbox")
        pane.wait_for(lambda text: inbox.exists())
        assert inbox.read_text() == f"@draft 2 ready: make a plan of it. The draft is {thoughts}.\n"
        assert thoughts.read_text() == "# Cache\n\nAn idea\n" and not status.with_suffix(".plan.draft.2").exists()
        pane.wait_for(lambda text: "◌ Plan being written from · Cache" in text and "Claude is writing a plan from these thoughts" in text)
        status.with_suffix(".plan").write_text(PLAN)
        pane.wait_for(lambda text: "Under review · Plan" in text)
        pane.press("C-g")
        pane.wait_for(lambda text: "Thoughts · Cache" in text and "Thoughts the plan was made from" in text)
        pane.press("C-g")
        pane.wait_for(lambda text: "Under review · Plan" in text)
        pane.press("C-a", "Enter")
        pane.wait_for(lambda text: status.with_suffix(".plan.1.approved").exists())
        assert status.with_suffix(".plan.1.thoughts").read_text() == "# Cache\n\nAn idea\n" and not thoughts.exists()
    finally:
        pane.close()


def test_ready_while_another_plan_is_being_written_keeps_the_draft_in_place_and_says_it_was_handed_to_claude(home: Path) -> None:
    write_steps(home, 2)
    status = status_file(home)
    status.with_suffix(".plan.draft.1").write_text("# First\n\nFirst idea\n")
    status.with_suffix(".plan.draft.2").write_text("# Second\n\nSecond idea\n")
    thoughts, queued_draft = status.with_suffix(".plan.thoughts"), status.with_suffix(".plan.draft.1")
    pane = Pane(home)
    try:
        pane.press("C-t")
        pane.wait_for(lambda text: "opens a new draft" in text)
        pane.press("Left", "Down", "Enter")
        pane.wait_for(lambda text: "✎ Draft · Second" in text)
        pane.press("C-a")
        pane.wait_for(lambda text: "Hand the draft to Claude" in text)
        pane.press("Enter")
        pane.wait_for(lambda text: thoughts.exists() and "Claude is writing a plan" in text)
        pane.press("Left", "Up", "Enter")
        pane.wait_for(lambda text: "✎ Draft · First" in text)
        pane.press("C-a")
        pane.wait_for(lambda text: "Hand the draft to Claude" in text)
        pane.press("Enter")
        pane.wait_for(lambda text: "Handed to Claude · another plan is still" in text)
        assert status.with_suffix(".inbox").read_text().splitlines()[-1] == f"@draft 1 ready: make a plan of it. The draft is {queued_draft}."
        assert thoughts.read_text() == "# Second\n\nSecond idea\n" and queued_draft.exists()
    finally:
        pane.close()


def test_backspace_joins_lines_and_discard_after_esc_deletes_the_draft(home: Path) -> None:
    write_steps(home, 2)
    status = status_file(home)
    draft = status.with_suffix(".plan.draft.1")
    draft.write_text("One\n\nTwo\n")
    pane = Pane(home)
    try:
        pane.press("C-t")
        pane.press("Left", "Down", "Enter")
        pane.wait_for(lambda text: "Draft · Ctrl+A or /ready" in text)
        pane.press(*["BSpace"] * 5)
        pane.wait_for(lambda text: draft.read_text() == "One\n")
        pane.press("Escape")
        pane.wait_for(lambda text: any(row.startswith("❯") for row in pane.rows()))
        pane.type("/discard")
        pane.press("Enter")
        pane.wait_for(lambda text: not draft.exists() and "opens a new draft" in text)
    finally:
        pane.close()


def test_the_command_menu_fits_a_pane_too_short_for_all_its_commands(home: Path) -> None:
    write_steps(home, 2)
    pane = Pane(home)
    try:
        pane.tmux("resize-window", "-y", "10")
        pane.type("/")
        pane.wait_for(lambda text: "/new-plan" in text and "/shortcuts" not in text)
        pane.press(*["Down"] * 12)
        pane.wait_for(lambda text: "❯ /dev-update        Restart the pane" in text)
    finally:
        pane.close()


def test_slash_new_plan_opens_a_new_draft_from_the_status(home: Path) -> None:
    write_steps(home, 2)
    pane = Pane(home)
    try:
        pane.type("/new-plan")
        pane.press("Enter")
        pane.wait_for(lambda text: "Draft · Ctrl+A or /ready" in text and "Write your thoughts here" in text)
    finally:
        pane.close()


def ideas_dir_of_session_in(home: Path, directory: Path) -> Path:
    """A Claude session whose working directory is ``directory``; the Later list it keeps ideas in."""
    directory.mkdir(parents=True, exist_ok=True)
    transcript = home / ".claude" / "projects" / "p" / f"{SESSION}.jsonl"
    transcript.parent.mkdir(parents=True, exist_ok=True)
    transcript.write_text(json.dumps({"cwd": str(directory), "timestamp": "2026-12-07T10:00:00Z"}) + "\n")
    return home / ".local" / "state" / "pitwall" / "later" / str(directory).replace("/", "-")


def open_command_line_in_draft(pane: Pane) -> None:
    pane.wait_for(lambda text: "Draft · Ctrl+A or /ready" in text)
    pane.press("Escape")
    pane.wait_for(lambda text: any(row.startswith("❯") for row in pane.rows()))


def test_stash_moves_a_draft_into_the_later_list_and_shows_it_there(home: Path) -> None:
    write_steps(home, 2)
    status = status_file(home)
    status.with_suffix(".plan.draft.1").write_text("An idea\n")
    later = ideas_dir_of_session_in(home, home / "work")
    pane = Pane(home)
    try:
        pane.press("C-t")
        pane.press("Left", "Down", "Enter")
        open_command_line_in_draft(pane)
        pane.type("/stash")
        pane.press("Enter")
        pane.wait_for(lambda text: later.is_dir() and len(list(later.glob("*.md"))) == 1)
        [stashed] = later.glob("*.md")
        assert stashed.read_text() == "An idea\n"
        assert not status.with_suffix(".plan.draft.1").exists()
        pane.wait_for(lambda text: "• An idea" in text and "Ctrl+A to a plan draft" in text)
        pane.press("C-t", "C-t")
        pane.press("Left")
        text = pane.wait_for(lambda text: "New plan" in text)
        assert "An idea" not in text and "Draft 1" not in text
    finally:
        pane.close()


def test_ready_with_a_plan_under_review_keeps_the_draft_shown_and_says_it_was_handed_to_claude(home: Path) -> None:
    write_steps(home, 2)
    status = status_file(home)
    status.with_suffix(".plan.thoughts").write_text("Earlier\n")
    draft = status.with_suffix(".plan.draft.2")
    draft.write_text("# Later\n")
    pane = Pane(home)
    try:
        status.with_suffix(".plan").write_text(PLAN)
        pane.wait_for(lambda text: "Under review · Plan" in text)
        pane.press("Left", "Up", "Enter")
        pane.wait_for(lambda text: "# Later" in text)
        pane.press("C-a")
        pane.wait_for(lambda text: "Hand the draft to Claude" in text)
        pane.press("Enter")
        inbox = status.with_suffix(".inbox")
        pane.wait_for(lambda text: inbox.exists())
        assert inbox.read_text() == f"@draft 2 ready: make a plan of it. The draft is {draft}.\n"
        pane.wait_for(lambda text: "Handed to Claude · another plan is under review" in text and "Later" in text)
    finally:
        pane.close()


def test_stash_on_a_plan_under_review_moves_its_thoughts_into_the_later_list_and_withdraws_the_plan(home: Path) -> None:
    write_steps(home, 2)
    status = status_file(home)
    later = ideas_dir_of_session_in(home, home / "work")
    status.with_suffix(".plan.thoughts").write_text("An idea\n")
    pane = Pane(home)
    try:
        status.with_suffix(".plan").write_text(PLAN)
        pane.wait_for(lambda text: "Under review · Plan" in text)
        pane.type("/stash")
        pane.press("Enter")
        inbox = status.with_suffix(".inbox")
        pane.wait_for(lambda text: inbox.exists())
        [stashed] = later.glob("*.md")
        withdrawn = status.with_suffix(".plan.1.rejected")
        assert inbox.read_text() == f"The plan is withdrawn: don't implement it. It is now in {withdrawn}, and the thoughts it was made from are in the Later list, at {stashed}.\n"
        assert stashed.read_text() == "An idea\n" and withdrawn.read_text() == PLAN
        assert not status.with_suffix(".plan").exists() and not status.with_suffix(".plan.thoughts").exists()
    finally:
        pane.close()


def test_a_plan_paragraph_wrapped_over_lines_shows_as_one_line(home: Path) -> None:
    write_steps(home, 2)
    pane = Pane(home)
    try:
        status_file(home).with_suffix(".plan").write_text("# Plan\n\nalpha\nbeta\n\n- one\n  two\n- three\n")
        text = pane.wait_for(lambda text: "Under review · Plan" in text)
        assert "alpha beta" in text and "one two" in text and "- three" in text or "three" in text
    finally:
        pane.close()


def test_a_numbered_plan_list_shows_one_item_per_line(home: Path) -> None:
    write_steps(home, 2)
    pane = Pane(home)
    try:
        status_file(home).with_suffix(".plan").write_text("# Plan\n\n1. one\n2. two\n   more\n3. three\n")
        text = pane.wait_for(lambda text: "Under review · Plan" in text)
        lines = [line.strip() for line in text.splitlines()]
        assert {"1. one", "2. two more", "3. three"} <= set(lines)
    finally:
        pane.close()


def test_slash_pause_asks_for_a_pause_and_slash_resume_ends_it(pane: Pane, home: Path) -> None:
    pause = status_file(home).with_suffix(".pause")
    pane.type("/pause")
    pane.press("Enter")
    pane.wait_for(lambda text: "Pausing after the current tool call" in text)
    assert pause.exists()
    # What the plugin does once the running tool call ends.
    pause.rename(status_file(home).with_suffix(".paused"))
    pane.wait_for(lambda text: "Paused · /resume to carry on" in text)
    pane.type("/resume")
    pane.press("Enter")
    pane.wait_for(lambda text: "Paused" not in text)
    assert not status_file(home).with_suffix(".paused").exists()
    assert status_file(home).with_suffix(".inbox").read_text() == "The pause is over: carry on with the current step.\n"


def test_the_pause_line_shows_above_the_plan_status_line(home: Path) -> None:
    pane = open_plan(home)
    try:
        pane.type("/pause")
        pane.press("Enter")
        rows = pane.wait_for(lambda text: "Pausing" in text).split("\n")
        assert "Plan" in rows[0] and "Ctrl+A to approve" in rows[1] and "Pausing" in rows[2] and rows[3].startswith("─")
    finally:
        pane.close()


SELECTION_STATUS = "# Goal\nG\n\n# Waiting on you\n- Pick one:\n  - red\n  - blue\n\n# Steps\n- [x] A\n- [x] B\n- [x] C\n- [>] D\n  - [ ] D1\n- [ ] E\n"


def highlighted_rows(pane: Pane) -> list[str]:
    return [row for row in pane.text_with_styles().split("\n") if re.search(r"\x1b\[(\d+;)*7m", row)]


def selecting_pane(home: Path) -> Pane:
    status_file(home).write_text(SELECTION_STATUS)
    return Pane(home, extra_env="REX_BLOCK= PITWALL_SELECTION=on")


def test_with_selection_on_the_current_step_is_selected_and_a_comment_goes_under_it(home: Path) -> None:
    pane = selecting_pane(home)
    try:
        assert any("D" in row for row in highlighted_rows(pane))
        pane.press("Down", "Down")
        pane.type("why E?")
        rows = [row.strip() for row in pane.rows()]
        assert rows[rows.index("❯ why E?") - 1] == "○ E"
        pane.press("Enter")
        pane.wait_for(lambda text: "▶ why E?" in text)
        assert status_file(home).with_suffix(".inbox").read_text() == '@7 ("E") why E?\n'
    finally:
        pane.close()


def test_enter_on_a_selected_option_picks_it(home: Path) -> None:
    pane = selecting_pane(home)
    try:
        pane.press("Up", "Up", "Up")
        pane.press("Enter")
        pane.wait_for(lambda text: "▶ blue" in text and "red" not in text)
        assert status_file(home).with_suffix(".inbox").read_text() == '@3 ("Pick one: › blue")\n'
    finally:
        pane.close()


def test_right_opens_a_selected_fold_and_left_folds_it_again(home: Path) -> None:
    pane = selecting_pane(home)
    try:
        pane.press("Up", "Up")
        pane.press("Right")
        pane.wait_for(lambda text: "✓ A" in text and "2 done" not in text)
        pane.press("Left")
        pane.wait_for(lambda text: "2 done: A · B" in text)
    finally:
        pane.close()


def test_ctrl_r_turns_selection_on_and_off(home: Path) -> None:
    status_file(home).write_text(SELECTION_STATUS)
    status_file(home).with_suffix(".history").write_text("an earlier request\n")
    pane = Pane(home)
    try:
        assert not highlighted_rows(pane)
        pane.press("C-r")
        pane.wait_for(lambda text: "↑↓ pick · type to comment" in text)
        assert any("D" in row for row in highlighted_rows(pane))
        pane.press("C-r")
        pane.press("Up")
        assert pane.input_line() == "❯ an earlier request"
    finally:
        pane.close()


def test_the_selection_stays_on_its_item_when_the_status_changes(home: Path) -> None:
    pane = selecting_pane(home)
    try:
        pane.press("Down", "Down")
        status_file(home).write_text(SELECTION_STATUS.replace("- [ ] E\n", "- [ ] New\n- [ ] E\n"))
        pane.wait_for(lambda text: "New" in text)
        assert any("E" in row and "New" not in row for row in highlighted_rows(pane))
    finally:
        pane.close()


def test_with_selection_on_a_typed_reference_moves_the_selection_and_leaves_the_line_empty(home: Path) -> None:
    pane = selecting_pane(home)
    try:
        pane.type("@6")
        pane.wait_for(lambda text: any("D1" in row for row in highlighted_rows(pane)))
        assert "@6" not in pane.text()
        pane.type("why?")
        pane.press("Enter")
        pane.wait_for(lambda text: "▶ why?" in text)
        assert status_file(home).with_suffix(".inbox").read_text() == '@6 ("D1") why?\n'
    finally:
        pane.close()


def test_the_plan_line_being_commented_on_stays_selected_when_claude_rewrites_the_plan(home: Path) -> None:
    pane = open_plan(home)
    try:
        pane.press("Down", "Down")
        pane.type("why apart?")
        plan = status_file(home).with_suffix(".plan")
        plan.write_text(PLAN.replace("## Decision\n", "## Context\nA new paragraph above.\n\n## Decision\n"))
        rows = pane.wait_for(lambda text: "A new paragraph above." in text).split("\n")
        comment = next(i for i, row in enumerate(rows) if "❯ why apart?" in row)
        assert "Keep the plan apart from the status." in rows[comment - 1]
        plan.write_text(PLAN.replace("Keep the plan apart from the status.", "Keep the plan apart from the status file."))
        rows = pane.wait_for(lambda text: "status file." in text).split("\n")
        comment = next(i for i, row in enumerate(rows) if "❯ why apart?" in row)
        assert "Keep the plan apart from the status file." in rows[comment - 1]
    finally:
        pane.close()


def test_the_viewer_exits_when_its_terminal_closes_even_with_hangups_ignored(home: Path) -> None:
    write_steps(home, 2)
    previous = signal.signal(signal.SIGHUP, signal.SIG_IGN)
    try:
        pid, terminal = pty.fork()
        if pid == 0:
            os.environ.update(HOME=str(home), TERM="xterm-256color", REX_BLOCK="", PITWALL_NOTIFY="off")
            os.environ.pop("XDG_STATE_HOME", None)
            os.execv(pitwall_binary(), [str(pitwall_binary()), status_file(home).stem])
    finally:
        signal.signal(signal.SIGHUP, previous)
    time.sleep(1.5)
    os.read(terminal, 65536)
    os.close(terminal)
    for _ in range(30):
        done, status = os.waitpid(pid, os.WNOHANG)
        if done:
            assert os.waitstatus_to_exitcode(status) == 0
            return
        time.sleep(0.1)
    os.kill(pid, signal.SIGKILL)
    raise AssertionError("the viewer kept running after its terminal closed")


def test_a_new_question_or_plan_is_notified_and_slash_notify_turns_it_off(home: Path) -> None:
    write_steps(home, 2)
    notified = home / "notified"
    fake_command(home, "osascript", f'echo "$2" >> {shlex.quote(str(notified))}')
    pane = Pane(home, extra_env="REX_BLOCK= PITWALL_NOTIFY=questions")
    try:
        assert not notified.exists()
        write_steps(home, 2, "Which colour?")
        pane.wait_for(lambda text: "Which colour?" in text)
        pane.wait_for(lambda text: notified.exists() and "Claude asks: Which colour?" in notified.read_text())
        status_file(home).with_suffix(".plan").write_text(PLAN)
        pane.wait_for(lambda text: notified.exists() and "Claude wrote a plan for review" in notified.read_text())
        status_file(home).with_suffix(".answers.md").write_text("## Why are the tests slow?\n\nThe disk.\n")
        pane.wait_for(lambda text: "Claude answered: Why are the tests slow?" in notified.read_text())
        pane.type("/notify")
        pane.press("Enter")
        pane.type("/notify")
        pane.press("Enter")
        write_steps(home, 2, "Which size?")
        time.sleep(1.5)
        assert "Which size?" not in notified.read_text()
    finally:
        pane.close()


def test_the_answers_tab_shows_the_newest_answer_first_and_ctrl_y_folds_a_dismissed_one(home: Path) -> None:
    write_steps(home, 2)
    answers = status_file(home).with_suffix(".answers.md")
    answers.write_text("## Why are the tests slow?\n\nThe disk.\n\n## Which tab draws it?\n\nThe plan's.\n")
    dismissed = status_file(home).with_suffix(".answers.dismissed")
    pane = Pane(home)
    try:
        pane.wait_for(lambda text: "Answers ·2" in text)
        pane.type("/answers")
        pane.press("Enter")
        text = pane.wait_for(lambda text: "The disk." in text and "The plan's." in text)
        assert text.index("Which tab draws it?") < text.index("Why are the tests slow?")
        pane.press("C-y")
        pane.wait_for(lambda text: "Answers ·1" in text and "The plan's." not in text and "Which tab draws it?" in text and "The disk." in text)
        assert dismissed.read_text() == "Which tab draws it?\n"
        pane.press("C-y")
        pane.wait_for(lambda text: "Answers ·2" in text and "The plan's." in text)
    finally:
        pane.close()


def test_an_answer_card_lets_typing_through_ctrl_y_dismisses_it_and_enter_opens_the_answers_tab(home: Path) -> None:
    write_steps(home, 2)
    answers = status_file(home).with_suffix(".answers.md")
    answers.write_text("## Why are the tests slow?\n\nThe disk.\n")
    pane = Pane(home)
    try:
        pane.wait_for(lambda text: "╭─ Why are the tests slow? " in text and "The disk." in text and "Step 1" in text)
        pane.type("hello there")
        pane.press("Enter")
        pane.wait_for(lambda text: status_file(home).with_suffix(".inbox").exists() and "Why are the tests slow?" in text)
        assert status_file(home).with_suffix(".inbox").read_text() == "hello there\n"
        pane.press("C-y")
        pane.wait_for(lambda text: "The disk." not in text and "Why are the tests slow?" not in text)
        answers.write_text(answers.read_text() + "\n## Which tab draws it?\n\nThe plan's.\n")
        pane.wait_for(lambda text: "╭─ Which tab draws it? " in text)
        pane.press("Enter")
        pane.wait_for(lambda text: "The plan's." in text and "Why are the tests slow?" in text and "╭─" not in text)
    finally:
        pane.close()


def test_in_the_answers_tab_shift_arrows_fold_and_open_a_dismissed_answer_and_ctrl_y_resets_its_fold(home: Path) -> None:
    write_steps(home, 2)
    status_file(home).with_suffix(".answers.md").write_text("## Why are the tests slow?\n\nThe disk.\n\n## Which tab draws it?\n\nThe plan's.\n")
    pane = Pane(home)
    try:
        pane.wait_for(lambda text: "Answers ·2" in text)
        pane.type("/answers")
        pane.press("Enter")
        pane.wait_for(lambda text: "The plan's." in text)
        pane.press("C-y")
        pane.wait_for(lambda text: "Answers ·1" in text and "The plan's." not in text)
        pane.press("S-Right")
        pane.wait_for(lambda text: "Answers ·1" in text and "The plan's." in text)
        pane.press("S-Left")
        pane.wait_for(lambda text: "The plan's." not in text)
        pane.press("C-y")
        pane.wait_for(lambda text: "Answers ·2" in text and "The plan's." in text)
        pane.press("S-Left")
        pane.wait_for(lambda text: "Answers ·2" in text and "The plan's." not in text)
    finally:
        pane.close()


def test_with_centred_scrolling_the_selected_plan_line_stays_in_the_middle_until_the_end(home: Path) -> None:
    write_steps(home, 2)
    pane = Pane(home, extra_env="REX_BLOCK= PITWALL_SCROLL=centre")
    long_plan = "# Plan\n\n" + "".join(f"Line {n}\n\n" for n in range(1, 41))
    status_file(home).with_suffix(".plan").write_text(long_plan)
    try:
        pane.wait_for(lambda text: "Under review · Plan" in text)

        def selected_row() -> int:
            return next(y for y, row in enumerate(pane.text_with_styles().split("\n")) if re.search(r"\x1b\[(\d+;)*7m", row))

        assert selected_row() < HEIGHT // 3
        pane.press(*["Down"] * 20)
        time.sleep(0.5)
        middle = selected_row()
        assert HEIGHT // 3 <= middle <= HEIGHT * 2 // 3
        pane.press("Down")
        time.sleep(0.5)
        assert selected_row() == middle
        pane.press(*["Down"] * 40)
        time.sleep(0.5)
        assert selected_row() > middle
    finally:
        pane.close()


def test_page_down_moves_the_selection_a_page_and_the_arrows_go_on_from_there(home: Path) -> None:
    write_steps(home, 2)
    pane = Pane(home)
    status_file(home).with_suffix(".plan").write_text("# Plan\n\n" + "".join(f"Line {n}\n\n" for n in range(1, 61)))
    try:
        pane.wait_for(lambda text: "Under review · Plan" in text)

        def selected_text() -> str:
            row = next(row for row in pane.text_with_styles().split("\n") if re.search(r"\x1b\[(\d+;)*7m", row))
            return re.sub(r"\x1b\[[0-9;]*m", "", row).strip()

        pane.press("NPage")
        time.sleep(0.5)
        paged = int(selected_text().split()[-1])
        assert paged > 2
        pane.press("Down")
        time.sleep(0.5)
        assert selected_text() == f"Line {paged + 1}"
        pane.press("PPage")
        time.sleep(0.5)
        assert int(selected_text().split()[-1]) < paged
    finally:
        pane.close()


def go_environment() -> dict[str, str]:
    """Go on PATH and the user's caches, so a build under a test's $HOME needs no network."""
    go = Path(shutil.which("go"))
    caches = subprocess.run([go, "env", "GOMODCACHE", "GOCACHE", "GOPATH"], capture_output=True, text=True, check=True).stdout.split()
    return {"PATH": f"/usr/bin:/bin:{go.parent}", **dict(zip(("GOMODCACHE", "GOCACHE", "GOPATH"), caches))}


def copy_go_module_into(clone: Path) -> Path:
    for name in ("cmd", "internal"):
        shutil.copytree(REPO / name, clone / name)
    for name in ("go.mod", "go.sum"):
        shutil.copy(REPO / name, clone / name)
    return clone


def test_dev_update_builds_the_viewer_again_and_restarts_it_keeping_what_it_showed(tmp_path: Path, home: Path) -> None:
    clone = copy_go_module_into(tmp_path / "clone")
    go = go_environment()
    subprocess.run(["go", "build", "-o", "build/pitwall", "./cmd/pitwall"], cwd=clone, env={**os.environ, **go}, check=True)
    labels = clone / "internal" / "plans" / "files.go"
    code = labels.read_text()
    write_steps(home, 2)
    pane = Pane(home, viewer=clone / "build" / "pitwall", extra_env="REX_BLOCK= " + " ".join(f"{name}={shlex.quote(value)}" for name, value in go.items() if name != "PATH"))
    status_file(home).with_suffix(".plan").write_text(PLAN)
    try:
        pane.wait_for(lambda text: "Under review · Plan" in text)
        pane.press("Down", "Down")
        labels.write_text(code.replace('"Under review"', '"In review"'))
        time.sleep(1)
        assert "Under review · Plan" in pane.text()
        labels.write_text(code + "\nundefined_name\n")
        pane.type("/dev-update")
        pane.press("Enter")
        pane.wait_for(lambda text: "fails to build" in text and "syntax error" in text, seconds=60)
        pane.press("Escape")
        labels.write_text(code.replace('"Under review"', '"In review"'))
        pane.type("/dev-update")
        pane.press("Enter")
        pane.wait_for(lambda text: "In review · Plan" in text, seconds=60)
        pane.type("x")
        rows = pane.rows()
        comment = next(i for i, row in enumerate(rows) if "❯ x" in row)
        assert "Keep the plan apart from the status." in rows[comment - 1]
    finally:
        pane.close()


def test_sigusr1_builds_the_viewer_again_and_restarts_it_as_dev_update_does(tmp_path: Path, home: Path) -> None:
    clone = copy_go_module_into(tmp_path / "clone")
    go = go_environment()
    subprocess.run(["go", "build", "-o", "build/pitwall", "./cmd/pitwall"], cwd=clone, env={**os.environ, **go}, check=True)
    labels = clone / "internal" / "plans" / "files.go"
    write_steps(home, 2)
    pane = Pane(home, viewer=clone / "build" / "pitwall", extra_env="REX_BLOCK= " + " ".join(f"{name}={shlex.quote(value)}" for name, value in go.items() if name != "PATH"))
    status_file(home).with_suffix(".plan").write_text(PLAN)
    try:
        pane.wait_for(lambda text: "Under review · Plan" in text)
        labels.write_text(labels.read_text().replace('"Under review"', '"In review"'))
        os.kill(int(pane.tmux("display-message", "-p", "#{pane_pid}")), signal.SIGUSR1)
        pane.wait_for(lambda text: "In review · Plan" in text, seconds=60)
    finally:
        pane.close()


def session_with_changes(home: Path, subject: str = "Add the parser") -> tuple[Path, str]:
    """A repo with a commit from before the session, one made in it, an edit and a new file; the session's transcript."""
    repo = home / "repo"
    repo.mkdir()

    def run(*args: str) -> str:
        return subprocess.run(["git", "-C", str(repo), "-c", "user.name=t", "-c", "user.email=t@t", *args], capture_output=True, text=True, check=True).stdout

    run("init", "-q")
    (repo / "parser.py").write_text("one\n")
    run("add", ".")
    run("commit", "-q", "-m", "Before the session")
    start = run("rev-parse", "HEAD").strip()
    (repo / "parser.py").write_text("one\ntwo\n")
    run("commit", "-q", "-am", subject)
    session_commit = run("rev-parse", "--short", "HEAD").strip()
    (repo / "parser.py").write_text("one\ntwo\nthree\n")
    (repo / "tests").mkdir()
    (repo / "tests" / "notes.md").write_text("notes\n")
    status_file(home).with_suffix(".repos").write_text(json.dumps({str(repo): start}))
    edits = [{"type": "tool_use", "name": "Edit", "input": {"file_path": str(repo / "parser.py")}}, {"type": "tool_use", "name": "Write", "input": {"file_path": str(repo / "tests" / "notes.md")}}]
    transcript = home / ".claude" / "projects" / "p" / f"{SESSION}.jsonl"
    transcript.parent.mkdir(parents=True)
    transcript.write_text(json.dumps({"cwd": str(repo), "timestamp": "2026-12-07T10:00:00Z", "message": {"content": edits}}) + "\n")
    return repo, session_commit


def test_the_changes_tab_shows_the_working_directorys_repo_and_not_the_status_files_repo(home: Path) -> None:
    write_steps(home, 2)

    def git(repo: Path, *args: str) -> str:
        return subprocess.run(["git", "-C", str(repo), "-c", "user.name=t", "-c", "user.email=t@t", *args], capture_output=True, text=True, check=True).stdout

    claude_dir, repo = home / ".claude", home / "repo"
    repo.mkdir()
    for each in (claude_dir, repo):
        git(each, "init", "-q")
        (each / "kept.txt").write_text("one\n")
        git(each, "add", "kept.txt")
        git(each, "commit", "-q", "-m", "Before the session")
    (claude_dir / "kept.txt").write_text("unrelated\n")
    status_file(home).with_suffix(".repos").write_text(json.dumps({str(repo): git(repo, "rev-parse", "HEAD").strip()}))
    (repo / "kept.txt").write_text("one\ntwo\n")
    git(repo, "commit", "-q", "-am", "Edited through Bash")
    bash = {"type": "tool_use", "name": "Bash", "input": {"command": "sed -i s/x/y/ kept.txt"}}
    status_write = {"type": "tool_use", "name": "Write", "input": {"file_path": str(status_file(home))}}
    transcript = home / ".claude" / "projects" / "p" / f"{SESSION}.jsonl"
    transcript.parent.mkdir(parents=True)
    records = [{"cwd": str(repo), "timestamp": "2026-12-07T10:00:00Z", "message": {"content": [bash]}}, {"timestamp": "2026-12-07T10:01:00Z", "message": {"content": [status_write]}}]
    transcript.write_text("".join(json.dumps(record) + "\n" for record in records))
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t")
        text = pane.wait_for(lambda text: "+two" in text)
        assert "unrelated" not in text
        pane.press("C-s", "C-s")
        pane.wait_for(lambda text: "Commits in 1 repo" in text and "Edited through Bash" in text)
    finally:
        pane.close()


def test_the_changes_tab_opens_on_the_diff_since_the_session_started_and_moves_between_files(home: Path) -> None:
    write_steps(home, 2)
    session_with_changes(home)
    pane = Pane(home)
    inbox = status_file(home).with_suffix(".inbox")
    try:
        pane.press("C-t", "C-t")
        text = pane.wait_for(lambda text: "Since review · 2 files" in text and "+two" in text and "+three" in text)
        assert "notes" not in text
        assert pane.rows()[next(i for i, row in enumerate(pane.rows()) if row.startswith("──")) + 1].startswith("◀")
        pane.press("Down", "Down", "Down", "Down")
        pane.type("why three?")
        pane.press("Enter")
        pane.wait_for(lambda text: "▶ why three?" in text)
        assert inbox.read_text() == '@file parser.py:3 ("three") why three?\n'
        pane.press("C-n")
        pane.wait_for(lambda text: "+notes" in text and "+three" not in text)
        pane.press("C-f")
        text = pane.wait_for(lambda text: "parser.py · +2 −0" in text and "notes.md · new" in text and "+notes" not in text)
        assert re.search(r"^ +tests/\n +notes\.md · new", text, flags=re.M)
        pane.press("Up", "Up")
        pane.type("and this?")
        pane.press("Enter")
        pane.wait_for(lambda text: "this?" in inbox.read_text())
        assert inbox.read_text().splitlines()[-1] == "@file parser.py and this?"
        pane.press("Enter")
        pane.wait_for(lambda text: "+three" in text)
        pane.press("Escape")
        pane.wait_for(lambda text: "Step 1" in text and "Since review" not in text)
    finally:
        pane.close()


def test_ctrl_y_marks_a_file_reviewed_and_a_later_edit_shows_only_what_changed_since(home: Path) -> None:
    write_steps(home, 2)
    repo, _ = session_with_changes(home)
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t")
        pane.wait_for(lambda text: "+three" in text)
        pane.press("C-y")
        pane.wait_for(lambda text: "+notes" in text)
        pane.press("C-f")
        pane.wait_for(lambda text: "✓ parser.py · reviewed" in text)
        (repo / "parser.py").write_text("one\ntwo\nthree\nfour\n")
        pane.wait_for(lambda text: "● parser.py · +1 −0" in text, seconds=5)
        pane.press("Up", "Up", "Enter")
        text = pane.wait_for(lambda text: "+four" in text)
        assert "+three" not in text
    finally:
        pane.close()


def test_a_request_typed_in_the_changes_names_the_file_shown(home: Path) -> None:
    write_steps(home, 2)
    session_with_changes(home)
    pane = Pane(home)
    inbox = status_file(home).with_suffix(".inbox")
    try:
        pane.press("C-t", "C-t")
        pane.wait_for(lambda text: "+three" in text)
        pane.type("why this?")
        pane.press("Enter")
        pane.wait_for(lambda text: inbox.exists() and "this?" in inbox.read_text())
        assert re.fullmatch(r"@file \S+ why this\?\n", inbox.read_text())
    finally:
        pane.close()


def test_a_directory_picked_in_the_file_list_takes_a_comment_and_ctrl_y_reviews_its_files(home: Path) -> None:
    write_steps(home, 2)
    session_with_changes(home)
    pane = Pane(home)
    inbox = status_file(home).with_suffix(".inbox")
    try:
        pane.press("C-t", "C-t")
        pane.wait_for(lambda text: "+three" in text)
        pane.press("C-f", "Down")
        pane.type("why here?")
        pane.press("Enter")
        pane.wait_for(lambda text: inbox.exists() and "here?" in inbox.read_text())
        assert inbox.read_text() == "@file tests/ why here?\n"
        pane.press("C-y")
        pane.wait_for(lambda text: re.search(r"✓ +notes\.md · reviewed", text) and "✓ tests/" in text)
        assert "✓ parser.py" not in pane.text()
        pane.press("Enter")
        pane.wait_for(lambda text: "+three" in text)
    finally:
        pane.close()


def session_with_two_hunks(home: Path) -> Path:
    """Writes a repo whose a.py changed in two places far apart, a new b.py, and the session's transcript; returns the repo."""
    repo = home / "repo"
    repo.mkdir()

    def git(*args: str) -> str:
        return subprocess.run(["git", "-C", str(repo), "-c", "user.name=t", "-c", "user.email=t@t", *args], capture_output=True, text=True, check=True).stdout

    git("init", "-q")
    lines = [f"line {n}\n" for n in range(1, 31)]
    (repo / "a.py").write_text("".join(lines))
    git("add", ".")
    git("commit", "-q", "-m", "Before the session")
    status_file(home).with_suffix(".repos").write_text(json.dumps({str(repo): git("rev-parse", "HEAD").strip()}))
    lines[2], lines[24] = "early change\n", "late change\n"
    (repo / "a.py").write_text("".join(lines))
    (repo / "b.py").write_text("new file\n")
    edits = [{"type": "tool_use", "name": "Write", "input": {"file_path": str(repo / name)}} for name in ("a.py", "b.py")]
    transcript = home / ".claude" / "projects" / "p" / f"{SESSION}.jsonl"
    transcript.parent.mkdir(parents=True)
    transcript.write_text(json.dumps({"cwd": str(repo), "timestamp": "2026-12-07T10:00:00Z", "message": {"content": edits}}) + "\n")
    return repo


def test_a_long_changed_line_is_coloured_and_dimmed_on_every_row_and_reverses_each_word_that_changed(home: Path) -> None:
    write_steps(home, 2)
    repo = session_with_two_hunks(home)
    long_line = "the quick {} fox jumps over the lazy dog and keeps on running far beyond the {} hills\n"
    (repo / "a.py").write_text(long_line.format("brown", "green"))
    git = ["git", "-C", str(repo), "-c", "user.name=t", "-c", "user.email=t@t"]
    subprocess.run([*git, "commit", "-qam", "Long line"], check=True)
    head = subprocess.run([*git, "rev-parse", "HEAD"], capture_output=True, text=True, check=True).stdout.strip()
    status_file(home).with_suffix(".repos").write_text(json.dumps({str(repo): head}))
    (repo / "a.py").write_text(long_line.format("red", "purple"))
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t")
        pane.wait_for(lambda text: "purple" in text)
        styled = pane.text_with_styles().split("\n")
        plain = [re.sub(r"\x1b\[[0-9;]*m", "", row) for row in styled]
        added = next(i for i, row in enumerate(plain) if row.strip().startswith("+the quick"))
        # The row the added line wraps onto is green and dimmed too.
        assert re.search(r"\x1b\[(\d+;)*2(;\d+)*m", styled[added]) and re.search(r"\x1b\[(\d+;)*32m", styled[added + 1]) and plain[added + 1].strip()
        assert re.search(r"\x1b\[(\d+;)*7(;\d+)*m(\x1b\[[0-9;]*m)*red\b", styled[added])
        purple_row = next(row for row in styled if "purple" in re.sub(r"\x1b\[[0-9;]*m", "", row))
        assert re.search(r"\x1b\[(\d+;)*7(;\d+)*m(\x1b\[[0-9;]*m)*purple", purple_row)
        green_row = next(row for row in styled if "green" in re.sub(r"\x1b\[[0-9;]*m", "", row))
        assert re.search(r"\x1b\[(\d+;)*7(;\d+)*m(\x1b\[[0-9;]*m)*green", green_row)
    finally:
        pane.close()


def selected_row(pane: Pane) -> str:
    row = next((row for row in pane.text_with_styles().split("\n")[1:] if re.search(r"\x1b\[(\d+;)*7m", row)), "")
    # Without the marks the gutter may draw on it: ◀ for the hidden file list, ↑↓ for more lines.
    return re.sub(r"^[◀↑↓]", "", re.sub(r"\x1b\[[0-9;]*m", "", row)).strip()


def test_shift_arrows_go_from_hunk_to_hunk_and_on_to_the_next_file(home: Path) -> None:
    write_steps(home, 2)
    session_with_two_hunks(home)
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t")
        pane.wait_for(lambda text: "+early change" in text)
        pane.press("S-Down")
        pane.wait_for(lambda text: selected_row(pane).startswith("a.py:1"))
        pane.press("S-Down")
        pane.wait_for(lambda text: selected_row(pane).startswith("a.py:22"))
        pane.press("S-Down")
        pane.wait_for(lambda text: "+new file" in text and selected_row(pane).startswith("b.py:1"))
        pane.press("S-Up")
        pane.wait_for(lambda text: "+late change" in text and selected_row(pane).startswith("a.py:22"))
    finally:
        pane.close()


def test_ctrl_y_in_the_diff_reviews_the_hunk_and_the_last_one_the_file(home: Path) -> None:
    write_steps(home, 2)
    session_with_two_hunks(home)
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t")
        pane.wait_for(lambda text: "+early change" in text)
        pane.press("S-Down", "C-y")
        pane.wait_for(lambda text: "+early change" not in text and "+late change" in text and selected_row(pane).startswith("a.py:22"))
        pane.press("C-y")
        pane.wait_for(lambda text: "+new file" in text)
        pane.press("C-f")
        pane.wait_for(lambda text: "✓ a.py · reviewed" in text)
        pane.wait_for(lambda text: "a.py" not in text, seconds=20)
    finally:
        pane.close()


def test_alt_y_reviews_every_file(home: Path) -> None:
    write_steps(home, 2)
    session_with_two_hunks(home)
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t")
        pane.wait_for(lambda text: "+early change" in text)
        pane.press("M-y", "C-f")
        pane.wait_for(lambda text: "✓ a.py · reviewed" in text and "✓ b.py · reviewed" in text)
    finally:
        pane.close()


def test_ctrl_s_shows_the_uncommitted_changes_the_commits_then_the_branch(home: Path) -> None:
    write_steps(home, 2)
    _, session_commit = session_with_changes(home)
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t")
        pane.wait_for(lambda text: "Since review" in text)
        pane.press("C-s")
        text = pane.wait_for(lambda text: "Uncommitted · 2 files · +1 −0" in text and "+three" in text)
        assert "+two" not in text
        pane.press("C-s")
        text = pane.wait_for(lambda text: "Commits in 1 repo" in text and session_commit in text and "Add the parser" in text)
        # The commit the session started from shows too, as context.
        assert "Before the session" in text
        # The repo's initial branch, main or master as init.defaultBranch names it, so only what is uncommitted differs.
        pane.press("Down", "C-y", "C-s")
        pane.wait_for(lambda text: re.search(r"Since ma(in|ster) · 2 files · \+1 −0", text))
        pane.press("C-s")
        pane.wait_for(lambda text: "Since review" in text and "+three" in text and "+two" not in text)
    finally:
        pane.close()


def test_a_commit_message_too_long_for_the_pane_wraps_with_the_graph_line_carried_on(home: Path) -> None:
    write_steps(home, 2)
    session_with_changes(home, "Add the parser, which reads every line of the input and keeps the ones the next step needs, then ends with zebra")
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t")
        pane.wait_for(lambda text: "Since review" in text)
        pane.press("C-s", "C-s")
        rows = pane.wait_for(lambda text: "zebra" in text).split("\n")
        wrapped_row = next(row for row in rows if "zebra" in row)
        assert "Add the parser" not in wrapped_row and wrapped_row.strip().startswith("│")
    finally:
        pane.close()


def test_the_branch_scope_falls_back_to_master_and_slash_base_picks_another_ref(home: Path) -> None:
    write_steps(home, 2)
    repo, _ = session_with_changes(home)

    def run(*args: str) -> str:
        return subprocess.run(["git", "-C", str(repo), "-c", "user.name=t", "-c", "user.email=t@t", *args], capture_output=True, text=True, check=True).stdout

    run("checkout", "-q", "-b", "feature")
    for branch in ("main", "master"):
        subprocess.run(["git", "-C", str(repo), "branch", "-q", "-D", branch], capture_output=True)
    run("branch", "master", run("rev-list", "--max-parents=0", "HEAD").strip())
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t")
        pane.wait_for(lambda text: "Since review" in text)
        pane.press("C-s", "C-s", "C-s")
        # A line committed in the session and one not yet, and the new file, whose lines aren't counted.
        pane.wait_for(lambda text: "Since master · 2 files · +2 −0" in text and "+two" in text and "+three" in text)
        pane.type("/base main")
        pane.press("Enter")
        pane.wait_for(lambda text: "No main in repo" in text)
        pane.type("/base HEAD")
        pane.press("Enter")
        text = pane.wait_for(lambda text: "Since HEAD · 2 files · +1 −0" in text and "+three" in text)
        assert "+two" not in text
        assert status_file(home).with_suffix(".base").read_text() == "HEAD\n"
        pane.type("/base")
        pane.press("Enter")
        pane.wait_for(lambda text: "Since master" in text)
        assert not status_file(home).with_suffix(".base").exists()
    finally:
        pane.close()


def test_the_file_list_shows_beside_the_diff_on_a_wide_pane_and_a_click_on_the_arrow_shows_it_in_place_on_a_narrow_one(home: Path) -> None:
    write_steps(home, 2)
    session_with_changes(home)
    pane = Pane(home, extra_env="PITWALL_DIFF=wide")
    try:
        pane.press("C-t", "C-t")
        rows = pane.wait_for(lambda text: "notes.md · new" in text and "+three" in text).split("\n")
        assert any("parser.py · +2 −0" in row and "│" in row for row in rows)
        pane.press("C-f", "Down")
        pane.wait_for(lambda text: "+notes" in text and "+three" not in text)
        pane.press("Right", "Down")
        time.sleep(0.5)
        assert "+notes" in pane.text()
        pane.press("Left", "Up", "Up", "Up")
        pane.wait_for(lambda text: "+three" in text and "+notes" not in text)
        notes_row = next(i for i, row in enumerate(pane.rows()) if "notes.md · new" in row)
        pane.tmux("send-keys", "-l", click_row(notes_row))
        pane.wait_for(lambda text: "+notes" in text and "+three" not in text)
        pane.press("C-b")
        rows = pane.wait_for(lambda text: "notes.md · new" not in text).split("\n")
        hint_row = next(i for i, row in enumerate(rows) if row.startswith("◀"))
        pane.tmux("send-keys", "-l", f"\x1b[<0;1;{hint_row + 1}M\x1b[<0;1;{hint_row + 1}m")
        pane.wait_for(lambda text: "notes.md · new" in text)
        # A pane as narrow as a phone's has no room for the list beside the diff, so the ◀ shows it in place.
        pane.tmux("resize-window", "-x", "45")
        rows = pane.wait_for(lambda text: "notes.md · new" not in text and "+notes" in text).split("\n")
        hint_row = next(i for i, row in enumerate(rows) if row.startswith("◀"))
        pane.tmux("send-keys", "-l", f"\x1b[<0;1;{hint_row + 1}M\x1b[<0;1;{hint_row + 1}m")
        pane.wait_for(lambda text: "notes.md · new" in text and "+notes" not in text)
    finally:
        pane.close()


def test_a_comment_on_the_changes_shows_only_in_the_changes_tab(home: Path) -> None:
    write_steps(home, 2)
    session_with_changes(home)
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t")
        pane.wait_for(lambda text: "+three" in text)
        pane.type("why three?")
        pane.press("Enter")
        pane.wait_for(lambda text: "▶ why three?" in text)
        pane.press("C-t")
        text = pane.wait_for(lambda text: "Since review" not in text)
        assert "why three?" not in text
    finally:
        pane.close()


def test_enter_opens_a_commit_whose_lines_take_comments_and_esc_goes_back(home: Path) -> None:
    write_steps(home, 2)
    _, session_commit = session_with_changes(home)
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t", "C-s", "C-s")
        pane.wait_for(lambda text: session_commit in text and "Add the parser" in text)
        pane.press("Down")
        pane.press("Enter")
        pane.wait_for(lambda text: f"Commit {session_commit}" in text and "+two" in text)
        pane.press("Down", "Down", "Down", "Down", "Down")
        pane.type("why two?")
        pane.press("Enter")
        rows = pane.wait_for(lambda text: "▶ why two?" in text).split("\n")
        sent = next(i for i, row in enumerate(rows) if "▶ why two?" in row)
        assert "+two" in rows[sent - 1]
        assert re.fullmatch(rf'@commit {session_commit}\w* parser.py:2 \("two"\) why two\?\n', status_file(home).with_suffix(".inbox").read_text())
        pane.press("Escape")
        pane.wait_for(lambda text: "Commits in 1 repo" in text)
    finally:
        pane.close()


def test_an_opened_commit_lists_its_files_under_its_message_and_a_comment_on_one_names_the_file(home: Path) -> None:
    write_steps(home, 2)
    _, session_commit = session_with_changes(home)
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t", "C-s", "C-s")
        pane.wait_for(lambda text: session_commit in text and "Add the parser" in text)
        pane.press("Down", "Enter")
        rows = pane.wait_for(lambda text: "• parser.py · +1 −0" in text).split("\n")
        assert next(i for i, row in enumerate(rows) if "• parser.py" in row) < next(i for i, row in enumerate(rows) if "+two" in row)
        pane.press("Down")
        pane.type("why this file?")
        pane.press("Enter")
        pane.wait_for(lambda text: "▶ why this file?" in text)
        assert re.fullmatch(rf"@commit {session_commit}\w* parser.py why this file\?\n", status_file(home).with_suffix(".inbox").read_text())
    finally:
        pane.close()


def test_a_commit_opened_stays_open_when_a_command_leaves_the_tab_and_comes_back(home: Path) -> None:
    write_steps(home, 2)
    _, session_commit = session_with_changes(home)
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t", "C-s", "C-s")
        pane.wait_for(lambda text: session_commit in text and "Add the parser" in text)
        pane.press("Down", "Enter")
        pane.wait_for(lambda text: "• parser.py · +1 −0" in text)
        for command in ("/plan", "/changes"):
            pane.type(command)
            pane.press("Enter")
        pane.wait_for(lambda text: "• parser.py · +1 −0" in text and "Esc back to the list" in text)
    finally:
        pane.close()


def test_the_commit_graph_bolds_each_ids_prefix_and_right_shows_its_files_with_coloured_counts(home: Path) -> None:
    write_steps(home, 2)
    _, session_commit = session_with_changes(home)
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t", "C-s", "C-s")
        pane.wait_for(lambda text: "Commits in 1 repo" in text and session_commit in text)
        commit_row = next(row for row in pane.text_with_styles().split("\n") if session_commit[:4] in re.sub(r"\x1b\[[0-9;]*m", "", row))
        assert re.search(rf"\x1b\[(\d+;)*1m{session_commit[:4]}", commit_row)
        pane.press("Down", "Right")
        pane.wait_for(lambda text: "parser.py · +1 −0" in text)
        row = next(row for row in pane.text_with_styles().split("\n") if "parser.py" in row)
        assert re.search(r"\x1b\[(\d+;)*32m\+1", row) and re.search(r"\x1b\[(\d+;)*31m−0", row)
        pane.press("Left")
        pane.wait_for(lambda text: "parser.py · +1 −0" not in text)
    finally:
        pane.close()


def test_with_selection_on_a_comment_typed_straight_after_a_reference_drops_the_reference(home: Path) -> None:
    pane = selecting_pane(home)
    try:
        pane.type("@6why?")
        pane.wait_for(lambda text: "❯ why?" in text)
        assert "@6" not in pane.text() and any("D1" in row for row in highlighted_rows(pane))
        pane.press("Enter")
        pane.wait_for(lambda text: "▶ why?" in text)
        assert status_file(home).with_suffix(".inbox").read_text() == '@6 ("D1") why?\n'
    finally:
        pane.close()


def test_a_click_selects_a_line_of_the_changes_and_a_second_click_opens_its_commit(home: Path) -> None:
    write_steps(home, 2)
    _, session_commit = session_with_changes(home)
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t", "C-s", "C-s")
        rows = pane.wait_for(lambda text: "Add the parser" in text).split("\n")
        commit_row = next(i for i, row in enumerate(rows) if "Add the parser" in row)
        pane.tmux("send-keys", "-l", click_row(commit_row))
        pane.wait_for(lambda text: any("Add the parser" in row for row in highlighted_rows(pane)))
        pane.tmux("send-keys", "-l", click_row(commit_row))
        pane.wait_for(lambda text: f"Commit {session_commit}" in text)
    finally:
        pane.close()


def test_up_takes_back_the_last_request_claude_has_not_read_to_edit_it(home: Path) -> None:
    write_steps(home, 2)
    pane = Pane(home)
    inbox = status_file(home).with_suffix(".inbox")
    try:
        pane.type("first")
        pane.press("Enter")
        pane.type("@2 second")
        pane.press("Enter")
        pane.wait_for(lambda text: "second" in text)
        assert inbox.read_text() == 'first\n@2 ("Step 1") second\n'
        pane.press("Up")
        pane.wait_for(lambda text: pane.input_line() == "❯ @2 second")
        assert inbox.read_text() == "first\n"
        pane.type(", edited")
        pane.press("Enter")
        pane.wait_for(lambda text: "edited" in text)
        assert inbox.read_text() == 'first\n@2 ("Step 1") second, edited\n'
        pane.type("/edit")
        pane.press("Enter")
        pane.wait_for(lambda text: pane.input_line() == "❯ @2 second, edited")
    finally:
        pane.close()


def test_each_decided_plan_is_kept_and_the_list_of_plans_opens_one(home: Path) -> None:
    pane = open_plan(home)
    plan = status_file(home).with_suffix(".plan")
    try:
        pane.type("/approve")
        pane.press("Enter")
        pane.wait_for(lambda text: not plan.exists())
        plan.write_text(PLAN.replace("# Plan", "# Second plan"))
        pane.wait_for(lambda text: "Second plan" in text)
        pane.type("/reject")
        pane.press("Enter")
        pane.wait_for(lambda text: not plan.exists())
        assert status_file(home).with_suffix(".plan.1.approved").read_text() == PLAN
        assert "Second plan" in status_file(home).with_suffix(".plan.1.rejected").read_text()
        pane.press("C-t")
        pane.wait_for(lambda text: "✗ Rejected ·" in text and "Second plan" in text)
        pane.press("Left")
        pane.wait_for(lambda text: "✗ Second plan" in text and "✓ Plan" in text)
        pane.press("Down")
        pane.press("Enter")
        pane.wait_for(lambda text: "✓ Approved ·" in text and "Second plan" not in text)
    finally:
        pane.close()


def test_ctrl_t_walks_the_tabs_round_and_a_click_on_a_tab_opens_it(pane: Pane) -> None:
    tabs = pane.rows()[0]
    assert tabs.split() == ["Status", "Plan", "Changes", "Later", "│"]
    pane.press("C-t")
    pane.wait_for(lambda text: "opens a new draft" in text)
    pane.press("C-t")
    pane.wait_for(lambda text: "Nothing changed since" in text)
    pane.press("C-t")
    pane.wait_for(lambda text: "working directory isn't known" in text)
    pane.press("C-t")
    pane.wait_for(lambda text: "Step 1" in text and "Nothing changed since" not in text)
    column = tabs.index("Changes") + 2
    pane.type(f"\x1b[<0;{column};1M\x1b[<0;{column};1m")
    pane.wait_for(lambda text: "Nothing changed since" in text)
    column = tabs.index("Plan") + 2
    pane.type(f"\x1b[<0;{column};1M\x1b[<0;{column};1m")
    pane.wait_for(lambda text: "opens a new draft" in text)


def test_ctrl_r_from_the_file_list_goes_to_the_input_line(home: Path) -> None:
    write_steps(home, 2)
    session_with_changes(home)
    pane = Pane(home)
    inbox = status_file(home).with_suffix(".inbox")
    try:
        pane.press("C-t", "C-t")
        pane.wait_for(lambda text: "+three" in text)
        pane.press("C-f")
        pane.wait_for(lambda text: "notes.md · new" in text)
        pane.press("C-r")
        pane.type("plain request")
        pane.press("Enter")
        pane.wait_for(lambda text: inbox.exists() and "plain request" in inbox.read_text())
        assert inbox.read_text() == "@file parser.py plain request\n"
    finally:
        pane.close()


def test_ctrl_r_switches_a_plan_to_input_mode_where_typing_sends_a_plain_request(home: Path) -> None:
    pane = open_plan(home)
    inbox = status_file(home).with_suffix(".inbox")
    try:
        assert highlighted_rows(pane)
        pane.press("C-r")
        pane.wait_for(lambda text: "Ctrl+R select" in text)
        assert not highlighted_rows(pane)
        pane.type("about the whole thing")
        pane.press("Enter")
        pane.wait_for(lambda text: inbox.exists())
        assert inbox.read_text() == "about the whole thing\n"
        pane.press("C-r")
        assert highlighted_rows(pane)
    finally:
        pane.close()


def test_slash_review_all_marks_every_file_reviewed(home: Path) -> None:
    write_steps(home, 2)
    session_with_changes(home)
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t")
        pane.wait_for(lambda text: "+three" in text)
        pane.type("/review-all")
        pane.press("Enter")
        pane.press("C-f")
        pane.wait_for(lambda text: "✓ parser.py · reviewed" in text and re.search(r"✓ +notes\.md · reviewed", text))
    finally:
        pane.close()


def test_ctrl_up_recalls_a_request_while_selecting_and_slash_history_picks_one(home: Path) -> None:
    pane = open_plan(home)
    try:
        pane.press("C-r")
        pane.type("first request")
        pane.press("Enter")
        pane.type("second request")
        pane.press("Enter")
        pane.press("C-r")
        pane.press("C-Up")
        pane.wait_for(lambda text: "❯ second request" in text)
        pane.press(*["BSpace"] * len("second request"))
        pane.type("/history")
        pane.press("Enter")
        pane.wait_for(lambda text: "Last requests" in text and "2  first request" in text)
        pane.type("2")
        pane.wait_for(lambda text: "❯ first request" in text and "Last requests" not in text)
    finally:
        pane.close()


def test_ctrl_o_folds_every_section_of_a_plan_and_again_opens_them(home: Path) -> None:
    pane = open_plan(home)
    try:
        pane.press("C-o")
        text = pane.wait_for(lambda text: "Keep the plan apart" not in text and "Decision" in text)
        assert "Keep every approved plan?" not in text
        pane.press("C-o")
        pane.wait_for(lambda text: "Keep the plan apart" in text and "Keep every approved plan?" in text)
    finally:
        pane.close()


def test_esc_clears_the_line_before_it_leaves_the_tab(home: Path) -> None:
    pane = open_plan(home)
    try:
        pane.type("half a comment")
        pane.press("Escape")
        text = pane.wait_for(lambda text: "half a comment" not in text)
        assert "Under review · Plan" in text
    finally:
        pane.close()


def test_with_review_in_status_on_comments_on_the_changes_show_under_review_in_the_status(home: Path) -> None:
    write_steps(home, 2)
    session_with_changes(home)
    status_file(home).with_suffix(".inbox").write_text('@file parser.py:3 ("three") why three?\n')
    pane = Pane(home)
    try:
        assert "why three?" not in pane.text()
        pane.type("/review-in-status")
        pane.press("Enter")
        rows = pane.wait_for(lambda text: "Review" in text and "why three?" in text).split("\n")
        place = next(i for i, row in enumerate(rows) if row.strip() == "parser.py")
        assert ':3 ("three") why three?' in rows[place + 1]
    finally:
        pane.close()


def test_slash_split_puts_the_file_list_beside_the_diff_and_takes_it_away(home: Path) -> None:
    write_steps(home, 2)
    session_with_changes(home)
    pane = Pane(home)
    try:
        pane.press("C-t", "C-t")
        pane.wait_for(lambda text: "+three" in text and "notes.md · new" not in text)
        pane.type("/split")
        pane.press("Enter")
        pane.wait_for(lambda text: "+three" in text and "notes.md · new" in text)
        pane.type("/split")
        pane.press("Enter")
        pane.wait_for(lambda text: "+three" in text and "notes.md · new" not in text)
    finally:
        pane.close()


def test_side_by_side_puts_removed_lines_beside_the_ones_that_replaced_them(home: Path) -> None:
    write_steps(home, 2)
    repo, _ = session_with_changes(home)
    (repo / "parser.py").write_text("one\nTWO\nthree\n")
    pane = Pane(home, extra_env="PITWALL_DIFF=narrow")
    inbox = status_file(home).with_suffix(".inbox")
    try:
        pane.press("C-t", "C-t")
        pane.wait_for(lambda text: "+TWO" in text)
        pane.type("/side-by-side")
        pane.press("Enter")
        rows = pane.wait_for(lambda text: "│ +TWO" in text).split("\n")
        assert any("one" in row and row.count("one") == 2 for row in rows)
        row = next(i for i, row in enumerate(pane.text_with_styles().split("\n")) if "+TWO" in row)
        assert re.search(r"\x1b\[(\d+;)*32m\+TWO", pane.text_with_styles().split("\n")[row])
        pane.press("Down", "Down", "Down")
        pane.type("why upper?")
        pane.press("Enter")
        pane.wait_for(lambda text: "▶ why upper?" in text)
        assert inbox.read_text() == '@file parser.py:2 ("TWO") why upper?\n'
    finally:
        pane.close()


def test_update_pulls_the_clone_the_binary_was_built_in_and_installs_it(tmp_path: Path) -> None:
    def git(repo: Path, *args: str) -> str:
        return subprocess.run(["git", "-C", str(repo), "-c", "user.name=t", "-c", "user.email=t@t", *args], capture_output=True, text=True, check=True).stdout

    upstream, clone = copy_go_module_into(tmp_path / "upstream"), tmp_path / "clone"
    for name in ("bin/pitwall-inbox-wait", "install.sh", "instructions.md"):
        (upstream / name).parent.mkdir(exist_ok=True)
        shutil.copy(REPO / name, upstream / name)
    git(upstream, "init", "-q")
    # -f, as a user-wide gitignore may leave out bin/.
    git(upstream, "add", "-f", ".")
    git(upstream, "commit", "-q", "-m", "First")
    subprocess.run(["git", "clone", "-q", str(upstream), str(clone)], check=True)
    (upstream / "NEWS").write_text("new\n")
    git(upstream, "add", "NEWS")
    git(upstream, "commit", "-q", "-m", "Second")
    env = {"HOME": str(tmp_path), **go_environment()}
    subprocess.run(["go", "build", "-o", "build/pitwall", "./cmd/pitwall"], cwd=clone, env=env, check=True)
    # The hook commands an earlier install added.
    settings = tmp_path / ".claude" / "settings.json"
    settings.parent.mkdir()
    settings.write_text(json.dumps({"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "~/.claude/hooks/pitwall-gate.py"}]}]}}))
    updated = subprocess.run([clone / "build" / "pitwall", "update"], env=env, capture_output=True, text=True)
    assert updated.returncode == 0, updated.stderr
    assert (clone / "NEWS").exists()
    assert (tmp_path / ".claude" / "bin" / "pitwall").resolve() == (clone / "build" / "pitwall").resolve()
    hooks = json.loads(settings.read_text())["hooks"]
    assert [[hook["command"] for hook in group["hooks"]] for group in hooks["Stop"]] == [["~/.claude/bin/pitwall gate"]]
    assert [[hook["command"] for hook in group["hooks"]] for group in hooks["SessionStart"]] == [["~/.claude/bin/pitwall start"]]


def open_later_tab(pane: Pane) -> None:
    pane.press("C-t", "C-t", "C-t")
    pane.wait_for(lambda text: "Ctrl+A to a plan draft" in text)


def write_ideas(later: Path, *ideas: str) -> list[Path]:
    """The ideas written as files of their own, a day apart, so they list in this order."""
    later.mkdir(parents=True, exist_ok=True)
    files = [later / f"2026-12-0{n}-100000.md" for n in range(1, len(ideas) + 1)]
    for file, idea in zip(files, ideas):
        file.write_text(idea)
    return files


def test_the_later_tab_shows_a_repos_ideas_from_any_of_its_worktrees_as_bullets_with_their_details_under_them(home: Path) -> None:
    write_steps(home, 2)
    repo = home.resolve() / "repo"
    repo.mkdir()
    subprocess.run(["git", "-C", str(repo), "init", "-q"], check=True)
    subprocess.run(["git", "-C", str(repo), "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "Start"], check=True)
    subprocess.run(["git", "-C", str(repo), "worktree", "add", "-q", str(home.resolve() / "worktree")], check=True)
    # Keyed by the main worktree, so a session in another worktree of the repo sees the same list.
    ideas_dir_of_session_in(home, home.resolve() / "worktree")
    write_ideas(home / ".local" / "state" / "pitwall" / "later" / str(repo).replace("/", "-"), "# First idea\n\nWith its details\n", "Second idea\n")
    pane = Pane(home)
    try:
        open_later_tab(pane)
        rows = [row.strip() for row in pane.wait_for(lambda text: "Second idea" in text).split("\n")]
        first = rows.index("• First idea")
        assert rows[first + 1 : first + 4] == ["", "With its details", "• Second idea"]
    finally:
        pane.close()


def test_typing_in_the_later_tab_adds_an_idea_and_an_edit_rewrites_only_its_own_file(home: Path) -> None:
    write_steps(home, 2)
    later = ideas_dir_of_session_in(home, home / "work")
    first, second = write_ideas(later, "# First idea\n\nWith its details\n", "Second idea\n")
    pane = Pane(home)
    try:
        open_later_tab(pane)
        pane.type("Third idea")
        pane.wait_for(lambda text: any(file.read_text() == "Third idea\n" for file in later.glob("*.md") if file not in (first, second)))
        pane.press("Up", "End")
        pane.type(" edited")
        pane.wait_for(lambda text: second.read_text() == "Second idea edited\n")
        assert first.read_text() == "# First idea\n\nWith its details\n" and len(list(later.glob("*.md"))) == 3
        assert not status_file(home).with_suffix(".inbox").exists()
    finally:
        pane.close()


def test_emptying_an_ideas_line_moves_it_to_dropped_and_one_an_agent_adds_shows_in_the_open_tab(home: Path) -> None:
    write_steps(home, 2)
    later = ideas_dir_of_session_in(home, home / "work")
    first, second = write_ideas(later, "First idea\n", "Second idea\n")
    pane = Pane(home)
    try:
        open_later_tab(pane)
        pane.wait_for(lambda text: "Second idea" in text)
        pane.press("Up", "Home", "C-k")
        pane.wait_for(lambda text: not second.exists())
        assert (later / "dropped" / second.name).read_text() == "Second idea\n" and first.read_text() == "First idea\n"
        (later / "2026-12-09-100000.md").write_text("From the agent\n")
        pane.wait_for(lambda text: "• From the agent" in text)
    finally:
        pane.close()


def test_the_wheel_scrolls_the_later_tab_until_the_caret_moves(home: Path) -> None:
    write_steps(home, 2)
    later = ideas_dir_of_session_in(home, home / "work")
    later.mkdir(parents=True)
    for n in range(1, 21):
        (later / f"2026-12-01-1000{n:02}.md").write_text(f"Idea {n:02}\n")
    pane = Pane(home)
    try:
        open_later_tab(pane)
        pane.wait_for(lambda text: "• Idea 20" in text and "Idea 01" not in text)
        for _ in range(8):
            pane.type(WHEEL_UP)
        pane.wait_for(lambda text: "• Idea 01" in text)
        pane.type("x")
        pane.wait_for(lambda text: "Idea 01" not in text and "• x" in text)
    finally:
        pane.close()


def test_an_idea_typed_and_erased_leaves_no_file(home: Path) -> None:
    write_steps(home, 2)
    later = ideas_dir_of_session_in(home, home / "work")
    [first] = write_ideas(later, "First idea\n")
    pane = Pane(home)
    try:
        open_later_tab(pane)
        pane.type("x")
        pane.wait_for(lambda text: len(list(later.glob("*.md"))) == 2)
        pane.press("BSpace")
        pane.wait_for(lambda text: len(list(later.glob("*.md"))) == 1)
        assert first.exists() and not (later / "dropped").exists()
    finally:
        pane.close()


def test_ctrl_a_moves_the_idea_at_the_caret_into_a_new_draft_and_discard_puts_it_back(home: Path) -> None:
    write_steps(home, 2)
    [idea] = write_ideas(ideas_dir_of_session_in(home, home / "work"), "# First idea\n\nWith its details\n")
    draft = status_file(home).with_suffix(".plan.draft.1")
    pane = Pane(home)
    try:
        open_later_tab(pane)
        pane.press("Up")
        pane.press("C-a")
        open_command_line_in_draft(pane)
        assert draft.read_text() == "# First idea\n\nWith its details\n" and not idea.exists()
        pane.type("/discard")
        pane.press("Enter")
        pane.wait_for(lambda text: idea.exists())
        assert idea.read_text() == "# First idea\n\nWith its details\n"
        assert not draft.exists() and not draft.with_name(draft.name + ".idea").exists()
    finally:
        pane.close()


def test_drop_moves_the_idea_at_the_caret_out_of_the_list(home: Path) -> None:
    write_steps(home, 2)
    later = ideas_dir_of_session_in(home, home / "work")
    first, second = write_ideas(later, "First idea\n", "Second idea\n")
    pane = Pane(home)
    try:
        open_later_tab(pane)
        pane.press("Up", "Escape")
        pane.type("/drop")
        pane.press("Enter")
        pane.wait_for(lambda text: "Second idea" not in text)
        assert (later / "dropped" / second.name).read_text() == "Second idea\n" and first.exists()
    finally:
        pane.close()


def test_drafts_in_the_old_plan_drafts_stash_move_into_the_later_list(home: Path) -> None:
    write_steps(home, 2)
    later = ideas_dir_of_session_in(home, home / "work")
    stash = home / ".claude" / "projects" / "p" / "plan-drafts"
    stash.mkdir()
    (stash / "1.md").write_text("# Old idea\n")
    (stash / ".last").write_text("1\n")
    pane = Pane(home)
    try:
        pane.wait_for(lambda text: not (stash / "1.md").exists())
        [moved] = later.glob("*.md")
        assert moved.read_text() == "# Old idea\n"
        open_later_tab(pane)
        pane.wait_for(lambda text: "• Old idea" in text)
    finally:
        pane.close()


def test_ctrl_r_in_the_later_tab_moves_to_the_input_line_where_a_line_is_a_request_and_back(home: Path) -> None:
    write_steps(home, 2)
    later = ideas_dir_of_session_in(home, home / "work")
    [idea] = write_ideas(later, "First idea\n")
    inbox = status_file(home).with_suffix(".inbox")
    pane = Pane(home)
    try:
        open_later_tab(pane)
        pane.press("C-r")
        pane.wait_for(lambda text: "typing sends a request" in text)
        assert pane.cursor_shown() and pane.cursor()[1] == pane.rows().index("❯")
        pane.type("look at the first idea")
        pane.press("Enter")
        pane.wait_for(lambda text: inbox.exists() and inbox.read_text() == "look at the first idea\n")
        pane.press("C-r")
        pane.wait_for(lambda text: "Ctrl+R requests and" in text)
        pane.type("Second idea")
        pane.wait_for(lambda text: len(list(later.glob("*.md"))) == 2)
        assert idea.read_text() == "First idea\n"
    finally:
        pane.close()


def test_the_later_tab_follows_the_directory_the_session_works_in_now(home: Path) -> None:
    write_steps(home, 2)
    first = ideas_dir_of_session_in(home, home / "first")
    write_ideas(first, "From the first directory\n")
    moved_to = home / "moved"
    moved_to.mkdir()
    transcript = home / ".claude" / "projects" / "p" / f"{SESSION}.jsonl"
    with transcript.open("a") as f:
        f.write(json.dumps({"cwd": str(moved_to), "timestamp": "2026-12-07T10:05:00Z"}) + "\n")
    write_ideas(home / ".local" / "state" / "pitwall" / "later" / str(moved_to).replace("/", "-"), "From where it works now\n")
    pane = Pane(home)
    try:
        open_later_tab(pane)
        text = pane.wait_for(lambda text: "From where it works now" in text)
        assert "From the first directory" not in text
    finally:
        pane.close()


def test_a_nothing_waits_item_is_hidden_and_not_counted_but_an_option_saying_none_is_kept(home: Path) -> None:
    status_file(home).write_text("# Goal\nG\n\n# Waiting on you\n- Nothing at the moment\n\n# Steps\n- [>] S\n")
    pane = Pane(home)
    try:
        text = pane.wait_for(lambda text: "S" in text and "Status" in text)
        assert "Nothing at the moment" not in text and "WAITING ON YOU" not in text and "Status ·" not in text
        status_file(home).write_text("# Goal\nG\n\n# Waiting on you\n- Nothing.\n- Which parser?\n  - Lark\n  - None\n\n# Steps\n- [>] S\n")
        text = pane.wait_for(lambda text: "Which parser?" in text)
        assert "Status ·1" in text and "None" in text and "Nothing." not in text
    finally:
        pane.close()


def test_help_prints_how_to_run_it_and_an_unknown_option_is_refused_rather_than_taken_for_a_session_id() -> None:
    shown = subprocess.run([pitwall_binary(), "--help"], capture_output=True, text=True)
    assert shown.returncode == 0 and shown.stdout.startswith("usage: pitwall [<session id>]")
    refused = subprocess.run([pitwall_binary(), "--kimi"], capture_output=True, text=True)
    assert refused.returncode == 2 and refused.stderr.startswith("pitwall: unknown option --kimi")


LONG_URL = "https://example.com/pulls/new/fix/a-branch-whose-name-is-far-too-long-for-one-row"
SHORT_URL = "https://example.org/x"


def write_status_with_urls(home: Path) -> None:
    status_file(home).write_text(f"# Goal\nTest\n\n# Waiting on you\n- Merge it: {LONG_URL}\n\n# Steps\n- [>] Step 0, see {SHORT_URL}.\n")


def fake_openers(home: Path) -> Path:
    """open and xdg-open, first on the pane's PATH, each writing the URL it was given to a file."""
    opened = home / "opened"
    (home / "bin").mkdir(exist_ok=True)
    for name in ("open", "xdg-open"):
        script = home / "bin" / name
        script.write_text(f"#!/bin/sh\nprintf '%s\\n' \"$1\" >> {shlex.quote(str(opened))}\n")
        script.chmod(0o755)
    return opened


def click_at(row: int, column: int) -> str:
    return f"\x1b[<0;{column + 1};{row + 1}M\x1b[<0;{column + 1};{row + 1}m"


def test_a_click_on_either_row_of_a_wrapped_url_opens_the_whole_url_and_a_click_beside_it_opens_nothing(home: Path) -> None:
    write_status_with_urls(home)
    opened = fake_openers(home)
    pane = Pane(home, extra_env="REX_BLOCK= SSH_CONNECTION= DISPLAY=:0")
    try:
        rows = pane.wait_for(lambda text: "https://" in text).splitlines()
        first = next(y for y, row in enumerate(rows) if LONG_URL[:20] in row)
        assert LONG_URL not in rows[first], "the URL should wrap"
        pane.type(click_at(first + 1, rows[first + 1].index(rows[first + 1].strip()[:4]) + 1))
        pane.wait_for(lambda text: opened.exists() and opened.read_text() == LONG_URL + "\n")
        pane.type(click_at(first, rows[first].index("https://") + 3))
        pane.wait_for(lambda text: opened.read_text() == (LONG_URL + "\n") * 2)
        merge = next(y for y, row in enumerate(rows) if "Merge it:" in row)
        pane.type(click_at(merge, rows[merge].index("Merge")))
        step = next(y for y, row in enumerate(rows) if SHORT_URL in row)
        pane.type(click_at(step, rows[step].index(SHORT_URL) + len(SHORT_URL) - 1))
        pane.wait_for(lambda text: opened.read_text().splitlines() == [LONG_URL, LONG_URL, SHORT_URL])
    finally:
        pane.close()


def test_over_ssh_or_in_the_later_tab_a_click_on_a_url_opens_nothing(home: Path) -> None:
    write_status_with_urls(home)
    opened = fake_openers(home)
    pane = Pane(home, extra_env="REX_BLOCK= SSH_CONNECTION=1 DISPLAY=:0")
    try:
        rows = pane.wait_for(lambda text: SHORT_URL in text).splitlines()
        step = next(y for y, row in enumerate(rows) if SHORT_URL in row)
        pane.type(click_at(step, rows[step].index(SHORT_URL) + 2))
        time.sleep(1)
    finally:
        pane.close()
    later = ideas_dir_of_session_in(home, home / "work")
    write_ideas(later, f"Read {SHORT_URL}\n")
    pane = Pane(home, extra_env="REX_BLOCK= SSH_CONNECTION= DISPLAY=:0")
    try:
        open_later_tab(pane)
        rows = pane.wait_for(lambda text: f"• Read {SHORT_URL}" in text).splitlines()
        idea = next(y for y, row in enumerate(rows) if SHORT_URL in row)
        pane.type(click_at(idea, rows[idea].index(SHORT_URL) + 2))
        pane.type("Z")
        pane.wait_for(lambda text: f"• Read htZ{SHORT_URL[2:]}" in text)
    finally:
        pane.close()
    assert not opened.exists()


def test_each_row_of_a_wrapped_url_is_written_as_a_hyperlink_to_the_whole_url(home: Path) -> None:
    write_status_with_urls(home)
    pid, terminal = pty.fork()
    if pid == 0:
        fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", 17, 60, 0, 0))
        os.environ.update(HOME=str(home), TERM="xterm-256color", REX_BLOCK="", PITWALL_NOTIFY="off")
        os.environ.pop("XDG_STATE_HOME", None)
        os.execv(pitwall_binary(), [str(pitwall_binary()), status_file(home).stem])
    output = b""
    deadline = time.time() + 3
    try:
        while time.time() < deadline:
            if select.select([terminal], [], [], 0.1)[0]:
                output += os.read(terminal, 65536)
    finally:
        os.kill(pid, signal.SIGKILL)
        os.close(terminal)
        os.waitpid(pid, 0)
    # An OSC ends with ST or BEL; terminals take either.
    pieces = re.findall(r"\x1b\]8;id=pitwall-\d+;([^\x1b\x07]+)(?:\x1b\\|\x07)(.*?)\x1b\]8;;(?:\x1b\\|\x07)", output.decode("utf-8", "replace"))
    texts = {re.sub(r"\x1b\[[0-9;]*m", "", text) for url, text in pieces if url == LONG_URL}
    assert len(texts) >= 2 and all(text in LONG_URL for text in texts)
    assert {re.sub(r"\x1b\[[0-9;]*m", "", text) for url, text in pieces if url == SHORT_URL} == {SHORT_URL}
