// Package app holds the project's name and everything derived from it, so a
// rename is one edit (spec 9.1). It can also be set at build time with
// -ldflags "-X unifi-unplugged/daemon/internal/app.Name=...".
package app

// Name is the working title used for the binary, state folder and socket.
var Name = "unifi-unplugged"

// StateDir is where keys and state live (spec 5.6).
func StateDir() string { return "/etc/" + Name }

// Socket is where the running daemon answers the CLI.
func Socket() string { return "/var/run/" + Name + ".sock" }
