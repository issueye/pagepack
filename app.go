package main

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"net/url"
	"strings"

	kit "github.com/Cyenoch/mygoui/uiarc"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// defaultIconPNG 生成默认图标（陶土圆角方块），无自定义图标时
// 用于窗口/托盘。exe 文件图标是构建时资源，尾部配置改不了，
// 见 README 限制。
func defaultIconPNG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	c := color.RGBA{0xc0, 0x56, 0x2f, 0xff}
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func sessionName(cfg AppConfig) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(cfg.Name + "|" + cfg.URL))
	return fmt.Sprintf("pagepack-%08x", h.Sum32())
}

type appState struct {
	cfg     AppConfig
	win     *mygo.Window
	wv      *mygo.WebView
	address *ui.Signal[string]
	status  *ui.Signal[string]
}

// proxyAuthMatches 判断认证请求是否来自配置的 HTTP 代理：
// 主机与端口都匹配才应答，避免同主机名其它端口的服务骗走凭据。
func proxyAuthMatches(p ProxyConfig, req mygo.AuthRequest) bool {
	return p.Type == ProxyHTTP && p.Username != "" &&
		strings.EqualFold(req.Host, strings.TrimSpace(p.Host)) && req.Port == p.Port
}

// permissionAllowed 只放行起始站点及其子域在 https 下申请的
// 相机/麦克风；定位、通知等不自动放行，http 来源不放行。
func permissionAllowed(homeHost string, req mygo.PermissionRequest) bool {
	if homeHost == "" || len(req.Permissions) == 0 {
		return false
	}
	for _, perm := range req.Permissions {
		if perm != mygo.PermissionCamera && perm != mygo.PermissionMicrophone {
			return false
		}
	}
	u, err := url.Parse(req.Origin)
	if err != nil || u.Scheme != "https" {
		return false
	}
	return u.Hostname() == homeHost || strings.HasSuffix(u.Hostname(), "."+homeHost)
}

func runApp(cfg AppConfig) {
	// 单实例锁按应用名区分：用应用名+URL 哈希命名，避免不同目录下
	// 同名的打包应用互相挡住（与会话隔离同一标识）。
	mygo.App.SetName(sessionName(cfg))
	st := &appState{cfg: cfg,
		address: ui.NewSignal(cfg.URL),
		status:  ui.NewSignal("代理：" + cfg.Proxy.summary())}
	if cfg.SingleInstance {
		// 第二次启动时唤醒已有窗口（可能缩在托盘里）。
		mygo.App.OnSecondInstance(func([]string, string) {
			if st.win != nil {
				st.win.Show()
				st.win.Focus()
			}
		})
		if !mygo.App.RequestSingleInstanceLock() {
			return // 已有实例在运行，命令行已转交它
		}
	}
	applyProxyEnv(cfg.Proxy)
	appearance := kit.NewAppearance(false, kit.Neutral)
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: cfg.Name, Width: cfg.Width, Height: cfg.Height,
			MinWidth: 480, MinHeight: 360,
			Content: ui.View(func() { st.view(appearance) }),
		})
		st.win = win
		icon := cfg.IconPNG
		if len(icon) == 0 {
			icon = defaultIconPNG()
		}
		_ = win.SetIcon(icon)
		st.setupWebView(win)
		// 只有托盘创建成功才拦截关窗最小化；托盘失败时关窗即退出，
		// 否则窗口隐藏后没有入口唤回，只能杀进程。
		if cfg.Tray && st.setupTray(icon) {
			win.OnClose(func(e *mygo.CloseEvent) {
				e.PreventDefault()
				win.Hide()
			})
		}
	})
	_ = mygo.App.Run()
}

// setupTray 创建托盘，成功返回 true；失败返回 false，调用方
// 不得拦截关窗（关窗即退出）。
func (st *appState) setupTray(icon []byte) bool {
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "打开 " + st.cfg.Name, Click: func(*mygo.MenuItem, *mygo.Window) {
			st.win.Show()
			st.win.Focus()
		}},
		{Label: "刷新", Click: func(*mygo.MenuItem, *mygo.Window) {
			if st.wv != nil {
				st.wv.Page().Reload()
			}
		}},
		mygo.Separator(),
		{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
	tray, err := mygo.NewTray(mygo.TrayOptions{Icon: icon, ToolTip: st.cfg.Name, Menu: menu})
	if err != nil {
		// 托盘不可用（如无 StatusNotifier 的 Linux）降级：
		// 关窗即退出，不困住用户。
		st.status.Set("托盘不可用，关窗将退出：" + err.Error())
		return false
	}
	tray.OnClick(func() { st.win.Show(); st.win.Focus() })
	return true
}

func (st *appState) setupWebView(win *mygo.Window) {
	if !mygo.WebViewAvailable() {
		st.status.Set("系统 WebView 不可用（Windows 需 WebView2 Runtime）")
		return
	}
	wv, err := win.NewWebView(mygo.WebViewOptions{
		URL: st.cfg.URL,
		Page: mygo.PageOptions{
			Untrusted:       true,
			Session:         mygo.NewSession(sessionName(st.cfg)),
			SwipeNavigation: true,
			UserAgent:       st.cfg.UserAgent,
		},
	})
	if err != nil {
		st.status.Set("创建 WebView 失败：" + err.Error())
		return
	}
	st.wv = wv
	page := wv.Page()
	registerDownloads(page, func(msg string) { st.status.Set(msg) })
	// HTTP 代理认证应答 407（Windows 上 IsProxy 恒 false，靠主机+端口匹配）。
	page.SetAuthHandler(func(req mygo.AuthRequest) mygo.AuthResponse {
		p := st.cfg.Proxy
		if proxyAuthMatches(p, req) {
			return mygo.AuthResponse{Username: p.Username, Password: p.Password}
		}
		return mygo.AuthResponse{}
	})
	// 弹窗/OAuth 跳转同窗打开，保留会话与代理。
	page.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		if u, err := url.Parse(req.URL); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			st.address.Set(req.URL)
			_ = page.LoadURL(req.URL)
		}
		return nil
	})
	// 相机/麦克风只放行起始站点及其子域的 https 来源；
	// 定位/通知等不自动放行。
	homeHost := ""
	if u, err := url.Parse(st.cfg.URL); err == nil {
		homeHost = u.Hostname()
	}
	page.SetPermissionHandler(func(req mygo.PermissionRequest) bool {
		return permissionAllowed(homeHost, req)
	})
	page.OnDidNavigate(func(u string) { st.address.Set(u) })
	page.OnDidFinishLoad(func() {
		st.status.Set("已加载｜代理：" + st.cfg.Proxy.summary())
	})
	page.OnDidFailLoad(func(e *mygo.LoadError) {
		// 代理失败明示，不静默直连重试。
		st.status.Set(fmt.Sprintf("加载失败（%d）：%s（代理：%s，不会自动直连）",
			e.Code, e.Description, st.cfg.Proxy.summary()))
	})
}

func (st *appState) view(appearance *kit.Appearance) {
	kit.KitProvider(appearance, func() {
		ui.Column().Style(s.Grow(1)).Children(func() {
			if st.cfg.ShowAddressBar {
				ui.Row().Style(s.Padding(8), s.Gap(6), s.Align(s.Center)).Children(func() {
					kit.Button("后退", kit.ButtonOptions{Variant: kit.Ghost, Size: kit.Small}).
						OnClick(func() {
							if st.wv != nil {
								st.wv.Page().GoBack()
							}
						})
					kit.Button("前进", kit.ButtonOptions{Variant: kit.Ghost, Size: kit.Small}).
						OnClick(func() {
							if st.wv != nil {
								st.wv.Page().GoForward()
							}
						})
					kit.Button("刷新", kit.ButtonOptions{Variant: kit.Ghost, Size: kit.Small}).
						OnClick(func() {
							if st.wv != nil {
								st.wv.Page().Reload()
							}
						})
					kit.TextInput(st.address, kit.InputOptions{Label: "地址", Placeholder: "https://…"})
					kit.Button("前往", kit.ButtonOptions{Size: kit.Small}).OnClick(func() {
						u, err := normalizeURL(st.address.Peek())
						if err != nil {
							st.status.Set(err.Error())
							return
						}
						st.address.Set(u)
						if st.wv != nil {
							_ = st.wv.Page().LoadURL(u)
						}
					})
				})
				kit.Separator()
			}
			if st.wv != nil {
				ui.WebView(st.wv).Style(s.Grow(1))
			} else {
				ui.Text(st.status)
			}
			kit.Separator()
			ui.Text(st.status).Style(s.Padding(4, 10), s.FontSize(11))
		})
	})
}
