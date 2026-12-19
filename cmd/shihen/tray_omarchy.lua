local opening, pid, width = %t, %d, %d
local function is_panel(w)
    return w and w.pid == pid and w.floating and w.size.x == width
end
local point, monitor, panel
if opening then
    point, monitor = hl.get_cursor_pos(), hl.get_monitor_at_cursor()
else
    panel = hl.get_active_window()
    if not is_panel(panel) then return end
    -- The cursor may already have moved onto another screen.
    monitor = panel.monitor
    point = {x = panel.at.x + panel.size.x / 2, y = panel.at.y + panel.size.y / 2}
end
if not point or not monitor then return end
-- Capture the bar on the clicked output before the tray drawer collapses.
local bar
for _, layer in ipairs(hl.get_layers()) do
    if layer.namespace == "omarchy-bar" and layer.mapped and layer.monitor and layer.monitor.id == monitor.id then
        bar = layer
        break
    end
end
if not bar then return end

local function clamp(v, start, span, size)
    return math.floor(math.max(start + 4, math.min(v - size / 2, start + span - size - 4)))
end
local function place(w)
    -- Layer bounds and pointer coordinates are already in logical pixels.
    local x, y
    if bar.w >= bar.h then
        x = clamp(point.x, bar.x, bar.w, w.size.x)
        y = bar.y == monitor.y and bar.y + bar.h + 4 or bar.y - w.size.y - 4
    else
        x = bar.x == monitor.x and bar.x + bar.w + 4 or bar.x - w.size.x - 4
        y = clamp(point.y, bar.y, bar.h, w.size.y)
    end
    if w.at.x ~= x or w.at.y ~= y then
        hl.dispatch(hl.dsp.window.move({window = w, x = x, y = y, relative = false}))
    end
end
if panel then return place(panel) end

local sub, timer
local function clear()
    sub:remove()
    timer:set_enabled(false)
end
sub = hl.on("window.open", function(w)
    if not is_panel(w) then return end
    clear()
    -- Disable interpolation before moving: the first frame would otherwise
    -- travel from Hyprland's default centered position to the tray.
    hl.dispatch(hl.dsp.window.set_prop({window = w, prop = "no_anim", value = "1"}))
    place(w)
end)
timer = hl.timer(clear, {timeout = 1500, type = "oneshot"})
