package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTailConfigRoundTrip(t *testing.T) {
	cfg := AppConfig{Name: "Muse", URL: "muse.ai", Width: 1180, Height: 800,
		Proxy: ProxyConfig{Type: ProxyHTTP, Host: "127.0.0.1", Port: 7897},
		Tray:  true, SingleInstance: true, MultiAccount: true, IconPNG: []byte{1, 2, 3}}
	packed, err := appendConfig([]byte("FAKE-BINARY"), cfg)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "app.exe")
	if err := os.WriteFile(path, packed, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := readTailConfig(path)
	if err != nil || got == nil {
		t.Fatalf("readTailConfig: %v %v", got, err)
	}
	if got.Name != "Muse" || got.URL != "https://muse.ai" ||
		got.Proxy.Port != 7897 || got.UserAgent != edgeUA || len(got.IconPNG) != 3 || !got.MultiAccount {
		t.Fatalf("round trip mismatch: %+v", got)
	}
	// 重新打包先剥离旧配置，不叠加。
	if string(stripTailConfig(packed)) != "FAKE-BINARY" {
		t.Fatal("stripTailConfig failed")
	}
}

func TestNoTailConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plain.exe")
	_ = os.WriteFile(path, []byte("plain binary"), 0o755)
	got, err := readTailConfig(path)
	if err != nil || got != nil {
		t.Fatalf("want nil,nil got %v %v", got, err)
	}
}

func TestValidate(t *testing.T) {
	bad := []AppConfig{
		{Name: "", URL: "https://x.com", Width: 800, Height: 600},
		{Name: "x", URL: "ftp://x.com", Width: 800, Height: 600},
		{Name: "x", URL: "https://x.com", Width: 100, Height: 600},
		{Name: "x", URL: "https://x.com", Width: 800, Height: 99999},
		{Name: "x", URL: "https://x.com", Width: 800, Height: 600,
			Proxy: ProxyConfig{Type: ProxyHTTP, Host: "http://127.0.0.1", Port: 7890}},
		{Name: "x", URL: "https://x.com", Width: 800, Height: 600,
			Proxy: ProxyConfig{Type: ProxySOCKS5, Host: "127.0.0.1", Port: 70000}},
		{Name: "x", URL: "https://x.com", Width: 800, Height: 600,
			Proxy: ProxyConfig{Type: ProxyHTTP, Host: "127.0.0.1", Port: 7890, Password: "p"}},
	}
	for i, cfg := range bad {
		cfg.defaults()
		if err := cfg.Validate(); err == nil {
			t.Errorf("case %d should fail", i)
		}
	}
	good := AppConfig{Name: "x", URL: "example.com", Width: 800, Height: 600}
	good.defaults()
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestProxyArgNoCredentials(t *testing.T) {
	p := ProxyConfig{Type: ProxyHTTP, Host: "127.0.0.1", Port: 7890, Username: "u", Password: "secret"}
	if strings.Contains(p.serverArg(), "secret") || strings.Contains(p.summary(), "secret") {
		t.Fatal("credentials leaked into arg/summary")
	}
	if got := mergeBrowserArgs("--proxy-server=http://old:1 --foo", ""); got != "--foo" {
		t.Fatalf("mergeBrowserArgs direct: %q", got)
	}
	// 继承环境里的绕过参数必须剥掉，否则部分请求（含下载）直连。
	got := mergeBrowserArgs(
		"--no-proxy-server --proxy-bypass-list=*.example.com --proxy-pac-url=http://x/pac --proxy-auto-detect --proxy-server http://old:1 --foo",
		"http://127.0.0.1:7897")
	want := "--foo --proxy-server=http://127.0.0.1:7897 --proxy-bypass-list=<-loopback>"
	if got != want {
		t.Fatalf("mergeBrowserArgs proxy:\n got %q\nwant %q", got, want)
	}
}

func TestIconToPNG(t *testing.T) {
	if _, err := iconToPNG([]byte("not an icon")); err == nil {
		t.Fatal("should reject")
	}
	if _, err := iconToPNG(defaultIconPNG()); err != nil {
		t.Fatal(err)
	}
}

func TestSanitizeDownloadName(t *testing.T) {
	if got := sanitizeDownloadName("../../etc/passwd"); got != "passwd" {
		t.Fatal(got)
	}
	if got := sanitizeDownloadName(`a<b>c.txt`); got != "a_b_c.txt" {
		t.Fatal(got)
	}
}

func TestPackWriteErrorHint(t *testing.T) {
	err := packWriteError(fs.ErrPermission, "Muse.exe")
	if !strings.Contains(err.Error(), "关闭正在运行的同名应用") {
		t.Fatal(err)
	}
	other := errors.New("disk full")
	if packWriteError(other, "x.exe") != other {
		t.Fatal("其它错误应原样返回")
	}
}
