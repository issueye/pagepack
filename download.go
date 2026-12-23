package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
)

// registerDownloads 让 Untrusted 页面也能下载：mygo 对没有
// OnWillDownload 监听器的 Untrusted 页面会直接取消下载
// （webview-probe 实测根因），必须注册并给出保存路径。
func registerDownloads(page *mygo.Page, setStatus func(string)) {
	page.OnWillDownload(func(e *mygo.DownloadEvent) {
		path, err := downloadPath(e.SuggestedName)
		if err != nil {
			setStatus("下载取消：无法确定保存路径（" + err.Error() + "）")
			e.PreventDefault()
			return
		}
		e.Path = path
		setStatus("正在下载：" + filepath.Base(path) + "（" + e.URL + "）")
		// beta.14 的 ControlDownload 提供进度；状态栏显示百分比，
		// 大文件不再像没反应。
		mygo.ControlDownload(e).OnProgress(func(received, total int64) {
			if total > 0 {
				setStatus("正在下载：" + filepath.Base(path) +
					"（" + strconv.FormatInt(received*100/total, 10) + "%）")
			}
		})
	})
	page.OnDownloadDone(func(d *mygo.Download) {
		if d.Err != nil {
			setStatus("下载失败：" + d.Err.Error() + "（" + d.URL + "）")
			return
		}
		setStatus("下载完成：" + d.Path)
	})
}

func downloadPath(suggested string) (string, error) {
	dir, err := mygo.App.Path(mygo.PathDownloads)
	if err != nil || dir == "" {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", err
		}
		dir = filepath.Join(home, "Downloads")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return uniqueDownloadPath(filepath.Join(dir, sanitizeDownloadName(suggested))), nil
}

func sanitizeDownloadName(suggested string) string {
	name := strings.ReplaceAll(suggested, `\`, "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || strings.ContainsRune(`<>:"|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.Trim(name, " .")
	if name == "" {
		return "download"
	}
	return name
}

func uniqueDownloadPath(path string) string {
	if _, err := os.Lstat(path); err != nil {
		return path
	}
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 2; ; i++ {
		p := base + " (" + strconv.Itoa(i) + ")" + ext
		if _, err := os.Lstat(p); err != nil {
			return p
		}
	}
}
