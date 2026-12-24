package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testCfg() AppConfig {
	return AppConfig{
		Name: "Muse", URL: "https://muse.ai", Width: 1180, Height: 800,
		Proxy: ProxyConfig{Type: ProxyHTTP, Host: "127.0.0.1", Port: 7897,
			Username: "u", Password: "s3cret-pass"},
		Tray: true, SingleInstance: true,
	}
}

func TestLibraryRoundTripEncryptsPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	entry, err := entryFromConfig(testCfg(), "icon.png", filepath.Join(t.TempDir(), "Claude.exe"), 1234, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if entry.Config.Proxy.Password != "" || entry.PasswordEnc == "" {
		t.Fatalf("password must be encrypted only: %+v", entry)
	}
	if err := saveLibrary(path, []appEntry{entry}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "s3cret-pass") {
		t.Fatal("plaintext proxy password leaked into library file")
	}
	loaded := loadLibrary(path)
	if len(loaded) != 1 || loaded[0].ID != entry.ID {
		t.Fatalf("round trip: %+v", loaded)
	}
	cfg, err := loaded[0].fullConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Proxy.Password != "s3cret-pass" || cfg.Name != "Muse" || !cfg.Tray {
		t.Fatalf("full config not restored: %+v", cfg)
	}
}

func TestSecretWrongKeyFails(t *testing.T) {
	key := make([]byte, 32)
	enc, err := encryptSecret("pw", key)
	if err != nil {
		t.Fatal(err)
	}
	other := make([]byte, 32)
	other[0] = 1
	if _, err := decryptSecret(enc, other); err == nil {
		t.Fatal("wrong machine key must fail")
	}
	if got, err := decryptSecret(enc, key); err != nil || got != "pw" {
		t.Fatalf("decrypt: %q %v", got, err)
	}
	if got, err := decryptSecret("", key); err != nil || got != "" {
		t.Fatalf("empty: %q %v", got, err)
	}
}

func TestMigrateLegacyHistory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.json")
	old := []historyEntry{
		{Time: time.Now(), Name: "Muse", URL: "https://muse.ai",
			Out: filepath.Join(dir, "Claude.exe"), Size: 200, Proxy: "HTTP 127.0.0.1:7897"},
		{Time: time.Now().Add(-time.Hour), Name: "Muse", URL: "https://muse.ai",
			Out: filepath.Join(dir, "Claude.exe"), Size: 100, Proxy: "直连"},
		{Time: time.Now().Add(-2 * time.Hour), Name: "Docs", URL: "https://example.com",
			Out: filepath.Join(dir, "Docs.exe"), Size: 50, Proxy: "直连"},
	}
	data, _ := json.Marshal(old)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	apps := loadLibrary(path)
	if len(apps) != 2 {
		t.Fatalf("dedupe by out path: %+v", apps)
	}
	if !apps[0].Legacy || apps[0].proxySummary() != "HTTP 127.0.0.1:7897" || apps[0].Size != 200 {
		t.Fatalf("legacy newest kept: %+v", apps[0])
	}
	// 迁移后保存为新格式，再读不再是 Legacy 丢失（仍标 Legacy）。
	if err := saveLibrary(path, apps); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"version": 2`) {
		t.Fatalf("saved as v2: %s", raw)
	}
	if got := loadLibrary(path); len(got) != 2 || !got[0].Legacy {
		t.Fatalf("reload migrated: %+v", got)
	}
}

func TestLegacyFullConfigFromTail(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "Claude.exe")
	base := filepath.Join(dir, "base.bin")
	if err := os.WriteFile(base, []byte("fake-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := packAppFrom(base, testCfg(), out); err != nil {
		t.Fatal(err)
	}
	e := appEntry{ID: appID(out), Out: out, Legacy: true, LegacyProxy: "HTTP 127.0.0.1:7897"}
	cfg, err := e.fullConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Proxy.Password != "s3cret-pass" || cfg.Proxy.Port != 7897 {
		t.Fatalf("recovered from tail: %+v", cfg.Proxy)
	}
	// 产物缺失的 Legacy 不能静默直连重打。
	e.Out = filepath.Join(dir, "missing.exe")
	if _, err := e.fullConfig(); err == nil {
		t.Fatal("legacy without product must require edit")
	}
}

func TestUpsertRemoveFilterAndFileStatus(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "Claude.exe")
	if err := os.WriteFile(out, []byte("12345"), 0o755); err != nil {
		t.Fatal(err)
	}
	e1, _ := entryFromConfig(testCfg(), "", out, 5, time.Now().Add(-time.Hour))
	cfg2 := testCfg()
	cfg2.Name = "Docs"
	cfg2.URL = "https://example.com/docs"
	e2, _ := entryFromConfig(cfg2, "", filepath.Join(dir, "Docs.exe"), 9, time.Now())
	apps := upsertApp(upsertApp(nil, e1), e2)
	if len(apps) != 2 || apps[0].name() != "Docs" {
		t.Fatalf("newest first: %+v", apps)
	}
	e1.Size = 999
	apps = upsertApp(apps, e1)
	if len(apps) != 2 {
		t.Fatalf("upsert same id: %+v", apps)
	}
	apps = refreshFileStatus(apps)
	byName := map[string]appEntry{}
	for _, a := range apps {
		byName[a.name()] = a
	}
	if !byName["Muse"].FileExists || !byName["Muse"].SizeChanged {
		t.Fatalf("size changed: %+v", byName["Muse"])
	}
	if byName["Docs"].FileExists {
		t.Fatalf("missing file: %+v", byName["Docs"])
	}
	if got := filterApps(apps, "EXAMPLE"); len(got) != 1 || got[0].name() != "Docs" {
		t.Fatalf("filter url: %+v", got)
	}
	if got := filterApps(apps, "7897"); len(got) != 2 {
		t.Fatalf("filter proxy: %+v", got)
	}
	apps = removeApp(apps, e2.ID)
	if len(apps) != 1 || apps[0].name() != "Muse" {
		t.Fatalf("remove: %+v", apps)
	}
}

func TestOpsLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "operations.json")
	ops, err := appendOp(path, nil, opEntry{Time: time.Now(), Kind: opPack, OK: true, Name: "Muse"})
	if err != nil || len(ops) != 1 {
		t.Fatalf("append: %v %v", ops, err)
	}
	ops, err = appendOp(path, ops, opEntry{Time: time.Now(), Kind: opRepack, OK: false, Name: "Muse", Detail: "文件被占用"})
	if err != nil || len(ops) != 2 || ops[0].Kind != opRepack || ops[0].OK {
		t.Fatalf("newest first + failure: %+v %v", ops, err)
	}
	if got := loadOps(path); len(got) != 2 || got[0].Detail != "文件被占用" {
		t.Fatalf("round trip: %+v", got)
	}
	if err := clearOps(path); err != nil {
		t.Fatal(err)
	}
	if got := loadOps(path); len(got) != 0 {
		t.Fatalf("after clear: %+v", got)
	}
}

func TestLibraryViewPrefs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "builder-prefs.json")
	if got := loadLibraryView(path); got != "grid" {
		t.Fatalf("default grid: %s", got)
	}
	if err := saveLibraryView(path, "list"); err != nil {
		t.Fatal(err)
	}
	if got := loadLibraryView(path); got != "list" {
		t.Fatalf("list persisted: %s", got)
	}
	if err := saveLibraryView(path, "bogus"); err != nil {
		t.Fatal(err)
	}
	if got := loadLibraryView(path); got != "grid" {
		t.Fatalf("bogus falls back grid: %s", got)
	}
}
