package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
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
			// 还原转义（\n 等），与运行时 key 一致。
			if unq, err := strconv.Unquote(`"` + m[1] + `"`); err == nil {
				used[unq] = true
			} else {
				used[m[1]] = true
			}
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

// TestNoHardcodedChinese 守卫：非测试源码里中文字符串字面量
// 必须经 tr/trf 取词（i18n.go 文案表本身除外）。唯一例外是
// accounts.go 解析双语默认账号名的 Sscanf 格式串——它匹配的
// 是已存在的用户数据，两种语言都要认，不能随界面语言变。
func TestNoHardcodedChinese(t *testing.T) {
	allow := map[string]bool{
		`accounts.go:"账号 %d"`: true,
	}
	lit := regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)
	zh := regexp.MustCompile(`[\x{4e00}-\x{9fff}]`)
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
		for i, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			for _, loc := range lit.FindAllStringIndex(line, -1) {
				s := line[loc[0]:loc[1]]
				if !zh.MatchString(s) {
					continue
				}
				before := strings.TrimSpace(line[:loc[0]])
				if strings.HasSuffix(before, "tr(") || strings.HasSuffix(before, "trf(") {
					continue
				}
				if allow[f+":"+s] {
					continue
				}
				t.Errorf("%s:%d 硬编码中文未走文案表: %s", f, i+1, s)
			}
		}
	}
}

// TestEnglishRenderingSpotChecks 英文下关键文案确实切换：
// 自检结论、下载状态、代理摘要、账号默认名。
func TestEnglishRenderingSpotChecks(t *testing.T) {
	defer func() { currentLang = langZH }()
	currentLang = langEN
	if got := diagOK.label(); got != "OK" {
		t.Errorf("diag label en: %q", got)
	}
	if got := (downloadRecord{Status: downloadDone}).statusText(); got != "Completed" {
		t.Errorf("download status en: %q", got)
	}
	if got := (ProxyConfig{Type: ProxyDirect}).summary(); got != "Direct" {
		t.Errorf("proxy summary en: %q", got)
	}
	if got := defaultAccountBook().Accounts[0].Name; got != "Account 1" {
		t.Errorf("default account name en: %q", got)
	}
	currentLang = langZH
	if got := defaultAccountBook().Accounts[0].Name; got != "账号 1" {
		t.Errorf("default account name zh: %q", got)
	}
}
