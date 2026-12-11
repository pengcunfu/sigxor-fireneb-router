package main

// 版本信息由构建流程通过 ldflags 注入：
//
//	go build -ldflags "-X main.version=v0.1.0 -X main.releaseDate=2026-12-11"
//
// 未注入时（go run / go test）显示 dev。
// 版本号只展示最近的 git tag，不拼接提交数与 dirty 标记。
var (
	version     = "dev"
	commit      = ""
	releaseDate = ""
)

func versionString() string {
	return version
}

// releaseDateString 返回构建时注入的发布日期（通常取 git tag 的提交日期）。
func releaseDateString() string {
	return releaseDate
}
