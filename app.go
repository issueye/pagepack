package main

import (
	"fmt"
	"hash/fnv"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/Cyenoch/mygoicons/lucide"
	kit "github.com/Cyenoch/mygoui/uiarc"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/learningdog1/pagepack/assets"
)

// defaultIconPNG 是打包应用未填图标时的默认图标（PagePack
// 字母 P Logo，白底圆角，深色模式下也可见），用于窗口/托盘。
// exe 文件图标是构建时 PE 资源（构建器已嵌入 Logo），尾部配置
// 改不了，见 README 限制。
func defaultIconPNG() []byte { return assets.Logo256PNG }

func sessionName(cfg AppConfig) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(cfg.Name + "|" + cfg.URL))
	return fmt.Sprintf("pagepack-%08x", h.Sum32())
}

type appState struct {
	cfg  AppConfig
	disp *uiDispatcher // 跨线程 UI 更新统一入口（见 dispatcher.go）
	win  *mygo.Window
	wv   *mygo.WebView
	// ready 必须用信号：beta.14 的保留模式视图只运行一次，
	// WebView 在窗口创建后才建好，普通字段 if 判断永远停在
	// 创建前的 nil 分支（打包应用白屏根因）。
	ready   *ui.Signal[bool]
	address *ui.Signal[string]
	status  *ui.Signal[string]
	// downloads 是下载记录（最新在前），顶栏按钮与下载面板共用；
	// dlWin 是下载面板独立窗口（懒创建，见 downloads_panel.go），
	// dlVisible/dlBlurHidAt 只在主线程读写（按钮/失焦/下载回调
	// 都经 dispatcher 或主线程事件到达）。
	downloads   *ui.Signal[[]downloadRecord]
	dlWin       *mygo.Window
	dlVisible   bool
	dlBlurHidAt time.Time
	appearance  *kit.Appearance
	// 自检面板状态（见 selfcheck.go）：托盘/单实例/WebView
	// 真实结果 + 独立面板窗口与最近一次采集清单。
	trayState     string
	trayOK        diagState
	singleState   string
	singleOK      diagState
	webviewState  string
	webviewOK     diagState
	diagWin       *mygo.Window
	diagVisible   bool
	diagBlurHidAt time.Time
	diagItems     *ui.Signal[[]diagItem]
	diagCopied    *ui.Signal[string]
	diagInput     diagInput
}

// logLine 把加载事件追加到 exe 同目录 pagepack-app.log（不含凭据），
// 白屏/失败时可查，不静默。
func (st *appState) logLine(msg string) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(filepath.Dir(exe), "pagepack-app.log"),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), msg)
}

// setStatus 可从任意回调线程调用：日志立即写，信号经
// dispatcher 切回主线程（WebView/下载/托盘事件不保证主线程）。
func (st *appState) setStatus(msg string) {
	st.logLine(msg)
	st.updateUI(func() { st.status.Set(msg) })
}

// appendAppLog 把 panic 与堆栈追加到 pagepack-app.log（不含凭据）。
func appendAppLog(context string, recovered any) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(filepath.Dir(exe), "pagepack-app.log"),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "[%s] %s panic: %v\n%s\n",
		time.Now().Format(time.RFC3339), context, recovered, debug.Stack())
}

// guard 包住主线程事件处理：panic 时写日志+状态栏明示，不静默退出
// （同构建器 P7 兜底）。
func (st *appState) guard(name string, fn func()) func() {
	return func() {
		defer func() {
			if r := recover(); r != nil {
				appendAppLog(name, r)
				st.setStatus(fmt.Sprintf("%s出错（已记录到 pagepack-app.log）：%v", name, r))
			}
		}()
		fn()
	}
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
	defer func() {
		if r := recover(); r != nil {
			appendAppLog("打包应用", r)
			panic(r) // 已留日志，再向上抛，不假装无事
		}
	}()
	// 单实例锁按应用名区分：用应用名+URL 哈希命名，避免不同目录下
	// 同名的打包应用互相挡住（与会话隔离同一标识）。
	mygo.App.SetName(sessionName(cfg))
	records := loadDownloads(downloadsPath())
	if records == nil {
		records = []downloadRecord{} // 空列表也要有空状态，不给信号喂 nil
	}
	st := &appState{cfg: cfg, disp: newUIDispatcher(), ready: ui.NewSignal(false),
		address:   ui.NewSignal(cfg.URL),
		downloads: ui.NewSignalFunc(records, nil),
		diagItems: ui.NewSignalFunc([]diagItem{}, nil), diagCopied: ui.NewSignal(""),
		status: ui.NewSignal("正在加载 " + cfg.URL + "｜代理：" + cfg.Proxy.summary())}
	if cfg.SingleInstance {
		// 第二次启动时唤醒已有窗口（可能缩在托盘里）。
		mygo.App.OnSecondInstance(func([]string, string) {
			st.updateUI(func() {
				if st.win != nil {
					st.win.Show()
					st.win.Focus()
				}
			})
		})
		if !mygo.App.RequestSingleInstanceLock() {
			return // 已有实例在运行，命令行已转交它
		}
		st.singleState, st.singleOK = "已锁定（双击再次启动唤回本窗口）", diagOK
	} else {
		st.singleState, st.singleOK = "未启用（配置关闭，可多开）", diagUnknown
	}
	applyProxyEnv(cfg.Proxy)
	st.logLine("启动 " + cfg.Name + " " + cfg.URL + " 代理：" + cfg.Proxy.summary())
	mygo.App.WhenReady(func() {
		// 深浅色跟随系统（与构建器一致）。
		appearance := kit.NewAppearance(mygo.Theme.IsDark(), kit.Neutral)
		st.appearance = appearance
		mygo.Theme.OnUpdated(func() {
			st.updateUI(func() { appearance.Dark.Set(mygo.Theme.IsDark()) })
		})
		win := mygo.NewWindow(kit.WindowOptions(kit.WindowChrome{
			Title: cfg.Name, Width: cfg.Width, Height: cfg.Height,
			MinWidth: 480, MinHeight: 360, Appearance: appearance,
			Content: ui.View(func() { st.view(appearance) }),
		}))
		st.win = win
		icon := cfg.IconPNG
		trayIcon := cfg.IconPNG
		if len(icon) == 0 {
			icon = defaultIconPNG()
			trayIcon = assets.Logo64PNG
		}
		_ = win.SetIcon(icon)
		_ = mygo.App.Dock.SetIcon(icon)
		st.setupWebView(win)
		// 只有托盘创建成功才拦截关窗最小化；托盘失败时关窗即退出，
		// 否则窗口隐藏后没有入口唤回，只能杀进程。
		if cfg.Tray && st.setupTray(trayIcon) {
			win.OnClose(func(e *mygo.CloseEvent) {
				// 退出（托盘「退出」/系统退出）时 Quitting=true，
				// 绝不能拦截，否则 Quit 被取消、进程退不掉。
				if !shouldHideOnClose(e.Quitting) {
					return
				}
				e.PreventDefault()
				st.hideDownloads() // 主窗缩托盘时面板一并收起
				st.hideDiag()
				win.Hide()
			})
		}
	})
	_ = mygo.App.Run()
	st.disp.close()
}

// shouldHideOnClose：普通关窗隐藏到托盘；应用退出时绝不拦截，
// 否则托盘「退出」会被 OnClose 取消、进程退不掉。
func shouldHideOnClose(quitting bool) bool { return !quitting }

// setupTray 创建托盘，成功返回 true；失败返回 false，调用方
// 不得拦截关窗（关窗即退出）。
func (st *appState) setupTray(icon []byte) bool {
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "打开 " + st.cfg.Name, Click: func(*mygo.MenuItem, *mygo.Window) {
			st.updateUI(func() {
				if st.win != nil {
					st.win.Show()
					st.win.Focus()
				}
			})
		}},
		{Label: "刷新", Click: func(*mygo.MenuItem, *mygo.Window) {
			st.updateUI(func() {
				if st.wv != nil {
					st.wv.Page().Reload()
				}
			})
		}},
		{Label: "一键自检", Click: func(*mygo.MenuItem, *mygo.Window) {
			st.updateUI(func() {
				if st.win != nil {
					st.win.Show()
					st.win.Focus()
				}
				st.showDiag()
			})
		}},
		mygo.Separator(),
		{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
	tray, err := mygo.NewTray(mygo.TrayOptions{Icon: icon, ToolTip: st.cfg.Name, Menu: menu})
	if err != nil {
		// 托盘不可用（如无 StatusNotifier 的 Linux）降级：
		// 关窗即退出，不困住用户。
		st.trayState, st.trayOK = "创建失败，关窗将退出："+err.Error(), diagWarn
		st.setStatus("托盘不可用，关窗将退出：" + err.Error())
		return false
	}
	st.trayState, st.trayOK = "创建成功（关窗最小化到托盘）", diagOK
	tray.OnClick(func() {
		st.updateUI(func() {
			if st.win != nil {
				st.win.Show()
				st.win.Focus()
			}
		})
	})
	return true
}

func (st *appState) setupWebView(win *mygo.Window) {
	if !mygo.WebViewAvailable() {
		st.webviewState, st.webviewOK = "不可用（Windows 需安装 WebView2 Runtime）", diagBad
		st.setStatus("系统 WebView 不可用（Windows 需 WebView2 Runtime）")
		return
	}
	// 先建 WebView 不加载：下载/认证/弹窗等处理器全部注册完
	// 再 LoadURL，避免起始页抢跑触发未注册的事件。
	wv, err := win.NewWebView(mygo.WebViewOptions{
		Page: mygo.PageOptions{
			Untrusted:       true,
			Session:         mygo.NewSession(sessionName(st.cfg)),
			SwipeNavigation: true,
			UserAgent:       st.cfg.UserAgent,
		},
	})
	if err != nil {
		st.webviewState, st.webviewOK = "创建失败："+err.Error(), diagBad
		st.setStatus("创建 WebView 失败：" + err.Error())
		return
	}
	st.webviewState, st.webviewOK = "可用（已创建）", diagOK
	st.wv = wv
	st.ready.Set(true) // 触发保留模式视图把 WebView 放进内容区
	// 弹窗是独立 Window，其 Page 不继承主 WebView 的处理器：
	// 每个新窗口都要注册下载/认证/权限，否则 Untrusted 弹窗页
	// 的下载会被 mygo 直接取消（打包应用下载失效根因之一）。
	mygo.App.OnWindowCreated(func(w *mygo.Window) {
		// 只给弹窗网页注册处理器。下载面板是原生内容独立窗口，
		// Page() 返回 nil，对它注册下载/认证处理器会空指针
		// panic——旧浮层点「下载」卡死退出的根因。
		if isPopupPage(w == win || w == st.dlWin || w == st.diagWin, w.Page() != nil) {
			st.setupPageHandlers(w.Page())
		}
	})
	page := wv.Page()
	st.setupPageHandlers(page)
	page.OnWillNavigate(func(e *mygo.NavigateEvent) {
		st.setStatus("正在加载 " + e.URL + "｜代理：" + st.cfg.Proxy.summary())
	})
	page.OnDidNavigate(func(u string) {
		st.updateUI(func() { st.address.Set(u) })
	})
	page.OnDidFinishLoad(func() {
		st.setStatus("已加载｜代理：" + st.cfg.Proxy.summary())
	})
	page.OnRenderProcessGone(func(reason string) {
		st.setStatus("页面渲染进程退出：" + reason + "（点刷新重试）")
	})
	page.OnDidFailLoad(func(e *mygo.LoadError) {
		// 代理失败明示，不静默直连重试。
		st.setStatus(fmt.Sprintf("加载失败（%d）：%s（代理：%s，不会自动直连）",
			e.Code, e.Description, st.cfg.Proxy.summary()))
	})
	if err := page.LoadURL(st.cfg.URL); err != nil {
		st.setStatus("加载起始页失败：" + err.Error())
	}
}

// popupSchemeAllowed 决定 window.open/target=_blank 是否放行：
// http/https 正常弹窗，blob/data 是页面生成文件下载的常见方式
// （如 Muse 下载生成文件），拒绝会让下载点击毫无反应。
func popupSchemeAllowed(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "http", "https", "blob", "data":
		return true
	}
	return false
}

// isPopupPage 判断新窗口是否需要注册页面处理器：只有弹窗网页
// 需要；主窗口已单独注册，下载面板等原生内容窗口没有 Page。
func isPopupPage(isOwn, hasPage bool) bool {
	return !isOwn && hasPage
}

// setupPageHandlers 给一个页面注册下载/代理认证/权限/弹窗处理。
// 主 WebView 与每个弹窗窗口都要调用：处理器不跨窗口继承。
func (st *appState) setupPageHandlers(page *mygo.Page) {
	if page == nil {
		return // 原生内容窗口（如下载面板）没有网页，不注册
	}
	st.registerDownloads(page)
	// HTTP 代理认证应答 407（Windows 上 IsProxy 恒 false，靠主机+端口匹配）。
	page.SetAuthHandler(func(req mygo.AuthRequest) mygo.AuthResponse {
		p := st.cfg.Proxy
		if proxyAuthMatches(p, req) {
			return mygo.AuthResponse{Username: p.Username, Password: p.Password}
		}
		return mygo.AuthResponse{}
	})
	// 弹窗开真实新窗口（同会话同代理）：下载型 _blank 不再把
	// 主页面导航走，blob/data 下载也不被吞。旧实现同窗 LoadURL
	// 且只放行 http/https，blob 下载点击无反应、_blank 下载会
	// 把当前页冲掉。
	page.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		if !popupSchemeAllowed(req.URL) {
			st.setStatus("已拦截弹窗：" + req.URL)
			return nil
		}
		w, h := req.Width, req.Height
		if w <= 0 || h <= 0 {
			w, h = 1000, 700
		}
		return &mygo.WindowOptions{
			Title:  st.cfg.Name,
			Width:  w,
			Height: h,
			Page: mygo.PageOptions{
				Untrusted:       true,
				SwipeNavigation: true,
				UserAgent:       st.cfg.UserAgent,
			},
		}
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
}

// view 是打包应用界面，沿用构建器的看板风格：浅灰底、白卡片、
// 细边框、胶囊按钮、克制排版。地址栏关闭时只留极简顶栏。
func (st *appState) view(appearance *kit.Appearance) {
	// 注册窗口 Context：挂载前排队的跨线程回调在此重放。
	st.disp.registerContext("app", ui.Current())
	tokens := kit.CurrentTokens()
	host := st.cfg.URL
	if u, err := url.Parse(st.cfg.URL); err == nil && u.Host != "" {
		host = u.Host
	}
	kit.KitProvider(appearance, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1),
			s.Dynamic(func() s.Attr { return s.Background(tokens().Background) })).Children(func() {
			kit.TitleBar(kit.TitleBarOptions{
				MinHeight: 38,
				Leading: func() {
					ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Icon(lucide.Globe()).BaseStyle(s.Size(15)).
							Style(s.TextColor(func() s.Color { return tokens().Foreground })).AccessHidden(true)
						ui.Text(st.cfg.Name).
							BaseStyle(s.FontSize(13.5), s.FontWeight(kit.TypeScale.HeadingWeight), s.SingleLine(true)).
							Style(s.TextColor(func() s.Color { return tokens().Foreground }))
						kit.BadgeWith(host, kit.BadgeOptions{Pill: true})
					})
				},
				Trailing: func() {
					kit.BadgeWith("代理："+st.cfg.Proxy.summary(), kit.BadgeOptions{Pill: true})
					st.diagButton()
					st.downloadsButton()
					kit.Button("刷新", kit.ButtonOptions{
						Variant: kit.Secondary, Size: kit.Small,
						Override: kit.Override{
							Leading: func() { ui.Icon(lucide.RefreshCw()).BaseStyle(s.Size(13)).AccessHidden(true) },
							Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)},
						},
					}).OnClick(func() {
						if st.wv != nil {
							st.wv.Page().Reload()
						}
					})
				},
			})
			if st.cfg.ShowAddressBar {
				ui.Row().Style(s.Padding(6, 12, 0, 12), s.Gap(6), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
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
					ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						kit.TextInput(st.address, kit.InputOptions{Label: "地址", Placeholder: "https://…"})
					})
					kit.Button("前往", kit.ButtonOptions{
						Variant: kit.Primary, Size: kit.Small,
						Override: kit.Override{Style: []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)}},
					}).OnClick(func() {
						u, err := normalizeURL(st.address.Peek())
						if err != nil {
							st.setStatus(err.Error())
							return
						}
						st.address.Set(u)
						if st.wv != nil {
							_ = st.wv.Page().LoadURL(u)
						}
					})
				})
			}
			// 内容区白卡片：WebView 填满，圆角裁切。
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill),
				s.Padding(8, 12, 12, 12)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Radius(12),
					s.BorderWidth(1),
					s.Dynamic(func() s.Attr {
						t := tokens()
						return s.Of(s.Background(t.Surface), s.BorderColor(t.Border))
					})).Children(func() {
					ui.Show(st.ready, func() {
						ui.WebView(st.wv).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Radius(12))
					}, func() {
						ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center),
							s.Padding(24), s.Gap(8)).Children(func() {
							ui.Text(st.status).BaseStyle(s.FontSize(13)).
								Style(s.TextColor(func() s.Color { return tokens().TextSecondary }))
						})
					})
				})
			})
			kit.StatusBar("状态", func() {
				ui.Text(st.status).BaseStyle(s.FontSize(11.5), s.SingleLine(true), s.MinWidth(0))
			})
		})
	})
}
