package main

// 生成 Windows 资源（exe 图标 + 版本信息）。改图标后执行：
//
//	go generate ./cmd/ccproxy
//
//go:generate go run github.com/josephspurrier/goversioninfo/cmd/goversioninfo@v1.4.1 -64 -icon=../../internal/tray/icon.ico -o=rsrc_windows_amd64.syso
