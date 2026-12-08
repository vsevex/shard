package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"shard/engine/session"
)

// Settings are the user's preferences, kept in settings.json.
type Settings struct {
	DownloadDir string  `json:"downloadDir"`
	ListenPort  int     `json:"listenPort"`  // takes effect on restart
	DHT         bool    `json:"dht"`         // takes effect on restart
	SeedRatio   float64 `json:"seedRatio"`   // 0 = unlimited
	SeedMinutes int     `json:"seedMinutes"` // 0 = unlimited
	CloseToTray bool    `json:"closeToTray"`
	StartPaused bool    `json:"startPaused"` // add new torrents paused

	DownloadLimit int    `json:"downloadLimit"` // KiB/s, 0 = unlimited
	UploadLimit   int    `json:"uploadLimit"`   // KiB/s, 0 = unlimited
	Encryption    string `json:"encryption"`    // "prefer", "require" or "off"
	PortMapping   bool   `json:"portMapping"`   // UPnP / NAT-PMP; takes effect on restart
	LSD           bool   `json:"lsd"`           // local peer discovery; takes effect on restart
	RunOnStartup  bool   `json:"runOnStartup"`  // mirrors the registry Run entry; starts in the tray
	AskFiles      bool   `json:"askFiles"`      // show the file choice before downloading
}

func (s Settings) encryption() session.Encryption {
	switch s.Encryption {
	case "require":
		return session.EncryptionRequire
	case "off":
		return session.EncryptionOff
	}
	return session.EncryptionPrefer
}

func kib(n int) int64 { return int64(max(n, 0)) * 1024 }

func defaultSettings() Settings {
	dir := "Downloads"
	if home, err := os.UserHomeDir(); err == nil {
		dir = filepath.Join(home, "Downloads")
	}
	return Settings{DownloadDir: dir, ListenPort: 6881, DHT: true, CloseToTray: true,
		Encryption: "prefer", PortMapping: true, LSD: true, AskFiles: true}
}

// appDir is %APPDATA%\shard, or $SHARD_HOME (used for development runs).
func appDir() string {
	if d := os.Getenv("SHARD_HOME"); d != "" {
		return d
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	return filepath.Join(base, "shard")
}

func settingsPath() string { return filepath.Join(appDir(), "settings.json") }

// loadSettings returns the saved settings, or the defaults with an error
// if settings.json exists but can't be used.
func loadSettings() (Settings, error) {
	s := defaultSettings()
	b, err := os.ReadFile(settingsPath())
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	if err != nil {
		return defaultSettings(), fmt.Errorf("settings.json is unreadable, using defaults: %w", err)
	}
	return s, nil
}

func saveSettings(s Settings) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(appDir(), 0o755); err != nil {
		return err
	}
	tmp := settingsPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, settingsPath())
}
