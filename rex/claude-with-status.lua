local STATUS_PROMPT = "The user watches this session in a live status pane from its first turn. "
  .. "The pane is already open beside yours; do not open another. "
  .. "Keep the status file updated and claude-inbox-wait running as the Live session status section of "
  .. "~/.claude/CLAUDE.md describes, starting with your first reply."

rex.action{
  name  = "claude_with_status",
  title = "Start Claude with a Status Pane",
  run   = function(ctx, args)
    local terminal = "com.superlogical.terminal"
    local uuid, err = rex.exec({ "uuidgen" })
    if uuid == nil then error(err, 0) end
    local session_id = uuid.stdout:gsub("%s", ""):lower()

    local _, err = rex.block.call(terminal, "write", {
      block_id = ctx.block_id,
      data = "claude --session-id " .. session_id
        .. " --append-system-prompt '" .. STATUS_PROMPT .. "'\r",
    })
    if err ~= nil then error(err, 0) end

    local _, err = rex.session.new_split{
      anchor_id = ctx.block_id,
      direction = "horizontal",
      side      = "after",
      ratio     = 0.65,
      layout    = rex.layout.block{
        flavor  = terminal .. ".shell",
        options = { command = { os.getenv("HOME") .. "/.claude/bin/claude-status", session_id } },
      },
    }
    if err ~= nil then error(err, 0) end
  end,
}
