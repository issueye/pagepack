package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestMain 钉住中文：现有断言中文文案的测试不随运行机器的
// 系统语言漂移；英文路径由本文件用例显式切换并恢复。
func TestMain(m *testing.M) {
	currentLang = langZH
	os.Exit(m.Run())
}

func TestResolveLang(t *testing.T) {
	cases := []struct {
		override  string
		preferred []string
		want      lang
	}{
		{"", []string{"zh-CN"}, langZH},
		{"", []string{"zh-TW"}, langZH},
		{"", []string{"zh-HK"}, langZH},
		{"", []string{"zh-Hans-CN", "en-US"}, langZH},
		{"", []string{"en-US"}, langEN},
		{"", []string{"en-GB", "zh-CN"}, langEN},
		{"", []string{"ja-JP"}, langEN}, // 其他语言回退英文
		{"", []string{"ja-JP", "zh-CN"}, langZH},
		{"", nil, langEN},
		{"zh_TW", []string{"en-US"}, langZH}, // PAGEPACK_LANG 覆盖优先
		{"en", []string{"zh-CN"}, langEN},
		{"fr-FR", []string{"zh-CN"}, langEN},
	}
	for _, c := range cases {
		if got := resolveLang(c.override, c.preferred); got != c.want {
			t.Errorf("resolveLang(%q, %v) = %s, want %s", c.override, c.preferred, got, c.want)
		}
	}
}

func TestTrSwitchesLanguage(t *testing.T) {
	defer func() { currentLang = langZH }()
	currentLang = langZH
	if got := tr("新建账号"); got != "新建账号" {
		t.Fatalf("zh: %q", got)
	}
	if got := trf("账号 %d", 2); got != "账号 2" {
		t.Fatalf("zh trf: %q", got)
	}
	currentLang = langEN
	if got := tr("新建账号"); got != "New account" {
		t.Fatalf("en: %q", got)
	}
	if got := trf("账号 %d", 2); got != "Account 2" {
		t.Fatalf("en trf: %q", got)
	}
}

// TestEnTextComplete 守卫文案完整性：源码（非测试）里每个
// tr/trf 中文字面量都必须有英文译文，且占位符同序同型；
// enText 里不留无引用的死条目。
func TestEnTextComplete(t *testing.T) {
	used := map[string]bool{}
	re := regexp.MustCompile(`\btrf?\("((?:[^"\\]|\\.)*)"`)
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "i18n.go" {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(data), -1) {
			used[m[1]] = true
		}
	}
	if len(used) == 0 {
		t.Fatal("未扫到任何 tr/trf 调用，守卫失效")
	}
	verb := regexp.MustCompile(`%[#0\- +]*\d*(?:\.\d+)?[a-zA-Z%]`)
	for zh := range used {
		en, ok := enText[zh]
		if !ok {
			t.Errorf("缺英文译文: %q", zh)
			continue
		}
		if zv, ev := verb.FindAllString(zh, -1), verb.FindAllString(en, -1); strings.Join(zv, ",") != strings.Join(ev, ",") {
			t.Errorf("占位符不一致: %q -> %q", zh, en)
		}
	}
	for zh := range enText {
		if !used[zh] {
			t.Errorf("enText 死条目（无 tr/trf 引用）: %q", zh)
		}
	}
}
