package main

// 多账号标签的账号模型与清单持久化（P15）。
//
// 每标签一个独立命名 Session：主账号（ID="main"）的 Session 名
// 恰为历史的 sessionName(cfg)，升级前已登录的账号不丢；新账号
// ID 为随机十六进制、永不复用，Session 名 sessionName+"-"+ID，
// 改名/换色/排序都不影响数据归属。清单存应用数据目录
// accounts.json（App 名已是 sessionName，各打包应用天然隔离）；
// 数据目录不可用时回退 exe 同目录带 sessionName 的文件名，
// 避免多个打包应用串文件。清单损坏回退单个主账号并由调用方
// 日志明示，原文件不覆盖（下次保存前用户还能抢救）。

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

// mainAccountID 是第一个账号的固定 ID，其 Session 沿用历史名。
const mainAccountID = "main"

// accountColors 是标签色点头像的色板（循环换色）。
var accountColors = []string{
	"#C96F4A", "#5A7FA6", "#5AA469", "#8A6FAE",
	"#C2557A", "#4A9E9E", "#B98A2F", "#6B7C8D",
}

// account 是一个账号标签的持久化模型。LastURL 是该账号上次
// 停留的地址（重开/重启恢复用）；Open=false 为已收起（数据
// 保留、WebView 已销毁）。
type account struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Color   string `json:"color"`
	LastURL string `json:"lastUrl,omitempty"`
	Open    bool   `json:"open"`
}

// accountBook 是账号清单：顺序即标签顺序。
type accountBook struct {
	Version  int       `json:"version"`
	ActiveID string    `json:"activeId"`
	Accounts []account `json:"accounts"`
}

const accountBookVersion = 1

// defaultAccountBook 是全新/回退清单：单个主账号、打开、活跃。
// 默认名按创建时界面语言生成，之后是用户数据不自动翻译。
func defaultAccountBook() accountBook {
	return accountBook{
		Version:  accountBookVersion,
		ActiveID: mainAccountID,
		Accounts: []account{{
			ID: mainAccountID, Name: trf("账号 %d", 1),
			Color: accountColors[0], Open: true,
		}},
	}
}

// normalize 修复清单不变量：至少一个账号、ID 非空不重复、
// 名称/颜色有默认、至少一个打开、ActiveID 指向打开的账号。
// 损坏到无法修复的条目丢弃（调用方已对整文件损坏做回退）。
func (b *accountBook) normalize() {
	seen := map[string]bool{}
	kept := b.Accounts[:0]
	for _, a := range b.Accounts {
		a.ID = strings.TrimSpace(a.ID)
		if a.ID == "" || seen[a.ID] {
			continue
		}
		seen[a.ID] = true
		if strings.TrimSpace(a.Name) == "" {
			a.Name = trf("账号 %d", len(kept)+1)
		}
		if !validAccountColor(a.Color) {
			a.Color = accountColors[len(kept)%len(accountColors)]
		}
		kept = append(kept, a)
	}
	b.Accounts = kept
	if len(b.Accounts) == 0 {
		*b = defaultAccountBook()
		return
	}
	b.Version = accountBookVersion
	open := b.openAccounts()
	if len(open) == 0 {
		b.Accounts[0].Open = true
		open = b.openAccounts()
	}
	if b.accountByID(b.ActiveID) == nil || !b.accountByID(b.ActiveID).Open {
		b.ActiveID = open[0].ID
	}
}

func validAccountColor(c string) bool {
	for _, x := range accountColors {
		if x == c {
			return true
		}
	}
	return false
}

// accountByID 返回清单内账号指针（可就地改），不存在返回 nil。
func (b *accountBook) accountByID(id string) *account {
	for i := range b.Accounts {
		if b.Accounts[i].ID == id {
			return &b.Accounts[i]
		}
	}
	return nil
}

func (b *accountBook) openAccounts() []account {
	var out []account
	for _, a := range b.Accounts {
		if a.Open {
			out = append(out, a)
		}
	}
	return out
}

func (b *accountBook) closedAccounts() []account {
	var out []account
	for _, a := range b.Accounts {
		if !a.Open {
			out = append(out, a)
		}
	}
	return out
}

// newAccountID 生成永不复用的随机账号 ID（16 位十六进制）。
func newAccountID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// nextAccountName 给新账号起名「账号 N」：N 取现有最大编号+1，
// 避免删掉中间账号后重名。
func (b *accountBook) nextAccountName() string {
	max := 0
	for _, a := range b.Accounts {
		var n int
		if _, err := fmt.Sscanf(a.Name, tr("账号 %d"), &n); err == nil && n > max {
			max = n
		}
		// 另一语言的默认名也认，避免切换系统语言后重名。
		if _, err := fmt.Sscanf(a.Name, "Account %d", &n); err == nil && n > max {
			max = n
		}
		if _, err := fmt.Sscanf(a.Name, "账号 %d", &n); err == nil && n > max {
			max = n
		}
	}
	if max < len(b.Accounts) {
		max = len(b.Accounts)
	}
	return trf("账号 %d", max+1)
}

// addAccount 追加一个打开的新账号并切为活跃，返回它。
func (b *accountBook) addAccount(id string) account {
	a := account{
		ID: id, Name: b.nextAccountName(),
		Color: accountColors[len(b.Accounts)%len(accountColors)],
		Open:  true,
	}
	b.Accounts = append(b.Accounts, a)
	b.ActiveID = id
	return a
}

// neighborOpenID 返回 id 附近（优先右侧、其次左侧）打开的账号
// ID，用于收起/删除活跃标签后落点；没有返回 ""。
func (b *accountBook) neighborOpenID(id string) string {
	idx := -1
	for i, a := range b.Accounts {
		if a.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		if open := b.openAccounts(); len(open) > 0 {
			return open[0].ID
		}
		return ""
	}
	for i := idx + 1; i < len(b.Accounts); i++ {
		if b.Accounts[i].Open {
			return b.Accounts[i].ID
		}
	}
	for i := idx - 1; i >= 0; i-- {
		if b.Accounts[i].Open {
			return b.Accounts[i].ID
		}
	}
	return ""
}

// closeAccount 收起标签（数据保留）：至少保留一个打开的，
// 收起活跃标签时切到相邻打开标签。成功返回 true。
func (b *accountBook) closeAccount(id string) bool {
	a := b.accountByID(id)
	if a == nil || !a.Open || len(b.openAccounts()) <= 1 {
		return false
	}
	a.Open = false
	if b.ActiveID == id {
		b.ActiveID = b.neighborOpenID(id)
	}
	return true
}

// reopenAccount 重新打开已收起账号并切为活跃。
func (b *accountBook) reopenAccount(id string) bool {
	a := b.accountByID(id)
	if a == nil {
		return false
	}
	a.Open = true
	b.ActiveID = id
	return true
}

// removeAccount 从清单移除账号（数据清理由调用方对 Session
// 做）。删掉最后一个账号时回到新建的主账号（其 Session 已被
// 调用方清空，语义为空账号）；删活跃账号切相邻。
func (b *accountBook) removeAccount(id string) bool {
	idx := -1
	for i, a := range b.Accounts {
		if a.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	wasActive := b.ActiveID == id
	b.Accounts = append(b.Accounts[:idx], b.Accounts[idx+1:]...)
	if len(b.Accounts) == 0 {
		*b = defaultAccountBook()
		return true
	}
	if len(b.openAccounts()) == 0 {
		b.Accounts[0].Open = true
	}
	if wasActive || b.accountByID(b.ActiveID) == nil || !b.accountByID(b.ActiveID).Open {
		b.ActiveID = b.neighborOpenID(id)
		if b.ActiveID == "" {
			b.ActiveID = b.openAccounts()[0].ID
		}
	}
	return true
}

// cycleAccountColor 把账号颜色换到色板下一个。
func (b *accountBook) cycleAccountColor(id string) bool {
	a := b.accountByID(id)
	if a == nil {
		return false
	}
	for i, c := range accountColors {
		if c == a.Color {
			a.Color = accountColors[(i+1)%len(accountColors)]
			return true
		}
	}
	a.Color = accountColors[0]
	return true
}

// accountSessionName 是账号的 Session 名：主账号恰为历史
// sessionName(cfg)（保登录态），其余在其后加账号 ID。
func accountSessionName(cfg AppConfig, a account) string {
	if a.ID == mainAccountID {
		return sessionName(cfg)
	}
	return sessionName(cfg) + "-" + a.ID
}

// cycleOpenAccountID 是 Ctrl+Tab 的纯逻辑：在打开的标签间
// 循环到下一个（dir=+1）或上一个（dir=-1）。
func (b *accountBook) cycleOpenAccountID(dir int) string {
	open := b.openAccounts()
	if len(open) == 0 {
		return ""
	}
	idx := 0
	for i, a := range open {
		if a.ID == b.ActiveID {
			idx = i
			break
		}
	}
	n := len(open)
	return open[((idx+dir)%n+n)%n].ID
}

// nthOpenAccountID 是 Ctrl+1~9 的纯逻辑：第 n 个打开的标签
// （1 起），超出返回 ""。
func (b *accountBook) nthOpenAccountID(n int) string {
	open := b.openAccounts()
	if n < 1 || n > len(open) {
		return ""
	}
	return open[n-1].ID
}

// accountsPath 是清单文件路径：应用数据目录 accounts.json；
// 不可用时回退 exe 同目录 pagepack-accounts-<session>.json。
func accountsPath(cfg AppConfig) string {
	if dir, err := mygo.App.Path(mygo.PathUserData); err == nil && dir != "" {
		return filepath.Join(dir, "accounts.json")
	}
	name := "pagepack-accounts-" + sessionName(cfg) + ".json"
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), name)
	}
	return name
}

// loadAccountBook 读清单：文件不存在返回默认清单无错误；
// 损坏/不合法返回默认清单 + 错误，调用方日志明示且不覆盖
// 原文件（直到下一次正常保存）。
func loadAccountBook(path string) (accountBook, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return defaultAccountBook(), nil
		}
		return defaultAccountBook(), err
	}
	var book accountBook
	if err := json.Unmarshal(data, &book); err != nil {
		return defaultAccountBook(), err
	}
	if len(book.Accounts) == 0 {
		return defaultAccountBook(), fmt.Errorf("accounts list is empty")
	}
	book.normalize()
	return book, nil
}

// saveAccountBook 原子落盘清单（临时文件 + 改名），0600。
func saveAccountBook(path string, book accountBook) error {
	data, err := json.MarshalIndent(book, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".accounts-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}
