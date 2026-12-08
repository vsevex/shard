# shard

A BitTorrent client for Windows with its own engine written in Go and a small desktop UI ([Wails](https://wails.io) + Svelte).

- Magnets, DHT, PEX, local peer discovery, UPnP / NAT-PMP, MSE encryption
- File selection before downloading, file priorities, rate limits, seed limits
- Stream while downloading, RSS rules, watch folder, categories, speed schedule
- VPN kill switch (bind to an adapter), IP blocklists, peer country flags
- Resume without rechecking, tray icon, run on startup, default magnet handler, command palette

## Build

Requires Go, Node.js and the Wails v2 CLI.

```powershell
cd cmd/shard
wails build
```

The app is written to `cmd/shard/build/bin/shard.exe`. `scripts/install.ps1` copies it to `D:\Programs\shard` and adds a Start Menu shortcut.

## Develop

```powershell
go test ./...
npm install
npm run lint
```

`ROADMAP.md` lists the milestones.
