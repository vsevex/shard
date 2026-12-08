package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	runKey   = `Software\Microsoft\Windows\CurrentVersion\Run`
	trayFlag = "--tray" // start hidden in the tray (used by the startup entry)
)

// runValue is the registry value name (a var so tests can use their own).
var runValue = "shard"

// autostartCommand is what Windows runs at sign-in.
func autostartCommand() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	return `"` + exe + `" ` + trayFlag, nil
}

// autostartEnabled reports whether this copy of shard starts at sign-in.
func autostartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(runValue)
	if err != nil {
		return false
	}
	want, err := autostartCommand()
	return err == nil && strings.EqualFold(v, want)
}

// setAutostart adds or removes the per-user sign-in entry.
func setAutostart(on bool) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue(runValue); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	cmd, err := autostartCommand()
	if err != nil {
		return err
	}
	return k.SetStringValue(runValue, cmd)
}

// splitFlags separates our own flags from torrent files and magnets.
func splitFlags(args []string) (rest []string, tray bool) {
	for _, a := range args {
		if a == trayFlag {
			tray = true
			continue
		}
		rest = append(rest, a)
	}
	return rest, tray
}
