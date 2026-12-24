package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/Cyenoch/mygoicons/lucide"
	kit "github.com/Cyenoch/mygoui/uiarc"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// downloadsButton 是顶栏「下载」胶囊按钮（38px 顶栏内 26px 高，
// 与刷新按钮一致）；进行中下载时文案带数量/进度。极简顶栏
// （地址栏关闭）同样显示。点击弹出/收起下载列表浮窗。
func (st *appState) downloadsButton() {
	btn := kit.Button(func() string { return downloadButtonLabel(st.downloads.Get()) },
		kit.ButtonOptions{
			Variant: kit.Secondary, Size: kit.Small,
			Override: kit.Override{
				Leading: func() { ui.Icon(lucide.Download()).BaseStyle(s.Size(13)).AccessHidden(true) },
				Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)},
			},
		})
	st.dlAnchor = btn
	st.dlAnchored = true
	btn.OnClick(st.guard("打开下载列表", st.toggleDownloads))
}

// toggleDownloads 点按钮开/关浮窗；异常时重置浮窗句柄，
// 下次点击可重试，不卡死在坏状态。
func (st *appState) toggleDownloads() {
	defer func() {
		if r := recover(); r != nil {
			st.dlFlyout = nil
			appendAppLog("切换下载列表", r)
			st.setStatus(fmt.Sprintf("打开下载列表出错（已记录到 pagepack-app.log）：%v", r))
		}
	}()
	if st.dlFlyout == nil {
		st.showDownloads()
		return
	}
	st.dlFlyout.Toggle()
}

// showDownloads 弹出下载列表浮窗（右上角锚定下载按钮，点外部
// 失焦关闭）。用原生 Flyout 窗口而非窗内 Popover：WebView 是
// 原生子窗口，窗内浮层会被它盖住。下载开始时自动调用。
func (st *appState) showDownloads() {
	defer func() {
		if r := recover(); r != nil {
			st.dlFlyout = nil
			appendAppLog("弹出下载列表", r)
			st.setStatus(fmt.Sprintf("打开下载列表出错（已记录到 pagepack-app.log）：%v", r))
		}
	}()
	if st.win == nil {
		return
	}
	if st.dlFlyout == nil {
		host, err := kit.NewFlyout(kit.FlyoutOptions{
			Parent: st.win,
			AnchorFunc: func() mygo.Rectangle {
				if st.dlAnchored {
					return kit.FlyoutAnchor(st.dlAnchor)
				}
				return mygo.Rectangle{}
			},
			Placement:     mygo.PlacementBottomEnd,
			Gap:           6,
			Width:         430,
			Height:        500,
			Focusable:     true,
			DismissOnBlur: true,
			Appearance:    st.appearance,
			Surface: &kit.FlyoutSurfaceOptions{
				Title: "下载",
				Body:  func() { st.downloadsPanel() },
			},
		})
		if err != nil {
			st.setStatus("打开下载列表失败：" + err.Error())
			return
		}
		st.dlFlyout = host
	}
	st.dlFlyout.Show()
}

// downloadsPanel 是浮窗内容：顶部打开下载目录/清空记录，
// 下面逐条记录（文件名、状态、保存完整路径、大小、时间）。
func (st *appState) downloadsPanel() {
	tokens := kit.CurrentTokens()
	ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
			ui.Text(func() string {
				if n := activeDownloads(st.downloads.Get()); n > 0 {
					return fmt.Sprintf("%d 条进行中 · 保存到系统「下载」目录", n)
				}
				return "保存到系统「下载」目录"
			}).BaseStyle(s.FontSize(11.5), s.SingleLine(true)).
				Style(s.TextColor(func() s.Color { return tokens().TextSecondary }))
			ui.Spacer()
			kit.Button("打开下载目录", kit.ButtonOptions{
				Variant: kit.Secondary, Size: kit.Small,
				Override: kit.Override{
					Leading: func() { ui.Icon(lucide.FolderOpen()).BaseStyle(s.Size(13)).AccessHidden(true) },
					Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)},
				},
			}).OnClick(st.guard("打开下载目录", func() { st.openPath(downloadsDir()) }))
			kit.Button("清空记录", kit.ButtonOptions{
				Variant: kit.Ghost, Size: kit.Small,
				Override: kit.Override{Style: []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)}},
			}).OnClick(st.guard("清空下载记录", st.clearDownloads))
		})
		ui.Show(func() bool { return len(st.downloads.Get()) == 0 }, func() {
			kit.EmptyState("还没有下载记录", kit.NoticeOptions{
				Description: "在页面里下载文件后，文件名、进度和保存路径会显示在这里。",
			})
		})
		ui.For(st.downloads, func(r downloadRecord) string { return r.ID },
			func(r downloadRecord) { st.downloadRow(r) })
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
			kit.Progress(frac, "下载进度", s.Width(s.Fill))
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
		ui.Text(meta).BaseStyle(s.FontSize(11.5), s.SingleLine(true)).
			Style(s.TextColor(func() s.Color { return tokens().TextMuted }))
		ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			if r.Status == downloadDone && r.Path != "" {
				kit.Button("打开文件", kit.ButtonOptions{
					Variant: kit.Secondary, Size: kit.Small,
					Override: kit.Override{
						Leading: func() { ui.Icon(lucide.ExternalLink()).BaseStyle(s.Size(12)).AccessHidden(true) },
						Style:   []s.Attr{s.MinHeight(24), s.Height(24), s.Radius(999)},
					},
				}).OnClick(st.guard("打开下载文件", func() { st.openPath(r.Path) }))
				kit.Button("打开所在文件夹", kit.ButtonOptions{
					Variant: kit.Ghost, Size: kit.Small,
					Override: kit.Override{
						Leading: func() { ui.Icon(lucide.FolderOpen()).BaseStyle(s.Size(12)).AccessHidden(true) },
						Style:   []s.Attr{s.MinHeight(24), s.Height(24), s.Radius(999)},
					},
				}).OnClick(st.guard("定位下载文件", func() { st.revealPath(r.Path) }))
			}
			if r.Status == downloadFailed {
				kit.Button("清除", kit.ButtonOptions{
					Variant: kit.Ghost, Size: kit.Small,
					Override: kit.Override{
						Leading: func() { ui.Icon(lucide.Trash2()).BaseStyle(s.Size(12)).AccessHidden(true) },
						Style:   []s.Attr{s.MinHeight(24), s.Height(24), s.Radius(999)},
					},
				}).OnClick(st.guard("清除下载记录", func() { st.removeDownload(r.ID) }))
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
		st.setStatus("下载记录已清空（进行中的保留）")
	} else {
		st.setStatus("下载记录已清空")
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
		st.setStatus("打开失败：路径为空")
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				appendAppLog("打开路径", r)
				st.updateUI(func() {
					st.setStatus(fmt.Sprintf("打开出错（已记录到 pagepack-app.log）：%v", r))
				})
			}
		}()
		err := mygo.Shell.OpenPath(path)
		st.updateUI(func() {
			if err != nil {
				st.setStatus("打开失败：" + err.Error() + "（" + path + "）")
			} else {
				st.setStatus("已打开：" + path)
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
				appendAppLog("定位文件", r)
				st.updateUI(func() {
					st.setStatus(fmt.Sprintf("定位出错（已记录到 pagepack-app.log）：%v", r))
				})
			}
		}()
		if _, err := os.Stat(path); err != nil {
			dir := filepath.Dir(path)
			openErr := mygo.Shell.OpenPath(dir)
			st.updateUI(func() {
				if openErr != nil {
					st.setStatus("文件已不在原处，打开目录也失败：" + openErr.Error())
				} else {
					st.setStatus("文件已不在原处，已打开所在目录：" + dir)
				}
			})
			return
		}
		err := mygo.Shell.RevealItem(path)
		st.updateUI(func() {
			if err != nil {
				st.setStatus("定位文件失败：" + err.Error() + "（" + path + "）")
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
