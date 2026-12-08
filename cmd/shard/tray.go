package main

import (
	_ "embed"
	goruntime "runtime"
	"sync/atomic"

	"fyne.io/systray"
)

//go:embed build/windows/icon.ico
var trayIcon []byte

var trayReady atomic.Bool

// runTray runs the notification-area icon. On Windows the tray window must
// be created and pumped on one OS thread, so it gets a locked goroutine.
func runTray(a *App) {
	goruntime.LockOSThread()
	systray.Run(func() {
		systray.SetIcon(trayIcon)
		systray.SetTitle("shard")
		systray.SetTooltip("shard")
		systray.SetOnTapped(a.Show)
		show := systray.AddMenuItem("Open shard", "")
		systray.AddSeparator()
		pause := systray.AddMenuItem("Pause all", "")
		resume := systray.AddMenuItem("Resume all", "")
		systray.AddSeparator()
		quit := systray.AddMenuItem("Quit", "")
		trayReady.Store(true)
		for {
			select {
			case <-show.ClickedCh:
				a.Show()
			case <-pause.ClickedCh:
				a.PauseAll()
			case <-resume.ClickedCh:
				a.ResumeAll()
			case <-quit.ClickedCh:
				a.Quit()
				return
			}
		}
	}, nil)
}

func setTrayTooltip(s string) {
	if trayReady.Load() {
		systray.SetTooltip(s)
	}
}

func quitTray() {
	if trayReady.Load() {
		systray.Quit()
	}
}
