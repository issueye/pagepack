package main

// 一键自检面板：构建器与打包应用共用，一屏逐项呈现运行时与
// 功能状态（WebView2 Runtime 版本、UA、代理、下载、托盘、
// 单实例、版本与平台），并可一键复制不含凭据的诊断纯文本，
// 方便 Windows 实测时直接发回定位问题。无法确认的项一律标
// 「未验证」，不冒充已通过。

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/Cyenoch/mygoicons/lucide"
	kit "github.com/Cyenoch/mygoui/uiarc"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// diagState 是自检项结论：正常 / 注意 / 异常 / 未验证。
type diagState string

const (
	diagOK      diagState = "ok"
	diagWarn    diagState = "warn"
	diagBad     diagState = "bad"
	diagUnknown diagState = "unknown"
)

// label 是自检结论的展示文案（按界面语言）。
func (s diagState) label() string {
	switch s {
	case diagOK:
		return tr("正常")
	case diagWarn:
		return tr("注意")
	case diagBad:
		return tr("异常")
	default:
		return tr("未验证")
	}
}

type diagItem struct {
	Label string
	Value string
	State diagState
}

// diagInput 是采集到的原始状态（纯数据，便于单测）。Proxy 只
// 用 summary() 展示类型/host:port/是否带认证，密码与用户名
// 绝不进入面板与复制文本（formatDiagnostic 另有脱敏兜底）。
type diagInput struct {
	Mode            string // 构建器 / 打包应用
	AppName         string
	URL             string
	UserAgent       string
	Proxy           ProxyConfig
	ProxyInjected   string // 代理注入状态文案
	ProxyInjectedOK diagState
	WebView         string // 系统 WebView 状态文案
	WebViewOK       diagState
	WebView2Version string // 空 = 未检测到/不适用
	DownloadsDir    string
	DownloadsWrite  string // 可写探测结果文案
	DownloadsOK     diagState
	DownloadRecords string // 记录数/最近结果文案
	DownloadRecOK   diagState
	Tray            string
	TrayOK          diagState
	Single          string
	SingleOK        diagState
}

// buildDiagItems 把原始状态整理成逐项清单（顺序即展示顺序）。
func buildDiagItems(in diagInput) []diagItem {
	items := []diagItem{
		{tr("PagePack 版本"), builderVersion, diagOK},
		{tr("平台"), runtime.GOOS + "/" + runtime.GOARCH + " · " + runtime.Version(), diagOK},
		{tr("运行模式"), in.Mode, diagOK},
	}
	if in.AppName != "" {
		items = append(items, diagItem{tr("应用"), in.AppName, diagOK})
	}
	if in.URL != "" {
		items = append(items, diagItem{tr("起始 URL"), in.URL, diagOK})
	}
	// WebView2 Runtime 版本：仅 Windows 有此概念；读不到标未验证，
	// 非 Windows 标不适用（同样归未验证，不假装通过）。
	switch {
	case in.WebView2Version != "":
		items = append(items, diagItem{"WebView2 Runtime", in.WebView2Version, diagOK})
	case runtime.GOOS == "windows":
		items = append(items, diagItem{"WebView2 Runtime", tr("未检测到版本号（注册表无记录，可能未安装）"), diagWarn})
	default:
		items = append(items, diagItem{"WebView2 Runtime", tr("不适用（当前平台用系统 WebView）"), diagUnknown})
	}
	items = append(items, diagItem{tr("系统 WebView"), in.WebView, in.WebViewOK})
	ua := strings.TrimSpace(in.UserAgent)
	if ua == "" {
		items = append(items, diagItem{"User-Agent", tr("未设置（用系统默认）"), diagUnknown})
	} else {
		items = append(items, diagItem{"User-Agent", ua, diagOK})
	}
	items = append(items,
		diagItem{tr("代理配置"), in.Proxy.summary(), diagOK},
		diagItem{tr("代理生效"), in.ProxyInjected, in.ProxyInjectedOK},
		diagItem{tr("下载目录"), in.DownloadsDir, diagOK},
		diagItem{tr("下载目录可写"), in.DownloadsWrite, in.DownloadsOK},
		diagItem{tr("下载记录"), in.DownloadRecords, in.DownloadRecOK},
		diagItem{tr("托盘"), in.Tray, in.TrayOK},
		diagItem{tr("单实例"), in.Single, in.SingleOK},
	)
	return items
}

// scrubSecrets 把文本里出现的凭据替换为 ***（兜底：即使某字段
// 意外带入密码/用户名，复制出去的诊断文本也不含凭据）。
func scrubSecrets(text string, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "***")
		}
	}
	return text
}

// formatDiagnostic 生成可直接发回的诊断纯文本。secrets 为需
// 脱敏的凭据（代理密码/用户名），出现即替换。
func formatDiagnostic(in diagInput, items []diagItem, now time.Time) string {
	var b strings.Builder
	b.WriteString(tr("PagePack 自检诊断\n"))
	fmt.Fprintf(&b, tr("时间：%s\n"), now.Format("2006-01-02 15:04:05"))
	for _, it := range items {
		fmt.Fprintf(&b, "[%s] %s：%s\n", it.State.label(), it.Label, it.Value)
	}
	b.WriteString(tr("注：不含代理密码等凭据；标「未验证」为当前环境无法确认，未冒充通过。"))
	return scrubSecrets(b.String(), in.Proxy.Password, in.Proxy.Username)
}

// probeDownloadsWritable 探测下载目录可写：建临时文件再删。
// 目录不存在时先建（与真实下载 downloadPath 行为一致）。
func probeDownloadsWritable(dir string) (string, diagState) {
	if dir == "" {
		return tr("无法确定下载目录"), diagBad
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return trf("创建目录失败：%s", err.Error()), diagBad
	}
	f, err := os.CreateTemp(dir, ".pagepack-selfcheck-*")
	if err != nil {
		return trf("不可写：%s", err.Error()), diagBad
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return tr("可写（已实测建删临时文件）"), diagOK
}

// downloadRecordsSummary 汇总下载记录数与最近一条结果。
func downloadRecordsSummary(records []downloadRecord) (string, diagState) {
	if len(records) == 0 {
		return tr("0 条（尚无下载，未验证下载链路）"), diagUnknown
	}
	latest := records[0]
	return trf("%d 条 · 最近：%s（%s）", len(records), latest.Name, latest.statusText()), diagOK
}

// proxyInjectedState 判断代理是否已注入 WebView 引擎。打包应用
// 在创建 WebView 前 applyProxyEnv；这里回读环境核对。macOS
// WKWebView 不读环境变量走系统代理，只能标未验证。
func proxyInjectedState(p ProxyConfig, inApp bool) (string, diagState) {
	if !p.Enabled() {
		return tr("直连（未配置代理）"), diagOK
	}
	if !inApp {
		return tr("未验证（构建器不打开网页，代理在打包应用启动时注入）"), diagUnknown
	}
	arg := p.serverArg()
	switch runtime.GOOS {
	case "windows":
		if strings.Contains(os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"), "--proxy-server="+arg) {
			return trf("已注入 WebView2（--proxy-server=%s，下载共用）", arg), diagOK
		}
		return tr("未检测到注入参数（未验证）"), diagWarn
	case "linux":
		if os.Getenv("https_proxy") == arg {
			return trf("已注入环境变量（%s，下载共用）", arg), diagOK
		}
		return tr("未检测到注入环境变量（未验证）"), diagWarn
	default:
		return tr("未验证（当前平台走系统代理，无法从进程内确认）"), diagUnknown
	}
}

// webViewStateText 系统 WebView 可用性（mygo 探测结果）。
func webViewStateText() (string, diagState) {
	if mygo.WebViewAvailable() {
		return tr("可用"), diagOK
	}
	return tr("不可用（Windows 需安装 WebView2 Runtime）"), diagBad
}

// collectBuilderDiag 采集构建器自检输入：UA/代理取当前表单值，
// 托盘/单实例取构建器自身状态；下载记录构建器没有（打包应用
// 内查看），如实标未验证。
func (b *builderState) collectBuilderDiag() diagInput {
	proxy := ProxyConfig{Type: ProxyDirect}
	switch b.proxyKind.Peek() {
	case 1:
		proxy.Type = ProxyHTTP
	case 2:
		proxy.Type = ProxySOCKS5
	}
	if proxy.Enabled() {
		proxy.Host = strings.TrimSpace(b.proxyHost.Peek())
		fmt.Sscan(strings.TrimSpace(b.proxyPort.Peek()), &proxy.Port)
		proxy.Username = strings.TrimSpace(b.proxyUser.Peek())
		proxy.Password = b.proxyPass.Peek()
	}
	injected, injectedOK := proxyInjectedState(proxy, false)
	wv, wvOK := webViewStateText()
	dir := downloadsDir()
	write, writeOK := probeDownloadsWritable(dir)
	tray, trayOK := b.trayState, b.trayOK
	if tray == "" {
		tray, trayOK = tr("未验证（托盘尚未创建）"), diagUnknown
	}
	single, singleOK := b.singleState, b.singleOK
	if single == "" {
		single, singleOK = tr("未验证"), diagUnknown
	}
	return diagInput{
		Mode: tr("构建器"), UserAgent: strings.TrimSpace(b.userAgent.Peek()),
		Proxy: proxy, ProxyInjected: injected, ProxyInjectedOK: injectedOK,
		WebView: wv, WebViewOK: wvOK, WebView2Version: webView2Version(),
		DownloadsDir: dir, DownloadsWrite: write, DownloadsOK: writeOK,
		DownloadRecords: tr("构建器无下载记录（在打包应用内查看）"), DownloadRecOK: diagUnknown,
		Tray: tray, TrayOK: trayOK, Single: single, SingleOK: singleOK,
	}
}

// collectAppDiag 采集打包应用自检输入：配置、注入、下载记录、
// 托盘/单实例均为本进程真实状态。
func (st *appState) collectAppDiag() diagInput {
	injected, injectedOK := proxyInjectedState(st.cfg.Proxy, true)
	wv, wvOK := st.webviewState, st.webviewOK
	if wv == "" {
		wv, wvOK = webViewStateText()
	}
	dir := downloadsDir()
	write, writeOK := probeDownloadsWritable(dir)
	records, recordsOK := downloadRecordsSummary(st.downloads.Peek())
	tray, trayOK := st.trayState, st.trayOK
	if tray == "" {
		if st.cfg.Tray {
			tray, trayOK = tr("未验证（托盘尚未创建）"), diagUnknown
		} else {
			tray, trayOK = tr("未启用（配置关闭）"), diagUnknown
		}
	}
	single, singleOK := st.singleState, st.singleOK
	if single == "" {
		single, singleOK = tr("未验证"), diagUnknown
	}
	return diagInput{
		Mode: tr("打包应用"), AppName: st.cfg.Name, URL: st.cfg.URL,
		UserAgent: st.cfg.UserAgent,
		Proxy:     st.cfg.Proxy, ProxyInjected: injected, ProxyInjectedOK: injectedOK,
		WebView: wv, WebViewOK: wvOK, WebView2Version: webView2Version(),
		DownloadsDir: dir, DownloadsWrite: write, DownloadsOK: writeOK,
		DownloadRecords: records, DownloadRecOK: recordsOK,
		Tray: tray, TrayOK: trayOK, Single: single, SingleOK: singleOK,
	}
}

// copyDiagnostic 把诊断文本写剪贴板；失败返回错误明示。
func copyDiagnostic(in diagInput, items []diagItem) error {
	return mygo.Clipboard.Write(transfer.TextData(formatDiagnostic(in, items, time.Now())))
}

func diagTone(state diagState) kit.BadgeTone {
	switch state {
	case diagOK:
		return kit.BadgeGreen
	case diagWarn:
		return kit.BadgeAmber
	case diagBad:
		return kit.BadgeDanger
	default:
		return kit.BadgeSky
	}
}

// diagCard 是自检面板本体（构建器页与打包应用独立窗口共用）：
// 标题行 + 重新检测/复制按钮 + 逐项列表。items/copied 为信号，
// 重新检测与复制由调用方注入（各自的状态与日志路径不同）。
func diagCard(items *ui.Signal[[]diagItem], copied *ui.Signal[string],
	onRefresh, onCopy func(), onClose func()) {
	tokens := kit.CurrentTokens()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Padding(12), s.Gap(10), s.Radius(14), s.BorderWidth(1),
		s.Dynamic(func() s.Attr {
			t := tokens()
			return s.Of(s.Background(t.Surface), s.BorderColor(t.Border))
		})).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
			ui.Icon(lucide.Stethoscope()).BaseStyle(s.Size(15)).
				Style(s.TextColor(func() s.Color { return tokens().Foreground })).AccessHidden(true)
			ui.Text(tr("一键自检")).BaseStyle(s.FontSize(13.5),
				s.FontWeight(kit.TypeScale.HeadingWeight), s.SingleLine(true)).
				Style(s.TextColor(func() s.Color { return tokens().Foreground }))
			ui.Spacer()
			kit.Button(tr("重新检测"), kit.ButtonOptions{
				Variant: kit.Secondary, Size: kit.Small,
				Override: kit.Override{
					Leading: func() { ui.Icon(lucide.RefreshCw()).BaseStyle(s.Size(13)).AccessHidden(true) },
					Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)},
				},
			}).OnClick(onRefresh)
			kit.Button(tr("复制诊断文本"), kit.ButtonOptions{
				Variant: kit.Primary, Size: kit.Small,
				Override: kit.Override{
					Leading: func() { ui.Icon(lucide.ClipboardCheck()).BaseStyle(s.Size(13)).AccessHidden(true) },
					Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)},
				},
			}).OnClick(onCopy)
			if onClose != nil {
				kit.Button("", kit.ButtonOptions{
					Variant: kit.Ghost, Size: kit.Small,
					Override: kit.Override{
						Leading: func() { ui.Icon(lucide.X()).BaseStyle(s.Size(14)).AccessHidden(true) },
						Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Width(26), s.Radius(999)},
					},
				}).OnClick(onClose)
			}
		})
		ui.Show(func() bool { return copied.Get() != "" }, func() {
			ui.Text(copied).BaseStyle(s.FontSize(11.5)).
				Style(s.TextColor(func() s.Color { return tokens().TextSecondary }))
		})
		kit.ScrollArea(kit.ScrollAreaOptions{
			Label: tr("自检结果"), FadeEdges: true,
			FadeColorFunc: func() s.Color { return tokens().Surface },
			Style:         []s.Attr{s.Grow(1), s.Width(s.Fill), s.MinHeight(0)},
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(6)).Children(func() {
				ui.Show(func() bool { return len(items.Get()) == 0 }, func() {
					kit.EmptyState(tr("尚未检测"), kit.NoticeOptions{
						Description: tr("点「重新检测」采集当前状态。"),
					})
				})
				ui.For(items, func(it diagItem) string { return it.Label },
					func(it diagItem) { diagRow(it) })
			})
		})
	})
}

// diagRow 渲染一条自检项：标签 + 状态徽标 + 值（可换行，
// UA/路径较长不截断）。
func diagRow(it diagItem) {
	tokens := kit.CurrentTokens()
	ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(2), s.Padding(8, 12),
		s.Radius(10), s.BorderWidth(1),
		s.Dynamic(func() s.Attr {
			t := tokens()
			return s.Of(s.Background(t.Surface), s.BorderColor(t.Border))
		})).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
			ui.Text(it.Label).BaseStyle(s.FontSize(12.5),
				s.FontWeight(kit.TypeScale.LabelWeight), s.SingleLine(true)).
				Style(s.TextColor(func() s.Color { return tokens().Foreground }))
			ui.Spacer()
			kit.BadgeWith(it.State.label(), kit.BadgeOptions{Pill: true, Tone: diagTone(it.State)})
		})
		ui.Text(it.Value).BaseStyle(s.FontSize(11.5)).
			Style(s.TextColor(func() s.Color { return tokens().TextSecondary }))
	})
}

// --- 构建器入口：侧栏「自检」页 + 关于页按钮 ---

func (b *builderState) refreshDiag() {
	in := b.collectBuilderDiag()
	b.diagInput = in
	b.diagItems.Set(buildDiagItems(in))
	b.diagCopied.Set("")
}

func (b *builderState) diagPage() {
	ui.Column().Style(s.Padding(12), s.Width(s.Fill), s.Height(s.Fill),
		s.Grow(1), s.MinHeight(0)).Children(func() {
		diagCard(b.diagItems, b.diagCopied,
			b.guard(tr("重新检测"), b.refreshDiag),
			b.guard(tr("复制诊断文本"), func() {
				if len(b.diagItems.Peek()) == 0 {
					b.refreshDiag()
				}
				if err := copyDiagnostic(b.diagInput, b.diagItems.Peek()); err != nil {
					b.diagCopied.Set(trf("复制失败：%s", err.Error()))
					return
				}
				b.diagCopied.Set(tr("已复制到剪贴板（不含代理密码等凭据），可直接粘贴发回。"))
			}), nil)
	})
}

// --- 打包应用入口：顶栏「自检」按钮 + 托盘菜单，独立窗口 ---

const (
	diagPanelWidth  = 520
	diagPanelHeight = 620
)

// diagButton 是打包应用顶栏「自检」胶囊按钮。
func (st *appState) diagButton() {
	kit.Button(tr("自检"), kit.ButtonOptions{
		Variant: kit.Secondary, Size: kit.Small,
		Override: kit.Override{
			Leading: func() { ui.Icon(lucide.Stethoscope()).BaseStyle(s.Size(13)).AccessHidden(true) },
			Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)},
		},
	}).OnClick(st.guard(tr("打开自检面板"), st.toggleDiag))
}

func (st *appState) refreshDiag() {
	in := st.collectAppDiag()
	st.diagInput = in
	st.diagItems.Set(buildDiagItems(in))
	st.diagCopied.Set("")
}

// toggleDiag 点按钮开/关自检面板（独立无边框窗口，同下载面板
// 路线：不用浮层，避开无 Page 与被 WebView 盖住两个坑）。
func (st *appState) toggleDiag() {
	defer func() {
		if r := recover(); r != nil {
			st.diagWin = nil
			st.diagVisible = false
			appendAppLog(tr("切换自检面板"), r)
			st.setStatus(trf("打开自检面板出错（已记录到 pagepack-app.log）：%v", r))
		}
	}()
	if st.diagVisible {
		st.hideDiag()
		return
	}
	if time.Since(st.diagBlurHidAt) < 350*time.Millisecond {
		return // 失焦收起的那一下点击当作「关」，不要立刻弹回
	}
	st.showDiag()
}

func (st *appState) showDiag() {
	defer func() {
		if r := recover(); r != nil {
			st.diagWin = nil
			st.diagVisible = false
			appendAppLog(tr("弹出自检面板"), r)
			st.setStatus(trf("打开自检面板出错（已记录到 pagepack-app.log）：%v", r))
		}
	}()
	if st.win == nil || st.appearance == nil {
		return
	}
	st.refreshDiag() // 每次打开重新采集，状态最新
	bounds := diagPanelBounds(st.win.Bounds(), workAreaFor(st.win.Bounds()))
	if st.diagWin == nil {
		pos := &mygo.Point{X: bounds.X, Y: bounds.Y}
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           tr("一键自检"),
			Width:           bounds.Width,
			Height:          bounds.Height,
			Position:        pos,
			Parent:          st.win,
			Frameless:       true,
			Transparent:     true,
			AlwaysOnTop:     true,
			SkipTaskbar:     true,
			DisableResize:   true,
			DisableMinimize: true,
			DisableMaximize: true,
			CornerRadius:    14,
			Content:         ui.View(func() { st.diagWindowView() }),
		})
		st.diagWin = win
		win.OnBlur(func() {
			st.updateUI(func() {
				if st.diagVisible {
					st.diagBlurHidAt = time.Now()
					st.hideDiag()
				}
			})
		})
		win.OnClose(func(e *mygo.CloseEvent) {
			if e.Quitting {
				return
			}
			st.diagWin = nil
			st.diagVisible = false
			st.disp.unregister("diag")
		})
	} else {
		st.diagWin.SetBounds(bounds)
	}
	st.diagVisible = true
	st.diagWin.Show()
	st.diagWin.Focus()
}

func (st *appState) hideDiag() {
	if st.diagWin != nil && st.diagVisible {
		st.diagVisible = false
		st.diagWin.Hide()
	}
}

// diagPanelBounds 面板锚定主窗右上角内缩 12、顶栏下方，
// 超出工作区夹回（同下载面板）。
func diagPanelBounds(main, work mygo.Rectangle) mygo.Rectangle {
	r := mygo.Rectangle{
		X:      main.X + main.Width - diagPanelWidth - 12,
		Y:      main.Y + 46,
		Width:  diagPanelWidth,
		Height: diagPanelHeight,
	}
	if work.Width <= 0 || work.Height <= 0 {
		return r
	}
	r.X = clampInt(r.X, work.X+8, work.X+work.Width-r.Width-8)
	r.Y = clampInt(r.Y, work.Y+8, work.Y+work.Height-r.Height-8)
	return r
}

func (st *appState) diagWindowView() {
	st.disp.registerContext("diag", ui.Current())
	clearTransparentRoot(ui.Current())
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill),
		s.Background(s.Transparent), s.Padding(6)).Children(func() {
		ui.Show(st.appearance.Dark, func() {
			kit.ThemeScope(transparentKitTheme(true), func() { st.diagWindowCard() })
		}, func() {
			kit.ThemeScope(transparentKitTheme(false), func() { st.diagWindowCard() })
		})
	})
}

func (st *appState) diagWindowCard() {
	diagCard(st.diagItems, st.diagCopied,
		st.guard(tr("重新检测"), st.refreshDiag),
		st.guard(tr("复制诊断文本"), func() {
			if err := copyDiagnostic(st.diagInput, st.diagItems.Peek()); err != nil {
				st.diagCopied.Set(trf("复制失败：%s", err.Error()))
				return
			}
			st.diagCopied.Set(tr("已复制到剪贴板（不含代理密码等凭据），可直接粘贴发回。"))
			st.setStatus(tr("自检诊断已复制到剪贴板"))
		}),
		st.guard(tr("关闭自检面板"), st.hideDiag))
}
