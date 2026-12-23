# MCP 网关

[English](../MCP_GATEWAY.md) | **简体中文**

`vanzik-mcp-gateway` 二进制文件在 MCP 宿主（Claude Desktop、Cursor、Cline、Continue、Zed）与一个或多个下游 MCP 服务器之间中转 JSON-RPC，并通过策略引擎管控每个 `tools/call`。它支持多上游配置、能力合并、带命名空间的工具、带退避的重连，以及带类型的 JSON-RPC 错误响应。

共通事项（二进制文件结构、审计 transport 标签、部署拓扑、故障模式标志）参见 [`docs/PROXY_ARCHITECTURE.md`](PROXY_ARCHITECTURE.md)。

---

## 1. 架构

```mermaid
flowchart TB
    accTitle: MCP 网关架构
    accDescr: 网关位于 MCP 宿主与其 MCP 服务器之间，并就每个工具调用向 Vanzik 服务器请求决策。
    host["MCP 宿主<br/>Claude Desktop、Cursor"]
    gateway["vanzik-mcp-gateway"]
    server["Vanzik 服务器<br/>策略、审批<br/>和审计"]
    local["本地<br/>MCP 服务器<br/>网关子进程"]
    remote["远程<br/>MCP 服务器"]
    host <-->|"基于 stdio 的 JSON-RPC"| gateway
    gateway <-->|"检查，决策"| server
    gateway <-->|"获准的调用<br/>stdio"| local
    gateway <-->|"获准的调用<br/>Streamable HTTP"| remote

    classDef neutral fill:#6b74821a,stroke:#6b7482
    classDef vanzik fill:#b4453f26,stroke:#b4453f,stroke-width:2px
    class host,local,remote neutral
    class gateway,server vanzik
```

网关按命名空间前缀进行路由，每个命名空间保持一个上游，并以退避方式重连失败的上游（§ 7）。它自身不评估策略，也不写入审计条目：中央服务器会针对每个 `POST /v1/t/<tenant>/check` 完成这两项工作。

网关是**单个 Go 进程**，有一个 stdio 输入（MCP 宿主）和 N 个 stdio 输出子进程（下游 MCP 服务器）。远程服务器也可以通过 `--upstream-http` 以 Streamable HTTP 访问（§ 8.5）。它**不**内嵌面向客户端流量的 HTTP 服务器：MCP 宿主始终使用 stdio。它会打开一个 HTTP 客户端，用于调用中央 Vanzik 服务器的 `/v1/check`。

### 1.1 为什么用 Go（而不是 Python）

Go 网关是中央服务器的瘦客户端：它读取策略文件只是为了 `tool_scope_map`，每个决策都是一次 HTTP `/v1/check` 调用。引擎、审批队列、审计日志和通知全部位于中央服务器。网关写入的唯一文件是在 `--fail-mode fail-closed-with-audit` 下的 `--fail-audit-log` JSONL。`plugins/python/vanzik/adapters/mcp.py` 中的 Python `GuardedMCPGateway` 仍保留，作为无法运行 Go 二进制文件的环境的备选。

---

## 2. CLI 接口

```
vanzik-mcp-gateway \
  --upstream "fs:npx -y @modelcontextprotocol/server-filesystem /tmp" \
  --upstream "github:docker run -i --rm -e GITHUB_PERSONAL_ACCESS_TOKEN ghcr.io/github/github-mcp-server" \
  --upstream "everything:npx -y @modelcontextprotocol/server-everything" \
  --guard-url http://127.0.0.1:8080 \
  --policy /etc/vanzik/policy.yaml \
  --api-key $VANZIK_API_KEY \
  --tenant-id local \
  --fail-mode deny \
  --log-level info
```

| 标志 | 可重复 | 含义 |
|---------------------|------------|-------------------------------------------------|
| `--upstream "<ns>:<cmd>"` | 是 | 下游 MCP 服务器。`ns` 是命名空间前缀；`cmd` 由网关自身的 `SplitCommandLine` 切分（仅支持双引号和 `\` 转义，不支持单引号、`$VAR` 展开或管道）。如果省略 `ns:`，命名空间默认为 `cmd` 中以空白字符分隔的第一个标记。 |
| `--upstream-http "<ns>:<url>"` | 是 | 通过 Streamable HTTP 访问的远程 MCP 服务器（§ 8.5）。`ns` 是必需的，并遵循 `--upstream` 的规则；命名空间在这两个标志之间必须唯一。URL 必须为 `https`，或指向 `localhost`、`127.0.0.1` 或 `[::1]` 的 `http`。URL 中的凭证会被拒绝；请使用 `--upstream-header`。 |
| `--upstream-header "<ns>:<Name>=<Value>"` | 是 | 在发往 `--upstream-http` 服务器 `ns` 的每个请求中附加的 HTTP 请求头。值中的 `${VAR}` 从网关的环境中读取，因此令牌可以放在客户端配置的 `env` 块中，而不是 `args` 中。未设置的变量、未知的或 stdio 的命名空间，以及由传输自身设置的请求头（`Accept`、`Content-Type`、`Mcp-Session-Id`、`MCP-Protocol-Version`……）都会报错。请求头的值绝不会被记录。 |
| `--guard-url` | 否 | 中央服务器 URL。回退到 `VANZIK_URL` 环境变量，然后是 `http://127.0.0.1:8080`。必须是带有主机的 `http`/`https` URL。 |
| `--api-key` | 否 | 用于 `/v1/check` 的 Bearer 令牌。回退到 `VANZIK_API_KEY` 环境变量，然后是 `vanzik setup` 保存的密钥，因此 MCP 客户端配置中不需要包含机密。 |
| `--tenant-id` | 否 | 默认 `local`。不能为空。 |
| `--fail-mode` | 否 | `deny` / `allow` / `fail-closed-with-audit`。默认 `deny`。`fail-closed-with-audit` 以不同的规则 `deny:gateway:fail_closed_audit` 拒绝，**并**将该拒绝记录到本地的 `--fail-audit-log` 文件。参见 [`PROXY_ARCHITECTURE.md`](PROXY_ARCHITECTURE.md) § 6.1。 |
| `--fail-audit-log` | 否 | 用于 `fail-closed-with-audit` 拒绝的本地 JSONL 回退审计文件。默认 `vanzik-fail-audit.jsonl`；为空则禁用。 |
| `--policy` | 否 | Vanzik 策略 YAML 的路径。使用 `--policy-mode strict`（默认）时**必需**。用于解析双重检查（`mcp_tool` + 映射到的作用域）的 `tool_scope_map` 覆盖。 |
| `--policy-mode` | 否 | `strict`（默认）或 `fast`。`strict` 需要 `--policy`，并在文件缺失/无效时以 fail-closed 方式处理；`fast` 只运行 `mcp_tool` 检查，从不查阅 `tool_scope_map`（`--policy` 为可选）。 |
| `--log-level` | 否 | stderr 的详细程度。默认 `info`。 |
| `--upstream-timeout` | 否 | 每帧的上游响应超时。默认 `30s`。 |
| `--reconnect-cap` | 否 | 尝试重启已退出的上游，或再次连接不可达的 `--upstream-http` 服务器时，两次尝试之间的最长等待时间。等待时间依次增长为 1s、2s、5s、30s、60s，并在此值处停止。默认 `60s`。 |
| `--version` | 否 | 打印版本并退出。在解析任何其他标志之前检查，因此无需 `--upstream` 即可使用。 |

网关只接受标志。多余的单词会报错（退出码 2），而不会被忽略：`vanzik-mcp-gateway version` 会应答 `did you mean --version?`，而未加引号的 `--upstream fs:npx … /tmp` 会报告丢失的 `/tmp`，而不是在没有它的情况下启动服务器。请为每个 `--upstream` 命令加上引号。

远程 MCP 服务器以同样的方式加入，其令牌取自环境变量：

```
DOCS_TOKEN=... vanzik-mcp-gateway \
  --upstream "fs:npx -y @modelcontextprotocol/server-filesystem /tmp" \
  --upstream-http "docs:https://mcp.example.com/mcp" \
  --upstream-header 'docs:Authorization=Bearer ${DOCS_TOKEN}' \
  --policy /etc/vanzik/policy.yaml
```

宿主仍通过 stdio 与网关通信。它的工具显示为 `docs:<tool>`，并与任何其他命名空间一样受到管控。

Stdout 专用于 JSON-RPC。所有日志都写入 stderr；MCP 规范明确允许这样做（宿主可以捕获或忽略它）。

---

## 3. 协议协商

### 3.1 支持的 MCP 协议版本

```go
var SupportedProtocolVersions = []string{
    "2025-11-25", // current spec, default
    "2025-06-18", // adds the MCP-Protocol-Version HTTP header
    "2025-03-26", // streamable HTTP era
    "2024-11-05", // legacy stdio (still common in the field)
}
```

Python SDK 适配器固定为 `2024-11-05`（`plugins/python/vanzik/adapters/mcp.py` 中的 `MCP_PROTOCOL_VERSION`）。Go 网关有意接受更广的版本集，使其能够位于较新的客户端与较旧的下游之间（反之亦然）。

### 3.2 初始化握手

顺序：

1. 宿主通过 stdio 向网关发送 `initialize`：
   ```json
   {
     "jsonrpc": "2.0",
     "id": 1,
     "method": "initialize",
     "params": {
       "protocolVersion": "2025-11-25",
       "capabilities": { "roots": { "listChanged": true } },
       "clientInfo": { "name": "Claude Desktop", "version": "1.x" }
     }
   }
   ```
2. 网关选取 **`SupportedProtocolVersions` 中 ≤ 所请求版本的最高版本**。如果所请求的版本早于网关支持的最低版本，则返回 MCP 生命周期文档所规定的 JSON-RPC 错误：
   ```json
   {
     "jsonrpc": "2.0", "id": 1,
     "error": {
       "code": -32602,
       "message": "Unsupported protocol version",
       "data": { "supported": ["2025-11-25","2025-06-18","2025-03-26","2024-11-05"], "requested": "1999-01-01" }
     }
   }
   ```
3. 网关以协商后的版本将 `initialize` 转发到**每个已配置的上游**。如果任何上游返回不同的版本（下游固定在较旧版本），网关会将会话降级到最低的共同版本，并记录 WARN。
4. 网关向宿主返回自己的 `initialize` 响应：
   ```json
   {
     "jsonrpc": "2.0",
     "id": 1,
     "result": {
       "protocolVersion": "2025-11-25",
       "serverInfo": { "name": "vanzik-mcp-gateway", "version": "2.1.1" },
       "capabilities": {
         "tools": { "listChanged": true }
       }
     }
   }
   ```
   网关**不会**假装自己是下游：其 `serverInfo` 始终将其标识为 `vanzik-mcp-gateway`。
5. 宿主发送 `notifications/initialized` 通知（没有 id，没有响应）。网关将其转发到每个上游。

   只有 `notifications/*` 方法可以在没有 id 的情况下发送。任何其他没有 id 的帧（例如没有 id 的 `tools/call`）都会被丢弃并记录：如果转发，它就会未经策略检查而到达上游。通知在后台发送到上游，因此缓慢的上游不会阻塞宿主的下一个请求。

### 3.3 能力合并

网关返回给宿主的 `capabilities` 是各下游能力的**并集**，再与网关自身能够忠实代理的能力取交集。

| 能力 | 网关行为 |
|------------------|------------------------------------------------------------|
| `tools` | 始终通告。`listChanged: true`：网关会将上游的 `notifications/tools/list_changed` 转发给宿主，因此当任何上游的工具集发生变化时，客户端会重新拉取 `tools/list`。 |
| `resources` | **被屏蔽，从不通告**，即使上游支持也是如此。`resources/*` 路由尚未实现，如果通告它，宿主就会看到一些资源，而每个 `resources/read` 都会以 `-32601 MethodNotFound` 拒绝。 |
| `prompts` | **被屏蔽，从不通告**，理由与 `resources` 相同（`prompts/*` 路由尚未实现）。 |
| `logging` | 始终通告；网关将 `logging/setLevel` 转发到每个上游。 |
| `completions` | 不通告。 |

---

## 4. 多上游路由

### 4.1 命名空间前缀

每个 `--upstream "<ns>:<cmd>"` 注册一个命名空间。来自该上游的工具名在呈现给宿主时会带上前缀 `<ns>:<toolname>`。

选择冒号作为分隔符，是因为 MCP 工具名规范（`2025-11-25/server/tools`）明确允许 `_`、`-`、`.` 以及 ASCII 字母数字。冒号**不**在“应当（SHOULD）”允许的集合中，因此它能毫无歧义地表明该前缀是由网关注入的。

> **设计说明：冒号与点号。** MCP 工具名的 SHOULD 集合为 `[A-Za-z0-9._-]`。点号是允许的，有时也被上游服务器使用（例如规范示例中的 `admin.tools.list`）。使用 `.` 作为前缀分隔符会与此类上游产生歧义。冒号很醒目，而且规范对允许的字符集只使用了 SHOULD，因此这是一种受控的偏离。

### 4.2 `tools/list` 聚合

```json
// host → gateway
{ "jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": {} }
```

网关将 `tools/list` 扇出到每个健康的上游（跳过已降级的命名空间，参见 § 7）。它会收到 N 个响应，每个响应都有自己的 `result.tools` 数组，然后为每个工具加上名称前缀并拼接这些数组，从而完成合并。

```json
// gateway → host
{
  "jsonrpc": "2.0", "id": 2,
  "result": {
    "tools": [
      { "name": "fs:read_file",     "description": "...", "inputSchema": {...} },
      { "name": "fs:write_file",    "description": "...", "inputSchema": {...} },
      { "name": "github:list_issues", "description": "...", "inputSchema": {...} }
    ]
  }
}
```

`description` 和 `inputSchema` 原样传递。

网关不对宿主进行分页。它会忽略宿主的 `params.cursor`，并行询问每个健康的上游，沿着每个上游的 `nextCursor` 前进直到该上游没有更多页面（每个上游最多 64 页），然后在一个没有 `nextCursor` 的列表中返回所有工具。列表中命名空间的顺序不固定。停机或返回错误的上游不会包含在列表中（错误会写入网关的日志）；自身名称包含 `:` 的上游工具会被跳过，因为它会与命名空间前缀冲突。

### 4.3 `tools/call` 路由

```json
// host → gateway
{
  "jsonrpc": "2.0", "id": 3, "method": "tools/call",
  "params": { "name": "fs:read_file", "arguments": { "path": "/tmp/x" } }
}
```

网关：

1. 在**第一个** `:` 处拆分名称。左侧 = 命名空间；右侧 = 上游工具名。
2. 如果没有 `:`，或命名空间与已配置的上游不匹配：返回 `-32602 Invalid params: unknown namespace`。
3. 运行策略检查（参见 § 4.4）。
4. 为 `ALLOW` 时，改写请求以去掉前缀，并转发到上游：
   ```json
   { "jsonrpc": "2.0", "id": 3, "method": "tools/call",
     "params": { "name": "read_file", "arguments": { "path": "/tmp/x" } } }
   ```
5. 将上游的响应**原样**传回宿主。

### 4.4 策略映射：双重检查决策

```mermaid
flowchart TB
    accTitle: strict 模式下 tools/call 的生命周期
    accDescr: 仅当命名空间可达、参数不冲突，并且每项策略检查都返回 ALLOW 时，调用才会被转发。
    request["来自宿主的 tools/call"]
    route["按命名空间查找<br/>MCP 服务器"]
    alias["查找相互冲突的<br/>参数名"]
    first["检查 1<br/>mcp_tool 作用域"]
    second["检查 2<br/>映射到的作用域"]
    failed["JSON-RPC 错误"]
    refused["拒绝：<br/>isError 结果"]
    forward["转发到<br/>MCP 服务器"]
    request --> route
    route -->|"未知<br/>或停机"| failed
    route -->|"已找到"| alias
    alias -->|"冲突：DENY"| refused
    alias -->|"无"| first
    first -->|"非 ALLOW"| refused
    first -->|"ALLOW，工具位于<br/>tool_scope_map"| second
    first -->|"ALLOW，<br/>未映射"| forward
    second -->|"非 ALLOW"| refused
    second -->|"ALLOW"| forward

    classDef neutral fill:#6b74821a,stroke:#6b7482
    classDef vanzik fill:#b4453f26,stroke:#b4453f,stroke-width:2px
    classDef allow fill:#2da44e26,stroke:#2da44e,stroke-width:2px
    classDef deny fill:#e5534b26,stroke:#e5534b,stroke-width:2px
    class request,failed neutral
    class route,alias,first,second vanzik
    class forward allow
    class refused deny
```

**建议：默认进行双重检查。** 每个 `tools/call` 会产生**两次** `Engine.Check` 调用，每次都是发往中央服务器的 `/v1/check` 请求：

- 一次使用 `scope: "mcp_tool"`、`command: "<ns>:<toolname>"`，每个参数位于 `meta["arg_<key>"]` 中（参见 § 5）。
- 如果工具名（或其参数）映射到现有作用域，则另一次使用**映射到的作用域**。例如：
  - 带有 `path: "/etc/passwd"` 的 `fs:read_file` → 还会检查 `scope: "filesystem"`、`path: "/etc/passwd"`、`action: "read"`。action 来自工具名中的动词：搜索和目录树工具（`search_files`、`directory_tree`）同样属于读取。
  - 带有 `paths: ["/tmp/a", "/etc/passwd"]` 的 `fs:read_multiple_files` → `paths` 数组的每个条目进行一次 `filesystem` 检查。
  - 带有 `url: "https://api.github.com/..."` 的 `github:fetch_url` → 还会检查 `scope: "network"`、`url: ...`、`domain: "api.github.com"`。

**只有当每项检查都返回 ALLOW 时**，所转发的操作才会继续。只要有任何一项拒绝，调用就被拒绝。只要有任何一项需要审批，调用就需要审批，并使用最先触发的那个审批。

每个映射作用域所读取的参数名列于 [`POLICY_REFERENCE.md`](POLICY_REFERENCE.md#各映射作用域的字段投影)，按尝试的顺序排列；LLM API 代理读取相同的参数名。

**每个字段只检查一个参数。** 映射检查携带一个路径、一个 URL、一条命令：以该列表中第一个非空的名称为准，其他参数不会被检查。因此，命令优先取自 `command` / `cmd` / `script` / `code`，其次才是工具名加 `args`；域名优先取自 `url` / `uri` / `endpoint` / `target_url` 的主机，其次才是任何 `domain` / `host` / `hostname` 参数。如果文件系统调用同时携带路径类名称（`path`、`file_path`、`notebook_path`、`filepath`、`target`、`target_path`、`filename`、`file`）和目标或源（`destination`、`src`、`dst`），则只针对路径类名称进行检查。在目标与源之间，`destination` 先于 `src` 检查，`src` 先于 `dst` 检查。只有 `paths` 数组会逐个条目检查。

**相互冲突的别名会被拒绝。** 多个名称可以提供同一个字段（例如 `command` / `cmd` / `script` / `code`）。如果已映射的调用将其中两个设置为不同的非空字符串，例如 `{"command": "ls", "cmd": "rm -rf /"}`，检查会看到其中一个，而工具可能读取另一个，因此网关会在任一检查之前以规则 `deny:gateway:conflicting_argument_alias` 拒绝该调用，无论 `--fail-mode` 如何设置。规则和理由会指明冲突的键，但不包含它们的值。该拒绝通过 `POST /v1/audit` 记录，条目的请求会像其他任何网关条目一样携带参数；当中央服务器设置了密钥时，请为网关提供 `--api-key`，否则该记录会被拒绝，只会写入日志。移动操作的 `src` 和 `dst` 是不同的字段，可以不同。

#### 4.4.1 为什么需要双重检查

运维人员会编写现有的作用域规则：

```yaml
- scope: filesystem
  deny:
    - action: read
      paths: ["/etc/**", "/root/**"]
    - action: write
      paths: ["/etc/**", "/root/**"]
```

文件系统路径规则需要 `action`（`read`、`write` 或 `delete`）；没有它，规则不会匹配任何内容。

……他们希望这些规则在各种情况下都适用，无论智能体是通过 SDK、LLM 代理的工具调用提取，**还是** MCP 的 `fs:read_file` 访问 `/etc/passwd`。单次检查（仅 mcp_tool）会打破这一预期：运维人员不得不将每条文件系统规则重复编写为 `mcp_tool` 规则。双重检查无需重复即可遵循现有规则。

#### 4.4.2 开销：每个工具调用两次 Engine.Check

在 [`SLO.md`](SLO.md#基线在-v050-上采集仍是记录在案的下限) 的微基准测试基线中（AMD Ryzen 7 5800X），一次 `Engine.Check` 在允许路径上平均 ≈ 285 ns，在 100 条 allow 规则之后的拒绝上平均 ≈ 216 ns。第二次检查增加的时间大致与此相当，远低于与下游 MCP 服务器之间的网络往返时间。这一开销可以接受。

#### 4.4.3 可配置，但默认开启

```
vanzik-mcp-gateway --policy-mode strict   # dual-check (default)
vanzik-mcp-gateway --policy-mode fast     # single-check (mcp_tool only)
```

`fast` 模式以 `scope: "mcp_tool"` 分派一次检查，从不查阅 `tool_scope_map`，因此只有 `mcp_tool` 规则适用，文件系统、网络和 shell 规则都不会看到该调用。这就是默认使用 `strict` 的原因。

#### 4.4.4 工具作用域映射表

映射只来自策略的 `tool_scope_map`；网关**没有内置表**。不匹配任何条目的工具仅在 `mcp_tool` 下检查（见下文）。

`tool_scope_map` 是**顶层列表**（与 `rules:` 同级；为什么是列表而不是 map，参见 [`POLICY_REFERENCE.md`](POLICY_REFERENCE.md#tool_scope_map)）：

```yaml
tool_scope_map:
  - pattern: "fs:read_file"
    scope: filesystem
  - pattern: "fs:write_file"
    scope: filesystem
  - pattern: "fetch:*"        # the fetch tool's `url` arg gives the network check a domain
    scope: network
  - pattern: "*:execute_*"
    scope: shell
```

首个匹配项生效，按列表顺序；请将更具体的模式放在前面。

**没有**匹配任何映射的工具只在 `mcp_tool` 下检查；希望对未知工具默认拒绝的运维人员可以这样写：

```yaml
rules:
  - scope: mcp_tool
    deny:
      - pattern: "*:*"            # belt-and-braces deny-all
    allow:
      - pattern: "fs:read_*"      # explicit allowlist
```

### 4.5 示例策略（完整）

```yaml
version: "1"
name: "mcp-gated"

rules:
  # MCP-aware deny-list at the tool-name level
  - scope: mcp_tool
    deny:
      - pattern: "github:delete_*"
      - pattern: "fs:write_file"
        conditions:
          # The deny fires only after an fs:read_* was allowed in the
          # last 5m: a read-then-write in one session is blocked. With no
          # prior read the rule doesn't match, and the write falls
          # through to the default DENY (nothing below allows it).
          - require_prior: "fs:read_*"
            time_window: "5m"
    require_approval:
      - pattern: "*:execute_*"
    allow:
      - pattern: "fs:read_*"
      - pattern: "everything:*"

  # Existing filesystem rules apply via the dual-check
  - scope: filesystem
    deny:
      - action: read
        paths: ["/etc/**", "/root/**", "/.ssh/**"]
      - action: write
        paths: ["/etc/**", "/root/**", "/.ssh/**"]
    allow:
      - action: read
        paths: ["/tmp/**"]
      - action: write
        paths: ["/tmp/**"]

  - scope: network
    deny:
      - domain: "169.254.169.254"     # cloud metadata
    allow:
      - domain: "api.github.com"

tool_scope_map:
  - pattern: "fs:read_file"
    scope: filesystem
  - pattern: "fs:write_file"
    scope: filesystem
  - pattern: "fetch:*"        # the fetch tool's `url` arg gives the network check a domain
    scope: network
```

---

## 5. 审计形态

网关不写入自己的审计日志。它发出的每次 `/v1/check` 调用都像其他任何检查一样由中央服务器审计，因此条目会以 `transport: "mcp_gateway"` 写入服务器的审计日志。条目不会合并：strict 模式下映射到某个作用域的 `tools/call` 会写入**两条**条目，一条用于 `mcp_tool` 检查，一条用于映射作用域检查（对于 `paths` 数组，每个路径一条）。如果 `mcp_tool` 检查不允许，则映射检查永远不会运行，只有一条条目。`fast` 模式下的调用，或未映射到任何作用域的调用，写入一条条目。

来自 Claude Desktop、对 `/tmp/x` 的已映射 `fs:read_file` 会写入以下两条条目：

```json
{
  "timestamp": "2026-05-06T12:34:56.789Z",
  "session_id": "mcp-gateway:Claude Desktop",
  "agent_id": "mcp-gateway:Claude Desktop",
  "request": {
    "schema_version": "v1",
    "scope": "mcp_tool",
    "command": "fs:read_file",
    "agent_id": "mcp-gateway:Claude Desktop",
    "session_id": "mcp-gateway:Claude Desktop",
    "meta": {
      "arg_path": "/tmp/x",
      "gateway_connection": "3f9c0a1b2d4e5f60",
      "namespace": "fs",
      "tool_name": "read_file",
      "transport": "mcp_gateway"
    }
  },
  "result": {
    "schema_version": "v1",
    "decision": "ALLOW",
    "reason": "Allowed by mcp_tool rule",
    "matched_rule": "allow:mcp_tool:fs:*"
  },
  "duration_ms": 0,
  "transport": "mcp_gateway"
}
{
  "timestamp": "2026-05-06T12:34:56.790Z",
  "session_id": "mcp-gateway:Claude Desktop",
  "agent_id": "mcp-gateway:Claude Desktop",
  "request": {
    "schema_version": "v1",
    "scope": "filesystem",
    "action": "read",
    "command": "fs:read_file",
    "path": "/tmp/x",
    "agent_id": "mcp-gateway:Claude Desktop",
    "session_id": "mcp-gateway:Claude Desktop",
    "meta": {
      "arg_path": "/tmp/x",
      "gateway_connection": "3f9c0a1b2d4e5f60",
      "namespace": "fs",
      "tool_name": "read_file",
      "transport": "mcp_gateway"
    }
  },
  "result": {
    "schema_version": "v1",
    "decision": "ALLOW",
    "reason": "Allowed by filesystem rule",
    "matched_rule": "allow:filesystem:read"
  },
  "duration_ms": 0,
  "transport": "mcp_gateway"
}
```

两条条目携带相同的 meta：`namespace`、`tool_name`、`transport`、`gateway_connection`、`approval_id`（在携带它的重试上）、`args_digest`（§ 6.2），以及每个工具参数对应一个 `arg_<key>`。字符串参数按原样存储；任何其他值以 JSON 编码。只有映射条目具有从参数投影而来的 `path`、`url`、`domain` 或 `action`（§ 4.4）。

`arg_<key>` 的值在写入条目之前由中央服务器**脱敏**（`vanzik serve --audit-redact`，默认开启），通过 `pkg/notify.DefaultRedactor` 以及策略的 `notifications.redaction.extra_patterns` 进行。Bearer 令牌、AWS 密钥、GitHub 令牌、Slack 令牌、`key=value` 形式的机密模式、`sk-…` 和 Google API 密钥、JWT、PEM 私钥以及 `Authorization` / `x-api-key` 请求头的值都会被清除。这些模式匹配 `key=value`，而不匹配单独的值，因此网关自身会将名称中包含 `password`、`token`、`secret`、`api_key`、`apikey` 或 `auth` 的参数以 `[REDACTED]` 发送，与 LLM API 代理的做法相同。`args_digest` 取自真实值。

`session_id` 来自 MCP 客户端的名称（`mcp-gateway:<name>`），因此运行同一客户端的两个宿主共享一个会话及其 `cost.max_per_session` 预算。为了区分它们，每个网关进程会在启动时选取一个随机 ID，并在每次检查时将其作为 `meta.gateway_connection` 发送；会话 ID 不变。仪表盘的会话回放会在每条条目下显示它。

仪表盘会在审计信息流中呈现 `transport: "mcp_gateway"` 标签（蓝色），区别于 `sdk`（绿色）和 `llm_api_proxy`（紫色）。

---

## 6. 审批流程

### 6.1 首次调用（没有审批 ID）

宿主发送 `tools/call`。网关运行策略检查。结果 = `REQUIRE_APPROVAL`，带有 `approval_id="ap_<32hex>"` 和 `approval_url="http://127.0.0.1:8080/v1/approve/ap_..."`（POST 处理端点；人工在仪表盘 `/dashboard` 上批准）。

网关返回：

```json
{
  "jsonrpc": "2.0", "id": 3,
  "result": {
    "content": [{
      "type": "text",
      "text": "[Vanzik] Action requires approval.\nReason: <reason>\nApproval ID: ap_<hex>\nApprove at: http://127.0.0.1:8080/v1/approve/ap_<hex>"
    }],
    "isError": true
  }
}
```

`isError: true` 符合规范中对工具执行错误的定义。语言模型会将其视为工具错误，并进行重试（参见 § 6.2），或将 URL 呈现给用户。

### 6.2 携带审批 ID 重试

MCP 规范对 `_meta` 的保留使这一做法很清晰。运维人员在仪表盘上批准之后，模型重试相同的 `tools/call`，并填入 `_meta.dev.vanzik/approval_id`：

```json
{
  "jsonrpc": "2.0", "id": 4, "method": "tools/call",
  "params": {
    "name": "fs:write_file",
    "arguments": { "path": "/tmp/output.txt", "content": "..." },
    "_meta": { "dev.vanzik/approval_id": "ap_<hex>" }
  }
}
```

该往返在网关上是单跳且无状态的，事实由中央服务器持有：

1. 网关将 `_meta["dev.vanzik/approval_id"]` 作为 `/v1/check` 请求体的顶层 `approval_id` 发送，同时也作为 `meta.approval_id` 发送，使审计条目能够显示它。
2. 中央服务器看到非空的 `approval_id` 时，会在运行策略*之前*查阅其审批队列：
   - **resolved=true && decision=ALLOW** → 返回 `decision: ALLOW, matched_rule: "allow:approved"`。审计日志将其记录为带有 `transport: "mcp_gateway"` 标签的单独条目，使调查人员能够区分人工批准的流量与策略允许的流量。
   - **resolved=true && decision=DENY** → 返回 `decision: DENY, matched_rule: "deny:approved"`。桥接层会将其连同运维人员的理由作为工具错误呈现。
   - **resolved=false**（仍待处理）→ 返回*相同的* `approval_id` 和 `approval_url`，使轮询客户端继续等待，而不会产生重复的队列条目。
   - **未知 ID**（拼写错误 / 已过期 / 租户错误）→ 落入正常的策略评估。猜测 ID 的攻击者一无所获；持有过期 ID 的诚实调用方会得到正确的策略执行。
   - **不同的调用** → 落入正常的策略评估，在策略有要求时请求新的审批。该 ID 只涵盖已获批准的调用：相同的智能体、作用域、工具和投影字段，以及相同的参数。网关会发送 `meta.args_digest`，即工具名及其转发到上游的参数的带密钥摘要，服务器只对摘要相同的重试认可该 ID。键的顺序不会改变它；任何参数值的变化都会改变它，包括审计条目中显示为已脱敏的值。

摘要密钥由 `--api-key` 派生，因此审批在网关重启后仍然有效，并可经由共享该密钥的任何网关使用。没有 `--api-key` 时，密钥按进程随机生成，重启后的重试会再次请求审批。

重试时，网关从不直接查询 `/v1/status/{id}`；该端点保留给轮询的 SDK 客户端。双重检查模式（mcp_tool + 映射到的作用域）会在两次调用中都保留审批 ID，因此无论策略当初用哪个作用域要求审批，已处理的审批都会使其直接得出结果。

保留的 `_meta` 前缀 `dev.vanzik/` 遵循 MCP `2025-11-25` 的 `_meta` 规则：反向 DNS 风格的标签，即推荐的形式。我们**不**使用 `io.modelcontextprotocol/` 或 `dev.mcp/`，它们明确保留给 MCP 自身。

### 6.3 为什么由客户端提供 ID（而不是使用进程内状态）

每个 MCP 宿主对应一个网关进程，而中央的 `ApprovalQueue` 位于中央服务器。如果我们在网关上以进程内的调用签名作为审批的键，那么网关每次重启都会丢失映射。通过 `_meta` 回传 ID 可以安全地应对重启，并且只要负载均衡器之后的多个网关实例共享 `--api-key`（`args_digest` 密钥由其派生；§ 6.2），就无需在它们之间进行同步。

---

## 7. 重连策略

当 stdio 上游的 stdout 到达 EOF 或进程退出时，该上游即为降级状态。网关按以下退避方式重启它（`--reconnect-cap` 设置最长等待时间）：

```go
backoff := []time.Duration{
    1 * time.Second,
    2 * time.Second,
    5 * time.Second,
    30 * time.Second,
    60 * time.Second,
}
// Capped at backoff[len-1] for subsequent retries.
```

处于降级状态时：

- `tools/list` 聚合会**排除**该命名空间的工具（客户端看不到它们，因此模型无法尝试调用它们）。
- 对已降级命名空间的 `tools/call` 会返回网关自己的错误码 `-32002`：
  ```json
  {
    "jsonrpc": "2.0", "id": ...,
    "error": { "code": -32002,
               "message": "tools/call: upstream \"<ns>\" unavailable",
               "data": { "namespace": "<ns>" } }
  }
  ```
- 网关没有健康端点，而中央服务器的 `/v1/health` 对网关的上游一无所知。降级只会显示在网关的 stderr 日志中。

恢复：当子进程重启并重新完成 `initialize` 后，下一次 `tools/list` 聚合会重新包含其工具。永久损坏的上游会保持降级状态，每个上限间隔最多重试一次。

`--upstream-http` 服务器没有可监视的进程。当无法到达它时即为降级：连接失败或 HTTP 502/503/504。触及 `--upstream-timeout` 的缓慢回复，或任何其他 HTTP 错误，只会使该次调用失败。处于降级状态时，会按照相同的退避计划重放缓存的 `initialize`，直到服务器应答。首次 `initialize` 则全部计入：如果宿主连接时服务器停机、在冷启动期间超时，或以任何 HTTP 错误应答，则该服务器处于降级状态，并在其应答后加入会话。恢复时，网关会向宿主发送 `notifications/tools/list_changed`，使其重新拉取该命名空间的工具。

---

## 8. 通信格式细节

### 8.1 Stdio 分帧

按照规范：以换行分隔的 UTF-8 JSON。任何 JSON-RPC 消息中**都不得有内嵌换行**。网关：

- 将传入帧的上限设为 4 MiB（工具参数 JSON 确实可能很大）。过大的帧会被丢弃，在能够读取其 id 时以 `-32600` 应答，网关继续运行。
- 在同一把锁下，将每个帧连同 `\n` 终止符完整写入 stdout，因此并发响应绝不会交错。

### 8.2 JSON 解析错误

宿主 stdin 上格式错误的帧**不会使网关崩溃**：

```go
for scanner.Scan() {
    line := scanner.Bytes()
    if len(bytes.TrimSpace(line)) == 0 { continue }
    var msg JSONRPCFrame
    if err := json.Unmarshal(line, &msg); err != nil {
        log.Printf("WARN dropping malformed frame: %v", err)
        continue
    }
    g.dispatch(msg)
}
if err := scanner.Err(); err != nil {
    // I/O failure — treat as host disconnect, run shutdown
}
```

根据 JSON-RPC 2.0 规范，我们*可以*发出 `-32700 Parse error` 响应，但格式错误的帧甚至可能没有可解析的 id，因此网关会像 Python 适配器一样静默丢弃它。

### 8.3 并发模型

每个 `tools/call` 并发运行；其他方法（`initialize`、`tools/list`、`ping`）按到达顺序处理。每个上游请求都会获得一个网关内部 id，用于将上游的响应路由回等待中的调用。上游的 stderr 会写入网关的日志。

### 8.4 取消

当宿主发送 `notifications/cancelled` 时，网关会将该通知广播到每个健康的上游。**目前这是一个尽力而为的空操作。** 该通知的 `params.requestId` 位于宿主的 id 空间中，但网关在将每个请求发送到上游之前，都会将其 id 改写为网关内部 id。因此，转发的取消通知永远不会匹配进行中的上游请求，上游也无法据此采取行动。网关也**不会**取消等待响应的 goroutine：`tools/call` 会在上游运行到完成（或达到 `--upstream-timeout`），其响应仍会交付给宿主，而已经取消的宿主可能会忽略它。不会写入 `CANCELLED` 审计条目。

真正的取消需要一个宿主↔上游的请求 id 映射，使网关能够在发出时转换 `requestId`；目前尚未实现。

### 8.5 Streamable HTTP 上游

`--upstream-http` 服务器使用 MCP Streamable HTTP 传输（协议修订版 `2025-06-18`，`basic/transports`）。网关：

- 将每条 JSON-RPC 消息以 POST 方式发送到唯一的 MCP 端点，带有 `Content-Type: application/json` 和 `Accept: application/json, text/event-stream`，以及 `--upstream-header` 请求头。
- 将请求的回复读取为一个 JSON 对象或一个 SSE 流。在流上，通知和由服务器发起的请求可能在响应之前到达；其处理方式与 stdio 相同（只有 `notifications/tools/list_changed` 会到达宿主，服务器请求会被丢弃）。行可以以 CRLF、LF 或单独的 CR 结尾，开头的字节顺序标记会被跳过。行和事件的上限为 4 MiB；过大的事件会被丢弃，流继续进行。
- 保留 `initialize` 响应中的 `Mcp-Session-Id`，并在之后的每个请求中连同 `MCP-Protocol-Version: <negotiated version>` 一起发送。通知期望得到 `202 Accepted`。
- 对携带会话 ID 的请求，将 HTTP 404 视为会话已过期：它会依据缓存的 `initialize` 启动新会话，并重试该请求一次。合规的服务器只会对其未处理的消息应答 404；不合规的服务器可能在应答之前已经运行了该调用，此时重试会使其运行两次。如果无法启动新会话，则该上游处于降级状态（§ 7）。
- 打开可选的 GET 流，用于接收在任何请求之外发送的通知；`405` 会将其关闭。
- 网关关闭时，发送带有会话 ID 的 `DELETE`。
- 不跟随重定向（net/http 会将自定义请求头，也就是令牌，转发到另一主机），也绝不记录请求头的值或 URL。

---

## 9. 测试策略

测试位于 `pkg/mcpgw`。端到端测试（`at_*_test.go`）针对由 `pkg/mcpgw/testdata/stub_server` 构建的桩 MCP 服务器驱动完整会话，因此不需要网络；它们随 `go test ./...` 运行，并在 `-short` 下跳过。

---

## 10. 目前不在范围内

- **`resources/*` 和 `prompts/*` 不会被路由。** 网关分派 `initialize`、`tools/list`、`tools/call`、`ping` 和 `logging/setLevel`；其他每个方法，包括所有 `resources/*` 和 `prompts/*` 请求，都会得到 `-32601 MethodNotFound`。`resources` 和 `prompts` 能力还会在 `initialize` 响应中**被屏蔽**（§ 3.3），因此宿主绝不会提供它们。以 `#mcp-resources` 跟踪。
- **不支持由服务器发起的请求。** MCP 允许服务器向客户端反向发起请求（`sampling/createMessage`、`roots/list`、`elicitation/create`）。网关是只处理工具的防火墙：来自上游的此类帧携带 `id` + `method`，不匹配任何待处理的响应，因此会被丢弃（以 Info 级别记录）。宿主永远看不到它，因此依赖由服务器发起的流程的下游，会在该功能上表现为挂起，而其工具仍正常工作。
- **`notifications/cancelled` 是尽力而为的空操作**：网关无法将宿主空间的 `requestId` 映射到进行中的上游请求。参见 § 8.4。
- **宿主一侧的 Streamable HTTP。** 宿主始终通过 stdio 与网关通信。上游可以是 stdio（`--upstream`）或 Streamable HTTP（`--upstream-http`，§ 8.5）。
- **恢复中断的 HTTP 事件流。** 网关忽略 SSE 事件 ID，从不发送 `Last-Event-ID`。如果服务器在响应之前断开了 POST 的事件流，该调用会失败；宿主可以重试。
- **较旧的 HTTP+SSE 传输**（协议 `2024-11-05`，SSE 与 POST 端点分离）。`--upstream-http` 只支持 Streamable HTTP。
- **上游通知会合并。** 每个上游逐条将其通知投递给宿主，丢弃已在等待投递的方法，并且最多保存 16 个不同的方法。因此，大量发送 `notifications/tools/list_changed` 的服务器只会让宿主重新拉取一次，而不是每条消息一次。桥接层只转发 `tools/list_changed`，它是“重新拉取列表”的提示，因此不会丢失信息。
- 按上游限流。中央服务器的限流器适用，但在 `tools/list` 上大量发送的异常下游仍会造成影响。

---

## 11. 客户端集成

Vanzik 为用户群最大的五个 MCP 客户端提供了可用的配置。每个 `examples/<client>-config.json` 都是可供复制粘贴的权威版本，并各有一份同级的 `<client>-config.md`，其中包含特定于操作系统的配置文件路径、来源文档 URL 和验证清单。最快的端到端流程是 [`docs/QUICKSTART_MCP.md`](QUICKSTART_MCP.md)。

| 客户端 | 示例 | 配置文件路径 |
|---|---|---|
| Claude Desktop | [`examples/claude-desktop-config.json`](../../examples/claude-desktop-config.json) | macOS `~/Library/Application Support/Claude/claude_desktop_config.json` • Windows `%APPDATA%\Claude\claude_desktop_config.json` |
| Cursor | [`examples/cursor-config.json`](../../examples/cursor-config.json) | 全局 `~/.cursor/mcp.json`，或按项目 `<workspace>/.cursor/mcp.json` |
| Cline (VS Code) | [`examples/cline-config.json`](../../examples/cline-config.json) | 位于 VS Code 的 `globalStorage/saoudrizwan.claude-dev/settings/cline_mcp_settings.json` 中（请使用应用内的 **Configure MCP Servers** 按钮） |
| Continue.dev | [`examples/continue-config.json`](../../examples/continue-config.json) | `~/.continue/config.json`（旧版）或 `<workspace>/.continue/mcpServers/*.yaml` |
| Zed | [`examples/zed-config.json`](../../examples/zed-config.json) | `~/.config/zed/settings.json`；顶层键是 `context_servers`，而不是 `mcpServers` |

### 11.1 最小 Claude Desktop 配置

将 [`examples/claude-desktop-config.json`](../../examples/claude-desktop-config.json)（权威配置块，[`QUICKSTART_MCP.md`](QUICKSTART_MCP.md) 中也有逐步演练）复制到上表中的配置文件路径。

网关按上游为工具添加命名空间（`fs:read_text_file`、`github:list_issues`……），因此针对带命名空间的名称编写的策略无需更改即可使用。strict 策略模式（默认）需要 `--policy <path>`，因为网关会在本地解析 `tool_scope_map` 以驱动双重检查（mcp_tool + 映射到的作用域），参见上文 § 4.4.3。

### 11.2 验证集成

保存配置并重启客户端之后（对于 Cline / Continue 则是重新加载，它们会实时获取更改）：

1. **MCP 指示器出现。** Claude Desktop 在聊天输入框中显示一个小滑块；Cursor 的 MCP 面板列出 `vanzik`；Cline 的 MCP-Servers 标签页显示绿色；Continue 的工具列表在智能体模式下填充；Zed 的 Assistant 显示合并后的工具。
2. **Tools/list 聚合正常工作。** 询问模型“你有哪些工具？”，来自每个上游的每个工具都应当存在，并带有命名空间前缀。
3. **仪表盘上显示 ALLOW。** 让模型执行一个无害的操作（从 `/tmp` 读取文件，抓取 `https://example.com`）。位于 <http://127.0.0.1:8080/dashboard> 的仪表盘会显示一个 `ALLOW` 事件，带有 `transport=mcp_gateway` 和带命名空间的工具名。
4. **仪表盘上显示 DENY。** 让模型读取 `/etc/passwd`。仪表盘会显示一个 `DENY` 事件；模型会报告工具出错，并嵌有策略理由。

如果操作始终没有到达 Vanzik，说明网关很可能未能启动，参见下文 § 11.3。如果操作到达了网关，却始终没有到达 Vanzik 的 `/v1/check`，请检查从网关进程能否访问 `--guard-url`（Docker 桥接网络上的回环问题在此很常见）。

### 11.3 常见易错点

**二进制文件不在 PATH 中。** 从 Finder（macOS）或“开始”菜单（Windows）启动的 Claude Desktop / Cursor / Zed / Cline 会继承一个精简的 PATH，其中不包含 `$(go env GOPATH)/bin`。如果 `which vanzik-mcp-gateway` 在你的终端中有效，但 MCP 指示器始终没有出现，请将 `"command": "vanzik-mcp-gateway"` 替换为二进制文件的绝对路径。

**标志字符串中的 shell 变量展开。** 所支持的客户端都不会展开标志字符串参数中的 `$VANZIK_API_KEY` 或 `$VAR`。推荐的模式是：

- 在服务器条目的 `env` 块中设置该变量（它**会**转发给子进程）。
- 从你的启动脚本或密钥管理器中引用它；绝不要将原始密钥粘贴到 JSON 中。
- Cursor 还支持在 `args` 中使用 `${env:NAME}` 插值（已于 2026-05-05 依据 Cursor 文档验证）；其他客户端不支持。

**编辑策略后工具列表过时。** 在策略中添加或移除工具不需要重启网关：网关会针对中央服务器重新检查每个调用，而后者会自行重新加载其策略文件（`--watch` 只是记录每次重新加载）。但是，添加*新的上游*（新的 `--upstream` 标志）确实需要重启网关，也就是重启 MCP 客户端。

**缺少启动器（`npx`、`uvx`、`docker`）。** 随产品提供的示例用 `npx` 启动文件系统服务器，用 `uvx` 启动 fetch 服务器，用 `docker` 启动 GitHub 的 MCP 服务器。如果启动器不在 MCP 客户端环境的 `PATH` 中（对 `npx` 而言，这是 Windows 上众所周知的常见问题），该上游就无法启动，网关会将 `info mcpgw: startup: upstream "<ns>" failed to spawn: …` 记录到 stderr（在 Claude Desktop 的 `mcp.log` 及同类日志中可见），而其他上游仍继续工作。在深入调试之前，请单独检查启动器（`npx --version`、`uvx --version`、`docker version`）。

**macOS 上基于 cookie 的身份验证。** Vanzik 的会话 cookie 取决于连接的 TLS 状态。当中央服务器在 `127.0.0.1` 上以明文 HTTP 运行（开发默认值），且 Claude Desktop 经由网关与其通信时，API 密钥以 `Authorization: Bearer …` 发送，不涉及 cookie，因此没有问题。只有当你从浏览器登录仪表盘时，cookie 路径才有影响；在这种情况下，请使用 `--allowed-origin`，并（在终止 TLS 的代理之后）使用 `--tls-terminated-upstream`。

**`--api-key` 是用于 `/v1/check` 的身份验证，而不是用于网关自身。** 网关由 MCP 客户端作为子进程启动，并信任其父进程；网关没有入站 HTTP。`--api-key` 标志只用于网关向中央 Vanzik 服务器发出的 `/v1/check` 调用。

---

## 12. 参考资料

- MCP 规范，当前修订版（验证于 2026-05-06）：
  - <https://modelcontextprotocol.io/specification/2025-11-25/basic>
  - <https://modelcontextprotocol.io/specification/2025-11-25/basic/lifecycle>
  - <https://modelcontextprotocol.io/specification/2025-11-25/basic/transports>
  - <https://modelcontextprotocol.io/specification/2025-11-25/server/tools>
- MCP 错误码：JSON-RPC 2.0 保留范围（-32768 到 -32000）；MCP 将 `-32602` 用于无效参数，`-32603` 用于内部错误，`-32700` 用于解析错误。拒绝和需要审批以**工具执行错误**（`isError: true`）的形式返回，而不是 JSON-RPC 协议错误。网关在服务器自定义范围内定义了三个错误码（`pkg/mcpgw/protocol.go`）：`-32002` 用于不可用的上游，网关会返回它（§ 7）；`-32000`（策略拒绝）和 `-32001`（需要审批）为保留，目前不会返回。
- Python 预览版：`plugins/python/vanzik/adapters/mcp.py`（`GuardedMCPGateway`）。
- 共通设计：[`docs/PROXY_ARCHITECTURE.md`](PROXY_ARCHITECTURE.md)。
