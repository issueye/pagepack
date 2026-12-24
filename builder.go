package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/Cyenoch/mygoicons/lucide"
	kit "github.com/Cyenoch/mygoui/uiarc"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/learningdog1/pagepack/assets"
)

// builderVersion 是构建器版本（关于页展示）。
const builderVersion = "0.2.0"

// logoBitmap 是侧栏品牌与关于页的 Logo 位图（PNG 而非 SVG：
// 避免部分平台 SVG 渲染成黑块；白底圆角在深色模式下也可见）。
var logoBitmap, _ = ui.DecodeBitmap(assets.Logo128PNG)

// 构建器界面参考 mygoui 的 Kanban Board 屏（Linear 风格）：
// 左侧边栏导航、顶部栏标题+右侧主按钮、浅灰底+白卡片、
// 圆角、胶囊单选、细边框、克制排版。复用 kit.Scaffold /
// SidebarWith / TitleBar 与 gallery 的 screenAppScaffold 布局方式。
type builderState struct {
	win *mygo.Window

	nav       *ui.Signal[string] // new / history / about
	collapsed *ui.Signal[bool]
	history   *ui.Signal[[]historyEntry]

	name        *ui.Signal[string]
	url         *ui.Signal[string]
	width       *ui.Signal[float64]
	height      *ui.Signal[float64]
	userAgent   *ui.Signal[string]
	iconPath    *ui.Signal[string]
	iconPreview *ui.Signal[*ui.Bitmap]
	iconInfo    *ui.Signal[string]
	outPath     *ui.Signal[string]

	proxyKind *ui.Signal[int] // 0 直连 1 HTTP 2 SOCKS5
	proxyHost *ui.Signal[string]
	proxyPort *ui.Signal[string]
	proxyUser *ui.Signal[string]
	proxyPass *ui.Signal[string]

	showBar  *ui.Signal[bool]
	tray     *ui.Signal[bool]
	single   *ui.Signal[bool]
	status   *ui.Signal[string]
	statusOK *ui.Signal[bool]
}

func newBuilderState() *builderState {
	home, _ := os.UserHomeDir()
	return &builderState{
		nav: ui.NewSignal("new"), collapsed: ui.NewSignal(false),
		history: ui.NewSignalFunc(loadHistory(historyPath()), nil),
		name:    ui.NewSignal("Muse"), url: ui.NewSignal("https://muse.ai"),
		width: ui.NewSignal(1180.0), height: ui.NewSignal(800.0),
		userAgent: ui.NewSignal(edgeUA), iconPath: ui.NewSignal(""),
		iconPreview: ui.NewSignal[*ui.Bitmap](nil), iconInfo: ui.NewSignal(""),
		outPath:   ui.NewSignal(filepath.Join(home, "Muse.exe")),
		proxyKind: ui.NewSignal(0), proxyHost: ui.NewSignal("127.0.0.1"),
		proxyPort: ui.NewSignal("7890"), proxyUser: ui.NewSignal(""),
		proxyPass: ui.NewSignal(""),
		showBar:   ui.NewSignal(false), tray: ui.NewSignal(true),
		single: ui.NewSignal(true), status: ui.NewSignal(""),
		statusOK: ui.NewSignal(false),
	}
}

func (b *builderState) config() (AppConfig, error) {
	cfg := AppConfig{
		Name: strings.TrimSpace(b.name.Peek()), URL: strings.TrimSpace(b.url.Peek()),
		Width: int(b.width.Peek()), Height: int(b.height.Peek()),
		UserAgent:      strings.TrimSpace(b.userAgent.Peek()),
		ShowAddressBar: b.showBar.Peek(), Tray: b.tray.Peek(),
		SingleInstance: b.single.Peek(),
	}
	switch b.proxyKind.Peek() {
	case 1:
		cfg.Proxy.Type = ProxyHTTP
	case 2:
		cfg.Proxy.Type = ProxySOCKS5
	default:
		cfg.Proxy.Type = ProxyDirect
	}
	if cfg.Proxy.Enabled() {
		port, err := strconv.Atoi(strings.TrimSpace(b.proxyPort.Peek()))
		if err != nil {
			return cfg, fmt.Errorf("代理端口需为数字")
		}
		cfg.Proxy.Host = strings.TrimSpace(b.proxyHost.Peek())
		cfg.Proxy.Port = port
		cfg.Proxy.Username = strings.TrimSpace(b.proxyUser.Peek())
		cfg.Proxy.Password = b.proxyPass.Peek()
	}
	if p := strings.TrimSpace(b.iconPath.Peek()); p != "" {
		icon, err := loadIconFile(p)
		if err != nil {
			return cfg, err
		}
		cfg.IconPNG = icon.PNG
	}
	cfg.defaults()
	if u, err := normalizeURL(cfg.URL); err == nil {
		cfg.URL = u
	}
	return cfg, cfg.Validate()
}

func (b *builderState) fail(format string, args ...any) {
	b.statusOK.Set(false)
	b.status.Set(fmt.Sprintf(format, args...))
}

// updateUI 把信号写入切回主线程。beta.14 保留模式下 ui 的一切
// 都在主线程跑（ui/doc.go），goroutine 里直接 Set 信号会与
// 渲染竞态甚至崩掉进程——文件对话框回调必须经 Window.Update。
func (b *builderState) updateUI(fn func()) {
	if b.win != nil {
		b.win.Update(fn)
		return
	}
	fn()
}

func (b *builderState) failAsync(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	b.updateUI(func() {
		b.statusOK.Set(false)
		b.status.Set(msg)
	})
}

// builderLogPath 是构建器日志（exe 同目录），panic 兜底写这里。
func builderLogPath() string {
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), "pagepack-builder.log")
	}
	return "pagepack-builder.log"
}

func appendBuilderLog(context string, recovered any) {
	line := fmt.Sprintf("[%s] %s panic: %v\n%s\n",
		time.Now().Format(time.RFC3339), context, recovered, debug.Stack())
	f, err := os.OpenFile(builderLogPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line)
}

// guard 包住主线程事件处理：panic 时写日志+状态栏明示，不静默死掉。
func (b *builderState) guard(name string, fn func()) func() {
	return func() {
		defer func() {
			if r := recover(); r != nil {
				appendBuilderLog(name, r)
				b.fail("%s出错（已记录到 pagepack-builder.log）：%v", name, r)
			}
		}()
		fn()
	}
}

// guardAsync 是 goroutine 版：恢复后经主线程更新状态栏。
func (b *builderState) guardAsync(name string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			appendBuilderLog(name, r)
			b.failAsync("%s出错（已记录到 pagepack-builder.log）：%v", name, r)
		}
	}()
	fn()
}

func (b *builderState) pack() {
	cfg, err := b.config()
	if err != nil {
		b.fail("%s", err.Error())
		return
	}
	out := strings.TrimSpace(b.outPath.Peek())
	if out == "" {
		b.fail("输出路径不能为空")
		return
	}
	size, err := packApp(cfg, out)
	if err != nil {
		b.fail("打包失败：%s", err.Error())
		return
	}
	entries, herr := appendHistory(historyPath(), historyEntry{
		Time: time.Now(), Name: cfg.Name, URL: cfg.URL,
		Out: out, Size: size, Proxy: cfg.Proxy.summary(),
	})
	b.history.Set(entries)
	msg := fmt.Sprintf("打包成功：%s（%.1f MiB）。双击即可运行；未签名，首次运行需在 SmartScreen 里放行。",
		out, float64(size)/(1<<20))
	if herr != nil {
		msg += fmt.Sprintf("（记录历史失败：%s）", herr.Error())
	}
	b.statusOK.Set(true)
	b.status.Set(msg)
}

func (b *builderState) pickIcon() {
	go b.guardAsync("选择图标", func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: b.win, Title: "选择图标（PNG/ICO）",
			Filters: []mygo.FileFilter{{Name: "图标", Extensions: []string{"png", "ico"}}},
		})
		if err != nil {
			b.failAsync("打开图标选择框失败：%s", err.Error())
			return
		}
		if len(paths) == 0 {
			return // 用户取消
		}
		path := paths[0]
		// 先在 goroutine 里完整校验+生成缩略图，坏图不进表单。
		icon, err := loadIconFile(path)
		if err != nil {
			b.failAsync("%s", err.Error())
			return
		}
		b.updateUI(func() {
			bitmap, err := ui.DecodeBitmapScaled(icon.Thumb, iconThumbSize)
			if err != nil {
				b.fail("图标预览解码失败：%s", err.Error())
				return
			}
			b.iconPath.Set(path)
			b.iconPreview.Set(bitmap)
			b.iconInfo.Set(fmt.Sprintf("%s · %d×%d", filepath.Base(path), icon.Width, icon.Height))
			b.statusOK.Set(true)
			b.status.Set("图标已选择：" + filepath.Base(path))
		})
	})
}

func (b *builderState) clearIcon() {
	b.iconPath.Set("")
	b.iconPreview.Set(nil)
	b.iconInfo.Set("")
}

func (b *builderState) pickOutput() {
	go b.guardAsync("选择输出路径", func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: b.win, Title: "打包输出",
			DefaultPath: b.outPath.Peek(),
			Filters:     []mygo.FileFilter{{Name: "程序", Extensions: []string{"exe", "*"}}},
		})
		if err != nil {
			b.failAsync("打开保存框失败：%s", err.Error())
			return
		}
		if path != "" {
			b.updateUI(func() { b.outPath.Set(path) })
		}
	})
}

func runBuilder() {
	defer func() {
		if r := recover(); r != nil {
			appendBuilderLog("构建器", r)
			panic(r) // 已留日志，再向上抛，不假装无事
		}
	}()
	b := newBuilderState()
	mygo.App.WhenReady(func() {
		// 深浅色跟随系统：初始取系统外观，系统变化时同步。
		appearance := kit.NewAppearance(mygo.Theme.IsDark(), kit.Neutral)
		mygo.Theme.OnUpdated(func() {
			appearance.Dark.Set(mygo.Theme.IsDark())
		})
		win := mygo.NewWindow(kit.WindowOptions(kit.WindowChrome{
			Title: "PagePack — 网页打包", Width: 1060, Height: 760,
			MinWidth: 720, MinHeight: 560, Appearance: appearance,
			Content: ui.View(func() { b.view(appearance) }),
		}))
		b.win = win
		_ = win.SetIcon(assets.Logo256PNG)
		_ = mygo.App.Dock.SetIcon(assets.LogoPNG)
	})
	_ = mygo.App.Run()
}

// field 是填满栏宽的表单字段（标签+控件+说明）。
func field(label, desc string, control func()) {
	kit.Field(label, kit.FieldOptions{Description: desc, Style: []s.Attr{s.Grow(1)}}, control)
}

// column 是卡片两栏布局中的一栏：宽屏并排、窄窗自动换行成单栏。
func column(content func()) {
	ui.Column().Style(s.Grow(1), s.Basis(380), s.MinWidth(300), s.Gap(12)).Children(content)
}

// card 是参考 Kanban 列/卡的白卡片：细边框、圆角、克制标题。
func card(title, desc string, content func()) {
	kit.Card(title, kit.CardOptions{
		Description: desc,
		Style:       []s.Attr{s.Padding(16), s.Gap(12), s.Radius(12)},
	}, content)
}

// pillOption 复刻 gallery 的胶囊筛选（renderPillOption）：
// 选中黑底白字，未选中白底细边框。
func pillOption(label string, active func() bool, onClick func()) {
	tokens := kit.CurrentTokens()
	ui.ButtonBase().Role(ui.RoleRadio).Label(label).Checked(active).
		BaseStyle(
			s.MinHeight(28), s.Height(28), s.Padding(0, 12), s.Radius(999),
			s.BorderWidth(1), s.Align(s.Center), s.Justify(s.Center),
			s.NoShrink(true), s.Cursor(s.CursorPointer),
		).
		Style(s.Dynamic(func() s.Attr {
			t := tokens()
			if active() {
				return s.Of(s.Background(t.Foreground), s.BorderColor(t.Foreground), s.TextColor(t.Background))
			}
			return s.Of(
				s.Background(t.Surface), s.BorderColor(t.Border), s.TextColor(t.TextSecondary),
				s.Hover(s.TextColor(t.Foreground), s.BorderColor(t.BorderStrong)),
			)
		})).
		OnClick(onClick).
		Children(func() {
			ui.Text(label).BaseStyle(s.FontSize(12.5), s.FontWeight(kit.TypeScale.LabelWeight), s.NoWrap(true))
		})
}

// switchRow 是整齐的开关行：左标题+说明，右开关。
func switchRow(on *ui.Signal[bool], title, desc string) {
	tokens := kit.CurrentTokens()
	ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(title).BaseStyle(s.FontSize(13), s.FontWeight(kit.TypeScale.LabelWeight)).
				Style(s.TextColor(func() s.Color { return tokens().Foreground }))
			if desc != "" {
				ui.Text(desc).BaseStyle(s.FontSize(11.5)).
					Style(s.TextColor(func() s.Color { return tokens().TextMuted }))
			}
		})
		kit.Switch(on, title, kit.CheckOptions{})
	})
}

func (b *builderState) pageTitle() string {
	switch b.nav.Get() {
	case "history":
		return "打包记录"
	case "about":
		return "关于"
	default:
		return "新建打包"
	}
}

func (b *builderState) view(appearance *kit.Appearance) {
	tokens := kit.CurrentTokens()
	kit.KitProvider(appearance, func() {
		kit.Scaffold(kit.ScaffoldOptions{
			SidebarWidth:     ui.NewSignal[float32](188),
			SidebarLimits:    ui.SplitLimits{FirstMin: 156, FirstMax: 240, SecondMin: 420},
			SidebarCollapsed: b.collapsed,
			CompactWidth:     860,
			StartBar: kit.TitleBarOptions{
				MinHeight: 38,
				Leading: func() {
					ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(7)).Children(func() {
						ui.Image(logoBitmap).BaseStyle(s.Size(20), s.Radius(5)).AccessHidden(true)
						ui.Text("PagePack").BaseStyle(s.FontSize(13), s.FontWeight(kit.TypeScale.LabelWeight), s.SingleLine(true)).
							Style(s.TextColor(func() s.Color { return tokens().Foreground }))
					})
				},
			},
			TitleBar: kit.TitleBarOptions{
				MinHeight: 38,
				Leading: func() {
					kit.SidebarToggle(b.collapsed, "切换侧边栏", kit.Override{})
					ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text(func() string { return b.pageTitle() }).
							BaseStyle(s.FontSize(13.5), s.FontWeight(kit.TypeScale.HeadingWeight), s.SingleLine(true)).
							Style(s.TextColor(func() s.Color { return tokens().Foreground }))
						ui.Show(func() bool { return b.nav.Get() == "new" }, func() {
							ui.Text("把网页打包成独立桌面程序").
								BaseStyle(s.FontSize(11.5), s.NoWrap(true)).
								Style(s.TextColor(func() s.Color { return tokens().TextMuted }))
						})
					})
				},
				Trailing: func() {
					ui.Show(func() bool { return b.nav.Get() == "new" }, func() {
						kit.Button("打包", kit.ButtonOptions{
							Variant: kit.Primary, Size: kit.Small,
							Override: kit.Override{
								Leading: func() { ui.Icon(lucide.PackageOpen()).BaseStyle(s.Size(13)).AccessHidden(true) },
								Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(9)},
							},
						}).OnClick(b.guard("打包", b.pack))
					})
				},
			},
			Sidebar: func() {
				kit.SidebarWith(b.nav, "PagePack 导航", kit.SidebarOptions{
					Borderless: true, FadeEdges: true,
					Style: []s.Attr{s.Width(s.Fill), s.Grow(1), s.MinHeight(0)},
				}, func(sidebar *kit.SidebarItems) {
					sidebar.Item("new", "新建打包", kit.SidebarItemOptions{Icon: lucide.Plus()})
					sidebar.Item("history", "打包记录", kit.SidebarItemOptions{
						Icon: lucide.History(),
						Trailing: func() {
							ui.Show(func() bool { return len(b.history.Get()) > 0 }, func() {
								kit.BadgeWith(func() string {
									return strconv.Itoa(len(b.history.Get()))
								}, kit.BadgeOptions{})
							})
						},
					})
					ui.Text("工具").BaseStyle(s.FontSize(11), s.FontWeight(kit.TypeScale.LabelWeight), s.Padding(10, 10, 4, 10)).
						Style(s.TextColor(func() s.Color { return tokens().TextMuted }))
					sidebar.Item("about", "关于", kit.SidebarItemOptions{Icon: lucide.Info()})
				})
			},
			Content: func() {
				ui.Show(func() bool { return b.nav.Get() == "new" }, func() { b.newPage() })
				ui.Show(func() bool { return b.nav.Get() == "history" }, func() { b.historyPage() })
				ui.Show(func() bool { return b.nav.Get() == "about" }, func() { b.aboutPage() })
			},
			StatusBar: func() {
				kit.StatusBar("状态", func() {
					ui.Text(func() string {
						if msg := b.status.Get(); msg != "" {
							return msg
						}
						return "就绪"
					}).BaseStyle(s.FontSize(11.5), s.SingleLine(true), s.MinWidth(0))
				})
			},
		})
	})
}

// newPage 是新建打包页：浅灰底 + 白卡片分组，底部状态提示保留。
func (b *builderState) newPage() {
	kit.ScrollArea(kit.ScrollAreaOptions{
		Label: "新建打包表单", FadeEdges: true, FadeColor: s.Palette.Background,
		Style: []s.Attr{s.Grow(1), s.Width(s.Fill), s.MinHeight(0)},
	}, func() {
		ui.Column().Style(s.Padding(12), s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Wrap(true), s.Gap(12), s.Align(s.Start)).Children(func() {
				column(func() {
					card("应用信息", "", func() {
						ui.Column().Style(s.Gap(12)).Children(func() {
							field("应用名", "", func() {
								kit.TextInput(b.name, kit.InputOptions{Placeholder: "Muse"})
							})
							field("起始 URL", "", func() {
								kit.TextInput(b.url, kit.InputOptions{Placeholder: "https://muse.ai"})
							})
							ui.Row().Style(s.Gap(12)).Children(func() {
								field("窗口宽", "", func() {
									kit.NumberInput(b.width, kit.NumberOptions{Min: 320, Max: 7680, Step: 10})
								})
								field("窗口高", "", func() {
									kit.NumberInput(b.height, kit.NumberOptions{Min: 240, Max: 4320, Step: 10})
								})
							})
							field("图标（可选，PNG/ICO）",
								"用于窗口与托盘图标，不填则用 PagePack Logo；exe 文件图标固定为 PagePack Logo",
								func() {
									ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
										ui.Column().Style(s.Grow(1)).Children(func() {
											kit.TextInput(b.iconPath, kit.InputOptions{Placeholder: "不填则用 PagePack Logo"})
										})
										kit.Button("选择…", kit.ButtonOptions{Variant: kit.Secondary, Size: kit.Small}).OnClick(b.guard("选择图标", b.pickIcon))
									})
									ui.Show(func() bool { return b.iconPreview.Get() != nil }, func() {
										ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
											ui.Image(func() ui.ImageSource {
												if bmp := b.iconPreview.Get(); bmp != nil {
													return bmp
												}
												return nil
											}).BaseStyle(s.Size(40), s.Radius(8)).AccessHidden(true)
											ui.Text(func() string { return b.iconInfo.Get() }).
												BaseStyle(s.FontSize(11.5), s.SingleLine(true))
											kit.Button("清除", kit.ButtonOptions{Variant: kit.Ghost, Size: kit.Small}).OnClick(b.guard("清除图标", b.clearIcon))
										})
									})
								})
							field("UserAgent",
								"默认标准 Edge UA（嵌入式 UA 可能被站点白屏拦截）",
								func() {
									kit.TextInput(b.userAgent, kit.InputOptions{})
								})
						})
					})
				})
				column(func() {
					card("网络代理", "代理密码会明文写进生成的程序，请勿把带凭据的产物分享给他人", func() {
						ui.Column().Style(s.Gap(12)).Children(func() {
							ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
								for i, label := range []string{"直连", "HTTP", "SOCKS5"} {
									kind := i
									pillOption(label,
										func() bool { return b.proxyKind.Get() == kind },
										func() { b.proxyKind.Set(kind) })
								}
							})
							ui.Show(func() bool { return b.proxyKind.Get() != 0 }, func() {
								ui.Column().Style(s.Gap(12)).Children(func() {
									ui.Row().Style(s.Gap(12)).Children(func() {
										field("代理主机", "", func() {
											kit.TextInput(b.proxyHost, kit.InputOptions{Placeholder: "127.0.0.1"})
										})
										field("端口", "", func() {
											kit.TextInput(b.proxyPort, kit.InputOptions{Placeholder: "7890"})
										})
									})
									ui.Row().Style(s.Gap(12)).Children(func() {
										field("用户名（可选）", "", func() {
											kit.TextInput(b.proxyUser, kit.InputOptions{})
										})
										field("密码（可选）", "", func() {
											kit.PasswordInput(b.proxyPass, kit.PasswordOptions{})
										})
									})
									ui.Show(func() bool { return b.proxyKind.Get() == 2 }, func() {
										kit.Alert("SOCKS5 认证限制", kit.NoticeOptions{
											Description: "WebView2/Chromium 不支持 SOCKS5 用户名密码认证；带认证的 SOCKS5 请先经本地工具（如 Clash 本地端口）转发为无认证。HTTP 代理认证可直接填。",
										})
									})
								})
							})
						})
					})
					card("选项", "", func() {
						ui.Column().Style(s.Gap(10)).Children(func() {
							switchRow(b.showBar, "显示地址栏", "应用内保留地址输入与导航")
							kit.Separator()
							switchRow(b.tray, "托盘图标", "关窗最小化到托盘")
							kit.Separator()
							switchRow(b.single, "单实例运行", "重复启动唤醒已有窗口")
						})
					})
				})
			})
			card("输出", "", func() {
				ui.Row().Style(s.Gap(10), s.Align(s.End)).Children(func() {
					field("输出路径", "", func() {
						kit.TextInput(b.outPath, kit.InputOptions{})
					})
					kit.Button("选择…", kit.ButtonOptions{Variant: kit.Secondary, Size: kit.Small}).OnClick(b.guard("选择输出路径", b.pickOutput))
					kit.Button("打包", kit.ButtonOptions{
						Variant: kit.Primary, Size: kit.Small,
						Override: kit.Override{
							Leading: func() { ui.Icon(lucide.PackageOpen()).BaseStyle(s.Size(13)).AccessHidden(true) },
							Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(9)},
						},
					}).OnClick(b.guard("打包", b.pack))
				})
			})
			ui.Show(func() bool { return b.status.Get() != "" }, func() {
				title := "打包失败"
				if b.statusOK.Peek() {
					title = "完成"
				}
				kit.Alert(title, kit.NoticeOptions{Description: b.status.Peek()})
			})
		})
	})
}

// historyPage 列出本机打包历史（exe 同目录 history.json，不含代理密码）。
func (b *builderState) historyPage() {
	tokens := kit.CurrentTokens()
	kit.ScrollArea(kit.ScrollAreaOptions{
		Label: "打包记录", FadeEdges: true, FadeColor: s.Palette.Background,
		Style: []s.Attr{s.Grow(1), s.Width(s.Fill), s.MinHeight(0)},
	}, func() {
		ui.Column().Style(s.Padding(12), s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Show(func() bool { return len(b.history.Get()) == 0 }, func() {
				card("", "", func() {
					kit.EmptyState("还没有打包记录", kit.NoticeOptions{
						Description: "在「新建打包」里完成一次打包后，记录会显示在这里。",
					})
				})
			})
			ui.For(b.history, func(e historyEntry) string {
				return e.Time.Format(time.RFC3339Nano) + "|" + e.Out
			}, func(e historyEntry) {
				card("", "", func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Width(s.Fill)).Children(func() {
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
							ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
								ui.Text(e.Name).BaseStyle(s.FontSize(13.5), s.FontWeight(kit.TypeScale.LabelWeight), s.SingleLine(true)).
									Style(s.TextColor(func() s.Color { return tokens().Foreground }))
								kit.BadgeWith(e.Proxy, kit.BadgeOptions{Pill: true})
							})
							ui.Text(e.URL).BaseStyle(s.FontSize(11.5), s.SingleLine(true)).
								Style(s.TextColor(func() s.Color { return tokens().TextSecondary }))
							ui.Text(fmt.Sprintf("%s · %.1f MiB · %s",
								e.Time.Format("2006-01-02 15:04"), float64(e.Size)/(1<<20), e.Out)).
								BaseStyle(s.FontSize(11.5), s.SingleLine(true)).
								Style(s.TextColor(func() s.Color { return tokens().TextMuted }))
						})
						kit.Button("复用", kit.ButtonOptions{Variant: kit.Secondary, Size: kit.Small}).OnClick(func() {
							b.name.Set(e.Name)
							b.url.Set(e.URL)
							b.outPath.Set(e.Out)
							b.nav.Set("new")
						})
					})
				})
			})
			ui.Show(func() bool { return len(b.history.Get()) > 0 }, func() {
				ui.Row().Style(s.Justify(s.End)).Children(func() {
					kit.Button("清空记录", kit.ButtonOptions{Variant: kit.Ghost, Size: kit.Small}).OnClick(func() {
						if err := clearHistory(historyPath()); err != nil {
							b.fail("清空记录失败：%s", err.Error())
							return
						}
						b.history.Set(nil)
						b.statusOK.Set(true)
						b.status.Set("打包记录已清空")
					})
				})
			})
		})
	})
}

// aboutPage 是版本与说明。
func (b *builderState) aboutPage() {
	tokens := kit.CurrentTokens()
	kit.ScrollArea(kit.ScrollAreaOptions{
		Label: "关于 PagePack", FadeEdges: true, FadeColor: s.Palette.Background,
		Style: []s.Attr{s.Grow(1), s.Width(s.Fill), s.MinHeight(0)},
	}, func() {
		ui.Column().Style(s.Padding(12), s.Gap(12), s.Width(s.Fill), s.MaxWidth(720)).Children(func() {
			card("PagePack", "把网页打包成独立桌面程序", func() {
				ui.Column().Style(s.Gap(8)).Children(func() {
					ui.Image(logoBitmap).BaseStyle(s.Size(64), s.Radius(14)).AccessHidden(true)
					ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text("版本").BaseStyle(s.FontSize(12.5)).
							Style(s.TextColor(func() s.Color { return tokens().TextMuted }))
						kit.BadgeWith(builderVersion, kit.BadgeOptions{Pill: true})
					})
					ui.Text("技术栈：Go + egoist/mygo + Cyenoch/mygoui（uiarc 组件）。界面参考 mygoui 的 Kanban Board 屏。").
						BaseStyle(s.FontSize(12.5))
					ui.Text("原理：单二进制双模式。无内嵌配置时是构建器；打包 = 复制自身二进制 + 尾部追加配置块，生成的程序读尾部配置以应用模式运行（WebView 打开配置的 URL）。").
						BaseStyle(s.FontSize(12.5))
				})
			})
			card("限制", "", func() {
				ui.Column().Style(s.Gap(8)).Children(func() {
					for _, line := range []string{
						"exe 文件图标固定为 PagePack Logo（构建时 PE 资源）；自定义图标只用于窗口与托盘。",
						"Chromium/WebView2 不支持 SOCKS5 用户名密码认证；带认证的 SOCKS5 先经本地工具转发为无认证。",
						"macOS 上 WKWebView 不读代理环境变量，走系统代理。",
						"生成的程序未签名，Windows SmartScreen / macOS Gatekeeper 首次运行需手动放行。",
						"代理密码明文写进生成程序的尾部配置，带凭据的产物不要分享给他人。",
						"Windows 需 WebView2 Runtime（Win10/11 一般自带）。",
					} {
						ui.Text("· " + line).BaseStyle(s.FontSize(12.5))
					}
				})
			})
		})
	})
}
