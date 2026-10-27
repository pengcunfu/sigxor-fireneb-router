package main

// 版本信息由构建流程通过 ldflags 注入：
//
//	go build -ldflags "-X main.version=v0.1.0 -X main.commit=abc1234"
//
// 未注入时（go run / go test）显示 dev。
var (
	version = "dev"
	commit  = ""
)

func versionString() string {
	if commit == "" || commit == "none" {
		return version
	}
	return version + " (" + commit + ")"
}
