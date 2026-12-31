# Security

UniFi Unplugged holds the keys that manage your switches, so please report vulnerabilities privately.

On GitHub, open the repository's **Security** tab and choose **Report a vulnerability**. Do not open a public issue.

Include the version (Settings page, or `unifi-unplugged version` over SSH), the router's firmware, and the steps to reproduce. **Do not include keys, router backups or unedited packet captures.**

Only the latest release gets fixes.

## Known limits of the protocol

- A factory-default switch accepts a public default key, so any controller on the same network can adopt it first.
- During adoption, the new key goes to the switch encrypted with that public key. Whoever can record traffic on the network at that moment can read it.
- Switches check in over HTTP, not HTTPS. The content is encrypted with the key of the switch.
