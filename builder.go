package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/Cyenoch/mygoicons/lucide"
	kit "github.com/Cyenoch/mygoui/uiarc"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/learningdog1/pagepack/assets"
)

// builderVersion 是构建器版本（关于页展示）。
const builderVersion = "0.4.1"

// logoBitmap 是侧栏品牌与关于页的 Logo 位图（PNG 而非 SVG：
// 避免部分平台 SVG 渲染成黑块；白底圆角在深色模式下也可见）。
var logoBitmap, _ = ui.DecodeBitmap(assets.Logo128PNG)

// 构建器界面参考 mygoui 的 Kanban Board 屏（Linear 风格）：
// 左侧边栏导航、顶部栏标题+右侧主按钮、浅灰底+白卡片、
// 圆角、胶囊单选、细边框、克制排版。复用 kit.Scaffold /
// SidebarWith / TitleBar 与 gallery 的 screenAppScaffold 布局方式。
type builderState struct {
	win  *mygo.Window
	disp *uiDispatcher // 跨线程 UI 更新统一入口（见 dispatcher.go）

	nav        *ui.Signal[string] // library / new / ops / about
	collapsed  *ui.Signal[bool]
	apps       *ui.Signal[[]appEntry]
	ops        *ui.Signal[[]opEntry]
	search     *ui.Signal[string]
	highlight  *ui.Signal[string] // 应用库里刚打包/重打的高亮条目 ID
	editingID  *ui.Signal[string] // 正在编辑的应用库条目 ID（空=新建）
	storedIcon []byte             // 编辑时原配置的图标（未重新选择文件时沿用）
	libView    *ui.Signal[string] // 应用库视图 grid（启动器网格）/ list
	trayHandle *mygo.Tray
	appearance *kit.Appearance
	// 自检面板状态（见 selfcheck.go）：托盘/单实例真实结果 +
	// 最近一次采集的逐项清单与复制反馈。
	trayState   string
	trayOK      diagState
	singleState string
	singleOK    diagState
	diagItems   *ui.Signal[[]diagItem]
	diagCopied  *ui.Signal[string]
	diagInput   diagInput

	// 菜单触发的移除/删除确认（右键/角落菜单没有按钮触发器）。
	confirmOpen   *ui.Signal[bool]
	confirmDelete *ui.Signal[bool]
	pendingRemove appEntry

	name        *ui.Signal[string]
	url         *ui.Signal[string]
	width       *ui.Signal[float64]
	height      *ui.Signal[float64]
	userAgent   *ui.Signal[string]
	iconPath    *ui.Signal[string]
	iconPreview *ui.Signal[*ui.Bitmap]
	iconInfo    *ui.Signal[string]
	outPath     *ui.Signal[string]

	proxyKind *ui.Signal[int] // 0 直连 1 HTTP 2 SOCKS5
	proxyHost *ui.Signal[string]
	proxyPort *ui.Signal[string]
	proxyUser *ui.Signal[string]
	proxyPass *ui.Signal[string]

	showBar  *ui.Signal[bool]
	tray     *ui.Signal[bool]
	single   *ui.Signal[bool]
	multi    *ui.Signal[bool]
	langMode *ui.Signal[string] // 构建器自身界面语言模式 system/en（重启生效）
	packLang *ui.Signal[string] // 打包表单的打包应用语言模式 system/en
	status   *ui.Signal[string]
	statusOK *ui.Signal[bool]
}

func newBuilderState() *builderState {
	home, _ := os.UserHomeDir()
	return &builderState{
		disp: newUIDispatcher(),
		nav:  ui.NewSignal("library"), collapsed: ui.NewSignal(false),
		apps:      ui.NewSignalFunc(refreshFileStatus(loadLibrary(libraryPath())), nil),
		ops:       ui.NewSignalFunc(loadOps(operationsPath()), nil),
		search:    ui.NewSignal(""),
		highlight: ui.NewSignal(""), editingID: ui.NewSignal(""),
		libView:       ui.NewSignal(loadLibraryView(prefsPath())),
		confirmOpen:   ui.NewSignal(false),
		confirmDelete: ui.NewSignal(false),
		name:          ui.NewSignal("Muse"), url: ui.NewSignal("https://muse.ai"),
		width: ui.NewSignal(1180.0), height: ui.NewSignal(800.0),
		userAgent: ui.NewSignal(edgeUA), iconPath: ui.NewSignal(""),
		iconPreview: ui.NewSignal[*ui.Bitmap](nil), iconInfo: ui.NewSignal(""),
		outPath:   ui.NewSignal(filepath.Join(home, "Muse.exe")),
		proxyKind: ui.NewSignal(0), proxyHost: ui.NewSignal("127.0.0.1"),
		proxyPort: ui.NewSignal("7890"), proxyUser: ui.NewSignal(""),
		proxyPass: ui.NewSignal(""),
		diagItems: ui.NewSignalFunc([]diagItem{}, nil), diagCopied: ui.NewSignal(""),
		showBar: ui.NewSignal(false), tray: ui.NewSignal(true),
		single: ui.NewSignal(true), multi: ui.NewSignal(true),
		langMode: ui.NewSignal(builderLangModeOrSystem()),
		packLang: ui.NewSignal(langModeSystem), status: ui.NewSignal(""),
		statusOK: ui.NewSignal(false),
	}
}

func (b *builderState) config() (AppConfig, error) {
	cfg := AppConfig{
		Name: strings.TrimSpace(b.name.Peek()), URL: strings.TrimSpace(b.url.Peek()),
		Width: int(b.width.Peek()), Height: int(b.height.Peek()),
		UserAgent:      strings.TrimSpace(b.userAgent.Peek()),
		ShowAddressBar: b.showBar.Peek(), Tray: b.tray.Peek(),
		SingleInstance: b.single.Peek(), MultiAccount: b.multi.Peek(),
		LanguageMode: b.packLang.Peek(),
	}
	switch b.proxyKind.Peek() {
	case 1:
		cfg.Proxy.Type = ProxyHTTP
	case 2:
		cfg.Proxy.Type = ProxySOCKS5
	default:
		cfg.Proxy.Type = ProxyDirect
	}
	if cfg.Proxy.Enabled() {
		port, err := strconv.Atoi(strings.TrimSpace(b.proxyPort.Peek()))
		if err != nil {
			return cfg, errors.New(tr("代理端口需为数字"))
		}
		cfg.Proxy.Host = strings.TrimSpace(b.proxyHost.Peek())
		cfg.Proxy.Port = port
		cfg.Proxy.Username = strings.TrimSpace(b.proxyUser.Peek())
		cfg.Proxy.Password = b.proxyPass.Peek()
	}
	if p := strings.TrimSpace(b.iconPath.Peek()); p != "" {
		icon, err := loadIconFile(p)
		if err != nil {
			return cfg, err
		}
		cfg.IconPNG = icon.PNG
	} else if len(b.storedIcon) > 0 {
		cfg.IconPNG = b.storedIcon
	}
	cfg.defaults()
	if u, err := normalizeURL(cfg.URL); err == nil {
		cfg.URL = u
	}
	return cfg, cfg.Validate()
}

func (b *builderState) fail(format string, args ...any) {
	b.statusOK.Set(false)
	b.status.Set(fmt.Sprintf(format, args...))
}

// updateUI 把信号写入切回主线程：统一经 dispatcher 投递到
// 构建器窗口（视图挂载前排队重放）。goroutine/外部回调里
// 直接 Set 信号会与渲染竞态甚至崩进程，禁止绕过这里。
func (b *builderState) updateUI(fn func()) {
	b.disp.post("builder", fn)
}

func (b *builderState) failAsync(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	b.updateUI(func() {
		b.statusOK.Set(false)
		b.status.Set(msg)
	})
}

// builderLogPath 是构建器日志（exe 同目录），panic 兜底写这里。
func builderLogPath() string {
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), "pagepack-builder.log")
	}
	return "pagepack-builder.log"
}

func appendBuilderLog(context string, recovered any) {
	line := fmt.Sprintf("[%s] %s panic: %v\n%s\n",
		time.Now().Format(time.RFC3339), context, recovered, debug.Stack())
	f, err := os.OpenFile(builderLogPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line)
}

// guard 包住主线程事件处理：panic 时写日志+状态栏明示，不静默死掉。
func (b *builderState) guard(name string, fn func()) func() {
	return func() {
		defer func() {
			if r := recover(); r != nil {
				appendBuilderLog(name, r)
				b.fail(tr("%s出错（已记录到 pagepack-builder.log）：%v"), name, r)
			}
		}()
		fn()
	}
}

// guardAsync 是 goroutine 版：恢复后经主线程更新状态栏。
func (b *builderState) guardAsync(name string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			appendBuilderLog(name, r)
			b.failAsync(tr("%s出错（已记录到 pagepack-builder.log）：%v"), name, r)
		}
	}()
	fn()
}

// recordOp 记一条操作记录（打包/重打/启动/编辑/移除/失败）。
// 落盘失败只提示，不影响操作本身。
func (b *builderState) recordOp(kind opKind, ok bool, name, out, detail string) {
	ops, err := appendOp(operationsPath(), b.ops.Peek(), opEntry{
		Time: time.Now(), Kind: kind, OK: ok, Name: name, Out: out, Detail: detail,
	})
	b.ops.Set(ops)
	if err != nil {
		b.status.Set(b.status.Peek() + trf("（操作记录保存失败：%s）", err.Error()))
	}
}

// saveApps 落盘应用库并刷新文件状态信号。
func (b *builderState) saveApps(apps []appEntry) error {
	err := saveLibrary(libraryPath(), apps)
	b.apps.Set(refreshFileStatus(apps))
	return err
}

func (b *builderState) pack() {
	cfg, err := b.config()
	if err != nil {
		b.fail("%s", err.Error())
		return
	}
	out := strings.TrimSpace(b.outPath.Peek())
	if out == "" {
		b.fail("%s", tr("输出路径不能为空"))
		return
	}
	editing := b.editingID.Peek()
	kind := opPack
	if editing != "" {
		kind = opEdit
	}
	size, err := packApp(cfg, out)
	if err != nil {
		b.recordOp(kind, false, cfg.Name, out, err.Error())
		b.fail(tr("打包失败：%s"), err.Error())
		return
	}
	entry, err := entryFromConfig(cfg, strings.TrimSpace(b.iconPath.Peek()), out, size, time.Now())
	if err != nil {
		b.recordOp(kind, false, cfg.Name, out, trf("入库失败：%s", err.Error()))
		b.fail(tr("打包成功但入库失败：%s"), err.Error())
		return
	}
	apps := b.apps.Peek()
	if editing != "" && editing != entry.ID {
		apps = removeApp(apps, editing) // 编辑时改了输出路径：旧条目随之迁移
	}
	// 保留上次启动时间。
	if old, ok := findApp(apps, entry.ID); ok {
		entry.LastLaunchAt = old.LastLaunchAt
	}
	apps = upsertApp(apps, entry)
	msg := trf("打包成功：%s（%.1f MiB），已加入应用库。未签名，首次运行需在 SmartScreen 里放行。",
		out, float64(size)/(1<<20))
	if err := b.saveApps(apps); err != nil {
		msg += trf("（应用库保存失败：%s）", err.Error())
	}
	b.editingID.Set("")
	b.highlight.Set(entry.ID)
	b.statusOK.Set(true)
	b.status.Set(msg)
	b.recordOp(kind, true, cfg.Name, out, fmt.Sprintf("%.1f MiB · %s", float64(size)/(1<<20), cfg.Proxy.summary()))
	b.nav.Set("library")
}

// repackApp 用应用库里的原配置一键重新打包覆盖输出。
// 文件被占用时 packApp 给可读错误并记失败操作。
func (b *builderState) repackApp(e appEntry) {
	cfg, err := e.fullConfig()
	if err != nil {
		b.recordOp(opRepack, false, e.name(), e.Out, err.Error())
		b.fail(tr("重新打包失败：%s"), err.Error())
		return
	}
	size, err := packApp(cfg, e.Out)
	if err != nil {
		b.recordOp(opRepack, false, e.name(), e.Out, err.Error())
		b.fail(tr("重新打包失败：%s"), err.Error())
		return
	}
	entry, err := entryFromConfig(cfg, e.IconPath, e.Out, size, time.Now())
	if err != nil {
		b.recordOp(opRepack, false, e.name(), e.Out, trf("入库失败：%s", err.Error()))
		b.fail(tr("重新打包成功但入库失败：%s"), err.Error())
		return
	}
	entry.LastLaunchAt = e.LastLaunchAt
	msg := trf("已重新打包：%s（%.1f MiB）", e.Out, float64(size)/(1<<20))
	if err := b.saveApps(upsertApp(b.apps.Peek(), entry)); err != nil {
		msg += trf("（应用库保存失败：%s）", err.Error())
	}
	b.highlight.Set(entry.ID)
	b.statusOK.Set(true)
	b.status.Set(msg)
	b.recordOp(opRepack, true, e.name(), e.Out, fmt.Sprintf("%.1f MiB", float64(size)/(1<<20)))
}

// launchApp 从应用库启动打包应用（总入口）。
func (b *builderState) launchApp(e appEntry) {
	if _, err := os.Stat(e.Out); err != nil {
		b.apps.Set(refreshFileStatus(b.apps.Peek()))
		b.recordOp(opLaunch, false, e.name(), e.Out, tr("文件不存在，可重新打包恢复"))
		b.fail(tr("启动失败：文件不存在 %s，可点「重新打包」恢复"), e.Out)
		return
	}
	go b.guardAsync(tr("启动应用"), func() {
		err := mygo.Shell.LaunchExecutable(e.Out, mygo.LaunchOptions{})
		b.updateUI(func() {
			if err != nil {
				b.recordOp(opLaunch, false, e.name(), e.Out, err.Error())
				b.fail(tr("启动失败：%s"), err.Error())
				return
			}
			apps := b.apps.Peek()
			if cur, ok := findApp(apps, e.ID); ok {
				cur.LastLaunchAt = time.Now()
				_ = b.saveApps(upsertApp(apps, cur))
			}
			b.statusOK.Set(true)
			b.status.Set(trf("已启动：%s", e.name()))
			b.recordOp(opLaunch, true, e.name(), e.Out, "")
		})
	})
}

// editApp 把应用库条目配置回填表单，改完点「打包」即重打入库。
func (b *builderState) editApp(e appEntry) {
	cfg, err := e.fullConfig()
	if err != nil {
		// Legacy 且产物读不到：用已有信息回填，代理留空待补。
		cfg = e.Config
		cfg.defaults()
		b.fail("%s", err.Error())
	} else {
		b.statusOK.Set(true)
		b.status.Set(trf("正在编辑「%s」，改完点「打包」重新生成", e.name()))
	}
	b.name.Set(cfg.Name)
	b.url.Set(cfg.URL)
	b.width.Set(float64(cfg.Width))
	b.height.Set(float64(cfg.Height))
	b.userAgent.Set(cfg.UserAgent)
	b.outPath.Set(e.Out)
	switch cfg.Proxy.Type {
	case ProxyHTTP:
		b.proxyKind.Set(1)
	case ProxySOCKS5:
		b.proxyKind.Set(2)
	default:
		b.proxyKind.Set(0)
	}
	if cfg.Proxy.Enabled() {
		b.proxyHost.Set(cfg.Proxy.Host)
		b.proxyPort.Set(strconv.Itoa(cfg.Proxy.Port))
		b.proxyUser.Set(cfg.Proxy.Username)
		b.proxyPass.Set(cfg.Proxy.Password)
	} else {
		b.proxyUser.Set("")
		b.proxyPass.Set("")
	}
	b.showBar.Set(cfg.ShowAddressBar)
	b.tray.Set(cfg.Tray)
	b.single.Set(cfg.SingleInstance)
	b.multi.Set(cfg.MultiAccount)
	b.packLang.Set(cfg.languageMode())
	b.iconPath.Set(e.IconPath)
	b.storedIcon = cfg.IconPNG
	b.iconPreview.Set(nil)
	b.iconInfo.Set("")
	if len(cfg.IconPNG) > 0 {
		if icon, err := loadIconBytes(cfg.IconPNG); err == nil {
			if bitmap, err := ui.DecodeBitmapScaled(icon.Thumb, iconThumbSize); err == nil {
				b.iconPreview.Set(bitmap)
				b.iconInfo.Set(trf("原图标 · %d×%d", icon.Width, icon.Height))
			}
		}
	}
	b.editingID.Set(e.ID)
	b.nav.Set("new")
}

// openAppFolder 打开应用所在文件夹（定位文件；文件缺失开目录）。
func (b *builderState) openAppFolder(e appEntry) {
	go b.guardAsync(tr("打开所在文件夹"), func() {
		var err error
		if _, serr := os.Stat(e.Out); serr == nil {
			err = mygo.Shell.RevealItem(e.Out)
		} else {
			err = mygo.Shell.OpenPath(filepath.Dir(e.Out))
		}
		if err != nil {
			b.failAsync(tr("打开所在文件夹失败：%s"), err.Error())
		}
	})
}

// removeAppEntry 从应用库移除；deleteFile 时连产物文件一起删
// （调用前已二次确认）。文件删不掉时保留条目并明示。
func (b *builderState) removeAppEntry(e appEntry, deleteFile bool) {
	if deleteFile {
		if err := os.Remove(e.Out); err != nil && !os.IsNotExist(err) {
			b.recordOp(opRemove, false, e.name(), e.Out, trf("删除文件失败：%s", err.Error()))
			b.fail(tr("删除文件失败（可能正在运行）：%s"), err.Error())
			return
		}
	}
	apps := removeApp(b.apps.Peek(), e.ID)
	msg := trf("已从应用库移除「%s」（文件保留）", e.name())
	if deleteFile {
		msg = trf("已移除并删除文件「%s」", e.name())
	}
	if err := b.saveApps(apps); err != nil {
		msg += trf("（应用库保存失败：%s）", err.Error())
	}
	if b.highlight.Peek() == e.ID {
		b.highlight.Set("")
	}
	b.statusOK.Set(true)
	b.status.Set(msg)
	b.recordOp(opRemove, true, e.name(), e.Out, map[bool]string{true: tr("含删除文件"), false: tr("仅移除记录")}[deleteFile])
}

// appMenu 是应用的管理菜单（网格右键/角落 ⋯ 与列表右键共用）：
// 启动/重新打包/编辑/文件夹/移除/删除文件。
func (b *builderState) appMenu(e appEntry) func(*ui.Menu) {
	return func(m *ui.Menu) {
		m.Item(tr("启动")).OnClick(b.guard(tr("启动应用"), func() { b.launchApp(e) }))
		m.Item(tr("重新打包")).OnClick(b.guard(tr("重新打包"), func() { b.repackApp(e) }))
		m.Item(tr("编辑配置")).OnClick(b.guard(tr("编辑配置"), func() { b.editApp(e) }))
		m.Item(tr("打开所在文件夹")).OnClick(b.guard(tr("打开所在文件夹"), func() { b.openAppFolder(e) }))
		m.Separator()
		m.Item(tr("从应用库移除…")).OnClick(func() { b.askRemove(e, false) })
		m.Item(tr("删除文件并移除…")).Danger().OnClick(func() { b.askRemove(e, true) })
	}
}

// askRemove 打开移除/删除确认弹窗（菜单触发，无按钮触发器）。
func (b *builderState) askRemove(e appEntry, deleteFile bool) {
	b.pendingRemove = e
	b.confirmDelete.Set(deleteFile)
	b.confirmOpen.Set(true)
}

// setLibView 切换应用库网格/列表并持久化偏好。
func (b *builderState) setLibView(view string) {
	b.libView.Set(view)
	if err := saveLibraryView(prefsPath(), view); err != nil {
		b.fail(tr("保存视图偏好失败：%s"), err.Error())
	}
}

// builderLangModeOrSystem 读构建器保存的语言模式，没保存过
// 或损坏时按跟随系统展示（损坏已在 main 记日志）。
func builderLangModeOrSystem() string {
	if mode, found, err := loadBuilderLangMode(prefsPath()); err == nil && found {
		return mode
	}
	return langModeSystem
}

// setBuilderLangMode 保存构建器界面语言选择。保留模式视图与
// 托盘菜单在启动时按语言建好，无法可靠即时刷新，统一重启
// 生效并在状态栏明示，不假装即时。
func (b *builderState) setBuilderLangMode(mode string) {
	b.langMode.Set(mode)
	if err := saveBuilderLangMode(prefsPath(), mode); err != nil {
		b.fail(tr("保存语言选择失败：%s"), err.Error())
		return
	}
	b.statusOK.Set(true)
	b.status.Set(tr("界面语言已保存，重启 PagePack 后生效"))
}

// langModePills 是语言模式胶囊单选（跟随系统 | English），
// 构建器关于页、打包表单与打包应用内联行共用。
func langModePills(current func() string, onPick func(string)) {
	ui.Row().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
		pillOption(tr("跟随系统"),
			func() bool { return current() != langModeEN },
			func() { onPick(langModeSystem) })
		pillOption("English",
			func() bool { return current() == langModeEN },
			func() { onPick(langModeEN) })
	})
}

func (b *builderState) pickIcon() {
	go b.guardAsync(tr("选择图标"), func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: b.win, Title: tr("选择图标（PNG/ICO）"),
			Filters: []mygo.FileFilter{{Name: tr("图标"), Extensions: []string{"png", "ico"}}},
		})
		if err != nil {
			b.failAsync(tr("打开图标选择框失败：%s"), err.Error())
			return
		}
		if len(paths) == 0 {
			return // 用户取消
		}
		path := paths[0]
		// 先在 goroutine 里完整校验+生成缩略图，坏图不进表单。
		icon, err := loadIconFile(path)
		if err != nil {
			b.failAsync("%s", err.Error())
			return
		}
		b.updateUI(func() {
			bitmap, err := ui.DecodeBitmapScaled(icon.Thumb, iconThumbSize)
			if err != nil {
				b.fail(tr("图标预览解码失败：%s"), err.Error())
				return
			}
			b.iconPath.Set(path)
			b.iconPreview.Set(bitmap)
			b.iconInfo.Set(fmt.Sprintf("%s · %d×%d", filepath.Base(path), icon.Width, icon.Height))
			b.statusOK.Set(true)
			b.status.Set(trf("图标已选择：%s", filepath.Base(path)))
		})
	})
}

func (b *builderState) clearIcon() {
	b.iconPath.Set("")
	b.iconPreview.Set(nil)
	b.iconInfo.Set("")
	b.storedIcon = nil
}

func (b *builderState) pickOutput() {
	go b.guardAsync(tr("选择输出路径"), func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: b.win, Title: tr("打包输出"),
			DefaultPath: b.outPath.Peek(),
			Filters:     []mygo.FileFilter{{Name: tr("程序"), Extensions: []string{"exe", "*"}}},
		})
		if err != nil {
			b.failAsync(tr("打开保存框失败：%s"), err.Error())
			return
		}
		if path != "" {
			b.updateUI(func() { b.outPath.Set(path) })
		}
	})
}

func runBuilder() {
	defer func() {
		if r := recover(); r != nil {
			appendBuilderLog(tr("构建器"), r)
			panic(r) // 已留日志，再向上抛，不假装无事
		}
	}()
	b := newBuilderState()
	// 构建器单实例：双击再次启动唤回已有窗口（可能缩在托盘里），
	// 不开第二个管理平台。锁按应用名 PagePack，与打包应用的
	// 名称+URL 哈希锁不冲突。
	mygo.App.SetName("PagePack")
	mygo.App.OnSecondInstance(func([]string, string) { b.showWindow("") })
	if !mygo.App.RequestSingleInstanceLock() {
		return // 已有实例在运行，命令行已转交它
	}
	b.singleState, b.singleOK = tr("已锁定（双击再次启动唤回本窗口）"), diagOK
	mygo.App.WhenReady(func() {
		// 深浅色跟随系统：初始取系统外观，系统变化时同步。
		appearance := kit.NewAppearance(mygo.Theme.IsDark(), kit.Neutral)
		b.appearance = appearance
		mygo.Theme.OnUpdated(func() {
			b.updateUI(func() { appearance.Dark.Set(mygo.Theme.IsDark()) })
		})
		win := mygo.NewWindow(kit.WindowOptions(kit.WindowChrome{
			Title: tr("PagePack — 网页打包"), Width: 1060, Height: 760,
			MinWidth: 720, MinHeight: 560, Appearance: appearance,
			Content: ui.View(func() { b.view(appearance) }),
		}))
		b.win = win
		_ = win.SetIcon(assets.Logo256PNG)
		_ = mygo.App.Dock.SetIcon(assets.LogoPNG)
		// 构建器托盘：只有托盘创建成功才拦截关窗最小化；
		// 托盘失败关窗即退出，不困住窗口（同打包应用经验）。
		trayOK := b.setupBuilderTray()
		b.refreshDiag() // 自检面板首屏数据（托盘状态已定）
		if trayOK {
			win.OnClose(func(e *mygo.CloseEvent) {
				// 退出时 Quitting=true，绝不拦截，否则托盘
				// 「退出」会被取消、进程退不掉。
				if !shouldHideOnClose(e.Quitting) {
					return
				}
				e.PreventDefault()
				win.Hide()
				b.statusOK.Set(true)
				b.status.Set(tr("已最小化到托盘，点托盘图标或再次双击程序唤回"))
			})
		}
	})
	_ = mygo.App.Run()
	b.disp.close()
}

// showWindow 唤回构建器窗口并可选切到指定页（托盘/单实例用）。
func (b *builderState) showWindow(nav string) {
	// 托盘/单实例回调线程不保证是主线程，整体经 dispatcher。
	b.updateUI(func() {
		if nav != "" {
			if nav == "new" {
				b.editingID.Set("")
			}
			b.nav.Set(nav)
			b.apps.Set(refreshFileStatus(b.apps.Peek()))
		}
		if b.win != nil {
			b.win.Show()
			b.win.Focus()
		}
	})
}

// setupBuilderTray 创建构建器托盘，成功返回 true；失败返回
// false，调用方不得拦截关窗（关窗即退出）。
func (b *builderState) setupBuilderTray() bool {
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: tr("打开主界面"), Click: func(*mygo.MenuItem, *mygo.Window) { b.showWindow("library") }},
		{Label: tr("新建打包"), Click: func(*mygo.MenuItem, *mygo.Window) { b.showWindow("new") }},
		mygo.Separator(),
		{Label: tr("退出"), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
	tray, err := mygo.NewTray(mygo.TrayOptions{
		Icon: assets.Logo64PNG, ToolTip: tr("PagePack — 应用库"), Menu: menu,
	})
	if err != nil {
		b.trayState, b.trayOK = trf("创建失败，关窗将退出：%s", err.Error()), diagWarn
		b.status.Set(trf("托盘不可用，关窗将退出：%s", err.Error()))
		return false
	}
	b.trayState, b.trayOK = tr("创建成功（关窗最小化到托盘）"), diagOK
	b.trayHandle = tray
	tray.OnClick(func() { b.showWindow("") })
	return true
}

// field 是填满栏宽的表单字段（标签+控件+说明）。
func field(label, desc string, control func()) {
	kit.Field(label, kit.FieldOptions{Description: desc, Style: []s.Attr{s.Grow(1)}}, control)
}

// column 是卡片两栏布局中的一栏：宽屏并排、窄窗自动换行成单栏。
func column(content func()) {
	ui.Column().Style(s.Grow(1), s.Basis(380), s.MinWidth(300), s.Gap(12)).Children(content)
}

// card 是参考 Kanban 列/卡的白卡片：细边框、圆角、克制标题。
func card(title, desc string, content func()) {
	kit.Card(title, kit.CardOptions{
		Description: desc,
		Style:       []s.Attr{s.Padding(16), s.Gap(12), s.Radius(12)},
	}, content)
}

// pillOption 复刻 gallery 的胶囊筛选（renderPillOption）：
// 选中黑底白字，未选中白底细边框。
func pillOption(label string, active func() bool, onClick func()) {
	tokens := kit.CurrentTokens()
	ui.ButtonBase().Role(ui.RoleRadio).Label(label).Checked(active).
		BaseStyle(
			s.MinHeight(28), s.Height(28), s.Padding(0, 12), s.Radius(999),
			s.BorderWidth(1), s.Align(s.Center), s.Justify(s.Center),
			s.NoShrink(true), s.Cursor(s.CursorPointer),
		).
		Style(s.Dynamic(func() s.Attr {
			t := tokens()
			if active() {
				return s.Of(s.Background(t.Foreground), s.BorderColor(t.Foreground), s.TextColor(t.Background))
			}
			return s.Of(
				s.Background(t.Surface), s.BorderColor(t.Border), s.TextColor(t.TextSecondary),
				s.Hover(s.TextColor(t.Foreground), s.BorderColor(t.BorderStrong)),
			)
		})).
		OnClick(onClick).
		Children(func() {
			ui.Text(label).BaseStyle(s.FontSize(12.5), s.FontWeight(kit.TypeScale.LabelWeight), s.NoWrap(true))
		})
}

// switchRow 是整齐的开关行：左标题+说明，右开关。
func switchRow(on *ui.Signal[bool], title, desc string) {
	tokens := kit.CurrentTokens()
	ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(title).BaseStyle(s.FontSize(13), s.FontWeight(kit.TypeScale.LabelWeight)).
				Style(s.TextColor(func() s.Color { return tokens().Foreground }))
			if desc != "" {
				ui.Text(desc).BaseStyle(s.FontSize(11.5)).
					Style(s.TextColor(func() s.Color { return tokens().TextMuted }))
			}
		})
		kit.Switch(on, title, kit.CheckOptions{})
	})
}

func (b *builderState) pageTitle() string {
	switch b.nav.Get() {
	case "new":
		if b.editingID.Get() != "" {
			return tr("编辑配置")
		}
		return tr("新建打包")
	case "ops":
		return tr("操作记录")
	case "diag":
		return tr("一键自检")
	case "about":
		return tr("关于")
	default:
		return tr("应用库")
	}
}

func (b *builderState) view(appearance *kit.Appearance) {
	// 注册窗口 Context：挂载前排队的跨线程回调在此重放。
	b.disp.registerContext("builder", ui.Current())
	tokens := kit.CurrentTokens()
	kit.KitProvider(appearance, func() {
		kit.Scaffold(kit.ScaffoldOptions{
			SidebarWidth:     ui.NewSignal[float32](188),
			SidebarLimits:    ui.SplitLimits{FirstMin: 156, FirstMax: 240, SecondMin: 420},
			SidebarCollapsed: b.collapsed,
			CompactWidth:     860,
			StartBar: kit.TitleBarOptions{
				MinHeight: 38,
				Leading: func() {
					ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(7)).Children(func() {
						ui.Image(logoBitmap).BaseStyle(s.Size(20), s.Radius(5)).AccessHidden(true)
						ui.Text("PagePack").BaseStyle(s.FontSize(13), s.FontWeight(kit.TypeScale.LabelWeight), s.SingleLine(true)).
							Style(s.TextColor(func() s.Color { return tokens().Foreground }))
					})
				},
			},
			TitleBar: kit.TitleBarOptions{
				MinHeight: 38,
				Leading: func() {
					kit.SidebarToggle(b.collapsed, tr("切换侧边栏"), kit.Override{})
					ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text(func() string { return b.pageTitle() }).
							BaseStyle(s.FontSize(13.5), s.FontWeight(kit.TypeScale.HeadingWeight), s.SingleLine(true)).
							Style(s.TextColor(func() s.Color { return tokens().Foreground }))
						ui.Show(func() bool { return b.nav.Get() == "library" }, func() {
							ui.Text(tr("打包应用的管理平台与总入口")).
								BaseStyle(s.FontSize(11.5), s.NoWrap(true)).
								Style(s.TextColor(func() s.Color { return tokens().TextMuted }))
						})
						ui.Show(func() bool { return b.nav.Get() == "new" }, func() {
							ui.Text(tr("把网页打包成独立桌面程序")).
								BaseStyle(s.FontSize(11.5), s.NoWrap(true)).
								Style(s.TextColor(func() s.Color { return tokens().TextMuted }))
						})
					})
				},
				Trailing: func() {
					ui.Show(func() bool { return b.nav.Get() == "library" }, func() {
						kit.Button(tr("新建打包"), kit.ButtonOptions{
							Variant: kit.Primary, Size: kit.Small,
							Override: kit.Override{
								Leading: func() { ui.Icon(lucide.Plus()).BaseStyle(s.Size(13)).AccessHidden(true) },
								Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(9)},
							},
						}).OnClick(func() { b.editingID.Set(""); b.nav.Set("new") })
					})
					ui.Show(func() bool { return b.nav.Get() == "new" }, func() {
						kit.Button(tr("打包"), kit.ButtonOptions{
							Variant: kit.Primary, Size: kit.Small,
							Override: kit.Override{
								Leading: func() { ui.Icon(lucide.PackageOpen()).BaseStyle(s.Size(13)).AccessHidden(true) },
								Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(9)},
							},
						}).OnClick(b.guard(tr("打包"), b.pack))
					})
				},
			},
			Sidebar: func() {
				kit.SidebarWith(b.nav, tr("PagePack 导航"), kit.SidebarOptions{
					Borderless: true, FadeEdges: true,
					Style: []s.Attr{s.Width(s.Fill), s.Grow(1), s.MinHeight(0)},
				}, func(sidebar *kit.SidebarItems) {
					sidebar.Item("library", tr("应用库"), kit.SidebarItemOptions{
						Icon: lucide.LayoutGrid(),
						Trailing: func() {
							ui.Show(func() bool { return len(b.apps.Get()) > 0 }, func() {
								kit.BadgeWith(func() string {
									return strconv.Itoa(len(b.apps.Get()))
								}, kit.BadgeOptions{})
							})
						},
					})
					sidebar.Item("new", tr("新建打包"), kit.SidebarItemOptions{Icon: lucide.Plus()})
					sidebar.Item("ops", tr("操作记录"), kit.SidebarItemOptions{Icon: lucide.ScrollText()})
					ui.Text(tr("工具")).BaseStyle(s.FontSize(11), s.FontWeight(kit.TypeScale.LabelWeight), s.Padding(10, 10, 4, 10)).
						Style(s.TextColor(func() s.Color { return tokens().TextMuted }))
					sidebar.Item("diag", tr("一键自检"), kit.SidebarItemOptions{Icon: lucide.Stethoscope()})
					sidebar.Item("about", tr("关于"), kit.SidebarItemOptions{Icon: lucide.Info()})
				})
			},
			Content: func() {
				ui.Show(func() bool { return b.nav.Get() == "library" }, func() { b.libraryPage() })
				ui.Show(func() bool { return b.nav.Get() == "new" }, func() { b.newPage() })
				ui.Show(func() bool { return b.nav.Get() == "ops" }, func() { b.opsPage() })
				ui.Show(func() bool { return b.nav.Get() == "diag" }, func() { b.diagPage() })
				ui.Show(func() bool { return b.nav.Get() == "about" }, func() { b.aboutPage() })
			},
			StatusBar: func() {
				kit.StatusBar(tr("状态"), func() {
					ui.Text(func() string {
						if msg := b.status.Get(); msg != "" {
							return msg
						}
						return tr("就绪")
					}).BaseStyle(s.FontSize(11.5), s.SingleLine(true), s.MinWidth(0))
				})
			},
		})
	})
}

// newPage 是新建打包页：浅灰底 + 白卡片分组，底部状态提示保留。
func (b *builderState) newPage() {
	tokens := kit.CurrentTokens()
	kit.ScrollArea(kit.ScrollAreaOptions{
		Label: tr("新建打包表单"), FadeEdges: true, FadeColor: s.Palette.Background,
		Style: []s.Attr{s.Grow(1), s.Width(s.Fill), s.MinHeight(0)},
	}, func() {
		ui.Column().Style(s.Padding(12), s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Wrap(true), s.Gap(12), s.Align(s.Start)).Children(func() {
				column(func() {
					card(tr("应用信息"), "", func() {
						ui.Column().Style(s.Gap(12)).Children(func() {
							field(tr("应用名"), "", func() {
								kit.TextInput(b.name, kit.InputOptions{Placeholder: "Muse"})
							})
							field(tr("起始 URL"), "", func() {
								kit.TextInput(b.url, kit.InputOptions{Placeholder: "https://muse.ai"})
							})
							ui.Row().Style(s.Gap(12)).Children(func() {
								field(tr("窗口宽"), "", func() {
									kit.NumberInput(b.width, kit.NumberOptions{Min: 320, Max: 7680, Step: 10})
								})
								field(tr("窗口高"), "", func() {
									kit.NumberInput(b.height, kit.NumberOptions{Min: 240, Max: 4320, Step: 10})
								})
							})
							field(tr("图标（可选，PNG/ICO）"),
								tr("用于窗口与托盘图标，不填则用 PagePack Logo；exe 文件图标固定为 PagePack Logo"),
								func() {
									ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
										ui.Column().Style(s.Grow(1)).Children(func() {
											kit.TextInput(b.iconPath, kit.InputOptions{Placeholder: tr("不填则用 PagePack Logo")})
										})
										kit.Button(tr("选择…"), kit.ButtonOptions{Variant: kit.Secondary, Size: kit.Small}).OnClick(b.guard(tr("选择图标"), b.pickIcon))
									})
									ui.Show(func() bool { return b.iconPreview.Get() != nil }, func() {
										ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
											ui.Image(func() ui.ImageSource {
												if bmp := b.iconPreview.Get(); bmp != nil {
													return bmp
												}
												return nil
											}).BaseStyle(s.Size(40), s.Radius(8)).AccessHidden(true)
											ui.Text(func() string { return b.iconInfo.Get() }).
												BaseStyle(s.FontSize(11.5), s.SingleLine(true))
											kit.Button(tr("清除"), kit.ButtonOptions{Variant: kit.Ghost, Size: kit.Small}).OnClick(b.guard(tr("清除图标"), b.clearIcon))
										})
									})
								})
							field("UserAgent",
								tr("默认标准 Edge UA（嵌入式 UA 可能被站点白屏拦截）"),
								func() {
									kit.TextInput(b.userAgent, kit.InputOptions{})
								})
						})
					})
				})
				column(func() {
					card(tr("网络代理"), tr("代理密码在应用库中以机器密钥加密保存，但会明文写进生成的程序，请勿把带凭据的产物分享给他人"), func() {
						ui.Column().Style(s.Gap(12)).Children(func() {
							ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
								for i, label := range []string{tr("直连"), "HTTP", "SOCKS5"} {
									kind := i
									pillOption(label,
										func() bool { return b.proxyKind.Get() == kind },
										func() { b.proxyKind.Set(kind) })
								}
							})
							ui.Show(func() bool { return b.proxyKind.Get() != 0 }, func() {
								ui.Column().Style(s.Gap(12)).Children(func() {
									ui.Row().Style(s.Gap(12)).Children(func() {
										field(tr("代理主机"), "", func() {
											kit.TextInput(b.proxyHost, kit.InputOptions{Placeholder: "127.0.0.1"})
										})
										field(tr("端口"), "", func() {
											kit.TextInput(b.proxyPort, kit.InputOptions{Placeholder: "7890"})
										})
									})
									ui.Row().Style(s.Gap(12)).Children(func() {
										field(tr("用户名（可选）"), "", func() {
											kit.TextInput(b.proxyUser, kit.InputOptions{})
										})
										field(tr("密码（可选）"), "", func() {
											kit.PasswordInput(b.proxyPass, kit.PasswordOptions{})
										})
									})
									ui.Show(func() bool { return b.proxyKind.Get() == 2 }, func() {
										kit.Alert(tr("SOCKS5 认证限制"), kit.NoticeOptions{
											Description: tr("WebView2/Chromium 不支持 SOCKS5 用户名密码认证；带认证的 SOCKS5 请先经本地工具（如 Clash 本地端口）转发为无认证。HTTP 代理认证可直接填。"),
										})
									})
								})
							})
						})
					})
					card(tr("选项"), "", func() {
						ui.Column().Style(s.Gap(10)).Children(func() {
							switchRow(b.showBar, tr("显示地址栏"), tr("应用内保留地址输入与导航"))
							kit.Separator()
							switchRow(b.tray, tr("托盘图标"), tr("关窗最小化到托盘"))
							kit.Separator()
							switchRow(b.single, tr("单实例运行"), tr("重复启动唤醒已有窗口"))
							kit.Separator()
							switchRow(b.multi, tr("多账号标签"), tr("每个标签一个独立账号，登录态互不影响；关闭标签保留数据"))
							kit.Separator()
							ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12), s.Width(s.Fill)).Children(func() {
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
									ui.Text(tr("打包应用语言")).BaseStyle(s.FontSize(13), s.FontWeight(kit.TypeScale.LabelWeight)).
										Style(s.TextColor(func() s.Color { return tokens().Foreground }))
									ui.Text(tr("生成程序的界面语言，用户可在应用内改选，重启后生效")).BaseStyle(s.FontSize(11.5)).
										Style(s.TextColor(func() s.Color { return tokens().TextMuted }))
								})
								langModePills(func() string { return b.packLang.Get() },
									func(mode string) { b.packLang.Set(mode) })
							})
						})
					})
				})
			})
			card(tr("输出"), "", func() {
				ui.Row().Style(s.Gap(10), s.Align(s.End)).Children(func() {
					field(tr("输出路径"), "", func() {
						kit.TextInput(b.outPath, kit.InputOptions{})
					})
					kit.Button(tr("选择…"), kit.ButtonOptions{Variant: kit.Secondary, Size: kit.Small}).OnClick(b.guard(tr("选择输出路径"), b.pickOutput))
					kit.Button(tr("打包"), kit.ButtonOptions{
						Variant: kit.Primary, Size: kit.Small,
						Override: kit.Override{
							Leading: func() { ui.Icon(lucide.PackageOpen()).BaseStyle(s.Size(13)).AccessHidden(true) },
							Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(9)},
						},
					}).OnClick(b.guard(tr("打包"), b.pack))
				})
			})
			ui.Show(func() bool { return b.status.Get() != "" }, func() {
				title := tr("打包失败")
				if b.statusOK.Peek() {
					title = tr("完成")
				}
				kit.Alert(title, kit.NoticeOptions{Description: b.status.Peek()})
			})
		})
	})
}

// libraryPage 是应用库（默认页/总入口）：启动器风格图标网格
// （点击图标直接启动，管理操作在右键/角落 ⋯ 菜单），可切换
// 列表卡片视图，支持搜索。数据在 exe 同目录 history.json
// （旧打包记录自动迁移），代理密码以机器密钥加密存储。
func (b *builderState) libraryPage() {
	tokens := kit.CurrentTokens()
	kit.ScrollArea(kit.ScrollAreaOptions{
		Label: tr("应用库"), FadeEdges: true, FadeColor: s.Palette.Background,
		Style: []s.Attr{s.Grow(1), s.Width(s.Fill), s.MinHeight(0)},
	}, func() {
		ui.Column().Style(s.Padding(12), s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Grow(1)).Children(func() {
					kit.SearchInput(b.search, kit.InputOptions{Placeholder: tr("搜索应用名 / URL / 路径")})
				})
				ui.Row().Style(s.Gap(6)).Children(func() {
					pillOption(tr("网格"), func() bool { return b.libView.Get() != "list" },
						func() { b.setLibView("grid") })
					pillOption(tr("列表"), func() bool { return b.libView.Get() == "list" },
						func() { b.setLibView("list") })
				})
				kit.Button(tr("刷新状态"), kit.ButtonOptions{
					Variant: kit.Secondary, Size: kit.Small,
					Override: kit.Override{
						Leading: func() { ui.Icon(lucide.RefreshCw()).BaseStyle(s.Size(13)).AccessHidden(true) },
						Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)},
					},
				}).OnClick(b.guard(tr("刷新状态"), func() {
					b.apps.Set(refreshFileStatus(b.apps.Peek()))
					b.statusOK.Set(true)
					b.status.Set(tr("应用库状态已刷新"))
				}))
			})
			ui.Show(func() bool { return len(b.apps.Get()) == 0 }, func() {
				card("", "", func() {
					kit.EmptyState(tr("应用库还是空的"), kit.NoticeOptions{
						Description: tr("点右上角「新建打包」把第一个网页打包成程序，打包成功后会自动进入应用库，之后可从这里启动、重新打包和编辑。"),
					})
				})
			})
			ui.Show(func() bool {
				return len(b.apps.Get()) > 0 && len(filterApps(b.apps.Get(), b.search.Get())) == 0
			}, func() {
				card("", "", func() {
					kit.EmptyState(tr("没有匹配的应用"), kit.NoticeOptions{
						Description: tr("换个关键词试试（应用名、URL、输出路径、代理）。"),
					})
				})
			})
			ui.Show(func() bool { return b.libView.Get() != "list" }, func() {
				// 启动器网格：大图标+应用名，点击直接启动。
				ui.Row().Style(s.Wrap(true), s.Gap(12), s.Align(s.Start), s.Width(s.Fill)).Children(func() {
					ui.For(func() []appEntry {
						return filterApps(b.apps.Get(), b.search.Get())
					}, func(e appEntry) string { return e.ID }, func(e appEntry) {
						b.appTile(e, tokens)
					})
				})
			})
			ui.Show(func() bool { return b.libView.Get() == "list" }, func() {
				ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
					ui.For(func() []appEntry {
						return filterApps(b.apps.Get(), b.search.Get())
					}, func(e appEntry) string { return e.ID }, func(e appEntry) {
						b.appCard(e, tokens)
					})
				})
			})
			// 菜单触发的移除/删除确认（网格右键/角落菜单）。
			ui.Show(func() bool { return !b.confirmDelete.Get() }, func() {
				kit.AlertDialog(b.confirmOpen,
					func() string { return trf("从应用库移除「%s」？", b.pendingRemove.name()) },
					func() string {
						return trf("只移除应用库记录，产物文件保留在 %s。", b.pendingRemove.Out)
					},
					ui.AlertButton{Label: tr("取消")},
					ui.AlertButton{Label: tr("移除记录"), OnClick: b.guard(tr("移除应用"), func() {
						b.removeAppEntry(b.pendingRemove, false)
					})})
			})
			ui.Show(func() bool { return b.confirmDelete.Get() }, func() {
				kit.AlertDialog(b.confirmOpen,
					func() string { return trf("删除「%s」并移除记录？", b.pendingRemove.name()) },
					func() string {
						return trf("将删除产物文件 %s，此操作不可撤销。正在运行的应用会删除失败。", b.pendingRemove.Out)
					},
					ui.AlertButton{Label: tr("取消")},
					ui.AlertButton{Label: tr("删除文件"), Destructive: true, OnClick: b.guard(tr("删除应用文件"), func() {
						b.removeAppEntry(b.pendingRemove, true)
					})})
			})
			ui.Text(tr("应用库保存在构建器同目录 history.json（代理密码以机器密钥加密，换机器需编辑重填）；操作记录在 operations.json。打包产物内的代理密码仍为明文，带凭据的产物不要分享。")).
				BaseStyle(s.FontSize(11.5)).
				Style(s.TextColor(func() s.Color { return tokens().TextMuted }))
		})
	})
}

// appIconBitmap 是条目的图标位图（无自定义图标用 PagePack Logo）。
func appIconBitmap(e appEntry, size int) *ui.Bitmap {
	if len(e.Config.IconPNG) > 0 {
		if bmp, err := ui.DecodeBitmapScaled(e.Config.IconPNG, size); err == nil {
			return bmp
		}
	}
	return logoBitmap
}

// appTile 是启动器网格瓷砖：大图标+应用名，点击直接启动；
// 管理操作收进右键菜单与右上角 ⋯ 菜单。文件缺失标红。
func (b *builderState) appTile(e appEntry, tokens func() kit.Tokens) {
	tile := ui.Column().Style(s.Width(148), s.MinWidth(148), s.Gap(4), s.Padding(8, 10, 12, 10),
		s.Radius(16), s.BorderWidth(1), s.Align(s.Center),
		s.Dynamic(func() s.Attr {
			t := tokens()
			border := t.Border
			if b.highlight.Get() == e.ID {
				border = t.Foreground
			}
			if !e.FileExists {
				border = t.Danger
			}
			return s.Of(s.Background(t.Surface), s.BorderColor(border),
				s.Hover(s.Background(t.SurfaceMuted)))
		}))
	tile.Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			if !e.FileExists {
				kit.BadgeWith(tr("文件缺失"), kit.BadgeOptions{Pill: true, Tone: kit.BadgeDanger})
			} else if e.Legacy {
				kit.BadgeWith(tr("旧版"), kit.BadgeOptions{Pill: true, Tone: kit.BadgeAmber})
			}
			ui.Spacer()
			kit.DropdownMenu("", b.appMenu(e), kit.DropdownOptions{
				Trigger: kit.ButtonOptions{
					Variant: kit.Ghost, Size: kit.Small,
					Override: kit.Override{
						Leading: func() {
							ui.Icon(lucide.Ellipsis()).BaseStyle(s.Size(16)).AccessHidden(true)
						},
						Trailing: func() {},
						Style:    []s.Attr{s.MinHeight(24), s.Height(24), s.Padding(0, 6), s.Radius(999)},
					},
				},
			})
		})
		ui.ButtonBase().Label(trf("启动 %s", e.name())).
			BaseStyle(s.Direction(s.Vertical), s.Align(s.Center), s.Gap(8),
				s.Padding(4, 2), s.Radius(12), s.Width(s.Fill), s.Cursor(s.CursorPointer)).
			OnClick(b.guard(tr("启动应用"), func() { b.launchApp(e) })).
			Children(func() {
				ui.Image(appIconBitmap(e, 128)).BaseStyle(s.Size(64), s.Radius(14)).AccessHidden(true)
				ui.Text(e.name()).BaseStyle(s.FontSize(13), s.FontWeight(kit.TypeScale.LabelWeight),
					s.SingleLine(true), s.MaxWidth(128)).
					Style(s.TextColor(func() s.Color { return tokens().Foreground }))
				sub := e.proxySummary()
				if !e.FileExists {
					sub = tr("右键重新打包恢复")
				}
				ui.Text(sub).BaseStyle(s.FontSize(11), s.SingleLine(true), s.MaxWidth(128)).
					Style(s.TextColor(func() s.Color {
						if !e.FileExists {
							return tokens().Danger
						}
						return tokens().TextMuted
					}))
			})
	})
	kit.ContextMenu(tile, b.appMenu(e))
}

// appCard 渲染应用库里一个应用：图标、名称、URL、代理、路径、
// 大小/打包时间、文件状态与全部操作。刚打包/重打的条目高亮边框。
func (b *builderState) appCard(e appEntry, tokens func() kit.Tokens) {
	icon := appIconBitmap(e, 96)
	cardEl := ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8), s.Padding(14, 16),
		s.Radius(12), s.BorderWidth(1),
		s.Dynamic(func() s.Attr {
			t := tokens()
			border := t.Border
			if b.highlight.Get() == e.ID {
				border = t.Foreground
			}
			if !e.FileExists {
				border = t.Danger
			}
			return s.Of(s.Background(t.Surface), s.BorderColor(border))
		})).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Image(icon).BaseStyle(s.Size(44), s.Radius(10), s.NoShrink(true)).AccessHidden(true)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
					ui.Text(e.name()).BaseStyle(s.FontSize(14), s.FontWeight(kit.TypeScale.LabelWeight), s.SingleLine(true)).
						Style(s.TextColor(func() s.Color { return tokens().Foreground }))
					kit.BadgeWith(e.proxySummary(), kit.BadgeOptions{Pill: true})
					if e.Legacy {
						kit.BadgeWith(tr("旧版记录"), kit.BadgeOptions{Pill: true, Tone: kit.BadgeAmber})
					}
					if !e.FileExists {
						kit.BadgeWith(tr("文件缺失，可重新打包恢复"), kit.BadgeOptions{Pill: true, Tone: kit.BadgeDanger})
					} else if e.SizeChanged {
						kit.BadgeWith(tr("大小已变化"), kit.BadgeOptions{Pill: true, Tone: kit.BadgeAmber})
					}
				})
				ui.Text(e.Config.URL).BaseStyle(s.FontSize(11.5), s.SingleLine(true)).
					Style(s.TextColor(func() s.Color { return tokens().TextSecondary }))
				meta := e.Out
				if e.FileExists {
					meta += " · " + formatSize(e.FileSize)
				} else if e.Size > 0 {
					meta += trf(" · 打包时 %s", formatSize(e.Size))
				}
				if !e.PackedAt.IsZero() {
					meta += trf(" · 打包于 %s", e.PackedAt.Format("2006-01-02 15:04"))
				}
				if !e.LastLaunchAt.IsZero() {
					meta += trf(" · 上次启动 %s", e.LastLaunchAt.Format("01-02 15:04"))
				}
				ui.Text(meta).BaseStyle(s.FontSize(11.5), s.SingleLine(true)).
					Style(s.TextColor(func() s.Color {
						if !e.FileExists {
							return tokens().Danger
						}
						return tokens().TextMuted
					}))
			})
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
			kit.Button(tr("启动"), kit.ButtonOptions{
				Variant: kit.Primary, Size: kit.Small,
				Override: kit.Override{
					Leading: func() { ui.Icon(lucide.Play()).BaseStyle(s.Size(12)).AccessHidden(true) },
					Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)},
				},
			}).OnClick(b.guard(tr("启动应用"), func() { b.launchApp(e) }))
			kit.Button(tr("重新打包"), kit.ButtonOptions{
				Variant: kit.Secondary, Size: kit.Small,
				Override: kit.Override{
					Leading: func() { ui.Icon(lucide.RefreshCw()).BaseStyle(s.Size(12)).AccessHidden(true) },
					Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)},
				},
			}).OnClick(b.guard(tr("重新打包"), func() { b.repackApp(e) }))
			kit.Button(tr("编辑配置"), kit.ButtonOptions{
				Variant: kit.Secondary, Size: kit.Small,
				Override: kit.Override{
					Leading: func() { ui.Icon(lucide.SquarePen()).BaseStyle(s.Size(12)).AccessHidden(true) },
					Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)},
				},
			}).OnClick(b.guard(tr("编辑配置"), func() { b.editApp(e) }))
			kit.Button(tr("打开所在文件夹"), kit.ButtonOptions{
				Variant: kit.Ghost, Size: kit.Small,
				Override: kit.Override{
					Leading: func() { ui.Icon(lucide.FolderOpen()).BaseStyle(s.Size(12)).AccessHidden(true) },
					Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)},
				},
			}).OnClick(b.guard(tr("打开所在文件夹"), func() { b.openAppFolder(e) }))
			ui.Spacer()
			kit.ConfirmFlow(tr("移除"), kit.ConfirmOptions{
				Title:   trf("从应用库移除「%s」？", e.name()),
				Message: trf("只移除应用库记录，产物文件保留在 %s。", e.Out),
				Confirm: tr("移除记录"), Cancel: tr("取消"),
				Trigger: kit.ButtonOptions{
					Variant: kit.Ghost, Size: kit.Small,
					Override: kit.Override{Style: []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)}},
				},
			}, b.guard(tr("移除应用"), func() { b.removeAppEntry(e, false) }))
			kit.ConfirmFlow(tr("删除文件"), kit.ConfirmOptions{
				Title:       trf("删除「%s」并移除记录？", e.name()),
				Message:     trf("将删除产物文件 %s，此操作不可撤销。正在运行的应用会删除失败。", e.Out),
				Confirm:     tr("删除文件"),
				Cancel:      tr("取消"),
				Destructive: true,
				Trigger: kit.ButtonOptions{
					Variant: kit.Ghost, Size: kit.Small,
					Override: kit.Override{Style: []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)}},
				},
			}, b.guard(tr("删除应用文件"), func() { b.removeAppEntry(e, true) }))
		})
	})
	kit.ContextMenu(cardEl, b.appMenu(e))
}

// opsPage 是操作记录：打包/重新打包/启动/编辑/移除及失败，
// 带时间与结果，可清空。数据在 exe 同目录 operations.json。
func (b *builderState) opsPage() {
	tokens := kit.CurrentTokens()
	kit.ScrollArea(kit.ScrollAreaOptions{
		Label: tr("操作记录"), FadeEdges: true, FadeColor: s.Palette.Background,
		Style: []s.Attr{s.Grow(1), s.Width(s.Fill), s.MinHeight(0)},
	}, func() {
		ui.Column().Style(s.Padding(12), s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
				ui.Text(func() string {
					return trf("共 %d 条（最多保留 %d 条）", len(b.ops.Get()), opsMax)
				}).BaseStyle(s.FontSize(11.5)).
					Style(s.TextColor(func() s.Color { return tokens().TextSecondary }))
				ui.Spacer()
				ui.Show(func() bool { return len(b.ops.Get()) > 0 }, func() {
					kit.ConfirmFlow(tr("清空记录"), kit.ConfirmOptions{
						Title:   tr("清空全部操作记录？"),
						Message: tr("只清空操作日志，不影响应用库和已打包的应用。"),
						Confirm: tr("清空"), Cancel: tr("取消"), Destructive: true,
						Trigger: kit.ButtonOptions{
							Variant: kit.Ghost, Size: kit.Small,
							Override: kit.Override{Style: []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)}},
						},
					}, b.guard(tr("清空操作记录"), func() {
						if err := clearOps(operationsPath()); err != nil {
							b.fail(tr("清空操作记录失败：%s"), err.Error())
							return
						}
						b.ops.Set([]opEntry{})
						b.statusOK.Set(true)
						b.status.Set(tr("操作记录已清空"))
					}))
				})
			})
			ui.Show(func() bool { return len(b.ops.Get()) == 0 }, func() {
				card("", "", func() {
					kit.EmptyState(tr("还没有操作记录"), kit.NoticeOptions{
						Description: tr("打包、重新打包、启动、编辑和移除操作都会记录在这里，失败也会标明原因。"),
					})
				})
			})
			ui.For(b.ops, func(o opEntry) string {
				return o.Time.Format(time.RFC3339Nano) + "|" + string(o.Kind) + "|" + o.Out
			}, func(o opEntry) {
				card("", "", func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Width(s.Fill)).Children(func() {
						if o.OK {
							kit.BadgeWith(o.Kind.label(), kit.BadgeOptions{Pill: true, Tone: kit.BadgeGreen})
						} else {
							kit.BadgeWith(trf("%s失败", o.Kind.label()), kit.BadgeOptions{Pill: true, Tone: kit.BadgeDanger})
						}
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							title := o.Name
							if title == "" {
								title = o.Out
							}
							ui.Text(title).BaseStyle(s.FontSize(13), s.FontWeight(kit.TypeScale.LabelWeight), s.SingleLine(true)).
								Style(s.TextColor(func() s.Color { return tokens().Foreground }))
							detail := o.Time.Format("2006-01-02 15:04:05")
							if o.Out != "" {
								detail += " · " + o.Out
							}
							if o.Detail != "" {
								detail += " · " + o.Detail
							}
							ui.Text(detail).BaseStyle(s.FontSize(11.5), s.SingleLine(true)).
								Style(s.TextColor(func() s.Color {
									if !o.OK {
										return tokens().Danger
									}
									return tokens().TextMuted
								}))
						})
					})
				})
			})
		})
	})
}

// aboutPage 是版本与说明。
func (b *builderState) aboutPage() {
	tokens := kit.CurrentTokens()
	kit.ScrollArea(kit.ScrollAreaOptions{
		Label: tr("关于 PagePack"), FadeEdges: true, FadeColor: s.Palette.Background,
		Style: []s.Attr{s.Grow(1), s.Width(s.Fill), s.MinHeight(0)},
	}, func() {
		ui.Column().Style(s.Padding(12), s.Gap(12), s.Width(s.Fill), s.MaxWidth(720)).Children(func() {
			card("PagePack", tr("把网页打包成独立桌面程序"), func() {
				ui.Column().Style(s.Gap(8)).Children(func() {
					ui.Image(logoBitmap).BaseStyle(s.Size(64), s.Radius(14)).AccessHidden(true)
					ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text(tr("版本")).BaseStyle(s.FontSize(12.5)).
							Style(s.TextColor(func() s.Color { return tokens().TextMuted }))
						kit.BadgeWith(builderVersion, kit.BadgeOptions{Pill: true})
					})
					kit.Button(tr("打开一键自检面板"), kit.ButtonOptions{
						Variant: kit.Secondary, Size: kit.Small,
						Override: kit.Override{
							Leading: func() { ui.Icon(lucide.Stethoscope()).BaseStyle(s.Size(13)).AccessHidden(true) },
							Style:   []s.Attr{s.MinHeight(26), s.Height(26), s.Radius(999)},
						},
					}).OnClick(b.guard(tr("打开自检面板"), func() { b.refreshDiag(); b.nav.Set("diag") }))
					ui.Text(tr("技术栈：Go + egoist/mygo + Cyenoch/mygoui（uiarc 组件）。界面参考 mygoui 的 Kanban Board 屏。")).
						BaseStyle(s.FontSize(12.5))
					ui.Text(tr("原理：单二进制双模式。无内嵌配置时是构建器；打包 = 复制自身二进制 + 尾部追加配置块，生成的程序读尾部配置以应用模式运行（WebView 打开配置的 URL）。")).
						BaseStyle(s.FontSize(12.5))
					ui.Text(tr("应用库：构建器同时是打包应用的管理平台与总入口。打包成功自动入库（同目录 history.json，旧版打包记录自动迁移），启动器网格点击图标直接启动，管理操作在右键/角落菜单，可切换列表视图、搜索；文件缺失会标红并可重新打包恢复。打包/重打/启动/编辑/移除及失败都记入操作记录（operations.json）。构建器本身有托盘图标，关窗最小化到托盘，单实例双击唤回。")).
						BaseStyle(s.FontSize(12.5))
				})
			})
			card(tr("界面语言"), tr("当前选择下次启动生效；PAGEPACK_LANG 环境变量覆盖优先"), func() {
				langModePills(func() string { return b.langMode.Get() }, b.setBuilderLangMode)
			})
			card(tr("限制"), "", func() {
				ui.Column().Style(s.Gap(8)).Children(func() {
					for _, line := range []string{
						tr("exe 文件图标固定为 PagePack Logo（构建时 PE 资源）；自定义图标只用于窗口与托盘。"),
						tr("Chromium/WebView2 不支持 SOCKS5 用户名密码认证；带认证的 SOCKS5 先经本地工具转发为无认证。"),
						tr("macOS 上 WKWebView 不读代理环境变量，走系统代理。"),
						tr("生成的程序未签名，Windows SmartScreen / macOS Gatekeeper 首次运行需手动放行。"),
						tr("代理密码在应用库中以机器密钥加密存储（换机器/改主机名后需编辑重填），但明文写进生成程序的尾部配置，带凭据的产物不要分享给他人。"),
						tr("Windows 需 WebView2 Runtime（Win10/11 一般自带）。"),
					} {
						ui.Text("· " + line).BaseStyle(s.FontSize(12.5))
					}
				})
			})
		})
	})
}
