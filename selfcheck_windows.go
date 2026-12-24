package main

import "golang.org/x/sys/windows/registry"

// webView2Version 读注册表里 WebView2 Runtime 的版本号（pv）。
// Evergreen Runtime 的客户端 GUID 固定；依次查 HKLM WOW6432Node
// （64 位系统上的 32 位视图，官方检测顺序）、HKLM、HKCU（每用户
// 安装）。读不到返回空，面板标未检测到/未验证，不冒充已装。
func webView2Version() string {
	const client = `SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	const clientWow = `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	for _, probe := range []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, clientWow},
		{registry.LOCAL_MACHINE, client},
		{registry.CURRENT_USER, client},
	} {
		k, err := registry.OpenKey(probe.root, probe.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v, _, err := k.GetStringValue("pv")
		_ = k.Close()
		if err == nil && v != "" && v != "0.0.0.0" {
			return v
		}
	}
	return ""
}
