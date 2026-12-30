# SigxorRouter

SigxorRouter（显示名「燧岚路由」）是按时段自动切换上游的本地代理：空闲时段走 DeepSeek，高峰时段走 MiniMax。客户端也可以在请求里直接指定模型（如 `deepseek-flash`），跳过时段路由直连对应 provider。

同一个端口同时提供三种客户端协议，按请求路径自动识别：

| 客户端 | 填写的 base URL | 上游协议 |
| --- | --- | --- |
| Claude Code | `http://127.0.0.1:4169` | Anthropic Messages（`/v1/messages`） |
| Codex | `http://127.0.0.1:4169/v1` | OpenAI Responses（`/v1/responses`） |
| 其他 OpenAI 客户端 | `http://127.0.0.1:4169/v1` | Chat Completions（`/v1/chat/completions`） |

监听端口由配置里的 `listen` 决定，默认 `127.0.0.1:4169`。

上游只需要两家：`deepseek` 和 `minimax`。每家按协议配置端点：

- `chat`：OpenAI Chat Completions 兼容地址
- `anthropic`：Anthropic Messages 兼容地址（Claude Code 用）
- `responses`：OpenAI Responses 地址（Codex 用）

**本工具做协议透传，不做格式翻译**：Claude Code 的请求只会发到 `anthropic` 端点，Codex 的请求只会发到 `responses` 端点。某个 provider 没配对应端点时，会返回明确的 502。

## 编译

需要 Go 1.25+、Node.js 20+。桌面壳基于 [Wails v2](https://wails.io/) + Vue 3 / Element Plus（本机建议安装 `wails` CLI 与 WebView2）。所有常用命令都收在 Makefile 里，裸跑 `make` 看帮助：

```bat
make                :: 显示可用命令
make build          :: 本机构建（优先 wails build，含 Vue 前端），产物在 dist\
make publish        :: 便携 zip（绿色版）-> publish\release\
make package        :: NSIS 安装包（需先安装 NSIS 3.x），产物在 dist\installer\
make clean          :: 清掉 dist\ 与 build\bin\
```

不在 `Makefile` 目标里的辅助脚本：`scripts\dist.ps1`（交叉编译 4 个平台）、`scripts\web.ps1`（构建 Linux 服务器版，产物在 `dist\web\`）、`scripts\sync-frontend.ps1`（检查前端构建说明）。

`make build` 和 `scripts\build.ps1` 做的是同一件事（没装 make 时用后者），recipe 统一委托 PowerShell 脚本。

安装包按当前用户安装到 `%LOCALAPPDATA%\Programs\SigxorRouter`，开始菜单目录为 `SigxorRouter`，
其中只有「燧岚路由」一个启动快捷方式，不再创建英文搜索别名快捷方式；不创建卸载快捷方式，卸载走 Windows
「设置 > 应用」；桌面快捷方式为可选组件且默认不勾选。安装与卸载会清理旧名 `FirenebRouter`
留下的入口与旧版英文搜索别名快捷方式；安装时把旧版配置、凭证与统计库复制到新目录，卸载默认保留用户数据。

### 本机生产版升级

本机生产版用标准目标升级，不再提供 `make upgrade`：

```bat
make publish        :: 便携 zip（绿色版）-> publish\release\
make build          :: 重新构建，产物在 dist\SigxorRouter.exe
```

然后用程序自带的 `stop` 停止生产实例，把旧 exe 备份为 `SigxorRouter.exe.bak`，用 `dist\SigxorRouter.exe` 覆盖后 `start` 启动新版本；启动失败时还原 `.bak` 并重新启动旧版。只替换 exe，不会改动生产目录里的 `config.json`、凭证和统计数据库。

版本号以项目根目录的 `VERSION` 文件为准；`VERSION` 缺失时回退到最近的 git tag。发布日期默认取构建当天，也可以在构建时显式指定：

```bat
make build VERSION=v0.2.0 RELEASE_DATE=2026-12-11
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build.ps1 -Version v0.1.0
```

产物统一放在 `dist\`，整个目录拷走即可运行：

| 文件 | 说明 |
| --- | --- |
| `SigxorRouter.exe` | Wails 桌面程序：内嵌统计/设置面板，后台跑本地代理 |
| `CONFIGURATION.md` | 完整配置文档，由 `docs\` 复制到可执行文件同目录 |
| `NOTICE` | 版权与第三方组件声明文件，随产物分发 |

配置与数据不在 `dist\`，统一放在用户数据目录 `文档\FNSoftware\SigxorRouter\`（DATA-01）：

| 文件 | 位置 | 说明 |
| --- | --- | --- |
| `config.json` | `文档\FNSoftware\SigxorRouter\` | 配置文件，首次运行先执行 `SigxorRouter gen-config` 生成 |
| `keys.json` / `pricing.json` | 数据目录 | 访问凭证与计费规则，与 `config.json` 同目录 |
| `data\` | 数据目录 | 统计数据库 `sigxor-router-stats.db` 与 pid 文件 `sigxor-router-config.pid` |
| `logs\` | 数据目录 | 按天切分的运行日志 `sigxor-router.log` |
| `agent-backup\` | 数据目录 | 客户端一键接入的配置快照 |

命令行可用 `-c/--config` 指定其他配置文件，也可用环境变量 `SIGXORROUTER_HOME` 覆盖数据目录（调试或独立实例）。旧版放在可执行文件同目录的 `config.json`、`pricing.json`、`keys.json`、`data\` 与 `logs\` 会在首次访问时只读导入到 `文档\FNSoftware\SigxorRouter\`，不修改、不删除旧文件；改名前的 `fireneb-router-stats.db` 与 `fireneb-router-<配置名>-keys.json` 沿用只读导入/识别；接入快照从旧目录 `文档\SigxorRouter\agent-backup`、`文档\FirenebRouter\agent-backup` 与 `~/.fireneb-router` 只读导入。

各客户端的接入不再附带独立启动脚本，直接在面板侧边栏的「接入工具」里切换对应 Tab，点「一键接入」即可（见下文）。

### 源码结构

```
sigxor-router/
├── main.go               入口（Wails v2 要求 main 包在仓库根）：嵌入前端产物、注入版本，交给 internal/cli
├── app.go                Wails 面板窗口：窗口生命周期、前端绑定、/dashboard/api 转发
├── version.go            构建版本（ldflags 注入 main.version）
├── buildmode_*.go        bindings 构建标记（wails build -tags bindings 时只生成绑定）
├── frontend/             面板前端（Vue 3 + Element Plus + ECharts + Vite），桌面与 Web 共用
├── build/                Wails 打包资源（图标、Windows manifest）
├── deploy/               systemd unit 模板
├── docs/                 配置与部署文档（构建时 CONFIGURATION.md 复制到 dist/）
├── scripts/              PowerShell 构建与升级脚本
├── tools/
│   └── gen-tray-icon/    图标生成工具（Go 单文件，//go:build ignore）
├── wails.json
├── internal/
│   ├── agentcfg/         Claude Code / Codex 等客户端全局配置接入与快照
│   ├── appinfo/          面板「关于」信息
│   ├── brand/            产品名与标识常量
│   ├── cli/              命令行解析、命令分发与子命令（serve / stats / config / web / gen-config）
│   ├── config/           配置结构、加载校验、热重载、选路
│   ├── confedit/         保序 JSON / 行级 TOML 编辑器
│   ├── daemon/           后台进程、pid 文件、开机自启
│   ├── desktop/          桌面后台服务与面板子进程协调（托盘、单实例、面板拉起）
│   ├── devmode/          开发构建识别（端口、配置路径、多实例）
│   ├── keys/             访问凭证生成、校验、过期与吊销
│   ├── logx/             日志器
│   ├── pricing/          计费规则计算
│   ├── proxy/            反向代理、协议识别、路径映射、token 用量
│   ├── reveal/           在文件管理器中定位文件
│   ├── stats/            调用记录读写与聚合
│   ├── tray/             Windows 系统托盘（打开面板 / 开机自启 / 退出）
│   ├── winfocus/         Windows 窗口前置与开发者工具快捷键
│   └── web/              面板 HTTP API、内嵌前端静态资源、管理令牌鉴权
├── Makefile
└── dist/                 构建产物（不入库）
```

> 单二进制 Go 项目通常把入口放在 `cmd/<name>/main.go`；本项目入口保留在仓库根，是因为 Wails v2 CLI 固定编译项目根包（`.`），且前端 `wailsjs/go/main/App` 绑定命名空间依赖根 `main` 包。除入口外壳外，所有实现都放在 `internal/`。

依赖是单向的：根目录 `main` 包只做接线与 Wails 面板壳，命令行实现在 `internal/cli`，桌面后台服务在 `internal/desktop`；`cli` → `config` / `keys` / `proxy` / `stats` / `web` / `daemon` / `logx` / `brand`，`desktop` → `config` / `keys` / `proxy` / `stats` / `tray` / `web` / `daemon` / `logx` / `brand`，`proxy` → `config` / `keys` / `stats` / `logx` / `web`，`web` → `config` / `keys` / `stats` / `agentcfg`，`tray` → `daemon` / `brand`，`winfocus` → `brand`，`appinfo` → `brand` / `web`，`config` / `daemon` / `keys` → `brand`。`brand`、`confedit`、`stats`、`logx` 不依赖项目内的其他包。

## 配置

完整的字段说明、选路规则、排错表见 [docs/CONFIGURATION.md](docs/CONFIGURATION.md)；构建时该文档会复制到 `dist\`，与可执行文件同目录。

首次运行 `SigxorRouter gen-config` 会在用户数据目录 `文档\FNSoftware\SigxorRouter\` 下生成 `config.json`（直接填 key 即可）：

```json
{
  "listen": "127.0.0.1:4169",
  "log_file": "logs/sigxor-router.log",
  "stats_file": "sigxor-router-calls.jsonl",
  "default_provider": "deepseek",
  "auto_model": "auto",
  "models": {
    "deepseek-flash": { "provider": "deepseek" },
    "minimax-m3": { "provider": "minimax" }
  },
  "providers": {
    "deepseek": {
      "api_key": "sk-请替换为 DeepSeek 官方 Key",
      "model": "deepseek-flash",
      "override_model": true,
      "protocols": {
        "chat":      { "base_url": "https://api.deepseek.com" },
        "anthropic": { "base_url": "https://api.deepseek.com/anthropic" },
        "responses": {
          "base_url": "https://ark.cn-beijing.volces.com/api/coding/v3",
          "api_key": "ark-请替换为火山 Ark Key",
          "model": "deepseek-v4-1-flash-260910"
        }
      }
    },
    "minimax": {
      "api_key": "sk-cp-请替换为 MiniMax 订阅 Key",
      "model": "MiniMax-M3",
      "override_model": true,
      "protocols": {
        "chat":      { "base_url": "https://api.minimaxi.com/v1" },
        "anthropic": { "base_url": "https://api.minimaxi.com/anthropic" },
        "responses": { "base_url": "https://api.minimax.cn/v1" }
      }
    }
  },
  "windows": [
    { "name": "早高峰", "start": "09:00", "end": "12:00", "provider": "minimax" },
    { "name": "晚高峰", "start": "14:00", "end": "18:00", "provider": "minimax" }
  ]
}
```

> 计费规则独立保存在同目录的 `pricing.json`，在面板「计费规则」页维护，模型通过 `models.<name>.pricing` 引用规则名称，详见下文「费用估算」。

### 字段说明

| 字段 | 说明 |
| --- | --- |
| `listen` | 监听地址，默认 `127.0.0.1:4169`。改端口只改这里 |
| `log_file` | 日志文件；相对路径按配置文件所在目录解析 |
| `log_retention_days` | 运行日志文件的保留天数（含当天），默认 `7`；`-1` 表示永久保留 |
| `stats_retention_days` | 调用记录明细（SQLite）的保留天数，默认 `0`（永久保留）、新生成配置为 `30`；正整数表示只保留最近 N 天明细。超过保留期的明细会先按小时汇总进历史统计表再删除，统计面板与 CLI 的历史统计不会丢失 |
| `payload_retention_days` | 调用详情（请求 / 响应内容）保留天数，默认 `7`；`-1` 表示永久保留 |
| `stats_file` | 调用记录文件（SQLite），默认 `sigxor-router-stats.db`；相对路径按配置文件同目录的 `data\` 目录解析 |
| `default_provider` | 未命中任何时段时使用的 provider |
| `auto_model` | 触发按时段自动路由的客户端模型名，默认 `auto` |
| `default_model` | 全局默认模型。客户端没指定可识别的模型时直连它；留空表示按时段自动路由。可在 Web 面板里切换，改动会写回本文件 |
| `models.<name>` | 客户端模型名到 provider 的直连映射；值可写 provider 字符串或 `{ "provider": "...", "model": "...", "pricing": "规则名", "multiplier": 0.8, "context_length": 200000 }` |
| `providers.<name>.api_key` | provider 默认 Key，各协议端点可单独覆盖 |
| `providers.<name>.model` | provider 默认模型，各协议端点可单独覆盖 |
| `providers.<name>.context_length` | 厂商默认上下文窗口（tokens，如 `128000`、`200000`、`1000000`）。Claude Code 接入时用来声明真实窗口；按时段路由时取相关厂商的最小值 |
| `models.<name>.context_length` | 可选，客户端直连该模型时的上下文窗口（tokens）；留空继承厂商配置 |
| `models.<name>.multiplier` | 可选，该模型的计费倍率，用于中转站折扣或加价（例如打 8 折填 `0.8`）；省略或填 `1` 表示原价，最终费用 = 按单价计算的费用 × 倍率 |
| `providers.<name>.override_model` | 是否用配置的模型覆盖客户端传来的 model |
| `providers.<name>.auth_header` | 可选 `bearer`（默认）/ `x-api-key` / `both` |
| `protocols.<proto>.base_url` | 该协议的上游地址，必填 |
| `protocols.<proto>.api_key/model/override_model/auth_header` | 可选，覆盖 provider 级默认值 |
| `models.<name>.pricing` | 可选，模型绑定的计费规则名称（对应 `pricing.json` 的 `rules[].name`）；留空则不绑定 |
| `pricing.json` | 与 `config.json` 同目录的计费规则文件，在面板「计费规则」页维护；不配置时面板与 `stats` 不显示费用。见下文「费用估算」 |

### 模型选择与 `auto`

客户端请求体里的 `model` 参与选路：

| 客户端写的 model | 行为 |
| --- | --- |
| `auto`（或留空、或未在 `models` 中配置的名字） | 按时段自动路由：高峰走 `windows` 指定的 provider，空闲走 `default_provider` |
| `models` 中的键，如 `deepseek-flash` / `minimax-m3` | 直接走映射的 provider，忽略时段 |

`models` 的值可以简写成 provider 名，也可以写成对象：

```json
"models": {
  "deepseek-flash": "deepseek",
  "deepseek-pro": { "provider": "deepseek", "model": "deepseek-pro-0901" },
  "minimax-m3": { "provider": "minimax", "context_length": 1000000 }
}
```

上下文长度只影响客户端侧（Claude Code）对窗口的判断，不影响代理转发。厂商级 `context_length` 用于按时段自动路由；映射级 `context_length` 用于客户端显式指定该模型时覆盖厂商值。两者都留空时保持客户端默认。

- 模型名匹配不区分大小写，`MiniMax-M3` 能命中 `minimax-m3`。
- 直连时上游模型名按 `models.<name>.model` → 该协议端点的 `model` → 客户端原始 model 依次解析。所以省略 `model` 时，同一 provider 在不同协议端点上配置的不同模型名（例如 DeepSeek 官方与火山 Ark）会各自生效。
- 未在 `models` 中配置的模型名会回退到 `auto` 并在日志里提示，不会直接报错。
- `auto` 始终是自动路由的保留名；`auto_model` 可以再指定一个别名，但它和 `auto` 都不能作为 `models` 的键。
- 自动路由时仍沿用端点覆盖规则：端点/Provider 写了 `model` 就覆盖客户端 model，显式 `override_model: false` 则透传；`config.json` 里的 `model` 必须是上游真实模型名。
- Claude Code 对 `auto` 或自定义模型名可能打印一条 `[claude-code:unrecognized_model]` 警告，请求仍会正常走代理。

客户端从本代理拉取模型列表（`GET /v1/models`）时，返回的是**本机配置支持的全部模型**：`auto` + `auto_model` 别名 + `models` 里的每个键，而不是当前上游自己的模型表。带 `anthropic-version` 头的请求返回 Anthropic 格式，其余返回 OpenAI 格式；`GET /v1/models/{名称}` 可查询单个模型。这样模型列表里出现的名字都能直接用于调用，不会出现「列表里有、调用却回退到 auto」的情况。详见 `docs/CONFIGURATION.md` 的「模型列表接口」。

### 全局默认模型（`default_model`）

`default_model` 是一个"手动挡"：配了它，客户端没指定可识别的模型（`auto`、空、或未在 `models` 中配置的名字）就统一直连这个模型，不再按时段切换。

```json
"default_model": "minimax-m3"
```

| 客户端写的 model | 有 default_model 时 | 没有 default_model 时 |
| --- | --- | --- |
| `auto` / 空 / 未配置的名字 | 直连 `default_model` 指定的模型 | 按时段自动路由 |
| `models` 里的名字（如 `deepseek-flash`） | 直连该名字对应的 provider，不受影响 | 同左 |

- `default_model` 必须是 `models` 里已有的名字，否则启动时报配置错误。
- `default_model` 不能取 `auto` / `auto_model` 这两个保留名。
- 统计里，走默认模型的调用，时段一栏记为"默认模型"；客户端自己指定的记为"指定模型"；按时段路由的记实际时段名。

在 Web 面板顶部可以直接切换默认模型；「设置」页可以改全部配置。改完立刻写回 `config.json`，路由相关不用重启就生效（`config.json.bak` 是滚动备份，只留上一份）。`listen` / `log_file` / `stats_file` 改完需重启进程。

最少只需要改 3 个占位 Key：DeepSeek 官方 Key、火山 Ark Key、MiniMax 订阅 Key（见上面的模板）。不需要 Ark 的话，把 `deepseek.protocols.responses` 删掉即可。

### 路径映射

- Anthropic：`base_url=/anthropic` + 客户端 `/v1/messages` → 上游 `/anthropic/v1/messages`
- Responses：
  - `base_url=/v1`（MiniMax）+ `/v1/responses` → `/v1/responses`
  - `base_url=/api/coding/v3`（火山 Ark）+ `/v1/responses` → `/api/coding/v3/responses`
- Chat：`base_url=/v1` + `/v1/chat/completions` → `/v1/chat/completions`
- query 参数（如 Claude Code 的 `?beta=true`）原样保留

### 端点的来源说明

以下端点和模型来自本机现有配置或本地项目实测记录，仍有不确定性，请按你的账号核对：

- DeepSeek Anthropic：`https://api.deepseek.com/anthropic`、模型 `deepseek-flash`（当前 Claude Code settings 正在使用）
- DeepSeek Responses：`https://ark.cn-beijing.volces.com/api/coding/v3`、模型 `deepseek-v4-1-flash-260910`（当前 Codex 配置；使用火山 Ark 的 Key，不是 DeepSeek 官方 Key）
- MiniMax Anthropic：`https://api.minimaxi.com/anthropic`、模型 `MiniMax-M3`（本地 ai-movie 项目实测订阅 Key 可用；如果你的 Key 属于国内区，可改成 `https://api.minimax.cn/anthropic`）
- MiniMax Responses：`https://api.minimax.cn/v1`、模型 `MiniMax-M3`（当前 Codex 配置）

如果不需要 Codex 走 DeepSeek，或者没有 Ark Key，可以把 `deepseek.protocols.responses` 删掉；此时 Codex 在空闲时段会收到 502，而不是静默走错上游。

## 接入 Claude Code

启动 SigxorRouter 并打开面板（双击 `dist\SigxorRouter.exe`），在侧边栏进入「接入工具」，选择 Claude Code Tab，点「一键接入」。

接入会直接修改全局 `~/.claude/settings.json`，保留其他配置，只补齐 `env`：

```json
{
  "env": {
    "ANTHROPIC_BASE_URL": "http://127.0.0.1:4169",
    "ANTHROPIC_AUTH_TOKEN": "sxr_（在「访问凭证」页生成）",
    "ANTHROPIC_MODEL": "auto",
    "ANTHROPIC_DEFAULT_HAIKU_MODEL": "auto",
    "ANTHROPIC_DEFAULT_SONNET_MODEL": "auto",
    "ANTHROPIC_DEFAULT_OPUS_MODEL": "auto",
    "CLAUDE_CODE_MAX_CONTEXT_TOKENS": "200000"
  }
}
```

`ANTHROPIC_AUTH_TOKEN` 不再固定为占位值：点「一键接入」时会自动创建（或复用）一张名为「本机接入」的凭证并写入真实 Token。凭证可以在侧边栏「访问凭证」里查看、复制和吊销；吊销后重新点一次「一键接入」即可换新。

`CLAUDE_CODE_MAX_CONTEXT_TOKENS` 取自面板「上游厂商」里配置的上下文长度：配了 `default_model` 时用该模型的窗口，否则按时段路由取相关厂商的最小值；全部留空时不写入，Claude Code 仍按默认窗口估算。改完上下文长度后重新点一次「一键接入」即可更新。

Claude Code 发来的 `Authorization`/`x-api-key` 会被 SigxorRouter 替换成当前 provider 的 Key。默认模型名写 `auto`，由 SigxorRouter 按时段路由。

想在某次会话里直连某个模型，用 `--model` 覆盖（模型名必须在 `config.json` 的 `models` 中配置）：

```bat
claude --model deepseek-flash
claude --model minimax-m3
```

Claude Code 会对 `auto` 或自定义模型名打印一条 `[claude-code:unrecognized_model]` 警告，这是它对未知模型名的正常提示，请求仍会成功。不想看到警告的话，把 `~/.claude/settings.json` 里四个模型 env 删掉，沿用你全局配置的模型名即可（此时会回退到 `auto` 路由）。

面板里可以查看并编辑 `settings.json`；点「还原」会恢复首次接入前自动保存的快照。

## 接入 Codex

在面板侧边栏进入「接入工具」，选择 Codex Tab，点「一键接入」。接入会修改 `~/.codex/config.toml`，等价于写入：

```toml
model = "auto"
model_provider = "sigxor-router"

[model_providers.sigxor-router]
name = "SigxorRouter"
base_url = "http://127.0.0.1:4169/v1"
wire_api = "responses"
experimental_bearer_token = "sxr_（在「访问凭证」页生成）"
```

`experimental_bearer_token` 与 Claude Code 共用同一张「本机接入」凭证，点「一键接入」时自动写入真实 Token。

同时会把 `~/.codex/models.json` 收敛为只含一个 `auto` 模型条目，并让 `config.toml` 的 `model_catalog_json` 指向它。`auto` 条目的展示名固定为 `auto`、描述为 `SigxorRouter · auto`，不会借用任何上游模型名；`context_window` 会同步成配置里的上下文长度。改写 `models.json` 前会先备份为 `models.json.bak-<时间戳>`，还原接入时会恢复原文件。

Codex 0.146+ 只支持 Responses 协议，SigxorRouter 会把 `/v1/responses` 原样转发到当前 provider 的 `responses` 端点，因此 Codex 的 `apply_patch` 等 custom 工具不受影响。

Codex 的 model 同样参与选路，`auto` 走时段路由，`models` 里的名字直连：

```bat
codex -m auto
codex -m deepseek-flash
codex -m minimax-m3
```

也可以直接改配置或使用命令行：

```bat
SigxorRouter config codex set model deepseek-flash
SigxorRouter config codex set model auto
```

面板里同样可以编辑 `config.toml`、`models.json`；点「还原」会恢复首次接入前的快照。

## 接入 OpenCode / Pi / DeepSeek Harness

三者都在「接入工具」页对应 Tab 里点「一键接入」，会合并写入各自配置并保留已有内容，首次接入前自动保存快照，可随时「还原原配置」。

- **OpenCode**：写入 `~/.config/opencode/opencode.json` 的 `provider.sigxor-router`（`@ai-sdk/openai-compatible`，`baseURL` 为 `http://127.0.0.1:4169/v1`）并把 `model` 设为 `sigxor-router/auto`。
- **Pi**：写入 `~/.pi/agent/models.json` 的 `providers.sigxor-router`（`api` 为 `openai-completions`），并在 `~/.pi/agent/settings.json` 里设置 `defaultProvider` / `defaultModel`。
- **DeepSeek Harness**：写入 `~/.dsh/cordis.patch.yml` 的 `llm-pi-ai` provider（`api` 为 `openai-completions`）与 `agent-default-model`，Token 以 `SIGXORROUTER_API_KEY` 写入 `~/.dsh/.credentials.yaml`（Unix 下同时收紧为 0600/0700 权限）。

## 访问凭证

侧边栏「访问凭证」用于把调用模型需要的 **URL、模型名和 Token** 集中展示出来，并且管理凭证的创建、复制、有效期与吊销。

- **创建**：填写名称，有效期可选 1 小时 / 1 天 / 7 天 / 30 天 / 永不过期，也可以选具体日期时间；Token 形如 `sxr_xxxxxxxx`。
- **复制**：列表里可显示、复制任意凭证；「快速接入」区可一键复制 Claude Code、Codex、curl 和通用 JSON 片段。
- **吊销**：吊销后使用该凭证的请求立即返回 401，记录保留在列表里；吊销不可恢复。
- **强制校验开关**：凭证页可随时开启或关闭，对应 `config.json` 的 `require_key`（默认开启），保存后立即生效、无需重启。开启且已创建过凭证时，**所有模型调用（含本机 127.0.0.1）都必须携带有效凭证**，未携带、已过期或已吊销一律 401；关闭后直接放行。凭证记录具有粘性：吊销最后一张凭证不会自动关闭校验。
- **一键接入**：Claude Code / Codex 的「一键接入」会自动创建或复用名为「本机接入（自动创建）」的凭证，并把真实 Token 写进客户端配置。吊销这张凭证后重新接入即可生成新的。
- 凭证独立保存在配置文件同目录的 `keys.json`（旧版 `sigxor-router-<配置名>-keys.json` 会自动迁移），不写进 `config.json`，接口只允许本机访问。

升级后如果还没有创建过凭证，模型调用暂不校验，原有的一键接入继续可用；创建第一张凭证时会提示重新接入 Claude Code / Codex。只想在本机使用、不需要鉴权时，也可以直接在凭证页关闭强制校验开关。

## 运行、后台、托盘与开机自启

```bat
dist\SigxorRouter.exe           :: 双击即可：无黑窗、打开面板、托盘后台、最多一个实例
dist\SigxorRouter.exe run       :: 终端前台运行（保留控制台日志；已在运行则报错）
dist\SigxorRouter.exe start     :: 显式后台启动（无控制台窗口；已在运行则拒绝）
dist\SigxorRouter.exe status    :: 状态 + 当前时段 + 开机自启状态
dist\SigxorRouter.exe stop
dist\SigxorRouter.exe install   :: 开启开机自启（当前用户登录启动，无需管理员）
dist\SigxorRouter.exe uninstall :: 关闭开机自启
dist\SigxorRouter.exe stats     :: 调用统计
dist\SigxorRouter.exe config    :: Claude Code / Codex 的全局配置
dist\SigxorRouter.exe web       :: 独立统计面板
dist\SigxorRouter.exe version   :: 版本号
```

Windows 下双击会启动后台代理与托盘（不加载 WebView、无控制台黑框），并按需打开 Wails 桌面面板窗口；关闭面板窗口会退出该窗口进程（WebView 随之停止），后台代理与托盘继续运行，托盘左键或再次双击 exe 均可重新打开面板（单实例）。`start` / 开机自启只启动后台代理与托盘，不创建 WebView。面板中的「退出」会同时停止后台代理与托盘。浏览器仍可访问 `http://127.0.0.1:4169/dashboard/`。图标源自 `frontend/public/favicon.svg`，改完后重新生成并构建：

```bat
go run tools/gen-tray-icon/main.go
make build
```

- **左键单击托盘**：打开桌面面板窗口
- **右键菜单**：打开面板、开关开机自启、退出
- **关闭窗口**：退出面板窗口（WebView 停止运行），后台代理与托盘继续跑
- **设置 → 基础 → 开机自启**：桌面面板与浏览器里的设置页都能直接开关

开机自启写入当前用户的注册表 `HKCU\...\Run`（登录后后台启动），不需要管理员；托盘菜单和设置页里都可以随时开关。若以前用过旧的 SYSTEM 计划任务，执行一次 `install` 会迁移并尽量删掉旧任务。

pid 文件按配置文件名区分，放在配置文件同目录的 `data\` 下（如 `config.json` → `data\sigxor-router-config.pid`）。

## 部署为 Web 服务（远程服务器）

同一个二进制也能作为纯 HTTP 服务运行，不启动 Wails 窗口与托盘，适合部署到 Linux 服务器：

```bash
.\scripts\web.ps1                                   # 生成 dist/web/sigxor-router-linux-amd64
sigxor-router-linux-amd64 serve -c config.json
```

- 面板地址：`http://<host>:4169/`（根路径 302 到 `/dashboard/`）。前端已通过 `go:embed` 打进二进制，线上不需要额外静态文件；
- 代理 API 仍是原来的 `/v1/...`、`/v1/messages` 等路径，客户端配置不变；
- 远程管理面板需要管理令牌：`--admin-token <token>` 或环境变量 `SIGXORROUTER_ADMIN_TOKEN`。设置后浏览器首次打开会显示登录页；未设置时面板数据接口仍只允许本机访问；
- `serve` 支持 `--addr 0.0.0.0:4169` 覆盖配置里的 `listen`，并支持 `SIGTERM` 优雅退出；
- 同一份配置只能运行一个实例（桌面版与 `serve` 共用 pid 文件），不同环境请用不同的 `-c`。

完整的 systemd、Nginx / Caddy 反代、HTTPS、防火墙与升级步骤见 [docs/WEB_DEPLOY.md](docs/WEB_DEPLOY.md)。

> 安全提示：`/dashboard/api/config` 会返回完整配置（含上游 API Key）。远程部署务必启用管理令牌，并只通过 HTTPS 访问。

## 调用统计

代理每次转发都会往 `stats_file` 追加一条 JSON 记录，写的是代理自己看到的信息，不解析历史日志：

```json
{"ts":"2026-10-27T11:04:21.497+08:00","provider":"minimax","window":"早高峰","protocol":"anthropic","model":"MiniMax-M3","method":"POST","path":"/v1/messages","upstream":"https://api.minimaxi.com/anthropic/v1/messages","status":200,"latency_ms":812,"bytes":12345,"input_tokens":1523,"output_tokens":218}
```

| 字段 | 含义 |
| --- | --- |
| `ts` | 请求时间 |
| `provider` | 命中的 provider |
| `window` | 命中的时段名；未命中时是"空闲"，直连指定模型时是"指定模型"，走默认模型时是"默认模型" |
| `protocol` | `anthropic` / `responses` / `chat` |
| `model` | 实际发往上游的模型名；未覆盖模型名时记录客户端传来的模型 |
| `status` | 上游返回的状态码（转发失败记 502） |
| `latency_ms` | 从收到请求到响应写完的耗时 |
| `bytes` | 写给客户端的响应体字节数 |
| `client_ip` | 客户端 IP；优先取 `X-Forwarded-For` / `X-Real-IP` |
| `key_id` / `key_name` | 命中的访问凭证；未启用凭证时为空 |
| `user_agent` | 客户端 User-Agent（截断到 160 字符） |
| `request_id` | 请求审计 ID，与运行日志的 `id=` 对应 |
| `input_tokens` | 上游返回的输入 token 数；已扣除缓存命中 |
| `output_tokens` | 上游返回的输出 token 数 |
| `cache_read_tokens` | 缓存命中 token 数（Anthropic 的 `cache_read_input_tokens`、OpenAI 的 `cached_tokens`） |
| `cache_write_tokens` | 缓存写入 token 数（Anthropic 的 `cache_creation_input_tokens`） |

token 用量来自上游响应里的 `usage` 字段：流式响应按 SSE 的 `data` 逐条解析，非流式响应解析整个响应体。上游没返回 `usage` 时这几个字段就是 0。

统计口径统一为「输入 + 输出 + 缓存读 + 缓存写」互不重叠：Anthropic 的 `input_tokens` 不含缓存；OpenAI 的 `prompt_tokens` 含缓存，解析时会扣掉缓存再落库；流式响应以 `message_delta` / `response.completed` 的终值为准，`message_start` 的估算值会被覆盖。这样不同厂商、不同协议的总量可以直接相加比较。

### 费用估算（`pricing.json`）

面板与 `stats` 命令可以按 token 用量估算调用费用。计费规则独立写在 `config.json` 同目录的 `pricing.json` 里，模型只需要在 `models.<name>.pricing` 填写规则名称：

```json
{
  "rules": [
    {
      "name": "deepseek-chat",
      "currency": "CNY",
      "unit": 1000000,
      "holidays": ["2026-10-01", "2026-10-02"],
      "windows": [
        { "start": "09:00", "end": "12:00", "days": [1, 2, 3, 4, 5] },
        { "start": "14:00", "end": "18:00", "days": [1, 2, 3, 4, 5] }
      ],
      "input": 2,
      "output": 8
    },
    {
      "name": "deepseek-chat",
      "currency": "CNY",
      "unit": 1000000,
      "input": 1,
      "output": 4
    }
  ]
}
```

```json
"models": {
  "deepseek-flash": { "provider": "deepseek", "pricing": "deepseek-chat" }
}
```

- `name` 是规则名称，模型通过 `models.<name>.pricing` 引用；同名规则可按不同时段配置多条，按顺序匹配；
- `currency` / `unit` / `holidays` 都是**规则级**配置：`unit` 是单价对应的 token 数量（默认每百万，也可填每千），`holidays` 是该规则的节假日日期（`YYYY-MM-DD`）；
- `input` / `output` / `cache_read` / `cache_write` 分别对应四类用量，按 `unit` 指定的 token 数量计价；
- `windows` 是可选的多段生效时段（本地时间 `HH:MM`），调用时间落在任意一段内即命中；不写表示全天，`end` 早于 `start` 表示跨天。`days` 限定星期（`1`=周一 … `7`=周日），空表示每天。旧版单段 `start` / `end` 仍兼容，但不能与 `windows` 同时配置；
- `holidays` 中的日期只匹配不限定时段的规则，因此工作日高峰规则会自动回落到后面的全天空闲规则；
- `cache_write` 可以省略，省略时按 `output` 单价计费，适合没有单独缓存写价格的模型；显式写 `0` 表示缓存写免费；
- 计费倍率按模型配置在 `models.<name>.multiplier`（在「上游厂商」页的模型映射里填写），在规则单价计算出的费用上整体相乘；省略或填 `1` 表示原价；
- 规则**按顺序匹配，第一条命中为准**，空闲时段规则写在前面、全天规则写在后面兜底；
- 未绑定规则或未命中任何规则的调用在面板里显示「未配置」，不会被当成免费；
- 旧版写在 `config.json` 里按 `provider` + `model` 匹配的 `pricing` 仍兼容，但面板已不再编辑它，新配置请使用 `pricing.json`；
- 计价时间取调用记录自身的时间戳，历史记录会按当时的空闲 / 高峰时段计算；价格表本身使用当前配置，调整单价后历史费用会随之变化。不同规则可以使用不同币种，面板在出现多种币种时显示「多币种」而不是直接相加。不处理阶梯价、最低消费与汇率换算。

配置也可以在面板「计费规则」页维护，模型在「上游厂商」页的模型映射里选择计费规则。

调用记录与 Token 统计全部来自 SQLite 数据库，不解析运行日志。数据库默认永久保留；`stats_retention_days` 设为正整数（模板默认 30）时按天清理明细：清理前先把明细按小时与厂商 / 模型 / 协议 / 状态 / 时段汇总进 `stats_rollups` 表（含耗时分布），再删除原始记录，面板与 CLI 的历史统计保持完整。统计查询按需流式读取原始记录与历史汇总，不会把整张记录表常驻内存。运行日志文件单独由 `log_retention_days` 控制，默认保留 7 天。

大量删除后数据库文件不会立刻变小，可先停止服务再执行 `SigxorRouter stats --compact` 重建库文件回收磁盘空间（新库默认开启增量回收）。

请求与响应内容会压缩后完整写入 `call_payloads` 表，在「最近调用」里点任意一条即可查看详情。正常请求与响应不截断；仅超过 64 MB 的异常报文会截断并标记。详情默认保留 7 天，由 `payload_retention_days` 控制，清理详情与明细不影响历史统计与 Token 用量。

> Claude Code 启动时会发 `HEAD /api/hello` 做连接预热。代理在本地直接返回 200，不转发上游、不计入调用统计，避免出现指向上游 `/api/hello` 的 404 记录。

### 面板（Vue）

统计与设置面板用 Vue 3 + Element Plus + ECharts 编写，桌面窗口与 Web 版共用同一份前端：

- 桌面版（`run`）：托盘左键 / 再次双击 exe 打开桌面窗口；浏览器访问 `/dashboard/` 只显示提示页
- Web 版（`serve`）：浏览器访问 `/dashboard/` 就是完整面板，前端随二进制内嵌，无需额外静态文件
- API 统一挂在 `/dashboard/api/*`

侧边栏菜单：

- **统计**：实时推送（有新的调用记录时自动刷新；「实时更新」关掉后只手动刷新）
  - 时间范围可选全部、今天、昨天、近 24 小时、近 7 天、近 30 天或指定日期；「今天 / 昨天」按本地自然日计算，「近 24 小时」为滚动窗口
  - 桌面窗口走 Wails 事件推送；浏览器走 `/dashboard/api/stream` 的 SSE，连不上时自动退回轮询
  - **概览**：总调用、错误率、P50 / 平均 / P95 / 最长耗时、总 token、缓存 token、响应总量；配置 `pricing` 后还会显示费用
  - **图表**：按小时分布、Token 构成、按 provider / 模型 / 协议 / 时段分布、状态码、平均耗时、失败排行等；每张图可切表格视图，按模型 / 厂商的表格包含费用列
  - **最近调用**：明细表；顶部可切时间范围与默认模型
- **最近调用**：完整调用明细，支持时间范围筛选。
- **访问凭证**：创建、复制、吊销凭证，设置有效期，并一键复制 Claude Code / Codex / curl 的 URL、模型名与 Token。
- **Claude Code / Codex**：编辑各自的全局配置、一键接入与还原。
- **上游厂商**：独立菜单管理 `providers` 与 `models` 映射（含计费规则选择）；**计费规则**：独立菜单维护 `pricing.json`；**设置**：编辑基础项与时段路由。保存后路由相关立即生效；`listen` / `log_file` / `stats_file` 需重启。写配置接口只接受本机请求，改动前留 `config.json.bak`。
- **关于**：查看版本与发布日期，以及随二进制内嵌的更新日志；版本按时间倒序展示，最新版本默认展开。

前端开发：

```bat
cd frontend
npm install
npm run dev
:: 或整应用热重载（等价于 make run）
wails dev
:: 默认开发端口 127.0.0.1:4179，可换端口：
make run DEV_LISTEN=127.0.0.1:4189
```

开发模式由 `wails dev` 自动加的 `dev` 构建标签识别，和已安装的正式版互不干扰：

- 读取项目根目录的 `config.json`（正式版读用户数据目录 `文档\FNSoftware\SigxorRouter\config.json`），不用复制配置；
- 监听 `127.0.0.1:4179`，忽略配置里的 `listen`（只改内存不写回文件），可用 `SIGXORROUTER_DEV_LISTEN` 覆盖；
- 不启用 Wails 单实例锁，也不检查/写入 pid 文件，可与正式版同时运行、`stop` 不会误杀开发实例；
- 窗口标题与托盘提示带「开发模式」后缀，便于区分；
- 不提供开机自启切换，避免把 `build/bin` 下的临时产物写进启动项；
- 统计库、日志、凭证仍沿用 `config.json` 所在目录，开发数据在项目根目录，与正式版（`文档\FNSoftware\SigxorRouter\`）分开。

代理没跑时可用独立命令起面板（同样内嵌前端，浏览器可直接打开）：

```bat
SigxorRouter web                      :: 默认 http://127.0.0.1:4168/
SigxorRouter web -addr 127.0.0.1:4170
```

### 终端统计

```bat
SigxorRouter stats                    :: 文本报告
SigxorRouter stats --since 24h        ;; 只看近 24 小时
SigxorRouter stats --json             ;; 输出 JSON，方便脚本处理
SigxorRouter stats --top 5            ;; 每个维度只显示前 5 项
SigxorRouter stats --clear            ;; 清空调用记录与历史汇总
SigxorRouter stats --compact          ;; 停服后重建库文件，回收已删除数据占用的磁盘
```

`--since` 支持 `2006-01-02`（从该日起）、`24h` / `7d`（滚动窗口）以及 `today` / `yesterday`（自然日）。终端与面板用的是同一套聚合逻辑，数字一致。配置了 `pricing` 时，报告末尾与各维度会附带费用。

## 配置管理

`config` 子命令可以查看和修改 Claude Code 与 Codex 的全局配置：

```bat
SigxorRouter config claude show                             :: 打印 ~/.claude/settings.json
SigxorRouter config claude get env.ANTHROPIC_BASE_URL
SigxorRouter config claude set env.ANTHROPIC_MODEL deepseek-flash
SigxorRouter config claude unset model
SigxorRouter config claude path                              ;; 打印文件路径

SigxorRouter config codex show                              :: 打印 ~/.codex/config.toml
SigxorRouter config codex get model_providers.sigxor-router.base_url
SigxorRouter config codex set model_provider sigxor-router
SigxorRouter config codex set model_providers.sigxor-router.base_url http://127.0.0.1:4169/v1
SigxorRouter config codex unset model_providers.ark
SigxorRouter config codex path
```

键路径用点号分隔：`env.ANTHROPIC_BASE_URL`、`permissions.defaultMode`、`model_providers.sigxor-router.base_url`。

值的写法：

| 场景 | 写法 | 说明 |
| --- | --- | --- |
| Claude Code | 默认 | 值按 JSON 字符串写入并转义 |
| Claude Code | `--json` | 值本身是 JSON 原文（数字、布尔、对象、数组） |
| Claude Code | `--raw` | 值原样写入 |
| Codex | 默认 | 值按 TOML 基本字符串写入并转义 |
| Codex | `--int` / `--bool` | 指定数值类型 |
| Codex | `--raw` | 值原样写入 |

不指定类型时，Codex 会沿用该键原来的类型（整数键不会被写成字符串）。

写入规则：

- 改之前先备份成 `<文件>.bak-<时间戳>`，与手工备份的习惯一致
- 写回用"临时文件 + rename"，不会写到一半损坏原文件
- Claude Code 的 JSON 保持原有字段顺序，不会被重新排列
- Codex 的 TOML 保持原有注释与行序，只改目标行
- `unset` 时如果整条路径是一个已存在的段，就删掉整段（段上方的注释会保留）

用 `--file <路径>` 可以操作别的文件，方便先在副本上试：

```bat
SigxorRouter config codex set --file D:\tmp\config.toml model_provider sigxor-router
```

## 使用限制

- 不做协议翻译：Provider 必须有对应协议的端点。
- Claude Code 的 `/v1/messages/count_tokens` 也会透传；如果上游不支持，会像直连时一样返回上游错误。
- 默认只监听 `127.0.0.1`；对外开放时建议放在 HTTPS 反向代理后。创建访问凭证后，模型调用需携带 `Authorization: Bearer` 或 `x-api-key`（详见「访问凭证」），Web 管理面板另有独立的管理令牌。
- token 用量取自上游返回的 `usage` 字段。上游不返回 `usage`、或者返回结构不在识别范围内时，这部分统计为 0；统计也不含上游的计费信息。
- 统计口径按「输入 + 输出 + 缓存读 + 缓存写」统一，Anthropic 与 OpenAI 的缓存重复部分会被扣除；流式响应以最终帧为准。
- 运行中改 `config.json`（含 `default_model`、API Key、providers 等）会热生效；`listen` / `log_file` / `stats_file` 改完要重启代理才生效。

## 安全

`config.json` 含多个 API Key，已被 `.gitignore` 忽略。不要提交或外发。

`config claude` / `config codex` 会修改 `~/.claude/settings.json` 和 `~/.codex/config.toml`。改之前会自动备份成 `.bak-<时间戳>`，但仍建议先看一眼要写的值。

面板的写接口（切换模型、保存配置、管理凭证等）会改写配置文件，默认只接受本机请求，来源不是回环地址会返回 403。Web 部署时通过 `serve --admin-token`（或环境变量 `SIGXORROUTER_ADMIN_TOKEN`）启用管理令牌，校验通过后远程即可管理；务必同时启用 HTTPS，并保持 `config.json` 与凭证文件权限为 `600`。

## 版本与发布

版本号遵循 `vX.Y.Z`，由 git tag 驱动，构建时通过 `-ldflags -X main.version` 注入，`SigxorRouter version` 可查看当前版本。

发布步骤：

1. 更新 `CHANGELOG.md` 并提交改动
2. 打 tag 并推送：

```bat
git tag -a v0.1.0 -m "发布 v0.1.0"
git push origin main
git push origin v0.1.0
```

3. 本地构建发布包：

```bat
.\scripts\dist.ps1
```

`.\scripts\dist.ps1` 会先构建前端，再交叉编译 windows/amd64、linux/amd64、darwin/amd64、darwin/arm64，并把 `CONFIGURATION.md` 与 `NOTICE` 一并放进 `dist\`。产物由本地自行打包分发，需要校验和时自行生成 `SHA256SUMS.txt`。

发布包不含 `config.json`，首次运行用 `SigxorRouter gen-config` 生成配置。Claude Code / Codex 的接入在面板侧边栏里完成，不再附带独立启动脚本。

## 开发与测试

```bat
go vet ./...
go test ./...
.\scripts\sync-frontend.ps1
make build
```

本地开发桌面壳也可用：

```bat
make run      :: 等价于 wails dev，开发模式见上文说明
```

`make build` / `.\scripts\dist.ps1` / `.\scripts\web.ps1` 不带 `dev` 标签，行为与正式版完全一致；`go vet` / `go test` 默认也按正式构建编译，dev 专属代码见 `internal/devmode`（`go test -tags dev ./internal/devmode`）。

单元测试覆盖：时间窗口/跨天、按模型名直连与 auto 回退、全局默认模型的选路与配置校验、三种协议的路径识别与映射、provider 级与端点级配置回退、鉴权头替换、model 覆盖、缺失协议端点的错误结构、token 用量的解析（流式与非流式）与聚合、调用记录的读写与聚合、统计面板的页面与接口、面板的模型列表与切换接口、全量配置读写与非法配置还原、根路径/旧前缀跳转、配置热加载、保序 JSON 编辑、TOML 段的增删改。

流式响应有专门的回归用例：统计用的 `ResponseWriter` 包装器必须实现 `Flush()`，否则 `ReverseProxy` 的 `FlushInterval: -1` 失效，SSE 会被缓冲到结束才吐出。

## 许可证

本项目采用 [Apache License 2.0](LICENSE) 许可，随包附带 [NOTICE](NOTICE)。版权归属 pengcunfu，第三方依赖的许可证见各依赖项目。

