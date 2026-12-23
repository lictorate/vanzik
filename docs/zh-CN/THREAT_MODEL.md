# 威胁模型

[English](../THREAT_MODEL.md) | **简体中文**

本文说明 Vanzik 防御谁、信任什么，以及有意不尝试解决什么。它依据代码编写：下文提到的每项防御都指向实现它的函数，每项非目标都是 README 或某项设计决策已经记录在案的。请将其视为具有约束力的文件：把某个参与者移到边界另一侧的更改属于安全决策，而不是重构。

相关文档：[`README.md` § 限制与威胁模型](../../README.zh-CN.md#限制与威胁模型)（简要版本）、[`SECURITY.md`](SECURITY.md)（漏洞报告、不在范围内的事项列表）、[`DEPLOYMENT.md`](DEPLOYMENT.md)（会移动这些边界的标志）。

## Vanzik 是什么

位于两个协议边界（MCP stdio 网关和 OpenAI/Anthropic HTTP 代理）的策略执行与审计层，外加一个建议性的 SDK 层。每个受管控的操作都会变成向中央服务器发出的 `/v1/check` 询问，服务器依据内存中的策略状态应答 `ALLOW`、`DENY` 或 `REQUIRE_APPROVAL`，并写入一个仅追加的审计条目。

## 参与者，按信任程度从高到低

### 运维人员和审批人：受信任

拥有策略文件、API 密钥、进程环境以及批准/拒绝的决定权。控制平面端点（`/v1/approve`、`/v1/deny`、`/v1/status`、`/v1/audit`、`/api/*`）要求提供 Bearer 令牌，或会话 cookie 加 CSRF 请求头（`pkg/proxy/auth.go`，恒定时间比较）。没有 API 密钥时，服务器只绑定 `127.0.0.1`（`pkg/proxy/server.go`，`NewServer`）并在启动时打印警告；进一步暴露它是运维人员的明确行为。浏览器仍然可以访问回环监听器（来自另一个 localhost 端口，或通过 DNS 重绑定解析到 `127.0.0.1` 的名称），因此在没有密钥时，这些端点还只应答 `Host` 为回环地址且 `Origin` 同源或不存在的请求，其余一律以 `403` 拒绝；`POST /v1/audit` 只接受 `application/json`。

运维主机被攻陷不在范围内：任何能够编辑策略文件或读取 API 密钥的人都可以停用策略执行。

### 嵌入方：受信任，但可能出错

直接导入 `pkg/proxy`、`pkg/llmproxy` 或 `pkg/mcpgw` 的 Go 代码。对于缺失的接线，这些包是 nil 安全的，而不是 fail-closed：nil 的 `PolicyCheck` 钩子会允许每个调用，并带有可识别的规则字符串；旧的 `HistoryQuerier` 会在没有租户过滤的情况下应答 `require_prior`，并只给出一次警告。随产品发布的两个二进制文件都接好了每个钩子；嵌入方必须做到同样的事。

### 共存租户：互不信任

各租户共享一个进程和一个存储。每个策略执行键都带有租户：限流桶（`scope:tenant:agent`）、会话成本累加器（`{tenant, session}`）、审批队列（每次查找、处理和状态读取都执行 `tenantsMatch`）、`require_prior` 索引（`{tenant, agent, scope}`）、审计查询，以及每个存储函数（`tenant_id` 是必需的显式参数；否则返回 `ErrTenantRequired`）。支持租户的路由在分发之前验证租户（`pkg/proxy/tenant.go`，`withTenant`）。跨租户读取即使在测试中也是缺陷。

指标是进程级的，并且有意不带租户标签：聚合计数器不会泄露任何特定于租户的信息，而按租户划分的序列会让客户端能够控制 `/metrics` 的基数。唯一受客户端影响的标签 `vanzik_ratelimit_bucket_evictions_total{scope}`，其取值以策略作用域名称的并集为界。

### 智能体及其模型：不受信任

假定存在提示词注入。智能体发出的一切都是攻击者可控的输入：工具调用参数、作用域字符串、`agent_id`、`session_id`、`meta`，以及它出示的任何 `approval_id`。防御措施：

- **审批重放绑定请求形态，且只能使用一次。** 只有满足以下条件时，`approval_id` 才会得到认可：重试中对操作有实际意义的字段与原始请求匹配（`matchesOriginalRequest`）；当原始请求来自 LLM API 代理或 MCP 网关，且中央服务器运行 2.1.0 或更高版本时，工具参数必须相同（`meta.args_digest`，即执行点对未脱敏参数计算的带密钥摘要；不带它的重试不会得到认可。2.1.0 之前的中央服务器会忽略该摘要，因此在滚动升级期间不存在参数绑定；参见 [`COMPATIBILITY.md` § 滚动升级期间的审批](COMPATIBILITY.md#滚动升级期间的审批)。任何持有执行点 API 密钥的人都可以推导出摘要密钥，从而拿对某个已脱敏参数值的猜测与审计日志中的 `args_digest` 进行比对）；处于 `--approval-validity` 之内；并且 ALLOW 只能使用一次（`ConsumeResolved`，在写锁下比较并消费；跨 PostgreSQL 副本的情况参见[已知限制](#已知限制)）。不匹配的请求会落入全新的评估，而不是返回 4xx，因此该端点不会成为预言机（oracle）。计数见 `vanzik_approval_replay_mismatch_total` 和 `vanzik_approval_replay_refused_total`。
- **工具参数中出现重复的 JSON 键会被硬性拒绝**（`pkg/llmproxy/streaming.go`，`runPolicyCheck`）。执行点投影的是 Go map（后者优先），而 ALLOW 路径重放的是原始字节；采用前者优先的执行方会依据与受检值不同的值行事。此拒绝不受 `--fail-mode allow` 影响，并通过强制审计路径记录到中央审计追踪中，与别名冲突拒绝相同。
- **请求中的机密信息在存储或显示之前会被脱敏**（`server --audit-redact`，默认开启）：对于智能体放入命令中的密钥、令牌和密码，审计追踪、`GET /v1/audit`、SSE 流、仪表盘和待处理列表看到的是 `[REDACTED]`。审批存储会保留原始请求，用于重放匹配。参见 [OPERATIONS § 审计脱敏](OPERATIONS.md#审计脱敏)。
- **匹配之前对输入进行规范化**（`pkg/policy/engine.go`，`normalizeRequest`）：去除控制字节、将域名转为小写、清理路径，因此 `EVIL.com` 无法绕过针对 `evil.com` 的拒绝规则。
- **完成时格式错误的工具调用 JSON 会以 fail-closed 方式被拒绝**，并审计为强制的 `malformed_tool_call` 拒绝（`denyMalformedOpenAI` / `denyMalformedAnthropic`），绝不转发。
- **shell 命令在匹配之前会被拆分**（`pkg/policy/shell_segments.go`）。链式命令、命令替换、子 shell、由另一个 shell 运行的命令字符串（`bash -c`、`eval`、传给 shell 的 here-string）、换行和重定向，都会逐条命令进行评估，因此针对第一条命令的允许规则无法捎带其余命令。包装命令或启动器（`env`、`timeout`、`sudo`、`pkexec`、`xargs`、`npm exec`……）背后的命令也会与拒绝规则和审批规则进行匹配；针对整个字符串的规则会与每个命令字符串和每条管道进行匹配；对整行的审批不会掩盖对其中某一部分的拒绝。重定向目标按文件系统访问进行检查。无法安全拆分的命令行会被拒绝（`deny:shell:unparseable_command`）；其内部无法拆分的脚本会要求审批（`require_approval:shell:unparseable_script`）。参见 [POLICY_REFERENCE § 复合 shell 命令](POLICY_REFERENCE.md#复合-shell-命令)。
- **glob 匹配是字符串匹配。** 智能体可以用不同方式表达同一操作（用 `find / -delete` 代替 `rm -rf`），而单个被允许的命令可以通过其参数或输入运行其他命令（`find -exec`、`git -c core.sshCommand=…`、`python -c`、`echo … | bash`、`bash -c "$(curl …)"`）；拆分器看不到的内容参见 [POLICY_REFERENCE § 复合 shell 命令](POLICY_REFERENCE.md#复合-shell-命令)。策略是高信号的过滤器，而不是语义层面的授权模型，请与操作系统隔离搭配使用（README）。

智能体在受管控的传输之外所做的任何事情（直接调用 shell、把自己指向另一个 MCP 服务器或 base URL）都不在范围内。Vanzik 不是沙箱。

### 上游 LLM 提供商：半受信任

我们信任提供商应答的*内容*，但**不信任其流的结构**。不合规或怀有敌意的流在范围之内，下列 fail-closed 防御正是为这一参与者而设。对于防火墙与客户端 SDK 过去读取方式不同的响应，2.1.0 要么按 SDK 的方式读取，要么拒绝：以裸 CR 结尾的 SSE 行、`event:` 名称与其 JSON `type` 不一致的 Anthropic 事件、防火墙无法解码但仍携带工具调用的 OpenAI 或 Anthropic 响应体、Anthropic 流中带 BOM 前缀的行，以及非流式 Anthropic 响应体中大小写不同的键。以下各占一行。

| 防御 | 位置 | 拒绝的内容 |
|---|---|---|
| 交错出现的第二个 `tool_use` 块 | `anthropic_parser.go`（`FeedEvent`） | 在一个块仍处于缓冲状态时打开的第二个块，会在第一个周期重置时未经管控就被刷出。整个流会被拒绝。 |
| `tool_use` 不在其内容位置上 | `anthropic_parser.go` | SDK 会将增量应用到 `content[index]`。如果 `tool_use` 的 index 不是它在消息中的位置，或重用了先前块的 index，那么它受检时所用的增量会被 SDK 交给另一个块。予以拒绝（`deny:llm_api_proxy:tool_use_interleaved`）。 |
| 周期内出现属于另一个块的工具输入 | `anthropic_parser.go` | 如果 `input_json_delta` 的 index 不是当前打开的 `tool_use` 的 index，它会被缓冲，在检查之后未经读取就被转发，并由 SDK 应用到那个块，而该块可能是先前周期已经检查过的 `tool_use`。予以拒绝（`deny:llm_api_proxy:orphaned_tool_input`）。 |
| 起始处预置输入，外加流式增量 | `anthropic_parser.go` | 两个参数来源会拼接成无效的 JSON，执行点评估到的会是被截断的视图。予以拒绝。 |
| 事件、块起始或增量中大小写不同的键 | `anthropic_parser.go` | Go 的 JSON 解码器会折叠键的大小写，而 SDK 不会，因此 `"Type"` 与 `"type"` 并存会让执行点和客户端读到不同的事件类型、块类型、增量类型或参数。对每个事件自身的键、每个 `content_block` 以及每个 `content_block_delta` 的 `delta` 进行检查。予以拒绝（`deny:llm_api_proxy:tool_use_interleaved`）。 |
| `partial_json` 为 null 或缺失 | `anthropic_parser.go` | 执行点将其读为空，而 `@anthropic-ai/sdk` 会把字面量 `null` 或 `undefined` 追加到参数中。予以拒绝（`deny:llm_api_proxy:tool_use_interleaved`）。 |
| 信封中的键为 null 或重复 | `anthropic_parser.go`（`readAnthropicEvent`） | 按结构体解码时，如果后一个值为 `null` 则保留第一个值，并会将第二个 `delta` 对象合并到第一个中；SDK 则保留最后一个值。执行点从解码后的 map 中以后者优先的方式读取每个值，并拒绝非字符串的 `type`、内容块事件上非整数的 `index`，以及 `id` 或 `name` 为非字符串的 `tool_use`（`deny:llm_api_proxy:tool_use_interleaved`）。 |
| `message_start` 中包含内容 | `anthropic_parser.go`（`readAnthropicEvent`） | 两个 SDK 都从 `message_start.message.content` 开始构建消息，因此位于那里的 `tool_use` 永远不会经过执行点。除 `[]` 之外的任何内容都会被拒绝（`deny:llm_api_proxy:tool_use_interleaved`）。 |
| SSE `event:` 名称与 JSON `type` 的对比 | `anthropic_parser.go`（`extractAnthropicEvent`） | Anthropic SDK 依据 `event:` 名称进行分发，并跳过 `ping` 和未命名的事件；执行点依据 JSON `type` 进行分发。以 `event: ping` 发送的输入增量曾经受到检查，而 SDK 却将其丢弃。带有数据但名称缺失、为空或与其 type 不符的事件会被拒绝（`deny:llm_api_proxy:event_type_mismatch`）。 |
| 函数名分片发送 | `openai_parser.go` | 同一调用的第二个名称片段，无论是否相同，都会使执行点评估的名称与某些客户端执行的名称不同：openai-python 会拼接名称片段，而 openai-node 保留最后一个。该流会被拒绝（`deny:llm_api_proxy:tool_name_conflict`）。 |
| 旧式 `function_call` 与 `tool_calls` 混用 | `openai_parser.go` | 各客户端对执行哪种形态并不一致。该流会被拒绝（`deny:llm_api_proxy:mixed_function_call`）。单独出现的旧式 `function_call` 会像任何工具调用一样受到管控。 |
| 以裸 CR 结尾的 SSE 行 | `streaming.go`（`readSSEEvent`），两个解析器 | 每个客户端 SDK 都会在 CRLF、裸 CR 或裸 LF 处结束一个 SSE 行。如果只识别 LF，执行点会把 `: x\rdata: {call}` 当作一行注释，并转发一个被 SDK 执行的调用。现在按 SDK 的方式拆分行，因此这样的调用会像其他调用一样受到管控。 |

每次拒绝都会向客户端返回一个合成的拒绝回复，计入 `vanzik_llmproxy_protocol_violation_total{provider}`，并丢弃已缓冲的字节。过大的参数累积由 `--max-buffer-bytes` 限制，内置上限为 64 MiB。同样的 fail-closed 规则也涵盖流结构的其余部分：严格解码失败但仍携带工具调用的非流式响应体会被拒绝（`vanzik_llmproxy_undecodable_tool_call_total`），其中包括旧式 `function_call`、位于 UTF-8 字节顺序标记之后的调用、UTF-16 或 UTF-32 响应体，或连宽松探测都无法读取的响应体（例如类型错误的 `choices` 或 `content` 元素，或 `NaN` 字面量；此时依据其 `tool_calls` / `function_call` 键进行判断，对于 Anthropic 则依据其 `tool_use` 类型）；解析器无法解码但携带此类调用的 OpenAI 流事件同样会被拒绝；OpenAI 或 Anthropic 流中如果有以 UTF-8 字节顺序标记开头的行（openai-node 和 @anthropic-ai/sdk 会去掉该标记并读取该行），一旦该流携带工具调用，也会被拒绝；OpenAI 响应体或流事件，或 Anthropic 非流式响应体，如果其信封中带有仅大小写与执行点所读取的键不同的键（Go 会将其折叠到该键上，而 SDK 不会），会被拒绝（`deny:llm_api_proxy:case_variant_key`）；`Content-Encoding` 无法被代理解码的 2xx 响应会被拒绝（`deny:llm_api_proxy:undecodable_content_encoding`）；没有打开任何块时出现的工具输入（由提供商执行的 `server_tool_use` 或 `mcp_tool_use` 块在其自身内容位置上打开的情况除外，客户端从不执行它们，它们会直接通过）以及分散在多个 OpenAI choice 中的工具调用，属于协议违规拒绝（规则字符串见 [`LLM_API_PROXY.md`](LLM_API_PROXY.md) §5.4）；在周期仍处于打开状态时结束的流会受到管控或被拒绝，绝不会被丢弃；而带有空白字符的空 Anthropic 预置输入不会触发冲突拒绝。

### 下游 MCP 服务器：在帧格式和存活性方面不受信任

它的帧是不受信任的字节：过大的帧会逐帧跳过，并使读取器重新同步（`pkg/mcpgw/framing.go`）；卡死的读取器会被终止，并由监督程序重新拉起；显式的 `"id": null` 会以错误应答；服务器发起的请求（`sampling/createMessage`、`roots/list`、`elicitation/create`）会被丢弃，绝不转发给宿主。它的**工具结果**不会被检查：通过结果载荷进行的数据外泄属于非目标（参见 `pkg/policy/engine.go` 中的 `#data-pii`）。

### MCP 宿主或客户端应用：在帧格式方面受信任，在意图方面不受信任

宿主通过 stdio 以 JSON-RPC 与网关通信，并假定其格式正确；但它转发的工具调用参数源自模型，按上文的智能体输入对待。

### 任何能够访问 `/v1/check` 或 `/metrics` 的人：不受信任，设计上即可访问

这两个端点都不需要身份验证（[`DEPLOYMENT.md` §4](DEPLOYMENT.md#4-v1check-有意保持开放)、[`OBSERVABILITY.md`](OBSERVABILITY.md)）。网络对端可以：

- 消耗它所指名的任何作用域和智能体 ID 的限流额度；
- 填满审批队列（上限为 10 000；队列已满时以 503 和 `Retry-After` 拒绝，优先逐出已处理的条目）；
- 得知针对它所构造请求的策略决策，并从 `/metrics` 读取聚合计数器和策略作用域名称。

它无法批准、拒绝、读取审计追踪，也无法复用一个并非由它获得 ID 的审批，除非同时匹配原始请求的形态。流量型滥用交由网络层处理（`SECURITY.md`）。当威胁模型需要 L7 身份验证时，请在反向代理处对 `/v1/check` 设置关卡。

### 出站连接

执行服务器只发起运维人员配置的连接：PostgreSQL 存储（`--store-dsn`）和策略中的通知器。`vanzik server` 不执行更新检查，也不发送遥测数据。交互式的 `vanzik` 子命令（包括 `vanzik setup`）会在启动时查询一次 GitHub Releases API，除非设置了 `VANZIK_NO_UPDATE_CHECK`。当你在 `vanzik setup` 中选择 Update 时，它会从 GitHub（或 `VANZIK_DOWNLOAD_URL`）下载发布归档和 `checksums.txt`，并且仅在校验和匹配时才替换其二进制文件。这与单行安装程序的信任程度相同：校验和能发现损坏或被替换的下载，但无法发现被攻陷的发布版本；`gh attestation verify` 可核验来源。与 OSV.dev、PyPI、npm 和 Go 模块代理通信的是 CI，而不是二进制文件（`pkg/depaudit`）。MCP 网关访问 `--guard-url` 以及它启动的 MCP 服务器；LLM 代理访问 `--guard-url` 和已配置的提供商。其中每个对端都是运维人员作出的信任决策；更新检查只解析标签名称；由你主动选择的 setup 的 Update，是 Vanzik 安装代码的唯一环节。

### 供应链：在 CI 中检查

`govulncheck`（基于可达性）和 `pkg/depaudit`（按固定版本实时查询 OSV.dev，外加一份人工维护的性能退化登记表）对每次推送把关。Python extras 是版本范围，Go 伪版本无法按点查询，因此它们只依据登记表检查；传递性 npm 包由 `npm audit` 步骤覆盖，该步骤会因高危和严重级别的发现而阻止。参见 `pkg/depaudit/advisories.md`。

## 一图看懂信任边界

```mermaid
flowchart TB
    accTitle: Vanzik 信任边界
    accDescr: 来自智能体的输入不受信任。执行点和服务器由运维人员运行。MCP 服务器不受信任，LLM 提供商半受信任。
    tools["MCP 服务器<br/>不受信任"]
    agent["智能体与模型<br/>不受信任"]
    provider["LLM 提供商<br/>半受信任"]
    outside["Shell、其他端点<br/>Vanzik 之外"]
    subgraph operated["受信任"]
        gateway["MCP 网关"]
        proxy["LLM 代理"]
        server["Vanzik 服务器"]
        store[("存储")]
        human["运维人员<br/>和审批人"]
    end
    tools <--> gateway
    agent -->|"工具调用"| gateway
    agent -->|"模型调用"| proxy
    provider <--> proxy
    agent -.->|"SDK 与<br/>钩子检查"| server
    agent -.->|"绕过"| outside
    gateway -->|"检查"| server
    proxy -->|"检查"| server
    server --> store
    human --> server

    classDef neutral fill:#6b74821a,stroke:#6b7482
    classDef vanzik fill:#b4453f26,stroke:#b4453f,stroke-width:2px
    classDef deny fill:#e5534b26,stroke:#e5534b,stroke-width:2px
    classDef zone fill:#6b74820d,stroke:#6b7482,stroke-dasharray:4 3
    class agent,tools,provider,human,store neutral
    class gateway,proxy,server vanzik
    class outside deny
    class operated zone
```

策略执行的强度不会超过运维人员对智能体环境（`OPENAI_BASE_URL`、MCP 客户端配置、网络出口）的控制力度。SDK 层需要主动接入，因此是建议性的；它为离线脚本和自定义传输而存在，凡是两者都适用的场合，都应与线路层组件搭配使用。

## fail-open 与 fail-closed

- 中央服务器不可达：两个代理都默认 `--fail-mode deny`（`deny:<gateway>:fail_closed`），而 `fail-closed-with-audit` 会将拒绝写入本地后备文件。`allow` 是面向受信任开发环境的显式选择；两个代理在启动时都不会记录该模式。
- `/v1/check` 以 2xx 应答，但决策无法解析或未知：硬性拒绝（`InvalidResponseRule`），与 `--fail-mode` 无关。
- SDK：默认 fail-closed；`fail_mode="allow"` / `failMode: 'allow'` 是显式选择。
- 编程智能体钩子（`vanzik hook <agent>`）：当钩子得不到裁决时（服务器已停止、无法读取输入、审批待处理期间 API 密钥被拒绝），它会**放行调用并给出警告**，除非钩子命令带有 `--fail-closed`，此时会阻止调用。放行是钩子命令自身的默认行为；`vanzik setup` 会为新建连接预先选中阻止。参见 [`CODING_AGENTS.md`](CODING_AGENTS.md#fail-open-或-fail-closed)。
- 审计后端饱和：使用默认的缓冲日志记录器（`--audit-buffered`）时，条目会溢出到溢出文件，请求仍会得到应答；审计路径绝不会阻塞决策或使其失败。使用 `--audit-buffered=false` 时写入是同步的，因此停滞的磁盘会延迟响应。日志不会逐条同步到磁盘。使用缓冲日志记录器时，强制终止（SIGKILL、OOM kill、断电）会丢失已确认但仍在排队的决策，数量最多为队列大小加工作协程数（默认为 1024 + 4）。正常关闭会将其刷写，最多等待 7 s。参见 [`OPERATIONS.md`](OPERATIONS.md)。
- 审批队列已满：返回 503，而不是静默允许。

## 已知限制

2.1.0 不检查或只部分检查的内容。每一项都说明它是按决策划定在范围之外，还是尚未解决的缺口；尚未解决的缺口均有跟踪。

- **由提供商执行的工具不受管控，也不被审计**（按决策，不在 2.1.0 的范围内）。Anthropic 服务端工具（`server_tool_use`：网页搜索、网页抓取、代码执行）和 MCP connector 调用（`mcp_tool_use`）在提供商处运行。无论流式还是非流式，它们的块都会直接通过 LLM API 代理，没有策略检查，也没有审计条目。用于开启 MCP connector 的请求字段 `mcp_servers` 同样不会被检查，因此智能体可以让提供商调用它自选的 MCP 服务器，而 Vanzik 不会留下任何记录。如果这对你很重要，请在上游（API 密钥设置、组织策略）或网络出口处阻止该功能。
- **非流式 `/v1/completions` 不受管控**（尚未解决的缺口，低风险）。旧式 Completions API 在非流式时会原样转发，没有审计条目。没有任何客户端 SDK 会根据 Completion 运行工具调用。流式 `/v1/completions` 会经过受管控的流循环。
- **每种角色只检查一个参数**（尚未解决的缺口）。每个调用对每个字段只检查一个键：一个路径、一条命令、一个 URL。复制或移动的源路径从不检查（`source` 键）；如果调用同时带有类似路径的键以及 `destination` 或 `src`，则只检查类似路径的键。随附的策略因此拒绝 `copy_file` 和 `append_file`；允许它们的自定义策略会承继这一缺口。
- **MCP 网关中的参数名优先级**（在 2.1.0 中按决策接受）。自 2.1.0 起，网关读取与 LLM API 代理相同的参数名，并会检查新读取的名称，而不是之前检查的名称。八种过去被拒绝的形态现在会被转发：带有 `{target, destination}`、`{file, src}`、`{notebook_path, dst}` 或 `{filename, destination}` 的 `copy_file`；带有 `{code, args}` 的 `run`；带有 `{uri, domain}` 或 `{endpoint, host}` 的 `fetch`；以及带有 `{target_url, domain}` 的浏览器调用。LLM API 代理此前就是这样处理的。计划中的修复方案是按角色检查，即读取某一角色的所有参数，它将同时解决本项和上一项。
- **某些别名形式仍会被转发**（尚未解决的缺口）。同一参数的两个名称带有不同的值时会被拒绝，但以下情况不会被发现：空别名；非字符串别名（`{"cmd":"ls","command":["rm","-rf","/"]}` 会按 `ls` 检查）；大小写不同的键（`CMD`）；以及嵌套在另一个参数内的键。Python SDK 适配器会拒绝非字符串的情况，但它们的别名列表比执行点的短（缺少 `script`、`code`、若干路径名称以及 URL、domain、destination 和 value 各组），因此检查的名称更少。
- **跨 PostgreSQL 副本时，审批可能在每个节点上各使用一次**（尚未解决的缺口）。审批是在节点本地的锁下消费的，而存储会保留第一次消费，但不会拒绝第二次消费；因此，在另一个节点从存储加载该消费记录之前（约一秒加一个 `--reconcile-interval`，即默认约 3 s），同一审批可能在每个节点上各被认可一次。如果关闭审批对账（`--reconcile-interval 0`，或 `--node-id` 为空），这种情况会在审批的整个有效期内持续存在（`--approval-validity`，默认 5 分钟）。这一结论来自代码阅读，尚未复现。单节点或 SQLite 不受影响。
- **随附的自我保护规则只能阻止直白的形式**（尚未解决的缺口）。智能体策略通过对命令文本和路径的 glob 匹配，拒绝访问审批端点、`vanzik approve`、配置目录、停止命令以及对钩子设置的写入。使用 Web 工具抓取控制平面 URL、使用回环地址的其他写法（`127.1`、`0.0.0.0`、`LOCALHOST`）、通过环境变量移动配置目录，或用 `cp` 或编辑器写入钩子文件，都能绕过它们；审计日志和数据目录也不在覆盖范围内。请将它们视为纵深防御的一环；参见 [`CODING_AGENTS.md`](CODING_AGENTS.md#策略)。

## 明确的非目标

以下是有记录的决策，而不是缺口：

- **操作系统沙箱或系统调用拦截。** 请使用容器、seccomp、AppArmor、出口规则。
- **对命令的语义理解。** 匹配是对字符串的 glob；单个 `*` 会跨越 `/`（参见 `POLICY_REFERENCE.md`）。
- **不可篡改的审计存储。** 审计日志是仅追加的 JSONL。`--audit-seal`（文件后端，默认关闭）使更改*可被检测*：由 `vanzik audit verify` 检查的 HMAC-SHA256 哈希链，外加记录到日志并通过 `GET /v1/audit/head` 提供的锚点（链头的 `seq` 和 `hash`）。它无法阻止持有密钥的写入者（在没有密钥时，则是任何能写入该文件的人）重写哈希链，也无法单凭自身表明最新的条目已被截掉。将锚点复制到本机之外，或使用 WORM 存储，可以弥补这一点。没有签名封存和 Merkle 证明的计划。
- **RBAC 或多密钥身份验证。** 只有一个 Bearer 密钥；按能力划定范围的密钥属于 v1 之后的工作。
- **数据流中的 PII 或机密检测。** 已推迟（`#data-pii`）：较弱的分类器会造成虚假的信心。
- **MCP 的 resources、prompts、sampling、elicitation 和 cancellation。** 在握手中被屏蔽或被丢弃；仅支持工具。
- **跨副本的全局严格性。** 多节点限额在设计上就是有界超限的（每增加一个副本 ≈ `reconcile-interval × peak rate`）。
- **被攻陷的运维主机或怀有敌意的嵌入方。**

## 保持本文准确

当某项更改增加了出站连接、新的无需身份验证的端点、其字节会到达解析器的新参与者，或放宽了上表中的某项防御时，请在同一更改中更新本文件。`cmd/vanzik/docs_consistency_test.go` 会固定那些便于机械检查的声明。
