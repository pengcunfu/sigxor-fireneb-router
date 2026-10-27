# ccproxy

按时段自动切换上游的本地代理：空闲时段走 DeepSeek，高峰时段走 MiniMax。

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

需要 Go 1.24+：

```bat
go build -o ccproxy.exe .
```

## 配置

首次运行 `ccproxy.exe gen-config` 会生成 `config.json`（已生成，直接填 key 即可）：

```json
{
  "listen": "127.0.0.1:4169",
  "log_file": "ccproxy.log",
  "default_provider": "deepseek",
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

### 字段说明

| 字段 | 说明 |
| --- | --- |
| `listen` | 监听地址，默认 `127.0.0.1:4169`。改端口只改这里 |
| `log_file` | 日志文件；相对路径按配置文件所在目录解析 |
| `default_provider` | 未命中任何时段时使用的 provider |
| `providers.<name>.api_key` | provider 默认 Key，各协议端点可单独覆盖 |
| `providers.<name>.model` | provider 默认模型，各协议端点可单独覆盖 |
| `providers.<name>.override_model` | 是否用配置的模型覆盖客户端传来的 model |
| `providers.<name>.auth_header` | 可选 `bearer`（默认）/ `x-api-key` / `both` |
| `protocols.<proto>.base_url` | 该协议的上游地址，必填 |
| `protocols.<proto>.api_key/model/override_model/auth_header` | 可选，覆盖 provider 级默认值 |

### 模型与 `auto`

- 客户端（Claude Code / Codex）的 model 写 `auto` 或任意值都可以，**实际使用的模型由 ccproxy 按当前时段的端点配置覆盖**。
- `config.json` 里的 `model` 必须是上游真实模型名。
- 如果某个端点不写 `model`，则默认透传客户端传来的 model。
- 端点/Provider 都没写 `override_model` 时：配置了 `model` 就默认覆盖，没配置就透传；显式写 `false` 可关闭覆盖。
- Claude Code 如果显式把 `ANTHROPIC_MODEL` 设成 `auto`，会打印一条 `[claude-code:unrecognized_model]` 警告，但请求仍会正常走代理；不想看到警告就沿用你现有的模型名（如 `deepseek-flash`），实际模型仍由 ccproxy 决定。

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

先把 ccproxy 跑起来：

```bat
ccproxy.exe start
```

然后用项目里的启动脚本（非侵入式，只对本次启动生效）：

```bat
claude-ccproxy.cmd
```

它等价于：

```bat
claude --settings "D:\Fireneb\Projects\InternalProjects\ccproxy\claude-ccproxy.json"
```

`claude-ccproxy.json`：

```json
{
  "env": {
    "ANTHROPIC_BASE_URL": "http://127.0.0.1:4169",
    "ANTHROPIC_AUTH_TOKEN": "ccproxy-local",
    "ANTHROPIC_MODEL": "auto",
    "ANTHROPIC_DEFAULT_HAIKU_MODEL": "auto",
    "ANTHROPIC_DEFAULT_SONNET_MODEL": "auto",
    "ANTHROPIC_DEFAULT_OPUS_MODEL": "auto"
  }
}
```

Claude Code 发来的 `Authorization`/`x-api-key` 会被 ccproxy 替换成当前 provider 的 Key。模型名统一写 `auto`，实际模型由 ccproxy 按时段覆盖。

Claude Code 会打印一条 `[claude-code:unrecognized_model] {"model":"auto"}` 警告，这是它对未知模型名的正常提示，请求仍会成功。不想看到警告的话，删掉 `claude-ccproxy.json` 里四个模型 env，沿用你全局 settings 的模型名即可（实际模型仍由 ccproxy 决定）。

## 接入 Codex

```bat
codex-ccproxy.cmd
```

它等价于给 Codex 传入以下覆盖配置：

```bat
codex ^
  -c "model_provider='ccproxy'" ^
  -c "model_providers.ccproxy.name='ccproxy'" ^
  -c "model_providers.ccproxy.base_url='http://127.0.0.1:4169/v1'" ^
  -c "model_providers.ccproxy.wire_api='responses'" ^
  -c "model_providers.ccproxy.experimental_bearer_token='ccproxy-local'"
```

Codex 0.146+ 只支持 Responses 协议，ccproxy 会把 `/v1/responses` 原样转发到当前 provider 的 `responses` 端点，因此 Codex 的 `apply_patch` 等 custom 工具不受影响。

## 运行、后台与开机自启

```bat
ccproxy.exe run       :: 前台
ccproxy.exe start     :: 后台
ccproxy.exe status    :: 状态 + 当前时段 + 当前 provider 的协议端点
ccproxy.exe stop
ccproxy.exe install   :: 管理员终端；注册开机自启
ccproxy.exe uninstall
```

`start` / `install` 等逻辑与之前一致；pid 文件按配置文件名区分（如 `config.json` → `ccproxy-config.pid`）。

## 使用限制

- 不做协议翻译：Provider 必须有对应协议的端点。
- Claude Code 的 `/v1/messages/count_tokens` 也会透传；如果上游不支持，会像直连时一样返回上游错误。
- 本工具不校验客户端身份，默认只监听 `127.0.0.1`。

## 安全

`config.json` 含多个 API Key，已被 `.gitignore` 忽略。不要提交或外发。

## 开发与测试

```bat
go vet ./...
go test ./...
go build -o ccproxy.exe .
```

单元测试覆盖：时间窗口/跨天、三种协议的路径识别与映射、provider 级与端点级配置回退、鉴权头替换、model 覆盖、缺失协议端点的错误结构。
