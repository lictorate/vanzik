# 可观测性

[English](../OBSERVABILITY.md) | **简体中文**

Vanzik 为监控暴露的所有内容：`/metrics` 端点、`/api/stats`、响应头计时，以及 Prometheus / 告警规则示例。

事实来源：`pkg/metrics/metrics.go`。

---

## `/metrics`：Prometheus 文本格式

- 无需身份验证，便于抓取。
- 始终为每个指标输出 `HELP` 和 `TYPE` 行，包括尚无观测值的指标。
- 零外部依赖：轻量的手写输出实现。

```bash
curl -s http://127.0.0.1:8080/metrics
```

### 计数器

| 名称 | 标签 | 统计内容 |
|---|---|---|
| `vanzik_checks_total` | — | 处理的所有 `/v1/check` 请求（所有决策之和，包括限流拒绝）。 |
| `vanzik_allowed_total` | — | `ALLOW` 决策。 |
| `vanzik_denied_total` | — | `DENY` 决策，包括限流拒绝。 |
| `vanzik_approval_required_total` | — | `REQUIRE_APPROVAL` 决策。 |
| `vanzik_rate_limited_total` | — | `_denied_total` 中由限流器产生的拒绝子集。 |
| `vanzik_request_rejected_total` | `reason` | 在策略评估**之前**被拒绝的请求。目前的原因：`body_too_large`。 |
| `vanzik_notify_events_dropped_total` | `notifier`、`reason` | 从未送达的通知事件。notifier ∈ {`webhook`,`slack`,`console`,`log`,`unknown`}；reason 目前为 `queue_full`。 |
| `vanzik_approvals_evicted_total` | `reason` | 审批队列的逐出次数。reason ∈ {`lru_resolved`, `queue_full`}。 |
| `vanzik_ratelimit_bucket_evictions_total` | `scope` | 因容量压力而逐出的限流桶（`MaxBuckets=10000`）。 |
| `vanzik_sse_events_dropped_total` | `reason` | 在到达订阅者之前被丢弃的 SSE 广播。reason 目前为 `slow_consumer`。 |
| `vanzik_audit_replay_entries_total` | — | 启动时为初始化计数器而重新读取的审计条目。 |
| `vanzik_audit_rotations_total` | — | 由大小阈值触发的活动审计文件轮转次数。 |
| `vanzik_audit_buffered_dropped_to_overflow_total` | — | 溢出到缓冲日志记录器溢出文件的审计条目（持久保存，并未丢失）。 |
| `vanzik_audit_buffered_drained_from_overflow_total` | — | 由恢复循环重新入队的溢出审计条目。 |
| `vanzik_audit_corrupt_lines_total` | — | 在 `Query()` 期间 JSON 解析失败而被跳过的审计行。 |
| `vanzik_audit_seal_tail_mismatch_total` | — | 封存审计日志的末尾早于重放检查点所记录链头的启动次数：条目可能已被移除。任何增长都值得检查（`vanzik audit verify`）。 |
| `vanzik_notify_spooled_to_disk_total` | — | 队列溢出时写入 `--notify-spool` 文件的通知事件（会重试，不会丢弃）。 |
| `vanzik_notify_despooled_total` | — | 重新入队等待分发的已落盘通知事件。 |
| `vanzik_deprecations_used_total` | `feature` | 使用已弃用功能的次数。键与 `docs/DEPRECATIONS.md` 一致。在 2.x 中，`audit.migration.v040_to_v041` 和 `audit.backup.v040` 都不调用 `deprecation.Warn`，因此无论它们是否运行，`vanzik_deprecations_used_total` 对它们都保持为 0。 |

### 仪表（Gauge）

| 名称 | 标签 | 报告内容 |
|---|---|---|
| `vanzik_pending_approvals` | — | 当前审批队列深度。 |
| `vanzik_ratelimit_buckets` | — | 当前跟踪的限流令牌桶。 |
| `vanzik_sse_subscribers` | — | 活动的 `/api/stream` 订阅者。 |
| `vanzik_notify_queue_depth` | — | 共享通知分发队列的长度（在最近一次入队时采样）。 |
| `vanzik_audit_buffered_queue_depth` | — | 在缓冲审计队列中等待的条目。 |
| `vanzik_audit_replay_duration_seconds` | — | 最近一次启动审计重放的挂钟时长。 |
| `vanzik_audit_seal_seq` | — | 最新发布的审计锚点的 `seq`：即最近一次锚定时封存链的链头（每个 `--audit-anchor-interval`、轮转时、启动时和关闭时）。`--audit-seal` 关闭时为 `0`。它应当只增不减；参见 [OPERATIONS § 封存与锚定](OPERATIONS.md#封存与锚定)。 |
| `vanzik_audit_migration_status` | `from`、`to`、`status` | 1 = 审计 schema 迁移的当前结果；同一 `(from, to)` 的非当前状态为 0。status ∈ {`ran`,`skipped`,`failed`}。 |

### 直方图

| 名称 | 单位 | 测量内容 |
|---|---|---|
| `vanzik_request_duration_ms` | ms | `/v1/check` 的端到端延迟。 |
| `vanzik_policy_eval_duration_ms` | ms | 仅 `Engine.Check` 内部的耗时。 |
| `vanzik_audit_write_duration_ms` | ms | 仅 `Logger.Log` 内部的耗时。 |
| `vanzik_notify_dispatch_duration_seconds` | 秒（带 `notifier` 标签） | 每个 `Notifier.Notify` 内部的耗时。 |

时长桶边界（ms，三个 `_ms` 直方图共用）：

```
0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000, 10000, +Inf
```

通知器直方图桶（秒）：

```
0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, +Inf
```

桶边界被视为稳定的契约。重新划分桶会使历史 Prometheus 数据失效。

---

## MCP 网关 / LLM API 代理指标（v0.5+）

**两个代理二进制文件都不暴露 `/metrics`。** LLM API 代理只提供其 API 路由和 `GET /healthz`；MCP 网关是 stdio 桥接程序，完全没有 HTTP 接口。两者的逐请求管控指标都通过**中央服务器**的 `/metrics` 提供，在审计流中以 `Entry.Transport` 区分（`llm_api_proxy` / `mcp_gateway`）。参见 [`PROXY_ARCHITECTURE.md`](PROXY_ARCHITECTURE.md) §8。

LLM 代理还会在自身进程中记录以下序列（`pkg/metrics`），但该进程不提供 `/metrics`。由于注册表是共享代码，中央服务器的 `/metrics` 也会列出全部八个，但它们在那里永远不会变化：两个无标签的读数为 `0`，六个 `provider` 计数器没有样本，因为计数发生在代理进程中，而不是服务器中。**不要对它们设置告警**，这样的告警永远不会触发。它们只对在进程内嵌入代理的代码有意义（列在此处是为了保留这些名称）：

| 名称 | 类型 | 标签 | 含义 |
|---|---|---|---|
| `vanzik_llmproxy_streams_active` | gauge | — | 打开的流式响应（受 `--max-concurrent-streams` 限制）。 |
| `vanzik_llmproxy_streams_rejected_total` | counter | — | 达到并发流上限时以 503 拒绝的流式请求。 |
| `vanzik_llmproxy_buffer_overflow_total` | counter | `provider` | 流式工具调用缓冲区超过 `--max-buffer-bytes`；转换为合成的拒绝回复。 |
| `vanzik_llmproxy_non_streaming_overflow_total` | counter | `provider` | 同上，针对非流式响应。 |
| `vanzik_llmproxy_protocol_violation_total` | counter | `provider` | 由于上游的工具调用结构无法绑定到可管控的调用，而以 fail-closed 方式拒绝的流：交错或冲突的 `tool_use` 块、没有打开任何块时到达的工具输入，或分散在多个 OpenAI choice 中的工具调用。还包括因存在仅大小写与执行点所读取的键不同的键而被拒绝的 OpenAI 响应（无论是否流式）和 Anthropic 非流式响应。客户端可见的规则字符串会指明是哪一种，参见 `docs/LLM_API_PROXY.md` §5.4。 |
| `vanzik_llmproxy_undecodable_tool_call_total` | counter | `provider` | 以 fail-closed 方式拒绝的非流式响应：响应体严格解码失败，但仍携带宽松的客户端 SDK 会在未经管控的情况下执行的工具调用。非零值通常意味着某个 OpenAI 兼容的适配层发出了类型错误的字段。还包括因存在以 UTF-8 字节顺序标记开头的行且携带工具调用而被拒绝的 OpenAI 和 Anthropic 流；任何探测都无法读取（类型错误的 `choices` 元素、`NaN` 或 `Infinity` 字面量）但携带 `tool_calls` 或 `function_call` 键的 OpenAI 响应体和流事件；以及携带 `tool_use` 块的同类 Anthropic 响应体。 |
| `vanzik_llmproxy_undecodable_content_encoding_total` | counter | `provider` | 以 fail-closed 方式拒绝的 2xx 响应：在代理完成 gzip 解码之后仍带有 `Content-Encoding`（`br`、`zstd`、`deflate`、叠加的或未请求的），因此执行点无法读取工具调用。包括流式和非流式。 |
| `vanzik_llmproxy_event_type_mismatch_total` | counter | `provider` | 以 fail-closed 方式拒绝的 Anthropic 流（`deny:llm_api_proxy:event_type_mismatch`）：某个事件的 SSE `event:` 名称与其 JSON `type` 不符，或某个事件携带数据但没有 `event:` 名称。SDK 依据名称分发，而执行点依据 type 分发，因此两者对这样的流会有不同的解读。非零值意味着上游或中间环节改写或删除了 `event:` 行。 |

MCP 网关自身不输出任何指标；其决策体现在中央服务器的审计流和计数器中。

**审批 ID 重放防御（中央服务器）：** `vanzik_approval_replay_mismatch_total`，非零即为安全告警。与之配套的 `vanzik_approval_replay_refused_total{reason="consumed"|"expired"}` 统计形态匹配但被审批状态机拒绝的重放（审批是一次性的，并受 `--approval-validity` 的时间限制）；`consumed` 计数上升意味着有某个程序正试图将一次人工审批复用于多次执行。

---

## Prometheus 抓取配置

```yaml
scrape_configs:
  - job_name: vanzik
    metrics_path: /metrics
    static_configs:
      - targets: ['vanzik.internal:8080']
    # /metrics is unauthenticated; gate at the network layer if needed.
    scrape_interval: 15s
    scrape_timeout: 10s
```

在进行路径重写的反向代理之后，请让 `/metrics` 保持不带前缀（不要添加身份验证请求头，该端点有意保持开放）。

---

## 告警规则示例

```yaml
groups:
  - name: vanzik
    rules:
      # Sudden spike of denies: either an attack or a policy that's too strict.
      - alert: VanzikDeniedSpike
        expr: rate(vanzik_denied_total[5m]) > 5 * rate(vanzik_denied_total[1h] offset 1h)
        for: 10m
        labels: { severity: warning }
        annotations:
          summary: "DENY rate 5× its 1h baseline"

      # Human approvers falling behind.
      - alert: VanzikPendingApprovalsGrowing
        expr: vanzik_pending_approvals > 100
        for: 15m
        labels: { severity: warning }
        annotations:
          summary: "Approval queue > 100 for 15m; triage is not keeping up"

      # Approval queue saturation — approaching 503s.
      - alert: VanzikApprovalQueueCritical
        expr: vanzik_pending_approvals > 9000
        for: 2m
        labels: { severity: critical }
        annotations:
          summary: "Approval queue near MaxPendingApprovals=10000"

      # Notifier events are being dropped — Slack/webhook probably slow.
      - alert: VanzikNotifierDrops
        expr: rate(vanzik_notify_events_dropped_total[5m]) > 0
        for: 10m
        labels: { severity: warning }
        annotations:
          summary: "Notifier {{ $labels.notifier }} dropping events: {{ $labels.reason }}"

      # p99 policy eval > 50 ms sustained — policy is heavy or a reload is contending.
      - alert: VanzikSlowPolicyEval
        expr: histogram_quantile(0.99, sum by (le) (rate(vanzik_policy_eval_duration_ms_bucket[5m]))) > 50
        for: 10m
        labels: { severity: warning }
        annotations:
          summary: "p99 Engine.Check > 50 ms"

      # Audit replay on startup is becoming the slow path.
      - alert: VanzikSlowAuditReplay
        expr: vanzik_audit_replay_duration_seconds > 30
        labels: { severity: warning }
        annotations:
          summary: "Startup audit replay > 30s; consider rotating the audit log"

      # Agents bypassing per-instance rate limits via multi-replica fanout.
      - alert: VanzikRateLimitBucketEviction
        expr: rate(vanzik_ratelimit_bucket_evictions_total[5m]) > 1
        for: 15m
        labels: { severity: info }
        annotations:
          summary: "Rate-limit buckets evicting in scope {{ $labels.scope }}"
```

---

## `/api/stats` 与 `/metrics`

| 端点 | 身份验证 | 适用场景 |
|---|---|---|
| `/metrics` | 开放 | Prometheus 抓取、告警、长期趋势。 |
| `/api/stats` | Bearer 或会话 | 仪表盘在每次页面加载时以及 SSE 事件时获取一次单个 JSON 数据块。开销低，O(1)，原子快照。 |

`/api/stats` 响应示例：

```json
{
  "total": 12034,
  "allowed": 10998,
  "denied": 842,
  "approvals": 194
}
```

如需待处理审批数，请使用 `/api/pending` 的长度。

**不要**在紧密循环中轮询 `/api/stats`；请使用 `/api/stream`（SSE）获取实时更新，并在重连时回退为请求一次 `/api/stats`。

---

## 响应头计时

每个 `/v1/check` 响应都带有三个计时响应头（值以 **ms** 为单位，精确到 3 位小数）。适用于无需抓取 `/metrics` 的临时调试。

| 响应头 | 测量内容 |
|---|---|
| `X-Vanzik-Policy-Ms` | `Engine.Check` 中的耗时。 |
| `X-Vanzik-Audit-Ms` | `Logger.Log` 中的耗时。 |
| `X-Vanzik-Total-Ms` | 服务器端到端处理时间，包括解码、限流、策略、审计、通知入队。 |

`Total - Policy - Audit` 近似于框架开销（JSON 解码/编码、限流查找、通知分发入队）。

---

## `/api/stream` 上的 SSE 事件类型

仪表盘和任何外部监听方都可以订阅。事件是以如下形式发送的 JSON 对象：

```
data: {"type":"check","timestamp":"…","request":{…},"result":{…}}\n\n
```

| 类型 | 何时发出 |
|---|---|
| `check` | 来自 `/v1/check` 的每个响应（任何决策，包括限流拒绝），以及每条 `POST /v1/audit` 记录。`REQUIRE_APPROVAL` 和 `DENY` 决策以 `check` 事件到达，请读取 `result.decision`。 |
| `resolved` | 对待处理审批的首次 `approve` / `deny`。`result.decision` 为 `ALLOW` 或 `DENY`，`result.reason` 为 `manually allow` / `manually deny`。重复相同的处理不会再次发送。 |

事件是未命名的 SSE 消息（没有 `event:` 字段），因此 `EventSource` 通过 `onmessage` 接收它们。除 `request` 和 `result` 之外，每个事件都带有 `transport`（`sdk`、`mcp_gateway`、`llm_api_proxy`，或编程智能体钩子的 `claude_code`、`cursor`、`gemini_cli`、`codex_cli`）；对于 `local` 以外的租户，还带有 `tenant`。`approval_required` 和 `denied` 是**通知器**事件类型（webhook / Slack / console），而不是流事件，参见 [`APPROVAL_WORKFLOW.md`](APPROVAL_WORKFLOW.md#2-通知扇出)。

速度过慢的消费者会丢失事件；参见 `vanzik_sse_events_dropped_total{reason="slow_consumer"}`。

---

## 快速调试检查清单

1. `curl -s localhost:8080/health`：服务器是否在运行？
2. `curl -s localhost:8080/metrics | head -80`：计数器是否在增长？待处理 gauge 是否合理？
3. `curl -D- -X POST localhost:8080/v1/check -d '{"scope":"shell","command":"ls"}'`：检查 `X-Vanzik-*-Ms` 响应头。
4. `curl -s -H "Authorization: Bearer $KEY" localhost:8080/v1/audit?limit=20`：查看最近 20 个决策。
5. `vanzik status`：以 CLI 方式查看健康状态 + 待处理审批。

---

## 相关文档

- [`docs/OPERATIONS.md`](OPERATIONS.md)：通知器队列容量规划、审计轮转、容量限制。
- [`docs/DEPLOYMENT.md`](DEPLOYMENT.md)：在反向代理之后安全地暴露 `/metrics`。
- [`docs/TROUBLESHOOTING.md`](TROUBLESHOOTING.md)：按症状组织；大多数条目都引用了可供确认的指标。
- [`docs/DEPRECATIONS.md`](DEPRECATIONS.md)：`vanzik_deprecations_used_total` 的功能键。
