# 代理架构

[English](../PROXY_ARCHITECTURE.md) | **简体中文**

本文档涵盖适用于**两个** Vanzik 代理的共通决策。以下两份后续文档涵盖各代理特有的通信格式和数据面：

- [`docs/MCP_GATEWAY.md`](MCP_GATEWAY.md)：`vanzik-mcp-gateway`
- [`docs/LLM_API_PROXY.md`](LLM_API_PROXY.md)：`vanzik-llm-proxy`

请先阅读本文档。

---

## 1. 如实重述核心主张

Vanzik 通过两条集成路径，将其防火墙呈现为**线路层的策略执行边界**：

1. **MCP 网关**：位于 MCP 客户端（Claude Desktop、Cursor、IDE 插件）与一个或多个下游 MCP 服务器之间的 JSON-RPC 桥。每个 `tools/call` 在到达上游之前都由策略引擎管控。
2. **LLM API 代理**：支持 `/v1/chat/completions`（OpenAI）和 `/v1/messages`（Anthropic）通信格式的 HTTP 服务器，在对模型发出的所有工具调用（包括在 SSE 流中到达的工具调用）加以管控之后，转发到真正的上游。

Python 和 TypeScript SDK 是面向直接调用方的**兼容层**：通过 `Guard.check` 与 Vanzik 通信的代码路径仍是一等集成方式，但并不是获得覆盖的唯一途径。

### 1.1 “线路层”意味着什么、不意味着什么

这两个代理是**针对所配置的 base URL 或网关子进程**的线路层。智能体仍可通过以下方式绕过任一路径：

- 忽略 `OPENAI_BASE_URL` / `ANTHROPIC_BASE_URL`，直接连接真正的上游，
- 启动前面没有 Vanzik 网关的 MCP 服务器，
- 使用 SDK 不了解的工具。

Vanzik 是**面向协作型智能体的防御性护栏**，而不是强制性的系统调用拦截器（README，“限制与威胁模型”）。

---

## 2. 共用基础

这两个代理**不会**重复实现策略引擎、审计日志记录器、审批队列或 SSE 总线。两者都使用中央服务器各包所提供的基础组件。

### 2.1 策略：每个决策都来自中央服务器

两个代理都不持有 `*policy.Engine`。每个决策都是对中央服务器 `/v1/t/<tenant>/check` 的一次 HTTP `POST`，其中 `<tenant>` 是代理的 `--tenant-id`（默认 `local`），通过 `pkg/internal/gateclient` 中的共用客户端发出（§ 2.6）。中央服务器依据自己的策略副本运行 `Engine.Check`。

每个代理还会通过 `policy.FilePolicyProvider` 加载由 `--policy` 给出的策略 YAML，但只是为了读取 `tool_scope_map`（工具名映射到哪个作用域）。文件更改时，提供方的 `Watch` 会替换该快照。裁决仍来自中央服务器的策略，因此请让两者指向同一个文件。MCP 网关在其默认的 strict 模式下需要 `--policy`；LLM API 代理没有它时会回退到其内置的工具映射。

一次调用会产生多少次检查：

- LLM API 代理：模型响应中的每个工具调用一次 `/v1/check`，针对该工具映射到的作用域。
- MCP 网关，`--policy-mode strict`（默认）：先进行一次 `mcp_tool` 检查；如果允许并且该工具映射到某个作用域，再针对映射到的作用域进行一次检查（当参数携带 `paths` 数组时，每个路径一次）。因此，已映射的调用会产生两次检查。`--policy-mode fast` 只进行 `mcp_tool` 检查。参见 `MCP_GATEWAY.md` § 4.4。

### 2.2 审计：由中央服务器写入

两个代理都不写入审计日志。中央服务器会像审计其他任何检查一样，审计它所应答的每个 `/v1/check`；代理会在请求上写入 `meta.transport`，使条目携带正确的 `transport`（§ 3）。因此，strict 模式下映射到某个作用域的 MCP 网关调用会留下两条条目，每次检查一条。

有两种例外会写入其他位置：

- `--fail-mode fail-closed-with-audit`：当中央服务器不可达时，每次 fail-closed 拒绝都会以 `audit.Entry` 形态追加到本地的 `--fail-audit-log` JSONL 文件（两个代理均如此）。
- 当 LLM API 代理自行拒绝格式错误的工具调用时，它会将发送给客户端的 DENY 以 POST 方式发送到中央服务器的 `POST /v1/t/<tenant>/audit`，后者会原样追加它。

### 2.3 通过 `pkg/proxy.ApprovalQueue` 实现审批队列和 SSE 总线

现有的 Vanzik HTTP 服务器（`vanzik server`）拥有审批队列和 SSE 总线。这两个代理**不**维护自己的审批状态。当检查返回 `REQUIRE_APPROVAL` 时，代理：

- 在 `CheckResult` 中收到 `ApprovalID` 和 `ApprovalURL`，
- 将它们呈现给智能体（LLM 代理为合成的拒绝回复；MCP 网关为 `isError: true` 内容块），
- 运维人员在仪表盘上（或通过 `vanzik approve` CLI）批准，处理结果会落到**中央防护服务器的** `ApprovalQueue`，并在其 SSE 总线上广播。

因此，仪表盘的混合信息流会在同一通道上显示 MCP 网关审批、LLM 代理审批和直接 SDK 审批，并以新的 `transport` 字段作为标签，使运维人员可以一目了然地进行筛选。

### 2.4 通过 `pkg/notify.Dispatcher` 实现通知器

Webhook / Slack / 控制台通知由中央防护服务器负责。代理不运行自己的分发器：它们从 `/v1/check` 收到 `REQUIRE_APPROVAL` / `DENY` 的 `CheckResult`，而在代理看到响应时，中央服务器已经扇出了该事件。

### 2.5 示意图：单主机

```mermaid
flowchart TB
    accTitle: 单主机上的 Vanzik
    accDescr: 网关、代理、钩子和 SDK 都向同一个 Vanzik 服务器请求决策。只有网关和代理承载发往上游的流量。
    host["MCP 宿主"]
    app["LLM 客户端"]
    coding["编程智能体"]
    code["智能体代码"]
    gateway["MCP 网关"]
    proxy["LLM 代理<br/>:8081"]
    hook["vanzik hook"]
    sdk["SDK、适配器"]
    tools["MCP 服务器"]
    provider["LLM 提供商"]
    server["Vanzik 服务器<br/>127.0.0.1:8080"]
    operator["运维人员<br/>仪表盘、CLI、API"]
    host --> gateway
    app --> proxy
    coding --> hook
    code --> sdk
    gateway --> tools
    proxy --> provider
    gateway ==>|"检查"| server
    proxy ==>|"检查"| server
    hook ==>|"检查"| server
    sdk ==>|"检查"| server
    server <-->|"审批、审计"| operator

    classDef neutral fill:#6b74821a,stroke:#6b7482
    classDef vanzik fill:#b4453f26,stroke:#b4453f,stroke-width:2px
    class host,app,coding,code,tools,provider,operator neutral
    class gateway,proxy,hook,sdk,server vanzik
```

检查发往 `/v1/check` 或其租户形式 `/v1/t/<tenant>/check`。设置了密钥时，运维人员的端点（`/v1/approve`、`/v1/deny`、`/v1/audit`）需要 API 密钥或仪表盘会话。

---

### 2.6 通过 `pkg/internal/gateclient` 实现执行点客户端

`/v1/check` 客户端（限定租户的 URL、`schema_version`、Bearer 身份验证、64 KiB 响应上限）、故障模式转换和共用标志（§ 7）在 `pkg/internal/gateclient` 中**只实现一次**，由两个代理共用；各代理只保留自己的作用域映射和参数投影。该包是内部的，不是公开 API；各代理的合成规则字符串仍是其自身的稳定契约。

## 3. 审计 transport 标签

每条审计条目都以**智能体与防火墙通信的方式**作为标签。代理和 SDK 有三个值，每个编程智能体钩子各有一个（[`CODING_AGENTS.md`](CODING_AGENTS.md)）：

| transport | 来源 |
|-------------------|------------------------------------------------|
| `mcp_gateway` | `vanzik-mcp-gateway` |
| `llm_api_proxy` | `vanzik-llm-proxy` |
| `sdk` | 直接的 `/v1/check` 调用方（Python/TS SDK、自行编写的 HTTP 客户端、框架适配器） |
| `claude_code` | `vanzik hook claude-code` |
| `cursor` | `vanzik hook cursor` |
| `gemini_cli` | `vanzik hook gemini-cli` |
| `codex_cli` | `vanzik hook codex` |

### 3.1 该字段位于何处

**决策：** 顶层的 `Entry.Transport string` 字段。

**考虑过的替代方案：**

- `Meta["transport"] string`：嵌套在现有的自由形式字段集合中。未采用，因为仪表盘标签和 `Logger.Query` 过滤器需要一个稳定的、带索引的字段，而不是在 map 中进行字符串查找。在 JSON-Lines 日志上，性能差距很小，但在 `Query(filter QueryFilter{Transport: "mcp_gateway"})` 上，API 的差距十分明显。

- 将审计 `schema_version` 从 `2` 提升到 `3`。未采用，因为该字段**纯粹是新增的**：现有的读取方会忽略未知的顶层键；现有的写入方继续发出没有 `transport` 字段的 v2 条目，读取方会将其视为 `"sdk"`。

### 3.2 读取方规则

- 新条目**必须**包含 `"transport"`。
- 没有 `"transport"` 键的条目在读取时**默认为 `"sdk"`**，因为在代理出现之前，SDK 路径是唯一的写入方。
- `Logger.Query` 在过滤器中接受 `Transport string`；按精确相等匹配。空的过滤值匹配所有条目。

### 3.3 对通信 schema 的影响

`pkg/proxy/schema/v1/schema.json`，即约束 `/v1/check` 请求和响应的跨语言契约，**不**受影响。`transport` 标签是审计侧的事项。调用 `/v1/check` 的代理知道自己的 transport，并将其作为 `meta.transport` 写入请求；中央服务器在写入条目时从那里读取它。不进行任何协商。

`CheckResult` schema 保持在 `schema_version: "v1"`。不提升版本。

---

## 4. 二进制文件结构

### 4.1 决策：两个二进制文件

代理以两个二进制文件的形式，与中央的 `vanzik` 二进制文件一同发布：

| 二进制文件 | 角色 |
|------------------------------|-------------------------------------------------------|
| `vanzik` | 中央服务器（`server`、`validate`、`audit` 等） |
| `vanzik-mcp-gateway` | stdio 桥，MCP 宿主（Claude Desktop）的子进程 |
| `vanzik-llm-proxy` | HTTP 服务器，OpenAI/Anthropic 兼容调用方的 sidecar |

三者都位于 `cmd/` 之下：

```
cmd/vanzik/main.go
cmd/vanzik-mcp-gateway/main.go
cmd/vanzik-llm-proxy/main.go
```

每个 `cmd/vanzik-*/main.go` 都是**精简的入口点**。真正的逻辑位于 `pkg/mcpgw/` 和 `pkg/llmproxy/`。两者都不导入 `pkg/proxy`：服务器、审批队列和审计流水线保留在中央二进制文件中。

### 4.2 为什么不作为 `vanzik` 的子命令？

已确定的决策：三个独立的二进制文件。MCP 网关**必须**独立：MCP 客户端通过 `claude_desktop_config.json` 的 `command` 字段启动它，并将 stdin/stdout 专用于 JSON-RPC，这无法与同一进程中长期运行的 HTTP 守护进程共存。LLM 代理独立出来是为了故障隔离，并使 sidecar 部署能够发布代理修复，而无需重新部署中央服务器。版本通过 `bump-version.sh` 保持同步（§ 4.3）。

### 4.3 版本控制

三个二进制文件共用同一个发布版本。`bump-version.sh` 使用 sed 替换 `cmd/vanzik/main.go`、`cmd/vanzik-mcp-gateway/main.go`、`cmd/vanzik-llm-proxy/main.go` 以及 SDK 清单中的版本字符串。

`vanzik-mcp-gateway --version` 和 `vanzik-llm-proxy --version` 以与 `vanzik version` 相同的形式打印二进制文件的名称、版本和提交，例如 `vanzik-mcp-gateway 2.1.1 (0d2852e)`。线路层二进制文件使用 `--version` 标志，而不是 `version` 子命令。

### 4.4 相同的 `pkg/` 代码库

关键在于：只有**一个**策略引擎、**一种**审计格式、**一种**审批队列类型。两个代理二进制文件导入相同的包，并以不同方式进行配置。代理之间的实现偏差会使 CI 失败，因为 `pkg/` 测试会针对所有调用方运行。

---

## 5. 部署拓扑

### 5.1 仅限本地（开发者机器）

三个二进制文件都在 `127.0.0.1` 上。所有通信都通过回环接口进行。

```
vanzik server --port 8080 --dashboard --policy configs/default.yaml
vanzik-mcp-gateway --guard-url http://127.0.0.1:8080 --policy configs/default.yaml --upstream "fs:npx -y @modelcontextprotocol/server-filesystem /tmp"
vanzik-llm-proxy --listen 127.0.0.1:8081 --guard-url http://127.0.0.1:8080
```

智能体的环境：

```
OPENAI_BASE_URL=http://127.0.0.1:8081/v1
ANTHROPIC_BASE_URL=http://127.0.0.1:8081
```

请注意其中的不对称：OpenAI SDK 在 `OPENAI_BASE_URL` 之下追加路径，而代理注册的路径包含 `/v1` 段（`POST /v1/chat/completions`），因此该环境变量必须包含 `/v1`。Anthropic SDK 的约定正好相反：`ANTHROPIC_BASE_URL` 是*源（origin）*，由 SDK 自行追加 `/v1/messages`，因此该环境变量不得包含 `/v1` 后缀。

……而 Claude Desktop 的 `claude_desktop_config.json` 指向网关二进制文件。

### 5.2 单主机服务器

一台主机运行 `vanzik server`。网关和代理作为 sidecar 运行在同一主机上，或运行在面向智能体的主机上，并通过网络指向中央服务器的 `/v1/check`。请在中央服务器上设置 `--api-key`，并通过 `--api-key` 将其传递给每个网关/代理。

### 5.3 多租户（v0.6 中发布）

单个中央服务器为多个租户提供服务：

- 各租户的策略位于持久存储中，通过 `vanzik tenant put/list/rm` 管理（参见 [`CLI.md`](CLI.md#vanzik-tenantv06)），
- 请求通过 `/v1/t/{tenant}/…` 到达租户，
- 审批队列、限流器、成本核算和审计查询均按租户 ID 分片，
- 代理通过 `--tenant-id`（默认 `local`）标明其租户。

### 5.4 多节点（v1.0 中发布，PostgreSQL）

多个中央服务器副本可以共享状态（租户策略、审批、限流和成本消耗），方法是让 `--store-dsn` 指向同一个 PostgreSQL，并为每个副本提供 `--node-id`。每个节点对自己的 `/v1/check` 决策仍以内存为准（热路径绝不执行同步数据库调用）；后台对账器每隔 `--reconcile-interval`（默认 2s）合并其他节点的状态。因此，分布式限流/成本限制是有界超限的，而非全局严格，跨节点的审批可见性最多滞后一个间隔。参见 [`OPERATIONS.md`](OPERATIONS.md#多实例部署) 和 [`COMPATIBILITY.md`](COMPATIBILITY.md#拓扑)。

---

## 6. 故障模式

### 6.1 中央防护服务器（`vanzik server`）不可达

SDK 已经处理了这种情况（`fail-mode: deny|allow`）。为保持一致，两个代理采用**相同的**标志：

```
--fail-mode deny|allow|fail-closed-with-audit   (default: deny)
```

| 值 | `/v1/check` 失败时的行为 |
|-----------------------------|-----------------------------------------------------------|
| `deny` | 合成 `DENY`，其 `Rule="deny:<gateway>:fail_closed"`（LLM 代理发出 `deny:llm_api_proxy:fail_closed`；MCP 网关发出 `deny:gateway:fail_closed`）。智能体会看到拒绝。**默认值。** |
| `allow` | 合成 `ALLOW`，其 `Rule="allow:<gateway>:fail_open"`。**仅在受信任的开发环境中使用。** 需要显式选择：两个代理都不会在启动时记录该模式。 |
| `fail-closed-with-audit` | 合成 `DENY`，并使用**不同的** `Rule="deny:<gateway>:fail_closed_audit"`，使仪表盘能够将中央服务器中断事件与普通的 fail-closed 拒绝区分开来，**并将该拒绝追加到本地回退审计文件**（`--fail-audit-log`，默认 `vanzik-fail-audit.jsonl`，标准的 `audit.Entry` JSONL），使中断时段在没有中央服务器的情况下仍可重建。 |

与 `--fail-mode` 无关：当 `/v1/check` 以 2xx 应答，但带有**无法识别的决策字符串**时，两个代理都会以稳定的 `Rule="deny:<gateway>:invalid_response"`（`deny:llm_api_proxy:invalid_response` / `deny:gateway:invalid_response`）拒绝，使行为异常或版本不一致的中央服务器在仪表盘上可见，而不是静默放行。

SDK 提供相同的选择：Python 的 `fail_mode` 构造函数参数和 TypeScript 的 `failMode`（`"deny"` 为默认值；`"allow"` 则是供威胁模型将防火墙视为尽力而为的调用方显式选择退出）。

### 6.2 MCP 网关：下游子进程崩溃

以有上限的退避方式重连（1s → 2s → 5s → 30s → 60s，上限 60s）。该命名空间会被标记为已降级；设置该标志期间，`tools/list` 会排除其工具；`tools/call` 返回 JSON-RPC 错误 `-32002`（`tools/call: upstream "<ns>" unavailable`，data 为 `{"namespace": "<ns>"}`）。详情参见 `MCP_GATEWAY.md` § 7。

### 6.3 LLM API 代理：上游 OpenAI/Anthropic 返回 5xx 或超时

直接透传：5xx 会连同上游的状态码和响应体原样转发。错误不会转换为 Vanzik 形态的 JSON，因此智能体自身的重试/错误处理路径能够看到真实的上游响应。当上游不可达或超时时，代理以 `502` 和 `upstream error` JSON 响应体应答。

这两种情况都不会写入审计条目。代理只通过它为工具调用发出的 `/v1/check` 调用进行审计（§ 2.2），而失败的上游响应不携带可供检查的工具调用。

### 6.4 代理自身崩溃

就策略决策而言，两个代理都是无状态的。重启只会丢失进行中的管控上下文。MCP 网关的降级命名空间标志会被重置；LLM 代理的每流缓冲区会被丢弃（客户端的流会出错，由智能体重试）。

进行中的 `REQUIRE_APPROVAL` 记录位于**中央服务器的** ApprovalQueue 中，而不在代理中。重启代理不会丢失审批。

---

## 7. 配置一致性

两个二进制文件共用以下标志：

| 标志 | 含义 | 默认值 |
|-----------------------|----------------------------------------------------|------------------------|
| `--guard-url` | 中央服务器的 `/v1/check` base URL（未设置时取自 `VANZIK_URL` 环境变量） | `http://127.0.0.1:8080` |
| `--api-key` | 用于 `/v1/check` 的 Bearer 令牌（未设置时取自 `VANZIK_API_KEY` 环境变量，然后是 `vanzik setup` 保存的密钥） | 未设置（警告） |
| `--tenant-id` | 租户标头值 | `local` |
| `--fail-mode` | `deny` / `allow` / `fail-closed-with-audit` | `deny` |
| `--log-level` | `info` / `debug` | `info` |
| `--version` | 打印 `<name> <version> (<commit>)` 并退出 | — |

各代理特有的标志（上游、监听地址等）位于相应的文档中。

---

## 8. 健康状态与可观测性

这两个代理在此方面的接口差别很大：

- **LLM API 代理**注册 **`/healthz`**（注意：不是 `/health`），返回一个扁平的状态对象：

  ```json
  {
    "status": "ok",
    "version": "2.1.1",
    "transport": "llm_api_proxy",
    "uptime_s": 412
  }
  ```

  没有 `guard_reachable` 字段，也没有 `warnings` 数组。代理**不**暴露自己的 `/metrics` 端点；每个请求的指标通过中央服务器的 `/v1/check` 埋点产生（参见下文 § 8.1）。
- **MCP 网关**是一个 stdio JSON-RPC 二进制文件，**完全没有 HTTP 接口**：没有 `/health`，也没有 `/metrics`。运维人员通过该进程的 stderr 日志行进行检查。其健康状态隐含在宿主客户端（Claude Desktop、Cursor 等）是否报告网关存活之中。

### 8.1 指标实际位于何处

每个请求的管控指标在**中央服务器的** `/metrics` 端点上发出，并以 `Entry.Transport` 审计字段区分：

| 指标 | 来源 |
|--------------------------------------------------------------|-----------------------------------|
| `vanzik_checks_total` | 中央服务器 |
| `vanzik_request_duration_ms` | 中央服务器 |
| `vanzik_llmproxy_buffer_overflow_total` | LLM API 代理（进程本地） |
| `vanzik_llmproxy_streams_active` | LLM API 代理（进程本地） |

`vanzik_llmproxy_*` 序列在代理自身的进程中计数，而该进程不提供 `/metrics` 端点。由于 `pkg/metrics` 是一个共用的注册表，中央服务器的 `/metrics` 确实会列出全部八个序列，但始终为 0：服务器进程中没有任何东西使其递增。不要针对它们告警。可观测的代理行为（拒绝，以及表现为拒绝的溢出）会进入中央服务器的审计流及其他指标。

MCP 网关没有可供抓取的接口；其决策通过 `Entry.Transport == "mcp_gateway"` 呈现在中央服务器的审计流中。

---

## 9. 值得注意的共通决策

有几项共通的设计决策值得集中说明；各代理的专门文档涵盖了完整的细节。

1. **MCP 作用域双重检查**（`mcp_tool` + 映射到的作用域）默认启用，由 `--policy-mode strict|fast` 标志控制。双重检查会遵循现有的作用域规则，运维人员无需将其重复编写为 `mcp_tool` 规则。参见 `MCP_GATEWAY.md` § 4.4。

2. **LLM 代理对工具调用累积的缓冲上限**为每个内容块 1 MiB（`--max-buffer-bytes 1048576`）。任何更大的内容都会触发合成的拒绝回复。参见 `LLM_API_PROXY.md` § 5.6。

3. **MCP 网关的审批重新提交。** 当工具调用返回 `REQUIRE_APPROVAL` 且运维人员批准之后，客户端会重试，并在调用参数中回传 `_meta.dev.vanzik/approval_id`；网关会查找处理结果，然后转发（ALLOW）或拒绝（DENY）。`_meta` 命名空间前缀 `dev.vanzik/` 按照 MCP 规范的 `_meta` 规则予以保留。详情参见 `MCP_GATEWAY.md` § 6。

---

## 10. 参考资料（外部）

- **MCP 规范**：<https://modelcontextprotocol.io/specification/>（网关以 `2025-11-25` 为目标；Python SDK 适配器固定为较旧的 `2024-11-05`）。
- **Anthropic Messages API**：<https://platform.claude.com/docs/en/api/messages>。
- **OpenAI Chat Completions API**：<https://platform.openai.com/docs/api-reference/chat/create>（流式通信形态已在 `LLM_API_PROXY.md` § 5.1 中交叉核对）。
- **参考过的已有成果**（仅作架构参考）：sparfenyuk/mcp-proxy、MCP Inspector、LiteLLM、mitmproxy、go-mitmproxy。
