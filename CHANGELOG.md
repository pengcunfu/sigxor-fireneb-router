# 更新日志

版本号遵循语义化版本（SemVer），发布由 git tag `vX.Y.Z` 触发，流程见 README 的「版本与发布」。

## [0.1.0] - 2026-10-27

### 功能

- 单端口同时服务 Claude Code（Anthropic Messages）、Codex（OpenAI Responses）与 OpenAI Chat Completions 客户端，按请求路径自动识别协议
- 按时间段自动切换上游 provider，支持跨天时段
- 按客户端模型名直连指定 provider，未命中模型名时回退到 auto 时段路由
- provider 级与端点级配置，支持 chat、anthropic、responses 三种上游端点
- 调用统计与内嵌统计面板（`/_ccproxy/`），记录次数、耗时、状态与响应大小
- Claude Code 与 Codex 全局配置的查看与修改，改动前自动备份
- Windows 后台运行、停止、状态查询与开机自启
- 版本号在构建时注入，`ccproxy version` 查看

### 发布

- GitHub Actions：推送到 main 或提交 PR 时，在 Linux 与 Windows 上执行 `go vet` 和测试
- 推送 `v*` tag 自动构建 windows/amd64、linux/amd64、darwin/amd64、darwin/arm64，并创建 GitHub Release
