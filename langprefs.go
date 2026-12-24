package main

// 语言模式的持久化：构建器存 builder-prefs.json（见
// library.go 的 builderPrefs），打包应用存应用数据目录
// prefs.json（与 accounts.json 同目录，App 名已是
// sessionName，各打包应用天然隔离）；数据目录不可用时回退
// exe 同目录 pagepack-prefs-<session>.json，与 accounts
// 的回退策略一致。保存了 system 也算显式选择，要压过打包
// 配置的 en，所以读取返回 found 标记区分「没保存过」。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
)

// errInvalidLangMode 是偏好文件里模式非法的错误（英文原文，
// 进日志与回退提示，不走文案表以免与损坏文件内容混淆）。
func errInvalidLangMode(mode string) error {
	return fmt.Errorf("invalid languageMode %q", mode)
}

// appPrefs 是打包应用自己的偏好（目前只有语言模式）。
type appPrefs struct {
	LanguageMode string `json:"languageMode,omitempty"`
}

// appPrefsPath 是打包应用偏好文件路径。
func appPrefsPath(cfg AppConfig) string {
	if dir, err := mygo.App.Path(mygo.PathUserData); err == nil && dir != "" {
		return filepath.Join(dir, "prefs.json")
	}
	name := "pagepack-prefs-" + sessionName(cfg) + ".json"
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), name)
	}
	return name
}

// loadLangModePrefs 从偏好文件读语言模式：文件不存在返回
// found=false 无错误；损坏或模式非法返回 found=false +
// 错误，调用方记日志并回退下一优先级，不崩、不覆盖原文件。
func loadLangModePrefs(path string) (mode string, found bool, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, err
	}
	var p appPrefs
	if err := json.Unmarshal(data, &p); err != nil {
		return "", false, err
	}
	if p.LanguageMode == "" {
		return "", false, nil // 文件在但没存过选择
	}
	if !validLangMode(p.LanguageMode) {
		return "", false, errInvalidLangMode(p.LanguageMode)
	}
	return p.LanguageMode, true, nil
}

// saveLangModePrefs 原子落盘打包应用的语言模式。
func saveLangModePrefs(path, mode string) error {
	if !validLangMode(mode) {
		return errInvalidLangMode(mode)
	}
	data, err := json.MarshalIndent(appPrefs{LanguageMode: mode}, "", "  ")
	if err != nil {
		return err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return writeFileAtomic(path, data)
}
