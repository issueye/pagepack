package main

import (
	"fmt"
	"hash/fnv"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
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

// accountTab 是一个已打开账号的运行时标签：独立 WebView +
// 独立命名 Session。没点开的账号没有 accountTab（懒创建），
// 收起标签销毁 WebView 释放内存、Session 数据保留。
type accountTab struct {
	id      string
	wv      *mygo.WebView
	session *mygo.Session
}

// accountView 是标签栏的视图模型：账号快照 + 是否活跃，
// 活跃切换靠换切片触发 ui.For 重做对应行（保留模式视图
// 只运行一次，动态列表必须信号驱动）。
type accountView struct {
	account
	Active bool
}

type appState struct {
	cfg  AppConfig
	disp *uiDispatcher // 跨线程 UI 更新统一入口（见 dispatcher.go）
	win  *mygo.Window
	// book 是账号清单（单账号模式为默认主账号、不落盘）；
	// tabs 是已创建 WebView 的标签，按账号 ID 索引。
	book     accountBook
	bookPath string // 空 = 单账号模式不持久化清单
	tabs     map[string]*accountTab
	// ready 必须用信号：beta.14 的保留模式视图只运行一次，
	// WebView 在窗口创建后才建好，普通字段 if 判断永远停在
	// 创建前的 nil 分支（打包应用白屏根因）。
	ready   *ui.Signal[bool]
	address *ui.Signal[string]
	status  *ui.Signal[string]
	// 标签栏信号：打开/已收起列表、活跃 ID、内联面板
	// （"" / closed / manage / delete）与改名输入。
	openTabs   *ui.Signal[[]accountView]
	closedTabs *ui.Signal[[]account]
	activeID   *ui.Signal[string]
	panel      *ui.Signal[string]
	deleteID   *ui.Signal[string]
	rename     *ui.Signal[string]
	// langMode 是界面语言模式选择（保存值或配置值），
	// langOpen 控制顶栏下语言内联行展开。
	langMode *ui.Signal[string]
	langOpen *ui.Signal[bool]
	// popupQueue 是等待 OnWindowCreated 的弹窗所属账号 ID 队列：
	// mygo 同步调用 SetWindowOpenHandler 后立即建窗并触发
	// OnWindowCreated，handler 里入队、建窗回调里出队，顺序
	// 严格对应；弹窗 Session 由 mygo 强制继承 opener，队列
	// 只为给弹窗注册对账号的下载/认证/权限处理器。
	popupMu    sync.Mutex
	popupQueue []string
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
				st.setStatus(trf("%s出错（已记录到 pagepack-app.log）：%v", name, r))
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
			appendAppLog(tr("打包应用"), r)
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
	// 多账号模式读账号清单（损坏回退单个主账号并明示，不崩、
	// 不覆盖原文件）；单账号模式用默认主账号且不落盘，界面与
	// 行为与历史版本完全一致（起始地址恒为 cfg.URL）。
	book := defaultAccountBook()
	bookPath := ""
	var bookErr error
	if cfg.MultiAccount {
		bookPath = accountsPath(cfg)
		book, bookErr = loadAccountBook(bookPath)
	}
	startURL := cfg.URL
	if cfg.MultiAccount {
		if a := book.accountByID(book.ActiveID); a != nil && a.LastURL != "" {
			startURL = a.LastURL
		}
	}
	st := &appState{cfg: cfg, disp: newUIDispatcher(), ready: ui.NewSignal(false),
		book: book, bookPath: bookPath, tabs: map[string]*accountTab{},
		address:    ui.NewSignal(startURL),
		openTabs:   ui.NewSignalFunc([]accountView{}, nil),
		closedTabs: ui.NewSignalFunc([]account{}, nil),
		activeID:   ui.NewSignal(book.ActiveID),
		panel:      ui.NewSignal(""), deleteID: ui.NewSignal(""),
		rename:    ui.NewSignal(""),
		langMode:  ui.NewSignal(appLangModeOrConfig(cfg)),
		langOpen:  ui.NewSignal(false),
		downloads: ui.NewSignalFunc(records, nil),
		diagItems: ui.NewSignalFunc([]diagItem{}, nil), diagCopied: ui.NewSignal(""),
		status: ui.NewSignal(trf("正在加载 %s｜代理：%s", startURL, cfg.Proxy.summary()))}
	st.refreshAccounts()
	if bookErr != nil {
		st.logLine(trf("账号清单损坏，已回退为单个账号（原文件保留未覆盖）：%s", bookErr.Error()))
		st.setStatus(trf("账号清单损坏，已回退为单个账号（原文件保留未覆盖）：%s", bookErr.Error()))
	}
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
		st.singleState, st.singleOK = tr("已锁定（双击再次启动唤回本窗口）"), diagOK
	} else {
		st.singleState, st.singleOK = tr("未启用（配置关闭，可多开）"), diagUnknown
	}
	applyProxyEnv(cfg.Proxy)
	st.logLine(trf("启动 %s %s 代理：%s", cfg.Name, cfg.URL, cfg.Proxy.summary()))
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
		{Label: trf("打开 %s", st.cfg.Name), Click: func(*mygo.MenuItem, *mygo.Window) {
			st.updateUI(func() {
				if st.win != nil {
					st.win.Show()
					st.win.Focus()
				}
			})
		}},
		{Label: tr("刷新"), Click: func(*mygo.MenuItem, *mygo.Window) {
			st.updateUI(func() {
				if tab := st.activeTab(); tab != nil && tab.wv != nil {
					tab.wv.Page().Reload()
				}
			})
		}},
		{Label: tr("一键自检"), Click: func(*mygo.MenuItem, *mygo.Window) {
			st.updateUI(func() {
				if st.win != nil {
					st.win.Show()
					st.win.Focus()
				}
				st.showDiag()
			})
		}},
		mygo.Separator(),
		{Label: tr("退出"), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
	tray, err := mygo.NewTray(mygo.TrayOptions{Icon: icon, ToolTip: st.cfg.Name, Menu: menu})
	if err != nil {
		// 托盘不可用（如无 StatusNotifier 的 Linux）降级：
		// 关窗即退出，不困住用户。
		st.trayState, st.trayOK = trf("创建失败，关窗将退出：%s", err.Error()), diagWarn
		st.setStatus(trf("托盘不可用，关窗将退出：%s", err.Error()))
		return false
	}
	st.trayState, st.trayOK = tr("创建成功（关窗最小化到托盘）"), diagOK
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
		st.webviewState, st.webviewOK = tr("不可用（Windows 需安装 WebView2 Runtime）"), diagBad
		st.setStatus(tr("系统 WebView 不可用（Windows 需 WebView2 Runtime）"))
		return
	}
	// 弹窗是独立 Window，其 Page 不继承主 WebView 的处理器：
	// 每个新窗口都要注册下载/认证/权限，否则 Untrusted 弹窗页
	// 的下载会被 mygo 直接取消（打包应用下载失效根因之一）。
	// 所属账号从 popupQueue 出队确定（见 appState 注释）。
	mygo.App.OnWindowCreated(func(w *mygo.Window) {
		// 只给弹窗网页注册处理器。下载面板是原生内容独立窗口，
		// Page() 返回 nil，对它注册下载/认证处理器会空指针
		// panic——旧浮层点「下载」卡死退出的根因。
		if isPopupPage(w == win || w == st.dlWin || w == st.diagWin, w.Page() != nil) {
			st.setupPageHandlers(w.Page(), st.popupTab())
		}
	})
	if _, err := st.ensureTab(st.book.ActiveID); err != nil {
		st.webviewState, st.webviewOK = trf("创建失败：%s", err.Error()), diagBad
		st.setStatus(trf("创建账号标签失败：%s", err.Error()))
		return
	}
	st.webviewState, st.webviewOK = tr("可用（已创建）"), diagOK
	st.ready.Set(true) // 触发保留模式视图把 WebView 放进内容区
	st.refreshAccounts()
}

// activeTab 返回活跃账号的运行时标签，未创建返回 nil。
func (st *appState) activeTab() *accountTab {
	return st.tabs[st.book.ActiveID]
}

// refreshAccounts 把清单快照推给标签栏信号，并同步自检的
// WebView 文案（多账号时报已打开标签数）。主线程调用。
func (st *appState) refreshAccounts() {
	open := []accountView{}
	for _, a := range st.book.openAccounts() {
		open = append(open, accountView{account: a, Active: a.ID == st.book.ActiveID})
	}
	closed := st.book.closedAccounts()
	if closed == nil {
		closed = []account{}
	}
	st.openTabs.Set(open)
	st.closedTabs.Set(closed)
	st.activeID.Set(st.book.ActiveID)
	if st.cfg.MultiAccount && st.webviewOK == diagOK {
		st.webviewState = trf("可用（已打开 %d 个账号标签）", len(st.tabs))
	}
}

// persistBook 落盘账号清单；单账号模式不落盘。失败明示。
func (st *appState) persistBook() {
	if st.bookPath == "" {
		return
	}
	if err := saveAccountBook(st.bookPath, st.book); err != nil {
		st.logLine(trf("账号清单保存失败：%s", err.Error()))
		st.setStatus(trf("账号清单保存失败：%s", err.Error()))
	}
}

// ensureTab 懒创建账号标签的 WebView：独立命名 Session、
// 处理器按账号注册、加载其 LastURL（无则起始 URL；单账号
// 模式恒起始 URL）。已创建直接返回，切换不重载。主线程调用。
func (st *appState) ensureTab(id string) (*accountTab, error) {
	if tab := st.tabs[id]; tab != nil && tab.wv != nil {
		return tab, nil
	}
	acc := st.book.accountByID(id)
	if acc == nil {
		return nil, fmt.Errorf("account %q not found", id)
	}
	if st.win == nil {
		return nil, fmt.Errorf("window not ready")
	}
	session := mygo.NewSession(accountSessionName(st.cfg, *acc))
	// 先建 WebView 不加载：下载/认证/弹窗等处理器全部注册完
	// 再 LoadURL，避免起始页抢跑触发未注册的事件。
	wv, err := st.win.NewWebView(mygo.WebViewOptions{
		Page: mygo.PageOptions{
			Untrusted:       true,
			Session:         session,
			SwipeNavigation: true,
			UserAgent:       st.cfg.UserAgent,
		},
	})
	if err != nil {
		return nil, err
	}
	tab := &accountTab{id: id, wv: wv, session: session}
	st.tabs[id] = tab
	page := wv.Page()
	st.setupPageHandlers(page, tab)
	// 导航事件按账号归属：后台标签只更新其 LastURL 落盘，
	// 不抢地址栏/状态栏；活跃标签才更新界面。
	page.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if st.book.ActiveID == id {
			st.setStatus(trf("正在加载 %s｜代理：%s", e.URL, st.cfg.Proxy.summary()))
		}
	})
	page.OnDidNavigate(func(u string) {
		st.updateUI(func() {
			if a := st.book.accountByID(id); a != nil && a.LastURL != u {
				a.LastURL = u
				st.persistBook()
			}
			if st.book.ActiveID == id {
				st.address.Set(u)
			}
		})
	})
	page.OnDidFinishLoad(func() {
		if st.book.ActiveID == id {
			st.setStatus(trf("已加载｜代理：%s", st.cfg.Proxy.summary()))
		}
	})
	page.OnRenderProcessGone(func(reason string) {
		if st.book.ActiveID == id {
			st.setStatus(trf("页面渲染进程退出：%s（点刷新重试）", reason))
		} else {
			st.logLine(trf("后台标签渲染进程退出（%s）：%s", id, reason))
		}
	})
	page.OnDidFailLoad(func(e *mygo.LoadError) {
		// 代理失败明示，不静默直连重试。
		msg := trf("加载失败（%d）：%s（代理：%s，不会自动直连）",
			e.Code, e.Description, st.cfg.Proxy.summary())
		if st.book.ActiveID == id {
			st.setStatus(msg)
		} else {
			st.logLine(trf("后台标签：%s", msg))
		}
	})
	start := st.cfg.URL
	if st.cfg.MultiAccount && acc.LastURL != "" {
		start = acc.LastURL
	}
	if err := page.LoadURL(start); err != nil {
		st.setStatus(trf("加载起始页失败：%s", err.Error()))
	}
	return tab, nil
}

// activateAccount 切到指定账号（懒创建其 WebView），更新
// 地址栏与状态栏。主线程调用。
func (st *appState) activateAccount(id string) {
	acc := st.book.accountByID(id)
	if acc == nil {
		return
	}
	if _, err := st.ensureTab(id); err != nil {
		st.setStatus(trf("创建账号标签失败：%s", err.Error()))
		return
	}
	st.book.ActiveID = id
	st.panel.Set("")
	url := st.cfg.URL
	if acc.LastURL != "" {
		url = acc.LastURL
	}
	st.address.Set(url)
	st.refreshAccounts()
	st.persistBook()
	if st.cfg.MultiAccount {
		st.setStatus(trf("当前账号：%s｜代理：%s", acc.Name, st.cfg.Proxy.summary()))
	}
	if tab := st.activeTab(); tab != nil && tab.wv != nil {
		tab.wv.Focus()
	}
}

// newAccount 新建账号标签并切过去登录。
func (st *appState) newAccount() {
	id, err := newAccountID()
	if err != nil {
		st.setStatus(trf("创建账号标签失败：%s", err.Error()))
		return
	}
	acc := st.book.addAccount(id)
	if _, err := st.ensureTab(id); err != nil {
		st.book.removeAccount(id)
		st.refreshAccounts()
		st.setStatus(trf("创建账号标签失败：%s", err.Error()))
		return
	}
	st.panel.Set("")
	st.address.Set(st.cfg.URL)
	st.refreshAccounts()
	st.persistBook()
	st.setStatus(trf("已新建账号「%s」，请在新标签里登录", acc.Name))
	if tab := st.activeTab(); tab != nil && tab.wv != nil {
		tab.wv.Focus()
	}
}

// closeAccountTab 收起标签：销毁 WebView 释放内存，数据保留，
// 可从已收起列表重新打开。至少保留一个打开的标签。
func (st *appState) closeAccountTab(id string) {
	acc := st.book.accountByID(id)
	if acc == nil {
		return
	}
	name := acc.Name
	if !st.book.closeAccount(id) {
		st.setStatus(tr("至少保留一个打开的标签"))
		return
	}
	if tab := st.tabs[id]; tab != nil {
		tab.wv.Destroy()
		delete(st.tabs, id)
	}
	st.panel.Set("")
	st.activateAccount(st.book.ActiveID)
	st.refreshAccounts()
	st.persistBook()
	st.setStatus(trf("已收起「%s」，数据保留，可从已收起列表重新打开", name))
}

// reopenAccountTab 重新打开已收起账号。
func (st *appState) reopenAccountTab(id string) {
	if !st.book.reopenAccount(id) {
		return
	}
	st.activateAccount(id)
}

// deleteAccountData 删除账号全部数据：销毁其 WebView、对该
// Session ClearData(SiteDataAll)、移除账号并切相邻标签。
// 删掉最后一个账号回到新建的主账号（Session 已清空）。
func (st *appState) deleteAccountData(id string) {
	acc := st.book.accountByID(id)
	if acc == nil {
		return
	}
	name := acc.Name
	session := mygo.NewSession(accountSessionName(st.cfg, *acc))
	if tab := st.tabs[id]; tab != nil {
		tab.wv.Destroy()
		delete(st.tabs, id)
	}
	if err := session.ClearData(mygo.SiteDataAll); err != nil {
		// 清除失败保留账号；其 WebView 已销毁，若是活跃标签
		// 立即重建，避免内容区留着已销毁的页面槽位。
		st.setStatus(trf("清除账号数据失败：%s", err.Error()))
		if st.book.ActiveID == id {
			_, _ = st.ensureTab(id)
		}
		st.refreshAccounts()
		return
	}
	st.book.removeAccount(id)
	st.panel.Set("")
	st.deleteID.Set("")
	st.activateAccount(st.book.ActiveID)
	st.refreshAccounts()
	st.persistBook()
	st.setStatus(trf("已删除账号「%s」的数据", name))
}

// saveRename 保存内联改名（空名拒绝）。
func (st *appState) saveRename() {
	name := strings.TrimSpace(st.rename.Peek())
	if name == "" {
		st.setStatus(tr("账号名不能为空"))
		return
	}
	if acc := st.book.accountByID(st.book.ActiveID); acc != nil {
		acc.Name = name
	}
	st.panel.Set("")
	st.refreshAccounts()
	st.persistBook()
}

// cycleColor 循环切换活跃账号标签颜色。
func (st *appState) cycleColor() {
	st.book.cycleAccountColor(st.book.ActiveID)
	st.refreshAccounts()
	st.persistBook()
}

// popupTab 出队一个弹窗所属账号的运行时标签；队列为空时
// （不应发生）回退活跃标签并日志明示，避免处理器缺失。
func (st *appState) popupTab() *accountTab {
	st.popupMu.Lock()
	id := ""
	if len(st.popupQueue) > 0 {
		id = st.popupQueue[0]
		st.popupQueue = st.popupQueue[1:]
	}
	st.popupMu.Unlock()
	if tab := st.tabs[id]; tab != nil {
		return tab
	}
	st.logLine(tr("弹窗所属账号未知，处理器按当前账号注册"))
	return st.activeTab()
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

// popupWindowOptions 构造弹窗窗口选项：显式传所属标签的
// Session（mygo 实际还会强制继承 opener 的 Session，双保险
// 且意图自明），UA 与主标签一致。
func (st *appState) popupWindowOptions(tab *accountTab, req mygo.WindowOpenRequest) *mygo.WindowOptions {
	w, h := req.Width, req.Height
	if w <= 0 || h <= 0 {
		w, h = 1000, 700
	}
	opts := &mygo.WindowOptions{
		Title:  st.cfg.Name,
		Width:  w,
		Height: h,
		Page: mygo.PageOptions{
			Untrusted:       true,
			SwipeNavigation: true,
			UserAgent:       st.cfg.UserAgent,
		},
	}
	if tab != nil {
		opts.Page.Session = tab.session
	}
	return opts
}

// setupPageHandlers 给一个页面注册下载/代理认证/权限/弹窗处理，
// 全部按所属账号标签归属（下载打账号标、弹窗继承该账号
// Session）。主标签与每个弹窗窗口都要调用：处理器不跨窗口继承。
func (st *appState) setupPageHandlers(page *mygo.Page, tab *accountTab) {
	if page == nil {
		return // 原生内容窗口（如下载面板）没有网页，不注册
	}
	st.registerDownloads(page, tab)
	// HTTP 代理认证应答 407（Windows 上 IsProxy 恒 false，靠主机+端口匹配）。
	page.SetAuthHandler(func(req mygo.AuthRequest) mygo.AuthResponse {
		p := st.cfg.Proxy
		if proxyAuthMatches(p, req) {
			return mygo.AuthResponse{Username: p.Username, Password: p.Password}
		}
		return mygo.AuthResponse{}
	})
	// 弹窗开真实新窗口（同账号 Session、同代理）：下载型
	// _blank 不再把主页面导航走，blob/data 下载也不被吞。
	// 入队所属账号，OnWindowCreated 出队给弹窗注册处理器；
	// mygo 同步建窗，队列顺序与弹窗一一对应。
	page.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		if !popupSchemeAllowed(req.URL) {
			st.setStatus(trf("已拦截弹窗：%s", req.URL))
			return nil
		}
		if tab != nil {
			st.popupMu.Lock()
			st.popupQueue = append(st.popupQueue, tab.id)
			st.popupMu.Unlock()
		}
		return st.popupWindowOptions(tab, req)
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

// accountAvatar 是标签色点头像：色板底 + 名称首字。
func accountAvatar(a account) {
	ui.Column().BaseStyle(s.Size(18), s.Radius(999), s.Align(s.Center),
		s.Justify(s.Center), s.NoShrink(true)).
		Style(s.Background(s.Hex(a.Color))).Children(func() {
		initial := "?"
		if r := []rune(strings.TrimSpace(a.Name)); len(r) > 0 {
			initial = string(r[0])
		}
		ui.Text(initial).BaseStyle(s.FontSize(10),
			s.FontWeight(kit.TypeScale.LabelWeight), s.SingleLine(true)).
			Style(s.TextColor(s.Hex("#FFFFFF")))
	})
}

// tabBar 是多账号标签栏（标题栏下约 34px）：横向可滚动的
// 标签 + 新建 + 已收起入口。管理/改名/删除确认全部内联展开
// 在标签栏下方（弹窗深度 0）：窗内浮层菜单会被 WebView 原生
// 子窗口盖住（下载面板改独立窗口的同一根因），不用浮层。
func (st *appState) tabBar() {
	tokens := kit.CurrentTokens()
	ui.Column().Style(s.Width(s.Fill), s.Padding(6, 12, 0, 12), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Width(s.Fill), s.MinWidth(0)).Children(func() {
			kit.ScrollArea(kit.ScrollAreaOptions{
				Label: tr("账号标签"), Orientation: kit.ScrollHorizontal,
				HideScrollbars: true,
				FadeEdges:      true,
				FadeColorFunc:  func() s.Color { return tokens().Background },
				Style:          []s.Attr{s.Grow(1), s.MinWidth(0), s.Height(30)},
			}, func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.For(st.openTabs, func(v accountView) string { return v.ID },
						func(v accountView) { st.tabItem(v, tokens) })
				})
			})
			kit.Button("", kit.ButtonOptions{
				Variant: kit.Ghost, Size: kit.Small,
				Override: kit.Override{
					Leading: func() { ui.Icon(lucide.Plus()).BaseStyle(s.Size(15)).AccessHidden(true) },
					Style:   []s.Attr{s.MinHeight(28), s.Height(28), s.Width(28), s.Radius(999), s.NoShrink(true)},
				},
			}).Label(tr("新建账号")).OnClick(st.guard(tr("新建账号"), st.newAccount))
			ui.Show(func() bool { return len(st.closedTabs.Get()) > 0 }, func() {
				kit.Button(func() string {
					return trf("已收起的账号（%d）", len(st.closedTabs.Get()))
				}, kit.ButtonOptions{
					Variant: kit.Secondary, Size: kit.Small,
					Override: kit.Override{
						Leading: func() { ui.Icon(lucide.History()).BaseStyle(s.Size(13)).AccessHidden(true) },
						Style:   []s.Attr{s.MinHeight(28), s.Height(28), s.Radius(999), s.NoShrink(true)},
					},
				}).OnClick(st.guard("closed accounts", func() {
					if st.panel.Peek() == "closed" {
						st.panel.Set("")
					} else {
						st.panel.Set("closed")
					}
				}))
			})
		})
		st.tabPanels(tokens)
	})
}

// tabItem 渲染一个打开的标签：色点头像 + 名称（截断），
// 活跃标签带管理（…）与收起（×）按钮。
func (st *appState) tabItem(v accountView, tokens func() kit.Tokens) {
	ui.Row().Style(s.Align(s.Center), s.Gap(2), s.Height(28),
		s.Padding(0, 4, 0, 8), s.Radius(9), s.BorderWidth(1), s.NoShrink(true),
		s.Dynamic(func() s.Attr {
			t := tokens()
			if v.Active {
				return s.Of(s.Background(t.Surface), s.BorderColor(t.Border))
			}
			return s.Of(s.Background(s.Transparent), s.BorderColor(s.Transparent),
				s.Hover(s.Background(t.SurfaceMuted)))
		})).Children(func() {
		ui.ButtonBase().Role(ui.RoleTab).Label(v.Name).
			Checked(func() bool { return v.Active }).
			BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(7),
				s.Height(26), s.Padding(0, 2), s.Radius(7), s.Cursor(s.CursorPointer)).
			OnClick(st.guard(v.Name, func() { st.activateAccount(v.ID) })).
			Children(func() {
				accountAvatar(v.account)
				ui.Text(v.Name).BaseStyle(s.FontSize(12.5),
					s.FontWeight(kit.TypeScale.LabelWeight), s.SingleLine(true),
					s.MaxWidth(110)).
					Style(s.TextColor(func() s.Color {
						if v.Active {
							return tokens().Foreground
						}
						return tokens().TextSecondary
					}))
			})
		if v.Active {
			kit.Button("", kit.ButtonOptions{
				Variant: kit.Ghost, Size: kit.Small,
				Override: kit.Override{
					Leading: func() { ui.Icon(lucide.Ellipsis()).BaseStyle(s.Size(14)).AccessHidden(true) },
					Style:   []s.Attr{s.MinHeight(22), s.Height(22), s.Width(22), s.Radius(999)},
				},
			}).Label(tr("管理当前账号")).OnClick(st.guard(tr("管理当前账号"), func() {
				if st.panel.Peek() == "manage" {
					st.panel.Set("")
					return
				}
				if acc := st.book.accountByID(st.book.ActiveID); acc != nil {
					st.rename.Set(acc.Name)
				}
				st.panel.Set("manage")
			}))
			kit.Button("", kit.ButtonOptions{
				Variant: kit.Ghost, Size: kit.Small,
				Override: kit.Override{
					Leading: func() { ui.Icon(lucide.X()).BaseStyle(s.Size(13)).AccessHidden(true) },
					Style:   []s.Attr{s.MinHeight(22), s.Height(22), s.Width(22), s.Radius(999)},
				},
			}).Label(tr("收起标签（数据保留）")).
				OnClick(st.guard(tr("收起标签（数据保留）"), func() { st.closeAccountTab(v.ID) }))
		}
	})
}

// tabPanels 是标签栏下的内联面板：已收起列表 / 管理（改名、
// 换色、删除入口）/ 删除确认，三者互斥、深度为零弹窗。
func (st *appState) tabPanels(tokens func() kit.Tokens) {
	ui.Show(func() bool { return st.panel.Get() == "closed" }, func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Wrap(true), s.Width(s.Fill)).Children(func() {
			ui.For(st.closedTabs, func(a account) string { return a.ID }, func(a account) {
				ui.Row().Style(s.Align(s.Center), s.Gap(2), s.Height(28),
					s.Padding(0, 4, 0, 8), s.Radius(999), s.BorderWidth(1),
					s.Dynamic(func() s.Attr {
						t := tokens()
						return s.Of(s.Background(t.Surface), s.BorderColor(t.Border))
					})).Children(func() {
					accountAvatar(a)
					ui.Text(a.Name).BaseStyle(s.FontSize(12.5), s.SingleLine(true), s.MaxWidth(110)).
						Style(s.TextColor(func() s.Color { return tokens().Foreground }))
					kit.Button(tr("重新打开"), kit.ButtonOptions{
						Variant: kit.Ghost, Size: kit.Small,
						Override: kit.Override{Style: []s.Attr{s.MinHeight(24), s.Height(24), s.Radius(999)}},
					}).OnClick(st.guard(tr("重新打开"), func() { st.reopenAccountTab(a.ID) }))
					kit.Button("", kit.ButtonOptions{
						Variant: kit.Ghost, Size: kit.Small,
						Override: kit.Override{
							Leading: func() { ui.Icon(lucide.Trash2()).BaseStyle(s.Size(13)).AccessHidden(true) },
							Style:   []s.Attr{s.MinHeight(24), s.Height(24), s.Width(24), s.Radius(999)},
						},
					}).Label(tr("删除账号数据…")).OnClick(st.guard(tr("删除账号数据…"), func() {
						st.deleteID.Set(a.ID)
						st.panel.Set("delete")
					}))
				})
			})
		})
	})
	ui.Show(func() bool { return st.panel.Get() == "manage" }, func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Wrap(true), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(200), s.MinWidth(0)).Children(func() {
				kit.TextInput(st.rename, kit.InputOptions{Label: tr("账号名称")}).
					OnSubmit(st.guard(tr("保存"), st.saveRename))
			})
			kit.Button(tr("保存"), kit.ButtonOptions{
				Variant: kit.Primary, Size: kit.Small,
				Override: kit.Override{Style: []s.Attr{s.MinHeight(28), s.Height(28), s.Radius(999)}},
			}).OnClick(st.guard(tr("保存"), st.saveRename))
			kit.Button(tr("取消"), kit.ButtonOptions{
				Variant: kit.Ghost, Size: kit.Small,
				Override: kit.Override{Style: []s.Attr{s.MinHeight(28), s.Height(28), s.Radius(999)}},
			}).OnClick(st.guard(tr("取消"), func() { st.panel.Set("") }))
			kit.Button(tr("换颜色"), kit.ButtonOptions{
				Variant: kit.Secondary, Size: kit.Small,
				Override: kit.Override{
					Leading: func() { ui.Icon(lucide.Palette()).BaseStyle(s.Size(13)).AccessHidden(true) },
					Style:   []s.Attr{s.MinHeight(28), s.Height(28), s.Radius(999)},
				},
			}).OnClick(st.guard(tr("换颜色"), st.cycleColor))
			ui.Spacer()
			kit.Button(tr("删除账号数据…"), kit.ButtonOptions{
				Variant: kit.Danger, Size: kit.Small,
				Override: kit.Override{
					Leading: func() { ui.Icon(lucide.Trash2()).BaseStyle(s.Size(13)).AccessHidden(true) },
					Style:   []s.Attr{s.MinHeight(28), s.Height(28), s.Radius(999)},
				},
			}).OnClick(st.guard(tr("删除账号数据…"), func() {
				st.deleteID.Set(st.book.ActiveID)
				st.panel.Set("delete")
			}))
		})
	})
	ui.Show(func() bool { return st.panel.Get() == "delete" }, func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(func() string {
					name := ""
					if acc := st.book.accountByID(st.deleteID.Get()); acc != nil {
						name = acc.Name
					}
					return trf("删除「%s」的全部数据？", name)
				}).BaseStyle(s.FontSize(13), s.FontWeight(kit.TypeScale.LabelWeight)).
					Style(s.TextColor(func() s.Color { return tokens().Danger }))
				ui.Text(tr("将清除该账号的 Cookie、登录态与站点数据，不可恢复。")).
					BaseStyle(s.FontSize(11.5)).
					Style(s.TextColor(func() s.Color { return tokens().TextSecondary }))
			})
			kit.Button(tr("删除数据"), kit.ButtonOptions{
				Variant: kit.Danger, Size: kit.Small,
				Override: kit.Override{Style: []s.Attr{s.MinHeight(28), s.Height(28), s.Radius(999)}},
			}).OnClick(st.guard(tr("删除数据"), func() {
				st.deleteAccountData(st.deleteID.Peek())
			}))
			kit.Button(tr("取消"), kit.ButtonOptions{
				Variant: kit.Ghost, Size: kit.Small,
				Override: kit.Override{Style: []s.Attr{s.MinHeight(28), s.Height(28), s.Radius(999)}},
			}).OnClick(st.guard(tr("取消"), func() { st.panel.Set("") }))
		})
	})
}

// appLangModeOrConfig 读应用内保存的语言模式，没保存过或
// 损坏时按打包配置展示（损坏已在 main 记日志）。
func appLangModeOrConfig(cfg AppConfig) string {
	if mode, found, err := loadLangModePrefs(appPrefsPath(cfg)); err == nil && found {
		return mode
	}
	return cfg.languageMode()
}

// setAppLangMode 保存应用内语言选择到 prefs.json。视图与
// 托盘菜单启动时按语言建好，统一重启生效并明示。
func (st *appState) setAppLangMode(mode string) {
	st.langMode.Set(mode)
	if err := saveLangModePrefs(appPrefsPath(st.cfg), mode); err != nil {
		st.setStatus(trf("保存语言选择失败：%s", err.Error()))
		return
	}
	st.setStatus(tr("界面语言已保存，重启应用后生效"))
}

// langButton 是顶栏语言入口（单账号模式同样有）。
func (st *appState) langButton() {
	kit.Button("", kit.ButtonOptions{
		Variant: kit.Ghost, Size: kit.Small,
		Override: kit.Override{
			Leading: func() { ui.Icon(lucide.Languages()).BaseStyle(s.Size(14)).AccessHidden(true) },
			Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Width(30), s.Radius(999)},
		},
	}).Label(tr("选择界面语言，重启后生效")).OnClick(st.guard(tr("选择界面语言，重启后生效"), func() {
		st.langOpen.Set(!st.langOpen.Peek())
	}))
}

// langRow 是语言选择内联行：浮层会被 WebView 原生子窗口
// 盖住，必须内联展开（与账号管理面板同一做法）。
func (st *appState) langRow(tokens func() kit.Tokens) {
	ui.Show(func() bool { return st.langOpen.Get() }, func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true), s.Width(s.Fill),
			s.Padding(6, 12, 0, 12)).Children(func() {
			ui.Text(tr("界面语言")).BaseStyle(s.FontSize(12.5), s.FontWeight(kit.TypeScale.LabelWeight)).
				Style(s.TextColor(func() s.Color { return tokens().Foreground }))
			langModePills(func() string { return st.langMode.Get() }, st.setAppLangMode)
			ui.Text(tr("当前选择下次启动生效；PAGEPACK_LANG 环境变量覆盖优先")).BaseStyle(s.FontSize(11.5)).
				Style(s.TextColor(func() s.Color { return tokens().TextMuted }))
		})
	})
}

// view 是打包应用界面，沿用构建器的看板风格：浅灰底、白卡片、
// 细边框、胶囊按钮、克制排版。地址栏关闭时只留极简顶栏；
// 多账号模式在标题栏下加标签栏。
func (st *appState) view(appearance *kit.Appearance) {
	// 注册窗口 Context：挂载前排队的跨线程回调在此重放。
	st.disp.registerContext("app", ui.Current())
	// Ctrl+Tab / Ctrl+Shift+Tab 循环、Ctrl+1~9 直达打开的标签。
	// ui.Shortcut 只在原生 UI 聚焦时收到键；WebView 聚焦时按键
	// 进页面，mygo 无窗口级按键 API 能拦截（不做假入口，README
	// 与汇报明示）。
	if st.cfg.MultiAccount {
		ui.Shortcut(ui.Ctrl, ui.KeyTab, st.guard("Ctrl+Tab", func() {
			st.activateAccount(st.book.cycleOpenAccountID(1))
		}))
		ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyTab, st.guard("Ctrl+Shift+Tab", func() {
			st.activateAccount(st.book.cycleOpenAccountID(-1))
		}))
		digits := []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5,
			ui.Key6, ui.Key7, ui.Key8, ui.Key9}
		for i, key := range digits {
			n := i + 1
			ui.Shortcut(ui.Ctrl, key, st.guard(tr("Ctrl+数字"), func() {
				if id := st.book.nthOpenAccountID(n); id != "" {
					st.activateAccount(id)
				}
			}))
		}
	}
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
					kit.BadgeWith(trf("代理：%s", st.cfg.Proxy.summary()), kit.BadgeOptions{Pill: true})
					st.langButton()
					st.diagButton()
					st.downloadsButton()
					kit.Button(tr("刷新"), kit.ButtonOptions{
						Variant: kit.Secondary, Size: kit.Small,
						Override: kit.Override{
							Leading: func() { ui.Icon(lucide.RefreshCw()).BaseStyle(s.Size(13)).AccessHidden(true) },
							Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)},
						},
					}).OnClick(func() {
						if tab := st.activeTab(); tab != nil && tab.wv != nil {
							tab.wv.Page().Reload()
						}
					})
				},
			})
			st.langRow(tokens)
			if st.cfg.MultiAccount {
				st.tabBar()
			}
			if st.cfg.ShowAddressBar {
				ui.Row().Style(s.Padding(6, 12, 0, 12), s.Gap(6), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
					kit.Button(tr("后退"), kit.ButtonOptions{Variant: kit.Ghost, Size: kit.Small}).
						OnClick(func() {
							if tab := st.activeTab(); tab != nil && tab.wv != nil {
								tab.wv.Page().GoBack()
							}
						})
					kit.Button(tr("前进"), kit.ButtonOptions{Variant: kit.Ghost, Size: kit.Small}).
						OnClick(func() {
							if tab := st.activeTab(); tab != nil && tab.wv != nil {
								tab.wv.Page().GoForward()
							}
						})
					ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						kit.TextInput(st.address, kit.InputOptions{Label: tr("地址"), Placeholder: "https://…"})
					})
					kit.Button(tr("前往"), kit.ButtonOptions{
						Variant: kit.Primary, Size: kit.Small,
						Override: kit.Override{Style: []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)}},
					}).OnClick(func() {
						u, err := normalizeURL(st.address.Peek())
						if err != nil {
							st.setStatus(err.Error())
							return
						}
						st.address.Set(u)
						if tab := st.activeTab(); tab != nil && tab.wv != nil {
							_ = tab.wv.Page().LoadURL(u)
						}
					})
				})
			}
			// 内容区白卡片：活跃标签 WebView 填满，圆角裁切。
			// DynamicOn 以活跃 ID+就绪为键重做内容槽位；后台
			// 标签 WebView 不放置但保留页面状态（mygo 保证）。
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill),
				s.Padding(8, 12, 12, 12)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Radius(12),
					s.BorderWidth(1),
					s.Dynamic(func() s.Attr {
						t := tokens()
						return s.Of(s.Background(t.Surface), s.BorderColor(t.Border))
					})).Children(func() {
					type contentKey struct {
						id    string
						ready bool
					}
					ui.DynamicOn(func() contentKey {
						_ = st.openTabs.Get() // 标签增删/重建后刷新槽位
						return contentKey{id: st.activeID.Get(), ready: st.ready.Get()}
					}, func(k contentKey) {
						if tab := st.tabs[k.id]; k.ready && tab != nil && tab.wv != nil {
							ui.WebView(tab.wv).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Radius(12))
							return
						}
						ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center),
							s.Padding(24), s.Gap(8)).Children(func() {
							ui.Text(st.status).BaseStyle(s.FontSize(13)).
								Style(s.TextColor(func() s.Color { return tokens().TextSecondary }))
						})
					})
				})
			})
			kit.StatusBar(tr("状态"), func() {
				ui.Text(st.status).BaseStyle(s.FontSize(11.5), s.SingleLine(true), s.MinWidth(0))
			})
		})
	})
}
