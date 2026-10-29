# 更新日志

版本号遵循语义化版本（SemVer），发布由 git tag `vX.Y.Z` 触发，流程见 README 的「版本与发布」。

## [未发布]

### 功能

- 统计面板改用 ECharts 绘图：按小时分布改为调用量 / 失败数双系列折线，新增 Token 构成、平均耗时、Token 用量、失败调用排行等图表，每张图都能切换成等价的表格视图
- 面板新增 P95 耗时统计，终端统计也会显示
- 统计面板顶部可选择模型：选中的模型写进 `config.json` 的 `default_model`，`auto` 请求立即改走该模型，客户端显式写死的模型名不受影响
- 新增 `default_model` 配置项，留空时仍是按时段自动路由
- 统计 token 用量：从上游响应的 `usage` 字段取输入 / 输出 / 缓存 token，流式与非流式都支持，面板与终端统计都会显示
- 运行中修改 `config.json` 会自动热加载（`log_file` / `stats_file` 除外）

### 内部

- 源码按职责拆包：`cmd/ccproxy` 放入口，`internal/` 下分 `config`、`confedit`、`daemon`、`logx`、`proxy`、`stats`、`web` 七个包，依赖单向
- 新增 Makefile（`make build` / `make dist` / `make clean`），构建脚本与客户端启动器移到 `scripts/`
- ECharts 定制构建随二进制内嵌（`internal/web/assets/echarts.min.js`，约 547 KiB），面板不依赖外网 CDN；打包入口是同目录的 `echarts.entry.js`，重建命令见 README 的「Web 面板」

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
