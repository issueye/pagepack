package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func diagTestInput() diagInput {
	return diagInput{
		Mode: "打包应用", AppName: "Muse", URL: "https://muse.ai",
		UserAgent: edgeUA,
		Proxy: ProxyConfig{Type: ProxyHTTP, Host: "127.0.0.1", Port: 7897,
			Username: "proxy-user-secret", Password: "proxy-pass-secret"},
		ProxyInjected: "已注入", ProxyInjectedOK: diagOK,
		WebView: "可用", WebViewOK: diagOK,
		DownloadsDir: "/tmp/Downloads", DownloadsWrite: "可写", DownloadsOK: diagOK,
		DownloadRecords: "1 条", DownloadRecOK: diagOK,
		Tray: "创建成功", TrayOK: diagOK,
		Single: "已锁定", SingleOK: diagOK,
	}
}

// 诊断文本绝不含代理密码/用户名，即使字段意外带入也脱敏。
func TestDiagnosticNeverContainsCredentials(t *testing.T) {
	in := diagTestInput()
	// 故意把凭据塞进会展示的字段，验证脱敏兜底。
	in.UserAgent = "UA proxy-pass-secret proxy-user-secret"
	text := formatDiagnostic(in, buildDiagItems(in), time.Now())
	for _, secret := range []string{"proxy-pass-secret", "proxy-user-secret"} {
		if strings.Contains(text, secret) {
			t.Fatalf("诊断文本含凭据 %q:\n%s", secret, text)
		}
	}
	if !strings.Contains(text, "***") {
		t.Fatalf("脱敏后应出现 ***:\n%s", text)
	}
	// 代理只展示类型/host:port/带认证。
	if !strings.Contains(text, "HTTP 127.0.0.1:7897（带认证）") {
		t.Fatalf("代理摘要缺失:\n%s", text)
	}
}

// 逐项齐全：WebView2/UA/代理/下载/托盘/单实例/版本/平台。
func TestBuildDiagItemsComplete(t *testing.T) {
	items := buildDiagItems(diagTestInput())
	labels := map[string]diagItem{}
	for _, it := range items {
		labels[it.Label] = it
	}
	for _, want := range []string{"PagePack 版本", "平台", "运行模式", "WebView2 Runtime",
		"系统 WebView", "User-Agent", "代理配置", "代理生效", "下载目录",
		"下载目录可写", "下载记录", "托盘", "单实例"} {
		if _, ok := labels[want]; !ok {
			t.Fatalf("缺自检项 %q，现有 %v", want, labels)
		}
	}
	// 非 Windows 无 WebView2 版本时必须标未验证，不冒充通过。
	if runtime.GOOS != "windows" && labels["WebView2 Runtime"].State != diagUnknown {
		t.Fatalf("非 Windows WebView2 应标未验证，实际 %v", labels["WebView2 Runtime"])
	}
}

// 有版本号时正常展示；Windows 读不到标注意而非正常。
func TestWebView2VersionItemStates(t *testing.T) {
	in := diagTestInput()
	in.WebView2Version = "131.0.2903.112"
	for _, it := range buildDiagItems(in) {
		if it.Label == "WebView2 Runtime" {
			if it.Value != "131.0.2903.112" || it.State != diagOK {
				t.Fatalf("有版本应正常展示，实际 %+v", it)
			}
		}
	}
}

func TestProbeDownloadsWritable(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Downloads")
	msg, state := probeDownloadsWritable(dir)
	if state != diagOK {
		t.Fatalf("临时目录应可写：%s %v", msg, state)
	}
	// 探测不留残留文件。
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("探测后应无残留：%v %v", entries, err)
	}
	if _, state := probeDownloadsWritable(""); state != diagBad {
		t.Fatalf("空目录应标异常，实际 %v", state)
	}
}

func TestDownloadRecordsSummary(t *testing.T) {
	if _, state := downloadRecordsSummary(nil); state != diagUnknown {
		t.Fatalf("无记录应标未验证，实际 %v", state)
	}
	msg, state := downloadRecordsSummary([]downloadRecord{
		{Name: "a.pdf", Status: downloadDone},
		{Name: "b.zip", Status: downloadFailed, Err: "断开"},
	})
	if state != diagOK || !strings.Contains(msg, "2 条") || !strings.Contains(msg, "a.pdf") {
		t.Fatalf("汇总不对：%s %v", msg, state)
	}
}

func TestProxyInjectedState(t *testing.T) {
	if _, state := proxyInjectedState(ProxyConfig{Type: ProxyDirect}, true); state != diagOK {
		t.Fatalf("直连应正常，实际 %v", state)
	}
	p := ProxyConfig{Type: ProxyHTTP, Host: "127.0.0.1", Port: 7897}
	// 构建器不注入：未验证，不冒充生效。
	if _, state := proxyInjectedState(p, false); state != diagUnknown {
		t.Fatalf("构建器代理注入应标未验证，实际 %v", state)
	}
	// 打包应用：注入后回读环境核对（非 Windows/macOS 平台差异，
	// 只断言不误报正常或与环境一致）。
	applyProxyEnv(p)
	defer applyProxyEnv(ProxyConfig{Type: ProxyDirect})
	msg, state := proxyInjectedState(p, true)
	switch runtime.GOOS {
	case "windows", "linux":
		if state != diagOK {
			t.Fatalf("注入后应检测到：%s %v", msg, state)
		}
	default:
		if state != diagUnknown {
			t.Fatalf("当前平台应标未验证：%s %v", msg, state)
		}
	}
}

func TestDiagPanelBoundsClamped(t *testing.T) {
	work := mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}
	got := diagPanelBounds(mygo.Rectangle{X: 100, Y: 50, Width: 1200, Height: 800}, work)
	if got.X != 100+1200-diagPanelWidth-12 || got.Y != 96 {
		t.Fatalf("锚定不对：%+v", got)
	}
	got = diagPanelBounds(mygo.Rectangle{X: 1500, Y: 700, Width: 420, Height: 340}, work)
	if got.X+got.Width > work.Width-8 || got.Y+got.Height > work.Height-8 {
		t.Fatalf("应夹回工作区：%+v", got)
	}
}
