package main

// 界面语言跟随操作系统：zh* 显示简体中文，en* 显示英文，
// 其他语言回退英文。OS 语言由 mygo 的 PreferredLanguages 读取
// （Windows 显示语言 / macOS AppleLanguages / Linux LANGUAGE 与
// LC_ALL、LC_MESSAGES、LANG），原生控件语言经 SetLanguages 同步。
// PAGEPACK_LANG 环境变量可覆盖，仅供测试/诊断，界面不提供手动
// 语言设置。文案表以中文原文为 key（gettext 式 msgid），英文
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

// resolveLang 决定界面语言：PAGEPACK_LANG 覆盖优先；否则按 OS
// 偏好语言顺序取第一个支持的（zh/en），都不支持回退英文。
func resolveLang(override string, preferred []string) lang {
	if strings.TrimSpace(override) != "" {
		return parseLangTag(override)
	}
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

// initLang 在 main 最开始调用：读 PAGEPACK_LANG 覆盖与 OS 偏好
// 语言，定下界面语言，并让 mygo 原生控件跟随同一语言。
// 覆盖时同步写 MYGO_LOCALE（mygo 的环境覆盖，不落盘保存，
// 下次启动仍跟随系统），避免原生控件与自绘文案语言不一致。
func initLang() {
	override := os.Getenv("PAGEPACK_LANG")
	mygo.App.SetLanguages("en", "zh-Hans")
	currentLang = resolveLang(override, mygo.App.PreferredLanguages())
	if strings.TrimSpace(override) != "" {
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
	"账号清单保存失败：%s":      "Failed to save account list: %s",
	"创建账号标签失败：%s":      "Failed to create account tab: %s",
	"可用（已打开 %d 个账号标签）": "Available (%d account tabs open)",
	"当前账号：%s｜代理：%s":    "Account: %s | Proxy: %s",
	"账号：%s":            "Account: %s",
}
