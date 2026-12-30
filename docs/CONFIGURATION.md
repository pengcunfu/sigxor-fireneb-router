# SigxorRouter 配置文档

本文档面向部署与日常维护，说明 `config.json` 的每个字段、选路规则、协议与路径映射、日志与统计存储、客户端接入以及常见排错。示例中的 API Key 全部是占位符。

> 安全提示：真实的 `config.json` 含 API Key，已被 `.gitignore` 忽略。不要把配置文件、`dist\` 目录或日志外发。

---

## 1. 文件与目录约定

| 文件 | 默认位置 | 说明 |
| --- | --- | --- |
| `config.json` | 用户数据目录 `文档\FNSoftware\SigxorRouter\` | 主配置；可用 `-c/--config` 指定其他路径 |
| `CONFIGURATION.md` / `NOTICE` | 可执行文件同目录 | 配置说明与版权声明文件，随构建产物一起分发 |
| `data\` | 配置文件同目录 | 运行数据目录，存放统计数据库与 pid 文件 |
| `sigxor-router-<配置名>.pid` | `data\` 目录 | 后台进程 pid，例如 `config.json` → `data/sigxor-router-config.pid` |
| `logs\` | 配置文件同目录 | 运行日志，按天切分，见第 8 节 |
| 调用统计 | `stats_file` 指定 | 默认 SQLite 数据库 `data\sigxor-router-stats.db`（改名前的 `fireneb-router-stats.db` 只读导入） |
| `keys.json` | 配置文件同目录 | 访问凭证，独立于 `config.json`；旧版 `fireneb-router-<配置名>-keys.json` 会只读导入为 `keys.json` |
| `pricing.json` | 配置文件同目录 | 计费规则，在面板「计费规则」页维护 |
| `config.json.bak` | 配置文件同目录 | 面板保存配置或切换默认模型前的滚动备份（只留一份） |
| `agent-backup\` | 配置文件同目录 | 客户端一键接入前的配置快照 |

用户数据目录遵循 DATA-01「数据与可执行文件分离」：Windows 为 `文档\FNSoftware\SigxorRouter\`（跟随用户的文档目录重定向，例如 `D:\Data\Documents\FNSoftware\SigxorRouter\`），Linux 为 `~/Documents/FNSoftware/SigxorRouter/`。环境变量 `SIGXORROUTER_HOME` 可覆盖数据目录，供开发调试与独立实例使用；安装目录只放可执行文件与随程序分发的静态资源。旧版放在可执行文件同目录的 `config.json`、`pricing.json`、`keys.json`、`data\` 与 `logs\` 会在首次访问时只读导入到数据目录，不修改、不删除旧文件。

配置文件里的 `log_file` 如果是相对路径，**按配置文件所在目录解析**；`stats_file` 如果是相对路径，**按配置文件同目录的 `data` 目录解析**（默认配置位于 `文档\FNSoftware\SigxorRouter\`，因此 `data` 也在数据目录下），都不是按当前工作目录解析。升级前放在配置文件同目录的统计库（含 `-wal` / `-shm` 伴生文件）与改名前的 `fireneb-router-stats.db` 会在首次加载配置时只读导入 `data\sigxor-router-stats.db`，不修改、不删除旧文件。

开发模式（`wails dev` / `make run`）与正式版并存：读项目根目录的 `config.json`，监听 `127.0.0.1:4179`（忽略配置里的 `listen`，不写回文件；可用 `SIGXORROUTER_DEV_LISTEN` 覆盖），不做单实例限制、不读写 pid 文件、不提供开机自启切换。`make build` / `.\scripts\dist.ps1` / `.\scripts\web.ps1` 不带 `dev` 标签，行为与正式版一致。

首次部署先生成模板（写入用户数据目录 `文档\FNSoftware\SigxorRouter\config.json`）：

```bat
SigxorRouter gen-config
```

`gen-config` 不会覆盖已经存在的 `config.json`。生成后至少替换 3 个占位 Key：DeepSeek 官方 Key、火山 Ark Key（可选）、MiniMax 订阅 Key。

### 1.1 一份完整示例

```json
{
  "listen": "127.0.0.1:4169",
  "log_file": "logs/sigxor-router.log",
  "stats_file": "sigxor-router-stats.db",
  "default_provider": "deepseek",
  "default_model": "",
  "require_key": true,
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
      "context_length": 128000,
      "protocols": {
        "chat": {
          "base_url": "https://api.deepseek.com"
        },
        "anthropic": {
          "base_url": "https://api.deepseek.com/anthropic"
        },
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
      "context_length": 1000000,
      "protocols": {
        "chat": {
          "base_url": "https://api.minimaxi.com/v1"
        },
        "anthropic": {
          "base_url": "https://api.minimaxi.com/anthropic"
        },
        "responses": {
          "base_url": "https://api.minimax.cn/v1"
        }
      }
    }
  },
  "windows": [
    { "name": "早高峰", "start": "09:00", "end": "12:00", "provider": "minimax" },
    { "name": "晚高峰", "start": "14:00", "end": "18:00", "provider": "minimax" }
  ]
}
```

> 计费规则独立保存在同目录的 `pricing.json`，见 8.3。

不需要 Codex 走 DeepSeek、也没有火山 Ark Key 时，直接删掉 `deepseek.protocols.responses`。此时 Codex 在空闲时段会收到明确的 502，而不会静默走错上游。

---

## 2. 顶层字段

| 字段 | 类型 | 必填 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `listen` | string | 否 | `127.0.0.1:4169` | 代理监听地址。改端口只改这里；改完需重启进程 |
| `log_file` | string | 否 | `logs/sigxor-router.log` | 运行日志基名；相对路径按配置文件目录解析。改完需重启 |
| `stats_file` | string | 否 | `sigxor-router-stats.db` | 调用统计存储路径，相对路径按配置文件同目录的 `data` 目录解析；以 `.jsonl` 结尾时自动迁移到同名 `.db`。改完需重启 |
| `default_provider` | string | **是** | 无 | 未命中任何时段时使用的 provider，必须存在于 `providers` |
| `default_model` | string | 否 | 空 | 全局默认模型：客户端没指定可识别模型时直连它，留空则按时段路由 |
| `require_key` | bool | 否 | `true` | 是否强制校验访问凭证。省略视为开启；设为 `false` 后即使已创建凭证也直接放行，写入后立即生效 |
| `log_retention_days` | int | 否 | `7` | **运行日志文件**的保留天数（含当天）；`-1` 表示永久保留。启动时与跨天自动清理 |
| `stats_retention_days` | int | 否 | `0` | **调用记录明细（SQLite）**的保留天数；`0` 或 `-1` 表示永久保留（模板生成的新配置默认 `30`）。超过保留期的明细会先按小时汇总进 `stats_rollups` 表再删除，历史统计仍完整保留。与运行日志分开配置 |
| `payload_retention_days` | int | 否 | `7` | **请求 / 响应内容**的保留天数；`-1` 表示永久保留。只清理详情，不影响调用统计与 Token 用量 |
| `auto_model` | string | 否 | `auto` | 除内置 `auto` 外的自动路由别名 |
| `models` | object | 否 | 空 | 客户端模型名到 provider 的直连映射 |
| `providers` | object | **是** | 无 | 至少一个 provider |
| `windows` | array | 否 | 空 | 时段路由规则 |
| `pricing.json` | object | 否 | 空 | 与 `config.json` 同目录的独立计费规则文件，见 8.3；不配置时面板与 `stats` 不显示费用 |

校验在启动和每次配置重载时执行。任何一条不满足都会拒绝配置并给出中文错误，例如：

- `providers` 不能为空
- `default_provider` 不在 `providers` 中
- `models.<名称>` 引用了不存在的 provider
- `default_model` 不在 `models` 中
- 时段引用了不存在的 provider，或时间不是 `HH:MM`
- `context_length` 超出 `1024` ~ `10000000`（0 表示未配置）
- `pricing.json` 中单价为负、`unit` 为负、时段未成对配置或格式无效、`windows` 与旧版 `start` / `end` 混用、`days` 不在 1-7、`holidays` 日期格式无效，或规则名称与时段组合重复（旧版规则按厂商、模型与时段判重）

---

## 3. providers 与协议端点

SigxorRouter 做**协议透传**，不做协议翻译。每个 provider 最多可以配置三种上游协议端点：

| 协议键 | 用途 | 典型客户端 |
| --- | --- | --- |
| `anthropic` | Anthropic Messages | Claude Code |
| `responses` | OpenAI Responses | Codex 0.146+ |
| `chat` | OpenAI Chat Completions | 其他 OpenAI 兼容客户端 |

### 3.1 Provider 字段

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `api_key` | string | provider 默认 Key；端点可用自己的 `api_key` 覆盖 |
| `model` | string | provider 默认模型；端点可覆盖 |
| `override_model` | bool | 是否用配置模型覆盖客户端传来的 `model`；端点可覆盖 |
| `auth_header` | string | `bearer`（默认）/ `x-api-key` / `both`；端点可覆盖 |
| `context_length` | int | 厂商上下文窗口（tokens），用于会话窗口声明，不参与请求转发 |
| `protocols` | object | 协议端点表，键只能是 `chat` / `anthropic` / `responses` |

### 3.2 端点字段

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `base_url` | string | **是** | 上游基地址，只支持 `http` / `https` |
| `api_key` | string | 否 | 覆盖 provider 级 Key |
| `model` | string | 否 | 覆盖 provider 级模型 |
| `override_model` | bool | 否 | 覆盖 provider 级开关 |
| `auth_header` | string | 否 | 覆盖 provider 级鉴权头写法 |

### 3.3 回退优先级

端点字段留空时依次回退：

1. 端点自身的值；
2. provider 级的值；
3. 内置默认值（`auth_header=bearer`）。

`base_url` 也遵循该顺序：端点没写时回退 provider 级 `base_url`（旧版扁平字段），两者都为空则配置校验失败。新配置建议把 `base_url` 直接写在每个协议端点里。

`override_model` 的判定顺序：

1. 端点显式写了 `override_model`；
2. 否则用 provider 级；
3. 都没写时，**端点 `model` 非空就默认 `true`**。

如果最终 `override_model=true` 但模型名为空，配置校验会直接报错。

### 3.4 鉴权头

代理在转发前会先删除客户端带来的 `Authorization` 和 `x-api-key`，再写入当前端点的真实 Key：

| `auth_header` | 实际写入 |
| --- | --- |
| `bearer`（默认） | `Authorization: Bearer <api_key>` |
| `x-api-key` | `x-api-key: <api_key>` |
| `both` | 两个都写 |

所以 Claude Code / Codex 里填的 `sigxor-router-local` 只是占位，不会泄漏到上游。端点没有配置任何 Key 时不会写入鉴权头，上游通常会返回 401。

### 3.5 旧版扁平配置兼容

如果 provider 没有 `protocols`，但写了顶层 `base_url/api_key/model/override_model/auth_header`，加载时会自动归一化为 `protocols.chat`。新配置建议直接使用 `protocols`。

### 3.6 各家端点参考

| Provider | 协议 | base_url | 说明 |
| --- | --- | --- | --- |
| DeepSeek | `anthropic` | `https://api.deepseek.com/anthropic` | 官方 Anthropic 兼容入口 |
| DeepSeek | `chat` | `https://api.deepseek.com` | OpenAI Chat 兼容 |
| DeepSeek | `responses` | `https://ark.cn-beijing.volces.com/api/coding/v3` | 火山 Ark，需 Ark Key 与对应模型名 |
| MiniMax | `anthropic` | `https://api.minimaxi.com/anthropic` | 国内区可尝试 `https://api.minimax.cn/anthropic` |
| MiniMax | `chat` | `https://api.minimaxi.com/v1` | |
| MiniMax | `responses` | `https://api.minimax.cn/v1` | Codex 使用 |

端点与模型名会随厂商调整，请以你账号的实际控制台为准。

---

## 4. 客户端协议识别与路径映射

### 4.1 客户端填写方式

| 客户端 | 填写的 base URL | 实际请求 | 使用的端点 |
| --- | --- | --- | --- |
| Claude Code | `http://127.0.0.1:4169` | `/v1/messages` | `anthropic` |
| Codex | `http://127.0.0.1:4169/v1` | `/v1/responses` | `responses` |
| 其他 OpenAI 客户端 | `http://127.0.0.1:4169/v1` | `/v1/chat/completions` | `chat` |

端口以 `listen` 为准，默认 `127.0.0.1:4169`。

### 4.2 协议识别顺序

1. 路径以 `/v1/messages` 或 `/messages` 开头 → `anthropic`；
2. 路径以 `/v1/responses` 或 `/responses` 开头 → `responses`；
3. 请求带 `anthropic-version` 或 `anthropic-beta` 头 → `anthropic`；
4. 其余 → `chat`。

某个 provider 没有配置对应协议的端点时，代理会返回 502，并在错误体里说明缺少哪个端点，不会回退到其他协议。

### 4.3 路径拼接规则

**Anthropic**：保留客户端完整路径，并对 `base_url` 与 `/v1` 去重。

| 端点 `base_url` | 客户端路径 | 上游路径 |
| --- | --- | --- |
| `https://api.deepseek.com/anthropic` | `/v1/messages` | `/anthropic/v1/messages` |
| `https://host/anthropic/v1` | `/v1/messages` | `/anthropic/v1/messages` |
| `https://host` | `/v1/messages` | `/v1/messages` |
| 任意 | `/messages` | 先补成 `/v1/messages` 再拼接 |

**Chat / Responses**：先去掉客户端路径的 `/v1` 前缀，再拼到 `base_url` 后。

| 端点 `base_url` | 客户端路径 | 上游路径 |
| --- | --- | --- |
| `https://api.minimaxi.com/v1` | `/v1/chat/completions` | `/v1/chat/completions` |
| `https://api.minimax.cn/v1` | `/v1/responses` | `/v1/responses` |
| `https://ark.cn-beijing.volces.com/api/coding/v3` | `/v1/responses` | `/api/coding/v3/responses` |
| `https://host`（无路径） | `/v1/chat/completions` | `/v1/chat/completions` |

query 参数（例如 Claude Code 的 `?beta=true`）原样保留。流式响应（SSE）会立即刷新，不做缓冲。

---

## 5. 选路规则

### 5.1 决策表

客户端请求体顶层的 `model` 参与选路：

| 客户端 `model` | 配置了 `default_model` | 没配置 `default_model` |
| --- | --- | --- |
| `auto` / 空 / `auto_model` 别名 | 直连 `default_model` | 按时段自动路由 |
| 命中 `models` 的名字（不区分大小写） | 直连该名字对应的 provider | 同左 |
| 未在 `models` 中配置的名字 | 直连 `default_model`，日志提示模型未配置 | 按 `auto` 处理并日志提示 |

要点：

- `auto` 始终是自动路由保留名；`auto_model` 可以再指定一个别名。
- `auto`、`auto_model` 都不能作为 `models` 的键，模型名也不能与它们同名（不区分大小写）。
- `models` 内的键不能重名（不区分大小写）。
- 直连模型时忽略时段；按时段路由时才看 `windows`。

### 5.2 `models` 的两种写法

```json
"models": {
  "deepseek-flash": "deepseek",
  "deepseek-pro": { "provider": "deepseek", "model": "deepseek-pro-0901" },
  "minimax-m3": { "provider": "minimax", "context_length": 1000000 }
}
```

| 字段 | 说明 |
| --- | --- |
| `provider` | 必填，必须存在于 `providers` |
| `model` | 可选，直连时优先用它作为上游模型名 |
| `context_length` | 可选，客户端直连该模型时声明的窗口；留空继承 provider |
| `multiplier` | 可选，该模型的计费倍率（如 `0.8` 表示 8 折）；省略或填 `1` 表示原价 |

### 5.3 发往上游的最终模型名

**直连模型**（客户端指定或 `default_model`）按以下顺序解析：

1. `models.<名称>.model`
2. 该协议端点的 `model`
3. 客户端原始 `model`（走 `default_model` 时用配置里的模型名，不会把 `auto` 发给上游）

**按时段自动路由**：

- 端点或 provider 的 `override_model=true` → 使用配置的 `model`；
- 显式 `override_model=false` → 透传客户端 `model`；
- 端点 `model` 为空且未开启覆盖 → 透传。

模型改写只处理 JSON 请求体顶层的 `model` 字段；非 JSON 请求原样透传。

### 5.4 时段 `windows`

```json
"windows": [
  { "name": "早高峰", "start": "09:00", "end": "12:00", "provider": "minimax" },
  { "name": "夜班",   "start": "22:00", "end": "06:00", "provider": "deepseek" }
]
```

| 字段 | 说明 |
| --- | --- |
| `name` | 时段显示名，写入统计与日志；可省略 |
| `start` / `end` | `HH:MM`，`HH` 00–24，`MM` 00–59；`24:00` 仅可写作 `24:00` |
| `provider` | 命中时使用的 provider，必须存在 |

规则：

- 区间为**左闭右开** `[start, end)`，即 `09:00` 属于早高峰，`12:00` 不属于。
- `end < start` 表示跨天，例如 `22:00`–`06:00`。
- `start == end` 视为配置错误。
- 多个时段重叠时，**按数组顺序取第一个命中的**。
- 未命中任何时段时使用 `default_provider`。

`SigxorRouter status` 会显示当前时段；统计里未命中记为「空闲」。

### 5.5 上下文窗口 `context_length`

只影响客户端侧的窗口判断，不影响代理转发：

- provider 级 `context_length`：按时段自动路由时使用；
- `models.<名称>.context_length`：客户端显式指定该模型时覆盖 provider 值；
- 取值范围 0 或 `1024`–`10000000`，0 表示未配置；
- Claude Code 一键接入时，`CLAUDE_CODE_MAX_CONTEXT_TOKENS` 的取值规则：
  - 配了 `default_model`：用该模型的窗口（映射级优先，其次厂商级）；
  - 没配 `default_model`：取 `default_provider` 与所有时段 provider 中的**最小非零值**；
  - 都没有配置时不写入该变量，沿用 Claude Code 默认估算。
- Codex 的 `models.json` 会同步该窗口；完全没配置时使用 200000 兜底。

修改上下文长度后，重新点一次「一键接入」即可同步到客户端。

### 5.6 模型列表接口

客户端（如 Cherry Studio、LobeChat）接入时通常先请求 `GET /v1/models` 拉取可选模型。SigxorRouter 不把这个请求透传给上游，而是直接返回本机配置里支持的模型：

- 列表 = 内置 `auto` + `auto_model` 别名 + `models` 的全部键（去重，`auto` 排在最前，其余按名称排序）；
- 请求带 `anthropic-version` / `anthropic-beta` 头时返回 Anthropic 格式（`data[].type` 为 `model`），默认返回全部，支持 `limit` / `after_id` / `before_id` 游标分页；
- 其他请求返回 OpenAI 格式（`{"object":"list","data":[{"id":...}]}`），`owned_by` 为对应的 provider，配置了 `context_length` 的模型会一并返回该字段；
- 支持 `GET /v1/models/{名称}` 查询单个模型，名称不区分大小写；未配置的名字返回 404。

这样客户端看到的模型名与代理实际支持的名字一致，选中后能正确选路，不会再出现「列表里有某模型、调用却回退到 auto」的情况。上游自己的模型表不会透传。

---

## 6. 热加载、保存与校验

### 6.1 哪些改动不用重启

代理每个请求都会检查 `config.json` 的修改时间，发现变化后自动重新读取：

| 字段 | 是否需要重启 |
| --- | --- |
| `providers`、`models`、`windows`、`default_model`、`default_provider`、`auto_model` | 否，下一次请求生效 |
| `listen` | **是** |
| `log_file` | **是** |
| `stats_file` | **是** |

手工编辑配置文件同样会热加载。如果新配置校验失败，代理继续使用上一份可用配置，并在日志里留下读取失败信息。

### 6.2 面板保存

桌面面板「设置」页保存配置时：

- 写入前备份为 `config.json.bak`；
- 规范化缩进后原子写入；
- 写入后立即校验，失败则还原旧文件并返回错误；
- 路由相关字段立即生效；`listen / log_file / stats_file` 会在响应里标记为需要重启。

面板顶部「默认模型」切换只改写 `default_model` 一个键，其余字段保持原样。写接口只接受本机回环请求，非本机请求返回 403。

### 6.3 备份与恢复

- `config.json.bak` 是面板保存/切换模型前的上一版配置；
- `SigxorRouter config claude|codex` 修改客户端配置前会生成 `.bak-<时间戳>`；
- 客户端一键接入另有快照机制，可在面板里点「还原」；快照存放在用户「文档」目录下的 `FNSoftware\SigxorRouter\agent-backup`（旧版 `文档\SigxorRouter\agent-backup`、`文档\FirenebRouter\agent-backup` 与用户主目录 `.fireneb-router` 的快照会在首次访问时只读导入，不修改、不删除旧目录）。

---

## 7. 运行模式与命令

```bat
dist\SigxorRouter.exe            :: 双击：桌面面板 + 托盘 + 本地代理（单实例）
dist\SigxorRouter.exe run        :: 终端前台运行，保留控制台日志
dist\SigxorRouter.exe start      :: 后台启动（无窗口）
dist\SigxorRouter.exe stop
dist\SigxorRouter.exe status     :: 状态、当前时段、开机自启状态
dist\SigxorRouter.exe install    :: 开启开机自启（HKCU Run，无需管理员）
dist\SigxorRouter.exe uninstall
dist\SigxorRouter.exe gen-config :: 生成配置模板（不覆盖已有文件）
dist\SigxorRouter.exe stats      :: 终端统计
dist\SigxorRouter.exe config     :: 查看/修改 Claude Code、Codex 全局配置
dist\SigxorRouter.exe web        :: 代理未运行时单独起统计面板
dist\SigxorRouter.exe version
```

通用选项：

```bat
dist\SigxorRouter.exe -c D:\path\to\config.json status
dist\SigxorRouter.exe status --config D:\path\to\config.json
```

`-c/--config` 可以放在命令前后。pid 文件按配置文件名区分并放在配置文件同目录的 `data\` 下，同一目录可以并存多份配置，但 `listen` 端口不能冲突。

### 7.1 统计命令

```bat
SigxorRouter stats --since 24h
SigxorRouter stats --since 2026-11-01 --top 5
SigxorRouter stats --json
SigxorRouter stats --clear
SigxorRouter stats --compact
SigxorRouter stats --file D:\tmp\other.db
```

`--since` 支持 `YYYY-MM-DD`（从该日起）、`24h` / `7d`（滚动窗口）以及 `today` / `yesterday`（按本地自然日，后者只统计昨天 00:00 到 24:00）。`--clear` 清空调用统计与历史汇总，不删运行日志。`--compact` 需要先停止服务，等价于 `VACUUM`，用于回收已删除数据占用的磁盘空间。

### 7.2 客户端配置命令

```bat
SigxorRouter config claude show
SigxorRouter config claude get env.ANTHROPIC_BASE_URL
SigxorRouter config claude set env.ANTHROPIC_MODEL deepseek-flash
SigxorRouter config claude unset model
SigxorRouter config claude path

SigxorRouter config codex show
SigxorRouter config codex get model_providers.sigxor-router.base_url
SigxorRouter config codex set model_provider sigxor-router
SigxorRouter config codex set model_providers.sigxor-router.base_url http://127.0.0.1:4169/v1
SigxorRouter config codex unset model_providers.ark
SigxorRouter config codex path
```

键路径用点号分隔。值类型选项：

| 目标 | 选项 | 含义 |
| --- | --- | --- |
| `claude` | 默认 | 按 JSON 字符串写入并转义 |
| `claude` | `--json` | 值本身是 JSON 原文（数字、布尔、对象、数组） |
| `claude` | `--raw` | 原样写入 |
| `codex` | 默认 | 按 TOML 基本字符串写入并转义 |
| `codex` | `--int` / `--bool` | 指定数值类型 |
| `codex` | `--raw` | 原样写入 |

不指定类型时，Codex 会沿用该键原来的类型。`--file <路径>` 可以操作副本文件，方便预演。

写入采用「备份 + 临时文件 + rename」，Claude 的 JSON 保持字段顺序，Codex 的 TOML 保留注释与行序。

---

## 8. 日志与调用统计

### 8.1 运行日志

`log_file` 是日志基名，实际文件按天切分：

```text
logs/sigxor-router.log  →  logs/sigxor-router.2026-12-02.log
```

- 前台 `run`：同时输出到控制台和文件；
- 后台 `start` / 开机自启 / 托盘：只写文件；
- 跨天自动切换到新文件；
- 默认只保留 **7 天**（今天 + 前 6 天），启动时与每次跨天自动清理过期文件；`log_retention_days` 可改，`-1` 表示永久保留；
- 日志内容包含启动信息、每个请求命中的 provider/时段/协议/上游路径、以及转发错误。

每个进入代理的请求还会写一行可审计的完成日志，字段稳定为 `key=value`，便于检索和接入日志系统：

```text
2026-12-11 16:49:05 审计 id=7f3a9c21 client=127.0.0.1 key_id=key_xxx key_name="本机接入（自动创建）" method=POST path=/v1/messages proto=anthropic provider=dzapi window=默认模型 model=deepseek-flash upstream=https://dzapi.com/v1/messages status=200 latency=1832ms bytes=2048 tokens=1523/218 cache=0/0 ua="claude-cli/1.0.0"
```

- `client` 优先取 `X-Forwarded-For` / `X-Real-IP`，直连时与 `peer` 相同；反向代理后面会同时记录 `peer`；
- `key_id` / `key_name` 是命中的访问凭证，不记录 Token 明文；
- `tokens` 是输入/输出，`cache` 是缓存读/写；`reason` 只在凭证校验失败时出现；
- 请求体、响应体与密钥都不写入日志。

### 8.2 调用统计

`stats_file` 默认是 **SQLite** 数据库（`data\sigxor-router-stats.db`，WAL 模式）。相对路径落在配置文件同目录的 `data` 目录下；旧版放在配置文件同目录的统计库与改名前的 `fireneb-router-stats.db` 会在首次加载配置时只读导入 `data\sigxor-router-stats.db`。配置若仍写成 `*.jsonl`，会自动改用同名 `.db`，并在首次打开时把旧 JSONL 一次性迁移进去（仅当新库为空时迁移）。

调用记录默认**永久保留**，与运行日志分开配置：`stats_retention_days` 为 `0` 或 `-1` 时永久保留，正整数时只保留最近 N 天明细（启动时清理一次，之后每天首次写入时再清理；模板生成的新配置默认 30）。清理前会先把过期明细按小时与厂商 / 模型 / 协议 / 状态 / 时段汇总进 `stats_rollups` 表（含每条耗时的压缩分布），再删除原始记录，因此面板与 CLI 的历史统计（含中位数 / P95 耗时与费用）不会丢失。统计与 Token 用量全部来自这个数据库，不解析运行日志，查询时按需流式读取，不把全表常驻内存。

大量明细或详情被清理后，SQLite 文件不会立即缩小；可先停止服务再执行 `SigxorRouter stats --compact` 重建库文件回收磁盘。新库默认开启增量回收（`auto_vacuum=INCREMENTAL`）。

请求与响应内容压缩存放在 `call_payloads` 表，通过 `payload_retention_days` 单独控制（默认 7 天，`-1` 永久）。面板「最近调用」点开单条可查看完整内容；正常请求 / 响应不截断，只有超过 64 MB 的异常报文才会截断并标记。清理详情不会删除调用记录，也不影响历史统计与 Token 统计。

每条转发记录包含：

| 字段 | 含义 |
| --- | --- |
| `ts` | 请求时间 |
| `provider` | 命中的 provider |
| `window` | 时段名；未命中为「空闲」，直连模型为「指定模型」，走默认模型为「默认模型」 |
| `protocol` | `anthropic` / `responses` / `chat` |
| `model` | 实际发往上游的模型名；未覆盖模型名时记录客户端传来的模型 |
| `method` / `path` | 客户端请求方法与原始路径 |
| `upstream` | 实际上游 URL |
| `status` | 上游状态码；转发失败记 502；2xx/3xx 计为成功 |
| `latency_ms` | 从收到请求到响应写完的耗时 |
| `bytes` | 写给客户端的响应体字节数 |
| `client_ip` | 客户端 IP；优先取 `X-Forwarded-For` / `X-Real-IP` |
| `key_id` / `key_name` | 命中的访问凭证 ID 与名称；未启用凭证时为空 |
| `user_agent` | 客户端 User-Agent（截断到 160 字符） |
| `request_id` | 本次请求的审计 ID，与运行日志里的 `id=` 对应 |
| `input_tokens` / `output_tokens` | 上游 `usage` 返回的 token 数；`input_tokens` 为**未命中缓存**的输入 |
| `cache_read_tokens` | Anthropic `cache_read_input_tokens` / OpenAI `cached_tokens` |
| `cache_write_tokens` | Anthropic `cache_creation_input_tokens` |

token 用量来自上游响应：流式响应逐条解析 SSE `data`，非流式解析整个响应体。上游不返回 `usage` 时这几个字段为 0。

统计口径统一为「输入 + 输出 + 缓存读 + 缓存写」互不重叠：

- **Anthropic** 的 `input_tokens` 本身不含缓存，缓存记在 `cache_read_input_tokens` / `cache_creation_input_tokens`；
- **OpenAI** 的 `prompt_tokens` / `input_tokens` 已包含缓存命中，解析时会从 `input_tokens` 扣掉缓存，避免重复计数；
- **流式响应**以 `message_delta` / `response.completed` 的终值为准，`message_start` 的估算值会被覆盖，防止缓存被算两遍；
- 面板的「消耗 Token」= 输入 + 输出 + 缓存读 + 缓存写，与上表字段相加一致。

### 8.3 费用估算（`pricing.json`）

计费规则独立保存在与 `config.json` 同目录的 `pricing.json`，模型只需要在 `models.<name>.pricing` 填写规则名称：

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
      "output": 8,
      "cache_read": 0.04
    },
    {
      "name": "deepseek-chat",
      "currency": "CNY",
      "unit": 1000000,
      "input": 1,
      "output": 4,
      "cache_read": 0.02
    }
  ]
}
```

```json
"models": {
  "deepseek-flash": { "provider": "deepseek", "pricing": "deepseek-chat" }
}
```

| 字段 | 说明 |
| --- | --- |
| `rules[].name` | 规则名称，模型通过 `models.<name>.pricing` 引用；名称不区分大小写 |
| `rules[].currency` | 该规则的币种，默认 `CNY`；不同规则可以使用不同币种 |
| `rules[].unit` | 该规则的计价单位：单价对应的 token 数量，默认 `1000000`（每百万 token）；填 `1000` 即按每千 token 计价 |
| `rules[].holidays` | 该规则的节假日日期数组（`YYYY-MM-DD`）。这些日期只匹配不限定时段的规则，工作日高峰规则会自动回落到后面的全天规则；写 `[]` 表示该规则没有节假日 |
| `rules[].windows` | 可选的多段生效时段数组，每项为 `{ "start": "HH:MM", "end": "HH:MM", "days": [1,2,3,4,5] }`（本地时间）；`days` 为 `1`=周一 … `7`=周日，省略表示每天；空数组表示全天，`end` 早于 `start` 表示跨天 |
| `rules[].start` / `rules[].end` | 旧版单段时段写法，仍兼容，但不能与 `windows` 同时配置 |
| `rules[].input` | 未命中缓存的输入 token 单价 |
| `rules[].output` | 输出 token 单价 |
| `rules[].cache_read` | 缓存命中读取的 token 单价 |
| `rules[].cache_write` | 缓存写入的 token 单价；省略时按 `output` 单价计费，显式写 `0` 表示免费 |

匹配规则：

1. 调用先按 `provider` + 上游模型找到 `models` 中对应的模型映射，取其 `pricing` 字段作为规则名称；同名规则**按数组顺序**逐条匹配，第一条满足生效时段的规则生效，因此空闲时段规则要写在前面；
2. 未绑定规则（`models.<name>.pricing` 留空）时兼容旧版：按规则里的 `provider` / `model` 通配匹配（旧版规则也可以写在 `config.json` 的 `pricing` 里，`pricing.json` 存在时以 `pricing.json` 为准）；
3. 规则名称、厂商与模型名不区分大小写；时段使用调用记录时间换算到本地时区后判断，左闭右开；多段时段任意一段命中即可，配置了 `days` 时还要匹配星期；
4. 规则配置的 `holidays` 中的日期跳过所有限定时间段的规则，只匹配全天规则，用于让工作日高峰自动回落到空闲价格；
5. 同一规则名称可以按不同时段配置多条规则，例如先写高峰时段，再写不填时段的空闲规则兜底；
6. 未绑定规则或未命中任何规则的调用不计费，面板中标为「未配置」，不会被当成免费调用；
7. 计费倍率按模型配置在 `models.<name>.multiplier`（如 `0.8` 表示 8 折），在按单价计算出的费用上整体相乘；省略或填 `1` 表示原价。

费用 = 四类 token 数分别乘以对应单价后求和，再除以该规则的 `unit`（默认 100 万）。缓存写单价未配置时沿用输出价。计价时间取**调用记录自身的时间戳**，所以历史记录会按当时的空闲 / 高峰时段计算；价格表使用当前配置，调整单价后历史费用会随之下次刷新一起变化。不同规则可以使用不同币种，出现多种币种时面板显示「多币种」，不再直接相加。这是预估值，不处理阶梯价、最低消费、批量折扣与汇率换算。

面板「计费规则」页独立维护 `pricing.json`，每条规则可单独设置币种、计价单位、节假日和多个生效时段，缓存写留空即按输出价计费；模型在「上游厂商」页的模型映射里按名称选择计费规则。`stats` 命令配置价格后会在报告与各维度中附带费用。

---

## 9. 客户端接入

### 9.1 Claude Code

面板侧边栏「接入工具」→ Claude Code Tab →「一键接入」，会修改全局 `~/.claude/settings.json`，保留其他配置，只补齐：

```json
{
  "env": {
    "ANTHROPIC_BASE_URL": "http://127.0.0.1:4169",
    "ANTHROPIC_AUTH_TOKEN": "sxr_（一键接入时自动写入）",
    "ANTHROPIC_MODEL": "auto",
    "ANTHROPIC_DEFAULT_HAIKU_MODEL": "auto",
    "ANTHROPIC_DEFAULT_SONNET_MODEL": "auto",
    "ANTHROPIC_DEFAULT_OPUS_MODEL": "auto",
    "CLAUDE_CODE_MAX_CONTEXT_TOKENS": "128000"
  }
}
```

- `CLAUDE_CODE_MAX_CONTEXT_TOKENS` 仅在配置了 `context_length` 时写入；
- 一键接入会自动创建或复用名为「本机接入（自动创建）」的访问凭证，并把真实 Token 写入 `ANTHROPIC_AUTH_TOKEN`；占位 Token 只在尚未创建任何凭证时兼容使用；
- 客户端带来的 Token 参与代理校验，转发前会被替换为当前 provider 的真实 Key；
- 临时直连某个模型：`claude --model deepseek-flash`（名字必须在 `models` 中）；
- Claude Code 对 `auto` 或自定义模型名可能打印 `[claude-code:unrecognized_model]` 警告，请求仍会正常走代理。

### 9.2 Codex

面板「接入工具」→ Codex Tab →「一键接入」，会修改 `~/.codex/config.toml`：

```toml
model = "auto"
model_provider = "sigxor-router"

[model_providers.sigxor-router]
name = "SigxorRouter"
base_url = "http://127.0.0.1:4169/v1"
wire_api = "responses"
experimental_bearer_token = "sxr_（一键接入时自动写入）"
```

同时会把 `~/.codex/models.json` 收敛为只含一个 `auto` 条目，并让 `model_catalog_json` 指向它；`context_window` 与配置里的上下文长度同步。改写前备份为 `models.json.bak-<时间戳>`。

Codex 0.146+ 只支持 Responses 协议，代理会把 `/v1/responses` 原样转发到当前 provider 的 `responses` 端点，`apply_patch` 等 custom 工具不受影响。

```bat
codex -m auto
codex -m deepseek-flash
codex -m minimax-m3
```

### 9.3 还原

两处「还原」都会恢复首次接入前保存的快照：

- Claude Code：恢复 `settings.json`；
- Codex：恢复 `config.toml` 与 `models.json`。

如果从未接入过，就没有快照可还原。

### 9.4 访问凭证

面板侧边栏「访问凭证」管理调用模型所需的 Token：

- 新建时可设有效期：1 小时 / 1 天 / 7 天 / 30 天 / 永不过期，或指定具体日期时间；
- 「快速接入」区可直接复制 Claude Code、Codex、curl 和通用 JSON 参数（URL、模型名、Token）；
- 吊销后该 Token 立即失效，列表保留记录；吊销不可恢复。

**鉴权规则**：强制校验由配置项 `require_key` 控制（默认开启，面板凭证页的开关直接修改它，写入后立即生效，无需重启）。

- 开关开启且凭证文件里存在过记录时：所有模型调用（包括本机 `127.0.0.1`）都必须携带 `Authorization: Bearer <token>`、`Authorization: <token>` 或 `x-api-key: <token>`。未携带、已过期或已吊销一律返回 401。
- 开关开启但还没有任何凭证记录时：没有可校验的凭证，调用暂不拦截；创建第一张凭证后立即开始校验。
- 开关关闭时：无论是否创建过凭证，所有调用直接放行。适合只在本机使用的场景；对外提供服务时请保持开启。

凭证记录具有粘性：文件里只要创建过凭证（含已过期、已吊销），开关开启就会持续校验，吊销最后一张也不会自动关闭。面板接口只接受本机请求；凭证只以明文保存在本机文件中，不要把该文件外发。

---

## 10. 面板 HTTP API（自动化参考）

代理运行时，面板 API 挂在 `http://127.0.0.1:4169/dashboard/api/*`。写操作只接受本机回环请求。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/dashboard/api/health` | 健康检查，返回 `{"ok":true}` |
| GET | `/dashboard/api/about` | 产品名与版本 |
| GET | `/dashboard/api/changelog` | 内嵌的更新日志 Markdown 原文 |
| GET | `/dashboard/api/models` | 模型列表与当前默认模型 |
| POST | `/dashboard/api/model` | 切换默认模型，body `{"model":"minimax-m3"}` |
| GET | `/dashboard/api/config` | 读取配置 JSON 原文 |
| PUT | `/dashboard/api/config` | 整份覆盖配置；返回 `restart_required` |
| GET | `/dashboard/api/stats?since=24h` | 聚合统计。`since` 取 `today` / `yesterday` / `Nh` / `Nd` / `YYYY-MM-DD`，留空为全部 |
| GET | `/dashboard/api/calls?since=...&limit=...` | 最近调用明细，`since` 取值同上；可选筛选：`status`（`ok` / `fail` / 状态码）、`provider`、`model`、`protocol`、`window`、`key`、`min_latency_ms`、`q`（关键词）；分页用 `limit` + `offset`，加 `with_total=1` 返回 `{calls,total}`（否则保持数组响应） |
| GET | `/dashboard/api/calls/facets?since=...` | 调用筛选下拉框可选值（厂商 / 模型 / 协议 / 时段 / 凭证 / 状态码） |
| GET | `/dashboard/api/stream` | SSE 实时推送：有新记录时发 `event: stats`，25 秒心跳 |
| GET | `/dashboard/api/agent-setup/{target}` | 查询 Claude/Codex 接入状态 |
| POST | `/dashboard/api/agent-setup/{target}/apply` | 一键接入（自动写入真实访问凭证） |
| POST | `/dashboard/api/agent-setup/{target}/restore` | 还原接入前配置 |
| GET | `/dashboard/api/keys` | 访问凭证列表、鉴权状态与快速接入参数 |
| POST | `/dashboard/api/keys` | 新建凭证，body `{"name":"...","expires_at":"2026-01-01T00:00:00Z"}`；`expires_at` 省略表示永不过期 |
| PUT | `/dashboard/api/keys/enforcement` | 开关强制校验，body `{"require_key":true}`；写回 `config.json` 并立即生效 |
| POST | `/dashboard/api/keys/{id}/revoke` | 吊销凭证 |
| POST | `/dashboard/api/keys/test` | 用指定凭证向本地代理发一次 chat completions 测试请求，body `{"key_id":"...","model":"auto","prompt":"你好"}`，返回状态码、耗时、回复内容与原始响应 |
| GET | `/dashboard/api/autostart` | 开机自启状态 |
| POST | `/dashboard/api/autostart` | 开关开机自启，body `{"enabled":true}` |

非本机请求访问写接口会返回 403。`PUT /dashboard/api/config` 会在写入前备份，校验失败自动还原。

---

## 11. 常见问题与排错

| 现象 | 原因 | 处理 |
| --- | --- | --- |
| 启动报「配置文件不存在」 | 用户数据目录下没有 `config.json` | 运行 `SigxorRouter gen-config`，或 `-c` 指定路径 |
| 启动报 `providers 不能为空` | 配置缺少 providers | 按第 1、3 节补齐 |
| 启动报 `default_provider ... 不在 providers 中` | 名字拼错或大小写不一致 | provider 名区分大小写，改成完全一致 |
| 启动报 `default_model ... 不在 models 中` | 默认模型没配置 | 先在 `models` 中加键，或清空 `default_model` |
| 启动报「时段 ... 的 start 无效」 | 时间不是 `HH:MM` | 使用两位小时与分钟，例如 `09:00` |
| 请求返回 502「未配置 anthropic 协议端点」 | 该 provider 没有对应协议 | 补 `protocols.anthropic`，或改用其他模型/provider |
| 请求返回 502「upstream request failed」 | 网络、DNS、上游地址或 Key 错误 | 看日志里的上游 URL 与错误详情 |
| 上游返回 401 | API Key 缺失或无效 | 检查 provider/端点 `api_key` 与 `auth_header` |
| 代理返回 401「访问凭证无效、已过期或已吊销」 | 已创建凭证且 `require_key` 开启，但客户端没带或带了旧的占位 Token | 到「访问凭证」页复制有效 Token；Claude Code / Codex 重新点一次「一键接入」 |
| 上游模型名不对 | `override_model` 或 `models.*.model` 配置 | 按 5.3 节核对最终模型名 |
| 改了端口不生效 | `listen` 需重启 | `SigxorRouter stop` 后重新启动 |
| 改配置后代理还在用旧值 | 新配置校验失败，代理保留旧配置 | 看日志里的配置错误并修正 |
| 面板切换模型返回 403 | 请求不是本机回环地址 | 从本机打开面板，或检查反向代理是否改写来源 |
| 端口被占用 / 已有实例 | 单实例或端口冲突 | `SigxorRouter status`、`stop`，或换 `listen` 端口 |
| 统计为空 | 没有成功转发，或 `stats_file` 路径不对 | 确认请求走的是代理端口；检查统计库路径 |
| 旧 JSONL 数据看不到 | 已迁移到同名 `.db`，但新库非空时不会迁移 | 用 `--file` 指向旧文件单独查看，或清空新库后重试 |
| Codex 空闲时段 502 | 没配置 DeepSeek 的 `responses` 端点 | 补端点，或让 `default_provider` 指向有 responses 的 provider |

更多运行日志位于 `log_file` 对应的按天文件；统计可直接用 `SigxorRouter stats --since 1h` 查看。

---

## 12. 安全建议

1. `config.json`、`.bak` 文件和访问凭证文件都含真实密钥，已被 `.gitignore` 忽略，不要提交或打包外发。
2. 默认只监听 `127.0.0.1`。改成 `0.0.0.0` 时，先在「访问凭证」页创建凭证，并确认强制校验开关为开启（`require_key` 默认开启）；开关关闭时所有请求都会直接放行。
3. 面板写操作只接受本机请求，但读接口（统计等）没有账号体系；不要把面板端口直接暴露到公网。
4. 访问凭证以明文保存在 `keys.json`，只有本机可读；Tokens 形如 `sxr_...`，泄露后请立即吊销。
5. 发布包不应包含 `config.json` 与凭证文件；首次运行用 `gen-config` 生成模板。

---

## 13. 构建与文档分发

常用构建命令：

```bat
make build          :: 本机构建 Wails 桌面程序
.\scripts\dist.ps1           :: 交叉编译 windows/linux/darwin
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build.ps1   :: 没装 make 时的 Windows 构建脚本
```

构建会把以下内容放进 `dist\`，与可执行文件同目录：

- `SigxorRouter.exe`（或平台对应二进制）
- `CONFIGURATION.md`（完整配置文档）
- `NOTICE`（版权与第三方组件声明）

配置与运行数据不在 `dist\`：首次运行会在用户数据目录 `文档\FNSoftware\SigxorRouter\` 下生成配置、`data\`（统计数据库与 pid 文件）与 `logs\`（运行日志）。

`.\scripts\dist.ps1` 的发布包同样会把文档放在二进制旁边。分发时可以直接把整个 `dist\` 目录交给使用者；`config.json` 含 Key，位于用户数据目录，不要打包进发布产物。
