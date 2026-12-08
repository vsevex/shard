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
   ✅ 2026-12-08 (stretch goals not done):
   - **Choose files first**: an add dialog with a folder tree (tri-state checkboxes), free space and a category picker.
     A magnet waits as "Choose files" until its metadata arrives.
   - **Streaming**: Play serves a file from a local HTTP server with range requests. It writes an `.m3u` for the default player.
     The next 16 MiB after each read position become urgent, fetched in order.
   - **Kill switch**: binding to an adapter pins the listener, DHT, peer dials and trackers to its address.
     LSD and port mapping turn off. If the adapter loses its address, traffic stops instead of leaking.
   - **Schedule and automation**: alternative speed limits run on a weekly schedule (overnight windows allowed) or by hand.
     Also a watch folder, categories with their own folders, and Move to. When a download finishes, shard can move it
     and run a command (`%N %F %D %I %C`).
   - **Command palette and RSS**: Ctrl+K opens the palette. RSS 2.0 and Atom feeds work with regex include/exclude rules;
     items already in a feed when a rule is made are not downloaded.
   - **Privacy**: IP blocklists (P2P, DAT, CIDR, gzip, by file or URL) apply to incoming and outgoing peers.
     Optional peer flags use the DB-IP country lite database (CC BY 4.0), downloaded monthly.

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
