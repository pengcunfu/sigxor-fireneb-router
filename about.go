package main

import (
	"ccproxy/internal/brand"
	"ccproxy/internal/web"
)

func appAboutInfo() web.AboutInfo {
	return web.AboutInfo{
		Name:    brand.Name,
		Version: versionString(),
		Tagline: "本地多协议代理",
	}
}
