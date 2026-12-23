# LLM API 代理

[English](../LLM_API_PROXY.md) | **简体中文**

`vanzik-llm-proxy` 二进制文件支持 `/v1/chat/completions`（OpenAI）和 `/v1/messages`（Anthropic）通信格式，并在对模型发出的所有工具调用（包括在 SSE 流中到达的工具调用）加以管控之后，转发到真正的上游。

共通事项（二进制文件结构、审计 transport 标签、部署拓扑、故障模式标志）参见 [`docs/PROXY_ARCHITECTURE.md`](PROXY_ARCHITECTURE.md)。

---

## 1. 架构

```mermaid
flowchart TB
    accTitle: LLM API 代理架构
    accDescr: 代理将请求原样转发给提供商，并就响应中的每个工具调用向 Vanzik 服务器请求决策。
    agent["智能体进程<br/>OpenAI 或 Anthropic SDK"]
    proxy["vanzik-llm-proxy<br/>127.0.0.1:8081"]
    server["Vanzik 服务器<br/>策略、审批<br/>和审计"]
    provider["LLM 提供商<br/>OpenAI、Anthropic<br/>及兼容服务"]
    agent <-->|"base URL<br/>指向代理"| proxy
    proxy <-->|"逐个工具调用检查，<br/>返回决策"| server
    proxy <-->|"请求原样发送，<br/>响应受管控"| provider

    classDef neutral fill:#6b74821a,stroke:#6b7482
    classDef vanzik fill:#b4453f26,stroke:#b4453f,stroke-width:2px
    class agent,provider neutral
    class proxy,server vanzik
```

代理管控的是**响应**中的工具调用；它从不运行工具。返回的调用由智能体进程运行。

| 端点 | 响应中的工具调用 |
|---|---|
| `/v1/chat/completions`（OpenAI）、`/v1/messages`（Anthropic） | 受管控，无论是否流式 |
| `/v1/completions`（旧版） | 流式时受管控，否则直接透传 |
| `/v1/embeddings`、`/v1/models` | 直接透传 |

`/healthz` 由代理自身应答。每次检查都是向 `--guard-url` 发送的 `POST /v1/t/<tenant>/check`。

---

## 2. CLI 接口

```
vanzik-llm-proxy \
  --listen 127.0.0.1:8081 \
  --upstream-openai https://api.openai.com \
  --upstream-anthropic https://api.anthropic.com \
  --guard-url http://127.0.0.1:8080 \
  --api-key $VANZIK_API_KEY \
  --proxy-api-key $PROXY_AUTH_TOKEN \
  --tenant-id local \
  --fail-mode deny \
  --max-buffer-bytes 1048576 \
  --log-level info
```

| 标志 | 含义 | 默认值 |
|--------------------------|-----------------------------------------------------------|------------------------------|
| `--listen` | 要绑定的地址（host:port）。非回环地址（包括 `:8081` 这样的空主机，它会绑定所有网络接口）需要 `--proxy-api-key`（§ 8.1）。 | `127.0.0.1:8081` |
| `--upstream-openai` | OpenAI 形态请求的 base URL | `https://api.openai.com` |
| `--upstream-anthropic` | Anthropic 形态请求的 base URL | `https://api.anthropic.com` |
| `--upstream-header-timeout` | 等待提供商响应头的最长时间；`0` 表示禁用。非流式回复只在生成结束时才发送响应头，因此请保持较长的值。到期时，代理以 `502` 错误信封应答（流式和非流式均如此）。响应头到达后不应用空闲计时器。 | `10m` |
| `--guard-url` | 中央服务器的 `/v1/check` URL（未设置时取自 `VANZIK_URL`） | `http://127.0.0.1:8080` |
| `--api-key` | 用于 `/v1/check` **以及** `POST /v1/audit` 的 Bearer 令牌（取自 `VANZIK_API_KEY`，然后是 `vanzik setup` 保存的密钥）。当中央服务器设置了密钥时，要实现强制拒绝的完整审计保真度，就必须提供它（§ 5.4 审计保真度）；没有它时，这些审计会回退到保真度较低的 `/v1/check` 路径。 | 未设置（警告） |
| `--proxy-api-key` | 代理自身对入站 API 请求强制要求的可选密钥；调用方在 `X-Vanzik-Proxy-Auth` 请求头中发送它（`<key>` 或 `Bearer <key>`）。为空 = 代理不进行身份验证；非回环 `--listen` 必须设置（§ 8.1）。 | 未设置 |
| `--tenant-id` | 租户标头值 | `local` |
| `--fail-mode` | `deny` / `allow` / `fail-closed-with-audit` | `deny` |
| `--fail-audit-log` | 用于 `fail-closed-with-audit` 拒绝的本地 JSONL 回退审计（为空则禁用） | `vanzik-fail-audit.jsonl` |
| `--max-buffer-bytes` | 每个流的工具调用缓冲区上限（参见 § 6）。该标志接受 1 字节 – 64 MiB；携带 `0`（“禁用运维人员上限”，只有嵌入该包才能达到，因为该标志拒绝 `0`）的配置仍受内置的 64 MiB 绝对上限约束，超过后该流会以 fail-closed 方式被拒绝。 | `1048576`（1 MiB） |
| `--max-concurrent-streams` | 同时打开的流式响应的上限；超出的请求会被拒绝（`vanzik_llmproxy_streams_rejected_total`） | `100` |
| `--policy` | Vanzik 策略 YAML 的路径；仅为运维人员的 `tool_scope_map` 覆盖而加载。没有它时，代理回退到 `DefaultLLMToolScopeMap`，并在启动时记录 WARN。 | 未设置 |
| `--log-level` | stderr 的详细程度 | `info` |
| `--version` | 打印版本并退出（在解析任何其他标志之前检查） | — |

如果 `--listen` 为非回环地址（`0.0.0.0`、`[::]`、外部地址，或 `:8081` 这样的空主机），并且未设置 `--proxy-api-key`，代理会拒绝启动，参见 § 8.1。`--api-key` 与此无关：它是代理访问中央服务器 `/v1/check` 的凭证。

---

## 3. 转发模型

### 3.1 请求头

代理**不处理身份验证**：它将 `Authorization`、`x-api-key`（Anthropic）、`OpenAI-Organization`、`OpenAI-Project` 以及所有其他请求头**原样**转发到上游，但会丢弃逐跳请求头、代理自身的 `X-Vanzik-Proxy-Auth`（§ 8.1）和 `X-Vanzik-Approval-ID`（§ 11.3）。代理从不读取用户的 Bearer 令牌；身份验证由上游负责。用于**中央防护服务器**的 `Authorization` 请求头是另一回事（参见 § 3.2）：代理只在 `/v1/check` 旁路通道上添加它，绝不会添加到转发给上游的请求中。

`User-Agent` 会被改写为以 `vanzik-llm-proxy/<version>` 开头，如果客户端发送了原始 User-Agent，则后跟该值（`vanzik-llm-proxy/2.1.1 openai-python/1.x`），使 OpenAI/Anthropic 的服务器端日志能够识别经过代理的流量。这符合规范：根据 RFC 7231，`User-Agent` 是可变的。

`Host` 请求头会被改写为上游的 authority。Cookie 请求头（在 LLM API 中很少见）原样转发。

还有三个请求头用于指明调用者。代理会将它们复制到每个工具调用的 `/v1/check` 请求中（并像其他请求头一样转发到上游）：

| 请求头 | `/v1/check` 字段 | 说明 |
|---|---|---|
| `X-Agent-ID` | `agent_id` | 不存在时为 `llm-proxy`。 |
| `X-Session-ID` | `session_id` | 作为 `cost.max_per_session` 和审计会话的键。 |
| `X-Vanzik-Parent-Session` | `parent_session_id` | 启动此会话的会话，例如由子智能体调用模型时编排器的会话。策略不使用它；[`GET /v1/sessions`](API.md#get-v1sessions--租户感知镜像) 和仪表盘的会话视图用它来关联两者。该请求头不存在时省略。 |

### 3.2 请求体处理

两条路径：

#### 非流式（`stream: false` 或不存在）

1. 将完整的请求体读入内存。上限：`--max-buffer-bytes`（默认 1 MiB）。更大的请求得到 HTTP 413。
2. 解析 JSON（无效的 JSON 得到 HTTP 400），以读取 `stream` 和 `model`。**请求本身不受管控**，只有模型的工具调用响应才受管控。
3. 转发**原始字节**（而不是重新编码的 JSON，这样可以保留字段顺序、空白字符以及上游可能依赖的任何调用方特有的细节）。
4. 将上游响应以流式传回客户端。如果响应包含 `tool_calls` 或旧版 `function_call`（OpenAI），或 `tool_use` 内容块（Anthropic），则在转发响应体之前对其进行管控。参见 § 5。

#### 流式（`stream: true` 或 `Accept: text/event-stream`）

1. 转发请求体（有上限，但通常很小）。
2. 以 `Accept: text/event-stream` 打开上游连接。
3. 通过流式解析器逐块读取上游 SSE 响应（§ 5）。
4. 在将相应增量刷新到客户端之前，**暂停并管控**任何工具调用。

### 3.3 透传端点

`/v1/embeddings`、`/v1/models` 和**非流式**的 `/v1/completions` 会原样转发，**没有策略检查，也没有审计条目**：没有任何内容到达 `/v1/check`。嵌入和模型列表不携带工具调用，也没有客户端 SDK 会运行来自旧版 Completion 的工具调用。流式的 `/v1/completions` 会经过与聊天补全相同的流循环。这如实反映了覆盖范围：代理用于管控工具调用，而不是用于阻止智能体与模型对话。参见[已知限制](THREAT_MODEL.md#已知限制)。

---

## 4. 工具调用 → 作用域映射

映射表随二进制文件一同提供，并可通过策略 YAML 覆盖，做法与 MCP 网关相同（`MCP_GATEWAY.md` 的 § 4.4）。

### 4.1 内置默认值

[`pkg/llmproxy/scope_map.go`](../../pkg/llmproxy/scope_map.go) 中的 `DefaultLLMToolScopeMap` 是一个 `[]policy.ToolScopeMapping{Pattern, Scope}` 列表：工具名（精确、区分大小写，或 `prefix_*` glob）以及管控它时所用的作用域。它有 47 个条目：

| 作用域 | 模式 |
|---|---|
| `shell` | `Bash`、`PowerShell`、`bash`、`sh`、`shell`、`run_command`、`execute_command`、`cmd`、`system`、`exec` |
| `filesystem` | `Read`、`Write`、`Edit`、`MultiEdit`、`NotebookEdit`、`Glob`、`Grep`、`read_file`、`write_file`、`list_directory`、`list_files`、`file_read`、`file_write`、`edit_file`、`delete_file`、`create_directory`、`ls`、`cat`、`find`、`glob` |
| `network` | `WebFetch`、`web_search`、`fetch_url`、`http_request`、`http_get`、`http_post`、`search`、`fetch`、`url_request` |
| `browser` | `playwright_*`、`browser_*`、`chrome_*`、`firefox_*`、`selenium_*`、`navigate`、`click`、`screenshot` |

首字母大写的名称是 Claude Code 的内置工具。映射不携带参数名：由哪些参数提供检查内容，是按作用域固定的，位于 MCP 网关共用的同一张表中（`pkg/internal/gateclient/args.go`）：

| 作用域 | `command` | 其他字段 |
|---|---|---|
| `shell` | `command` / `cmd` / `script` / `code` 参数；否则为工具名 | — |
| `filesystem` | `<tool_name> <path>` | `path` 取自 `path`、`file_path`、`notebook_path`、`filepath`、`target`、`target_path`、`filename`、`file`、`destination`、`src` 或 `dst` 中的第一个（各路径名称为一组别名，`destination` 和 `dst` 为另一组，`src` 为第三组）；`action` 从工具名推断（read / write / delete ……） |
| `network` | `<tool_name> <url>` | `url` 取自 `url`、`uri`、`endpoint` 或 `target_url`；`domain` 取自该 URL 的主机，否则取自 `domain` / `host` / `hostname` 参数 |
| `browser` | `<tool_name> <url>` | `url` 和 `domain` 与 `network` 相同；`action` 为工具名 |
| `data` | `value` / `content` / `text` / `data` 参数；否则为工具名 | — |
| `unmapped` | 工具名 | — |

同一单元格中的名称互为别名：检查读取的是第一个已设置的名称，而工具读取的是其签名所指定的名称。如果工具调用将两个别名设置为不同的非空字符串，例如 `{"command": "ls", "cmd": "rm -rf /"}`，则会在任何 `/v1/check` 调用之前以规则 `deny:llm_api_proxy:conflicting_argument_alias` 被拒绝，无论 `--fail-mode` 如何设置，并通过强制审计路径记录（§ 5.4 审计保真度）。规则和理由会指明键，但不包含它们的值；审计条目的请求会像其他任何条目一样携带经过脱敏的参数。值相同时可以通过，角色不同时也可以：`src` 和 `dst` 可以不同。`data` 工具的 `url` / `uri` / `endpoint` / `target_url` 参数同样互为别名，尽管代理不会投影它们。

### 4.2 策略 YAML 覆盖

`tool_scope_map` 是策略 YAML 中的**顶层列表**（与 `rules:` 同级）；没有单独的 `llm:` 部分；LLM 代理和 MCP 网关共用这一个键（参见 [`POLICY_REFERENCE.md`](POLICY_REFERENCE.md#tool_scope_map)）：

```yaml
tool_scope_map:
  - pattern: custom_db_query
    scope: network
  - pattern: deploy_lambda
    scope: shell
  - pattern: "*_secret"
    scope: data
```

合并方式：策略条目位于内置条目**之前**，首个匹配项生效。语义与 MCP 网关相同。

### 4.3 未映射的工具

**没有**匹配任何内置或策略条目的工具名，会以 `scope: "unmapped"` 分派，工具名位于 `command` 中，每个顶层参数作为经过脱敏的 `meta["arg_<key>"]` 条目。

运维人员必须配置 `unmapped` 作用域规则来控制其行为：

```yaml
- scope: unmapped
  deny:
    - pattern: "*"     # default-deny on anything we don't recognise
```

如果不存在 `unmapped` 规则，则适用引擎标准的落空默认拒绝，这是有意设计的 fail-closed。按照 Vanzik 的策略契约，策略作者没有见过的工具会被拒绝。

---

## 5. 流式暂停 / 恢复 / 改写：最难的部分

```mermaid
sequenceDiagram
    accTitle: 在流中管控工具调用
    accDescr: 文本立即通过。工具调用会被暂扣直到完整，经检查后原样放行，或替换为拒绝文本。
    participant agent as 智能体
    participant proxy as LLM 代理
    participant provider as LLM 提供商
    participant server as Vanzik 服务器
    agent->>proxy: 流式请求
    proxy->>provider: 转发，不受管控
    provider-->>proxy: 文本
    proxy-->>agent: 文本，立即转发
    provider-->>proxy: 工具调用增量
    Note over proxy: 暂扣直到完整
    proxy->>server: 检查工具调用
    server-->>proxy: 决策
    alt ALLOW
        proxy-->>agent: 暂扣的字节，原样
        Note over agent: 智能体运行工具
    else 任何其他决策
        proxy-->>agent: 拒绝文本，没有工具调用
    end
```

当响应是流式的并且模型正在调用工具时，代理必须：

1. 从上游逐块读取 SSE 流。
2. 解析工具调用增量（各提供商的形态不同，参见 § 5.1 和 § 5.2）。
3. **累积**，直到工具调用完整。
4. **暂停**发往客户端的流（先不刷新部分增量，而是将其缓冲）。
5. 对组装好的工具调用运行 `Engine.Check`。
6. **ALLOW** → 将缓冲的增量刷新到客户端并恢复流。
7. **DENY** → 丢弃缓冲的增量，代之以发送包含 Vanzik 拒绝信息的合成助手文本（§ 5.4），并结束流。
8. **REQUIRE_APPROVAL** → 与 DENY 类似，但合成消息包含审批 URL。

### 5.1 OpenAI 流式通信格式

> **已验证的形态**（已与 OpenAI Python SDK 源代码树和实际捕获内容交叉核对；参考文档位于
> <https://platform.openai.com/docs/api-reference/chat/streaming> 和
> <https://platform.openai.com/docs/guides/streaming-responses>。）

SSE 格式的行：`data: <json>\n\n`。最终分隔符：`data: [DONE]\n\n`。

带有工具调用的流式聊天补全增量：

```
data: {"id":"chatcmpl-123","object":"chat.completion.chunk","created":1730000000,"model":"gpt-4","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_abc","type":"function","function":{"name":"read_file","arguments":""}}]},"finish_reason":null}]}

data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"path"}}]}}]}

data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\":\"/tmp/x"}}]}}]}

data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"}"}}]}}]}

data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}

data: [DONE]
```

关键观察：

- 同一个助手轮次中的多个工具调用**按 `tool_calls[i].index` 交错**到达。累加器必须以 index 为键，而不是以增量的到达顺序为键。
- `tool_calls[i].id` 可能只出现在该 index 的**第一个**增量上。同一 index 的后续增量只有 `function` 字段。
- 在实践中，`function.name` 会在第一个增量中完整到达。对于以片段形式发送的名称，各客户端处理不一（openai-python 会拼接，openai-node 保留最后一个），因此代理会拒绝为同一调用发送第二个非空名称片段的流，无论是否相同（`deny:llm_api_proxy:tool_name_conflict`，§ 5.4）：openai-python 会将发送两次的 `bash` 变为 `bashbash`。`arguments` 片段会被拼接。
- 发送已弃用的 `functions` 参数的请求，得到的是 `delta.function_call`（一个调用、没有 `id`、`finish_reason: "function_call"`），而不是 `tool_calls`。OpenAI SDK 仍会呈现它，框架仍会执行它，因此它与 `tool_calls` 条目受到完全相同的管控，包括流式和非流式。同时携带两种形态的流会被拒绝（`deny:llm_api_proxy:mixed_function_call`）。
- 在通信格式中，`arguments` 是 **JSON 编码的字符串**（没错，该字段是字符串，而不是对象）。拼接各片段并解析结果，即可得到实际的参数对象。
- 带有空 `delta` 的增量上的 `finish_reason: "tool_calls"` 表示助手轮次已完成。**这就是管控触发点**：在转发下一个增量之前，必须对每个累积的工具调用进行策略检查。

### 5.2 Anthropic 流式通信格式

> **已验证的形态**（依据 `https://platform.claude.com/docs/en/api/messages`，获取于 2026-05-06。）

对于调用工具的单条消息，SSE 事件类型按以下顺序到达：

```
event: message_start
data: { "type": "message_start", "message": { ... } }

event: content_block_start
data: { "type": "content_block_start", "index": 0,
        "content_block": { "type": "tool_use",
                           "id": "toolu_01D7FLrfh4GYq7yT1ULFeyMV",
                           "name": "read_file",
                           "input": {} } }

event: content_block_delta
data: { "type": "content_block_delta", "index": 0,
        "delta": { "type": "input_json_delta",
                   "partial_json": "{\"path\": \"/tmp" } }

event: content_block_delta
data: { "type": "content_block_delta", "index": 0,
        "delta": { "type": "input_json_delta",
                   "partial_json": "/x\"}" } }

event: content_block_stop
data: { "type": "content_block_stop", "index": 0 }

event: message_delta
data: { "type": "message_delta", "delta": { "stop_reason": "tool_use" } }

event: message_stop
data: { "type": "message_stop" }
```

关键观察：

- 每个内容块都有自己的 `index`（从 0 开始）。同一消息流中的多个 tool_use 块具有不同的 index。
- `content_block_start` 携带 `id`、`name` 和空的 `input: {}`。
- `delta.type == "input_json_delta"` 的 `content_block_delta` 携带 `partial_json` 字符串。拼接给定块 index 的**所有** `partial_json`，并将结果解析为 JSON。
- `content_block_stop`（具有匹配的 index）表示工具块已完全组装。**这就是该块的管控触发点**。Anthropic 是**按块**管控，而不是按助手消息管控，这是与 OpenAI 在形态上的关键差异。
- `message_delta { stop_reason: "tool_use" }` 仅供参考；此时管控已经发生。

### 5.3 暂停/恢复机制（两个提供商）

对于每个请求，代理会保存正在组装的工具调用，以及在其受管控之前被扣留的原始上游事件，上限为 `--max-buffer-bytes`。下面的伪代码展示的是逻辑，而不是代码。

算法（OpenAI）：

```
for each SSE line from upstream:
  parse(line) -> delta
  append raw line bytes to bufferedBytes
  bufferedSize += len(line)
  if bufferedSize > maxBufferBytes:
    abort: write a synthetic refusal block to client and return
  for each delta.tool_calls[i]:
    accumulator[i].appendName(delta.tool_calls[i].function.name)
    accumulator[i].appendArgs(delta.tool_calls[i].function.arguments)
    accumulator[i].id = first non-empty delta id observed for this index
  if delta.finish_reason == "tool_calls":
    // GATE TRIGGER — assistant turn complete.
    decisions := for each accumulated tool_call: guard.Check(...)
    if all ALLOW:
      flush bufferedBytes to client                          // resume
      bufferedBytes = nil; bufferedSize = 0
      accumulator = {}
    else:
      // Don't flush the buffered deltas. Synthesize refusal:
      write synthetic chunk to client (see § 5.4)
      bufferedBytes = nil; bufferedSize = 0
      accumulator = {}
      // Continue reading upstream to drain it; discard remaining bytes
      // unless there are no more tool calls coming (assistant turn done).
  elif delta has no tool_calls AND no buffered tool calls:
    // Plain content delta; flush immediately to keep TTFT low.
    flush this delta to client
    bufferedBytes = ...  // reset to empty for non-tool deltas
```

算法（Anthropic）：结构完全相同，但是：

- 在每个 `content_block_stop`（其匹配 index 的 `content_block_start` 为 `tool_use`）处管控，而不是在每个 `finish_reason` 处。
- 普通的 `text` 块立即通过。只有 `tool_use` 块会缓冲。
- 由提供商执行的块（包括其 `input_json_delta` 片段）不受管控地通过，条件是该块的 index 就是它在消息内容中的位置，且此前没有块使用过该 index：`server_tool_use`（网页搜索、网页抓取和代码执行等服务器端工具）和 `mcp_tool_use`（MCP 连接器）。这些调用由提供商运行，客户端 SDK 从不执行它们。它们的结果块（`web_search_tool_result`、`mcp_tool_result`……）完整到达，同样会通过。启用它们的请求字段（`tools[].type`、`mcp_servers`）不会被检查，因此这些调用既不受管控也不被审计：参见[已知限制](THREAT_MODEL.md#已知限制)。
- 缓冲范围是**该块自身的字节**，从 `content_block_start` 到 `content_block_stop`。其他内容块（文本、图像）按到达顺序绕过被缓冲的工具块；但如果文本块在同一消息中位于尚未刷新的 `tool_use` 块**之后**到达，我们会先刷新工具块（以保持顺序）。

### 5.4 合成拒绝回复的形态

#### OpenAI

当为 DENY（或带有 URL 的 REQUIRE_APPROVAL）时：

```
data: {"choices":[{"delta":{"content":"Vanzik denied this action.\n\nReason: <reason>\nRule: <rule>","role":"assistant"},"finish_reason":"stop","index":0}],"created":0,"id":"vanzik-refusal","object":"chat.completion.chunk"}

data: [DONE]
```

智能体 SDK 的正常文本补全处理会生效：看起来就像模型放弃了，并返回了纯文本。无需更改 SDK。

对于 REQUIRE_APPROVAL，内容为：

```
Vanzik paused this action pending human approval.

Reason: <reason>
Rule: <rule>

Approval URL: <approval_url>
Approval ID: ap_<hex> (send it in the X-Vanzik-Approval-ID header on retry to resume after approval)

Wait for human approval, then retry the same call.
```

重试参见 § 11.3。

> **关于注入 `tool` 角色的设计说明。** 如果改为注入带有伪造 `tool_call_id` 的合成 `role: "tool"` 消息，会有两个问题：(a) `role: "tool"` 消息在**请求**轮次中有效，而不是在响应增量中：OpenAI 响应 schema 只发出 `role: "assistant"`；(b) 智能体的 SDK 会期待与其已缓冲的 `tool_calls[*].id` 配对，而代理并未刷新该 ID。合成助手文本更简单，也是正确的做法。

#### Anthropic

对于被拒绝的 `tool_use` 块，代理会就地发出合成的 `text` 块：

```
event: content_block_start
data: { "type": "content_block_start", "index": <same>,
        "content_block": { "type": "text", "text": "" } }

event: content_block_delta
data: { "type": "content_block_delta", "index": <same>,
        "delta": { "type": "text_delta",
                   "text": "Vanzik denied this action.\n\nReason: <reason>\nRule: <rule>" } }

event: content_block_stop
data: { "type": "content_block_stop", "index": <same> }

event: message_delta
data: { "type": "message_delta", "delta": { "stop_reason": "end_turn" },
        "usage": { "output_tokens": 0 } }

event: message_stop
data: { "type": "message_stop" }
```

Anthropic 的 content_block index 可以重用：在为 `tool_use` 块缓冲的同一 index 上发出 `text` 块，在通信协议上是合法的。代理会在此处停止读取上游，并自行关闭消息：其 `message_delta` 将 `stop_reason` 设置为 `end_turn`（而不是 `tool_use`），使智能体不会期待一个不会到来的工具结果；它还携带 `usage`，因为 Anthropic SDK 的 `messages.stream()` 会在每个 `message_delta` 上读取它（没有它就会引发 `AttributeError`）。

拒绝回复不包含 `message_start`：在合规的流上，上游的 `message_start` 已经转发。如果流在任何 `message_start` 到达客户端之前就因格式错误被拒绝（例如其 `message_start` 携带内容），则会先得到一个合成的 `message_start`。如果策略拒绝的 `tool_use` 在任何 `message_start` 之前到达，则不会得到它：此时两个 SDK 都会报错，不会运行任何内容。

#### 格式错误的工具调用以 fail-closed 方式处理（v1.0）

如果工具调用**完成**时其参数不是有效的 JSON（在参数中途因 `max_tokens` 截断时很常见，并且攻击者可以诱发），则会以上述相同的合成拒绝形态被拒绝，适用固定规则 `deny:llm_api_proxy:malformed_tool_call`（稳定；请据此告警）。该拒绝会记录在中央审计追踪中，内容正是客户端所收到的 DENY（参见下文的**审计保真度**）；缓冲的格式错误字节会被丢弃（绝不转发）；累加器会被重置，因此同一流中任何*后续的*有效工具调用仍受管控。格式错误的**非完成**增量会被静默丢弃，因为有影响的损坏会在完成时重新显现，并在那里被拒绝。

#### 携带工具调用但无法解码的非流式响应体以 fail-closed 方式处理

**非流式**响应的管控方式，是将其解码为带类型的响应结构体，并检查其中包含的工具调用。未能通过该解码的响应体会原样转发（Vanzik 绝不改写已经损坏的通信内容），但有一个例外。

Go 的解码器在一个特定方面比客户端 SDK 更严格：遇到结构体所声明的字段**类型不匹配**时，它会中止，例如规范要求整数而内容为 `"created": "1730000000"`。Python 或 TypeScript SDK 解析相同的字节时，会忽略这个异常字段，并执行它旁边的 `tool_calls`。因此，“Vanzik 无法解码它”并不意味着“客户端无法使用它”。

在回退到透传之前，代理会提出一个更窄的问题：这个响应体究竟是否携带工具调用？为此它使用一种探测，只约束通往 `tool_calls`、`function_call` / `tool_use` 的路径，而不约束任何其他内容。该探测读取响应体的方式与 Python 的 `json.loads` 处理字节的方式相同（openai-python 和 anthropic-python 就是这样解码响应的）：它会跳过开头的 UTF-8 字节顺序标记，并读取 UTF-16 或 UTF-32 响应体，其识别依据是字节顺序标记，或者如 RFC 4627 §3 所述，依据前四个字节中哪些为零。`encoding/json` 两者都不读取，而 SDK 会运行这两种情况下的调用。如果存在工具调用，则以固定规则 `deny:llm_api_proxy:undecodable_tool_call` 拒绝响应。如果不存在，则响应体原样通过：不含调用的 UTF-16 应答没有可管控的内容，因此像以前一样到达客户端。

有些 OpenAI 响应体连该探测也无法读取：含有类型错误元素的 `choices` 数组（`[{...}, 5]`），或 `NaN`、`Infinity`、`-Infinity` 字面量，Python 的 `json` 接受它们，openai-python 和 LangChain 随后会据此行动（openai-node 会对类型错误的情况采取行动）。对于这些情况，代理只查看键：如果其中任何 JSON 字符串在反转义并忽略大小写比较后为 `tool_calls` 或 `function_call`（因此 `"tool\u005fcalls"` 和 `"Tool_Calls"` 都算），则拒绝该响应体；如果没有，则原样通过。如果仅含文本的应答恰好在此类字面量旁边带有空的 `"tool_calls": []`，同样会被拒绝：代理无法信任对它的任何一种解读。Anthropic 响应体也会以块类型 `tool_use` 得到相同的处理：anthropic-python 会读取 `NaN` 或 `Infinity` 字面量，其工具运行器会运行该调用，而 `@anthropic-ai/sdk` 会运行位于类型错误的 `content` 元素旁边的调用。

同一规则还会拒绝任何行以 UTF-8 字节顺序标记开头（流的最初几个字节，或任何后续的行）的 OpenAI 或 Anthropic **流**，拒绝发生在其第一个工具调用处。openai-node 会单独解码每个 SSE 行并去掉开头的标记，@anthropic-ai/sdk 也会从其拆分出的每一行中去掉一个标记，因此这样的行对它们来说是 event 行或 data 行，它们会运行其中的调用；openai-python 和 anthropic-python 则忽略该行。行在 CRLF、单独的 CR 或单独的 LF 之后开始，因此单独的 CR 之后的标记也算。各客户端对流中包含什么的看法不一致。代理按照 openai-node 的方式读取这样的行，只是为了查看它是否携带调用（下文的大小写变体检查也会看到它）；代理不对其进行管控，而是以流的形态拒绝，并审计一次。不含工具调用的此类流会原样转发，包括其中的标记。

**在哪里查看。** 该拒绝会记录在**中央审计追踪**中，内容为客户端实际收到的 DENY，经由与格式错误工具调用的拒绝相同的 `/v1/audit` 接入路径，因此它带有 `transport: llm_api_proxy` 标签和该稳定的规则字符串，这就是应当用于告警的信号。代理还会使 `vanzik_llmproxy_undecodable_tool_call_total{provider}` 递增，但它是在代理进程中计数的，而该进程**不提供 `/metrics`**（参见 [`OBSERVABILITY.md`](OBSERVABILITY.md)）。中央服务器的 `/metrics` 确实会列出全部八个 `vanzik_llmproxy_*` 序列（两个二进制文件共用一个指标注册表），但那里没有任何东西使其递增，因此它们始终为 0。不要对其中任何一个告警；请依据审计规则告警。

有两个值得了解的细节：

- 该拒绝**不**受 `--fail-mode allow` 影响，与重复 JSON 键的拒绝一致。`--fail-mode` 管的是防护服务器不可达的情况；而此处防护服务器是健康的，只是看不到客户端将执行什么，因此遵从 `allow` 会重新打开绕过途径。
- JSON `null` 或未知的额外字段**不是**类型错误（Go 两者都会忽略），因此两者都不会使响应转入此路径。只有类型错误的值才会。提供商添加字段绝不会触发它。

该计数器上的非零速率，通常意味着某个 OpenAI 兼容的适配层（vLLM、Ollama、LiteLLM、云网关）正在将数值字段转为字符串。值得在源头修复：每一次都是你的智能体未能发出的调用。在流中，解析器无法解码的 OpenAI 事件会像以前一样被丢弃，除非按照相同的测试它携带工具调用（对 `delta.tool_calls` / `delta.function_call` 使用流探测，否则查看键）；此时该流会以同一规则被拒绝。

#### 无法管控的流以 fail-closed 方式处理（v1.0）

有些流与其说是损坏，不如说是**无法划分**：字节已经到达，但无法将它们与执行点可评估的工具调用绑定。管控需要知道哪些片段属于哪个调用；当其中某个关系缺失时，防火墙就无法如实说明客户端将要执行什么。这些流会被拒绝而不是转发，每种情况都有自己稳定的规则字符串：

| 规则 | 触发条件 |
|---|---|
| `deny:llm_api_proxy:tool_use_interleaved` | **Anthropic。** 在第一个 `tool_use` 内容块关闭之前打开了第二个，或某个块的 `content_block_start.input` 携带了真实参数，*并且*同一个块还有 `input_json_delta` 片段流入。有两个参数来源，无法判断客户端会使用哪一个。还包括：`tool_use` 的 index 不是它在消息内容中的位置，或重用了该消息中先前某个块的 index：SDK 会将其增量应用到 `content[index]`，也就是另一个块，因此执行点评估的参数会是该 `tool_use` 永远收不到的。还包括：任何事件带有与 `type`、`index`、`content_block` 或 `delta` 仅大小写不同的键；`content_block_start` 的 `content_block` 带有与 `type`、`id`、`name` 或 `input` 仅大小写不同的键；以及 `content_block_delta` 的 `delta` 带有与 `type`、`partial_json` 或 `text` 仅大小写不同的键：Go 的 JSON 解码器匹配键时不区分大小写，而 SDK 精确匹配，因此防火墙和客户端会读到不同的值（否则，`"type":"content_block_start"` 旁边的 `"Type":"ping"` 会隐藏整个 `tool_use`，而 `"type":"input_json_delta"` 旁边的 `"Type":"text_delta"` 会隐藏其参数）。还包括：`partial_json` 为 `null` 或缺失的 `input_json_delta`：防火墙将其读作空，而 `@anthropic-ai/sdk` 会将字面的 `null` 或 `undefined` 追加到参数中。（其他非字符串值无法解码，该事件会被丢弃，而不会转发。）防火墙读取每个事件的方式与 SDK 相同：重复的键取最后一个，`null` 按 `null` 读取。因此，以下情况的流也会被拒绝：事件、`content_block` 或 `delta` 的 `type` 不是字符串（真实的 `type` 之后的 `"type":null` 会使两个 SDK 都丢弃该事件，而 Go 的结构体解码本会保留它）；`content_block_start`、`content_block_delta` 或 `content_block_stop` 的 `index` 缺失、为 `null` 或不是整数（`@anthropic-ai/sdk` 会将这样的增量写入 `content["null"]`，而不是块 0）；`tool_use` 的 `id` 或 `name` 不是字符串；以及 `message_start` 的 `message.content` 不是 `[]`（两个 SDK 都以它作为消息的起点，因此其中的 `tool_use` 会在没有 `content_block_start` 可供防火墙管控的情况下到达客户端）。第二个 `content_block` 或 `delta` 对象会替换第一个，与 SDK 中相同。在第一个 `message_start` 处拒绝时，会以合成的 `message_start` 开启流。 |
| `deny:llm_api_proxy:orphaned_tool_input` | **Anthropic。** `input_json_delta` 到达时所针对的块不是它可以输入的块。当某个 `tool_use` 处于打开状态时，只有该 `tool_use` 的 index 可以接收输入：针对任何其他 index 的增量会在管控之后被转发，而执行点并未读取它。没有 `tool_use` 打开时，只有在其 index 处就位打开的、由提供商执行的块（`server_tool_use`、`mcp_tool_use`）可以：其 index 必须等于它在消息内容中的位置，且该消息中先前没有块使用过该 index。无论该块是否已停止，SDK 都会将增量应用到 `content[index]`，因此这两种情况都会将片段交给另一个块，可能是已经通过管控的 `tool_use`。 |
| `deny:llm_api_proxy:event_type_mismatch` | **Anthropic。** 带有数据的事件，其 SSE `event:` 名称缺失、为空，或与其 JSON `type` 不完全一致（与最后一个 `type` 值比较，即 SDK 读取它的方式）。两个 Anthropic SDK 都依据名称进行分派：它们跳过名为 `ping` 或没有名称的事件，对 `error` 引发异常，对任何其他名称则依据 JSON `type` 分派；anthropic-python 还会跳过空名称，而 `@anthropic-ai/sdk` 会对其进行分派。防火墙依据类型分派，因此以 `event: ping` 发送的输入增量会作为参数的一部分受到管控，而 SDK 会丢弃它（执行点允许了 `{"command":"ls","x":"rm -rf /"}`，而 SDK 运行了 `rm -rf /`）。名称按精确方式比较，因此末尾的空格或大小写变体（`Content_Block_Delta`）同样会被拒绝；字段名必须恰好为 `event`。真正的 `ping`（`event: ping`、`"type":"ping"`）和没有数据的事件不受影响。计入 `vanzik_llmproxy_event_type_mismatch_total{provider}`。中间设备去除了 `event:` 行的流会被拒绝；反正 SDK 也无法读取它。 |
| `deny:llm_api_proxy:undecodable_content_encoding` | **两个提供商，流式和非流式。** 在代理自身解码之后，2xx 上游响应仍带有 `Content-Encoding`。代理绝不转发客户端的 `Accept-Encoding`：它让 Go 的 HTTP transport 协商 gzip 并对其解码，因此执行点始终读取明文字节。仍处于编码状态的内容（`br`、`zstd`、`deflate`、叠加的编码，或上游未经请求就发送的编码）无法读取，而客户端会解码并运行它。该拒绝是采用提供商形态的 HTTP 200，并计入 `vanzik_llmproxy_undecodable_content_encoding_total{provider}`。客户端从代理收到的是未压缩的内容，`--max-buffer-bytes` 限制的是解码后的大小。 |
| `deny:llm_api_proxy:multi_choice_tool_calls` | **OpenAI。** 工具调用增量出现在多个 `choices[].index` 上。`tool_calls[i].index` 只在单个 choice *之内*唯一，因此两个 choice 的片段会合并为一个参数字符串，防火墙会对其进行管控，却没有客户端会执行它。 |
| `deny:llm_api_proxy:mixed_function_call` | **OpenAI。** 同一个响应中既流式传输了旧版 `function_call`，又流式传输了 `tool_calls`。真实的上游不会混用它们，而各客户端对执行哪一个也不一致。 |
| `deny:llm_api_proxy:tool_name_conflict` | **OpenAI。** 某个调用（`tool_calls[i]` 或旧版 `function_call`）携带了第二个非空的 `name` 片段，无论是否与第一个相同。openai-python 会拼接这些片段（两次 `bash` 变为 `bashbash`），而 openai-node 保留最后一个，因此无法对单一名称进行管控。在每个增量中都重复完整名称的服务器同样会被拒绝。 |
| `deny:llm_api_proxy:case_variant_key` | **OpenAI，流式和非流式；Anthropic，非流式。** 信封对象（响应、`choices[]`、`message`、`delta`、`tool_calls[]`、`function`、`function_call`）带有与执行点所读取的键仅大小写不同的键，例如 `function_call` 旁边的 `Function_Call`。Go 的解码器匹配键时不区分大小写（采用 Unicode 折叠，因此 `ſ` 与 `s` 匹配）并保留最后一个；SDK 只读取完全一致的键，因此执行点会评估一个调用，而客户端运行另一个。旁边没有完全一致的键的变体同样会被拒绝，与上文的 Anthropic 检查相同。该检查在每个受管控的 OpenAI 响应体和流事件上运行，包括位于 BOM 之后或采用 UTF-16 的响应体。完全重复的键不会被拒绝：每个解析器都保留最后一个。同样的检查也在非流式 Anthropic 响应体上运行，针对消息（`id`、`type`、`role`、`model`、`content`、`stop_reason`、`usage`）和每个内容块（`type`、`text`、`id`、`name`、`input`）：`"content"` 旁边的 `"Content":[]` 曾隐藏了 SDK 和两个工具运行器都会运行的 `tool_use`。Anthropic 流在 `tool_use_interleaved`（见上文）之下拒绝其变体。 |

上述每条规则都会丢弃缓冲的字节并停止读取上游。它们都不受 `--fail-mode allow` 影响：防护服务器是健康的，只是看不到客户端将执行什么。

**上述每条规则都会记录在中央审计追踪中**，缓冲区上限的拒绝也是如此（`deny:llm_api_proxy:buffer_overflow`，在单个 SSE 事件过大以及累积参数超过 `--max-buffer-bytes` 时都会发出；以及 `deny:llm_api_proxy:non_streaming_buffer_overflow`，用于超过该上限的非流式响应体）。每个条目都携带规则、租户、智能体和提供商，以及解析器在拒绝之前观察到的任何工具标识；通常没有，因为如果流是因其字节无法与调用绑定而被拒绝，那么按定义就没有组装出任何调用。

由此付出的唯一能力代价是带有工具调用的 `n > 1`，而它本来就无法正确管控，因为合并后的参数会是错误的。每个主流智能体框架都发送 `n = 1`，不受影响。

#### 在工具调用中途结束的流会受到管控，而不是被丢弃

当上游在仍有工具调用被缓冲时到达 EOF，或发送 `[DONE]` 时，该周期会**完成**，而不是被放弃：

- 可解析的参数会正常接受管控，并在 ALLOW 时逐字节相同地重放。
- 被截断的参数无法解析，因此该周期会落到上述 `deny:llm_api_proxy:malformed_tool_call`：被拒绝并审计。

缓冲的字节绝不会未经检查就刷新，因为那会将整个机制旨在管控的未受管控调用交给客户端；而丢弃它们则会让客户端得到一个空的 `200`，且没有审计条目。`[DONE]` 本身即被视为流的结束，因此在其之后仍保持连接打开的网关不会延迟裁决。

##### 审计保真度

对于由代理产生的拒绝（上述格式错误完成的 DENY），普通的 `/v1/check` 所记录的引擎裁决是*错误的*裁决：引擎很可能会 ALLOW 由无效数据投影出的请求，而客户端得到的是 DENY，于是审计追踪中对一个被拒绝的调用会显示 ALLOW。为避免这种情况，代理会将客户端可见的 DENY 以 POST 方式发送到中央服务器的 `POST /v1/audit` 接入端点，后者会原样追加它（不重新评估）。

`POST /v1/audit` 受身份验证保护。**如果中央服务器以 `--api-key` 运行，请也为此代理提供 `--api-key`**，否则审计 POST 会返回 401。在任何 `/v1/audit` 失败时，代理**不会**丢弃条目：它会尽力回退到 `/v1/check` 审计路径，该路径仍会写入带有 transport 标签的条目（携带*引擎*裁决，而不是 DENY）。因此，没有 `--api-key` 时保真度会降级到保真度较低的路径，但审计**覆盖范围绝不会降级**：强制拒绝总会以某种方式被记录。

这包括 `deny:llm_api_proxy:duplicate_argument_key`。代理会在任何策略检查之前拒绝带有重复 JSON 键的参数，并通过 `/v1/audit` 记录该拒绝。在回退路径上，`/v1/check` 记录的是引擎对 Go 所读取的参数（每个重复键的最后一个值）的裁决，而不是客户端得到的重复键 DENY。

### 5.5 ALLOW 时的字节一致性不变量

**关键的正确性属性：** 在 ALLOW 路径上，交付给客户端的字节必须与上游发送的字节**逐字节相同**。正因如此，代理缓冲的是原始字节（而不是重新序列化的 JSON）。重新序列化可能会重排字段、规范化空白字符或更改 Unicode 转义形式，其中任何一项都可能破坏依赖字节级不变量的客户端 SDK（有些智能体会对增量流计算哈希以保证可复现性）。

CI 会使用 ALLOW 策略，将捕获的上游流通过代理重放，并断言字节差异为空。

### 5.6 暂停/恢复机制：缓冲上限

`--max-buffer-bytes`（默认 1 MiB）限制在管控单个工具调用期间缓冲的字节数。理由：

- 典型的工具参数 JSON 为 50–500 字节。
- 病态情况（将大文件内容作为工具参数传递，例如带有数兆字节载荷的 `write_file`）会触及此上限。
- 超过上限时，代理会以规则 `deny:llm_api_proxy:buffer_overflow` 发出合成拒绝回复。其文本以 "Vanzik refused this tool call: its accumulated arguments exceeded the gating buffer cap." 开头，给出理由 "tool call arguments exceed gating buffer"，并指明 `--max-buffer-bytes` 标志。代理将其计入 `vanzik_llmproxy_buffer_overflow_total`（仅限进程本地，与每个 `vanzik_llmproxy_*` 序列相同；参见 § 5.4 中的*无法解码的非流式响应体*）；如果用例需要，运维人员可以调高该限制。

为什么是 1 MiB：

- 与中央服务器用于 /v1/check 的 `MaxRequestBodySize` 一致。
- 涵盖 99% 的实际工具调用。
- 使代理在负载下的内存保持有界（最坏情况为 N 个并发流 × 1 MiB）。

---

## 6. 并发模型

- 每个请求都有自己的缓冲区和解析器状态；请求之间**不共享任何可变状态**。上游和 `/v1/check` 的 HTTP 客户端（及其连接池）是共享的。
- 当客户端关闭连接时，代理会取消上游读取和任何进行中的 `/v1/check` 调用，然后丢弃缓冲区。
- SSE 事件会一直读取到结束它的空行，除 `--max-buffer-bytes` 外没有固定的行长限制。行以 CRLF、单独的 CR 或单独的 LF 结尾，与 SSE 规范和每个客户端 SDK 一致；CR 及其后的 LF 是一个行尾，即使它们在不同的读取中到达。字节按到达时的样子转发。

---

## 7. 审计形态

每个**工具调用**一条审计条目（不是每个流一条，也不是每个增量一条）。

```json
{
  "schema_version": "v1",
  "transport": "llm_api_proxy",
  "timestamp": "2026-05-06T12:34:56.789Z",
  "session_id": "<from x-session-id header; empty when absent>",
  "agent_id": "<from x-agent-id header, or 'llm-proxy'>",
  "request": {
    "scope": "filesystem",
    "parent_session_id": "<from x-vanzik-parent-session header; omitted when absent>",
    "command": "read_file /tmp/x",
    "path": "/tmp/x",
    "action": "read",
    "meta": {
      "arg_path": "/tmp/x",
      "mapped_scope": "filesystem",
      "model": "gpt-4",
      "provider": "openai",
      "stream": "true",
      "tool_call_id": "call_abc",
      "tool_name": "read_file",
      "transport": "llm_api_proxy"
    }
  },
  "result": {
    "decision": "ALLOW",
    "matched_rule": "allow:filesystem:tmp",
    "reason": "matched allow rule for /tmp/**"
  },
  "duration_ms": 4
}
```

每个顶层工具参数都会成为一个 `meta["arg_<key>"]` 条目，通过 `pkg/notify.DefaultRedactor` 脱敏；`command` 以同样的方式脱敏。`stream` 仅在流式响应中出现；当请求携带 `X-Vanzik-Approval-ID` 时会添加 `approval_id`。`args_digest` 是工具名和未脱敏参数的带密钥摘要，用于将审批与它们绑定（§ 11.3）。

对于未映射的作用域：`request.scope = "unmapped"`，`request.command = "<tool_name>"`，参数同样是经过脱敏的 `arg_<key>` 条目。

仪表盘标签：`transport: "llm_api_proxy"`（颜色：紫色，区别于 `mcp_gateway` 的蓝色和 `sdk` 的绿色）。

---

## 8. 身份验证要求

### 8.1 入站（智能体 → 代理）

默认情况下，代理自身**不要求任何身份验证**，并绑定到回环地址（`127.0.0.1`）。请将此视同中央防护服务器在没有 API 密钥时的回退：localhost 是隐含的信任边界。

如果设置了 `--proxy-api-key`，则每个 API 请求（除 `GET /healthz` 之外的一切）都必须在 **`X-Vanzik-Proxy-Auth`** 请求头中携带该密钥，形式为 `<key>` 或 `Bearer <key>`。密钥以恒定时间比较；密钥缺失或错误时得到 `401` 和 `{"error":{"message":"unauthorized: X-Vanzik-Proxy-Auth missing or invalid","type":"vanzik_error"}}`。

使用单独的请求头，是为了使其绝不与调用方自己的提供商凭证冲突：`Authorization` / `x-api-key`（OpenAI / Anthropic 密钥）原样传递到上游，而 `X-Vanzik-Proxy-Auth` 会在转发之前去除。代理不会为调用更换密钥：上游看到的是调用方的凭证。

如果 `--listen` 为非回环地址**并且**未设置 `--proxy-api-key`，代理会拒绝启动（它会将原因打印到 stderr，并以状态 2 退出）。非回环是指 `0.0.0.0`、`[::]`、外部地址，**或空主机（`:8081`），它会绑定所有网络接口**；只有 `127.x.x.x`、`[::1]` 和 `localhost` 算作回环地址。这可避免代理意外暴露到互联网。

### 8.2 出站到中央防护服务器

代理在每个 `/v1/check` 调用中将 `--api-key` 用作 `Authorization: Bearer <key>`。形态与 SDK 相同。

### 8.3 限流

代理自身**不**进行限流。适用的是中央防护服务器现有的按作用域、按智能体的限流器：带有 `Rule="deny:ratelimit:<scope>"` 的合成 DENY 通过 `/v1/check` 响应回到代理，并在流中改写为合成的拒绝回复。运维人员可以在策略 YAML 中调整限额（`rate_limit.max_requests` / `rate_limit.window`）。

---

## 9. 测试策略

测试使用脚本化的模拟上游（`pkg/llmproxy` 中的 Go `httptest`，捕获的流位于 `pkg/llmproxy/testdata`；`plugins/python/tests/integration` 中的 Python mock），因此 CI 不需要提供商密钥。

---

## 10. 目前不在范围内

- Google Gemini 通信格式（形态又不相同，在流式 JSON 行格式中使用 `functionCall` 内容部分）。
- 超出现有 cost 作用域规则的按模型成本管控：代理针对智能体提供的 `est_cost` 使用 `scope: cost`，而不是针对模型的实际 token 用量。
- 工具结果检查，即管控智能体对工具输出的**响应**（例如拒绝对包含 PII 模式的数据采取行动）。代理只管控请求侧。
- 对同一流内重复工具调用的策略决策进行缓存。代理对每个工具调用都发出一次 `/v1/check` 调用。
- OpenAI Assistants API（通信格式不同，流式信封不同）。支持的端点只有 `/v1/chat/completions` 和 `/v1/messages`。

---

## 11. 客户端集成

Vanzik 为智能体与 OpenAI / Anthropic 通信的四种最常见方式提供了可运行的示例：原生的 OpenAI 和 Anthropic Python SDK、LangChain（`langchain-openai`），以及 CrewAI（底层为 LiteLLM）。每个示例都是一个可运行的 Python 脚本，并配有一份 `.md` 演练。最快的端到端流程是 [`docs/QUICKSTART_LLM_PROXY.md`](QUICKSTART_LLM_PROXY.md)。这些示例需要 Vanzik 2.0 或更高版本：较旧的代理没有审批重试请求头（`X-Vanzik-Approval-ID`，§ 11.3），并且其 Anthropic 拒绝流会使 `messages.stream()` 崩溃。

| SDK | 示例 | 路径约定 |
|---|---|---|
| OpenAI Python | [`examples/openai-sdk-config.py`](../../examples/openai-sdk-config.py) + [`openai-sdk-config.md`](examples/openai-sdk-config.md) | `OPENAI_BASE_URL=http://127.0.0.1:8081/v1`（带有 `/v1` 后缀） |
| Anthropic Python | [`examples/anthropic-sdk-config.py`](../../examples/anthropic-sdk-config.py) + [`anthropic-sdk-config.md`](examples/anthropic-sdk-config.md) | `ANTHROPIC_BASE_URL=http://127.0.0.1:8081`（没有 `/v1`，由 SDK 自行追加） |
| LangChain | [`examples/langchain-agent-config.py`](../../examples/langchain-agent-config.py) + [`langchain-agent-config.md`](examples/langchain-agent-config.md) | `ChatOpenAI(base_url="http://127.0.0.1:8081/v1")`（1.x 签名） |
| CrewAI | [`examples/crewai-agent-config.py`](../../examples/crewai-agent-config.py) + [`crewai-agent-config.md`](examples/crewai-agent-config.md) | `LLM(base_url="http://127.0.0.1:8081/v1", model=..., api_key=...)` |

### 11.1 各 SDK 的 base URL 汇总

| SDK | 构造函数参数 | 环境变量 | 路径约定 | 已验证的版本 |
|---|---|---|---|---|
| OpenAI Python | `base_url=` | `OPENAI_BASE_URL` | `/v1` 后缀 | openai==2.35.1 (2026-05-05) |
| Anthropic Python | `base_url=` | `ANTHROPIC_BASE_URL` | 没有 `/v1` | anthropic==1.17.0，`messages.stream()`，包括拒绝回复 (2026-10-21) |
| LangChain `ChatOpenAI` | `base_url=` | （继承 OpenAI SDK） | `/v1` 后缀 | langchain-openai 1.x (2026-05-05) |
| LangChain `ChatAnthropic` | `base_url=` | （继承 Anthropic SDK） | 没有 `/v1` | langchain-anthropic 1.x (2026-05-05) |
| CrewAI `LLM` | `base_url=` | `OPENAI_API_BASE` / `OPENAI_BASE_URL` | `/v1` 后缀（OpenAI 形态） | crewai 1.14.x (2026-05-05) |

### 11.2 验证集成

代理运行起来并且你的代码指向它之后：

1. **代理会记录一行启动日志。** Stderr：`vanzik-llm-proxy <version> listening on 127.0.0.1:8081 (...)`。如果没有看到它，说明代理没有启动，请检查 `--listen` 和策略路径。
2. **首个 SDK 调用会出现在仪表盘上。** 发送任何会使用工具的提示词，一秒之内，位于 <http://127.0.0.1:8080/dashboard> 的仪表盘就会显示一个事件，其中带有 `transport=llm_api_proxy`（紫色标签）、解析出的作用域，以及作为 `command` 的工具名。如果什么也没有出现，说明代理无法到达中央服务器的 `/v1/check`，请检查 `--guard-url` 和 `--api-key`。
3. **ALLOW 规则可以完成往返。** 使用随产品提供的 `configs/default.yaml`，让模型通过名为 `bash` 的工具执行 `ls /tmp`。仪表盘会记录 `ALLOW`；SDK 会逐字节相同地收到原始的流式工具调用增量。
4. **DENY 规则会改写流。** 随产品提供的策略在 `scope: shell` 下拒绝 `dd if=/dev/*`。提示模型运行 `dd if=/dev/zero of=/dev/sda`。仪表盘会记录 `DENY`；你的代码收到的是以 `Vanzik denied this action.` 开头的合成助手文本，而不是任何工具调用增量。

如果操作始终没有到达 Vanzik，说明 SDK 很可能仍在与真正的上游通信；请确认环境变量是为运行脚本的进程设置的（而不只是父 shell），并且 SDK 构造函数没有从其他地方覆盖 `base_url`。

### 11.3 常见易错点

**两个二进制文件都必须运行。** 仅有代理时不会管控任何内容：每个工具调用都要回调中央服务器的 `/v1/check`，而 `--fail-mode` 决定该服务器停机时会发生什么（完整表格：[`PROXY_ARCHITECTURE.md`](PROXY_ARCHITECTURE.md) § 6.1）。

**三个 API 密钥，三种用途。** 提供商密钥（原样转发，从不读取）、`VANZIK_API_KEY`（`/v1/check` 旁路通道的 Bearer 令牌），以及可选的入站 `--proxy-api-key`（`X-Vanzik-Proxy-Auth`）；请求头的划分详见 § 3.1 和 § 8.1。

**Anthropic 的路径约定。** `ANTHROPIC_BASE_URL` 应为 `http://127.0.0.1:8081`，不带 `/v1` 后缀。Anthropic SDK 会自行追加 `/v1/messages`。设置为 `http://127.0.0.1:8081/v1` 会产生重复前缀的路径和 404。这是最常见的配置错误；调试时请仔细检查该环境变量。

**审批后恢复需要使用 `X-Vanzik-Approval-ID` 请求头。** 当 Vanzik 返回 `REQUIRE_APPROVAL` 时，代理会发出嵌有审批 ID 和 URL 的合成拒绝回复（§ 5.4）。要恢复：

1. 在仪表盘上批准它（或使用 `POST /v1/approve/<id>`）。
2. 带上请求头 `X-Vanzik-Approval-ID: <id>` 再次发送请求；对于 Python SDK，为 `extra_headers={"X-Vanzik-Approval-ID": approval_id}`。
3. 当模型发出相同的工具调用时，代理会将该 ID 作为 `approval_id` 传给 `/v1/check`，Vanzik 认可该审批，工具调用便以 `ALLOW` 到达你的代码。

服务器的重放检查仍然适用：该 ID 只能解锁已获批准的操作（相同的智能体、作用域、命令、路径、域名、URL 和 action，以及相同的工具参数），只能使用一次，并且只在审批有效期窗口之内。参数通过 `meta.args_digest` 进行比较，它是代理添加到每次检查中的、工具名和完整未脱敏参数的带密钥摘要。键的顺序和空白字符不会改变它，因此模型可以重新序列化该调用；任何其他更改都会改变它，包括审计条目中显示为 `[REDACTED]` 的密码。使用 `--api-key` 时，摘要密钥由其派生，因此审批在代理重启后仍然有效，并可经由共享该密钥的任何代理使用。没有它时，密钥按进程随机生成，重启后的重试会再次请求审批。重试响应中的其他任何内容都会重新评估，因此不同的命令会照常被暂停或拒绝。没有该请求头时，重试会得到带有新 ID 的新的 `REQUIRE_APPROVAL`。代理只为 `/v1/check` 读取该请求头，不会将其转发到上游。（MCP 网关在 `_meta.dev.vanzik/approval_id` 中携带相同的 ID；参见 [`docs/APPROVAL_WORKFLOW.md`](APPROVAL_WORKFLOW.md)。）

**流式与非流式均可使用。** 流式经过暂停/恢复/改写管控器（§ 5）；非流式响应会完整缓冲（以 `--max-buffer-bytes` 为上限），并在转发之前接受管控。并发调用是安全的，因为每个请求的解析器状态相互隔离（§ 6）。

**自定义工具名需要 `tool_scope_map:` 条目。** Vanzik 为 47 个常见工具名提供了默认映射（§ 4.1；参见 [`pkg/llmproxy/scope_map.go`](../../pkg/llmproxy/scope_map.go)）。其他任何名称都会以 `scope: unmapped` 分派，除非存在 `unmapped` 规则，否则引擎会将其视为默认拒绝。对于自定义工具，请在策略的 `tool_scope_map:` 部分添加条目（参见 [`docs/POLICY_REFERENCE.md` § “LLM API 代理工具作用域映射”](POLICY_REFERENCE.md)）；代理通过与中央服务器相同的机制进行热重载。

**自托管的 OpenAI 兼容上游。** 代理的 `--upstream-openai` 标志接受任何 OpenAI 兼容的 base URL（LM Studio、vLLM、llama.cpp 的 `--api-key` 服务器、Together AI、Anyscale 等）。流式通信格式相同；`/v1/chat/completions` 解析器可以处理所有这些。对于 Azure OpenAI，请注意路径约定不同（为 `/openai/v1/...`，而不是 `/v1/...`）；请将 `--upstream-openai` 指向包含资源路径的 Azure base URL。

---

## 12. 参考资料

- OpenAI Python SDK（验证于 2026-05-05）：
  - <https://github.com/openai/openai-python>：README 记录了 `base_url=` 和 `OPENAI_BASE_URL`。最新版本 v2.35.1。
  - <https://platform.openai.com/docs/api-reference/chat/create>
  - <https://platform.openai.com/docs/api-reference/chat/streaming>。§ 5.1 中的流式通信形态已与 OpenAI Python SDK 源代码树交叉核对。
- Anthropic Python SDK（验证于 2026-05-05）：
  - <https://github.com/anthropics/anthropic-sdk-python>：README + `src/anthropic/_client.py` 记录了 `base_url=` 和 `ANTHROPIC_BASE_URL`。默认 base URL 为 `https://api.anthropic.com`，不带 `/v1` 后缀；SDK 会自行追加 `/v1/messages` 等。
  - <https://platform.claude.com/docs/en/api/client-sdks>
  - <https://platform.claude.com/docs/en/api/messages>
- LangChain（验证于 2026-05-05）：
  - <https://docs.langchain.com/oss/python/integrations/chat/openai>：`langchain_openai.ChatOpenAI` 的 `base_url=` 参数。
  - <https://reference.langchain.com/python/langchain-anthropic/chat_models/ChatAnthropic>：`langchain_anthropic.ChatAnthropic` 的 `base_url=` 参数。
- CrewAI（验证于 2026-05-05）：
  - <https://docs.crewai.com/en/learn/llm-connections>：`LLM(...)` 的 `base_url=` 参数；遵循 `OPENAI_API_BASE` 环境变量。
- 架构参考（未复制功能）：
  - go-mitmproxy 流插件：<https://github.com/lqqyt2423/go-mitmproxy>
  - LiteLLM 代理结构：<https://github.com/BerriAI/litellm>
- 共通设计：[`docs/PROXY_ARCHITECTURE.md`](PROXY_ARCHITECTURE.md)。
