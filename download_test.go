package main

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestDownloadButtonLabel(t *testing.T) {
	if got := downloadButtonLabel(nil); got != "下载" {
		t.Fatalf("无进行中应为「下载」， got %q", got)
	}
	one := []downloadRecord{{Status: downloadRunning, Received: 45, Total: 100}}
	if got := downloadButtonLabel(one); got != "下载 45%" {
		t.Fatalf("单条进行中应显示百分比， got %q", got)
	}
	unknown := []downloadRecord{{Status: downloadRunning}}
	if got := downloadButtonLabel(unknown); got != "下载 · 1" {
		t.Fatalf("总量未知应显示条数， got %q", got)
	}
	two := append(one, downloadRecord{Status: downloadRunning},
		downloadRecord{Status: downloadDone})
	if got := downloadButtonLabel(two); got != "下载 · 2" {
		t.Fatalf("多条进行中应显示条数， got %q", got)
	}
}

func TestDownloadRecordStatusTextAndSize(t *testing.T) {
	r := downloadRecord{Status: downloadRunning, Received: 1, Total: 4}
	if r.statusText() != "下载中 25%" {
		t.Fatalf("statusText = %q", r.statusText())
	}
	r = downloadRecord{Status: downloadFailed, Err: "网络断开"}
	if r.statusText() != "失败：网络断开" {
		t.Fatalf("statusText = %q", r.statusText())
	}
	if formatSize(0) != "" || formatSize(512) != "512 B" ||
		formatSize(1536) != "1.5 KiB" || formatSize(5<<20) != "5.0 MiB" {
		t.Fatal("formatSize 不对")
	}
}

func TestFinishDownloadMatchesLatestRunning(t *testing.T) {
	now := time.Now()
	records := []downloadRecord{
		{ID: "new", Path: "/dl/a.zip", URL: "https://x/a", Status: downloadRunning},
		{ID: "old", Path: "/dl/a.zip", URL: "https://x/a", Status: downloadDone},
	}
	out, ok := finishDownload(records, "/dl/a.zip", "https://x/a", nil, 123, now)
	if !ok || out[0].Status != downloadDone || out[0].Size != 123 || out[0].FinishedAt != now {
		t.Fatalf("完成对账失败: %+v ok=%v", out[0], ok)
	}
	out, ok = finishDownload(records, "/dl/a.zip", "", errors.New("断开"), 0, now)
	if !ok || out[0].Status != downloadFailed || out[0].Err != "断开" {
		t.Fatalf("失败对账失败: %+v ok=%v", out[0], ok)
	}
	if _, ok := finishDownload(records, "/dl/none", "", nil, 0, now); ok {
		t.Fatal("无匹配不应更新")
	}
}

func TestDownloadsPersistAndInterrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "downloads.json")
	records := []downloadRecord{
		{ID: "1", Name: "a.zip", Path: "/dl/a.zip", Status: downloadRunning, StartedAt: time.Now()},
		{ID: "2", Name: "b.pdf", Path: "/dl/b.pdf", Status: downloadDone, Size: 42, StartedAt: time.Now()},
	}
	if err := saveDownloads(path, records); err != nil {
		t.Fatal(err)
	}
	got := loadDownloads(path)
	if len(got) != 2 || got[1].Status != downloadDone || got[1].Size != 42 {
		t.Fatalf("历史读回不对: %+v", got)
	}
	// 上次退出时还在下载的，读回标已中断，不停在「下载中」。
	if got[0].Status != downloadFailed || got[0].Err == "" {
		t.Fatalf("中断记录未标记: %+v", got[0])
	}
	if loadDownloads(filepath.Join(t.TempDir(), "none.json")) != nil {
		t.Fatal("无文件应返回 nil")
	}
}

func TestAddDownloadCapsAtMax(t *testing.T) {
	var records []downloadRecord
	for i := 0; i < downloadsMax+5; i++ {
		records = addDownload(records, downloadRecord{ID: string(rune('a' + i%26))})
	}
	if len(records) != downloadsMax {
		t.Fatalf("应截断到 %d， got %d", downloadsMax, len(records))
	}
}
