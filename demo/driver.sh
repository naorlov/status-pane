#!/bin/sh
# Plays Claude's side of demo.tape: rewrites a status file step by step and takes the
# request typed into the pane, as the status-pane-inbox plugin would.
f=~/.claude/status/demo.md
status() { cat > "$f"; }
status <<'S'
# Goal
Fix the login redirect

# Steps
- [>] Reproduce the bug
- [ ] Write a failing test
- [ ] Patch the redirect
- [ ] Run the full test suite
S
sleep 3
status <<'S'
# Goal
Fix the login redirect

# Steps
- [x] Reproduce the bug
- [>] Write a failing test
- [ ] Patch the redirect
- [ ] Run the full test suite
S
sleep 3
status <<'S'
# Goal
Fix the login redirect

# Waiting on you
- After login, go to:
  - the home page
  - the last visited page

# Steps
- [x] Reproduce the bug
- [x] Write a failing test
- [>] Patch the redirect
  - [>] Keep the query string
  - [ ] Cover the expired-session case
- [ ] Run the full test suite
S
until [ -s ~/.claude/status/demo.inbox ]; do sleep 0.2; done
sleep 1.5
mv ~/.claude/status/demo.inbox ~/.claude/status/demo.delivered
sleep 3
status <<'S'
# Goal
Fix the login redirect

# Waiting on you
- After login, go to:
  - the home page
  - the last visited page

# Steps
- [x] Reproduce the bug
- [x] Write a failing test
- [>] Patch the redirect
  - [x] Keep the query string
  - [>] Cover the expired-session case
- [ ] Check the logout redirect too
- [ ] Run the full test suite
S
sleep 3
status <<'S'
# Goal
Fix the login redirect

# Steps
- [x] Reproduce the bug
- [x] Write a failing test
- [x] Patch the redirect
  - [x] Keep the query string
  - [x] Cover the expired-session case
- [>] Check the logout redirect too
- [ ] Run the full test suite
S
