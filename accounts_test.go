package main

import (
	"os"

	"github.com/egoist/mygo"
	"path/filepath"
	"testing"
)

func TestMainAccountSessionNameMatchesLegacy(t *testing.T) {
	cfg := AppConfig{Name: "Muse", URL: "https://muse.ai"}
	book := defaultAccountBook()
	main := book.Accounts[0]
	if main.ID != mainAccountID {
		t.Fatalf("默认账号 ID 应为 main，得到 %q", main.ID)
	}
	// 迁移关键：主账号 Session 名必须与历史 sessionName 完全一致。
	if got, want := accountSessionName(cfg, main), sessionName(cfg); got != want {
		t.Fatalf("主账号 Session 名 %q != 历史 %q，登录态会丢", got, want)
	}
	other := account{ID: "abc123"}
	if got := accountSessionName(cfg, other); got != sessionName(cfg)+"-abc123" {
		t.Fatalf("新账号 Session 名应为历史名+ID，得到 %q", got)
	}
	// 改名不影响 Session 名（数据归属只看 ID）。
	other.Name = "改名后"
	if accountSessionName(cfg, other) != sessionName(cfg)+"-abc123" {
		t.Fatal("改名不应改变 Session 名")
	}
}

func TestAccountBookAddCloseReopenRemove(t *testing.T) {
	book := defaultAccountBook()
	a2 := book.addAccount("id2")
	if book.ActiveID != "id2" || a2.Name != "账号 2" || !a2.Open {
		t.Fatalf("addAccount: %+v active=%s", a2, book.ActiveID)
	}
	book.addAccount("id3")
	// 收起活跃标签切相邻（左侧 id2）。
	if !book.closeAccount("id3") || book.ActiveID != "id2" {
		t.Fatalf("close active: active=%s", book.ActiveID)
	}
	if book.accountByID("id3").Open {
		t.Fatal("收起后 Open 应为 false（数据保留、条目还在）")
	}
	// 重新打开切为活跃。
	if !book.reopenAccount("id3") || book.ActiveID != "id3" {
		t.Fatal("reopen 应切为活跃")
	}
	// 收起到只剩一个后拒绝再收。
	book.closeAccount("id3")
	book.closeAccount(mainAccountID)
	if book.closeAccount("id2") {
		t.Fatal("最后一个打开的标签不应能收起")
	}
	// 删除活跃账号切相邻；删光回到新建主账号。
	book.reopenAccount("id3")
	if !book.removeAccount("id3") || book.ActiveID != "id2" {
		t.Fatalf("remove active: active=%s", book.ActiveID)
	}
	book.removeAccount("id2")
	book.removeAccount(mainAccountID)
	if len(book.Accounts) != 1 || book.Accounts[0].ID != mainAccountID ||
		book.ActiveID != mainAccountID || !book.Accounts[0].Open {
		t.Fatalf("删光应回到新建主账号: %+v", book)
	}
}

func TestAccountBookNormalizeRepairs(t *testing.T) {
	book := accountBook{ActiveID: "gone", Accounts: []account{
		{ID: "a", Name: "", Color: "bad", Open: false},
		{ID: "a", Name: "重复", Open: true},
		{ID: "", Name: "无ID", Open: true},
		{ID: "b", Name: "乙", Color: accountColors[1], Open: false},
	}}
	book.normalize()
	if len(book.Accounts) != 2 {
		t.Fatalf("应去重丢无ID，剩 2 个: %+v", book.Accounts)
	}
	if len(book.openAccounts()) != 1 || book.ActiveID != "a" {
		t.Fatalf("应至少打开一个且活跃指向打开的: %+v", book)
	}
	if book.Accounts[0].Name == "" || !validAccountColor(book.Accounts[0].Color) {
		t.Fatalf("名称/颜色应补默认: %+v", book.Accounts[0])
	}
	empty := accountBook{}
	empty.normalize()
	if len(empty.Accounts) != 1 || empty.ActiveID != mainAccountID {
		t.Fatalf("空清单应回退主账号: %+v", empty)
	}
}

func TestAccountBookPersistenceAndCorruptFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "accounts.json")
	// 不存在 → 默认清单无错误。
	book, err := loadAccountBook(path)
	if err != nil || len(book.Accounts) != 1 {
		t.Fatalf("missing file: %v %+v", err, book)
	}
	book.addAccount("id2")
	book.accountByID("id2").LastURL = "https://muse.ai/chat/1"
	if err := saveAccountBook(path, book); err != nil {
		t.Fatal(err)
	}
	got, err := loadAccountBook(path)
	if err != nil || len(got.Accounts) != 2 || got.ActiveID != "id2" ||
		got.accountByID("id2").LastURL != "https://muse.ai/chat/1" {
		t.Fatalf("round trip: %v %+v", err, got)
	}
	// 损坏 → 默认清单 + 错误，原文件不被覆盖。
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = loadAccountBook(path)
	if err == nil || len(got.Accounts) != 1 || got.Accounts[0].ID != mainAccountID {
		t.Fatalf("corrupt should fall back with error: %v %+v", err, got)
	}
	if data, _ := os.ReadFile(path); string(data) != "{not json" {
		t.Fatal("损坏原文件不应被覆盖")
	}
}

func TestAccountShortcutLogic(t *testing.T) {
	book := defaultAccountBook()
	book.addAccount("id2")
	book.addAccount("id3")
	book.closeAccount("id2") // 打开: main, id3；活跃 id3
	if got := book.cycleOpenAccountID(1); got != mainAccountID {
		t.Fatalf("Ctrl+Tab 应循环到 main，得到 %s", got)
	}
	book.ActiveID = mainAccountID
	if got := book.cycleOpenAccountID(-1); got != "id3" {
		t.Fatalf("Ctrl+Shift+Tab 应循环到 id3，得到 %s", got)
	}
	if got := book.nthOpenAccountID(2); got != "id3" {
		t.Fatalf("Ctrl+2 应是第 2 个打开标签 id3，得到 %s", got)
	}
	if got := book.nthOpenAccountID(3); got != "" {
		t.Fatalf("Ctrl+3 超出应为空，得到 %s", got)
	}
}

func TestNewAccountIDUniqueHex(t *testing.T) {
	a, err := newAccountID()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := newAccountID()
	if a == b || len(a) != 16 {
		t.Fatalf("ID 应为 16 位十六进制且不重复: %q %q", a, b)
	}
}

func TestPopupWindowOptionsCarriesTabSession(t *testing.T) {
	st := &appState{cfg: AppConfig{Name: "Muse", URL: "https://muse.ai", UserAgent: edgeUA}}
	// Session 对象本身不建 WebView 也可构造（NewSession 只登记）。
	tab := &accountTab{id: "id2", session: mygo.NewSession("pagepack-test-id2")}
	opts := st.popupWindowOptions(tab, mygo.WindowOpenRequest{URL: "https://muse.ai"})
	if opts.Page.Session != tab.session {
		t.Fatal("弹窗选项必须显式传所属标签 Session")
	}
	if opts.Width != 1000 || opts.Height != 700 {
		t.Fatalf("弹窗默认尺寸: %dx%d", opts.Width, opts.Height)
	}
}
