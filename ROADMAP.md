# shard: roadmap

A personal Windows BitTorrent client: an engine written from scratch in Go, and a minimal Wails GUI.
It is local-only: no web UI and no remote API.

## Stack

- Engine: Go (`engine/...`), standard library only, wherever that's practical.
- GUI: Wails v2 (WebView2) + Svelte 5 + Vite, in `cmd/shard`. Design tokens are in `.tastemaker/style-lock.md`.
  Settings, state and log live in `%APPDATA%\shard`. `SHARD_HOME` overrides that for development runs.
- Persistence: one JSON file per torrent in `<StateDir>/torrents/<infohash>.json`. It holds the info dict, trackers,
  pieces present, and a size and modified time for each file. A restart skips the recheck only if every file still matches.
  Writes are atomic: temp file, then rename.

## Milestones

1. **Engine core + CLI**: bencode, metainfo, magnet parsing, HTTP/UDP trackers, peer wire protocol,
   rarest-first picker with endgame, multi-file storage, hash verification, basic choking, and a CLI harness.
   Done when a Debian ISO downloads from its `.torrent` file and verifies.
   ✅ 2026-12-08: Debian 13.8.0 netinst (758 MiB) downloaded in 40 s at about 21 MiB/s and matches Debian's SHA256.
   This used extra trackers passed with `-tracker`, because bttracker.debian.org was unreachable from this network.
2. **Seeding & session**: tit-for-tat and optimistic-unchoke choker, resume data (no recheck on restart),
   multiple torrents, persistence, and seed ratio and time limits.
   ✅ 2026-12-08: pause, start, recheck and remove (optionally deleting data), add trackers to a running torrent.
   Restarting with the 758 MiB Debian ISO takes 0.02 s with no recheck, and it seeded 28 MiB to real peers.
3. **Magnets & peer discovery**: extension protocol (BEP 10), ut_metadata (BEP 9), DHT (BEP 5), PEX (BEP 11).
   ✅ 2026-12-08: a trackerless Debian magnet found 190 peers through the DHT alone. It fetched and verified the
   60 KB metadata, then confirmed the existing ISO, all within 21 s. The DHT is IPv4 only (BEP 32 for IPv6 is a stretch goal).
   A magnet does one metadata-only run, then restarts as a normal torrent, so the rest of the engine
   never sees a torrent without metadata mid-run.
4. **GUI MVP**: Wails shell, torrent list, details drawer (Files, Peers, Pieces, Trackers, Graph), add/remove, and tray icon.
   ✅ 2026-12-08: `cmd/shard/build/bin/shard.exe` (13.6 MB). Filter chips, search, sortable columns, multi-select,
   a right-click menu, keyboard control (arrows, Space, Del, Enter, `/`, 1–5 for the drawer tabs),
   Ctrl+V to paste magnets, .torrent drop, toasts, a settings dialog (seed limits apply live), close to tray,
   and a single instance: a second launch passes its `.torrent` argument to the running window, and its own engine never starts.
   Build: `wails build` in `cmd/shard` (needs the Wails CLI from `D:\Developer\go\path\bin`).
   Install: `scripts\install.ps1` copies it to `D:\Programs\shard` and adds a Start Menu shortcut. Settings → Window can
   add a sign-in entry (HKCU Run) that starts shard hidden in the tray with `--tray`.
5. **Networking polish**: UPnP/NAT-PMP, MSE/PE encryption, rate limiting, LSD (BEP 14), file priorities.
   ✅ 2026-12-08: on the real Debian torrent, 15 of 16 peers connected encrypted (one KTorrent peer used the plain fallback).
   Downloads held at the 3 MB/s cap, and dropping it to 1 MB/s in Settings applied live.
   Skipping the only file switched the torrent to seeding and stopped traffic; setting it back to Normal resumed the download.
   Encryption policy is prefer, require or off. Rate limits are shared token buckets across all peers. Priorities are skip, normal or high per file
   and are saved in resume data. Port mapping tries NAT-PMP, then UPnP IGD, renews at half the lease and removes the mapping on exit;
   the status bar and Settings show its state. It was tested only against fake routers, not the real one yet.
   LSD multicast is blocked on this PC by the firewall's Public profile; unicast LSD is covered by tests.
6. **Extra features**: stream while downloading, piece map, speed graphs, bind to a network adapter (VPN kill switch),
   watch folder, default handler for magnet links and `.torrent` files (✅ Settings → Window), speed schedule, categories and actions after completion,
   command palette, RSS auto-download, IP blocklist and GeoIP flags. Stretch goals: uTP, BitTorrent v2.

## Layout

```text
cmd/shard          desktop app: Wails backend (app.go, tray.go, settings.go) + frontend/ (Svelte)
cmd/shard-cli      headless dev harness
engine/bencode     encoding
engine/bitfield    piece bitsets
engine/compact     compact peer format
engine/metainfo    .torrent parsing and creation
engine/magnet      magnet URIs
engine/tracker     HTTP + UDP announce
engine/dht         Mainline DHT node: KRPC, routing table, lookups
engine/wire        peer wire messages
engine/picker      block scheduling
engine/storage     piece <-> file mapping
engine/ratelimit   shared token-bucket limiter
engine/lsd         local service discovery (BEP 14)
engine/portmap     NAT-PMP + UPnP IGD port forwarding
engine/mse         message stream encryption (MSE/PE)
engine/session     client, torrents, peers
```
