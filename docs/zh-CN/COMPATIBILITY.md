# 兼容性与稳定性 — v1.0 冻结

[English](../COMPATIBILITY.md) | **简体中文**

**状态：** 自 **v0.9.0** 起稳定；**自 v1.0.0 起冻结**，“只增不改”规则现在是硬性保证。**v2.0.0** 将项目从 AgentGuard 重命名为 Vanzik（见下文）；该保证延续到 2.x 系列。

本文档声明 Vanzik 在 1.0 时冻结的公开接口面（在 v0.9 版本中趋于稳定，并在迈向 1.0 的过程中得到验证和加固），并说明在一个主版本系列内有效的向后兼容保证：先是 1.x，现在是 2.x。

## 2.0：重命名

2.0.0 是下文承诺中为破坏性更改所保留的主版本事件，而它唯一的破坏性更改就是名称，包括拒绝旧的 `AGENTGUARD_*` 变量名。原先带有 “AgentGuard” 的每个标识符都改为带有 “Vanzik”，且不为旧名称提供别名：二进制文件（`vanzik`、`vanzik-mcp-gateway`、`vanzik-llm-proxy`）、`VANZIK_*` 环境变量、各目录和 `vanzik.db` 数据库、登录服务、`X-Vanzik-*` HTTP 头、MCP `_meta` 前缀 `dev.vanzik/`、LLM 代理的 `vanzik-refusal` ID 和 `vanzik_error` 类型、webhook 的 `User-Agent: Vanzik/2.0`、报告的 `vanzik_version` 字段、`vanzik_*` 指标、Go 模块 `lictorate.com/vanzik/v2`，以及 SDK 软件包（PyPI 上的 `vanzik`、npm 上的 `@lictorate/vanzik`）及其 `Vanzik*` 类。[`MIGRATION.md`](MIGRATION.md#v1x-到-v20) 列出了每个新旧名称，以及现有安装如何迁移。

2.0 中的其他一切都是新增或修复。策略 schema（`version: "1"`）、`/v1/*` 通信协议（`schema_version: "v1"`）、审计日志格式（`schema_version: 2`，及其哈希链和封存）以及每个命令的标志都与 1.4.0 相同（2.0 新增了一个：`vanzik migrate --from-agentguard`），因此 1.x 的策略和审计日志无需更改即可用于 2.0。下文中的“稳定系列”指使用这些名称的 2.x 系列。

## 2.1.1 中的安全修复

2.1.1 是安全版本：它修复了策略重新加载，并更新了依赖项和工具链。没有任何已冻结的接口面发生变化：没有添加、移除或重命名任何字段、路由、标志、子命令、schema 版本、审计格式或数据库 schema。

- 构建或导入 Go 模块需要 Go 1.26.12 或更高版本。
- 运行时镜像会在该构建步骤运行时升级每个已安装的 Alpine 3.22 软件包，而不是固定的列表。Docker 会缓存该步骤：请使用 `--no-cache-filter runtime` 重新构建你自己的镜像，以获取后续修复。该镜像仍无法逐字节复现。
- SQLite 存储使用 modernc.org/sqlite 1.64.0（SQLite 3.54.1）。现有数据库无需更改即可打开。
- 策略文件在其内容更改时重新加载，无论其修改时间如何。未作编辑的 `touch` 不再触发重新加载或 `Policy reloaded` 日志行。除响应文件系统事件外，服务器、MCP 网关和 LLM 代理现在还会每 2 秒重新读取该文件。
- Python SDK 的 `browser-use` 可选依赖现在接受 browser-use 0.4、0.5，以及 0.11.3 或更高的 0.11 版本，并要求 `mcp>=1.30.0,<2.0`。截至 2026-12-21，全新安装会选择 0.11.13。如果你使用的是 0.12 或 0.13，这属于降级。0.4.x 和 0.5.0 还需要 `playwright<1.58`。参见 [`ADAPTERS.md`](ADAPTERS.md#版本约束的理由)。
- Python SDK 的 `mcp` 可选依赖现在为 `mcp>=1.30.0,!=2.0.*,!=2.1.*,<3.0`。固定到该范围之外的 MCP SDK 版本的环境不再满足该可选依赖。

## 2.1.0 中的安全修复

2.1.0 是安全版本。没有任何已冻结的接口面发生变化：没有移除或重命名任何字段、路由、标志、子命令或 schema 版本。新增内容包括一个 LLM API 代理标志、新的拒绝规则、一个执行点 meta 键（`args_digest`）、两个计数器和两个直方图桶。有几项修复确实改变了你可能依赖的行为，因为旧行为会放行策略从未检查过的工具调用，或允许用其他参数重放审批。升级之前请阅读此列表。仍然存在的限制参见 [`THREAT_MODEL.md` § 已知限制](THREAT_MODEL.md#已知限制)。

### 构建

- 构建或导入 Go 模块需要 Go 1.26.11 或更高版本。
- 运行时镜像会执行 `apk upgrade zlib libssl3 libcrypto3`（zlib 中的 CVE-2026-4738；OpenSSL 3.5.9-r0 中的 CVE-2026-95692、-107496、-95691、-88823 和 -88822）。在此期间，该镜像无法逐字节复现。

### LLM API 代理：响应

- 客户端在每条路由上从代理收到的都是未压缩的响应，包括未受管控的路由（`/v1/embeddings`、`/v1/completions`）。代理不再转发客户端的 `Accept-Encoding`：它只向上游请求 gzip，并自行解码。
- 在此之后仍带有 `Content-Encoding` 的受管控 2xx 响应会被拒绝（`deny:llm_api_proxy:undecodable_content_encoding`，计入 `vanzik_llmproxy_undecodable_content_encoding_total{provider}`）。
- `--max-buffer-bytes` 限制的是解码后的大小。
- 非流式拒绝回复始终标记为 `Content-Type: application/json`。
- 流式的 Anthropic 服务器端工具和 MCP 连接器响应现在会到达客户端。它们不受管控也不被审计，与非流式路径一致。

### LLM API 代理：2.1.0 中新增的拒绝

下列每种拒绝都是采用提供商形态的 HTTP 200，并带有一条审计条目，且都不受 `--fail-mode allow` 影响，但第一项除外：它是普通的策略检查，因此当服务器无法应答时，`--fail-mode` 对其适用。

- 对旧版 `functions` API 的响应（`function_call`）现在会进行策略检查，包括流式和非流式。
- **两个提供商的流：** SSE 行以 CRLF、单独的 CR 或单独的 LF 结尾，与 SSE 规范和每个客户端 SDK 一致。位于单独 CR 之后的工具调用现在受到管控；之前它会未经检查就到达客户端。以单独 CR 分帧的流现在会被读取并转发；之前它会被丢弃，或未经读取就转发。
- **OpenAI 格式的响应。** 以下内容会被拒绝：
  - 工具名片段相互冲突、混杂或重复的流（`deny:llm_api_proxy:tool_name_conflict`）；在每个增量中都重复工具名的服务器同样会被拒绝；
  - 同一响应中同时存在旧版 `function_call` 和 `tool_calls`（`deny:llm_api_proxy:mixed_function_call`）；
  - 响应体或任何 SSE 行开头带有 UTF-8 BOM，且其中携带工具调用（`deny:llm_api_proxy:undecodable_tool_call`）；
  - 携带工具调用的 UTF-16 或 UTF-32 响应体（`undecodable_tool_call`；Anthropic 响应体同样如此）；
  - 与执行点所读取的键仅大小写不同的信封键，例如 `tool_calls` 旁边的 `Tool_Calls`，适用新规则 `deny:llm_api_proxy:case_variant_key`；
  - 连宽松探测也无法解码（`choices` 元素类型错误，或存在 `NaN`、`Infinity` 或 `-Infinity` 字面量），且带有客户端或 Go 能以任何写法读取的 `tool_calls` 或 `function_call` 键的响应体或流事件（`undecodable_tool_call`）。此类仅含文本的响应体仍会原样转发，仅含文本的流事件仍会被丢弃。
- **Anthropic 流。** 以下内容会被拒绝，除另有说明外均适用 `deny:llm_api_proxy:tool_use_interleaved`：
  - 重用内容索引，或将内容块放在其内容位置之外的流；
  - 事件、内容块或增量上仅大小写不同的键；
  - 在工具周期内针对另一个块的输入增量（`deny:llm_api_proxy:orphaned_tool_input`）；
  - 缺失或为 `null` 的 `partial_json`；
  - `type` 不是字符串的事件、内容块或增量；`index` 缺失、为 `null` 或不是整数的内容块事件；`id` 或 `name` 不是字符串的 `tool_use`。重复的键按 SDK 的方式读取：以最后一个为准；
  - `message.content` 不为空的 `message_start`。在第一个 `message_start` 处拒绝时，会以合成的 `message_start` 开启流；
  - 流中携带客户端 `tool_use` 时，任何行开头的 BOM（`undecodable_tool_call`）。仅含文本的 BOM 流会原样转发；
  - 带有数据、但其 SSE `event:` 名称缺失、为空或与其 JSON `type` 不完全一致的事件，例如以 `event: ping` 发送的输入增量，或中间设备去除了 `event:` 行的流。这是新规则 `deny:llm_api_proxy:event_type_mismatch`，计入 `vanzik_llmproxy_event_type_mismatch_total{provider}`，而不计入 `vanzik_llmproxy_protocol_violation_total`。
- **Anthropic 非流式响应体。** 以下内容会被拒绝：
  - 与执行点所读取的键仅大小写不同的键，位于消息上（`id`、`type`、`role`、`model`、`content`、`stop_reason`、`usage`）或内容块上（`type`、`text`、`id`、`name`、`input`），适用 `case_variant_key`；
  - 连宽松探测也无法解码（`content` 元素类型错误，存在 `NaN` 或 `Infinity` 字面量），且带有以任何写法书写的 `tool_use` 块类型的响应体（`undecodable_tool_call`）。
- **审计：** `deny:llm_api_proxy:duplicate_argument_key` 拒绝现在会写入审计条目，适用于两个提供商，包括流式和非流式。如果代理没有 `--api-key`，而中央服务器设置了密钥，则该条目会经由 `/v1/check` 回退路径，并带有引擎针对每个重复键的最后一个值作出的裁决（[`OPERATIONS.md`](OPERATIONS.md)）。
- **开销：** 与 2.0.0 相比，解析一个流式事件的开销，每个 Anthropic 事件约增加 1.5 µs，每个 OpenAI 事件约增加 0.1 µs（在 Apple M4 上的基准测试平均值）。行尾、事件名和无法解码响应体的修复没有增加可测量的开销。`/v1/check` 延迟关卡已通过。

### LLM API 代理：标志

- 新标志 `--upstream-header-timeout`，默认 `10m`。上游在此时间内没有发送响应头时会得到 502；`0` 恢复旧行为。直接构建 `llmproxy.Config` 的代码除非设置了该字段，否则没有超时。

### 指标

- 新计数器 `vanzik_llmproxy_event_type_mismatch_total{provider}` 和 `vanzik_llmproxy_undecodable_content_encoding_total{provider}`。
- `vanzik_llmproxy_protocol_violation_total` 现在还计入大小写变体拒绝；`vanzik_llmproxy_undecodable_tool_call_total` 现在还计入上述流和无法解码响应体的拒绝。没有重命名任何序列。
- 延迟直方图（`vanzik_request_duration_ms`、`vanzik_policy_eval_duration_ms`、`vanzik_audit_write_duration_ms`）新增 `le="0.05"` 和 `le="0.1"` 桶。现有的桶不变，因此现有序列保持其含义。

### 服务器

- 无密钥模式只接受来自同源的回环 `Host`。其他 localhost 来源、`host.docker.internal`、隧道和反向代理现在都需要 `--api-key`（其他来源还需要 `--allowed-origin`）。
- `POST /v1/audit` 在所有模式下都要求 `Content-Type: application/json`（否则返回 415）。
- 审批的审计文本会指明真实的渠道，而不是 “by human”；无密钥的处理记录为 `open`。
- `args_digest` 是执行点请求 meta 中的新键，因此会出现在审计条目、SSE 事件、webhook 和 `/api/pending` 中。
- 仪表盘的待处理卡片会显示请求中经过脱敏的参数值。

### 审批绑定到确切的参数

- LLM API 代理和 MCP 网关会发送 `meta.args_digest`，即对工具名和规范化参数计算的带密钥 HMAC-SHA256。中央服务器只对摘要相同的重试认可 `approval_id`。任何更改都需要新的审批，会消耗一个限流令牌，并创建新的待处理条目。
- 值必须匹配。经由 LLM API 代理时，如果模型将 `1` 重新输出为 `1.0`，或将 `{}` 重新输出为 `""`，则会再次请求审批。键的顺序和空白字符无关紧要。
- `vanzik_approval_replay_mismatch_total` 现在还计入摘要不匹配。
- 如果 LLM API 代理或 MCP 网关没有 `--api-key`，则摘要密钥按进程随机生成，因此审批无法在该执行点重启后保留。使用 `--api-key` 时，共享该密钥的各执行点会派生出相同的摘要密钥，审批可跨重启和副本使用。
- 任何持有执行点 API 密钥的人都可以派生出摘要密钥，因而能够将对已脱敏参数值的猜测与审计日志中的 `args_digest` 进行比对。

#### 滚动升级期间的审批

- **早于 2.1.0 的中央服务器不提供参数绑定。** 它会忽略 `args_digest`，并像以前一样仅依据请求的其他字段匹配重试。请先升级中央服务器，修复才能生效。
- 经由已升级的执行点作出的审批，对于经由尚未发送摘要的执行点进行的重试不予认可。
- 经由旧执行点作出（没有摘要）、并经由已升级的执行点重试的审批，仍像以前一样仅依据其他字段匹配。

### MCP 网关

- 在审计和待处理审批的 meta 中，将名称表明含有机密的参数（名称中包含 `password`、`token`、`secret`、`api_key`、`apikey` 或 `auth`）脱敏为 `[REDACTED]`，LLM API 代理此前已经如此。裁决不会改变，因为策略评估不读取 meta，但 `vanzik report` 的已脱敏条目计数会上升。
- 在计算审批摘要之前解码工具参数，因此解码为相同值的数字会按相等绑定：`1` 与 `1.0`，以及 2^53+1 与 2^53。下游 MCP 服务器收到的是相同的规范化字节。
- 读取两份别名列表的并集，因此某些工具会依据之前被忽略的参数进行检查。有八种参数形态从拒绝变为转发（[`THREAT_MODEL.md` § 已知限制](THREAT_MODEL.md#已知限制)）。
- 相互冲突的别名会被拒绝（`deny:gateway:conflicting_argument_alias`；在代理上为 `deny:llm_api_proxy:conflicting_argument_alias`）。
- 上游通知会合并并按顺序投递。

### 策略

- 随产品提供的智能体策略会拒绝：
  - 通过控制面端点以及 `vanzik approve` / `vanzik deny` 进行的自我审批；
  - 读取或写入 Vanzik 的配置目录；
  - 指名 vanzik 的停止类 `kill`、`pkill`、`killall`、`taskkill`、`launchctl` 和 `systemctl` 命令；
  - 写入任何智能体的钩子设置文件，包括项目自身的 `.claude/settings.json`。
- `default.yaml` 拒绝 `copy_file` 和 `append_file`。
- **现有策略不会被重写。** 要获得这些规则，请将 [`configs/`](../../configs/) 中的配置块复制到你的策略中。

### 设置与关闭

- `vanzik setup` 会为新的钩子连接预先选中 “Block them”（钩子命令上的 `--fail-closed`），因此服务器停机期间智能体的工具会被阻止。钩子命令自身在没有 `--fail-closed` 时的默认行为不变：放行调用并给出警告。
- 在审计后端停滞的情况下，关闭最多需要 7 s，而不会挂起。请将宿主环境的停止超时设置为高于 `ShutdownTimeout`（10 s）加 7 s。

## 承诺

**自 v0.9 起，这些接口面是稳定的；自 v1.0 起，对它们的每项更改都只增不改。** 具体来说：

- 不会移除或重命名任何已冻结的字段、路由、标志、子命令、作用域或 schema 版本。
- 不会更改任何字段的 JSON 名称或类型，也不会更改任何标志的含义。
- **可以**添加新的**可选**字段、新路由、新标志、新子命令和新策略键。使用方必须容忍未知的新增内容（忽略并透传）；官方 SDK 和 Go 解码器已经如此。
- 真正的破坏性更改属于**主版本**事件：它会以新的版本标识符发布（`schema/v2`、审计 `schema_version: 3`、新的路由系列），绝不会以静默改变已稳定接口面的方式发布。

1.0 之前的验证窗口已经结束：自 **1.0** 起，“只增不改”规则是硬性保证，在 1.x 系列内执行 `go get -u` / `pip install -U` / `npm update` 不会对你造成破坏。（依据所保留的权利，在该窗口期间作出过一项更正：审批的处理结果变为一次写入/一次性，参见 [`MIGRATION.md`](MIGRATION.md#v090--v100)。）

**1.2.0 中的安全修复。** 四项修复改变了你已有策略的行为方式，因为在每种情况下，旧行为都会放行策略自身规则所拒绝或送交审批的操作，或者暴露机密信息：复合 shell 命令会逐条命令检查；同一作用域的多个规则配置块会合并；MCP 网关检查工具 `url` 参数的主机，而不是它旁边的 `domain` 参数；请求中的机密信息会在到达审计追踪之前被脱敏（`serve --audit-redact=false` 可关闭该功能）。没有更改任何字段、路由、标志或 schema 版本。详情：[`MIGRATION.md`](MIGRATION.md#v11x--v120)。

---

## 冻结的接口面 1 — 策略 YAML schema（`version: "1"`）

策略文件格式冻结在 schema **`version: "1"`**。

- 顶层键（`version`、`name`、`rules`、`agents`、`tool_scope_map`、`notifications`……）、规则优先级契约（`deny → require_approval → allow → default deny`）以及匹配语义（字符串 glob、`filepath.Clean` 路径规范化）在整个稳定系列中不会改变。（1.2.0 将相同的 glob 应用于复合 shell 命令中的每条命令，参见 [`POLICY_REFERENCE.md`](POLICY_REFERENCE.md#复合-shell-命令)。）
- 内置作用域已冻结：`shell`、`filesystem`、`network`、`browser`、`cost`、`data`、`mcp_tool`，以及 LLM API 代理发出的 `unmapped` 哨兵值。可以**添加**新的作用域；上述作用域均不会被移除或改作他用。
- 能在 v0.9 上加载的 v1 策略，也能在之后的每个版本上加载。

完整的 schema 和注意事项：[`POLICY_REFERENCE.md`](POLICY_REFERENCE.md)。

## 冻结的接口面 2 — 通信协议（`schema_version: "v1"`）

`/v1/check` 请求（`ActionRequest`）和响应（`CheckResult`）的形态冻结在 `schema_version: "v1"`，完整的 `/v1/...` 路由系列也已冻结，包括其 `/v1/t/{tenant}/...` 租户感知镜像：

| 路由 | 租户感知镜像 |
|---|---|
| `POST /v1/check` | `POST /v1/t/{tenant}/check` |
| `POST /v1/approve/{id}` | `POST /v1/t/{tenant}/approve/{id}` |
| `POST /v1/deny/{id}` | `POST /v1/t/{tenant}/deny/{id}` |
| `GET /v1/status/{id}` | `GET /v1/t/{tenant}/status/{id}` |
| `GET /v1/audit` | `GET /v1/t/{tenant}/audit` |
| `GET /v1/health` | `GET /v1/t/{tenant}/health` |

与它们一同冻结的支持性端点：`GET /health`、`GET /metrics`、`POST /auth/login`、`POST /auth/logout`、`GET /api/pending`、`GET /api/stats`、`GET /api/stream`、`GET /dashboard`（及其 `/v1/t/{tenant}/api/...` 镜像）。`GET /v1/audit/head` 和 `GET /v1/t/{tenant}/audit/head`（1.4.0，已封存审计日志的链头）属于此接口面所允许的那类新增；1.4.0 的 `GET /v1/sessions` 和 `GET /v1/sessions/{id}`（及其 `/v1/t/{tenant}/...` 镜像）、`GET /v1/audit` 的 `since`、`until` 和 `parent_session_id` 参数，以及可选的 `parent_session_id` 请求字段也是如此。

随之而来的还有一项有意的收紧。在 1.4 之前，`GET /v1/audit` 不读取 `since` 或 `until`，因此任何值，无论格式是否正确，都会被忽略，并返回所有条目。自 1.4 起，不是 RFC 3339 时间的值，或早于 `since` 的 `until`，都会以 `400` 应答。忽略格式错误的审计过滤条件，会返回调用方要求排除的条目，这比一个说明应发送什么的错误更糟。

通信冻结规则（绝不移除字段、绝不更改字段的类型或 JSON 名称、决策枚举保持为封闭集合 `{ALLOW, DENY, REQUIRE_APPROVAL}`、只能添加新的可选字段）在 [`WIRE_PROTOCOL.md`](WIRE_PROTOCOL.md) 中有详细说明。机器可读的规范是 [`pkg/proxy/schema/v1/schema.json`](../../pkg/proxy/schema/v1/schema.json)，由 Go ↔ Python ↔ TypeScript 跨语言契约测试固定，出现偏差时 CI 会失败。

## 冻结的接口面 3 — 审计日志格式（`schema_version: 2`）

磁盘审计格式冻结在审计 **`schema_version: 2`**（`{"_meta":{"schema_version":2,...}}` 头行，其后每个决策一个 JSON 对象）。

- `Entry` 字段（`timestamp`、`tenant_id`、`session_id`、`agent_id`、`request`、`result`、`duration_ms`、`transport`）是稳定的。`tenant_id` 为 `omitempty`，因此单租户条目不带 `tenant_id`，与 v0.6 之前相同。`transport` 在格式中为 `omitempty`，但 2.x 服务器会在每个条目上写入它（SDK 调用为 `sdk`）；只有来自 v0.5 之前写入方的条目才没有它。`session_id` 始终写入（请求没有时为 `""`）。
- `file`（JSONL）和 `store`（SQLite `audit_entries`）两种后端产生相同的 `schema_version: 2` 格式；它们的 `QueryFilter` 语义由一项一致性测试固定。
- 可以**添加**新的可选 `Entry` 字段而无需提升版本（兼容新增内容的读取方会忽略未知的键）。*不能*向后读取的格式更改会提升到 `schema_version: 3` 并附带迁移，属于 v2.x 级别的事件。

审计日志是**仅追加**的。自 v1.4 起，文件后端还可以将其封存为哈希链（`vanzik server --audit-seal`，默认关闭）：每个条目都会获得 `seq`、`prev_hash` 和 `hash`，`vanzik audit verify` 会检测被编辑、移除或重新排序的条目。这些字段是新增的，关闭封存时会省略；`schema_version` 保持为 2。封存能显示篡改，但不能防止篡改：持有密钥的人（或在没有密钥时，任何能写入该文件的人）可以重写该链，并且最新的条目可以被截掉。要弥补这一点，请将已发布的锚点或日志本身传送到仅追加 / WORM 存储（S3 Object Lock、SIEM 或 syslog）。store 后端不会封存。格式历史和 `schema_version` 约定：[`FILE_FORMATS.md`](FILE_FORMATS.md)。

## 冻结的接口面 4 — CLI 标志与子命令

`vanzik` 子命令（`serve`、`validate`、`check`、`approve`、`deny`、`status`、`audit`、`tenant`、`migrate`、`version`）及其现有标志已冻结：标志的名称、默认值和含义在整个稳定系列中不会改变，也不会移除任何子命令。`vanzik-mcp-gateway` 和 `vanzik-llm-proxy` 的标志集同样如此。可以添加新标志和新子命令。

`server` 是 `serve` 在文档中使用的名称；两者运行同一个命令，`serve` 在整个 2.x 系列中保留。自 1.2.0 以来的新增内容都属于此接口面所允许的类型：`server`、`help`、`setup`、`hook` 和 `test` 子命令（`hook claude-code` 存在于用户的 Claude Code 设置中，因此会保留；`hook cursor`、`hook gemini-cli` 和 `hook codex` 也是如此，它们存在于相应智能体的设置中）、`hook` 的 `--fail-closed` 标志、审计 `transport` 值 `claude_code`、`cursor`、`gemini_cli` 和 `codex_cli`、服务器的 `--api-key-file` 标志、客户端子命令上 `--url` 的别名 `--guard-url`，以及未设置标志时的回退（`VANZIK_URL`、`VANZIK_POLICY`，以及 `vanzik setup` 保存的 API 密钥；没有给出密钥时，客户端子命令、MCP 网关和 LLM 代理会使用它）。未给出 `--policy` 且 `configs/default.yaml` 不存在时，`server`、`validate` 和 `check` 会查找安装程序的入门策略，而不是失败。标志现在可以放在位置参数之后；之前，位于其后的标志会被不加提示地忽略。多余的位置参数现在会报错，而不会被忽略。1.4.0 添加了 `audit verify` 子命令，以及服务器的 `--audit-seal`、`--audit-seal-key-file` 和 `--audit-anchor-interval` 标志；除非主动要求，否则封存处于关闭状态。它还添加了 `audit` 的 `--session`、`--parent-session`、`--since` 和 `--until` 标志，以及 `report` 子命令，其 JSON 输出（`format_version: 1`）遵循相同的“只增不改”规则（[`COMPLIANCE.md`](COMPLIANCE.md#json-形态)）。参见 [`CLI.md`](CLI.md)。

完整参考：[`CLI.md`](CLI.md) · [`MCP_GATEWAY.md`](MCP_GATEWAY.md) · [`LLM_API_PROXY.md`](LLM_API_PROXY.md)。

---

## 明确*不*冻结的内容

以下内容可能发生变化，且不构成兼容性破坏：

- **`CheckResult.reason` 的措辞。** 供人阅读；其稳定程度足以用于日志聚合，但不是契约。请依据 `decision` 和 `matched_rule` 进行分支，而不是依据 `reason` 文本。
- **Prometheus 指标集。** 可能添加新序列并丰富标签；请将跨次要版本的仪表盘视为尽力而为。
- **仪表盘的 HTML/CSS/JS**，以及 `/api/stream` SSE 事件载荷中超出文档所述字段的部分。
- **内部 Go 包 API**（`pkg/internal/` 下的任何内容，以及未导出的标识符）。此冻结不涵盖内部包的导入方。
- **不属于通信/格式契约的默认值**（例如调优参数），除非更改它们会改变已冻结的磁盘或通信形态。

## 拓扑

自 v1.0 起支持两种拓扑：

- **单节点（`replicas: 1`）：默认。** 审批队列、限流桶和成本累加器持久化到本地 SQLite 存储并在重启后保留，但不在实例之间共享。
- **基于 PostgreSQL 的多节点。** 设置 `--store-dsn postgres://…`，并为每个副本设置不同的 `--node-id`。副本通过后台对账（`--reconcile-interval`，默认 2s）共享审批 / 限流 / 成本状态；策略执行热路径绝不会进行同步数据库调用。共享模式在文档中说明的语义属于兼容性承诺的一部分：分布式限流/成本限制是**有界超限**的（而非全局严格），跨节点审批的陈旧程度最多为一个对账间隔，相互冲突的审批处理结果会收敛为 **DENY**，一次性 ALLOW 被消费后，一经对账即在整个集群范围内视为已用。共享存储的合并是单调的（已处理的结果绝不会变回未处理，已处理的 DENY 绝不会被非 DENY 覆盖，消费标记绝不会被清除）。

在 v0.9 之上新增的 v1.0 接口面（`--store-dsn` 接受 `postgres://`/`postgresql://`、`--node-id`、`--reconcile-interval`、`--approval-validity`，以及一次写入 / 一次性的审批生命周期，即相互冲突的再次处理返回 HTTP 409）按照与上述接口面相同的规则冻结。

## v1 之后，仅在出现具体需求时考虑

超出范围，并有意不纳入稳定化：RBAC / 多密钥身份验证、签名的（非对称）审计封存和 Merkle 检查点。（审计机密脱敏曾在此列表中，已在 1.2.0 中发布；针对文件审计日志的 HMAC 哈希链已在 1.4.0 中以 `--audit-seal` 的形式发布。）
