# M7: firmware upgrades

30 Dec 2026. Mango 2, GL firmware 4.11.2, package 0.5.0-40, WAN unplugged. **Simulated switches only: nothing was sent to the real Flex Mini.**

## Ubiquiti's files

| Item | Result |
|---|---|
| Public list, `https://fw-update.ui.com/api/firmware` | 10 releases for platform `USMINI`, from 1.6.3 to 2.1.6. Needs no login, and gives size, MD5, SHA-256 and link |
| Newest | 2.1.6.762, 25 Aug 2025, 512,084 bytes. The real Flex Mini already has it |
| File on the download page | `USMINI.multi_2.1.6+1012`, 2,781,680 bytes. **Its first 512,084 bytes are the image from the list**, by SHA-256 |
| Check and download by the daemon, run on a PC | Work against the real server |

This confirms Flex Direct's analysis of the big file.

## On the Mango 2

| Test | Result |
|---|---|
| Upload of the big file from the command line | 1 s. Only the image was kept |
| Upload in 21 parts through GL's web server, as the page does it | 6 s |
| Upload of another file | Refused |
| Download with no internet | "no answer from Ubiquiti server", in 0.3 s |
| Simulated switch from 2.1.6 to 2.1.3 and back, with the real images | Worked both ways, about 35 s each |
| A second simulated switch behind it | Offline meanwhile, back by itself |
| A second upgrade within 1 minute of the first | Refused |
| Asking for the file when no upgrade is under way | 404 |
| Memory of the daemon | Peak 14.5 MB. The limit is 15 MB |

The 35 seconds come from the simulator, not from a real switch.

## Changes on the Mango 2

- Package 0.5.0-40 installed.
- Images 2.1.6.762 and 2.1.3.755 kept in `/etc/unifi-unplugged/firmware/`, ready for the test on the real switch.
- Two simulated switches adopted, upgraded and forgotten.

## Not known

Everything about the real switch: whether it accepts the command, downloads over plain HTTP, how long its ports are down, and whether it keeps its config. The steps are in `docs/m7-scope.md`.
