// Package app holds the project's names and everything derived from them. The
// build script sets them from openwrt/name, so a rename is one edit there
// (spec 9.1). A test checks that the defaults here match that file.
package app

var (
	// Name is the working title used for the binary, service, state folder
	// and socket.
	Name = "unifi-unplugged"
	// ID is the name where a hyphen is not allowed or not safe: the settings
	// file /etc/config/<ID> and the rpcd object.
	ID = "unplugged"
	// Version is set by the build script.
	Version = "dev"
)

// StateDir is where keys and state live (spec 5.6).
func StateDir() string { return "/etc/" + Name }

// Socket is where the running daemon answers the CLI.
func Socket() string { return "/var/run/" + Name + ".sock" }

// HealthPath is what the watchdog asks for on the inform port. It must not be
// a path LuCI uses.
func HealthPath() string { return "/" + Name + "/health" }
