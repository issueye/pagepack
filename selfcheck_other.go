//go:build !windows

package main

// webView2Version 非 Windows 无 WebView2 Runtime 概念，返回空，
// 面板标不适用/未验证。
func webView2Version() string { return "" }
