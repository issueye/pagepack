// PagePack 把网页打包成桌面程序：单二进制双模式。
// 无内嵌配置时是构建器，有配置时是打包出的应用。
// 配置以尾部块形式追加在二进制末尾：[JSON][uint32 长度][magic]。
package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

const tailMagic = "PAGEPACK"
const edgeUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0"

type ProxyType string

const (
	ProxyDirect ProxyType = "direct"
	ProxyHTTP   ProxyType = "http"
	ProxySOCKS5 ProxyType = "socks5"
)

type ProxyConfig struct {
	Type     ProxyType `json:"type"`
	Host     string    `json:"host,omitempty"`
	Port     int       `json:"port,omitempty"`
	Username string    `json:"username,omitempty"`
	Password string    `json:"password,omitempty"`
}

func (p ProxyConfig) Enabled() bool { return p.Type == ProxyHTTP || p.Type == ProxySOCKS5 }

func (p ProxyConfig) Validate() error {
	switch p.Type {
	case ProxyDirect, "":
		return nil
	case ProxyHTTP, ProxySOCKS5:
	default:
		return fmt.Errorf(tr("未知代理类型 %q"), p.Type)
	}
	host := strings.TrimSpace(p.Host)
	if host == "" {
		return errors.New(tr("代理主机不能为空"))
	}
	if strings.Contains(host, "://") || strings.ContainsAny(host, "/@ \t") {
		return fmt.Errorf(tr("代理主机只填域名或 IP，不要带协议/路径：%q"), p.Host)
	}
	if p.Port < 1 || p.Port > 65535 {
		return fmt.Errorf(tr("代理端口需在 1-65535，当前 %d"), p.Port)
	}
	if p.Password != "" && strings.TrimSpace(p.Username) == "" {
		return errors.New(tr("填了代理密码但没填用户名"))
	}
	return nil
}

// serverArg 是 Chromium --proxy-server 的值。凭据不拼进去：
// HTTP 代理认证走 mygo SetAuthHandler 应答 407；Chromium 不支持
// SOCKS5 用户名/密码认证（见 README 限制）。
func (p ProxyConfig) serverArg() string {
	if !p.Enabled() {
		return ""
	}
	return fmt.Sprintf("%s://%s", p.Type, net.JoinHostPort(strings.TrimSpace(p.Host), strconv.Itoa(p.Port)))
}

func (p ProxyConfig) summary() string {
	if !p.Enabled() {
		return tr("直连")
	}
	s := fmt.Sprintf("%s %s", strings.ToUpper(string(p.Type)), net.JoinHostPort(strings.TrimSpace(p.Host), strconv.Itoa(p.Port)))
	if p.Username != "" {
		s = trf("%s（带认证）", s)
	}
	return s
}

// AppConfig 是打包进二进制尾部的应用配置。
type AppConfig struct {
	Name           string      `json:"name"`
	URL            string      `json:"url"`
	Width          int         `json:"width"`
	Height         int         `json:"height"`
	UserAgent      string      `json:"userAgent,omitempty"`
	Proxy          ProxyConfig `json:"proxy"`
	ShowAddressBar bool        `json:"showAddressBar"`
	Tray           bool        `json:"tray"` // 托盘 + 关窗最小化到托盘
	SingleInstance bool        `json:"singleInstance"`
	MultiAccount   bool        `json:"multiAccount"`           // 多账号标签（每标签独立 Session）
	LanguageMode   string      `json:"languageMode,omitempty"` // system 跟随系统 / en 英文，"" 视为 system（旧配置兼容）
	IconPNG        []byte      `json:"iconPng,omitempty"`      // 窗口/托盘图标（PNG）
}

// languageMode 是归一后的语言模式（"" 与非法值回退 system）。
func (c AppConfig) languageMode() string {
	return normalizeLangMode(c.LanguageMode)
}

func (c *AppConfig) defaults() {
	if c.Width == 0 {
		c.Width = 1180
	}
	if c.Height == 0 {
		c.Height = 800
	}
	if strings.TrimSpace(c.UserAgent) == "" {
		c.UserAgent = edgeUA
	}
	if c.Proxy.Type == "" {
		c.Proxy.Type = ProxyDirect
	}
}

func (c AppConfig) Validate() error {
	if strings.TrimSpace(c.Name) == "" {
		return errors.New(tr("应用名不能为空"))
	}
	u, err := normalizeURL(c.URL)
	if err != nil {
		return err
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Host == "" {
		return fmt.Errorf(tr("起始 URL 不合法：%q"), c.URL)
	}
	if c.Width < 320 || c.Width > 7680 {
		return fmt.Errorf(tr("窗口宽需在 320-7680，当前 %d"), c.Width)
	}
	if c.Height < 240 || c.Height > 4320 {
		return fmt.Errorf(tr("窗口高需在 240-4320，当前 %d"), c.Height)
	}
	if c.LanguageMode != "" && !validLangMode(c.LanguageMode) {
		return fmt.Errorf(tr("语言模式不合法：%q（可选 system/en）"), c.LanguageMode)
	}
	return c.Proxy.Validate()
}

func normalizeURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New(tr("起始 URL 不能为空"))
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	if !strings.HasPrefix(s, "https://") && !strings.HasPrefix(s, "http://") {
		return "", errors.New(tr("只支持 http/https 地址"))
	}
	return s, nil
}

// appendConfig 把配置块追加到二进制字节尾部。
func appendConfig(bin []byte, cfg AppConfig) ([]byte, error) {
	cfg.defaults()
	if u, err := normalizeURL(cfg.URL); err == nil {
		cfg.URL = u
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(bin)+len(data)+12)
	out = append(out, bin...)
	out = append(out, data...)
	var lenBuf [4]byte
	binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(data)))
	out = append(out, lenBuf[:]...)
	out = append(out, tailMagic...)
	return out, nil
}

// readTailConfig 从文件尾部读配置；无配置返回 (nil, nil)。
func readTailConfig(path string) (*AppConfig, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := info.Size()
	if size < 12 {
		return nil, nil
	}
	footer := make([]byte, 12)
	if _, err := f.ReadAt(footer, size-12); err != nil {
		return nil, err
	}
	if string(footer[4:]) != tailMagic {
		return nil, nil
	}
	n := int64(binary.LittleEndian.Uint32(footer[:4]))
	if n <= 0 || n > size-12 || n > 64<<20 {
		return nil, fmt.Errorf(tr("尾部配置长度不合法：%d"), n)
	}
	data := make([]byte, n)
	if _, err := f.ReadAt(data, size-12-n); err != nil {
		return nil, err
	}
	var cfg AppConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf(tr("尾部配置解析失败：%w"), err)
	}
	cfg.defaults()
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf(tr("尾部配置不合法：%w"), err)
	}
	return &cfg, nil
}

// stripTailConfig 去掉已有尾部配置，返回纯二进制部分
// （构建器本身若是打包产物，重新打包时先剥离）。
func stripTailConfig(bin []byte) []byte {
	if len(bin) < 12 || string(bin[len(bin)-8:]) != tailMagic {
		return bin
	}
	n := int(binary.LittleEndian.Uint32(bin[len(bin)-12 : len(bin)-8]))
	if n <= 0 || n > len(bin)-12 {
		return bin
	}
	return bin[:len(bin)-12-n]
}

// packApp 复制自身二进制并追加配置，写到 outPath。
func packApp(cfg AppConfig, outPath string) (int64, error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	return packAppFrom(exe, cfg, outPath)
}

// packAppFrom 以指定二进制为底打包（CLI 跨平台打包用）。
func packAppFrom(base string, cfg AppConfig, outPath string) (int64, error) {
	bin, err := os.ReadFile(base)
	if err != nil {
		return 0, err
	}
	packed, err := appendConfig(stripTailConfig(bin), cfg)
	if err != nil {
		return 0, err
	}
	if err := os.WriteFile(outPath, packed, 0o755); err != nil {
		return 0, packWriteError(err, outPath)
	}
	return int64(len(packed)), nil
}

// mergeBrowserArgs 替换/移除既有代理相关参数。下载由 WebView
// 引擎发起、与页面请求共用浏览器进程的代理配置，所以只要
// --proxy-server 在 WebView 创建前注入，下载（含弹窗窗口）
// 就走同一代理；但继承环境里若带 --no-proxy-server /
// --proxy-bypass-list / --proxy-pac-url / --proxy-auto-detect，
// 部分请求（包括下载）可能绕过配置代理直连，必须一并剥掉。
// 启用代理时再加 --proxy-bypass-list=<-loopback>，去掉 Chromium
// 对 localhost 的隐式绕过，保证所有网络请求都经配置代理。
func mergeBrowserArgs(existing, arg string) string {
	fields := strings.Fields(existing)
	var kept []string
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		name := f
		if j := strings.Index(f, "="); j >= 0 {
			name = f[:j]
		}
		switch name {
		case "--proxy-server", "--proxy-bypass-list", "--proxy-pac-url":
			if !strings.Contains(f, "=") && i+1 < len(fields) &&
				!strings.HasPrefix(fields[i+1], "--") {
				i++ // 跳过空格形式的参数值
			}
			continue
		case "--no-proxy-server", "--proxy-auto-detect":
			continue
		}
		kept = append(kept, f)
	}
	if arg != "" {
		kept = append(kept, "--proxy-server="+arg, "--proxy-bypass-list=<-loopback>")
	}
	return strings.Join(kept, " ")
}

// applyProxyEnv 必须在任何 WebView 创建前调用：Windows WebView2
// 读 WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS；*_proxy 帮 Linux
// WebKitGTK/libsoup；macOS WKWebView 两者都不读，走系统代理。
func applyProxyEnv(p ProxyConfig) {
	arg := p.serverArg()
	merged := mergeBrowserArgs(os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"), arg)
	if merged == "" {
		_ = os.Unsetenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS")
	} else {
		_ = os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", merged)
	}
	for _, k := range []string{"http_proxy", "https_proxy", "all_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
		if arg == "" {
			_ = os.Unsetenv(k)
		} else {
			_ = os.Setenv(k, arg)
		}
	}
	if arg != "" {
		// Linux libsoup 读 no_proxy 决定绕过名单：继承环境里的
		// no_proxy 会让命中的主机（含其下载）直连，启用代理时清掉，
		// 保证所有网络请求都经配置代理（同 --proxy-bypass-list 处理）。
		_ = os.Unsetenv("no_proxy")
		_ = os.Unsetenv("NO_PROXY")
	}
}

// packWriteError 把写输出失败翻译成可读提示：输出文件正被运行
// 占用（Windows 上覆盖运行中的 exe 会被拒）是最常见原因。
func packWriteError(err error, outPath string) error {
	msg := err.Error()
	if errors.Is(err, fs.ErrPermission) ||
		strings.Contains(msg, "being used by another process") ||
		strings.Contains(msg, "Access is denied") ||
		strings.Contains(msg, "text file busy") {
		return fmt.Errorf(tr("无法写入 %s：文件可能正被占用，请先关闭正在运行的同名应用（或换一个输出路径）后重试"), outPath)
	}
	return err
}
