package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// PagePack 构建器同时是打包应用的管理平台/总入口：应用库
// （history.json，旧版打包记录格式自动迁移）保存每个打包应用
// 的完整配置，可直接启动/重新打包/编辑；操作记录单独存
// operations.json。两文件都在构建器 exe 同目录。
//
// 代理密码不以明文进应用库：用机器密钥（主机名+用户名+主目录
// 派生）AES-GCM 加密存储。换机器/改主机名后解不开，需在编辑
// 里重填密码——这是刻意的，应用库文件被拷走也读不出密码。
// 注意打包产物尾部配置里代理密码仍是明文（应用运行时要用），
// 带凭据的产物不要分享给他人。

const (
	libraryVersion = 2
	opsMax         = 500
)

// appEntry 是应用库里一个打包应用。Config.Proxy.Password 恒为空，
// 密码只存 PasswordEnc（机器密钥加密）。Legacy 表示由旧版
// history.json 迁移而来、配置不完整（只有名称/URL/输出/代理
// 摘要）：重新打包时会先尝试从产物尾部配置恢复完整配置，
// 恢复不了则要求先编辑补全，不静默用直连重打。
type appEntry struct {
	ID           string    `json:"id"`
	Config       AppConfig `json:"config"`
	PasswordEnc  string    `json:"passwordEnc,omitempty"`
	IconPath     string    `json:"iconPath,omitempty"`
	Out          string    `json:"out"`
	Size         int64     `json:"size"`
	PackedAt     time.Time `json:"packedAt"`
	LastLaunchAt time.Time `json:"lastLaunchAt,omitempty"`
	Legacy       bool      `json:"legacy,omitempty"`
	LegacyProxy  string    `json:"legacyProxy,omitempty"`

	// 文件状态是运行时刷新的，不落盘。
	FileExists  bool  `json:"-"`
	FileSize    int64 `json:"-"`
	SizeChanged bool  `json:"-"`
}

func (e appEntry) name() string {
	if n := strings.TrimSpace(e.Config.Name); n != "" {
		return n
	}
	return filepath.Base(e.Out)
}

func (e appEntry) proxySummary() string {
	if e.Legacy && e.LegacyProxy != "" {
		return e.LegacyProxy
	}
	return e.Config.Proxy.summary()
}

// appID 按输出路径派生：同一输出路径重打/编辑始终是同一条目。
func appID(out string) string {
	p := filepath.Clean(strings.TrimSpace(out))
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	sum := sha256.Sum256([]byte(p))
	return hex.EncodeToString(sum[:8])
}

// libraryFile 是 history.json 的新格式（version 2）。
type libraryFile struct {
	Version int        `json:"version"`
	Apps    []appEntry `json:"apps"`
}

// historyEntry 是旧版打包记录格式，仅用于迁移读取。
type historyEntry struct {
	Time  time.Time `json:"time"`
	Name  string    `json:"name"`
	URL   string    `json:"url"`
	Out   string    `json:"out"`
	Size  int64     `json:"size"`
	Proxy string    `json:"proxy"`
}

// libraryPath 是应用库文件（沿用旧 history.json 路径，旧记录
// 在此自动迁移，不丢数据）。
func libraryPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "history.json"
	}
	return filepath.Join(filepath.Dir(exe), "history.json")
}

func operationsPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "operations.json"
	}
	return filepath.Join(filepath.Dir(exe), "operations.json")
}

// loadLibrary 读应用库；旧版数组格式迁移为 Legacy 条目
// （同一输出路径只留最新一条）。文件不存在/损坏返回空库。
func loadLibrary(path string) []appEntry {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	trimmed := strings.TrimSpace(string(data))
	if strings.HasPrefix(trimmed, "[") {
		var old []historyEntry
		if json.Unmarshal(data, &old) != nil {
			return nil
		}
		return migrateHistory(old)
	}
	var f libraryFile
	if json.Unmarshal(data, &f) != nil {
		return nil
	}
	for i := range f.Apps {
		if f.Apps[i].ID == "" {
			f.Apps[i].ID = appID(f.Apps[i].Out)
		}
		// 防御：库文件被手工改出明文密码也不保留。
		f.Apps[i].Config.Proxy.Password = ""
	}
	sortApps(f.Apps)
	return f.Apps
}

func migrateHistory(old []historyEntry) []appEntry {
	seen := map[string]bool{}
	var apps []appEntry
	for _, h := range old { // 旧格式最新在前
		if strings.TrimSpace(h.Out) == "" {
			continue
		}
		id := appID(h.Out)
		if seen[id] {
			continue
		}
		seen[id] = true
		cfg := AppConfig{Name: h.Name, URL: h.URL}
		cfg.defaults()
		apps = append(apps, appEntry{
			ID: id, Config: cfg, Out: h.Out, Size: h.Size,
			PackedAt: h.Time, Legacy: true, LegacyProxy: h.Proxy,
		})
	}
	sortApps(apps)
	return apps
}

func sortApps(apps []appEntry) {
	sort.SliceStable(apps, func(i, j int) bool {
		return apps[i].PackedAt.After(apps[j].PackedAt)
	})
}

func saveLibrary(path string, apps []appEntry) error {
	clean := make([]appEntry, len(apps))
	copy(clean, apps)
	for i := range clean {
		clean[i].Config.Proxy.Password = "" // 明文密码永不落盘
	}
	data, err := json.MarshalIndent(libraryFile{Version: libraryVersion, Apps: clean}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

// writeFileAtomic 先写临时文件再改名，避免写一半损坏库文件。
func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// upsertApp 把条目放进应用库（同 ID 覆盖、最新打包在前）。
func upsertApp(apps []appEntry, e appEntry) []appEntry {
	out := make([]appEntry, 0, len(apps)+1)
	out = append(out, e)
	for _, a := range apps {
		if a.ID != e.ID {
			out = append(out, a)
		}
	}
	sortApps(out)
	return out
}

func removeApp(apps []appEntry, id string) []appEntry {
	out := []appEntry{}
	for _, a := range apps {
		if a.ID != id {
			out = append(out, a)
		}
	}
	return out
}

func findApp(apps []appEntry, id string) (appEntry, bool) {
	for _, a := range apps {
		if a.ID == id {
			return a, true
		}
	}
	return appEntry{}, false
}

// refreshFileStatus 刷新每条的文件存在/大小状态（文件缺失、
// 大小与打包时不一致都标出来，缺失可重新打包恢复）。
func refreshFileStatus(apps []appEntry) []appEntry {
	out := make([]appEntry, len(apps))
	copy(out, apps)
	for i := range out {
		info, err := os.Stat(out[i].Out)
		if err != nil || !info.Mode().IsRegular() {
			out[i].FileExists = false
			out[i].FileSize = 0
			out[i].SizeChanged = false
			continue
		}
		out[i].FileExists = true
		out[i].FileSize = info.Size()
		out[i].SizeChanged = out[i].Size > 0 && info.Size() != out[i].Size
	}
	return out
}

// filterApps 按名称/URL/输出路径/代理摘要搜索过滤（大小写不敏感）。
func filterApps(apps []appEntry, query string) []appEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return apps
	}
	out := []appEntry{}
	for _, a := range apps {
		hay := strings.ToLower(strings.Join([]string{
			a.name(), a.Config.URL, a.Out, a.proxySummary(),
		}, "\n"))
		if strings.Contains(hay, q) {
			out = append(out, a)
		}
	}
	return out
}

// --- 代理密码加密（机器密钥） ---

var (
	machineKeyOnce sync.Once
	machineKeyVal  []byte
)

// machineKey 由主机名+用户名+主目录+系统派生。同一台机器同一
// 用户稳定；库文件拷到别的机器解不开密码。
func machineKey() []byte {
	machineKeyOnce.Do(func() {
		host, _ := os.Hostname()
		username := os.Getenv("USERNAME")
		if username == "" {
			username = os.Getenv("USER")
		}
		if u, err := user.Current(); err == nil && u.Username != "" {
			username = u.Username
		}
		home, _ := os.UserHomeDir()
		sum := sha256.Sum256([]byte(strings.Join(
			[]string{"pagepack-library-v1", runtime.GOOS, host, username, home}, "|")))
		machineKeyVal = sum[:]
	})
	return machineKeyVal
}

func encryptSecret(plain string, key []byte) (string, error) {
	if plain == "" {
		return "", nil
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return "v1:" + base64.StdEncoding.EncodeToString(sealed), nil
}

func decryptSecret(enc string, key []byte) (string, error) {
	if enc == "" {
		return "", nil
	}
	raw, ok := strings.CutPrefix(enc, "v1:")
	if !ok {
		return "", errors.New(tr("代理密码密文格式未知"))
	}
	sealed, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return "", errors.New(tr("代理密码密文损坏"))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(sealed) < gcm.NonceSize() {
		return "", errors.New(tr("代理密码密文损坏"))
	}
	plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], nil)
	if err != nil {
		return "", errors.New(tr("代理密码解密失败（应用库可能来自另一台机器，请编辑重填密码）"))
	}
	return string(plain), nil
}

// entryFromConfig 由一次成功打包生成应用库条目（密码加密存）。
func entryFromConfig(cfg AppConfig, iconPath, out string, size int64, now time.Time) (appEntry, error) {
	enc, err := encryptSecret(cfg.Proxy.Password, machineKey())
	if err != nil {
		return appEntry{}, err
	}
	stored := cfg
	stored.Proxy.Password = ""
	return appEntry{
		ID: appID(out), Config: stored, PasswordEnc: enc,
		IconPath: iconPath, Out: out, Size: size, PackedAt: now,
	}, nil
}

// fullConfig 还原可直接打包的完整配置（含解密后的代理密码）。
// Legacy 条目先尝试从产物尾部配置恢复；恢复不了返回错误，
// 要求先编辑补全，不静默降级。
func (e appEntry) fullConfig() (AppConfig, error) {
	if e.Legacy {
		if cfg, err := readTailConfig(e.Out); err == nil && cfg != nil {
			return *cfg, nil
		}
		return AppConfig{}, errors.New(tr("这是旧版记录，配置不完整且产物文件读不到尾部配置：请先「编辑配置」补全（尤其代理）再重新打包"))
	}
	cfg := e.Config
	pass, err := decryptSecret(e.PasswordEnc, machineKey())
	if err != nil {
		return AppConfig{}, err
	}
	cfg.Proxy.Password = pass
	cfg.defaults()
	return cfg, cfg.Validate()
}

// --- 操作记录 ---

// opKind 是操作记录类型；失败用 OK=false 表示并在界面标红，
// 不单独占一种类型，方便看清是哪步失败。
type opKind string

const (
	opPack   opKind = "pack"
	opRepack opKind = "repack"
	opLaunch opKind = "launch"
	opEdit   opKind = "edit"
	opRemove opKind = "remove"
)

func (k opKind) label() string {
	switch k {
	case opPack:
		return tr("打包")
	case opRepack:
		return tr("重新打包")
	case opLaunch:
		return tr("启动")
	case opEdit:
		return tr("编辑配置")
	case opRemove:
		return tr("移除")
	default:
		return string(k)
	}
}

// opEntry 是一条操作记录：打包/重打/启动/编辑/移除及失败。
type opEntry struct {
	Time   time.Time `json:"time"`
	Kind   opKind    `json:"kind"`
	OK     bool      `json:"ok"`
	Name   string    `json:"name,omitempty"`
	Out    string    `json:"out,omitempty"`
	Detail string    `json:"detail,omitempty"`
}

func loadOps(path string) []opEntry {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var ops []opEntry
	if json.Unmarshal(data, &ops) != nil {
		return nil
	}
	if len(ops) > opsMax {
		ops = ops[:opsMax]
	}
	return ops
}

func saveOps(path string, ops []opEntry) error {
	if len(ops) > opsMax {
		ops = ops[:opsMax]
	}
	data, err := json.MarshalIndent(ops, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

// appendOp 把一条操作记录加到最前面并落盘，返回新列表。
func appendOp(path string, ops []opEntry, e opEntry) ([]opEntry, error) {
	out := append([]opEntry{e}, ops...)
	if len(out) > opsMax {
		out = out[:opsMax]
	}
	return out, saveOps(path, out)
}

func clearOps(path string) error {
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// --- 构建器偏好（应用库视图 + 界面语言模式） ---

type builderPrefs struct {
	LibraryView  string `json:"libraryView"`            // grid / list
	LanguageMode string `json:"languageMode,omitempty"` // system / en，空 = 没保存过
}

func prefsPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "builder-prefs.json"
	}
	return filepath.Join(filepath.Dir(exe), "builder-prefs.json")
}

// loadBuilderPrefs 读构建器偏好：文件不存在返回空偏好无错误；
// 损坏返回空偏好 + 错误，调用方决定是否记日志回退。
func loadBuilderPrefs(path string) (builderPrefs, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return builderPrefs{}, nil
		}
		return builderPrefs{}, err
	}
	var p builderPrefs
	if err := json.Unmarshal(data, &p); err != nil {
		return builderPrefs{}, err
	}
	return p, nil
}

func saveBuilderPrefs(path string, p builderPrefs) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

// loadLibraryView 读应用库视图偏好，默认网格（启动器风格）。
func loadLibraryView(path string) string {
	p, err := loadBuilderPrefs(path)
	if err != nil || p.LibraryView != "list" {
		return "grid"
	}
	return "list"
}

// saveLibraryView 保存视图偏好，保留已存的语言模式不被覆盖。
func saveLibraryView(path, view string) error {
	if view != "list" {
		view = "grid"
	}
	p, _ := loadBuilderPrefs(path)
	p.LibraryView = view
	return saveBuilderPrefs(path, p)
}

// loadBuilderLangMode 读构建器保存的语言模式：没保存过返回
// found=false；文件损坏或模式非法返回错误，调用方记日志并
// 回退跟随系统。
func loadBuilderLangMode(path string) (mode string, found bool, err error) {
	p, err := loadBuilderPrefs(path)
	if err != nil {
		return "", false, err
	}
	if p.LanguageMode == "" {
		return "", false, nil
	}
	if !validLangMode(p.LanguageMode) {
		return "", false, errInvalidLangMode(p.LanguageMode)
	}
	return p.LanguageMode, true, nil
}

// saveBuilderLangMode 保存构建器语言模式，保留视图偏好。
func saveBuilderLangMode(path, mode string) error {
	if !validLangMode(mode) {
		return errInvalidLangMode(mode)
	}
	p, _ := loadBuilderPrefs(path)
	p.LanguageMode = mode
	return saveBuilderPrefs(path, p)
}
