package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestHistoryRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	if got := loadHistory(path); len(got) != 0 {
		t.Fatalf("missing file: %v", got)
	}
	e1 := historyEntry{Time: time.Now().Truncate(time.Second), Name: "Muse",
		URL: "https://muse.ai", Out: "Muse.exe", Size: 123, Proxy: "HTTP 127.0.0.1:7897"}
	entries, err := appendHistory(path, e1)
	if err != nil || len(entries) != 1 {
		t.Fatalf("append: %v %v", entries, err)
	}
	e2 := e1
	e2.Name = "Docs"
	entries, err = appendHistory(path, e2)
	if err != nil || len(entries) != 2 || entries[0].Name != "Docs" {
		t.Fatalf("newest first: %v %v", entries, err)
	}
	loaded := loadHistory(path)
	if len(loaded) != 2 || loaded[1].Proxy != e1.Proxy || loaded[1].Size != 123 {
		t.Fatalf("round trip: %+v", loaded)
	}
	if err := clearHistory(path); err != nil {
		t.Fatal(err)
	}
	if got := loadHistory(path); len(got) != 0 {
		t.Fatalf("after clear: %v", got)
	}
}
