package main

// 界面语言两种模式：system 跟随操作系统（zh* 显示简体中文，
// en* 显示英文，其他语言回退英文），en 固定英文。OS 语言由
// mygo 的 PreferredLanguages 读取（Windows 显示语言 / macOS
// AppleLanguages / Linux LANGUAGE 与 LC_ALL、LC_MESSAGES、
// LANG），原生控件语言经 SetLanguages 同步。优先级：
// PAGEPACK_LANG 环境覆盖 > 界面里保存的选择（构建器
// builder-prefs.json / 打包应用 prefs.json）> 打包配置
// LanguageMode > 跟随系统。选择重启后生效（保留模式视图与
// 托盘菜单在启动时按语言建好，不假装即时刷新）。文案表以
// 中文原文为 key（gettext 式 msgid），英文
// 译文集中在 enText；完整性由 i18n_test.go 守卫（源码里每个
// tr/trf 字面量都必须有英文译文）。

import (
	"fmt"
	"os"
	"strings"

	"github.com/egoist/mygo"
	// mygo 自身控件/菜单/对话框的简体中文译文（同一模块内，
	// 非新依赖）；不导入时英文系统无碍、中文系统原生控件仍英文。
	_ "github.com/egoist/mygo/locales/zh-Hans"
)

type lang string

const (
	langZH lang = "zh"
	langEN lang = "en"
)

// 语言模式：只有跟随系统与固定英文两种（不提供强制中文）。
const (
	langModeSystem = "system"
	langModeEN     = "en"
)

// validLangMode 判断模式值是否合法（"" 在配置里视为 system，
// 单独由调用方处理，这里只认显式两种）。
func validLangMode(mode string) bool {
	return mode == langModeSystem || mode == langModeEN
}

// normalizeLangMode 把配置里的模式归一："" 与非法值都回退
// system（非法值在 Validate 处报错，运行时不崩）。
func normalizeLangMode(mode string) string {
	if mode == langModeEN {
		return langModeEN
	}
	return langModeSystem
}

// currentLang 是当前界面语言。默认中文（与历史行为一致），
// main 启动时 initLang 按系统语言改写；测试在 TestMain 里钉住。
var currentLang = langZH

// parseLangTag 把一个语言标签归到支持的语言：zh*（含 zh-CN、
// zh_TW、zh-Hans、zh-Hant）→ 中文，其余一律英文回退。
func parseLangTag(tag string) lang {
	t := strings.ToLower(strings.TrimSpace(tag))
	t = strings.ReplaceAll(t, "_", "-")
	if t == "zh" || strings.HasPrefix(t, "zh-") {
		return langZH
	}
	return langEN
}

// systemLang 是跟随系统时的语言：按 OS 偏好语言顺序取第一个
// 支持的（zh/en），都不支持回退英文。
func systemLang(preferred []string) lang {
	for _, p := range preferred {
		t := strings.ToLower(strings.TrimSpace(p))
		t = strings.ReplaceAll(t, "_", "-")
		switch {
		case t == "zh" || strings.HasPrefix(t, "zh-"):
			return langZH
		case t == "en" || strings.HasPrefix(t, "en-"):
			return langEN
		}
	}
	return langEN
}

// resolveLang 决定界面语言：PAGEPACK_LANG 覆盖优先；否则跟随
// 系统。保留给无模式场景与既有测试。
func resolveLang(override string, preferred []string) lang {
	if strings.TrimSpace(override) != "" {
		return parseLangTag(override)
	}
	return systemLang(preferred)
}

// resolveLangMode 按优先级决定界面语言：环境覆盖 > 保存的
// 选择（savedFound 为真且合法才算，保存了 system 也要压过
// 配置的 en）> 打包配置模式（"" 视为 system）> 跟随系统。
// 非法保存值/配置值跳过、回退下一层，不崩。
func resolveLangMode(override, saved string, savedFound bool, configMode string, preferred []string) lang {
	if strings.TrimSpace(override) != "" {
		return parseLangTag(override)
	}
	if savedFound && validLangMode(saved) {
		if saved == langModeEN {
			return langEN
		}
		return systemLang(preferred)
	}
	if configMode == langModeEN {
		return langEN
	}
	return systemLang(preferred)
}

// langForced 判断最终语言是否被强制（环境覆盖或模式 en），
// 强制时要同步 MYGO_LOCALE 让原生控件跟随；纯跟随系统时
// 不写，原生控件自己读系统语言。
func langForced(override, saved string, savedFound bool, configMode string) bool {
	if strings.TrimSpace(override) != "" {
		return true
	}
	if savedFound && validLangMode(saved) {
		return saved == langModeEN
	}
	return configMode == langModeEN
}

// initLangFor 在 main 最开始调用：调用方先判定模式来源
// （保存的选择与打包配置），这里定下界面语言，并让 mygo
// 原生控件跟随同一语言。强制语言时同步写 MYGO_LOCALE
// （mygo 的环境覆盖，不落盘保存），避免原生控件与自绘
// 文案语言不一致。
func initLangFor(saved string, savedFound bool, configMode string) {
	override := os.Getenv("PAGEPACK_LANG")
	mygo.App.SetLanguages("en", "zh-Hans")
	preferred := mygo.App.PreferredLanguages()
	currentLang = resolveLangMode(override, saved, savedFound, configMode, preferred)
	if langForced(override, saved, savedFound, configMode) {
		tag := "en"
		if currentLang == langZH {
			tag = "zh-Hans"
		}
		_ = os.Setenv("MYGO_LOCALE", tag)
	}
}

// tr 取当前语言文案：中文即 key 本身，英文查表，缺译文回退
// 中文（完整性测试保证不缺，运行时不因缺译文崩）。
func tr(zh string) string {
	if currentLang == langEN {
		if en, ok := enText[zh]; ok {
			return en
		}
	}
	return zh
}

// trf 是带参数文案：先按当前语言取格式串再 Sprintf。
// 中英格式串占位符必须同序同型（完整性测试核对）。
func trf(format string, args ...any) string {
	return fmt.Sprintf(tr(format), args...)
}

// enText 是英文译文表，key 为中文原文。新增文案必须同时
// 在这里补英文，否则 i18n 完整性测试失败。
var enText = map[string]string{
	// P17 语言环境选择
	"界面语言":   "Interface language",
	"跟随系统":   "Follow system",
	"打包应用语言": "Packed app language",
	"生成程序的界面语言，用户可在应用内改选，重启后生效":         "Interface language of the generated program; users can change it in the app, effective after restart",
	"当前选择下次启动生效；PAGEPACK_LANG 环境变量覆盖优先": "Your choice applies on next launch; the PAGEPACK_LANG environment variable takes precedence",
	"界面语言已保存，重启 PagePack 后生效":           "Language saved; restart PagePack to apply",
	"界面语言已保存，重启应用后生效":                   "Language saved; restart the app to apply",
	"保存语言选择失败：%s":                       "Failed to save language choice: %s",
	"语言偏好文件损坏，已回退为下一优先级：%s":             "Language preferences are corrupt; fell back to the next priority: %s",
	"语言模式不合法：%q（可选 system/en）":          "Invalid language mode: %q (choose system or en)",
	"打包应用语言（system/en）":                 "Packed app language (system/en)",
	"-language 只能是 system 或 en，当前：%s":   "-language must be system or en, got: %s",
	"选择界面语言，重启后生效":                      "Choose interface language; effective after restart",
	// P15 多账号标签
	"多账号标签": "Multi-account tabs",
	"每个标签一个独立账号，登录态互不影响；关闭标签保留数据": "One account per tab with isolated sign-in; closing a tab keeps its data",
	"账号 %d":        "Account %d",
	"新建账号":         "New account",
	"账号标签":         "Account tabs",
	"已收起的账号（%d）":   "Closed accounts (%d)",
	"重新打开":         "Reopen",
	"管理当前账号":       "Manage current account",
	"账号名称":         "Account name",
	"保存":           "Save",
	"取消":           "Cancel",
	"换颜色":          "Change color",
	"删除账号数据…":      "Delete account data…",
	"删除「%s」的全部数据？": "Delete all data for “%s”?",
	"将清除该账号的 Cookie、登录态与站点数据，不可恢复。": "This clears the account's cookies, sign-in and site data. It cannot be undone.",
	"删除数据":                     "Delete data",
	"收起标签（数据保留）":               "Close tab (data kept)",
	"至少保留一个打开的标签":              "Keep at least one tab open",
	"已新建账号「%s」，请在新标签里登录":       "Created account “%s” — sign in on the new tab",
	"已收起「%s」，数据保留，可从已收起列表重新打开": "Closed “%s”; its data is kept and can be reopened from the closed list",
	"已删除账号「%s」的数据":             "Deleted data for account “%s”",
	"清除账号数据失败：%s":              "Failed to clear account data: %s",
	"账号名不能为空":                  "Account name cannot be empty",
	"账号清单损坏，已回退为单个账号（原文件保留未覆盖）：%s": "Account list is corrupt; fell back to a single account (original file kept): %s",
	"账号清单保存失败：%s":                                "Failed to save account list: %s",
	"创建账号标签失败：%s":                                "Failed to create account tab: %s",
	"可用（已打开 %d 个账号标签）":                           "Available (%d account tabs open)",
	"当前账号：%s｜代理：%s":                              "Account: %s | Proxy: %s",
	"账号：%s":                                      "Account: %s",
	"%s出错（已记录到 pagepack-app.log）：%v":             "%s failed (logged to pagepack-app.log): %v",
	"打包应用":                                       "Packaged app",
	"正在加载 %s｜代理：%s":                              "Loading %s | Proxy: %s",
	"已锁定（双击再次启动唤回本窗口）":                           "Locked (launch again to bring this window back)",
	"未启用（配置关闭，可多开）":                              "Disabled in config (multiple instances allowed)",
	"启动 %s %s 代理：%s":                             "Starting %s %s proxy: %s",
	"打开 %s":                                      "Open %s",
	"刷新":                                         "Refresh",
	"一键自检":                                       "Self-check",
	"退出":                                         "Quit",
	"创建失败，关窗将退出：%s":                              "Creation failed; closing the window will quit: %s",
	"托盘不可用，关窗将退出：%s":                             "Tray unavailable; closing the window will quit: %s",
	"创建成功（关窗最小化到托盘）":                             "Created (closing minimizes to tray)",
	"不可用（Windows 需安装 WebView2 Runtime）":          "Unavailable (Windows needs the WebView2 Runtime)",
	"系统 WebView 不可用（Windows 需 WebView2 Runtime）": "System WebView unavailable (Windows needs the WebView2 Runtime)",
	"创建失败：%s":                                    "Creation failed: %s",
	"可用（已创建）":                                    "Available (created)",
	"已加载｜代理：%s":                                  "Loaded | Proxy: %s",
	"页面渲染进程退出：%s（点刷新重试）":                         "Page renderer exited: %s (click Refresh to retry)",
	"后台标签渲染进程退出（%s）：%s":                          "Background tab renderer exited (%s): %s",
	"加载失败（%d）：%s（代理：%s，不会自动直连）":                  "Load failed (%d): %s (proxy: %s; will not fall back to direct)",
	"后台标签：%s":                                    "Background tab: %s",
	"加载起始页失败：%s":                                 "Failed to load start page: %s",
	"弹窗所属账号未知，处理器按当前账号注册":                        "Popup account unknown; handlers registered for the current account",
	"已拦截弹窗：%s":                                   "Blocked popup: %s",
	"Ctrl+数字":                                    "Ctrl+digit",
	"代理：%s":                                      "Proxy: %s",
	"后退":                                         "Back",
	"前进":                                         "Forward",
	"地址":                                         "Address",
	"前往":                                         "Go",
	"状态":                                         "Status",
	"代理端口需为数字":                                   "Proxy port must be a number",
	"%s出错（已记录到 pagepack-builder.log）：%v":         "%s failed (logged to pagepack-builder.log): %v",
	"（操作记录保存失败：%s）":                              " (failed to save operation log: %s)",
	"输出路径不能为空":                                   "Output path cannot be empty",
	"打包失败：%s":                                    "Pack failed: %s",
	"入库失败：%s":                                    "Failed to add to library: %s",
	"打包成功但入库失败：%s":                               "Packed, but adding to the library failed: %s",
	"打包成功：%s（%.1f MiB），已加入应用库。未签名，首次运行需在 SmartScreen 里放行。": "Packed: %s (%.1f MiB), added to the library. Unsigned; allow it in SmartScreen on first run.",
	"（应用库保存失败：%s）":             " (failed to save library: %s)",
	"重新打包失败：%s":                "Repack failed: %s",
	"重新打包成功但入库失败：%s":           "Repacked, but adding to the library failed: %s",
	"已重新打包：%s（%.1f MiB）":       "Repacked: %s (%.1f MiB)",
	"文件不存在，可重新打包恢复":            "File missing; repack to restore",
	"启动失败：文件不存在 %s，可点「重新打包」恢复": "Launch failed: file missing %s; click Repack to restore",
	"启动应用":    "Launch app",
	"启动失败：%s": "Launch failed: %s",
	"已启动：%s":  "Launched: %s",
	"正在编辑「%s」，改完点「打包」重新生成": "Editing “%s”; click Pack to regenerate",
	"原图标 · %d×%d":       "Original icon · %d×%d",
	"打开所在文件夹":           "Open containing folder",
	"打开所在文件夹失败：%s":      "Failed to open containing folder: %s",
	"删除文件失败：%s":         "Failed to delete file: %s",
	"删除文件失败（可能正在运行）：%s": "Failed to delete file (it may be running): %s",
	"已从应用库移除「%s」（文件保留）": "Removed “%s” from the library (file kept)",
	"已移除并删除文件「%s」":      "Removed and deleted file “%s”",
	"含删除文件":             "including file deletion",
	"仅移除记录":             "record only",
	"启动":                "Launch",
	"重新打包":              "Repack",
	"编辑配置":              "Edit config",
	"从应用库移除…":           "Remove from library…",
	"删除文件并移除…":          "Delete file and remove…",
	"保存视图偏好失败：%s":       "Failed to save view preference: %s",
	"选择图标":              "Choose icon",
	"选择图标（PNG/ICO）":     "Choose icon (PNG/ICO)",
	"图标":                "Icon",
	"打开图标选择框失败：%s":      "Failed to open icon picker: %s",
	"图标预览解码失败：%s":       "Failed to decode icon preview: %s",
	"图标已选择：%s":          "Icon chosen: %s",
	"选择输出路径":            "Choose output path",
	"打包输出":              "Pack output",
	"程序":                "Program",
	"打开保存框失败：%s":        "Failed to open save dialog: %s",
	"构建器":               "Builder",
	"PagePack — 网页打包":   "PagePack — Web Packager",
	"已最小化到托盘，点托盘图标或再次双击程序唤回": "Minimized to tray; click the tray icon or launch again to restore",
	"打开主界面":          "Open main window",
	"新建打包":           "New pack",
	"PagePack — 应用库": "PagePack — Library",
	"操作记录":           "Activity",
	"关于":             "About",
	"应用库":            "Library",
	"切换侧边栏":          "Toggle sidebar",
	"打包应用的管理平台与总入口":  "Manager and launcher for your packed apps",
	"把网页打包成独立桌面程序":   "Pack web pages into standalone desktop apps",
	"打包":             "Pack",
	"PagePack 导航":    "PagePack navigation",
	"工具":             "Tools",
	"就绪":             "Ready",
	"新建打包表单":         "New pack form",
	"应用信息":           "App info",
	"应用名":            "App name",
	"起始 URL":         "Start URL",
	"窗口宽":            "Window width",
	"窗口高":            "Window height",
	"图标（可选，PNG/ICO）": "Icon (optional, PNG/ICO)",
	"用于窗口与托盘图标，不填则用 PagePack Logo；exe 文件图标固定为 PagePack Logo": "Used for the window and tray icons; leave empty for the PagePack logo. The exe file icon is always the PagePack logo",
	"不填则用 PagePack Logo": "Leave empty for the PagePack logo",
	"选择…":                "Choose…",
	"清除":                 "Clear",
	"清除图标":               "Clear icon",
	"默认标准 Edge UA（嵌入式 UA 可能被站点白屏拦截）": "Standard Edge UA by default (an embedded UA may get a blank page)",
	"网络代理": "Network proxy",
	"代理密码在应用库中以机器密钥加密保存，但会明文写进生成的程序，请勿把带凭据的产物分享给他人": "The proxy password is encrypted with a machine key in the library, but written in plain text into the generated program. Do not share builds that carry credentials",
	"直连":          "Direct",
	"代理主机":        "Proxy host",
	"端口":          "Port",
	"用户名（可选）":     "Username (optional)",
	"密码（可选）":      "Password (optional)",
	"SOCKS5 认证限制": "SOCKS5 authentication limit",
	"WebView2/Chromium 不支持 SOCKS5 用户名密码认证；带认证的 SOCKS5 请先经本地工具（如 Clash 本地端口）转发为无认证。HTTP 代理认证可直接填。": "WebView2/Chromium does not support SOCKS5 username/password authentication. Forward authenticated SOCKS5 through a local tool (such as a Clash local port) as unauthenticated first. HTTP proxy authentication can be entered directly.",
	"选项":               "Options",
	"显示地址栏":            "Show address bar",
	"应用内保留地址输入与导航":     "Keep address input and navigation in the app",
	"托盘图标":             "Tray icon",
	"关窗最小化到托盘":         "Minimize to tray on close",
	"单实例运行":            "Single instance",
	"重复启动唤醒已有窗口":       "Launching again brings back the existing window",
	"输出":               "Output",
	"输出路径":             "Output path",
	"打包失败":             "Pack failed",
	"完成":               "Done",
	"搜索应用名 / URL / 路径": "Search name / URL / path",
	"网格":               "Grid",
	"列表":               "List",
	"刷新状态":             "Refresh status",
	"应用库状态已刷新":         "Library status refreshed",
	"应用库还是空的":          "Your library is empty",
	"点右上角「新建打包」把第一个网页打包成程序，打包成功后会自动进入应用库，之后可从这里启动、重新打包和编辑。": "Click New pack at the top right to pack your first web page. Packed apps join the library automatically, where you can launch, repack and edit them.",
	"没有匹配的应用": "No matching apps",
	"换个关键词试试（应用名、URL、输出路径、代理）。": "Try another keyword (name, URL, output path, proxy).",
	"从应用库移除「%s」？":               "Remove “%s” from the library?",
	"只移除应用库记录，产物文件保留在 %s。":      "Only the library record is removed; the file stays at %s.",
	"移除记录":         "Remove record",
	"移除应用":         "Remove app",
	"删除「%s」并移除记录？": "Delete “%s” and remove its record?",
	"将删除产物文件 %s，此操作不可撤销。正在运行的应用会删除失败。": "The file %s will be deleted. This cannot be undone, and deleting a running app will fail.",
	"删除文件":   "Delete file",
	"删除应用文件": "Delete app file",
	"应用库保存在构建器同目录 history.json（代理密码以机器密钥加密，换机器需编辑重填）；操作记录在 operations.json。打包产物内的代理密码仍为明文，带凭据的产物不要分享。": "The library lives in history.json beside the builder (proxy passwords encrypted with a machine key; re-enter them after moving machines); activity is in operations.json. Proxy passwords inside packed apps are plain text — do not share builds with credentials.",
	"文件缺失":              "File missing",
	"旧版":                "Legacy",
	"启动 %s":             "Launch %s",
	"右键重新打包恢复":          "Right-click and repack to restore",
	"旧版记录":              "Legacy record",
	"文件缺失，可重新打包恢复":      "File missing; repack to restore",
	"大小已变化":             "Size changed",
	" · 打包时 %s":         " · %s when packed",
	" · 打包于 %s":         " · Packed %s",
	" · 上次启动 %s":        " · Last launched %s",
	"移除":                "Remove",
	"共 %d 条（最多保留 %d 条）": "%d entries (keeping at most %d)",
	"清空记录":              "Clear log",
	"清空全部操作记录？":         "Clear all activity?",
	"只清空操作日志，不影响应用库和已打包的应用。": "Only the activity log is cleared; the library and packed apps are unaffected.",
	"清空":          "Clear",
	"清空操作记录":      "Clear activity",
	"清空操作记录失败：%s": "Failed to clear activity: %s",
	"操作记录已清空":     "Activity cleared",
	"还没有操作记录":     "No activity yet",
	"打包、重新打包、启动、编辑和移除操作都会记录在这里，失败也会标明原因。": "Pack, repack, launch, edit and remove actions are recorded here, with failure reasons.",
	"%s失败":        "%s failed",
	"关于 PagePack": "About PagePack",
	"版本":          "Version",
	"打开一键自检面板":    "Open self-check panel",
	"打开自检面板":      "Open self-check panel",
	"技术栈：Go + egoist/mygo + Cyenoch/mygoui（uiarc 组件）。界面参考 mygoui 的 Kanban Board 屏。":      "Stack: Go + egoist/mygo + Cyenoch/mygoui (uiarc components). The interface follows mygoui's Kanban Board screen.",
	"原理：单二进制双模式。无内嵌配置时是构建器；打包 = 复制自身二进制 + 尾部追加配置块，生成的程序读尾部配置以应用模式运行（WebView 打开配置的 URL）。": "How it works: one binary, two modes. Without an embedded config it is the builder; packing copies the binary and appends a config block, and the generated program reads that config and runs as the app (WebView opens the configured URL).",
	"应用库：构建器同时是打包应用的管理平台与总入口。打包成功自动入库（同目录 history.json，旧版打包记录自动迁移），启动器网格点击图标直接启动，管理操作在右键/角落菜单，可切换列表视图、搜索；文件缺失会标红并可重新打包恢复。打包/重打/启动/编辑/移除及失败都记入操作记录（operations.json）。构建器本身有托盘图标，关窗最小化到托盘，单实例双击唤回。": "Library: the builder is also the manager and launcher for packed apps. Packed apps join automatically (history.json beside the builder; legacy records migrate), launch from the icon grid, and are managed from the right-click/corner menu, with list view and search. Missing files are marked red and can be restored by repacking. Pack/repack/launch/edit/remove actions and failures go to the activity log (operations.json). The builder has a tray icon, minimizes to tray on close, and is single-instance.",
	"限制": "Limits",
	"exe 文件图标固定为 PagePack Logo（构建时 PE 资源）；自定义图标只用于窗口与托盘。":              "The exe file icon is fixed to the PagePack logo (a build-time PE resource); custom icons apply to the window and tray only.",
	"Chromium/WebView2 不支持 SOCKS5 用户名密码认证；带认证的 SOCKS5 先经本地工具转发为无认证。":   "Chromium/WebView2 does not support SOCKS5 username/password authentication; forward authenticated SOCKS5 through a local tool as unauthenticated first.",
	"macOS 上 WKWebView 不读代理环境变量，走系统代理。":                                "On macOS, WKWebView ignores proxy environment variables and uses the system proxy.",
	"生成的程序未签名，Windows SmartScreen / macOS Gatekeeper 首次运行需手动放行。":       "Generated programs are unsigned; allow them manually in Windows SmartScreen / macOS Gatekeeper on first run.",
	"代理密码在应用库中以机器密钥加密存储（换机器/改主机名后需编辑重填），但明文写进生成程序的尾部配置，带凭据的产物不要分享给他人。": "Proxy passwords are encrypted with a machine key in the library (re-enter after moving machines or renaming the host), but written in plain text into the generated program's config. Do not share builds with credentials.",
	"Windows 需 WebView2 Runtime（Win10/11 一般自带）。":                       "Windows needs the WebView2 Runtime (usually included with Windows 10/11).",
	"未知代理类型 %q": "Unknown proxy type %q",
	"代理主机不能为空":  "Proxy host cannot be empty",
	"代理主机只填域名或 IP，不要带协议/路径：%q": "Proxy host must be a domain or IP without scheme/path: %q",
	"代理端口需在 1-65535，当前 %d":     "Proxy port must be 1-65535, currently %d",
	"填了代理密码但没填用户名":             "Proxy password given without a username",
	"%s（带认证）":                  "%s (authenticated)",
	"应用名不能为空":                  "App name cannot be empty",
	"起始 URL 不合法：%q":            "Invalid start URL: %q",
	"窗口宽需在 320-7680，当前 %d":     "Window width must be 320-7680, currently %d",
	"窗口高需在 240-4320，当前 %d":     "Window height must be 240-4320, currently %d",
	"起始 URL 不能为空":              "Start URL cannot be empty",
	"只支持 http/https 地址":        "Only http/https addresses are supported",
	"尾部配置长度不合法：%d":             "Invalid tail config length: %d",
	"尾部配置解析失败：%w":              "Failed to parse tail config: %w",
	"尾部配置不合法：%w":               "Invalid tail config: %w",
	"无法写入 %s：文件可能正被占用，请先关闭正在运行的同名应用（或换一个输出路径）后重试": "Cannot write %s: the file may be in use. Close the running app with the same name (or choose another output path) and retry",
	"本地生成（无网络）":        "Generated locally (no network)",
	"经代理 %s":           "via proxy %s",
	"%w（经代理 %s，未自动直连）": "%w (via proxy %s; no direct fallback)",
	"下载中 %d%%":         "Downloading %d%%",
	"下载中":              "Downloading",
	"已完成":              "Completed",
	"失败：%s":            "Failed: %s",
	"失败":               "Failed",
	"应用退出，下载已中断":       "App exited; download interrupted",
	"下载":               "Downloads",
	"下载 %d%%":          "Downloads %d%%",
	"下载 · 1":           "Downloads · 1",
	"下载 · %d":          "Downloads · %d",
	"无法确定保存路径：%s":      "Cannot determine save path: %s",
	"下载取消：无法确定保存路径（%s）":                  "Download canceled: cannot determine save path (%s)",
	"正在下载（%s）：%s → %s":                   "Downloading (%s): %s → %s",
	"正在下载（%s）：%s（%d%%）→ %s":              "Downloading (%s): %s (%d%%) → %s",
	"下载失败：%s（%s）":                        "Download failed: %s (%s)",
	"下载完成（%s）：%s":                        "Download complete (%s): %s",
	"下载记录保存失败：%s":                        "Failed to save download records: %s",
	"无法确定下载目录":                           "Cannot determine the downloads folder",
	"打开下载列表":                             "Open downloads",
	"切换下载列表":                             "Toggle downloads",
	"打开下载列表出错（已记录到 pagepack-app.log）：%v": "Failed to open downloads (logged to pagepack-app.log): %v",
	"弹出下载列表":                             "Show downloads panel",
	"关闭下载列表":                             "Close downloads",
	"%d 条进行中 · 保存到系统「下载」目录":              "%d in progress · Saved to the system Downloads folder",
	"保存到系统「下载」目录":                        "Saved to the system Downloads folder",
	"打开下载目录":                             "Open downloads folder",
	"清空下载记录":                             "Clear download records",
	"下载记录":                               "Download records",
	"还没有下载记录":                            "No downloads yet",
	"在页面里下载文件后，文件名、进度和保存路径会显示在这里。": "Files you download in the page will appear here with progress and save path.",
	"下载进度":   "Download progress",
	"打开文件":   "Open file",
	"打开下载文件": "Open downloaded file",
	"定位下载文件": "Reveal downloaded file",
	"清除下载记录": "Clear download record",
	"下载记录已清空（进行中的保留）":                  "Download records cleared (in-progress kept)",
	"下载记录已清空":                          "Download records cleared",
	"打开失败：路径为空":                        "Open failed: path is empty",
	"打开路径":                             "Open path",
	"打开出错（已记录到 pagepack-app.log）：%v":   "Open failed (logged to pagepack-app.log): %v",
	"打开失败：%s（%s）":                      "Open failed: %s (%s)",
	"已打开：%s":                           "Opened: %s",
	"定位文件":                             "Reveal file",
	"定位出错（已记录到 pagepack-app.log）：%v":   "Reveal failed (logged to pagepack-app.log): %v",
	"文件已不在原处，打开目录也失败：%s":               "File is no longer there, and opening its folder also failed: %s",
	"文件已不在原处，已打开所在目录：%s":               "File is no longer there; opened its folder: %s",
	"定位文件失败：%s（%s）":                    "Failed to reveal file: %s (%s)",
	"读取图标失败：%w":                        "Failed to read icon: %w",
	"图标路径不是文件：%s":                      "Icon path is not a file: %s",
	"图标文件过大（%d 字节，上限 4 MiB）":           "Icon file too large (%d bytes, limit 4 MiB)",
	"图标文件过大（上限 4 MiB）":                 "Icon file too large (limit 4 MiB)",
	"缩放图标失败：%w":                        "Failed to scale icon: %w",
	"生成图标预览失败：%w":                      "Failed to generate icon preview: %w",
	"图标 PNG 解析失败：%w":                   "Failed to parse icon PNG: %w",
	"图标只支持 PNG 或 ICO 文件":               "Icons must be PNG or ICO files",
	"图标尺寸过大（%d×%d，上限 %d×%d）":           "Icon dimensions too large (%d×%d, limit %d×%d)",
	"图标尺寸无效":                           "Invalid icon dimensions",
	"图标 ICO 条目数异常（%d）":                 "Abnormal ICO entry count (%d)",
	"图标 ICO 内的 PNG 条目已损坏，请换 PNG 图标":    "The PNG entry inside the ICO is corrupt; use a PNG icon instead",
	"该 ICO 不含 PNG 条目（仅 BMP），请换 PNG 图标": "This ICO has no PNG entry (BMP only); use a PNG icon instead",
	"代理密码密文格式未知":                       "Unknown proxy password ciphertext format",
	"代理密码密文损坏":                         "Proxy password ciphertext is corrupt",
	"代理密码解密失败（应用库可能来自另一台机器，请编辑重填密码）":                 "Failed to decrypt the proxy password (the library may come from another machine; edit and re-enter the password)",
	"这是旧版记录，配置不完整且产物文件读不到尾部配置：请先「编辑配置」补全（尤其代理）再重新打包": "This is a legacy record with an incomplete config, and the output file has no readable tail config. Edit the config to complete it (especially the proxy), then repack",
	"CLI 打包模式":            "CLI pack mode",
	"读取并打印指定文件的尾部配置":      "Read and print the tail config of the given file",
	"代理端口":                "Proxy port",
	"代理用户名":               "Proxy username",
	"代理密码":                "Proxy password",
	"托盘+关窗最小化":            "Tray + minimize on close",
	"单实例":                 "Single instance",
	"打包底座二进制（默认自身）":       "Base binary to pack (default: self)",
	"无尾部配置（构建器模式）":        "No tail config (builder mode)",
	"-pack 需要 -out":       "-pack requires -out",
	"打包失败：":               "Pack failed:",
	"打包成功：%s（%.1f MiB）\n": "Packed: %s (%.1f MiB)\n",
	"正常":                  "OK",
	"注意":                  "Warning",
	"异常":                  "Error",
	"未验证":                 "Unverified",
	"PagePack 版本":         "PagePack version",
	"平台":                  "Platform",
	"运行模式":                "Mode",
	"应用":                  "App",
	"未检测到版本号（注册表无记录，可能未安装）": "No version detected (no registry record; may not be installed)",
	"不适用（当前平台用系统 WebView）":  "Not applicable (this platform uses the system WebView)",
	"系统 WebView":      "System WebView",
	"未设置（用系统默认）":      "Not set (system default)",
	"代理配置":            "Proxy config",
	"代理生效":            "Proxy active",
	"下载目录":            "Downloads folder",
	"下载目录可写":          "Downloads folder writable",
	"托盘":              "Tray",
	"PagePack 自检诊断\n": "PagePack self-check diagnostic\n",
	"时间：%s\n":         "Time: %s\n",
	"注：不含代理密码等凭据；标「未验证」为当前环境无法确认，未冒充通过。": "Note: contains no credentials such as proxy passwords. Items marked “Unverified” could not be confirmed in this environment.",
	"创建目录失败：%s":         "Failed to create folder: %s",
	"不可写：%s":            "Not writable: %s",
	"可写（已实测建删临时文件）":     "Writable (verified by creating and deleting a temp file)",
	"0 条（尚无下载，未验证下载链路）": "0 (no downloads yet; download path unverified)",
	"%d 条 · 最近：%s（%s）":  "%d · Latest: %s (%s)",
	"直连（未配置代理）":         "Direct (no proxy configured)",
	"未验证（构建器不打开网页，代理在打包应用启动时注入）":           "Unverified (the builder opens no pages; the proxy is injected when the packed app starts)",
	"已注入 WebView2（--proxy-server=%s，下载共用）": "Injected into WebView2 (--proxy-server=%s, shared by downloads)",
	"未检测到注入参数（未验证）":                        "Injection argument not detected (unverified)",
	"已注入环境变量（%s，下载共用）":                     "Injected via environment (%s, shared by downloads)",
	"未检测到注入环境变量（未验证）":                      "Injection environment variable not detected (unverified)",
	"未验证（当前平台走系统代理，无法从进程内确认）":              "Unverified (this platform uses the system proxy; cannot confirm from inside the process)",
	"可用":          "Available",
	"未验证（托盘尚未创建）": "Unverified (tray not created yet)",
	"构建器无下载记录（在打包应用内查看）": "The builder has no download records (see them in the packed app)",
	"未启用（配置关闭）":          "Disabled in config",
	"重新检测":               "Re-check",
	"复制诊断文本":             "Copy diagnostic text",
	"自检结果":               "Self-check results",
	"尚未检测":               "Not checked yet",
	"点「重新检测」采集当前状态。":     "Click Re-check to collect the current state.",
	"复制失败：%s":            "Copy failed: %s",
	"已复制到剪贴板（不含代理密码等凭据），可直接粘贴发回。": "Copied to the clipboard (no credentials such as proxy passwords); paste it back as-is.",
	"自检":     "Check",
	"切换自检面板": "Toggle self-check panel",
	"打开自检面板出错（已记录到 pagepack-app.log）：%v": "Failed to open self-check panel (logged to pagepack-app.log): %v",
	"弹出自检面板":      "Show self-check panel",
	"自检诊断已复制到剪贴板": "Self-check diagnostic copied to the clipboard",
	"关闭自检面板":      "Close self-check panel",
}
