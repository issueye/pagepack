package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
)

// appendStartupLog 把启动期非 panic 事件追加到对应日志文件
// （打包应用 pagepack-app.log / 构建器 pagepack-builder.log，
// 均在 exe 同目录），不静默吞掉偏好损坏这类回退。
func appendStartupLog(file, msg string) {
	path := file
	if exe, err := os.Executable(); err == nil {
		path = filepath.Join(filepath.Dir(exe), file)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), msg)
}

// parseLanguageFlag 校验 CLI -language，只接受 system/en。
func parseLanguageFlag(v string) (string, error) {
	if !validLangMode(v) {
		return "", fmt.Errorf("%s", trf("-language 只能是 system 或 en，当前：%s", v))
	}
	return v, nil
}

func main() {
	// 先判定模式再定语言，确保首屏文案即正确语言：有尾部
	// 配置是打包应用（应用内保存的选择 > 配置 LanguageMode），
	// 无配置是构建器（构建器保存的选择）；PAGEPACK_LANG 环境
	// 覆盖在 initLangFor 里压过一切。偏好文件损坏回退下一
	// 优先级并记日志，不崩。
	exe, exeErr := os.Executable()
	var tailCfg *AppConfig
	if exeErr == nil {
		if cfg, err := readTailConfig(exe); err == nil && cfg != nil {
			tailCfg = cfg
		}
	}
	var savedMode string
	var savedFound bool
	var prefsErr error
	configMode := ""
	if tailCfg != nil {
		// PathUserData 按 App 名隔离，先设名再读 prefs.json
		// （runApp 里设的是同一个名）。
		mygo.App.SetName(sessionName(*tailCfg))
		savedMode, savedFound, prefsErr = loadLangModePrefs(appPrefsPath(*tailCfg))
		configMode = tailCfg.LanguageMode
	} else {
		savedMode, savedFound, prefsErr = loadBuilderLangMode(prefsPath())
	}
	initLangFor(savedMode, savedFound, configMode)
	if prefsErr != nil {
		msg := trf("语言偏好文件损坏，已回退为下一优先级：%s", prefsErr.Error())
		if tailCfg != nil {
			appendStartupLog("pagepack-app.log", msg)
		} else {
			appendStartupLog("pagepack-builder.log", msg)
		}
	}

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
	language := flag.String("language", langModeSystem, tr("打包应用语言（system/en）"))
	base := flag.String("base", "", tr("打包底座二进制（默认自身）"))
	flag.Parse()

	if _, err := parseLanguageFlag(*language); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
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
		fmt.Printf("name=%s url=%s size=%dx%d proxy=%s addressBar=%v tray=%v single=%v multiAccount=%v languageMode=%s icon=%dB\n",
			cfg.Name, cfg.URL, cfg.Width, cfg.Height, cfg.Proxy.summary(),
			cfg.ShowAddressBar, cfg.Tray, cfg.SingleInstance, cfg.MultiAccount,
			cfg.languageMode(), len(cfg.IconPNG))
		return
	}
	if *pack {
		if *out == "" {
			fmt.Fprintln(os.Stderr, tr("-pack 需要 -out"))
			os.Exit(2)
		}
		cfg := AppConfig{Name: *name, URL: *urlFlag, Width: *width, Height: *height,
			ShowAddressBar: *showBar, Tray: *tray, SingleInstance: *single, MultiAccount: *multi,
			LanguageMode: *language,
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

	if tailCfg != nil {
		runApp(*tailCfg)
		return
	}
	runBuilder()
}
