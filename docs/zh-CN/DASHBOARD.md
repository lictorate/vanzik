# 仪表盘指南

[English](../DASHBOARD.md) | **简体中文**

位于 `/dashboard` 的内嵌 Web UI。零依赖的 HTML/JS 打包在二进制文件中，无需单独部署前端。

![Vanzik 仪表盘布局](../assets/dashboard.svg)

---

## 何时使用

- 在智能体请求审批时**实时处理审批**。
- **抽查审计决策**，无需对 `audit.jsonl` 执行 grep。
- 在无法直接访问 `/health` 时**确认 Vanzik 处于运行状态**。

如需结构化仪表盘（Grafana、Datadog 等），请使用 `/metrics`，参见 [`OBSERVABILITY.md`](OBSERVABILITY.md)。内置仪表盘是给人看的，不用于 SLO。

---

## 启用

```bash
vanzik server --dashboard --api-key $KEY
```

没有 `--api-key` 时，仪表盘实际上不经身份验证：`127.0.0.1`（该模式下唯一的绑定接口）上的任何人都能看到所有内容。在该模式下，仪表盘只能通过服务器自身端口上的回环地址使用（`http://localhost:<port>`）：带有其他 `Host` 或跨源 `Origin` 的请求会得到 `403`，因此位于另一个 localhost 端口的开发 UI、隧道或反向代理都需要 `--api-key`（其他来源还需要 `--allowed-origin`）。在生产环境中，你始终应当设置 `--api-key`。

---

## 登录流程

1. 浏览 `http(s)://<host>:<port>/dashboard`。
2. 服务器渲染 `loginHTML`，其中只有一个用于输入 API 密钥的 `<input>`。
3. 提交 → 携带 `{api_key: "..."}` 执行 `POST /auth/login`。
4. 成功后，服务器设置两个 cookie：
   - `vanzik_session`：HttpOnly、`SameSite=Strict`、不透明 ID。浏览器 JS 无法读取它。
   - `vanzik_csrf`：非 HttpOnly、`SameSite=Strict`，与服务器存储的 CSRF 令牌一致。JS 读取它，并在变更类请求中回传。
5. 当 `r.TLS != nil` **或**设置了 `--tls-terminated-upstream` 时，两个 cookie 都会带有 `Secure`。否则省略 `Secure`（仍然安全，因为 HTTPS 由上游强制执行）。
6. 重定向到 `/dashboard`，此时渲染 `dashboardHTML`。

### “登录后又回到登录页”

这意味着 cookie 没有保留下来。常见的三个原因：

- 发出了 `Secure` cookie 标志，但浏览器看到的是明文 HTTP（反向代理正在终止 TLS，但你没有设置 `--tls-terminated-upstream`）。解决方法：使用该标志启动服务器。
- 由于 `SameSite=Strict` + 跨站 iframe 上下文，浏览器丢弃了 cookie。不要将仪表盘嵌入跨站 iframe。
- 达到 `MaxSessions=1024`，`/auth/login` 返回 `503`。除非有探测机器人，否则不太可能发生。

更深入的诊断参见 [`TROUBLESHOOTING.md`](TROUBLESHOOTING.md)。

---

## 布局

仪表盘是单个 HTML 页面（`pkg/proxy/server.go` 中的 `dashboardHTML`），它会：

1. 在页面加载时获取一次 `/api/stats`。
2. 在页面加载时获取一次 `/api/pending`。
3. 在页面加载时获取一次 `/v1/audit?order=desc&limit=200`，即最近的 200 个条目（服务器会截取到 `auditMaxLimit`，默认 1000，因此 200 不会被截取）。
4. 订阅 `/api/stream` 以获取实时增量。
5. 在你打开 **Sessions** 标签页时获取 `/v1/sessions` 和 `/v1/sessions/{id}`。

你会看到以下区域：

| 区域 | 来源 | 用途 |
|---|---|---|
| **统计栏** | `/api/stats`、`/api/pending` + SSE | 四张卡片：**Total Checks**、**Allowed**、**Denied**（来自 `/api/stats`，每 5 s 以及每次 SSE 事件时更新）和 **Pending Approval**（`/api/pending` 中的条目数，在加载时、每次 `REQUIRE_APPROVAL` 或 `resolved` 事件时，以及在仪表盘中批准/拒绝之后刷新）。累计的审批请求数保留在 `/api/stats` 的 `approvals` 中，但不显示。 |
| **Pending Approvals** | `/api/pending` + SSE | 每个条目显示作用域、命令/路径/域名、智能体、时间戳。带有 Approve / Deny 按钮。 |
| **Audit** | `/v1/audit?order=desc&limit=200` + SSE | 最近的决策。SSE 事件会实时插入到流的顶部；只有历史部分是一次性加载的，因此需要重新加载页面才能重新读取。 |
| **LIVE 徽标** | EventSource 状态 | `EventSource.readyState === OPEN` 时为绿色。 |
| **Sessions** 标签页 | `/v1/sessions`、`/v1/sessions/{id}` | 会话列表及各会话的回放。参见[会话视图](#会话视图)。 |

---

## 在 UI 中批准 / 拒绝

每个待处理项有两个按钮。点击任意一个会：

1. 读取 `document.cookie['vanzik_csrf']` 以获取 CSRF 令牌。
2. 执行 `fetch('/v1/approve/{id}' or '/v1/deny/{id}', { method: 'POST', headers: { 'X-CSRF-Token': csrf } })`。
3. 成功后，服务器广播一个 `resolved` SSE 事件；该项从待处理列表中淡出。

如果 fetch 返回 `401`/`403`，`agFetch`（仪表盘的辅助函数）会重定向到 `/dashboard`，强制重新登录。这是会话过期的表现（见下文）。

---

## Audit 标签页

显示时间戳、决策、作用域、智能体，以及操作的关键标识（命令 / 路径 / 域名）。点击条目可展开 JSON 详情（如果你的仪表盘构建中包含该功能），或使用 `curl` 访问审计 API 以获取完整记录。

仪表盘始终请求 `limit=200`；服务器会截取到 `auditMaxLimit`（默认 1000，可通过 `proxy.audit.max_limit` 配置）。仪表盘不分页，如需深入查询历史记录，请使用 CLI 或 `curl /v1/audit?offset=...`。

---

## 会话视图

标题栏中的 **Sessions** 标签页按 `session_id` 对审计日志进行分组。

左侧面板列出过去 1 小时、24 小时或 7 天内的会话，最新的在前（[`GET /v1/sessions`](API.md#get-v1sessions--租户感知镜像)）。每个会话显示其 ID、启动它的会话、其 transport、其智能体以及决策计数。没有 `session_id` 的条目不会列出。**Refresh** 重新加载列表；列表不会自行更新。

选择一个会话即可回放（[`GET /v1/sessions/{id}`](API.md#get-v1sessionsid--租户感知镜像)）：

- 条目按顺序绘制，使用与实时流相同的卡片，每个智能体一列（泳道）。子智能体有自己的泳道：Claude Code 钩子用 `meta.subagent` 标记子智能体的调用。
- **Play** 逐条播放，条目之间等待真实的时间间隔（最多 3 秒）除以速度（1x 到 50x）。**Step** 和 **Back** 移动一个条目；**Restart** 回到开头。当前条目带有轮廓线。
- `REQUIRE_APPROVAL` 条目会说明智能体携带该审批的重试何时出现在会话中，以及其决策结果。批准或拒绝仍在实时视图中进行。
- **Started by** 链接到父会话；**Child sessions** 链接到由此会话启动的会话（`parent_session_id`，参见 [WIRE_PROTOCOL](WIRE_PROTOCOL.md)）。
- 经由 MCP 网关的调用会显示其 `gateway_connection` ID。

当前打开的回放体现在 URL 中：`/dashboard#session=<id>`（经 URL 编码）可重新打开它，`/dashboard#sessions` 打开列表。一次回放最多显示 1000 个条目，如果会话中有更多条目会加以说明。ID 为 `.` 或 `..` 的会话会被列出但无法回放（浏览器会折叠这样的路径段）；视图会提示改用 `/v1/audit?session_id=…` 读取。

视图中的每个值都来自审计日志，而审计日志的内容由智能体写入。页面将其设置为文本，绝不作为 HTML，并且不从其他来源加载任何内容。

---

## SSE（`/api/stream`）行为

- 仪表盘在页面加载时打开一个 `EventSource`，并处理其上的每条消息（该流发送未命名的 `check` 和 `resolved` 事件，参见 [`API.md`](API.md#get-apistream)）。每个事件都会加入实时流并刷新计数器；`REQUIRE_APPROVAL` 决策或 `resolved` 事件还会刷新待处理列表。
- 当消费者速度过慢时，服务器会静默丢弃事件并递增 `vanzik_sse_events_dropped_total{reason="slow_consumer"}`。UI 会表现为遗漏事件。
- **除 `EventSource` 原生行为之外，客户端没有其他自动重连机制。** 如果服务器重启，浏览器会在几秒内自行重连。如果反向代理关闭了流（空闲超时），`EventSource` 同样会重连。

### LIVE 徽标的含义

EventSource 打开时为绿色。断开连接时变为琥珀色/红色。该指示器**不是**对服务器的存活检查，它只反映本地流的状态。真正的存活检查请使用 `/health`。

---

## 会话过期

会话默认有效期为 `SessionTTL=1h`（可通过 `proxy.session.ttl` 配置）。此后：

- 下一个请求到达 `requireAuthOrSession`，找不到有效会话，返回 `401`。
- `agFetch` 拦截 `401`/`403` 并重定向到 `/dashboard` → 登录页面。
- 你重新输入 API 密钥，服务器签发新的会话。

要在整个操作员班次内保持登录，请调高 TTL：

```yaml
proxy:
  session:
    ttl: "8h"
```

需要重启服务器才能应用新的 TTL：它在启动时读取，策略重新加载（`--watch`）不会改变它。没有 SIGHUP 处理程序，因此 SIGHUP 会停止服务器，而不是重新加载。会话保存在内存中，因此重启还会让所有仪表盘用户退出登录。

---

## 安全响应头

仪表盘的响应带有：

```
X-Content-Type-Options: nosniff
X-Frame-Options: DENY
Referrer-Policy: no-referrer
Cache-Control: no-store
```

`X-Frame-Options: DENY` 意味着仪表盘**不能**嵌入 iframe。这是有意为之：嵌入会为批准/拒绝操作打开点击劫持的途径。

用户可控的字符串（命令、路径、理由）通过 `textContent` 和 `esc()` 辅助函数渲染，而不是 `innerHTML`。`command` 中形如 `<img src=x onerror=alert(1)>` 的命令会显示为字面文本。

---

## 仪表盘不做什么

- **它不会重新读取审计历史。** SSE 事件会实时插入到审计流的顶部；页面打开时加载的历史部分需要重新加载页面才能再次获取。
- **它不允许你编辑策略。** 策略更改在 YAML 中进行；文件发生更改时服务器会重新加载。
- **它不显示 `/metrics`。** 请使用 Prometheus/Grafana。
- **它不提供用户管理。** 只有一个 API 密钥，持有它的每个人都拥有完全访问权限。

---

## 嵌入或自定义

仪表盘的 HTML 位于 `pkg/proxy/server.go` 中，即 `dashboardHTML` / `loginHTML`。它有意采用不带打包工具的原生 HTML/JS，使构建保持无依赖。

如果你需要带有自有品牌的仪表盘，请在不同的路径上提供你自己的页面（通过反向代理或单独的静态服务器），并将 `/api/stats`、`/api/pending`、`/api/stream`、`/v1/audit`、`/v1/approve/{id}`、`/v1/deny/{id}` 用作后端 API；它们记录在 [`API.md`](API.md) 中。

---

## 相关文档

- [`docs/API.md`](API.md)：仪表盘调用的端点。
- [`docs/APPROVAL_WORKFLOW.md`](APPROVAL_WORKFLOW.md)：最终进入仪表盘待处理列表的端到端流程。
- [`docs/DEPLOYMENT.md`](DEPLOYMENT.md)：cookie 的 `Secure` 标志、反向代理请求头、跨源仪表盘主机的 CORS。
- [`docs/TROUBLESHOOTING.md`](TROUBLESHOOTING.md)：登录循环、SSE 断开、静默退出登录。
