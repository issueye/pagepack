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
			Title: "PagePack — 网页打包", Width: 720, Height: 860,
			MinWidth: 560, MinHeight: 640, Appearance: appearance,
			Content: ui.View(func() { b.view(appearance) }),
		}))
		b.win = win
		_ = win.SetIcon(defaultIconPNG())
	})
	_ = mygo.App.Run()
}

func (b *builderState) view(appearance *kit.Appearance) {
	kit.KitProvider(appearance, func() {
		ui.ScrollView().Style(s.Grow(1)).Children(func() {
			kit.Surface(func() {
				ui.Text("PagePack").Style(s.FontSize(22), s.FontWeight(700))
				ui.Text("把网页打包成独立桌面程序：填好下面信息，点「打包」生成 exe。代理密码会明文写进生成的程序，请勿把带凭据的产物分享给他人。").
					Style(s.FontSize(12))
				kit.Field("应用名", kit.FieldOptions{}, func() {
					kit.TextInput(b.name, kit.InputOptions{Placeholder: "Muse"})
				})
				kit.Field("起始 URL", kit.FieldOptions{}, func() {
					kit.TextInput(b.url, kit.InputOptions{Placeholder: "https://muse.ai"})
				})
				ui.Row().Style(s.Gap(12)).Children(func() {
					kit.Field("窗口宽", kit.FieldOptions{}, func() {
						kit.NumberInput(b.width, kit.NumberOptions{Min: 320, Max: 7680, Step: 10})
					})
					kit.Field("窗口高", kit.FieldOptions{}, func() {
						kit.NumberInput(b.height, kit.NumberOptions{Min: 240, Max: 4320, Step: 10})
					})
				})
				kit.Field("图标（可选，PNG/ICO）", kit.FieldOptions{
					Description: "用于窗口与托盘图标；exe 文件图标是构建时资源，尾部配置无法替换",
				}, func() {
					ui.Row().Style(s.Gap(8)).Children(func() {
						kit.TextInput(b.iconPath, kit.InputOptions{Placeholder: "不填则用默认图标"})
						kit.Button("选择…", kit.ButtonOptions{Variant: kit.Secondary}).OnClick(b.pickIcon)
					})
				})
				kit.Field("UserAgent", kit.FieldOptions{
					Description: "默认标准 Edge UA（嵌入式 UA 可能被站点白屏拦截）",
				}, func() {
					kit.TextInput(b.userAgent, kit.InputOptions{})
				})
				kit.Field("网络代理", kit.FieldOptions{}, func() {
					kit.SegmentedControl(b.proxyKind, kit.Choices{Label: "代理类型", Items: []kit.Choice{
						{Label: "直连"}, {Label: "HTTP"}, {Label: "SOCKS5"},
					}})
				})
				ui.Show(func() bool { return b.proxyKind.Get() != 0 }, func() {
					ui.Row().Style(s.Gap(12)).Children(func() {
						kit.Field("代理主机", kit.FieldOptions{}, func() {
							kit.TextInput(b.proxyHost, kit.InputOptions{Placeholder: "127.0.0.1"})
						})
						kit.Field("端口", kit.FieldOptions{}, func() {
							kit.TextInput(b.proxyPort, kit.InputOptions{Placeholder: "7890"})
						})
					})
					ui.Row().Style(s.Gap(12)).Children(func() {
						kit.Field("用户名（可选）", kit.FieldOptions{}, func() {
							kit.TextInput(b.proxyUser, kit.InputOptions{})
						})
						kit.Field("密码（可选）", kit.FieldOptions{}, func() {
							kit.PasswordInput(b.proxyPass, kit.PasswordOptions{})
						})
					})
					ui.Show(func() bool { return b.proxyKind.Get() == 2 }, func() {
						kit.Alert("SOCKS5 认证限制", kit.NoticeOptions{
							Description: "WebView2/Chromium 不支持 SOCKS5 用户名密码认证；带认证的 SOCKS5 请先经本地工具（如 Clash 本地端口）转发为无认证。HTTP 代理认证可直接填。",
						})
					})
				})
				kit.Switch(b.showBar, "显示地址栏", kit.CheckOptions{})
				kit.Switch(b.tray, "托盘图标（关窗最小化到托盘）", kit.CheckOptions{})
				kit.Switch(b.single, "单实例运行", kit.CheckOptions{})
				kit.Field("输出路径", kit.FieldOptions{}, func() {
					ui.Row().Style(s.Gap(8)).Children(func() {
						kit.TextInput(b.outPath, kit.InputOptions{})
						kit.Button("选择…", kit.ButtonOptions{Variant: kit.Secondary}).OnClick(b.pickOutput)
					})
				})
				kit.Button("打包", kit.ButtonOptions{Variant: kit.Primary, Size: kit.Large}).OnClick(b.pack)
				ui.Show(func() bool { return b.status.Get() != "" }, func() {
					title := "打包失败"
					if b.statusOK.Peek() {
						title = "完成"
					}
					kit.Alert(title, kit.NoticeOptions{Description: b.status.Peek()})
				})
			}, s.Padding(24), s.Gap(14))
		})
	})
}
