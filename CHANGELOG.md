# 更新日志

版本号遵循语义化版本（SemVer），发布由 git tag `vX.Y.Z` 触发，流程见 README 的「版本与发布」。

## [未发布]

### 功能

- Windows 双击启动：无控制台黑窗、后台托盘运行，并自动打开浏览器统计面板；同一配置最多一个实例（再次双击只打开面板）
- 进程存活检测改为 Windows API（不再调 tasklist），避免 GUI 启动时闪一下黑窗；taskkill/schtasks/开浏览器也带 CREATE_NO_WINDOW
- Windows 可执行文件改为桌面子系统（`-H windowsgui`），并嵌入 exe 图标与版本信息；终端里仍可通过挂接父控制台使用 CLI
- 托盘图标改为平面几何标（深蓝节点圆 + 橙黄火焰），与面板配色一致；可用 `go run scripts/gen_tray_icon.go` 后 `go generate ./cmd/ccproxy` 重新生成
- 项目更名为 **Fireneb Router**：可执行文件 `fireneb-router`、面板/托盘品牌、启动器与发布包一并更名；旧 `ccproxy` 开机自启项与 pid 文件仍兼容识别
- Windows 系统托盘：左键单击打开面板；右键可打开面板、开关开机自启、退出
- 开机自启改为当前用户登录启动（写入注册表 Run，无需管理员），旧 SYSTEM 计划任务在 `install` 时尝试迁移删除
- 面板路径改为 `/dashboard/`：浏览器访问根路径 `/` 会跳转到面板；旧 `/_ccproxy/` 永久重定向到新路径
- 面板新增「设置」页：表单编辑全部配置（基础、providers、models、windows），保存写回 `config.json` 后路由立即生效；`listen` / `log_file` / `stats_file` 需重启
- 新增 `GET/PUT /dashboard/api/config` 全量配置读写接口（写操作仅本机）
- 统计面板改用 ECharts 绘图：按小时分布改为调用量 / 失败数双系列折线，新增 Token 构成、平均耗时、Token 用量、失败调用排行等图表，每张图都能切换成等价的表格视图
- 面板新增 P95 耗时统计，终端统计也会显示
- 统计面板顶部可选择模型：选中的模型写进 `config.json` 的 `default_model`，`auto` 请求立即改走该模型，客户端显式写死的模型名不受影响
- 新增 `default_model` 配置项，留空时仍是按时段自动路由
- 统计 token 用量：从上游响应的 `usage` 字段取输入 / 输出 / 缓存 token，流式与非流式都支持，面板与终端统计都会显示
- 运行中修改 `config.json` 会自动热加载（`log_file` / `stats_file` 除外）

### 内部

- 源码按职责拆包：`cmd/ccproxy` 放入口，`internal/` 下分各包，依赖单向
- 新增 Makefile（`make build` / `make dist` / `make clean`），构建脚本与客户端启动器移到 `scripts/`
- ECharts 定制构建随二进制内嵌（`internal/web/assets/echarts.min.js`，约 547 KiB），面板不依赖外网 CDN；打包入口是同目录的 `echarts.entry.js`，重建命令见 README 的「Web 面板」

## [0.1.0] - 2026-10-27

### 功能

- 单端口同时服务 Claude Code（Anthropic Messages）、Codex（OpenAI Responses）与 OpenAI Chat Completions 客户端，按请求路径自动识别协议
- 按时间段自动切换上游 provider，支持跨天时段
- 按客户端模型名直连指定 provider，未命中模型名时回退到 auto 时段路由
- provider 级与端点级配置，支持 chat、anthropic、responses 三种上游端点
- 调用统计与内嵌统计面板（现为 `/dashboard/`），记录次数、耗时、状态与响应大小
- Claude Code 与 Codex 全局配置的查看与修改，改动前自动备份
- Windows 后台运行、停止、状态查询与开机自启（早期为 SYSTEM 计划任务）
- 版本号在构建时注入，`fireneb-router version` 查看

### 发布

- GitHub Actions：推送到 main 或提交 PR 时，在 Linux 与 Windows 上执行 `go vet` 和测试
- 推送 `v*` tag 自动构建 windows/amd64、linux/amd64、darwin/amd64、darwin/arm64，并创建 GitHub Release
