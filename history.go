package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// historyEntry 是一次打包记录。不存代理密码，只存代理摘要。
type historyEntry struct {
	Time  time.Time `json:"time"`
	Name  string    `json:"name"`
	URL   string    `json:"url"`
	Out   string    `json:"out"`
	Size  int64     `json:"size"`
	Proxy string    `json:"proxy"`
}

const historyMax = 100

// historyPath 是构建器 exe 同目录的 history.json（与配置同旁）。
func historyPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "history.json"
	}
	return filepath.Join(filepath.Dir(exe), "history.json")
}

func loadHistory(path string) []historyEntry {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var entries []historyEntry
	if json.Unmarshal(data, &entries) != nil {
		return nil
	}
	return entries
}

// appendHistory 把一条记录加到最前面并落盘（上限 historyMax 条）。
// 落盘失败不影响打包本身，只返回错误供状态栏提示。
func appendHistory(path string, e historyEntry) ([]historyEntry, error) {
	entries := append([]historyEntry{e}, loadHistory(path)...)
	if len(entries) > historyMax {
		entries = entries[:historyMax]
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return entries, err
	}
	return entries, os.WriteFile(path, data, 0o600)
}

func clearHistory(path string) error {
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
