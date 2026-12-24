package main

import (
	"flag"
	"fmt"
	"os"
)

func main() {
	initLang() // 界面语言跟随系统（PAGEPACK_LANG 可覆盖）
	// 隐藏 CLI：自动化打包与自检（构建器 UI 是主入口）。
	pack := flag.Bool("pack", false, tr("CLI 打包模式"))
	inspect := flag.String("inspect", "", tr("读取并打印指定文件的尾部配置"))
	name := flag.String("name", "Muse", tr("应用名"))
	urlFlag := flag.String("url", "https://muse.ai", tr("起始 URL"))
	out := flag.String("out", "", tr("输出路径"))
	width := flag.Int("width", 1180, tr("窗口宽"))
	height := flag.Int("height", 800, tr("窗口高"))
	proxyType := flag.String("proxy-type", "direct", "direct/http/socks5")
	proxyHost := flag.String("proxy-host", "127.0.0.1", tr("代理主机"))
	proxyPort := flag.Int("proxy-port", 7890, tr("代理端口"))
	proxyUser := flag.String("proxy-user", "", tr("代理用户名"))
	proxyPass := flag.String("proxy-pass", "", tr("代理密码"))
	showBar := flag.Bool("address-bar", false, tr("显示地址栏"))
	tray := flag.Bool("tray", true, tr("托盘+关窗最小化"))
	single := flag.Bool("single", true, tr("单实例"))
	multi := flag.Bool("multi-account", true, tr("多账号标签"))
	base := flag.String("base", "", tr("打包底座二进制（默认自身）"))
	flag.Parse()

	if *inspect != "" {
		cfg, err := readTailConfig(*inspect)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if cfg == nil {
			fmt.Println(tr("无尾部配置（构建器模式）"))
			return
		}
		fmt.Printf("name=%s url=%s size=%dx%d proxy=%s addressBar=%v tray=%v single=%v multiAccount=%v icon=%dB\n",
			cfg.Name, cfg.URL, cfg.Width, cfg.Height, cfg.Proxy.summary(),
			cfg.ShowAddressBar, cfg.Tray, cfg.SingleInstance, cfg.MultiAccount, len(cfg.IconPNG))
		return
	}
	if *pack {
		if *out == "" {
			fmt.Fprintln(os.Stderr, tr("-pack 需要 -out"))
			os.Exit(2)
		}
		cfg := AppConfig{Name: *name, URL: *urlFlag, Width: *width, Height: *height,
			ShowAddressBar: *showBar, Tray: *tray, SingleInstance: *single, MultiAccount: *multi,
			Proxy: ProxyConfig{Type: ProxyType(*proxyType), Host: *proxyHost,
				Port: *proxyPort, Username: *proxyUser, Password: *proxyPass}}
		var size int64
		var err error
		if *base != "" {
			size, err = packAppFrom(*base, cfg, *out)
		} else {
			size, err = packApp(cfg, *out)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, tr("打包失败："), err)
			os.Exit(1)
		}
		fmt.Printf(tr("打包成功：%s（%.1f MiB）\n"), *out, float64(size)/(1<<20))
		return
	}

	exe, err := os.Executable()
	if err == nil {
		if cfg, err := readTailConfig(exe); err == nil && cfg != nil {
			runApp(*cfg)
			return
		}
	}
	runBuilder()
}
