local STATUS_PROMPT = "The user watches this session's live status in a pitwall pane from its first turn. "
  .. "The pane is already open beside yours; do not open another. "
  .. "Keep the status file updated and pitwall inbox-wait running as the Live session status section of "
  .. "~/.claude/CLAUDE.md describes, starting with your first reply."

local STARTER_STATUS = "# Goal\n"
  .. "The pitwall pane is already open beside this session; do not open another. "
  .. "Replace this file with the session's status.\n"

local TERMINAL = "com.superlogical.terminal"
local HOME = os.getenv("HOME")
local PITWALL = HOME .. "/.claude/bin/pitwall"

local function open_pitwall_pane(block_id, session_id)
  local _, err = rex.session.new_split{
    anchor_id = block_id,
    direction = "horizontal",
    side      = "after",
    ratio     = 0.65,
    layout    = rex.layout.block{
      flavor  = TERMINAL .. ".shell",
      options = { command = { PITWALL, session_id } },
    },
  }
  if err ~= nil then error(err, 0) end
end

-- Claude Code records each running process's session in ~/.claude/sessions/<pid>.json.
-- The file is undocumented, so a missing or changed one fails the action instead of guessing.
local function running_claude_session_id(block_id)
  local process = rex.block.call(TERMINAL, "process", { block_id = block_id })
  local foreground = process and process.foreground
  if not foreground or foreground.argv0 ~= "claude" then return nil end
  local file = io.open(HOME .. "/.claude/sessions/" .. foreground.pid .. ".json")
  if not file then error("no session record for Claude process " .. foreground.pid, 0) end
  local record = rex.json.decode(file:read("*a"))
  file:close()
  if not record or not record.sessionId then error("Claude's session record has no sessionId", 0) end
  return record.sessionId
end

-- The session's status file, as `pitwall paths` names it: in the session's folder, which the
-- SessionStart hook made, or where a session with no folder yet gets one.
local function status_file_of(session_id)
  local ran, err = rex.exec({ PITWALL, "paths", session_id })
  if ran == nil then error(err, 0) end
  local path = ran.stdout:match("status file%s+([^\n]+)")
  if not path then error("pitwall paths named no status file for " .. session_id, 0) end
  return path
end

rex.action{
  name  = "claude_with_pitwall",
  title = "Start Claude with a Pitwall Pane",
  run   = function(ctx, args)
    local running_session_id = running_claude_session_id(ctx.block_id)
    if running_session_id then
      local path = status_file_of(running_session_id)
      local existing = io.open(path)
      if existing then
        existing:close()
      else
        local _, err = rex.exec({ "mkdir", "-p", path:match("(.*)/") })
        if err ~= nil then error(err, 0) end
        local file = assert(io.open(path, "w"))
        file:write(STARTER_STATUS)
        file:close()
      end
      open_pitwall_pane(ctx.block_id, running_session_id)
      return
    end

    local uuid, err = rex.exec({ "uuidgen" })
    if uuid == nil then error(err, 0) end
    local session_id = uuid.stdout:gsub("%s", ""):lower()

    local _, err = rex.block.call(TERMINAL, "write", {
      block_id = ctx.block_id,
      data = "claude --session-id " .. session_id
        .. " --append-system-prompt '" .. STATUS_PROMPT:gsub("'", [['\'']]) .. "'\r",
    })
    if err ~= nil then error(err, 0) end
    open_pitwall_pane(ctx.block_id, session_id)
  end,
}
