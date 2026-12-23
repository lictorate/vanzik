# 调优参数

[English](../TUNING.md) | **简体中文**

所有会改变 Vanzik 运行时行为的设置，按更改方式分组，从最安全到最精细排列。

---

## 策略 YAML

这些设置位于策略文件（`configs/*.yaml`）的 `proxy:` 和 `notifications:` 顶层配置块，或各作用域的规则块中。服务器会在每次更改时重新加载该文件（`--watch` 只是增加一行日志），但只有规则会实时生效：`proxy:` 的值和通知器超时在启动时读取，因此更改它们需要重启（参见 [`CONFIG.md` § 与热重载的交互](CONFIG.md#与热重载的交互)）。

### `proxy.session`

```yaml
proxy:
  session:
    ttl: "1h"   # default; dashboard sessions expire this long after login
```

| 键 | 默认值 | 范围 |
|---|---|---|
| `ttl` | `1h` | 任何 `time.ParseDuration` 值。常见的操作员班次 = `8h`。 |

### `proxy.request`

```yaml
proxy:
  request:
    max_body_bytes: 1048576   # 1 MB
```

| 键 | 默认值 | 范围 |
|---|---|---|
| `max_body_bytes` | `1048576`（1 MB） | `0` 表示使用默认值；负值会导致加载失败。超过几 MB 的值会使 DoS 防护失去意义，请保持较小。 |

### `proxy.audit`

```yaml
proxy:
  audit:
    default_limit: 50    # example override — used when /v1/audit omits ?limit
    max_limit: 200       # example override — ?limit=N above this is silently clamped
```

| 键 | 默认值 |
|---|---|
| `default_limit` | `100` |
| `max_limit` | `1000` |

### `notifications.dispatch_timeout`

```yaml
notifications:
  dispatch_timeout: "10s"   # HTTP client timeout for webhook and Slack targets
```

默认 `10s`。它是每个 webhook 和 Slack 通知器的 `http.Client` 超时（入队从不阻塞）。如果有不稳定的通知器会使工作协程停滞，请将其设置得较短。

### 各作用域的 `rate_limit`

```yaml
rules:
  - scope: network
    rate_limit:
      max_requests: 60
      window: "1m"
```

各实例独立。多副本情况下的计算方法参见 [`OPERATIONS.md`](OPERATIONS.md#多实例部署)。

### 各作用域的 `limits`（cost）

```yaml
rules:
  - scope: cost
    limits:
      max_per_action: "$0.25"
      max_per_session: "$15.00"
      alert_threshold: "$0.15"
```

- `max_per_action`：高于此值硬性 DENY。
- `max_per_session`：当会话的累计成本（以租户和 `session_id` 为键）加上 `est_cost` 会超出此值时硬性 DENY。
- `alert_threshold`：单个操作超过此值时 REQUIRE_APPROVAL（不预留）。`max_per_action` 会先被检查，因此该阈值必须低于它：在此例中，成本介于 $0.15 与 $0.25 之间会得到 REQUIRE_APPROVAL，高于 $0.25 则得到 DENY。

---

## CLI 标志（重启后生效）

```bash
vanzik server \
  --policy /etc/vanzik/policy.yaml \
  --port 8080 \
  --api-key $KEY \
  --base-url https://guardrails.example \
  --allowed-origin https://app.example \
  --tls-terminated-upstream \
  --audit-log /var/lib/vanzik/audit.jsonl \
  --session-cost-ttl 24h \
  --session-cost-sweep-interval 1h \
  --data-dir /var/lib/vanzik \
  --audit-backend file \
  --watch \
  --dashboard
```

持久化相关参数（`--persist`、`--store-dsn`、`--data-dir`、`--audit-backend`）在 [`CLI.md`](CLI.md#持久化与多租户v06) 中介绍。

**多节点（仅限 PostgreSQL）：** `--reconcile-interval`（默认 `2s`）是唯一在收敛速度与存储流量之间进行权衡的参数。它同时界定了分布式限流的超限量（每增加一个副本 ≈ `interval × peak rate`）和跨节点审批的陈旧程度（另一节点上的处理结果或一次性消费会在一个间隔内到达）。将其减半会使两个窗口都减半，并使对账查询翻倍；`/v1/check` 热路径在任何情况下都不受影响。`--node-id` 是身份标识，不是调优参数，只需让每个副本各不相同即可。

完整列表参见 [`CLI.md`](CLI.md)。

---

## 硬编码常量（截至 v1.0）

这些目前**不可配置**。列出它们是为了让你了解运行时所面对的上限。更改其中任何一个都需要修改代码。

| 常量 | 值 | 来源 | 说明 |
|---|---|---|---|
| `MaxPendingApprovals` | `10000` | `pkg/proxy/server.go` | 已满时，新审批会逐出最旧的一个已处理条目；如果没有已处理条目，`/v1/check` 会得到 `503`，并带有 `Retry-After: 30`。 |
| `SSEChannelBufferSize` | `64` | `pkg/proxy/server.go` | 速度过慢的 SSE 消费者会丢失事件。 |
| `MaxSessions` | `1024` | `pkg/proxy/auth.go` | 登录时清扫过期会话；活动会话绝不会被逐出，因此达到上限时 `/auth/login` 返回 `503`，并带有 `Retry-After: 5`。 |
| `MaxBuckets`（限流器） | `10000` | `pkg/ratelimit/ratelimit.go` | 存在插入压力时逐出陈旧的桶。 |
| `DefaultWorkers`（通知器） | `8` | `pkg/notify/notify.go` | 用于分发的协程池。 |
| `DefaultQueueSize`（通知器） | `256` | `pkg/notify/notify.go` | 各通知器共用的队列深度。 |
| 策略文件核对间隔 | `2s` | `pkg/policy/watcher.go` | 文件系统事件会触发立即重新加载；还会按此间隔重新读取文件，以补上没有产生事件的更改，或在事件不可用时发挥作用。内容未变时不会再次解析。 |
| 直方图桶（ms） | `0.05..10000` | `pkg/metrics/metrics.go` | 契约：现有边界绝不改变（否则会使历史 Prometheus 数据失效）；0.05 和 0.1 是在 2.1.0 中新增的。 |
| 通知器直方图桶（s） | `0.005..10` | `pkg/metrics/metrics.go` | 同样的契约说明。 |
| 审计扫描器缓冲区 | 每行 `4 MiB` | `pkg/audit/logger.go` | 在标准库默认值的基础上调高，以容纳长行。 |
| `absoluteMaxBufferBytes`（LLM 代理） | `64 MiB` | `pkg/llmproxy/streaming.go` | 流式缓冲区的硬性安全上限。`MaxBufferBytes` 为 `0` 会禁用运维人员设置的上限（`--max-buffer-bytes` 本身拒绝 `0`；只有嵌入该包时才能做到），但此上限仍然适用：超过后流会以 fail-closed 方式被拒绝。 |

如果你需要在 YAML 中配置其中任何一项，请创建 issue 并说明使用场景。

---

## 环境变量

本页的参数都没有对应的环境变量。`VANZIK_API_KEY`、`VANZIK_URL` 和 `VANZIK_POLICY` 可代替标志；标志始终优先。完整列表：[`CLI.md` § 环境变量](CLI.md#环境变量)。

---

## 通常不需要调优的内容

- **直方图桶。** 重新划分桶会破坏历史 Prometheus 数据；更好的做法是在代码中添加新的直方图。
- **请求体上限。** 1 MB 已是典型 `CheckRequest` 的 10×；调高它会削弱 DoS 防护。
- **通知器工作协程。** 八个对大多数部署来说绰绰有余；事件被丢弃通常意味着*目标*缓慢，而不是工作协程太少。
- **限流的 `MaxBuckets`。** 每个实例跟踪 10k 个智能体，对几乎所有人来说都足够了。

---

## 相关文档

- [`docs/CONFIG.md`](CONFIG.md)：`proxy.*` 和 `notifications.*` 配置块的 YAML schema。
- [`docs/OPERATIONS.md`](OPERATIONS.md)：触及上限时该怎么办。
- [`docs/OBSERVABILITY.md`](OBSERVABILITY.md)：调优之前应关注的指标。
