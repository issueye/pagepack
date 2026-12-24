package main

import (
	"errors"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDownloadButtonLabel(t *testing.T) {
	if got := downloadButtonLabel(nil); got != "下载" {
		t.Fatalf("无进行中应为「下载」， got %q", got)
	}
	one := []downloadRecord{{Status: downloadRunning, Received: 45, Total: 100}}
	if got := downloadButtonLabel(one); got != "下载 45%" {
		t.Fatalf("单条进行中应显示百分比， got %q", got)
	}
	unknown := []downloadRecord{{Status: downloadRunning}}
	if got := downloadButtonLabel(unknown); got != "下载 · 1" {
		t.Fatalf("总量未知应显示条数， got %q", got)
	}
	two := append(one, downloadRecord{Status: downloadRunning},
		downloadRecord{Status: downloadDone})
	if got := downloadButtonLabel(two); got != "下载 · 2" {
		t.Fatalf("多条进行中应显示条数， got %q", got)
	}
}

func TestDownloadRecordStatusTextAndSize(t *testing.T) {
	r := downloadRecord{Status: downloadRunning, Received: 1, Total: 4}
	if r.statusText() != "下载中 25%" {
		t.Fatalf("statusText = %q", r.statusText())
	}
	r = downloadRecord{Status: downloadFailed, Err: "网络断开"}
	if r.statusText() != "失败：网络断开" {
		t.Fatalf("statusText = %q", r.statusText())
	}
	if formatSize(0) != "" || formatSize(512) != "512 B" ||
		formatSize(1536) != "1.5 KiB" || formatSize(5<<20) != "5.0 MiB" {
		t.Fatal("formatSize 不对")
	}
}

func TestFinishDownloadMatchesLatestRunning(t *testing.T) {
	now := time.Now()
	records := []downloadRecord{
		{ID: "new", Path: "/dl/a.zip", URL: "https://x/a", Status: downloadRunning},
		{ID: "old", Path: "/dl/a.zip", URL: "https://x/a", Status: downloadDone},
	}
	out, ok := finishDownload(records, "/dl/a.zip", "https://x/a", nil, 123, now)
	if !ok || out[0].Status != downloadDone || out[0].Size != 123 || out[0].FinishedAt != now {
		t.Fatalf("完成对账失败: %+v ok=%v", out[0], ok)
	}
	out, ok = finishDownload(records, "/dl/a.zip", "", errors.New("断开"), 0, now)
	if !ok || out[0].Status != downloadFailed || out[0].Err != "断开" {
		t.Fatalf("失败对账失败: %+v ok=%v", out[0], ok)
	}
	if _, ok := finishDownload(records, "/dl/none", "", nil, 0, now); ok {
		t.Fatal("无匹配不应更新")
	}
}

func TestDownloadsPersistAndInterrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "downloads.json")
	records := []downloadRecord{
		{ID: "1", Name: "a.zip", Path: "/dl/a.zip", Status: downloadRunning, StartedAt: time.Now()},
		{ID: "2", Name: "b.pdf", Path: "/dl/b.pdf", Status: downloadDone, Size: 42, StartedAt: time.Now()},
	}
	if err := saveDownloads(path, records); err != nil {
		t.Fatal(err)
	}
	got := loadDownloads(path)
	if len(got) != 2 || got[1].Status != downloadDone || got[1].Size != 42 {
		t.Fatalf("历史读回不对: %+v", got)
	}
	// 上次退出时还在下载的，读回标已中断，不停在「下载中」。
	if got[0].Status != downloadFailed || got[0].Err == "" {
		t.Fatalf("中断记录未标记: %+v", got[0])
	}
	if loadDownloads(filepath.Join(t.TempDir(), "none.json")) != nil {
		t.Fatal("无文件应返回 nil")
	}
}

func TestAddDownloadCapsAtMax(t *testing.T) {
	var records []downloadRecord
	for i := 0; i < downloadsMax+5; i++ {
		records = addDownload(records, downloadRecord{ID: string(rune('a' + i%26))})
	}
	if len(records) != downloadsMax {
		t.Fatalf("应截断到 %d， got %d", downloadsMax, len(records))
	}
}

func TestDownloadViaProxy(t *testing.T) {
	http := ProxyConfig{Type: ProxyHTTP, Host: "127.0.0.1", Port: 7897, Username: "u", Password: "secret"}
	if got := downloadVia(http, "https://example.com/a.zip"); got != "经代理 HTTP 127.0.0.1:7897（带认证）" {
		t.Fatalf("网络下载应明示经代理，got %q", got)
	}
	if strings.Contains(downloadVia(http, "https://example.com/a.zip"), "secret") {
		t.Fatal("通道文案不得含代理密码")
	}
	socks := ProxyConfig{Type: ProxySOCKS5, Host: "127.0.0.1", Port: 1080}
	if got := downloadVia(socks, "http://example.com/a.zip"); got != "经代理 SOCKS5 127.0.0.1:1080" {
		t.Fatalf("SOCKS5 下载通道不对，got %q", got)
	}
	// blob/data 本地生成、无网络，不经代理也不算直连。
	if got := downloadVia(http, "blob:https://muse.ai/abc"); got != "本地生成（无网络）" {
		t.Fatalf("blob 下载通道不对，got %q", got)
	}
	if got := downloadVia(ProxyConfig{Type: ProxyDirect}, "https://example.com/a.zip"); got != "直连" {
		t.Fatalf("直连下载通道不对，got %q", got)
	}
	// 代理下网络下载失败明示代理且不自动直连；blob/直连不加注。
	err := downloadFailure(errors.New("连接被拒"), http, "https://example.com/a.zip")
	if !strings.Contains(err.Error(), "经代理 HTTP 127.0.0.1:7897") ||
		!strings.Contains(err.Error(), "未自动直连") {
		t.Fatalf("代理下载失败应明示，got %v", err)
	}
	if got := downloadFailure(errors.New("x"), http, "blob:https://x/1"); got.Error() != "x" {
		t.Fatalf("blob 失败不应加代理注，got %v", got)
	}
	if downloadFailure(nil, http, "https://example.com/a.zip") != nil {
		t.Fatal("无错误应返回 nil")
	}
}

func TestDownloadsPanelBounds(t *testing.T) {
	work := mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}
	// 主窗右上角锚定：右内缩 12、顶栏下方 46。
	got := downloadsPanelBounds(mygo.Rectangle{X: 100, Y: 50, Width: 1200, Height: 800}, work)
	want := mygo.Rectangle{X: 100 + 1200 - downloadsPanelWidth - 12, Y: 96,
		Width: downloadsPanelWidth, Height: downloadsPanelHeight}
	if got != want {
		t.Fatalf("锚定位置 = %+v, want %+v", got, want)
	}
	// 主窗贴右下角：面板夹回工作区内不溢出。
	got = downloadsPanelBounds(mygo.Rectangle{X: 1500, Y: 700, Width: 420, Height: 340}, work)
	if got.X+got.Width > work.Width-8 || got.Y+got.Height > work.Height-8 {
		t.Fatalf("面板溢出工作区: %+v", got)
	}
	// 无工作区信息：不夹取。
	got = downloadsPanelBounds(mygo.Rectangle{X: 0, Y: 0, Width: 800, Height: 600}, mygo.Rectangle{})
	if got.X != 800-downloadsPanelWidth-12 || got.Y != 46 {
		t.Fatalf("无工作区不应夹取: %+v", got)
	}
}

func TestTransparentKitTheme(t *testing.T) {
	for _, dark := range []bool{false, true} {
		theme := transparentKitTheme(dark)
		if theme.Background != s.Transparent {
			t.Fatalf("dark=%v 主题 Background 应透明", dark)
		}
		if theme.Dark != dark {
			t.Fatalf("dark=%v 主题 Dark 标记丢失", dark)
		}
		if !theme.Surface.IsSet() || theme.Surface == s.Transparent {
			t.Fatalf("dark=%v 卡片 Surface 应保留不透明", dark)
		}
	}
}
