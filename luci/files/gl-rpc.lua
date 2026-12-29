-- Passes the page's calls on to the switch controller, and does nothing else.
-- GL checks the login before it runs this.
local ubus = require "oui.ubus"

local methods = {
	"status", "switch", "vlans", "settings", "snapshots",
	"stage", "discard", "apply", "restore", "adopt", "forget", "rename", "led", "locate",
	"reboot", "snapshot_save", "snapshot_delete", "set_clock", "set_log_level"
}

local M = {}
for _, method in ipairs(methods) do
	M[method] = function(args)
		return ubus.call("@ID@", method, args) or { error = "the switch controller is not answering", down = true }
	end
end
return M
