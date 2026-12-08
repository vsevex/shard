package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// HandlerStatus says whether Windows sends magnet links and .torrent files to
// this copy of shard.
type HandlerStatus struct {
	Magnet  bool `json:"magnet"`
	Torrent bool `json:"torrent"`
}

const (
	progMagnet  = "shard.magnet"
	progTorrent = "shard.torrent"
	appRegName  = "shard" // name in RegisteredApplications / Default apps
)

// regPaths are the per-user keys handlers are written to; tests point them
// somewhere harmless.
type regPaths struct {
	classes      string // HKCU\Software\Classes
	capabilities string
	registered   string // RegisteredApplications
}

var handlerPaths = regPaths{
	classes:      `Software\Classes`,
	capabilities: `Software\shard\Capabilities`,
	registered:   `Software\RegisteredApplications`,
}

func exePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	return exe, nil
}

func setValues(path string, vals map[string]string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	for name, v := range vals {
		if err := k.SetStringValue(name, v); err != nil {
			return err
		}
	}
	return nil
}

// registerHandlers makes this exe the per-user handler for magnet: links and
// .torrent files, and lists shard under Settings → Default apps. Windows keeps
// an explicit choice the user made for another app (UserChoice); that can only
// be changed by the user, which handlerStatus reveals.
func registerHandlers(p regPaths, exe string) error {
	cmd := `"` + exe + `" "%1"`
	icon := `"` + exe + `",0`
	type entry struct {
		path string
		vals map[string]string
	}
	entries := []entry{
		{p.classes + `\` + progMagnet, map[string]string{"": "Magnet link", "URL Protocol": ""}},
		{p.classes + `\` + progMagnet + `\DefaultIcon`, map[string]string{"": icon}},
		{p.classes + `\` + progMagnet + `\shell\open\command`, map[string]string{"": cmd}},
		{p.classes + `\` + progTorrent, map[string]string{"": "Torrent file"}},
		{p.classes + `\` + progTorrent + `\DefaultIcon`, map[string]string{"": icon}},
		{p.classes + `\` + progTorrent + `\shell\open\command`, map[string]string{"": cmd}},
		// The protocol and extension themselves, used when no UserChoice exists.
		{p.classes + `\magnet`, map[string]string{"": "URL:Magnet link", "URL Protocol": ""}},
		{p.classes + `\magnet\DefaultIcon`, map[string]string{"": icon}},
		{p.classes + `\magnet\shell\open\command`, map[string]string{"": cmd}},
		{p.classes + `\.torrent`, map[string]string{"": progTorrent, "Content Type": "application/x-bittorrent"}},
		{p.classes + `\.torrent\OpenWithProgids`, map[string]string{progTorrent: ""}},
		{p.capabilities, map[string]string{"ApplicationName": "shard", "ApplicationDescription": "BitTorrent client", "ApplicationIcon": icon}},
		{p.capabilities + `\FileAssociations`, map[string]string{".torrent": progTorrent}},
		{p.capabilities + `\URLAssociations`, map[string]string{"magnet": progMagnet}},
		{p.registered, map[string]string{appRegName: p.capabilities}},
	}
	for _, e := range entries {
		if err := setValues(e.path, e.vals); err != nil {
			return err
		}
	}
	shChangeNotify()
	return nil
}

func readString(root registry.Key, path, name string) string {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue(name)
	return v
}

// opensWithExe reports whether the class key (a ProgID or protocol) at path
// launches exe.
func opensWithExe(root registry.Key, path, exe string) bool {
	if path == "" {
		return false
	}
	cmd := readString(root, path+`\shell\open\command`, "")
	return strings.Contains(strings.ToLower(cmd), strings.ToLower(exe))
}

// handlerStatus checks what Windows will actually do, honouring a user's
// explicit choice before the class registrations.
func handlerStatus(exe string) HandlerStatus {
	var st HandlerStatus
	cr := registry.CLASSES_ROOT // merged per-user + machine view

	if pid := readString(registry.CURRENT_USER, `Software\Microsoft\Windows\Shell\Associations\UrlAssociations\magnet\UserChoice`, "ProgId"); pid != "" {
		st.Magnet = opensWithExe(cr, pid, exe)
	} else {
		st.Magnet = opensWithExe(cr, "magnet", exe)
	}

	pid := readString(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\.torrent\UserChoice`, "ProgId")
	if pid == "" {
		pid = readString(cr, `.torrent`, "")
	}
	st.Torrent = opensWithExe(cr, pid, exe)
	return st
}

var (
	shell32            = windows.NewLazySystemDLL("shell32.dll")
	procSHChangeNotify = shell32.NewProc("SHChangeNotify")
)

// shChangeNotify tells Explorer that associations changed (SHCNE_ASSOCCHANGED).
func shChangeNotify() {
	if procSHChangeNotify.Find() == nil {
		_, _, _ = procSHChangeNotify.Call(0x08000000, 0, 0, 0)
	}
}

// openDefaultApps opens shard's page in Settings → Default apps.
func openDefaultApps() error {
	uri, _ := windows.UTF16PtrFromString("ms-settings:defaultapps?registeredAppUser=" + appRegName)
	verb, _ := windows.UTF16PtrFromString("open")
	return windows.ShellExecute(0, verb, uri, nil, nil, windows.SW_SHOWNORMAL)
}

// deleteTree removes a per-user key and everything under it (tests only).
func deleteTree(path string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	subs, _ := k.ReadSubKeyNames(-1)
	k.Close()
	for _, s := range subs {
		if err := deleteTree(path + `\` + s); err != nil {
			return err
		}
	}
	return registry.DeleteKey(registry.CURRENT_USER, path)
}
