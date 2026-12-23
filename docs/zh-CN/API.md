# HTTP API 参考

[English](../API.md) | **简体中文**

Vanzik 暴露的每个端点，包括身份验证要求、请求/响应形态和状态码。来源：`pkg/proxy/server.go`、`pkg/proxy/auth.go`、`pkg/proxy/tenant.go`。

```
Base URL: http(s)://<host>:<port>
Default:  http://localhost:8080
```

---

## URL 系列：旧版与租户感知（v0.5+）

每个操作端点都同时在以下**两个**路径上暴露：

| 系列 | 模式 | 租户解析 |
|---|---|---|
| 旧版 | `/v1/<suffix>` | 始终针对租户 `local` 进行评估。 |
| 租户感知 | `/v1/t/{tenant}/<suffix>` | `{tenant}` 从 URL 中提取，并由引擎的 `PolicyProvider` 验证。 |

`{tenant}` 会依据策略注册表进行验证：`local` 始终可识别（内置的文件策略），其他租户通过 `vanzik tenant put <id> --policy <yaml>` 注册（需要 `--persist`）。未注册的租户返回 `404`，响应体为 `{"error":"tenant not found"}`；租户解析期间的存储基础设施故障返回 `500 {"error":"policy provider error"}`。`/v1/check` 与 `/v1/t/local/check` 在响应、审计条目和响应头方面保持完全相同。

**租户 ID 的格式约束：**
- URL 解码后不为空。
- 仅限 URL 安全字符。SDK 会在构建路径之前对该值进行 `URL-encode`，因此保留字符（`/`、空格等）会转义为 `%XX`。
- 必须已注册（或为 `local`）；未知租户返回 404。

**运行时状态按租户分区。** 每个租户拥有相互隔离的审批（不会跨租户泄露某个 ID 是否存在）、限流桶（`scope:tenant:agent` 键）、会话成本累加器、SSE 流，以及限定于租户的审计读取：`/v1/t/<tenant>/audit` 只返回该租户的条目。

通信格式（[`docs/WIRE_PROTOCOL.md`](WIRE_PROTOCOL.md)）在两个系列之间**不会**改变：相同的请求体和响应形态（`schema_version: "v1"`）流经两者。

旧版路径并未弃用；两个系列均受支持。

---

## 身份验证模型

Vanzik 使用两种相互独立的身份验证方案：

1. **Bearer 令牌**（`Authorization: Bearer <key>`）：用于机器间访问。来自服务器上的 `--api-key` 标志。
2. **会话 cookie + CSRF**：用于浏览器（`/dashboard`）访问。使用相同的 API 密钥调用 `POST /auth/login`，会设置一个 HttpOnly 的 `vanzik_session` cookie 和一个 JS 可读的 `vanzik_csrf` cookie（双重提交）。会更改状态的端点还需要 `X-CSRF-Token: <vanzik_csrf value>`。

**当服务器在没有 `--api-key` 的情况下启动时**，服务器只绑定到 `127.0.0.1`，身份验证中间件不要求凭证，但除非请求的 `Host` 是回环地址，并且其 `Origin` 不存在或与 `Host` 同源，否则仍会在到达处理程序之前返回 `403`。因此，来自另一个 localhost 端口的页面、DNS 重绑定的名称、`host.docker.internal`、隧道或反向代理都需要 `--api-key`；参见 [`DEPLOYMENT.md` §3](DEPLOYMENT.md#3-cors)。

两个 URL 系列的身份验证要求**完全相同**：中间件不区分 URL，因此对 `/v1/audit` 有效的令牌/会话对 `/v1/t/local/audit` 同样有效，反之亦然。

| 端点（旧版） | 端点（租户感知） | 身份验证 | 是否更改状态（CSRF）？ |
|---|---|---|---|
| `POST /v1/check` | `POST /v1/t/{tenant}/check` | **有意开放** | 不适用 |
| `POST /v1/approve/{id}` | `POST /v1/t/{tenant}/approve/{id}` | Bearer 或会话 | 是 |
| `POST /v1/deny/{id}` | `POST /v1/t/{tenant}/deny/{id}` | Bearer 或会话 | 是 |
| `GET  /v1/status/{id}` | `GET  /v1/t/{tenant}/status/{id}` | Bearer 或会话 | 否 |
| `GET  /v1/audit` | `GET  /v1/t/{tenant}/audit` | Bearer 或会话 | 否 |
| `GET  /v1/sessions` | `GET  /v1/t/{tenant}/sessions` | Bearer 或会话 | 否 |
| `GET  /v1/sessions/{id}` | `GET  /v1/t/{tenant}/sessions/{id}` | Bearer 或会话 | 否 |
| `POST /v1/audit` | `POST /v1/t/{tenant}/audit` | Bearer 或会话 | 是 |
| `GET  /api/pending` | `GET  /v1/t/{tenant}/api/pending` | Bearer 或会话 | 否 |
| `GET  /api/stream` | `GET  /v1/t/{tenant}/api/stream` | Bearer 或会话 | 否 |
| `GET  /api/stats` | `GET  /v1/t/{tenant}/api/stats` | Bearer 或会话 | 否 |
| `GET  /v1/health` | `GET  /v1/t/{tenant}/health` | 开放 | 否 |
| `POST /auth/login` | — | 开放（会验证密钥） | 否 |
| `POST /auth/logout` | — | 开放 | 否 |
| `GET  /health` | — | 开放 | 否 |
| `GET  /metrics` | — | 开放 | 否 |
| `GET  /dashboard` | — | 开放（HTML 取决于会话） | 否 |

`/v1/check` 有意不要求身份验证，使本地智能体无需任何设置即可调用。如果你的威胁模型有此要求，请在网络层对其加以管控（反向代理允许列表、防火墙、服务网格）。

`/api/pending`、`/api/stream`、`/api/stats` 及其 `/v1/t/{tenant}/…` 镜像仅在服务器以 `--dashboard` 运行时注册；否则它们返回 `404`。

---

## `POST /v1/check` · `POST /v1/t/{tenant}/check`

核心策略查询。SDK 封装了它。两个 URL 系列产生完全相同的响应；请选择与你的部署拓扑相符的那个。

### 请求

```http
POST /v1/check HTTP/1.1
Content-Type: application/json

{
  "schema_version": "v1",
  "agent_id": "my-agent",
  "scope": "shell",
  "command": "rm -rf ./old_data",
  "session_id": "sess-abc",
  "est_cost": 0.12,
  "meta": {"run_id": "123"}
}
```

租户感知的变体是将完全相同的请求体发送到不同的路径：

```http
POST /v1/t/local/check HTTP/1.1
Content-Type: application/json

{ "schema_version": "v1", "scope": "shell", "command": "ls -la" }
```

`schema_version` 可以省略（服务器默认为 `"v1"`）；任何其他值都会被拒绝，返回 `400` 和错误响应体 `{"error":"unsupported schema_version; expected v1","received":"..."}`。完整的版本控制契约参见 [`docs/WIRE_PROTOCOL.md`](WIRE_PROTOCOL.md)。

| 字段 | 类型 | 必需 | 说明 |
|---|---|---|---|
| `agent_id` | string | 否（强烈建议提供） | 作为按智能体覆盖、限流桶和审计过滤的键。省略它不会被拒绝，策略只是在没有智能体上下文的情况下进行评估。 |
| `scope` | string | 是* | `shell`、`filesystem`、`network`、`browser`、`cost`、`data`、`mcp_tool`，或任何自定义字符串。*不会以 `400` 强制要求：空作用域不匹配任何规则，会落入默认拒绝（`200`）。 |
| `command` | string | — | 用于 `shell` 作用域（匹配 `pattern` 时必需）。 |
| `action` | string | — | 用于 `filesystem` 作用域（必须与 `path` 一同提供）。 |
| `path` | string | — | 用于 `filesystem`。使用 `filepath.Clean + ToSlash` 规范化。 |
| `domain` | string | — | 用于 `network` / `browser`。 |
| `url` | string | — | 用于 `network` / `browser`。 |
| `session_id` | string | — | 用于 `cost` 作用域的累加器。在 [`GET /v1/sessions`](#get-v1sessions--租户感知镜像) 中用于对条目分组。 |
| `parent_session_id` | string | — | 启动此会话的会话，例如对子智能体而言是编排器的会话。策略会忽略它；审计日志会保留它，使 `GET /v1/sessions` 能够关联父会话与子会话。 |
| `est_cost` | float | — | 用于 `cost` 作用域。负值会被拒绝。 |
| `meta` | object | — | 自由形式的 string→string 映射；按原样记录。 |
| `approval_id` | string | — | 重放先前签发的审批（参见 [`APPROVAL_WORKFLOW.md`](APPROVAL_WORKFLOW.md)）。仅在以下条件下予以认可：请求中具有操作意义的字段与原始请求匹配；自处理以来的时间短于 `--approval-validity`（默认 5m）；并且对于 ALLOW，**最多一次**：审批是一次性的能力，因此对同一 ID 的第二次重放会落入全新的策略评估，并以新的 ID 重新进入审批流程。拒绝认可的次数计入 `vanzik_approval_replay_refused_total`。 |

请求体的大小限制为 `MaxRequestBodyBytes`（默认 1 MB；可通过 `proxy.request.max_body_bytes` 配置）。超出 → `413`。

### 响应

```json
{
  "schema_version": "v1",
  "decision": "ALLOW",
  "reason": "Allowed by shell rule",
  "matched_rule": "allow:shell:ls *"
}
```

| 字段 | 何时出现 |
|---|---|
| `schema_version` | 始终，为 `"v1"`。 |
| `decision` | 始终，为 `ALLOW`、`DENY` 或 `REQUIRE_APPROVAL`。 |
| `reason` | 始终。 |
| `matched_rule` | 始终，但落入默认拒绝时除外，此时会省略。 |
| `approval_id` / `approval_url` | `approval_url` 仅在 `decision == REQUIRE_APPROVAL` 时出现。`approval_id` 在该情况下也会出现，并且还会出现在重放审批所返回的 `ALLOW` / `DENY` 中（`matched_rule` 为 `allow:approved` / `deny:approved`）；其他情况下省略。 |

### 响应头

| 响应头 | 单位 | 测量内容 |
|---|---|---|
| `X-Vanzik-Policy-Ms` | ms（3 位小数） | 在 `Engine.Check` 中花费的时间。 |
| `X-Vanzik-Audit-Ms` | ms（3 位小数） | 在 `Logger.Log` 中花费的时间。 |
| `X-Vanzik-Total-Ms` | ms（3 位小数） | 服务器端到端处理时间。 |

### 状态码

| 状态码 | 含义 |
|---|---|
| `200` | 策略已评估（ALLOW / DENY / REQUIRE_APPROVAL，请检查响应体）。 |
| `400` | JSON 格式错误或不支持的 `schema_version`。 |
| `405` | `POST` 以外的方法。 |
| `413` | 请求体超出 `MaxRequestBodyBytes`。 |
| `500` | 生成审批 ID 时 `crypto/rand` 失败。绝不会静默返回确定性的 ID。 |
| `503` | 出现 `REQUIRE_APPROVAL` 决策时，审批队列的每个槽位都被未处理的审批占用：`approval queue full; retry later`，并带有 `Retry-After: 30`。 |

限流拒绝返回 `200`，其 `decision: "DENY"` 且 `matched_rule: "deny:ratelimit:<scope>"`；客户端应将其视为逻辑上的拒绝，而不是传输错误。

---

## `POST /v1/approve/{id}` · `POST /v1/deny/{id}` · 租户感知镜像

租户感知镜像位于 `POST /v1/t/{tenant}/approve/{id}` 和 `POST /v1/t/{tenant}/deny/{id}`。身份验证要求和请求体完全相同。

处理待处理的审批。处理结果是**一次写入**的：第一个决策永久有效。再次发送*相同的*决策返回 `200`（幂等的空操作，对重试的请求是安全的）；发送*相反的*决策返回 `409` 和 `{"error":"already resolved","id":"ap_…","status":"approved"|"denied"}`，并且不更改任何内容。要纠正错误的决策，应通过 `/v1/check` 重新运行该操作（全新的审批 ID），而绝不是编辑历史。每次处理还会记录其到达方式（`resolved_via`：`bearer` / `session` / `open`，以及对端主机），以便重建事件经过；首次处理会写入一条审计条目，其 `matched_rule: approval:resolved:<via>`。

### 请求（Bearer）

```http
POST /v1/approve/ap_1a2b…890 HTTP/1.1
Authorization: Bearer $KEY
```

### 请求（会话 + CSRF）

```http
POST /v1/approve/ap_1a2b…890 HTTP/1.1
Cookie: vanzik_session=…; vanzik_csrf=xyz…
X-CSRF-Token: xyz…
```

### 响应

```json
{ "id": "ap_1a2b…", "status": "approved" }    // or "denied"
```

### 状态码

| 状态码 | 含义 |
|---|---|
| `200` | 已处理。 |
| `401` | 缺少 Bearer 或会话无效。 |
| `403` | 会话有效，但 CSRF 令牌缺失/不匹配。 |
| `404` | 没有此审批 ID。 |
| `409` | 已以相反的决策处理（一次写入）。响应体带有现行决策：`{"error":"already resolved","id":"ap_…","status":"approved"\|"denied"}`。 |

---

## `GET /v1/status/{id}` · 租户感知镜像

租户感知镜像：`GET /v1/t/{tenant}/status/{id}`。身份验证要求和响应体完全相同。

轮询审批的处理结果。这就是 `guard.wait_for_approval` / `guard.waitForApproval` 所访问的端点。

### 响应

```json
{ "id": "ap_1a2b…", "status": "pending" }                              // still pending

{ "id": "ap_1a2b…", "status": "resolved", "decision": "ALLOW" }        // resolved
```

| 字段 | 何时出现 |
|---|---|
| `id` | 始终。 |
| `status` | 始终，为 `"pending"` 或 `"resolved"`。 |
| `decision` | 仅当 `status == "resolved"` 时，为 `"ALLOW"` 或 `"DENY"`。 |

`status: "pending"` → 仍待处理。每 2 s 轮询一次（SDK 默认值）。此处不返回原始审批的 `request` 和 `created_at`；如需这些内容，请使用 [`GET /api/pending`](#get-apipending)。

### 状态码

| 状态码 | 含义 |
|---|---|
| `200` | 已找到。 |
| `401` | 未经身份验证。 |
| `404` | 没有此审批 ID（可能已被逐出，或因重启而丢失）。 |

---

## `GET /v1/audit` · 租户感知镜像

租户感知镜像：`GET /v1/t/{tenant}/audit`。身份验证要求和查询参数完全相同。租户感知 URL 限定于其租户的条目；旧版 `/v1/audit` 提供 `local` 租户的条目。

查询审计日志。

### 查询参数

| 参数 | 类型 | 默认值 | 说明 |
|---|---|---|---|
| `agent_id` | string | — | 精确匹配。 |
| `session_id` | string | — | 精确匹配。 |
| `decision` | string | — | `ALLOW`、`DENY`、`REQUIRE_APPROVAL`。 |
| `scope` | string | — | 对 `request.scope` 精确匹配。 |
| `limit` | int | `auditDefaultLimit`（默认 100） | 静默截取到 `auditMaxLimit`（默认 1000）。`<1` 或非整数 → `400`。 |
| `offset` | int | `0` | 跳过 N 个匹配的条目。必须 ≥ 0。使用 `order=desc` 时从最新的条目开始计数。 |
| `order` | string | `asc` | `asc` 先返回最旧的匹配项；`desc` 先返回最新的匹配项。其他任何值 → `400`。 |
| `parent_session_id` | string | — | 对 `request.parent_session_id` 精确匹配：由该会话启动的各会话的调用。 |
| `since` | RFC 3339 时间 | — | 此时间及之后的条目（含）。可使用任何时区；按时刻进行比较。在查询字符串中 `+` 表示空格，因此请将正偏移写为 `%2B`（`2026-10-14T11:00:00%2B02:00`）；偏移之前未编码的 `+` 仍会被读作加号。这同样适用于下文的每个 `since`/`until`。 |
| `until` | RFC 3339 时间 | — | 此时间之前的条目（不含）。`until` 早于 `since`，或值不是 RFC 3339 → `400`。 |
| `transport` | string | — | 按 `Entry.Transport` 审计字段过滤。可识别的值：`sdk`、`mcp_gateway`、`llm_api_proxy`，以及编程智能体钩子的 `claude_code`、`cursor`、`gemini_cli`、`codex_cli`。没有 transport 标签的条目按 `sdk` 计：`transport=sdk` 会匹配它们，其他任何值都会将其排除。 |

### 响应

条目数组（JSON Lines 的各行作为 JSON 对象）。没有匹配任何内容的查询返回 `null`，而不是 `[]`；请将两者都视为空结果。在已封存的日志上，条目还带有 `seq`、`prev_hash` 和 `hash`（[FILE_FORMATS](FILE_FORMATS.md#当前的磁盘产物)）：

```json
[
  {
    "timestamp": "2026-04-19T12:03:44Z",
    "agent_id": "researcher-01",
    "request": {"scope":"shell","command":"rm -rf /","agent_id":"researcher-01"},
    "result":  {"decision":"DENY","reason":"…","matched_rule":"deny:shell:…"}
  }
]
```

### 分页

使用 `limit` + `offset` 进行分页。默认顺序为最旧的在前；如需最近的条目，请添加 `order=desc`：

```bash
# the 100 most recent decisions
curl -s -H "Authorization: Bearer $K" "http://localhost:8080/v1/audit?order=desc&limit=100"

# stable export pages, oldest first
curl -s -H "Authorization: Bearer $K" "http://localhost:8080/v1/audit?limit=100&offset=200"
```

对于大量导出，请优先使用 `curl` 而不是 CLI 子命令，因为 CLI 不提供 `offset`。使用 `order=desc` 时，页面会随着新条目到达而移动；导出时请使用默认顺序。

如需按时间翻页，请使用 `since` 和 `until`。`since` 包含边界，`until` 不包含边界，因此 `[09:00, 10:00)` 和 `[10:00, 11:00)` 这样首尾相接的窗口会将每个条目恰好返回一次。在两种审计后端上，两者都以纳秒精度进行比较：

```bash
# one hour of decisions, oldest first
curl -s -H "Authorization: Bearer $K" \
  "http://localhost:8080/v1/audit?since=2026-10-14T09:00:00Z&until=2026-10-14T10:00:00Z&limit=1000"
```

如果某个窗口包含的条目多于 `limit`，请用 `offset` 在其中翻页，或让下一个请求从最后一个条目的 `timestamp` 加一纳秒处开始。

---

## `GET /v1/audit/head` · 租户感知镜像

租户感知镜像：`GET /v1/t/{tenant}/audit/head`。身份验证与 `GET /v1/audit` 相同：Bearer 或会话。

返回已封存审计日志（`vanzik server --audit-seal`）的链头：最新已封存条目的 `seq` 和 `hash`、包含它的文件的 `segment_id`，以及读取链头的时间。请将其复制到审计主机无法改写的地方；之后用 `vanzik audit verify --anchor <seq>:<hash>` 进行检查。参见 [OPERATIONS § 封存与锚定](OPERATIONS.md#封存与锚定)。

```json
{"segment_id":"5f3d3bd62a0c92261d2c7de09991f4c0","seq":1200,"hash":"3f9a…","at":"2026-10-13T17:20:00Z"}
```

在封存第一个条目之前，`seq` 为 `0` 且 `hash` 为空。使用缓冲审计日志记录器（默认）时，仍在其队列中的条目尚未包含在链头中。该链覆盖整个审计文件，包括所有租户，因此租户镜像返回相同的链头。

| 状态码 | 含义 |
|---|---|
| `200` | 链头。 |
| `401` | Bearer 令牌或会话缺失/无效。 |
| `404` | 封存已关闭（`{"error":"audit sealing is off; …"}`），或租户感知路由使用了未注册的租户。 |

---

## `GET /v1/sessions` · 租户感知镜像

租户感知镜像：`GET /v1/t/{tenant}/sessions`。身份验证与 `GET /v1/audit` 相同：Bearer 或会话。

列出租户的会话：按 `session_id` 分组的审计条目，最新的在前。没有 `session_id` 的条目不属于任何会话。仪表盘的会话视图构建于此路由之上。

| 参数 | 类型 | 默认值 | 说明 |
|---|---|---|---|
| `since` | RFC 3339 时间 | 24 小时前 | 统计此时间及之后的条目。 |
| `until` | RFC 3339 时间 | — | 统计此时间之前的条目（不含）。 |
| `agent_id` | string | — | 该智能体在时间窗口内发出过调用的会话。 |
| `parent_session_id` | string | — | 由该会话启动的会话。 |
| `limit` | int | `100` | 静默截取到 `1000`。`<1` 或非整数 → `400`。 |

会话的摘要涵盖其在时间窗口内的条目。`agent_id` 和 `parent_session_id` 用于挑选会话，不会裁剪会话内容。

```json
{
  "since": "2026-10-13T10:00:00Z",
  "sessions": [
    {
      "session_id": "sub-7",
      "parent_session_id": "orch-1",
      "agents": [{"agent_id": "claude-code", "subagent": "Explore"}],
      "transports": ["claude_code"],
      "first_seen": "2026-10-14T09:12:03.5Z",
      "last_seen": "2026-10-14T09:14:40Z",
      "counts": {"total": 12, "allow": 10, "deny": 1, "require_approval": 1}
    }
  ],
  "truncated": false
}
```

- `since` 和 `until` 回显所搜索的时间窗口（`until` 未限定时省略）。
- 当时间窗口内的会话多于文件后端在扫描时保存在内存中的数量（50,000，或 `limit` 的十倍，以较大者为准）时，`truncated` 为 `true`。此时列表包含最近写入的会话，且每个都完整计数；较旧的会话，以及在使用 `agent_id` 或 `parent_session_id` 时的部分匹配会话，可能会缺失。请使用更窄的 `since`/`until`。会话 ID 来自 `/v1/check` 调用方，因此客户端可以通过在每次调用时发送新的 ID 来造成这种情况。store 后端绝不会截断。
- `agents` 最多包含 32 个条目，`transports` 最多包含 16 个，均为最先出现的那些；`lists_truncated: true` 表示有些被省略。计数始终涵盖每个条目。
- `agents` 列出每个不同的 `agent_id` 与 `meta.subagent` 组合（对于由子智能体发出的调用，Claude Code 钩子会设置 `meta.subagent`）。
- `parent_session_id` 是该会话中首个指明父会话的条目所指明的父会话。
- 没有 `transport` 的条目按 `sdk` 计。

与 `GET /v1/audit` 相同，文件审计后端会扫描活动审计文件（不包括已轮转的归档）：扫描一遍，使用 `agent_id` 或 `parent_session_id` 时为两遍，如果发生截断则再加一遍。store 后端在 SQL 中聚合。两者都不在 `/v1/check` 路径上运行。

| 状态码 | 含义 |
|---|---|
| `200` | 列表（可能为空）。 |
| `400` | `since`、`until` 或 `limit` 有误。 |
| `401` | Bearer 令牌或会话缺失/无效。 |
| `404` | 租户感知路由使用了未注册的租户。 |

---

## `GET /v1/sessions/{id}` · 租户感知镜像

租户感知镜像：`GET /v1/t/{tenant}/sessions/{id}`。身份验证与 `GET /v1/audit` 相同。

返回一个会话：其摘要（形态与列表中的相同）、由它启动的会话，以及从最旧开始排列的条目。请对 ID 进行 URL 编码：会话 ID 由调用方选择，可能包含 `/` 或空格（`sub%2F1`）。ID `.` 和 `..` 无法以这种方式读取，因为客户端和服务器会将它们作为路径段折叠；请用 `GET /v1/audit?session_id=.` 读取此类会话。

| 参数 | 类型 | 默认值 | 说明 |
|---|---|---|---|
| `since` | RFC 3339 时间 | — | 将摘要、子会话和条目收窄到此时间及之后的条目。 |
| `until` | RFC 3339 时间 | — | ……以及此时间之前的条目（不含）。 |
| `limit` | int | `1000` | 返回的最大条目数。静默截取到 `5000`。 |

```json
{
  "session": {"session_id": "orch-1", "agents": [...], "transports": ["sdk"], "first_seen": "...", "last_seen": "...", "counts": {...}},
  "children": [{"session_id": "sub-7", "parent_session_id": "orch-1", ...}],
  "children_truncated": false,
  "entries": [{"timestamp": "...", "session_id": "orch-1", "request": {...}, "result": {...}}],
  "truncated": false
}
```

当会话的条目多于 `limit` 时，`truncated` 为 `true`。获取其余条目时，请将 `since` 设置为最后一个条目的 `timestamp` 加一纳秒，或使用 `GET /v1/audit?session_id=…&offset=…`。`children` 最多包含 1000 个会话，最新的在前；当还有更多会话，或文件后端停止跟踪它们时（与列表中的 `truncated` 相同），`children_truncated` 为 `true`。文件后端读取活动审计文件一遍，仅当会话有子会话时才读取第二遍。

| 状态码 | 含义 |
|---|---|
| `200` | 该会话。 |
| `400` | `since`、`until` 或 `limit` 有误，或没有 ID。 |
| `401` | Bearer 令牌或会话缺失/无效。 |
| `404` | 该租户在时间窗口内没有此会话的条目（`{"error":"no audit entries for this session; …"}`），或租户未注册。属于另一租户的会话同样是 `404`。 |

---

## `POST /v1/audit` · `POST /v1/t/{tenant}/audit`

记录一个在策略引擎**之外**作出的 DENY，而不运行引擎。`vanzik-llm-proxy` 在自行拒绝工具调用时使用它，例如 `deny:llm_api_proxy:malformed_tool_call`，使中央审计日志记录客户端实际收到的裁决。

### 请求

```http
POST /v1/audit HTTP/1.1
Authorization: Bearer $KEY
Content-Type: application/json

{
  "schema_version": "v1",
  "rule": "deny:llm_api_proxy:malformed_tool_call",
  "reason": "malformed tool call arguments — refused",
  "request": {"scope": "shell", "command": "bash", "agent_id": "llm-proxy", "meta": {"transport": "llm_api_proxy"}}
}
```

| 字段 | 类型 | 必需 | 说明 |
|---|---|---|---|
| `rule` | string | 是 | 记录为 `matched_rule`。为空或仅含空白 → `400 rule is required`。 |
| `reason` | string | 否 | 记录为 `reason`。 |
| `request` | object | 否 | 该拒绝所针对的操作，采用 `/v1/check` 请求的形态。`meta.transport` 设置条目的 `transport` 标签（默认 `sdk`）。 |
| `schema_version` | string | 否 | 默认为 `"v1"`；任何其他值 → `400`。 |

`Content-Type` 必须为 `application/json`（`charset` 之类的参数没有问题）。任何其他或缺失的 `Content-Type` 在所有模式下都返回 `415`，因为跨源页面可以在没有 CORS 预检的情况下发送 `text/plain`。

决策始终为 **DENY**：该端点从不采用调用方给出的决策（请求体中的 `"decision"` 字段会被忽略），因此它无法向审计追踪写入 ALLOW。

### 响应

形态与 `/v1/check` 相同。该条目经过相同的审计写入路径，因此它也会作为 `check` 事件出现在 `/api/stream` 上，并计入决策指标。

```json
{"schema_version":"v1","decision":"DENY","reason":"malformed tool call arguments — refused","matched_rule":"deny:llm_api_proxy:malformed_tool_call"}
```

### 状态码

| 状态码 | 含义 |
|---|---|
| `200` | 已记录。 |
| `400` | JSON 格式错误、不支持的 `schema_version`（JSON 错误响应体），或缺少 `rule`。 |
| `401` | Bearer 令牌或会话缺失/无效。 |
| `403` | 会话有效但 `X-CSRF-Token` 缺失或不匹配；或者在无密钥的服务器上，`Host` 不是回环地址或 `Origin` 跨源。 |
| `404` | 租户感知路由使用了未注册的租户：`{"error":"tenant not found"}`。 |
| `413` | 请求体超出 `MaxRequestBodyBytes`。 |
| `415` | `Content-Type` 不是 `application/json`。 |

---

## `POST /auth/login`

用 API 密钥换取浏览器会话。

### 请求

```json
{ "api_key": "<key>" }
```

### 响应

```json
{
  "csrf_token": "xyz…",
  "expires_at": "2026-04-19T13:00:00Z"
}
```

设置的 cookie：

| Cookie | 标志 | 用途 |
|---|---|---|
| `vanzik_session` | `HttpOnly`、`Secure`（使用 TLS 或 `--tls-terminated-upstream` 时）、`SameSite=Strict`、`Path=/` | 不透明的会话 ID。 |
| `vanzik_csrf` | `Secure`（规则相同）、`SameSite=Strict`、`Path=/`；**不是** HttpOnly，以便 JS 读取 | 双重提交 CSRF 令牌。 |

### 状态码

| 状态码 | 含义 |
|---|---|
| `200` | 会话已创建。 |
| `400` | 请求体不是有效的 JSON（或超出 4 KiB）：`invalid request`。 |
| `401` | API 密钥无效。 |
| `503` | 已达到 `MaxSessions=1024`（`Retry-After: 5`），或服务器在没有 `--api-key` 的情况下运行，此时登录被禁用：`login disabled: server has no API key configured`。 |

对提交的密钥使用恒定时间比较（`subtle.ConstantTimeCompare`）。

---

## `POST /auth/logout`

销毁当前会话并使两个 cookie 过期。

```http
POST /auth/logout HTTP/1.1
Cookie: vanzik_session=…
```

返回 `204 No Content`。在没有会话的情况下调用也是安全的（空操作）。

---

## `GET /health`

```json
{ "status": "ok", "version": "2.1.1" }
```

HTTP 服务器开始接受连接后始终返回 `200`。用于存活探针（参见 [`DEPLOYMENT.md`](DEPLOYMENT.md)）。信息更丰富的运维探针参见下文的 `/v1/health`。

---

## `GET /v1/health` · `GET /v1/t/{tenant}/health`

面向运维人员的健康端点。比 `/health` 更丰富：包括解析出的租户、运行时间、最近请求和最近策略加载的时间戳，以及一个警告数组。

### 响应

```json
{
  "status": "ok",
  "version": "2.1.1",
  "tenant": "local",
  "last_request_at": "2026-05-05T19:04:54.646Z",
  "last_policy_load_at": "2026-05-05T19:04:53.549Z",
  "uptime_seconds": 1,
  "warnings": []
}
```

| 字段 | 说明 |
|---|---|
| `status` | `"ok"` 或 `"degraded"`。degraded 表示进程仍在提供服务，但某个持久性信号不健康；目前指审计缓冲溢出积压（条目已在磁盘上持久化，但尚不可查询）。两种情况下 HTTP 状态码都保持为 `200`，以免存活探针来回抖动；请依据该字段而不是状态码采取行动。 |
| `tenant` | 回显解析出的租户：在 `/v1/health` 上为 `"local"`，在租户感知变体上为路径中的 `{tenant}`。 |
| `last_request_at` | 毫秒精度的 RFC 3339；自启动以来没有流量时省略（`undefined`）。 |
| `last_policy_load_at` | 毫秒精度的 RFC 3339；由引擎在每次成功的提供方加载时写入。 |
| `warnings` | `"no traffic in 5m+"`、`"policy not reloaded in 24h+"`，以及由指标得出的信号：`"audit: N corrupt line(s) skipped during queries"`、`"audit: N entry(ies) in buffered overflow backlog"`、`"notify: N notification(s) dropped (queue_full)"`。由指标得出的信号是进程范围的，而不是按租户的。 |

### 状态码

| 状态码 | 含义 |
|---|---|
| `200` | 租户已解析；返回响应体。 |
| `404` | 租户未知（仅限 `/v1/t/{tenant}/health` 变体；租户必须为 `local`，或已通过 `vanzik tenant put` 注册）。响应体：`{"error":"tenant not found"}`。 |

---

## `GET /metrics`

Prometheus 文本暴露格式。无需身份验证。完整的指标目录参见 [`OBSERVABILITY.md`](OBSERVABILITY.md)。

```bash
curl -s http://localhost:8080/metrics | head
# HELP vanzik_checks_total Total number of /v1/check requests processed.
# TYPE vanzik_checks_total counter
# vanzik_checks_total 12034
# ...
```

---

## `GET /api/pending`

未处理审批的 JSON 数组。身份验证与其他仪表盘端点相同。

```json
[
  {
    "id": "ap_1a2b…",
    "request": {"scope":"shell","command":"rm -rf /","agent_id":"researcher-01"},
    "created_at": "2026-04-19T12:03:44Z",
    "resolved": false
  }
]
```

---

## `GET /api/stats`

O(1) 原子计数器快照。开销很低；可安全地在每次页面加载时轮询。

```json
{
  "total": 12034,
  "allowed": 10998,
  "denied": 842,
  "approvals": 194
}
```

如需待处理审批的数量，请使用 [`GET /api/pending`](#get-apipending) 的长度。

实时增量请优先使用 `/api/stream`（SSE）；只在页面加载时和 SSE 重新连接时调用 `/api/stats`。

---

## `GET /api/stream`

Server-Sent Events。仪表盘用它进行实时更新。

```http
GET /api/stream HTTP/1.1
Authorization: Bearer $KEY
Accept: text/event-stream
```

设置的响应头：

```
Content-Type: text/event-stream
Cache-Control: no-cache
Connection: keep-alive
X-Accel-Buffering: no
```

事件：

```
data: {"type":"check","timestamp":"2026-04-19T12:03:44Z","request":{…},"result":{…}}\n\n
```

| `type` | 触发时机 |
|---|---|
| `check` | `/v1/check` 的每个响应（任何决策，包括限流拒绝）以及每条 `POST /v1/audit` 记录。`REQUIRE_APPROVAL` 和 `DENY` 决策以 `check` 事件的形式到达，请读取 `result.decision`。 |
| `resolved` | 待处理审批的首次 `approve` / `deny`。`result.decision` 为 `ALLOW` 或 `DENY`，`result.reason` 为 `manually allow` / `manually deny`。重复相同的处理不会再次发送。 |

事件是未命名的 SSE 消息（没有 `event:` 字段），因此 `EventSource` 通过 `onmessage` 接收它们。除 `request` 和 `result` 外，每个事件都带有 `transport`（`sdk`、`mcp_gateway`、`llm_api_proxy`，或编程智能体钩子的 `claude_code`、`cursor`、`gemini_cli`、`codex_cli`），对于 `local` 以外的租户还带有 `tenant`。`approval_required` 和 `denied` 是**通知器**事件类型（webhook / Slack / console），而不是流事件，参见 [`APPROVAL_WORKFLOW.md`](APPROVAL_WORKFLOW.md#2-通知扇出)。

订阅方通道缓冲区为 `64`（`SSEChannelBufferSize`）。慢速消费者会丢弃事件，计入 `vanzik_sse_events_dropped_total{reason="slow_consumer"}`。

**客户端必须处理断开连接。** 没有服务器端的自动重连；请在浏览器中使用 `EventSource`（会自动重连），或在自定义消费者中处理 `io.EOF`，并在重新连接时重新获取 `/api/stats`。

---

## `GET /dashboard`

没有有效会话时渲染 `loginHTML`，否则渲染 `dashboardHTML`。设置以下安全响应头：

```
X-Content-Type-Options: nosniff
X-Frame-Options: DENY
Referrer-Policy: no-referrer
Cache-Control: no-store
```

仪表盘 JS 会加载 `/api/stats`、`/api/pending`、`/v1/audit?order=desc&limit=200`（最新的 200 个条目），并订阅 `/api/stream`。CSRF 令牌从 `document.cookie['vanzik_csrf']` 读取，并在批准/拒绝时作为 `X-CSRF-Token` 回传。

---

## CORS

`withCORS` 中间件会反射 `Origin`：

- **严格模式**（`--allowed-origin https://app.example`）：只反射完全相同的来源。
- **宽松 localhost 模式**（默认，未设置 `--allowed-origin`）：反射任何 `http://localhost:*` / `http://127.0.0.1:*` 来源。末尾的 `:` 是必需的，因此 `localhost.evil.com` 不匹配。

始终设置 `Vary: Origin`。OPTIONS 预检直接返回 `204`。

这是安全的，因为会话 cookie 为 `SameSite=Strict`，并且会更改状态的端点需要 `X-CSRF-Token`。

---

## 错误信封

大多数错误响应是来自 `http.Error` 的 `text/plain`（例如 `"Method not allowed\n"`）。以下情况使用结构化的 JSON 信封：

- 租户路由 404（`/v1/t/<unknown>/<any>`）：`{"error":"tenant not found"}`
- 租户路由 500（提供方基础设施故障）：`{"error":"policy provider error"}`
- 健康检查 404（`/v1/t/<unknown>/health`）：`{"error":"tenant not found"}`
- 已恢复的 panic 500：`{"error":"internal server error"}`
- `/v1/check` 和 `POST /v1/audit` 的 schema 不匹配 400：`{"error":"unsupported schema_version; expected v1","received":"v2"}`

其他错误响应（身份验证 401/403、`/v1/check` 因 JSON 有误返回的 400、审计因 `?limit` 有误返回的 400）为纯文本，可能因版本而异；程序化客户端应依赖 HTTP 状态码，而不是匹配消息文本。

---

## 常见错误模式

| 症状 | 原因 | 解决方法 |
|---|---|---|
| 每个受保护端点都返回 `401` | 服务器设置了 `--api-key`；客户端未发送。 | 设置 `Authorization: Bearer …` 或登录。 |
| 从仪表盘 POST approve/deny 时返回 `403` | 会话有效，缺少 CSRF。 | 将 `document.cookie['vanzik_csrf']` 作为 `X-CSRF-Token` 回传。 |
| 每个 `/v1/t/<x>/...` 都返回 `404` | 租户 `<x>` 未注册。 | 注册它（`vanzik tenant put <x> --policy <yaml>`，需要 `--persist`），或使用 `/v1/...` / `/v1/t/local/...`。 |
| `/v1/check` 返回 `413` | 请求体 > 1 MB。 | 精简 `meta` 载荷，或调高 `proxy.request.max_body_bytes`。 |
| `/auth/login` 返回 `503` | 1024 个并发会话。 | 探测机器人；用防火墙拦截。 |
| SSE 连接每分钟断开一次 | 上游代理的空闲超时。 | 在反向代理上设置 `proxy_read_timeout 3600s`。 |

以症状为索引的完整目录参见 [`TROUBLESHOOTING.md`](TROUBLESHOOTING.md)。

---

## SDK tenant_id（v0.5+）

两个 SDK 都接受可选的租户标识符，它会将每个 HTTP 调用切换到租户感知的 URL 系列。

**Python：**

```python
from vanzik import Guard

# Default — legacy /v1/... URLs.
g = Guard("http://localhost:8080", agent_id="my-agent")

# Tenant-aware — /v1/t/acme/... URLs.
g = Guard("http://localhost:8080", agent_id="my-agent", tenant_id="acme")

# Env var fallback. Empty string explicitly suppresses the env var.
# Env: VANZIK_TENANT_ID=acme
g = Guard("http://localhost:8080", agent_id="my-agent")  # → /v1/t/acme/...
g = Guard("http://localhost:8080", agent_id="my-agent", tenant_id="")  # → /v1/...
```

`tenant_id="local"` 会被视为旧版 URL 系列的别名。

**TypeScript：**

```typescript
import { Vanzik } from "@lictorate/vanzik";

// Default — legacy /v1/... URLs.
const local = new Vanzik({ baseUrl: "http://localhost:8080", agentId: "my-agent" });

// Tenant-aware — /v1/t/acme/... URLs.
const acme = new Vanzik({
  baseUrl: "http://localhost:8080",
  agentId: "my-agent",
  tenantId: "acme",
});
```

环境变量回退（`VANZIK_TENANT_ID`）和 `"local"` 别名语义与 Python 相同。

---

## 相关文档

- [`docs/CLI.md`](CLI.md)：封装这些端点的 CLI 子命令。
- [`docs/DEPLOYMENT.md`](DEPLOYMENT.md)：反向代理 / TLS / CORS。
- [`docs/OBSERVABILITY.md`](OBSERVABILITY.md)：完整的 `/metrics` 参考。
- [`docs/POLICY_REFERENCE.md`](POLICY_REFERENCE.md)：`/v1/check` 背后策略评估的 schema。
- [`docs/WIRE_PROTOCOL.md`](WIRE_PROTOCOL.md)：`schema_version` 契约以及作为事实来源的 JSON-Schema。
