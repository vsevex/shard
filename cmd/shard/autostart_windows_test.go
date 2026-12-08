package main

import (
	"slices"
	"testing"
)

func TestSplitFlags(t *testing.T) {
	rest, tray := splitFlags([]string{"--tray", "a.torrent", "magnet:?xt=x"})
	if !tray || !slices.Equal(rest, []string{"a.torrent", "magnet:?xt=x"}) {
		t.Fatalf("got %v %v", rest, tray)
	}
	if _, tray := splitFlags([]string{"a.torrent"}); tray {
		t.Fatal("tray without flag")
	}
}

func TestAutostartRoundTrip(t *testing.T) {
	runValue = "shard-test-autostart"
	defer func() { _ = setAutostart(false); runValue = "shard" }()
	if autostartEnabled() {
		t.Fatal("enabled before setting")
	}
	if err := setAutostart(true); err != nil {
		t.Fatal(err)
	}
	if !autostartEnabled() {
		t.Fatal("not enabled after setting")
	}
	if err := setAutostart(false); err != nil {
		t.Fatal(err)
	}
	if autostartEnabled() {
		t.Fatal("still enabled after removing")
	}
	if err := setAutostart(false); err != nil {
		t.Fatal("removing twice:", err)
	}
}
