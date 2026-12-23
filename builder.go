package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	kit "github.com/Cyenoch/mygoui/uiarc"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type builderState struct {
	win *mygo.Window

	name      *ui.Signal[string]
	url       *ui.Signal[string]
	width     *ui.Signal[float64]
	height    *ui.Signal[float64]
	userAgent *ui.Signal[string]
	iconPath  *ui.Signal[string]
	outPath   *ui.Signal[string]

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
		name: ui.NewSignal("Muse"), url: ui.NewSignal("https://muse.ai"),
		width: ui.NewSignal(1180.0), height: ui.NewSignal(800.0),
		userAgent: ui.NewSignal(edgeUA), iconPath: ui.NewSignal(""),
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
		data, err := os.ReadFile(p)
		if err != nil {
			return cfg, fmt.Errorf("读取图标失败：%w", err)
		}
		if len(data) > 4<<20 {
			return cfg, fmt.Errorf("图标文件过大（上限 4 MiB）")
		}
		png, err := iconToPNG(data)
		if err != nil {
			return cfg, err
		}
		cfg.IconPNG = png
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
	b.statusOK.Set(true)
	b.status.Set(fmt.Sprintf("打包成功：%s（%.1f MiB）。双击即可运行；未签名，首次运行需在 SmartScreen 里放行。",
		out, float64(size)/(1<<20)))
}

func (b *builderState) pickIcon() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: b.win, Title: "选择图标（PNG/ICO）",
			Filters: []mygo.FileFilter{{Name: "图标", Extensions: []string{"png", "ico"}}},
		})
		if err == nil && len(paths) > 0 {
			b.iconPath.Set(paths[0])
		}
	}()
}

func (b *builderState) pickOutput() {
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: b.win, Title: "打包输出",
			DefaultPath: b.outPath.Peek(),
			Filters:     []mygo.FileFilter{{Name: "程序", Extensions: []string{"exe", "*"}}},
		})
		if err == nil && path != "" {
			b.outPath.Set(path)
		}
	}()
}

func runBuilder() {
	b := newBuilderState()
	appearance := kit.NewAppearance(false, kit.Neutral)
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(kit.WindowOptions(kit.WindowChrome{
			Title: "PagePack — 网页打包", Width: 960, Height: 760,
			MinWidth: 560, MinHeight: 560, Appearance: appearance,
			Content: ui.View(func() { b.view(appearance) }),
		}))
		b.win = win
		_ = win.SetIcon(defaultIconPNG())
	})
	_ = mygo.App.Run()
}

// field 是填满栏宽的表单字段（标签+控件+说明）。
func field(label, desc string, control func()) {
	kit.Field(label, kit.FieldOptions{Description: desc, Style: []s.Attr{s.Grow(1)}}, control)
}

// column 是两栏布局中的一栏：宽屏并排、窄窗自动换行成单栏。
func column(content func()) {
	ui.Column().Style(s.Grow(1), s.Basis(400), s.MinWidth(300), s.Gap(16)).Children(content)
}

func (b *builderState) view(appearance *kit.Appearance) {
	kit.KitProvider(appearance, func() {
		ui.Column().Style(s.Grow(1)).Children(func() {
			// 页眉固定。
			ui.Column().Style(s.Padding(20, 24, 4, 24), s.Gap(4)).Children(func() {
				ui.Text("PagePack").Style(s.FontSize(22), s.FontWeight(700))
				ui.Text("把网页打包成独立桌面程序：填好信息，点底部「打包」生成 exe。代理密码会明文写进生成的程序，请勿把带凭据的产物分享给他人。").
					Style(s.FontSize(12))
			})
			// 表单区滚动：两栏卡片，窄窗换行单栏，不截断。
			ui.ScrollView().Style(s.Grow(1)).Children(func() {
				ui.Row().Style(s.Wrap(true), s.Gap(16), s.Padding(16, 24)).Children(func() {
					column(func() {
						kit.Card("应用信息", kit.CardOptions{}, func() {
							ui.Column().Style(s.Gap(14)).Children(func() {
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
									"用于窗口与托盘图标；exe 文件图标是构建时资源，尾部配置无法替换",
									func() {
										ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
											ui.Column().Style(s.Grow(1)).Children(func() {
												kit.TextInput(b.iconPath, kit.InputOptions{Placeholder: "不填则用默认图标"})
											})
											kit.Button("选择…", kit.ButtonOptions{Variant: kit.Secondary}).OnClick(b.pickIcon)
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
						kit.Card("网络代理", kit.CardOptions{}, func() {
							ui.Column().Style(s.Gap(14)).Children(func() {
								field("代理类型", "", func() {
									kit.SegmentedControl(b.proxyKind, kit.Choices{Label: "代理类型", Items: []kit.Choice{
										{Label: "直连"}, {Label: "HTTP"}, {Label: "SOCKS5"},
									}})
								})
								ui.Show(func() bool { return b.proxyKind.Get() != 0 }, func() {
									ui.Column().Style(s.Gap(14)).Children(func() {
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
						kit.Card("选项", kit.CardOptions{}, func() {
							ui.Column().Style(s.Gap(12)).Children(func() {
								kit.Switch(b.showBar, "显示地址栏", kit.CheckOptions{})
								kit.Switch(b.tray, "托盘图标（关窗最小化到托盘）", kit.CheckOptions{})
								kit.Switch(b.single, "单实例运行", kit.CheckOptions{})
							})
						})
					})
				})
			})
			// 底部固定：状态提示 + 输出路径 + 打包按钮，不随滚动消失。
			kit.Separator()
			ui.Column().Style(s.Padding(12, 24, 16, 24), s.Gap(10)).Children(func() {
				ui.Show(func() bool { return b.status.Get() != "" }, func() {
					title := "打包失败"
					if b.statusOK.Peek() {
						title = "完成"
					}
					kit.Alert(title, kit.NoticeOptions{Description: b.status.Peek()})
				})
				ui.Row().Style(s.Gap(10), s.Align(s.End)).Children(func() {
					field("输出路径", "", func() {
						kit.TextInput(b.outPath, kit.InputOptions{})
					})
					kit.Button("选择…", kit.ButtonOptions{Variant: kit.Secondary}).OnClick(b.pickOutput)
					kit.Button("打包", kit.ButtonOptions{Variant: kit.Primary, Size: kit.Large}).OnClick(b.pack)
				})
			})
		})
	})
}
