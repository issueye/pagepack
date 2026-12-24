package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Cyenoch/mygoicons/lucide"
	kit "github.com/Cyenoch/mygoui/uiarc"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 下载面板尺寸（DIP）：锚定主窗右上角、顶栏下方。
const (
	downloadsPanelWidth  = 430
	downloadsPanelHeight = 500
)

// downloadsButton 是顶栏「下载」胶囊按钮（38px 顶栏内 26px 高，
// 与刷新按钮一致）；进行中下载时文案带数量/进度。极简顶栏
// （地址栏关闭）同样显示。点击弹出/收起下载列表面板。
func (st *appState) downloadsButton() {
	btn := kit.Button(func() string { return downloadButtonLabel(st.downloads.Get()) },
		kit.ButtonOptions{
			Variant: kit.Secondary, Size: kit.Small,
			Override: kit.Override{
				Leading: func() { ui.Icon(lucide.Download()).BaseStyle(s.Size(13)).AccessHidden(true) },
				Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)},
			},
		})
	btn.OnClick(st.guard(tr("打开下载列表"), st.toggleDownloads))
}

// toggleDownloads 点按钮开/关下载面板；异常时重置面板句柄，
// 下次点击可重试，不卡死在坏状态。
func (st *appState) toggleDownloads() {
	defer func() {
		if r := recover(); r != nil {
			st.dlWin = nil
			st.dlVisible = false
			appendAppLog(tr("切换下载列表"), r)
			st.setStatus(trf("打开下载列表出错（已记录到 pagepack-app.log）：%v", r))
		}
	}()
	if st.dlVisible {
		st.hideDownloads()
		return
	}
	// 面板失焦刚被收起时，紧接着的这次点击多半正是造成失焦的
	// 那一下（点顶栏按钮先让面板失焦）：把它当作「关」，不要
	// 立刻又弹回来，否则按钮永远关不掉面板。
	if time.Since(st.dlBlurHidAt) < 350*time.Millisecond {
		return
	}
	st.showDownloads()
}

// showDownloads 弹出下载列表面板。面板是独立无边框窗口而非
// 原生浮层/窗内 Popover：WebView 是原生子窗口会盖住窗内浮层，
// 原生浮层又是无 Page 的特殊窗口（旧实现点「下载」空指针
// 崩溃的根因）；独立窗口从源头避开这两类坑（思路借鉴
// divemakeup 的悬浮岛/覆盖层独立窗口路线）。下载开始时自动调用，
// 调用方须在主线程（按钮事件或经 dispatcher 投递）。
func (st *appState) showDownloads() {
	defer func() {
		if r := recover(); r != nil {
			st.dlWin = nil
			st.dlVisible = false
			appendAppLog(tr("弹出下载列表"), r)
			st.setStatus(trf("打开下载列表出错（已记录到 pagepack-app.log）：%v", r))
		}
	}()
	if st.win == nil || st.appearance == nil {
		return
	}
	bounds := downloadsPanelBounds(st.win.Bounds(), workAreaFor(st.win.Bounds()))
	if st.dlWin == nil {
		pos := &mygo.Point{X: bounds.X, Y: bounds.Y}
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           tr("下载"),
			Width:           bounds.Width,
			Height:          bounds.Height,
			Position:        pos,
			Parent:          st.win, // 随主窗关闭/隐藏，始终压在主窗上
			Frameless:       true,
			Transparent:     true,
			AlwaysOnTop:     true,
			SkipTaskbar:     true,
			DisableResize:   true,
			DisableMinimize: true,
			DisableMaximize: true,
			CornerRadius:    14,
			Content:         ui.View(func() { st.downloadsWindowView() }),
		})
		st.dlWin = win
		// 失焦关闭：点面板外任意处收起。
		win.OnBlur(func() {
			st.updateUI(func() {
				if st.dlVisible {
					st.dlBlurHidAt = time.Now()
					st.hideDownloads()
				}
			})
		})
		// 面板被系统关闭（Alt+F4 等）后清句柄，下次打开重建；
		// dispatcher 注销防往死窗口投递。
		win.OnClose(func(e *mygo.CloseEvent) {
			if e.Quitting {
				return
			}
			st.dlWin = nil
			st.dlVisible = false
			st.disp.unregister("downloads")
		})
	} else {
		// 主窗移动/缩放后重新锚定右上角。
		st.dlWin.SetBounds(bounds)
	}
	st.dlVisible = true
	st.dlWin.Show()
	st.dlWin.Focus()
}

// hideDownloads 收起下载面板（保留窗口，下次打开不重建）。
func (st *appState) hideDownloads() {
	if st.dlWin != nil && st.dlVisible {
		st.dlVisible = false
		st.dlWin.Hide()
	}
}

// downloadsPanelBounds 计算面板位置：主窗右上角内缩 12、顶栏
// （38）下方 8；超出显示器工作区时夹回工作区内。
func downloadsPanelBounds(main, work mygo.Rectangle) mygo.Rectangle {
	r := mygo.Rectangle{
		X:      main.X + main.Width - downloadsPanelWidth - 12,
		Y:      main.Y + 46,
		Width:  downloadsPanelWidth,
		Height: downloadsPanelHeight,
	}
	if work.Width <= 0 || work.Height <= 0 {
		return r
	}
	r.X = clampInt(r.X, work.X+8, work.X+work.Width-r.Width-8)
	r.Y = clampInt(r.Y, work.Y+8, work.Y+work.Height-r.Height-8)
	return r
}

func clampInt(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// workAreaFor 返回包含主窗中心点的显示器工作区；找不到返回
// 零值（不夹取）。
func workAreaFor(main mygo.Rectangle) mygo.Rectangle {
	cx, cy := main.X+main.Width/2, main.Y+main.Height/2
	for _, d := range mygo.Screen.Displays() {
		wa := d.WorkArea
		if cx >= wa.X && cx < wa.X+wa.Width && cy >= wa.Y && cy < wa.Y+wa.Height {
			return wa
		}
	}
	return mygo.Rectangle{}
}

// clearTransparentRoot 清掉透明窗口的主题底色：浅/深主题
// Background 与根元素都设为透明，否则默认不透明主题底会
// 盖住桌面、圆角外露出一块方底（思路借鉴 divemakeup 的
// applyTransparentRoot，Apache-2.0；此处为本项目实现）。
func clearTransparentRoot(ctx *ui.Context) {
	if ctx == nil {
		return
	}
	light := *ui.LightTheme()
	dark := *ui.DarkTheme()
	light.Background = s.Transparent
	dark.Background = s.Transparent
	ctx.SetThemes(&light, &dark)
	ctx.Root().Style(s.Background(s.Transparent))
}

// transparentKitTheme 是面板用的 mygoui 主题：调色板不变，
// 只把 Background 清透明，配合 clearTransparentRoot 让
// 圆角卡片外真正透出桌面。不能用 kit.KitProvider：它会
// 把根元素刷成不透明 Palette.Background 并在深浅切换时
// 重置窗口主题，盖掉清底。
func transparentKitTheme(dark bool) *ui.Theme {
	theme := kit.Palette(dark, kit.Neutral).Theme()
	theme.Background = s.Transparent
	return theme
}

// downloadsWindowView 是下载面板独立窗口的视图：透明根 +
// 圆角白卡片（深色为深卡片），深浅跟随系统 appearance。
func (st *appState) downloadsWindowView() {
	// 注册面板窗口 Context：下载进度等跨线程更新经 dispatcher
	// 投递到 "app" 主窗信号，面板与主窗共用同一信号源。
	st.disp.registerContext("downloads", ui.Current())
	clearTransparentRoot(ui.Current())
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill),
		s.Background(s.Transparent), s.Padding(6)).Children(func() {
		ui.Show(st.appearance.Dark, func() {
			kit.ThemeScope(transparentKitTheme(true), func() { st.downloadsCard() })
		}, func() {
			kit.ThemeScope(transparentKitTheme(false), func() { st.downloadsCard() })
		})
	})
}

// downloadsCard 是面板卡片本体：标题行 + 操作行 + 可滚动列表。
func (st *appState) downloadsCard() {
	tokens := kit.CurrentTokens()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0),
		s.Padding(12), s.Gap(10), s.Radius(14), s.BorderWidth(1),
		s.Dynamic(func() s.Attr {
			t := tokens()
			return s.Of(s.Background(t.Surface), s.BorderColor(t.Border))
		})).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
			ui.Icon(lucide.Download()).BaseStyle(s.Size(15)).
				Style(s.TextColor(func() s.Color { return tokens().Foreground })).AccessHidden(true)
			ui.Text(tr("下载")).BaseStyle(s.FontSize(13.5),
				s.FontWeight(kit.TypeScale.HeadingWeight), s.SingleLine(true)).
				Style(s.TextColor(func() s.Color { return tokens().Foreground }))
			ui.Spacer()
			kit.Button("", kit.ButtonOptions{
				Variant: kit.Ghost, Size: kit.Small,
				Override: kit.Override{
					Leading: func() { ui.Icon(lucide.X()).BaseStyle(s.Size(14)).AccessHidden(true) },
					Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Width(26), s.Radius(999)},
				},
			}).OnClick(st.guard(tr("关闭下载列表"), st.hideDownloads))
		})
		st.downloadsPanel()
	})
}

// downloadsPanel 是面板内容：顶部打开下载目录/清空记录，
// 下面可滚动逐条记录（文件名、状态、保存完整路径、大小、时间）。
func (st *appState) downloadsPanel() {
	tokens := kit.CurrentTokens()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1),
		s.MinWidth(0), s.MinHeight(0), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
			ui.Text(func() string {
				if n := activeDownloads(st.downloads.Get()); n > 0 {
					return trf("%d 条进行中 · 保存到系统「下载」目录", n)
				}
				return tr("保存到系统「下载」目录")
			}).BaseStyle(s.FontSize(11.5), s.SingleLine(true)).
				Style(s.TextColor(func() s.Color { return tokens().TextSecondary }))
			ui.Spacer()
			kit.Button(tr("打开下载目录"), kit.ButtonOptions{
				Variant: kit.Secondary, Size: kit.Small,
				Override: kit.Override{
					Leading: func() { ui.Icon(lucide.FolderOpen()).BaseStyle(s.Size(13)).AccessHidden(true) },
					Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)},
				},
			}).OnClick(st.guard(tr("打开下载目录"), func() { st.openPath(downloadsDir()) }))
			kit.Button(tr("清空记录"), kit.ButtonOptions{
				Variant: kit.Ghost, Size: kit.Small,
				Override: kit.Override{Style: []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)}},
			}).OnClick(st.guard(tr("清空下载记录"), st.clearDownloads))
		})
		kit.ScrollArea(kit.ScrollAreaOptions{
			Label: tr("下载记录"), FadeEdges: true,
			FadeColorFunc: func() s.Color { return tokens().Surface },
			Style:         []s.Attr{s.Grow(1), s.Width(s.Fill), s.MinHeight(0)},
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8)).Children(func() {
				ui.Show(func() bool { return len(st.downloads.Get()) == 0 }, func() {
					kit.EmptyState(tr("还没有下载记录"), kit.NoticeOptions{
						Description: tr("在页面里下载文件后，文件名、进度和保存路径会显示在这里。"),
					})
				})
				ui.For(st.downloads, func(r downloadRecord) string { return r.ID },
					func(r downloadRecord) { st.downloadRow(r) })
			})
		})
	})
}

// downloadRow 渲染一条下载记录。
func (st *appState) downloadRow(r downloadRecord) {
	tokens := kit.CurrentTokens()
	ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(4), s.Padding(10, 12),
		s.Radius(10), s.BorderWidth(1),
		s.Dynamic(func() s.Attr {
			t := tokens()
			return s.Of(s.Background(t.Surface), s.BorderColor(t.Border))
		})).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
			ui.Icon(lucide.FileDown()).BaseStyle(s.Size(15)).
				Style(s.TextColor(func() s.Color { return tokens().TextSecondary })).AccessHidden(true)
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(r.Name).BaseStyle(s.FontSize(13), s.FontWeight(kit.TypeScale.LabelWeight),
					s.SingleLine(true)).
					Style(s.TextColor(func() s.Color { return tokens().Foreground }))
			})
			kit.BadgeWith(r.statusText(), kit.BadgeOptions{Pill: true, Tone: statusTone(r.Status)})
		})
		if r.Status == downloadRunning {
			// Progress 取 0-1；总量未知时显示已收大小。
			frac := 0.0
			if r.Total > 0 {
				frac = float64(r.Received) / float64(r.Total)
			}
			kit.Progress(frac, tr("下载进度"), s.Width(s.Fill))
		}
		if r.Path != "" {
			ui.Text(r.Path).BaseStyle(s.FontSize(11.5), s.SingleLine(true)).
				Style(s.TextColor(func() s.Color { return tokens().TextSecondary }))
		}
		meta := r.StartedAt.Format("2006-01-02 15:04")
		size := r.Size
		if size == 0 {
			size = r.Received
		}
		if r.Total > 0 && r.Status == downloadRunning {
			meta = fmt.Sprintf("%s / %s · %s", formatSize(r.Received), formatSize(r.Total), meta)
		} else if formatSize(size) != "" {
			meta = formatSize(size) + " · " + meta
		}
		if r.Via != "" {
			// 明示这条下载经哪条代理（或直连/本地生成），便于确认。
			meta += " · " + r.Via
		}
		if r.Account != "" {
			meta += " · " + trf("账号：%s", r.Account)
		}
		ui.Text(meta).BaseStyle(s.FontSize(11.5), s.SingleLine(true)).
			Style(s.TextColor(func() s.Color { return tokens().TextMuted }))
		ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			if r.Status == downloadDone && r.Path != "" {
				kit.Button(tr("打开文件"), kit.ButtonOptions{
					Variant: kit.Secondary, Size: kit.Small,
					Override: kit.Override{
						Leading: func() { ui.Icon(lucide.ExternalLink()).BaseStyle(s.Size(12)).AccessHidden(true) },
						Style:   []s.Attr{s.MinHeight(24), s.Height(24), s.Radius(999)},
					},
				}).OnClick(st.guard(tr("打开下载文件"), func() { st.openPath(r.Path) }))
				kit.Button(tr("打开所在文件夹"), kit.ButtonOptions{
					Variant: kit.Ghost, Size: kit.Small,
					Override: kit.Override{
						Leading: func() { ui.Icon(lucide.FolderOpen()).BaseStyle(s.Size(12)).AccessHidden(true) },
						Style:   []s.Attr{s.MinHeight(24), s.Height(24), s.Radius(999)},
					},
				}).OnClick(st.guard(tr("定位下载文件"), func() { st.revealPath(r.Path) }))
			}
			if r.Status == downloadFailed {
				kit.Button(tr("清除"), kit.ButtonOptions{
					Variant: kit.Ghost, Size: kit.Small,
					Override: kit.Override{
						Leading: func() { ui.Icon(lucide.Trash2()).BaseStyle(s.Size(12)).AccessHidden(true) },
						Style:   []s.Attr{s.MinHeight(24), s.Height(24), s.Radius(999)},
					},
				}).OnClick(st.guard(tr("清除下载记录"), func() { st.removeDownload(r.ID) }))
			}
		})
	})
}

func statusTone(status downloadStatus) kit.BadgeTone {
	switch status {
	case downloadDone:
		return kit.BadgeGreen
	case downloadFailed:
		return kit.BadgeAmber
	default:
		return kit.BadgeSky
	}
}

// clearDownloads 清空记录（进行中的保留，避免丢掉正在下的）。
func (st *appState) clearDownloads() {
	kept := []downloadRecord{}
	for _, r := range st.downloads.Peek() {
		if r.Status == downloadRunning {
			kept = append(kept, r)
		}
	}
	st.downloads.Set(kept)
	st.persistDownloads()
	if len(kept) > 0 {
		st.setStatus(tr("下载记录已清空（进行中的保留）"))
	} else {
		st.setStatus(tr("下载记录已清空"))
	}
}

func (st *appState) removeDownload(id string) {
	kept := []downloadRecord{}
	for _, r := range st.downloads.Peek() {
		if r.ID != id {
			kept = append(kept, r)
		}
	}
	st.downloads.Set(kept)
	st.persistDownloads()
}

// openPath 用系统默认程序打开文件/目录；失败明示，不静默。
// Shell 调用放 goroutine，结果经 Window.Update 回主线程写状态。
func (st *appState) openPath(path string) {
	if path == "" {
		st.setStatus(tr("打开失败：路径为空"))
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				appendAppLog(tr("打开路径"), r)
				st.updateUI(func() {
					st.setStatus(trf("打开出错（已记录到 pagepack-app.log）：%v", r))
				})
			}
		}()
		err := mygo.Shell.OpenPath(path)
		st.updateUI(func() {
			if err != nil {
				st.setStatus(trf("打开失败：%s（%s）", err.Error(), path))
			} else {
				st.setStatus(trf("已打开：%s", path))
			}
		})
	}()
}

// revealPath 在资源管理器/Finder 里定位文件；文件已被删时
// 退而打开所在目录并明示。
func (st *appState) revealPath(path string) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				appendAppLog(tr("定位文件"), r)
				st.updateUI(func() {
					st.setStatus(trf("定位出错（已记录到 pagepack-app.log）：%v", r))
				})
			}
		}()
		if _, err := os.Stat(path); err != nil {
			dir := filepath.Dir(path)
			openErr := mygo.Shell.OpenPath(dir)
			st.updateUI(func() {
				if openErr != nil {
					st.setStatus(trf("文件已不在原处，打开目录也失败：%s", openErr.Error()))
				} else {
					st.setStatus(trf("文件已不在原处，已打开所在目录：%s", dir))
				}
			})
			return
		}
		err := mygo.Shell.RevealItem(path)
		st.updateUI(func() {
			if err != nil {
				st.setStatus(trf("定位文件失败：%s（%s）", err.Error(), path))
			}
		})
	}()
}

// updateUI 把信号写入切回主线程：统一经 dispatcher 投递到
// 应用窗口（视图挂载前排队重放）。goroutine/外部回调里直接
// Set 信号会与渲染竞态，禁止绕过这里。
func (st *appState) updateUI(fn func()) {
	st.disp.post("app", fn)
}
