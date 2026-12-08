package main

import (
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestRegisterHandlers(t *testing.T) {
	const root = `Software\shard-test-handlers`
	p := regPaths{classes: root + `\Classes`, capabilities: root + `\Capabilities`, registered: root + `\Registered`}
	t.Cleanup(func() {
		if err := deleteTree(root); err != nil {
			t.Error(err)
		}
	})
	exe := `D:\Some Dir\shard.exe`
	if err := registerHandlers(p, exe); err != nil {
		t.Fatal(err)
	}
	cu := registry.CURRENT_USER
	for _, class := range []string{progMagnet, progTorrent, "magnet"} {
		if !opensWithExe(cu, p.classes+`\`+class, exe) {
			t.Errorf("%s doesn't open %s", class, exe)
		}
	}
	if opensWithExe(cu, p.classes+`\magnet`, `C:\other.exe`) {
		t.Error("matched another exe")
	}
	if got := readString(cu, p.classes+`\magnet\shell\open\command`, ""); got != `"D:\Some Dir\shard.exe" "%1"` {
		t.Errorf("command = %q", got)
	}
	if got := readString(cu, p.classes+`\.torrent`, ""); got != progTorrent {
		t.Errorf(".torrent = %q", got)
	}
	if readString(cu, p.classes+`\magnet`, "URL Protocol") != "" {
		t.Error("URL Protocol should be empty")
	}
	k, err := registry.OpenKey(cu, p.classes+`\magnet`, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := k.GetStringValue("URL Protocol"); err != nil {
		t.Error("URL Protocol value missing")
	}
	k.Close()
	if got := readString(cu, p.capabilities+`\URLAssociations`, "magnet"); got != progMagnet {
		t.Errorf("URLAssociations magnet = %q", got)
	}
	if got := readString(cu, p.registered, appRegName); got != p.capabilities {
		t.Errorf("registered = %q", got)
	}
}

// TestHandlerStatusReadOnly only reads the real associations.
func TestHandlerStatusReadOnly(t *testing.T) {
	st := handlerStatus(`C:\nowhere\not-shard.exe`)
	if st.Magnet || st.Torrent {
		t.Errorf("a missing exe is reported as handler: %+v", st)
	}
	t.Logf("current magnet command: %q", readString(registry.CLASSES_ROOT, `magnet\shell\open\command`, ""))
}
