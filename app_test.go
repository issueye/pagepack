package main

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestProxyAuthMatchesHostAndPort(t *testing.T) {
	p := ProxyConfig{Type: ProxyHTTP, Host: "127.0.0.1", Port: 7897, Username: "u", Password: "pw"}
	if !proxyAuthMatches(p, mygo.AuthRequest{Host: "127.0.0.1", Port: 7897}) {
		t.Fatal("主机+端口都匹配应应答")
	}
	if proxyAuthMatches(p, mygo.AuthRequest{Host: "127.0.0.1", Port: 8080}) {
		t.Fatal("同主机不同端口不得给凭据")
	}
	if proxyAuthMatches(p, mygo.AuthRequest{Host: "example.com", Port: 7897}) {
		t.Fatal("不同主机不得给凭据")
	}
	socks := p
	socks.Type = ProxySOCKS5
	if proxyAuthMatches(socks, mygo.AuthRequest{Host: "127.0.0.1", Port: 7897}) {
		t.Fatal("SOCKS5 不走 HTTP 认证应答")
	}
	noUser := p
	noUser.Username = ""
	if proxyAuthMatches(noUser, mygo.AuthRequest{Host: "127.0.0.1", Port: 7897}) {
		t.Fatal("无用户名不应答")
	}
}

func TestPermissionAllowed(t *testing.T) {
	cam := []mygo.Permission{mygo.PermissionCamera, mygo.PermissionMicrophone}
	if !permissionAllowed("muse.ai", mygo.PermissionRequest{Permissions: cam, Origin: "https://muse.ai"}) {
		t.Fatal("起始站点 https 相机/麦克风应放行")
	}
	if !permissionAllowed("muse.ai", mygo.PermissionRequest{Permissions: cam, Origin: "https://www.muse.ai"}) {
		t.Fatal("子域 https 应放行")
	}
	if permissionAllowed("muse.ai", mygo.PermissionRequest{Permissions: cam, Origin: "http://muse.ai"}) {
		t.Fatal("http 来源不放行")
	}
	if permissionAllowed("muse.ai", mygo.PermissionRequest{
		Permissions: []mygo.Permission{mygo.PermissionGeolocation}, Origin: "https://muse.ai"}) {
		t.Fatal("定位不自动放行")
	}
	if permissionAllowed("muse.ai", mygo.PermissionRequest{
		Permissions: []mygo.Permission{mygo.PermissionCamera, mygo.PermissionNotifications},
		Origin:      "https://muse.ai"}) {
		t.Fatal("混入通知权限不放行")
	}
	if permissionAllowed("muse.ai", mygo.PermissionRequest{Permissions: cam, Origin: "https://evil-muse.ai"}) {
		t.Fatal("仿冒域名不放行")
	}
	if permissionAllowed("", mygo.PermissionRequest{Permissions: cam, Origin: "https://muse.ai"}) {
		t.Fatal("无起始站点不放行")
	}
}

func TestSessionNameDistinguishesApps(t *testing.T) {
	a := sessionName(AppConfig{Name: "Muse", URL: "https://muse.ai"})
	b := sessionName(AppConfig{Name: "Muse", URL: "https://example.com"})
	if a == b {
		t.Fatal("同名不同 URL 的应用标识应不同（单实例锁/会话不串扰）")
	}
}

func TestShouldHideOnClose(t *testing.T) {
	if !shouldHideOnClose(false) {
		t.Fatal("普通关窗应隐藏到托盘")
	}
	if shouldHideOnClose(true) {
		t.Fatal("退出时不得拦截关窗")
	}
}

func TestPopupSchemeAllowed(t *testing.T) {
	for _, u := range []string{
		"https://muse.ai/file", "http://example.com/a.zip",
		"blob:https://muse.ai/9f2c", "data:text/plain;base64,SGVsbG8=",
	} {
		if !popupSchemeAllowed(u) {
			t.Fatalf("应放行弹窗: %s", u)
		}
	}
	for _, u := range []string{"file:///etc/passwd", "javascript:alert(1)", "://bad"} {
		if popupSchemeAllowed(u) {
			t.Fatalf("应拦截弹窗: %s", u)
		}
	}
}

func TestIsPopupPageSkipsFlyoutAndNativeWindows(t *testing.T) {
	// 下载浮窗：原生内容窗口、Page() 为 nil，绝不能注册页面处理器
	// （空指针 panic 是点「下载」卡死退出的根因）。
	if isPopupPage(false, true, false) {
		t.Fatal("Flyout 不应注册页面处理器")
	}
	if isPopupPage(false, false, false) {
		t.Fatal("无 Page 的原生窗口不应注册页面处理器")
	}
	if isPopupPage(true, false, true) {
		t.Fatal("主窗口已单独注册，不应重复")
	}
	if !isPopupPage(false, false, true) {
		t.Fatal("弹窗网页应注册页面处理器")
	}
}

func TestNilPageHandlersDoNotPanic(t *testing.T) {
	st := &appState{}
	st.setupPageHandlers(nil) // 不应 panic
	st.registerDownloads(nil) // 不应 panic
}
