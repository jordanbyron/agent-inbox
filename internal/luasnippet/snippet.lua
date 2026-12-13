-- A full path, because init.lua runs with the Rex server's PATH.
local agent_inbox = AGENT_INBOX
local terminal = "com.superlogical.terminal"
local shell = terminal .. ".shell"
local beside_label = "agent-inbox-beside"
-- The parked inbox takes parked_width of a tab, widened to
-- parked_min_columns, as ParkedFraction does in Go. A tab measured
-- narrower than parked_min_tab_columns is a phone's view of it.
local parked_width = 0.2
local parked_min_columns = 40
local parked_min_tab_columns = 100
local modal_label = "agent-inbox-modal"

local function running(command, label)
  return rex.layout.block{ flavor = shell, label = label, options = { command = command, shell = "none", login = false } }
end

local function check(result, err)
  if err ~= nil then error(err, 0) end
  return result
end

-- The server's active window can differ from the tab the app shows, so the
-- window is the one holding the block the key was pressed in.
local function window_holding(view, block_id)
  for _, window in ipairs(view.windows) do
    for _, layer in ipairs(window.layers) do
      for _, block in ipairs(layer.blocks) do
        if block.block_id == block_id then return window end
      end
    end
  end
  for _, window in ipairs(view.windows) do
    if window.window_id == view.active_window_id then return window end
  end
end

local function this_window(ctx)
  local window = window_holding(check(rex.session.view{}), ctx.block_id)
  if window == nil then error("no tab to open the inbox in", 0) end
  return window
end

local function close_if_open(ctx, window, label)
  for _, layer in ipairs(window.layers) do
    for _, block in ipairs(layer.blocks) do
      if block.label == label then
        check(rex.call("block.close", { session_id = ctx.session_id, block_id = block.block_id }))
        return true
      end
    end
  end
  return false
end

-- Rex.app returns focus to the block behind a palette once the palette closes,
-- after this action has already focused the new block; init.lua has no timer.
local function hold_focus(ctx, block_id)
  if ctx.session_id == nil or ctx.block_id == nil or block_id == nil or block_id == ctx.block_id then return end
  rex.exec.start({ agent_inbox, "hold-focus", ctx.session_id, ctx.block_id, block_id }, { detach = true })
end

local function new_agent(ctx)
  local created = check(rex.session.new_layer{
    window_id = this_window(ctx).window_id,
    bounds = { 0.1, 0.1, 0.8, 0.8 },
    layout = running({ agent_inbox, "new" }),
    focus = true,
  })
  hold_focus(ctx, created.block_ids and created.block_ids[1])
end

local function layer_holding(window, label)
  for _, layer in ipairs(window.layers) do
    for _, block in ipairs(layer.blocks or {}) do
      if block.label == label then return layer, block end
    end
  end
end

local function bring_forward(ctx, layer)
  check(rex.call("session.set_layer_state", {
    session_id = ctx.session_id,
    layer_id = layer.layer_id,
    state = "normal",
    focus = true,
  }))
end

local function toggle_modal(ctx)
  local window = this_window(ctx)
  local layer, block = layer_holding(window, modal_label)
  local pressed_in_modal = block ~= nil and block.block_id == ctx.block_id and layer.state ~= "minimized"
  if pressed_in_modal then
    check(rex.call("block.close", { session_id = ctx.session_id, block_id = block.block_id }))
    return
  end
  local target
  if layer ~= nil then
    bring_forward(ctx, layer)
    target = block.block_id
  else
    local created = check(rex.session.new_layer{
      window_id = window.window_id,
      bounds = { 0.1, 0.1, 0.8, 0.8 },
      layout = running({ agent_inbox, "list", "--modal" }, modal_label),
      focus = true,
    })
    target = created.block_ids and created.block_ids[1]
  end
  hold_focus(ctx, target)
end

-- width_of returns the share of the tab's width that block_id takes in a
-- layout, whose rects are fractions of the whole tab.
local function width_of(node, block_id)
  if node == nil or block_id == nil then return nil end
  if node.block_id == block_id then return node.rect and node.rect[3] end
  if node.split == nil then return nil end
  return width_of(node.split.before, block_id) or width_of(node.split.after, block_id)
end

-- The pressed-in block is on screen, so its size is real; the tab's width
-- is that over its share of the tab.
local function parked_fraction(ctx, window)
  if ctx.session_id == nil or ctx.block_id == nil then return parked_width end
  local size = rex.call("block.method", { session_id = ctx.session_id, block_id = ctx.block_id, method = "size" })
  local share
  for _, layer in ipairs(window.layers) do
    share = share or width_of(layer.layout, ctx.block_id)
  end
  if size == nil or size.columns == nil or size.columns <= 0 or share == nil or share <= 0 then return parked_width end
  local columns = size.columns / share
  if columns < parked_min_tab_columns then return parked_width end
  return math.max(parked_width, parked_min_columns / columns)
end

local function toggle_beside(ctx)
  local window = this_window(ctx)
  if close_if_open(ctx, window, beside_label) then return end
  local tiled
  for _, layer in ipairs(window.layers) do
    if layer.kind == "tiled" then tiled = layer end
  end
  local whole = tiled.layout.split and tiled.layout.split.split_id or tiled.layout.block_id
  local created = check(rex.session.new_split{
    anchor_id = whole,
    direction = "horizontal",
    side = "before",
    ratio = parked_fraction(ctx, window),
    layout = running({ agent_inbox }, beside_label),
    focus = true,
  })
  hold_focus(ctx, created.block_ids and created.block_ids[1])
end

local function said(output)
  return (output:gsub("^Error: ", ""):gsub("%s+$", ""))
end

local function on_focused_agent(ctx, verb, ...)
  if ctx.block_id == nil then error("no focused block", 0) end
  local r = check(rex.exec({ agent_inbox, verb, "--block", ctx.block_id, ... }, { timeout = 20 }))
  if not r.ok then error(said(r.stderr), 0) end
  return said(r.stdout)
end

-- rex.ui only answers inside the action that was run, not one it invokes,
-- so the menu and the snooze action both call this directly.
local function snooze(ctx, duration)
  duration = duration or rex.ui.pick{
    title = "Snooze for",
    items = {
      { id = "15m", title = "15 minutes" },
      { id = "1h", title = "1 hour" },
      { id = "tomorrow", title = "Until tomorrow at 9am" },
      { id = "until-pr", title = "Until PR changes" },
      { id = "until-woken", title = "Until I wake it" },
    },
  }
  if duration == nil then return end
  return on_focused_agent(ctx, "snooze", duration)
end

-- The choice goes back as a link, so a list gone stale fails rather than
-- opening the wrong pull request.
local function open_pull_request(ctx)
  local items = {}
  for line in on_focused_agent(ctx, "pr", "--list"):gmatch("[^\n]+") do
    local url, title = line:match("^([^\t]+)\t?(.*)$")
    items[#items + 1] = { id = url, title = title ~= "" and title or url, subtitle = url, icon = "branch" }
  end
  local url = items[1].id
  if #items > 1 then
    url = rex.ui.pick{ title = "Open pull request", placeholder = "Filter", items = items }
    if url == nil then return end
  end
  return on_focused_agent(ctx, "pr", "--url", url)
end

local function reports_status(block_id)
  if block_id == nil then return false end
  local status = rex.block.call(terminal, "program_status", { block_id = block_id })
  return status ~= nil and status.records ~= nil and #status.records > 0
end

local function block_in(window, block_id)
  if window == nil or block_id == nil then return nil end
  for _, layer in ipairs(window.layers) do
    for _, block in ipairs(layer.blocks or {}) do
      if block.block_id == block_id then return block end
    end
  end
end

local function is_agent_block(window, block_id)
  local block = block_in(window, block_id)
  if block == nil or block.label == beside_label or block.label == modal_label then return false end
  if block.label ~= nil and block.label:sub(1, 12) == "agent-inbox:" then return true end
  return reports_status(block_id)
end

local function detach_agent(ctx, window, block_id)
  check(rex.call("session.detach_block", { session_id = ctx.session_id, block_id = block_id }))
  local stays, has_beside = false, false
  for _, layer in ipairs(window.layers) do
    for _, block in ipairs(layer.blocks or {}) do
      if block.block_id ~= block_id then
        if block.label == beside_label then
          has_beside = true
        else
          stays = true
        end
      end
    end
  end
  if not stays and has_beside then
    rex.call("session.close_window", { session_id = ctx.session_id, window_id = window.window_id })
  end
end

rex.action{
  name = "agent_inbox_modal",
  title = "Agent Inbox: Toggle Over This Tab",
  run = function(ctx, args) toggle_modal(ctx) end,
}

rex.action{
  name = "agent_inbox_beside",
  title = "Agent Inbox: Toggle on the Left of This Tab",
  run = function(ctx, args) toggle_beside(ctx) end,
}

rex.action{
  name = "agent_inbox_new",
  title = "Agent Inbox: New Agent",
  run = function(ctx, args) new_agent(ctx) end,
}

rex.action{
  name = "agent_inbox_snooze",
  title = "Agent Inbox: Snooze This Agent",
  args = { duration = "string?" },
  run = function(ctx, args) return snooze(ctx, args.duration) end,
}

rex.action{
  name = "agent_inbox_pin",
  title = "Agent Inbox: Pin or Unpin This Agent",
  run = function(ctx, args) return on_focused_agent(ctx, "pin") end,
}

rex.action{
  name = "agent_inbox_pr",
  title = "Agent Inbox: Open This Agent's Pull Request",
  run = function(ctx, args) return open_pull_request(ctx) end,
}

rex.action{
  name = "agent_inbox_settle",
  title = "Agent Inbox: Settle This Agent",
  run = function(ctx, args) return on_focused_agent(ctx, "settle") end,
}

rex.action{
  name = "agent_inbox_detach",
  title = "Agent Inbox: Hide This Agent in the Background",
  run = function(ctx, args)
    local window = this_window(ctx)
    if not is_agent_block(window, ctx.block_id) then error("no focused agent", 0) end
    detach_agent(ctx, window, ctx.block_id)
  end,
}

-- For rex.bind("cmd+w", "agent_inbox_close"): detaches a focused agent pane
-- so its program keeps running in the background (closing its tab if only
-- the parked inbox remains), and closes normally everywhere else.
rex.action{
  name = "agent_inbox_close",
  title = "Agent Inbox: Hide Agent or Close Pane",
  run = function(ctx, args)
    if ctx.session_id ~= nil and ctx.block_id ~= nil then
      local view = rex.session.view{}
      local window = view and window_holding(view, ctx.block_id)
      if window ~= nil and is_agent_block(window, ctx.block_id) then
        detach_agent(ctx, window, ctx.block_id)
        return
      end
    end
    rex.client.queue("client.close")
  end,
}

-- The inbox comes first, so the key and then Enter summons it.
rex.action{
  name = "agent_inbox_menu",
  title = "Agent Inbox",
  run = function(ctx, args)
    local items = {
      { id = "modal", title = "Inbox", subtitle = "Over this tab; again from inside it to dismiss", icon = "star" },
      { id = "new", title = "New agent", icon = "plus" },
      { id = "beside", title = "Park the inbox on the left of this tab", subtitle = "Again to remove it", icon = "terminal" },
    }
    local view = rex.session.view{}
    local window = view and window_holding(view, ctx.block_id)
    local on_agent = is_agent_block(window, ctx.block_id)
    if on_agent then
      items[#items + 1] = { id = "detach", title = "Hide this agent in the background", subtitle = "Keeps running", icon = "terminal" }
      items[#items + 1] = { id = "pr", title = "Open this agent's pull request", icon = "branch" }
      items[#items + 1] = { id = "snooze", title = "Snooze this agent", icon = "clock" }
      items[#items + 1] = { id = "pin", title = "Pin or unpin this agent", icon = "tag" }
      items[#items + 1] = { id = "settle", title = "Settle this agent", subtitle = "Closes its tab", icon = "document" }
    end
    local choice = rex.ui.pick{ title = "Agent Inbox", placeholder = "Filter", items = items }
    if choice == "modal" then return toggle_modal(ctx) end
    if choice == "new" then return new_agent(ctx) end
    if choice == "beside" then return toggle_beside(ctx) end
    if choice == "detach" then return detach_agent(ctx, window, ctx.block_id) end
    if choice == "pr" then return open_pull_request(ctx) end
    if choice == "snooze" then return snooze(ctx) end
    if choice == "pin" then return on_focused_agent(ctx, "pin") end
    if choice == "settle" then return on_focused_agent(ctx, "settle") end
  end,
}

-- What each harness shows at the end of its screen while the left arrow
-- would open its agents view. The hint goes once the composer has text, and
-- while a permission prompt, menu or dialog is up.
local agents_view_hints = {
  ["claude-code"] = "← %d+ agents?$",
  codex = "← for agents",
}

local function left_opens_agents_view(block_id)
  local status = rex.block.call(terminal, "program_status", { block_id = block_id })
  local hint
  for _, record in ipairs(status and status.records or {}) do
    hint = hint or agents_view_hints[record.app]
  end
  if hint == nil then return false end
  local screen = rex.block.call(terminal, "format", { block_id = block_id, trim = true })
  local last = ""
  for line in (screen and screen.content or ""):gmatch("[^\n]+") do last = line end
  return last:find(hint) ~= nil
end

return {
  -- For rex.bind("left", ...): opens the inbox as a modal where Claude Code or
  -- Codex would take the left arrow to their own agents view, and passes it
  -- on as a cursor key everywhere else. A key function that raises swallows
  -- the key, so a failed call above reads as "not an agent".
  left_arrow = function(ctx, ev)
    if ctx.block_id == nil or not left_opens_agents_view(ctx.block_id) then return false end
    toggle_modal(ctx)
    return true
  end,
}
