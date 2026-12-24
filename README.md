<p align="center"><img src="assets/logo.svg" width="96" alt="PagePack Logo"></p>

# PagePack

把网页打包成独立桌面程序的工具。Go + [egoist/mygo](https://github.com/egoist/mygo) +
[Cyenoch/mygoui](https://cyenoch.github.io/mygoui)（uiarc 组件）。

> 版本说明：mygoui v0.6.0 要求 mygo **v1.0.0-beta.14**，与 MailPrune 使用的
> v0.10.0 不兼容，本项目按 mygoui 的要求锁定 beta.14。WebView 能力
> （Edge UA、代理注入、下载、Session 持久化、弹窗新窗口、相机权限）沿用
> webview-probe 在 v0.10.0 上实测验证的实现，beta.14 的对应 API 兼容。

## 原理：单二进制双模式

同一个二进制两种模式，靠尾部配置块区分：

- **构建器模式**（无内嵌配置）：mygoui 原生 UI，界面参考 mygoui 的
  Kanban Board 屏（Linear 风格：左侧边栏导航、顶部栏标题+右侧主按钮、
  浅灰底+白卡片、胶囊单选，深浅色跟随系统）。左栏「新建打包 /
  打包记录 / 关于」；新建页填应用名、起始 URL、窗口宽高、图标、
  UserAgent、代理、地址栏/托盘/单实例开关与输出路径，点「打包」
  生成目标 exe。打包记录存在构建器 exe 同目录 `history.json`
  （不含代理密码），可复用或清空。图标（PNG/ICO，≤4 MiB）选择后
  先校验并显示预览，损坏文件明示错误不退出；大图打包时最长边
  压到 512。构建器异常记录在 exe 同目录 `pagepack-builder.log`。
- **应用模式**（有内嵌配置）：WebView 打开配置的 URL，标题/图标/代理/
  下载/UA/Session 按配置运行。

打包 = 复制自身二进制 + 尾部追加配置块 `[JSON][uint32 长度][PAGEPACK]`。
运行时从自身文件尾部读配置。重新打包会先剥离旧配置，不叠加。

## 用法

构建器：直接运行 `pagepack.exe`，填表 → 选输出路径 → 打包。

CLI（隐藏参数，自动化用）：

```sh
pagepack -pack -name Muse -url https://muse.ai -out Muse.exe \
  -proxy-type http -proxy-host 127.0.0.1 -proxy-port 7897
pagepack -inspect Muse.exe   # 查看尾部配置
```

## 已验证的 WebView 行为

- 默认标准 Edge UA：嵌入式 UA 可能被站点白屏拦截（muse.ai 实测）。
- 代理在 WebView 创建前注入：Windows 走 WebView2
  `--proxy-server`，HTTP 代理认证经 407 应答；代理失败明示报错，
  不静默直连。继承环境里的 `--no-proxy-server` /
  `--proxy-bypass-list` / PAC / 自动检测与 Linux 的 `no_proxy`
  会被剥掉，并去掉 Chromium 对 localhost 的隐式绕过，保证
  所有网络请求都经配置代理。
- 下载：由 WebView 引擎发起、与页面请求共用同一代理配置，
  配置了代理时网络下载（含弹窗窗口）自动经该代理，407 认证
  同样应答；本工具没有自实现 HTTP 下载，不存在绕过代理的
  下载路径。blob/data 是页面本地生成、无网络请求。下载列表
  每条明示通道（经代理 HTTP host:port / 直连 / 本地生成），
  代理下下载失败明示经哪条代理且未自动直连。Untrusted 页面
  必须注册下载处理，否则 mygo 取消下载；
  本工具主窗口与每个弹窗窗口都已注册，保存到系统「下载」
  目录、重名编号、状态栏显示进度与完成路径。顶栏有「下载」
  胶囊按钮（进行中显示数量/进度），下载开始自动弹出右上角
  浮窗列表：文件名、状态/进度、保存完整路径、大小、时间，
  已完成可打开文件/定位所在文件夹，失败可清除，顶部可打开
  下载目录/清空记录；记录持久化在应用数据目录（上限 100 条，
  重启可见，上次中断的标已中断）。弹窗开真实新
  窗口（同会话同代理），blob/data 下载放行，下载型 _blank
  不会把主页面导航走。
- Session 按应用名+URL 隔离持久化，Cookie/登录态重启保留。
- 弹窗/OAuth 跳转同窗打开；相机/麦克风只放行起始站点及子域的 https 来源，定位/通知不自动放行。HTTP 代理凭据只应答主机+端口都匹配的认证请求。托盘创建失败时关窗即退出；单实例按应用名+URL 哈希区分，重复启动唤醒已有窗口。打包应用界面沿用看板风格（浅灰底/白卡片/胶囊按钮，深色跟随系统）；加载状态在底部状态栏明示，事件追加到 exe 同目录 `pagepack-app.log`。打包输出被占用时提示先关闭正在运行的同名应用。

## 限制

- **exe 文件图标是构建时 PE 资源**：构建器已通过 genicon 的
  .syso 资源嵌入 PagePack 字母 P Logo（`scripts/build.sh` /
  `build.ps1` 自动生成），打包出的应用文件图标同为该 Logo；
  尾部配置里的自定义图标只用于窗口与托盘图标，替换不了
  文件图标。Logo 资产在 `assets/`，由 `tools/genicon` 从单一
  几何源生成（SVG/PNG 多尺寸/ICO），改设计后重跑
  `go run ./tools/genicon`。
- **SOCKS5 认证不支持**：Chromium/WebView2 不支持 SOCKS5
  用户名密码认证；带认证的 SOCKS5 先经本地工具（如 Clash 本地
  端口）转发为无认证。HTTP 代理认证可直接填。
- **macOS 代理**：WKWebView 不读环境变量，mygo 未暴露代理配置，
  macOS 上页面与下载都走系统代理，配置里的代理不生效。
- **未签名**：生成的 exe 未做代码签名，Windows SmartScreen /
  macOS Gatekeeper 首次运行需手动放行。
- **代理密码明文**：写进生成程序的尾部配置（JSON），拿到文件
  即可读出。带凭据的产物不要分享给他人。
- Windows 需 WebView2 Runtime（Win10/11 一般自带）。
