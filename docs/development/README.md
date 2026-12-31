# How it fits together

A short tour for anyone changing the code. The full design is in [SPEC.md](SPEC.md).

```mermaid
flowchart LR
    subgraph router[Router]
        gl[Page in GL.iNet interface] --> rpcd
        luci[Page in LuCI] --> rpcd
        rpcd -->|runs unifi-unplugged rpc| socket([Unix socket])
        cli[unplugged command] --> socket
        socket --> daemon[Daemon]
        network[OpenWrt network config] -->|VLANs, read only| daemon
        daemon <--> settings["/etc/config/unplugged<br>wanted config of each switch"]
        daemon <--> state["/etc/unifi-unplugged<br>keys, snapshots, firmware"]
    end
    daemon <-->|inform, port 8080| switches[Switches]
```

## Main ideas

- **One program.** The daemon, the command line and the part that `rpcd` runs are the same Go binary. Only the daemon talks to switches or changes files. The rest ask it over a socket that only root can open.
- **Switches ask, the daemon answers.** An adopted switch checks in about every 10 seconds. The daemon does not start a conversation, so each change waits for the next check-in. The one exception is a new Flex Mini that has not found the router: it is told where to go over its port 22.
- **Wanted config against reported version.** The daemon builds the whole config of a switch from what is wanted, and gives it a version. It sends the config until the switch reports that version. The switch then counts as in sync.
- **Edits are staged.** Port changes wait until someone applies them. A snapshot is saved first. Nothing is ever put back automatically.
- **VLANs belong to OpenWrt.** They are read from the router's network config and never written.
- **No page framework.** The pages are plain JavaScript. The same source is joined to a thin wrapper for each interface.

## Where to look

| To change | Look in |
|---|---|
| Answers to a check-in, adoption, applying changes | `daemon/internal/controller/` |
| Packet format and encryption | `daemon/internal/wire/` |
| What is written to a Flex Mini | `daemon/internal/flexmini/` |
| Reading VLANs from OpenWrt | `daemon/internal/vlans/` |
| Switch firmware: download, checks, files | `daemon/internal/firmware/` |
| Calls that the pages and command line can make | `daemon/internal/control/` |
| Command line | `daemon/cmd/unifi-unplugged/` |
| Pages | `luci/src/`, and `luci/wrappers/` for what differs between GL.iNet and LuCI |
| Service, port 8080 redirect, install scripts | `openwrt/daemon/` |
| Architectures and OpenWrt versions | `openwrt/build.sh` |

A new switch type needs a driver: see `daemon/internal/controller/driver.go`, and the [plan for the US-8](usw-scope.md).

The commands for tests, simulated switches and packages are in the [main README](../../README.md#development).

## Documents here

| Document | Contents |
|---|---|
| [SPEC.md](SPEC.md) | Design, with the reasons for it. Kept up to date |
| [releasing.md](releasing.md) | Steps for a release, and what to do when Ubiquiti, OpenWrt or GL.iNet has one |
| [wording-review.md](wording-review.md) | Rules for text in the pages |
| [findings/](findings/README.md) | Results of tests on hardware and in virtual machines |
| [mockups/](mockups/README.md) | First drawings of the pages |
| `*-scope.md` | Work notes, one for each stage. A record of the time, not kept up to date |
