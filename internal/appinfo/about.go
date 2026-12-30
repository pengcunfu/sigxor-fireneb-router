package appinfo

import (
	"github.com/pengcunfu/sigxor-router/internal/brand"
	"github.com/pengcunfu/sigxor-router/internal/web"
)

// About 返回面板「关于」需要的产品与构建信息。
// version / releaseDate 由构建流程注入，由调用方传入，避免本包反向依赖 main。
func About(version, releaseDate string) web.AboutInfo {
	return web.AboutInfo{
		Name:        brand.DisplayName,
		Version:     version,
		ReleaseDate: releaseDate,
		Tagline:     "本地多协议代理",
		Website:     brand.Website,
		Email:       brand.Email,
	}
}
