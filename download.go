package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// downloadStatus 是下载记录状态。
type downloadStatus string

const (
	downloadRunning downloadStatus = "downloading"
	downloadDone    downloadStatus = "done"
	downloadFailed  downloadStatus = "failed"
)

// downloadRecord 是一条下载记录，展示在顶栏「下载」面板里，
// 并持久化到应用数据目录，重启后仍可见历史。
type downloadRecord struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	URL        string         `json:"url,omitempty"`
	Path       string         `json:"path,omitempty"` // 保存完整路径
	Status     downloadStatus `json:"status"`
	Via        string         `json:"via,omitempty"`     // 经代理 HTTP host:port / 直连 / 本地生成
	Account    string         `json:"account,omitempty"` // 所属账号名（多账号模式；旧记录为空）
	Received   int64          `json:"received,omitempty"`
	Total      int64          `json:"total,omitempty"`
	Size       int64          `json:"size,omitempty"`
	Err        string         `json:"err,omitempty"`
	StartedAt  time.Time      `json:"startedAt"`
	FinishedAt time.Time      `json:"finishedAt,omitempty"`
}

const downloadsMax = 100

// isNetworkDownload 判断下载是否走网络：http/https 走 WebView
// 引擎的网络栈（与页面请求共用代理配置）；blob/data 是页面
// 本地生成、无网络请求，不经代理也不直连。
func isNetworkDownload(rawURL string) bool {
	u, err := url.Parse(rawURL)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https")
}

// downloadVia 是下载记录/状态栏里明示的通道，让用户确认这条
// 下载经哪条代理（或直连/本地生成）。不含代理凭据。
func downloadVia(p ProxyConfig, rawURL string) string {
	if !isNetworkDownload(rawURL) {
		return tr("本地生成（无网络）")
	}
	if p.Enabled() {
		return trf("经代理 %s", p.summary())
	}
	return tr("直连")
}

// downloadFailure 给网络下载失败补上代理上下文：配置了代理时
// 明示经哪条代理、不会自动直连重试，不静默降级。
func downloadFailure(err error, p ProxyConfig, rawURL string) error {
	if err == nil || !p.Enabled() || !isNetworkDownload(rawURL) {
		return err
	}
	return fmt.Errorf(tr("%w（经代理 %s，未自动直连）"), err, p.summary())
}

func (r downloadRecord) percent() int {
	if r.Status == downloadDone {
		return 100
	}
	if r.Total <= 0 {
		return -1 // 总量未知
	}
	p := int(r.Received * 100 / r.Total)
	if p > 100 {
		p = 100
	}
	return p
}

// statusText 是面板里每项的状态文案。
func (r downloadRecord) statusText() string {
	switch r.Status {
	case downloadRunning:
		if p := r.percent(); p >= 0 {
			return trf("下载中 %d%%", p)
		}
		return tr("下载中")
	case downloadDone:
		return tr("已完成")
	case downloadFailed:
		if r.Err != "" {
			return trf("失败：%s", r.Err)
		}
		return tr("失败")
	}
	return string(r.Status)
}

func formatSize(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1024*1024))
	default:
		return fmt.Sprintf("%.2f GiB", float64(n)/(1024*1024*1024))
	}
}

// downloadsPath 是下载记录文件：应用数据目录（App 名已按
// 应用名+URL 哈希设置，各打包应用互不串扰）下的 downloads.json。
func downloadsPath() string {
	if dir, err := mygo.App.Path(mygo.PathUserData); err == nil && dir != "" {
		return filepath.Join(dir, "downloads.json")
	}
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), "pagepack-downloads.json")
	}
	return "pagepack-downloads.json"
}

// loadDownloads 读历史记录；上次退出时还在下载的标为已中断，
// 不让它永远停在「下载中」。
func loadDownloads(path string) []downloadRecord {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var records []downloadRecord
	if json.Unmarshal(data, &records) != nil {
		return nil
	}
	for i := range records {
		if records[i].Status == downloadRunning {
			records[i].Status = downloadFailed
			records[i].Err = tr("应用退出，下载已中断")
		}
	}
	if len(records) > downloadsMax {
		records = records[:downloadsMax]
	}
	return records
}

func saveDownloads(path string, records []downloadRecord) error {
	if len(records) > downloadsMax {
		records = records[:downloadsMax]
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// addDownload 把新记录放最前面并截断到上限。
func addDownload(records []downloadRecord, r downloadRecord) []downloadRecord {
	out := append([]downloadRecord{r}, records...)
	if len(out) > downloadsMax {
		out = out[:downloadsMax]
	}
	return out
}

// updateDownload 按 ID 就地更新一条记录，返回新切片（信号靠
// 换切片触发重渲染）与是否找到。
func updateDownload(records []downloadRecord, id string, fn func(*downloadRecord)) ([]downloadRecord, bool) {
	out := make([]downloadRecord, len(records))
	copy(out, records)
	for i := range out {
		if out[i].ID == id {
			fn(&out[i])
			return out, true
		}
	}
	return records, false
}

// finishDownload 把与 path/url 匹配的最新一条下载中记录标为
// 完成/失败（OnDownloadDone 不带我们自己的 ID，靠路径+URL 对账）。
func finishDownload(records []downloadRecord, path, rawURL string, err error, size int64, now time.Time) ([]downloadRecord, bool) {
	out := make([]downloadRecord, len(records))
	copy(out, records)
	for i := range out {
		r := &out[i]
		if r.Status != downloadRunning {
			continue
		}
		if (path != "" && r.Path == path) || (path == "" && rawURL != "" && r.URL == rawURL) {
			r.FinishedAt = now
			if err != nil {
				r.Status = downloadFailed
				r.Err = err.Error()
			} else {
				r.Status = downloadDone
				r.Size = size
				if r.Total == 0 {
					r.Total = size
				}
				r.Received = size
			}
			return out, true
		}
	}
	return records, false
}

func activeDownloads(records []downloadRecord) int {
	n := 0
	for _, r := range records {
		if r.Status == downloadRunning {
			n++
		}
	}
	return n
}

// downloadButtonLabel 是顶栏按钮文案：进行中显示数量/进度徽标
// 语义（单条显示百分比，多条显示条数）。
func downloadButtonLabel(records []downloadRecord) string {
	var active []downloadRecord
	for _, r := range records {
		if r.Status == downloadRunning {
			active = append(active, r)
		}
	}
	switch len(active) {
	case 0:
		return tr("下载")
	case 1:
		if p := active[0].percent(); p >= 0 {
			return trf("下载 %d%%", p)
		}
		return tr("下载 · 1")
	default:
		return trf("下载 · %d", len(active))
	}
}

// registerDownloads 让 Untrusted 页面也能下载：mygo 对没有
// OnWillDownload 监听器的 Untrusted 页面会直接取消下载
// （webview-probe 实测根因），必须注册并给出保存路径。
// 每条下载都进记录列表并自动弹出面板，用户立刻知道下到哪。
// downloadAccountName 是下载记录的账号标：多账号模式取所属
// 账号当前名（改名后新下载用新名），单账号模式为空保持旧显示。
func (st *appState) downloadAccountName(tab *accountTab) string {
	if !st.cfg.MultiAccount || tab == nil {
		return ""
	}
	if acc := st.book.accountByID(tab.id); acc != nil {
		return acc.Name
	}
	return ""
}

func (st *appState) registerDownloads(page *mygo.Page, tab *accountTab) {
	if page == nil {
		return // 原生内容窗口没有网页，注册会空指针 panic
	}
	page.OnWillDownload(func(e *mygo.DownloadEvent) {
		now := time.Now()
		// 下载由 WebView 引擎发起，与页面请求共用创建前注入的
		// --proxy-server（主窗与弹窗同一浏览器进程），配置了
		// 代理时网络下载自动经该代理，407 由 setupPageHandlers
		// 的认证处理器应答；本工具没有自实现 HTTP 下载。
		via := downloadVia(st.cfg.Proxy, e.URL)
		id := fmt.Sprintf("%d-%s", now.UnixNano(), sanitizeDownloadName(e.SuggestedName))
		path, err := downloadPath(e.SuggestedName)
		if err != nil {
			e.PreventDefault() // 同步决定，必须在回调里完成
			rec := downloadRecord{
				ID: id, Name: sanitizeDownloadName(e.SuggestedName), URL: e.URL,
				Status: downloadFailed, Via: via, Account: st.downloadAccountName(tab),
				Err:       trf("无法确定保存路径：%s", err.Error()),
				StartedAt: now, FinishedAt: now,
			}
			st.updateUI(func() {
				st.downloads.Set(addDownload(st.downloads.Peek(), rec))
				st.persistDownloads()
				st.showDownloads()
			})
			st.setStatus(trf("下载取消：无法确定保存路径（%s）", err.Error()))
			return
		}
		e.Path = path // 同步赋值，信号更新经 dispatcher
		rec := downloadRecord{
			ID: id, Name: filepath.Base(path), URL: e.URL, Path: path,
			Status: downloadRunning, Via: via, Account: st.downloadAccountName(tab),
			StartedAt: now,
		}
		st.updateUI(func() {
			st.downloads.Set(addDownload(st.downloads.Peek(), rec))
			st.persistDownloads()
			// 下载开始自动弹出面板：文件名、保存完整路径、进度一眼可见。
			st.showDownloads()
		})
		st.setStatus(trf("正在下载（%s）：%s → %s", via, filepath.Base(path), path))
		// beta.14 的 ControlDownload 提供进度（主线程回调）；
		// 百分比变化才更新记录，避免高频重渲染。
		lastPercent := -2
		mygo.ControlDownload(e).OnProgress(func(received, total int64) {
			percent := -1
			if total > 0 {
				percent = int(received * 100 / total)
			}
			if percent == lastPercent && total > 0 {
				return
			}
			lastPercent = percent
			st.updateUI(func() {
				if out, ok := updateDownload(st.downloads.Peek(), id, func(r *downloadRecord) {
					r.Received, r.Total = received, total
				}); ok {
					st.downloads.Set(out)
				}
			})
			if percent >= 0 {
				st.setStatus(trf("正在下载（%s）：%s（%d%%）→ %s", via, filepath.Base(path), percent, path))
			}
		})
	})
	page.OnDownloadDone(func(d *mygo.Download) {
		var size int64
		if d.Err == nil && d.Path != "" {
			if info, err := os.Stat(d.Path); err == nil {
				size = info.Size()
			}
		}
		// 代理失败明示经哪条代理、不自动直连重试，不静默降级。
		failErr := downloadFailure(d.Err, st.cfg.Proxy, d.URL)
		st.updateUI(func() {
			if out, ok := finishDownload(st.downloads.Peek(), d.Path, d.URL, failErr, size, time.Now()); ok {
				st.downloads.Set(out)
				st.persistDownloads()
			}
		})
		if failErr != nil {
			st.setStatus(trf("下载失败：%s（%s）", failErr.Error(), d.URL))
			return
		}
		st.setStatus(trf("下载完成（%s）：%s", downloadVia(st.cfg.Proxy, d.URL), d.Path))
	})
}

// persistDownloads 落盘下载记录；失败只记日志，不打断下载。
func (st *appState) persistDownloads() {
	if err := saveDownloads(downloadsPath(), st.downloads.Peek()); err != nil {
		st.logLine(trf("下载记录保存失败：%s", err.Error()))
	}
}

func downloadsDir() string {
	dir, err := mygo.App.Path(mygo.PathDownloads)
	if err != nil || dir == "" {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return ""
		}
		dir = filepath.Join(home, "Downloads")
	}
	return dir
}

func downloadPath(suggested string) (string, error) {
	dir := downloadsDir()
	if dir == "" {
		return "", errors.New(tr("无法确定下载目录"))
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
