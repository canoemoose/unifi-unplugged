# M7: firmware upgrades

30 Dec 2026. Mango 2, GL firmware 4.11.2, package 0.5.0-40, WAN unplugged. Simulated switches first, then the real Flex Mini.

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

## The real Flex Mini, same version

30 Dec 2026, 23:02, with Matt's go-ahead. 2.1.6.762 installed over 2.1.6.762, from the copy on the router.

| Time | Event |
|---|---|
| 0 s | Command sent, at a check-in |
| 1 to 3 s | File fetched over plain HTTP. Client: `AirControl Agent v1.0` |
| 8 s | **File requested again.** Client: `uIP/1.0` |
| 24 to 30 s | The router's link to the switch drops twice, for 3 s and 2 s |
| 38 s | Checks in again, restarted, on 2.1.6.762 |

- It accepts the command in the form we send, and finds the router by the name in the URL.
- Key, adoption and config were kept. No config was sent again.
- The second request is from a different, very small network program. It is probably the switch's loader, which would mean that the running firmware checks the file and the loader then fetches and writes it. **So the file must still be there after the first fetch.** From 0.5.0-41 the daemon offers it until the switch checks in again, also after a restart of the daemon or router.

## The real Flex Mini, to 2.1.3 and back

30 Dec 2026, 23:14 to 23:17, package 0.5.0-41, with Matt's go-ahead. One run each way. Times are from when the command was sent.

| Event | 2.1.6.762 to 2.1.3.755 | 2.1.3.755 to 2.1.6.762 |
|---|---|---|
| File fetched by `AirControl Agent` (now twice in a row) | 1 to 3 s | 1 to 3 s |
| File requested by `uIP` | 11 s | 11 s |
| Router's link to the switch first drops | 63 s | 28 s |
| Link up for good | 72 s | 34 s |
| Checks in on the new version | **78 s** | **42 s** |

- Adoption and config version were kept both ways. The exported config was identical before, on 2.1.3 and after.
- Only the link of port 1 was watched. How long traffic through the switch stops was not measured.
- Why the way down took longer is not known.
- The test files were removed from the Mango 2. The switch is on 2.1.6.762 again.

## Not known

- What the switch does if the second fetch fails.

## Controller stopped in the middle

30 Dec 2026, package 0.5.0-41, one simulated switch that fetches the file twice, as the real one does. The daemon was stopped after the first fetch and started 21 s later.

- It carried on, offered the file again, and noticed the new version.
- While the daemon is stopped on GL firmware, the switch gets a 404 from LuCI, not silence. What the real loader makes of that is not known. The simulated one tries again every 7 seconds, which is a guess.
- The simulated switch was forgotten afterwards.

## Update all

30 Dec 2026, package 0.5.0-44, from the command line. Three simulated switches in a chain on 2.1.3.755, and the real Flex Mini on 2.1.6.762.

- They were updated one at a time, the furthest from the router first, in 2 min 21 s.
- The real switch had no update and was left alone.
- Memory of the daemon: peak 14.3 MB.
- Not tried with more than one real switch.

Packages 0.5.0-42 to 0.5.0-52 were installed on the Mango 2 while the pages were worked on. The simulated switches were forgotten on 31 Dec 2026.

Package 0.5.0-55 was installed on 31 Dec 2026 over 0.5.0-52, after a backup. The daemon was stopped for 11 s, and the real switch was back in sync 1 s after it started. Its exported config was the same before and after. Peak memory in the first half minute: 8.3 MB. opkg left its copy of the default settings in `/etc/config/unplugged-opkg`, which nothing reads.
