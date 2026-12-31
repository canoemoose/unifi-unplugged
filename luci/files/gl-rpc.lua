-- Passes the page's calls on to the switch controller, and does nothing else.
-- GL checks the login before it runs this.
local ubus = require "oui.ubus"

local methods = {
	"status", "switch", "vlans", "settings", "snapshots", "firmware",
	"stage", "discard", "apply", "revert", "restore", "adopt", "forget", "rename", "led", "locate",
	"reboot", "factory_reset", "reset_all", "forget_all", "snapshot_save", "snapshot_delete", "set_clock", "set_log_level",
	"upgrade", "upgrade_all", "firmware_check", "firmware_get", "firmware_delete", "firmware_upload"
}

local M = {}
for _, method in ipairs(methods) do
	M[method] = function(args)
		return ubus.call("@ID@", method, args) or { error = "controller not responding", down = true }
	end
end
return M
