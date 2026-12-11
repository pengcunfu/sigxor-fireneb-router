# 更新日志

版本号遵循语义化版本（SemVer），写在项目根目录的 `VERSION` 文件里，每次发版前更新。

## [未发布]

### 界面

- **协议端点改为单列**：上游厂商的协议端点原先按两列铺开，不同协议的字段长度差异会让左右高度不平衡；现在每个协议独占一行，覆盖项也按整行宽度展开

## [v0.5.0] - 2026-12-11

### 功能

- **价格按时段计价**：价格规则新增可选的 `start` / `end` 生效时段（本地时间 `HH:MM`，支持跨天），用于国产模型的空闲 / 高峰分时定价。规则匹配同时校验厂商、模型与调用时间，计价时间取调用记录自身时间戳，历史记录会按当时所处的时段计算
- **时段配置与校验**：价格设置中每条规则可单独设置生效时段；后端校验时段必须成对、格式合法、起止不同，并允许同一厂商与模型按不同时段配置多条规则；时段规则放在前面、全天规则放在后面即可实现高峰兜底
- **小数显示精简**：价格输入不再强制补足四位小数，配置 1 就显示 1；费用展示去掉多余的尾随 0，同时保留小额费用的精度

### 修复

- **访问凭证 Base URL**：桌面版通过 Wails 加载面板时，进程内请求的 Host 是伪造的 `wails.localhost`，快速接入会显示这个错误地址。现在桌面壳请求与 `wails.localhost` 都视为本机，回退到配置里的监听地址
- **强制校验开关布局**：凭证页的强制校验开关原先挤在标题右侧，与说明文字对齐不一致；改为与「开机自启」一致的开关键居左、标题与说明居右布局，并去掉开关旁边的重复「开启 / 关闭」文案

## [v0.4.0] - 2026-12-11

### 功能

- **计价单位可选**：`pricing` 新增 `unit`，默认 `1000000`（每百万 token），可切换为每千 token；配置校验、费用计算与面板保存同步支持
- **统计时间范围**：新增「今天 / 昨天」选项，按本地自然日计算，今天为 00:00 到次日 00:00，昨天为昨天 00:00 到 24:00；「近 24 小时」保持滚动窗口语义。终端 `stats` 与面板接口共用同一套范围解析

### 界面

- **最近调用三行显示**：每条记录拆成「时间与状态 / 模型与上游 / Token 与费用来源」三行，长内容自动换行，禁用横向滚动
- **价格规则卡片**：价格设置由横向表格改为可换行卡片，厂商与上游模型都改为下拉选择，模型候选来自厂商默认模型、端点覆盖模型与模型映射，也支持手动输入；窄窗口下不再出现横向滚动条

## [v0.3.0] - 2026-12-11

### 功能

- **费用估算**：新增 `pricing` 价格表，按「厂商 + 上游模型」配置每百万 token 的输入 / 输出 / 缓存读 / 缓存写单价。统计面板显示预估总费用，按模型 / 厂商的表格新增费用列，「最近调用」每条显示本次费用；终端 `stats` 同步输出。规则按顺序匹配并支持 `*` 通配，未命中价格的调用显示「未配置」，不会被当成免费
- **面板价格设置**：设置页新增「价格」标签，可用表格维护币种与价格规则，保存后立即生效
- **调用记录补全模型名**：未开启 model 覆盖时记录客户端传来的模型名，透传调用也能按模型匹配价格

### 界面

- **上游厂商布局重排**：每个厂商卡片拆成「基本信息 / 协议端点 / 模型映射」三段。基础字段从四列放宽为两到三列，API Key 获得整行空间；协议端点改为自适应两列卡片，覆盖项在卡片内展开；映射表的上游模型占位符直接显示继承到的厂商默认模型；厂商标题补充「未填 Key / 未填默认模型」提示

## [v0.2.1] - 2026-12-11

### 界面

- **版本号位置调整**：从顶栏右上角移回左侧栏底部，显示在「关于」按钮前面

## [v0.2.0] - 2026-12-11

### 杂项

- **版本号来源改为 `VERSION` 文件**：构建时读取项目根目录的 `VERSION`，每次更新发版前同步修改；不再依赖 git tag，也不再拼接提交数、哈希与 `-dirty` 后缀
- **目录结构规范化**：CLI 参数解析、命令分发与子命令（serve / stats / config / web / gen-config）抽到 `internal/cli`，面板「关于」信息抽到 `internal/appinfo`，Windows 窗口前置与开发者工具抽到 `internal/winfocus`；根目录只保留 Wails 入口（`main.go` / `app.go`）与版本文件。桌面模式通过 `cli.Options.RunDesktop` 回调注入，避免 `main` 与 `cli` 互相依赖

### 修复

- **Claude Code 探活被当成模型调用**：`HEAD /api/hello` 是客户端连接预热，旧版会按默认模型路由转发到上游（例如 dzapi），返回 404 并污染调用统计。现在由代理本地返回 200，不转发、不记录
- **Token 统计重复计数**：Anthropic 流式响应的 `message_start` 报的是「含缓存的总输入」，`message_delta` 才是扣掉缓存后的终值。旧逻辑逐字段取最大值，把缓存算了两遍（实测一条带缓存的请求 8048 被记成 18646）。现在按字段合并，以终值为准
- **OpenAI 口径的缓存重复**：`prompt_tokens` / `input_tokens` 本身包含缓存命中，解析时会先扣掉缓存再落库，统计口径与 Anthropic 对齐
- 识别更多缓存字段：`input_tokens_details.cached_tokens`、`cache_creation` 明细、中转平铺的 `claude_cache_creation_*_tokens`
- gzip 压缩的流式响应也能解析用量；SSE 最后一帧缺少换行时不再漏读
- 面板「消耗 Token」改为「输入 + 输出 + 缓存读 + 缓存写」，与各分维度饼图口径一致

### 功能

- **关于页显示发布日期**：构建时注入 `main.releaseDate`（默认构建当天，可用 `RELEASE_DATE` 指定），面板「关于」同时显示版本与发布日期
- **调用详情**：「最近调用」每条记录可点开，请求 / 响应分 Tab 查看完整内容；流式响应自动尝试拼回正文文本，也可切换原始报文。内容压缩存入 `call_payloads` 表，正常请求 / 响应不截断（仅超过 64 MB 的异常报文会截断），`payload_retention_days` 单独控制详情保留期（默认 7 天，`-1` 永久），清理详情不影响调用记录与 Token 统计
- **侧边栏底部与版本号调整**：底部「菜单」弹层改为「关于 / 退出」两个并排铺开的按钮；版本号从侧边栏移到底栏右上角显示
- **可审计日志**：每个进入代理的请求写一行稳定的 `key=value` 完成日志，包含审计 ID、客户端 IP（支持 `X-Forwarded-For`）、命中的访问凭证、provider / 时段 / 协议 / 实际模型 / 上游 URL、状态码、耗时、字节数与 token 用量；请求体、响应体和密钥不落日志
- **调用记录补充审计字段**：SQLite 新增 `client_ip`、`key_id`、`key_name`、`user_agent`、`request_id`，旧库自动 `ALTER TABLE` 升级；面板「调用记录」显示来源 IP 与凭证
- **日志保留 7 天**：新增 `log_retention_days`（默认 7，`-1` 永久），只清理按日运行日志文件；调用记录另由 `stats_retention_days` 控制，默认 `0` 永久保留，避免统计历史被日志策略误删
- **Web 版部署**：新增 `serve` 子命令，以纯 HTTP 服务运行代理与面板，不启动 Wails 窗口与托盘，可部署到 Linux 服务器；前端产物通过 `go:embed` 打进二进制，浏览器访问 `/dashboard/` 即为完整面板，桌面版与 Web 版共用同一份前端
- **管理令牌**：`serve --admin-token`（或环境变量 `FIRENEB_ROUTER_ADMIN_TOKEN`）启用后，面板数据接口要求登录，校验通过后远程可改配置、切模型、管理凭证；未设置时保持原有本机限制。前端新增登录页，令牌保存在浏览器本地
- **面板资源相对路径**：Vite `base` 改为 `./`，同一份前端产物可同时从 `/`（桌面）与 `/dashboard/`（Web）加载
- **快速接入地址推断**：监听通配地址或经反向代理时，用请求 Host 与 `X-Forwarded-*` 生成外部可访问的 base_url，不再固定显示 127.0.0.1
- **独立面板命令提供完整前端**：`web` 命令现在也返回真实面板，而不是提示页
- 新增 `make web` 目标、`deploy/fireneb-router.service` 与 `docs/WEB_DEPLOY.md`（systemd、Nginx / Caddy、HTTPS、防火墙、升级）
- **模型列表接口返回本代理支持的全部模型**：`GET /v1/models` 不再透传给上游，而是直接由本地配置生成，包含 `auto`、`auto_model` 别名与 `models` 里的全部键；带 Anthropic 头的请求返回 Anthropic 格式（支持 `limit` / `after_id` / `before_id` 分页），其余返回 OpenAI 格式；`GET /v1/models/{名称}` 可查询单个模型。解决客户端接入后只能看到上游自己两个模型、选不到本代理全部别名的问题
- **最近调用显示缓存率**：每条调用在 Token 后显示缓存读+写总量与缓存命中率（缓存读 / 输入总量）；没有 token 上报的请求不显示
- **访问凭证管理与强制校验**：侧边栏新增「访问凭证」页，可创建、复制、吊销凭证并设置有效期（预设或自定义日期时间）；集中复制 Claude Code / Codex / curl / 通用 JSON 所需的 URL、模型名与 Token
- 创建第一张凭证后，所有模型调用（含本机）强制校验 `Authorization: Bearer` 或 `x-api-key`，未携带、过期、已吊销一律 401；凭证独立保存为 `fireneb-router-<配置名>-keys.json`，不写进 `config.json`
- 强制校验改为可配置：`config.json` 新增 `require_key`（默认 `true`），凭证页提供开关，写入后立即生效；关闭后即使已创建凭证也直接放行
- Claude Code / Codex 一键接入改为自动创建或复用「本机接入」凭证并写入真实 Token；旧占位 Token 仅在尚未创建凭证时兼容
- **实时刷新改为推送**：桌面窗口用 Wails 事件、浏览器用 `GET /dashboard/api/stream` 的 SSE，有新的调用记录时自动刷新；推送不可用时自动退回轮询
- 统计面板读库改为增量快照 + 按查询参数缓存聚合结果，推送时不再重复全表扫描
- 并发写统计加 `busy_timeout`；读请求改用只读连接，不再每次执行建表

### 功能（原有）

- **桌面壳改为 Wails v2**：双击打开原生 WebView 面板（不再依赖系统浏览器）；关闭窗口隐藏到托盘，代理继续运行；单实例二次启动唤起已有窗口
- **面板用 Vue 3 + Element Plus + ECharts 重写**：统计（KPI/图表/最近调用）与设置（providers/models/windows）均在桌面窗口；浏览器 `/dashboard/` 仅提示改用桌面应用
- Windows 双击启动：无控制台黑窗、后台托盘运行；同一配置最多一个实例
- 进程存活检测改为 Windows API（不再调 tasklist），避免 GUI 启动时闪一下黑窗；taskkill/schtasks/开浏览器也带 CREATE_NO_WINDOW
- Windows 可执行文件由 Wails 打包为桌面应用；终端里仍可通过挂接父控制台使用 CLI
- 托盘图标改为平面几何标（深蓝节点圆 + 橙黄火焰），与面板配色一致；可用 `go run scripts/gen_tray_icon.go` 后同步到 `build/windows/icon.ico` 再构建
- 项目更名为 **Fireneb Router**：可执行文件 `fireneb-router`、面板/托盘品牌、启动器与发布包一并更名；旧 `ccproxy` 开机自启项与 pid 文件仍兼容识别
- Windows 系统托盘：左键单击打开桌面面板；右键可打开面板、开关开机自启、退出
- 开机自启改为当前用户登录启动（写入注册表 Run，无需管理员），旧 SYSTEM 计划任务在 `install` 时尝试迁移删除
- 面板路径改为 `/dashboard/`：浏览器访问根路径 `/` 会跳转到面板；旧 `/_ccproxy/` 永久重定向到新路径；Wails 窗口与浏览器共用同一套 API
- 面板新增「设置」页：表单编辑全部配置（基础、providers、models、windows），保存写回 `config.json` 后路由立即生效；`listen` / `log_file` / `stats_file` 需重启
- 新增 `GET/PUT /dashboard/api/config` 全量配置读写接口（写操作仅本机）
- 统计面板改用 ECharts 绘图：按小时分布改为调用量 / 失败数双系列折线，新增 Token 构成、平均耗时、Token 用量、失败调用排行等图表，每张图都能切换成等价的表格视图
- 面板新增 P95 耗时统计，终端统计也会显示
- 统计面板顶部可选择模型：选中的模型写进 `config.json` 的 `default_model`，`auto` 请求立即改走该模型，客户端显式写死的模型名不受影响
- 新增 `default_model` 配置项，留空时仍是按时段自动路由
- 统计 token 用量：从上游响应的 `usage` 字段取输入 / 输出 / 缓存 token，流式与非流式都支持，面板与终端统计都会显示
- 运行中修改 `config.json` 会自动热加载（`log_file` / `stats_file` 除外）

### 内部

- **新增 `make upgrade`**：构建后原地升级 Windows 生产实例，按 pid 文件停止当前进程（无 pid 时按 exe 完整路径兜底），备份为 `FirenebRouter.exe.bak` 后替换并重新后台启动；启动失败自动回滚旧版本。只替换 exe，不改配置、凭证与统计库
- 入口迁到仓库根目录（`main.go` / `app.go`），去掉 `cmd/ccproxy`；`internal/` 下各包职责不变
- 新增 Wails 配置（`wails.json`、`build/`、`frontend/dist`）；`make build` / `scripts/build.cmd` 优先走 `wails build`
- 新增 Makefile（`make build` / `make dist` / `make clean` / `make sync-frontend`），构建脚本与客户端启动器在 `scripts/`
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

- 本地交叉构建 windows/amd64、linux/amd64、darwin/amd64、darwin/arm64 发布包
