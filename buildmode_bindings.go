//go:build bindings

package main

// bindingsBuild 表示当前是 Wails 生成前端绑定时的临时构建（wails build -tags bindings）。
// 此时只调用 wails.Run 反射导出绑定，不能启动后台服务或读取配置。
const bindingsBuild = true
