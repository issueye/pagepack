package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 优先级：环境覆盖 > 保存的选择 > 打包配置 > 跟随系统。
func TestResolveLangModePriority(t *testing.T) {
	zh := []string{"zh-CN"}
	cases := []struct {
		override, saved, config string
		found                   bool
		preferred               []string
		want                    lang
	}{
		{"zh", "en", "en", true, []string{"en-US"}, langZH},   // 环境压过一切
		{"en", "system", "", true, zh, langEN},                // 环境压过保存
		{"", "en", "system", true, zh, langEN},                // 保存 en 压过配置
		{"", "system", "en", true, zh, langZH},                // 保存 system 压过配置 en
		{"", "system", "en", true, []string{"ja-JP"}, langEN}, // system 且系统不支持回退英文
		{"", "", "en", false, zh, langEN},                     // 没保存过用配置
		{"", "", "system", false, zh, langZH},                 // 配置 system 跟随
		{"", "", "", false, zh, langZH},                       // 旧配置无字段跟随
		{"", "", "", false, []string{"en-US"}, langEN},
		{"", "bogus", "en", true, zh, langEN}, // 保存值非法跳到配置
		{"", "bogus", "", true, zh, langZH},   // 保存值非法且无配置跟随系统
		{"", "", "bogus", false, zh, langZH},  // 配置非法跟随系统
		{"", "en", "bogus", true, zh, langEN}, // 保存合法不看配置
	}
	for _, c := range cases {
		if got := resolveLangMode(c.override, c.saved, c.found, c.config, c.preferred); got != c.want {
			t.Errorf("resolveLangMode(%q,%q,%v,%q,%v)=%s want %s",
				c.override, c.saved, c.found, c.config, c.preferred, got, c.want)
		}
	}
	// 强制判定：环境或模式 en 才同步 MYGO_LOCALE。
	if langForced("", "system", true, "en") {
		t.Error("saved system should not force")
	}
	if !langForced("", "en", true, "system") || !langForced("", "", false, "en") || !langForced("zh", "", false, "") {
		t.Error("env/en mode should force")
	}
	if langForced("", "", false, "") {
		t.Error("plain system should not force")
	}
}

func TestAppLangPrefsRoundTripAndCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "prefs.json")
	if mode, found, err := loadLangModePrefs(path); err != nil || found || mode != "" {
		t.Fatalf("missing file: %q %v %v", mode, found, err)
	}
	if err := saveLangModePrefs(path, langModeEN); err != nil {
		t.Fatal(err)
	}
	if mode, found, err := loadLangModePrefs(path); err != nil || !found || mode != langModeEN {
		t.Fatalf("round trip: %q %v %v", mode, found, err)
	}
	if err := saveLangModePrefs(path, langModeSystem); err != nil {
		t.Fatal(err)
	}
	if mode, found, _ := loadLangModePrefs(path); !found || mode != langModeSystem {
		t.Fatalf("saved system must count as found: %q %v", mode, found)
	}
	if err := saveLangModePrefs(path, "bogus"); err == nil {
		t.Fatal("save invalid mode should fail")
	}
	// 损坏与非法值：报错 + found=false，调用方回退下一优先级。
	for _, content := range []string{"{not json", `{"languageMode":"fr"}`} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, found, err := loadLangModePrefs(path); err == nil || found {
			t.Fatalf("corrupt %q: found=%v err=%v", content, found, err)
		}
	}
	// 文件在但没存过选择。
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, found, err := loadLangModePrefs(path); err != nil || found {
		t.Fatalf("empty prefs: found=%v err=%v", found, err)
	}
}

func TestBuilderLangPrefsPreserveView(t *testing.T) {
	path := filepath.Join(t.TempDir(), "builder-prefs.json")
	if _, found, err := loadBuilderLangMode(path); err != nil || found {
		t.Fatalf("missing: found=%v err=%v", found, err)
	}
	if err := saveLibraryView(path, "list"); err != nil {
		t.Fatal(err)
	}
	if err := saveBuilderLangMode(path, langModeEN); err != nil {
		t.Fatal(err)
	}
	if got := loadLibraryView(path); got != "list" {
		t.Fatalf("language save clobbered view: %q", got)
	}
	if err := saveLibraryView(path, "grid"); err != nil {
		t.Fatal(err)
	}
	if mode, found, err := loadBuilderLangMode(path); err != nil || !found || mode != langModeEN {
		t.Fatalf("view save clobbered language: %q %v %v", mode, found, err)
	}
	if err := saveBuilderLangMode(path, "bogus"); err == nil {
		t.Fatal("save invalid mode should fail")
	}
	if err := os.WriteFile(path, []byte("{oops"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, found, err := loadBuilderLangMode(path); err == nil || found {
		t.Fatalf("corrupt builder prefs: found=%v err=%v", found, err)
	}
}

func TestLanguageModeTailConfig(t *testing.T) {
	cfg := AppConfig{Name: "Muse", URL: "muse.ai", Width: 1180, Height: 800,
		LanguageMode: langModeEN}
	packed, err := appendConfig([]byte("FAKE-BINARY"), cfg)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "app.exe")
	if err := os.WriteFile(path, packed, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := readTailConfig(path)
	if err != nil || got == nil || got.LanguageMode != langModeEN || got.languageMode() != langModeEN {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	// 旧配置无 languageMode 字段：视为 system。
	old := AppConfig{Name: "Muse", URL: "muse.ai", Width: 1180, Height: 800}
	packed, err = appendConfig([]byte("FAKE-BINARY"), old)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(packed), "languageMode") {
		t.Fatal("empty languageMode should be omitted")
	}
	if err := os.WriteFile(path, packed, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err = readTailConfig(path)
	if err != nil || got == nil || got.LanguageMode != "" || got.languageMode() != langModeSystem {
		t.Fatalf("legacy config: %+v %v", got, err)
	}
	// 非法模式校验报错。
	bad := cfg
	bad.LanguageMode = "fr"
	if err := bad.Validate(); err == nil {
		t.Fatal("invalid languageMode should fail validation")
	}
	if _, err := appendConfig([]byte("FAKE"), bad); err == nil {
		t.Fatal("packing invalid languageMode should fail")
	}
}

func TestParseLanguageFlag(t *testing.T) {
	for _, v := range []string{"system", "en"} {
		if got, err := parseLanguageFlag(v); err != nil || got != v {
			t.Fatalf("parseLanguageFlag(%q)=%q %v", v, got, err)
		}
	}
	for _, v := range []string{"", "zh", "fr", "EN", "english"} {
		if _, err := parseLanguageFlag(v); err == nil {
			t.Fatalf("parseLanguageFlag(%q) should fail", v)
		}
	}
}
