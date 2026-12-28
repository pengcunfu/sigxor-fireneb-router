//go:build !bindings

package main

// bindingsBuild 表示当前是 Wails 生成前端绑定时的临时构建（wails build -tags bindings）。
const bindingsBuild = false
