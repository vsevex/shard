// Command shard is the desktop torrent client.
package main

import (
	"embed"
	"fmt"
	"hash/fnv"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"shard/engine/session"
)

// appVersion is shown to trackers and in the User-Agent of downloads.
const appVersion = "0.6.1"

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	if err := run(); err != nil {
		fatal(err)
	}
}

func run() error {
	if generatingBindings {
		// Only the bound methods are read; never touch the real profile.
		return wails.Run(&options.App{Title: "shard", Bind: []any{&App{}}, AssetServer: &assetserver.Options{Assets: assets}})
	}
	if err := os.MkdirAll(appDir(), 0o755); err != nil {
		return err
	}
	logger, closeLog := openLog()
	defer closeLog()

	lock := &options.SingleInstanceLock{UniqueId: instanceID()}
	if !firstInstance("Local\\" + lock.UniqueId + "-engine") {
		// Let Wails hand our arguments to the running window, then exit.
		return wails.Run(&options.App{Title: "shard", SingleInstanceLock: lock, AssetServer: &assetserver.Options{Assets: assets}})
	}

	s, settingsErr := loadSettings()
	if settingsErr != nil {
		logger.Warn(settingsErr.Error())
	}
	cfg := session.Config{
		ListenAddr:     fmt.Sprintf(":%d", s.ListenPort),
		StateDir:       filepath.Join(appDir(), "state"),
		DHT:            s.DHT,
		SeedRatioLimit: s.SeedRatio,
		SeedTimeLimit:  time.Duration(s.SeedMinutes) * time.Minute,
		DownloadLimit:  kib(s.DownloadLimit),
		UploadLimit:    kib(s.UploadLimit),
		Encryption:     s.encryption(),
		PortMapping:    s.PortMapping,
		LSD:            s.LSD,
		BindAddr:       resolveBind(s.BindAdapter),
		Logger:         logger,
	}
	client, err := session.NewClient(cfg)
	if err != nil && s.ListenPort != 0 {
		logger.Warn("port busy, using a random one", "port", s.ListenPort, "err", err)
		cfg.ListenAddr = ":0"
		client, err = session.NewClient(cfg)
	}
	if err != nil {
		return err
	}

	args, tray := splitFlags(os.Args[1:])
	app := newApp(client, s, args)
	app.bindAdapter, app.bindAddr = s.BindAdapter, cfg.BindAddr
	app.startupErr = settingsErr
	return wails.Run(&options.App{
		Title:            "shard",
		Width:            1180,
		Height:           720,
		MinWidth:         760,
		MinHeight:        460,
		StartHidden:      tray,
		BackgroundColour: &options.RGBA{R: 0x11, G: 0x12, B: 0x14, A: 0xff},
		AssetServer:      &assetserver.Options{Assets: assets},
		OnStartup:        app.startup,
		OnDomReady:       app.domReady,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.shutdown,
		Bind:             []any{app},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               lock.UniqueId,
			OnSecondInstanceLaunch: app.secondInstance,
		},
		DragAndDrop: &options.DragAndDrop{EnableFileDrop: true, DisableWebViewDrop: true},
		Windows: &windows.Options{
			Theme:               windows.Dark,
			WebviewUserDataPath: filepath.Join(appDir(), "webview"),
		},
	})
}

// instanceID is per app dir, so a dev run with SHARD_HOME doesn't hand its
// arguments to the installed copy.
func instanceID() string {
	h := fnv.New32a()
	h.Write([]byte(strings.ToLower(appDir())))
	return fmt.Sprintf("shard-torrent-%08x", h.Sum32())
}

// openLog writes the engine log to %APPDATA%\shard\shard.log, starting
// afresh once it passes 10 MB.
func openLog() (*slog.Logger, func()) {
	p := filepath.Join(appDir(), "shard.log")
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if fi, err := os.Stat(p); err == nil && fi.Size() > 10<<20 {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(p, flags, 0o644)
	var w io.Writer = f
	if err != nil {
		w = io.Discard
	}
	logger := slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelInfo}))
	return logger, func() {
		if f != nil {
			f.Close()
		}
	}
}
