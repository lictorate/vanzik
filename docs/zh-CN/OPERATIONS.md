# 运维指南

[English](../OPERATIONS.md) | **简体中文**

在生产环境中运行 Vanzik 的日常运维（Day-2）事项：日志轮转、扩展、容量限制和重启语义。请先阅读 [`docs/DEPLOYMENT.md`](DEPLOYMENT.md)，本指南假定你已经有一个配置正确的服务器。

---

## 审计条目是如何写入的

```mermaid
flowchart TB
    accTitle: 审计条目的生命周期
    accDescr: 条目经由有界队列到达后台写入器，由其脱敏并存储。无法入队或写入的条目会溢出到溢出文件并重试。
    decision["决策或处理结果"]
    queue["内存队列"]
    writers["后台写入器<br/>对机密脱敏"]
    spill["溢出文件"]
    log[("审计日志文件<br/>封存、轮转")]
    store[("store 后端")]
    feed["仪表盘实时流<br/>已脱敏"]
    decision --> queue
    decision --> feed
    decision -.->|"队列已满"| spill
    queue --> writers
    writers -->|"默认"| log
    writers -->|"audit-backend=store"| store
    writers -.->|"写入失败"| spill
    spill -.->|"每 5 s 重试"| queue

    classDef neutral fill:#6b74821a,stroke:#6b7482
    classDef vanzik fill:#b4453f26,stroke:#b4453f,stroke-width:2px
    class decision,feed,log,store,spill neutral
    class queue,writers vanzik
```

`/v1/check` 的响应从不等待这条路径，但使用 `--audit-buffered=false` 时除外，此时写入是同步的。队列大小、写入器和溢出文件由 `--audit-queue-size`、`--audit-workers` 和 `--audit-overflow-path` 设置（[`CLI.md`](CLI.md)）。强制终止时，仍在队列中的条目会丢失（[`THREAT_MODEL.md`](THREAT_MODEL.md#fail-open-与-fail-closed)）。

## 审计日志轮转

**Vanzik 默认会轮转 `audit.jsonl`。** 按大小触发的轮转程序开箱即启用，由以下 `vanzik server` 标志控制：

| 标志 | 默认值 | 用途 |
|---|---|---|
| `--audit-max-size-mb` | `100` | 当活动文件达到此大小（MiB）时轮转。设置为 `0` 可完全禁用轮转。 |
| `--audit-max-backups` | `5` | 保留的已轮转文件数量。更旧的文件会在轮转时删除。 |
| `--audit-max-age-days` | `30` | 已轮转文件在删除前的最长保留时间（天）。 |
| `--audit-compress` | `true` | 对已轮转文件进行 gzip 压缩（`.gz` 后缀）。 |

已轮转文件带有指向前一个分段的 `_meta.rotated_from` 链（参见 [`docs/FILE_FORMATS.md`](FILE_FORMATS.md#已轮转文件的头)），以便外部使用者拼接时间线。

> **不要叠加轮转程序。** **不要**再对 `audit.jsonl` 配置 `logrotate`（或任何外部轮转程序）：两个轮转程序作用于同一个文件会损坏轮转索引，并破坏 `_meta.rotated_from` 的连续性。请二选一。如果需要 `logrotate` 的归档语义，请先设置 `--audit-max-size-mb 0` 以禁用 Vanzik 自身的轮转程序。

无论由谁轮转，都有两个后续影响：

1. **磁盘用量**与请求量 × 保留期成正比增长。繁忙的部署每天可能产生数百 MB；默认设置将其限制在 5 个备份共 ~500 MiB。
2. **启动重放**从重放检查点（`<audit-log>.replay-checkpoint`，其中保存着累计计数）初始化决策计数器，并且只重新读取自检查点上次写入以来的条目（沿 `_meta.rotated_from` 链读取其间轮转的所有归档）。因此 `/metrics` 和 `/api/stats` 在重启后仍能保持与从未重启的进程一致的总数。文件审计日志记录器还会在每次轮转之后（在 `--audit-max-backups` 清理旧归档之前）以及关闭时重写检查点，因此被清理的文件仍保留其计数。没有检查点的启动（首次启动，或在 `vanzik migrate --reset-checkpoint` 之后）会将整个活动文件重放一次；数 GB 的活动文件会推迟计数器的准确性，直到扫描完成。`--audit-backend=store` 日志记录器没有检查点，每次启动都会重新查询存储。

### 向外部传输（与默认轮转兼容）

审计日志是仅追加的 JSON Lines，每行一个决策（schema 见 [`docs/FILE_FORMATS.md`](FILE_FORMATS.md)）。任何能处理换行分隔 JSON 的日志传输程序都适用，例如 Vector、Fluent Bit、Filebeat、Datadog agent 等。请将传输程序同时指向 `audit.jsonl` **以及**同目录下已轮转的 `audit.jsonl.<YYYYMMDDTHHMMSSZ>[.gz]` 文件（glob 为 `audit.jsonl.[0-9]*`，如果使用其他 `--audit-log` 路径则为 `<audit-log>.[0-9]*`；简单的 `audit.jsonl.*` 还会匹配到 `audit.jsonl.replay-checkpoint`）；传输程序无需截断任何内容。

### 禁用默认轮转（旧式 / 外部轮转方式）

设置 `--audit-max-size-mb 0`。此时 Vanzik 会以 `O_CREATE|O_WRONLY|O_APPEND` 和模式 `0600` 打开 `audit.jsonl`，并且从不轮转。当你运行着在上游处理轮转的托管日志管道时（例如通过 `tail -F` 读取的 sidecar），请使用此方式。

如果必须对 Vanzik 的审计文件使用 `logrotate`，请使用 `copytruncate` 指令**并**设置 `--audit-max-size-mb 0`：

```
/var/lib/vanzik/audit.jsonl {
    daily
    rotate 14
    compress
    copytruncate
    missingok
    notifempty
    create 0600 vanzik vanzik
}
```

请保留 `copytruncate`：默认的基于 `create` 的轮转会破坏 Vanzik 已打开的文件描述符。

### 缩短启动重放时间

如果相比磁盘用量你更在意重启延迟，请积极归档：

- 让 `audit.jsonl` 只保留最近 N 小时的决策。
- 将更早的内容全部传输到 `/v1/audit` 查询无需触及的外部存储（S3、GCS、Datadog 等）。

这样，历史审计查询就变成两级查找：近期条目来自本地文件，较早的条目来自外部存储。`/v1/audit` 的 `?offset=` + `?limit=` 支持在本地文件内分页；跨级分页由你负责。

---

## 审计脱敏

`vanzik server` 会在存储或显示之前对每个请求中的机密信息进行脱敏（`--audit-redact`，默认 `true`）。在命令、路径、域名、操作、URL、理由和每个 `meta` 值中，匹配的内容会被替换为 `[REDACTED]`。

**脱敏的内容：** Bearer 令牌，`Authorization:` / `x-api-key:` / `api-key:` 请求头的值，AWS 访问密钥（`AKIA…`），GitHub 令牌（`ghp_`、`gho_`、`ghs_`、`ghu_`、`ghr_`、`github_pat_`），Slack 令牌（`xox?-`），LLM 提供商密钥（`sk-…`），Google API 密钥（`AIza…`），JWT，PEM 私钥，以及 `secret=` / `token=` / `password=` / `api_key=` 键值对，外加策略的 `notifications.redaction.extra_patterns`。它基于模式匹配，尽力而为：如果机密信息的形态与以上任何一种都不匹配，则会按原样存储。

**作用位置：** 审计文件或存储、溢出文件、`GET /v1/audit`、SSE 流（因此也包括仪表盘实时流）以及 `/api/pending`。MCP 网关和 LLM 代理使用内置模式对其 `--fail-audit-log` 条目进行脱敏。脱敏在审计工作协程和 SSE 写入器中运行，而不在 `/v1/check` 请求协程中运行，但使用 `--audit-buffered=false` 时除外，此时审计写入本身就是同步的。

**哪些地方仍保留原始请求：**
- 审批存储（SQLite 或 Postgres 中的 `approvals` 表）：重放 `approval_id` 时会将重试请求与原始请求逐字段比较。请相应地保护 `vanzik.db` / 数据库凭证。
- 内存中的 `require_prior` 索引，直到下次重启；重启后它会从已脱敏的审计追踪重建，因此指名包含机密信息的命令的 `require_prior` 条件可能不再匹配。

**另请注意：** 只使用 `--policy` 文件中的 `extra_patterns`（不使用租户策略中的）；1.2.0 之前写入的审计文件不会被重写；通知此前就已脱敏，现在仍然如此。`--audit-redact=false` 会恢复逐字的审计内容，并在启动时记录 `WARNING: --audit-redact=false: …`。

## 封存与锚定

文件审计日志可以封存为哈希链：`vanzik server --audit-seal --audit-seal-key-file <key>`。每个条目都会获得 `seq`、`prev_hash` 和 `hash`，每个已轮转文件的文件头都会指明前一个文件的最后一个条目。`vanzik audit verify` 可离线检查所有这些内容。封存默认关闭，仅适用于文件后端（`--audit-backend=store` 与 `--audit-seal` 同时使用时会在启动时被拒绝），并且它不是加密。格式和哈希规则见 [FILE_FORMATS](FILE_FORMATS.md#当前的磁盘产物)。`vanzik setup` 会为新的安装启用封存，密钥位于 `<data-dir>/audit-seal.key`。

**密钥。** 任何随机字符串都可以；`openssl rand -hex 32 > audit-seal.key && chmod 600 audit-seal.key` 可生成合适的密钥。如果密钥文件缺失、为空或对所有用户可读，服务器会拒绝使用。请在审计主机之外保留一份副本：`verify` 需要它，而任何持有它的人都可以伪造有效的链。要更换密钥，请使用新的密钥文件重启服务器；重启之后的条目用新密钥封存，`verify` 则需要两个密钥（`--key-file old --key-file new`）。没有 `--audit-seal-key-file` 时，该链只是普通的 SHA-256，服务器会在启动时发出警告：它能显示简单粗糙的改动，但任何能写入该文件的人都可以重新计算它。

**锚点。** 锚点是链头，即最新已封存条目的 `seq` 和 `hash`。服务器在每个 `--audit-anchor-interval`（默认 `5m`，`0` 关闭周期性锚点；没有新的封存内容时跳过）、启动时、每次轮转时和关闭时发布一个锚点：

- 在 stderr 上输出一行日志 `audit anchor segment=<segment_id> seq=<n> hash=<hex>`，因此它会到达 journald、syslog 或任何收集服务器日志的程序；
- `/metrics` 上的 `vanzik_audit_seal_seq` 仪表（gauge）；
- `GET /v1/audit/head`（与 `GET /v1/audit` 一样需要 Bearer 或会话）可随时以 JSON 形式返回当前链头。参见 [API](API.md#get-v1audithead--租户感知镜像)。

请将锚点送到本机之外：把服务器日志转发到 SIEM、将该 gauge 采集到 Prometheus，或从另一台机器轮询 `/v1/audit/head` 并保存其返回内容。之后，`vanzik audit verify --anchor <seq>:<hash>` 会检查日志中是否仍包含具有该哈希的那个条目。

**verify 能证明什么。** 如果 `verify` 使用你的密钥通过，则说明没有已封存的条目被不持有密钥的人更改、移除、插入或重新排序，并且从现存最旧的文件到活动文件之间没有缺失任何文件。归档按写入顺序命名，且清理时先删除最旧的，因此 `verify` 能区分清理与归档被移除或断链：仍在磁盘上、但位于缺失链接之后的归档会被报告为已损坏。一旦某个文件声明自己已封存，没有哈希的条目就会被报告为插入的条目；使用 `--key-file` 时，如果日志完全没有声明封存，或只在所有条目之后才声明，则检查失败。没有密钥时，所有条目都未封存的日志会被报告为 `NOT SEALED`（退出码 1），绝不会报告为完好。如果锚点匹配，则说明截至该锚点 `seq` 的内容都没有被重写，即使是持有密钥的人也没有。

**它不能证明什么。**
- 最新的条目是否都在。从末尾截掉条目会留下一条更短但仍能通过验证的链。在截断之前获取的锚点能揭示这一点（`MISSING: the log ends at seq …`）；启动时与重放检查点的比对也能揭示（`WARNING audit: … possible truncation`、`vanzik_audit_seal_tail_mismatch_total`）。
- 关于已清理文件的任何情况。当 `--audit-max-backups` 或 `--audit-max-age-days` 删除归档时，`verify` 会说明链从哪里开始（`The chain starts at seq N (older files were pruned)`），并将位于已清理范围内的锚点报告为无法检查。
- 关于启用封存之前写入的条目的任何情况。`verify` 会对其计数，并说明它们不受保护。
- 条目是否属实。该链覆盖的是服务器在脱敏之后写入的内容。

关闭封存，或先关闭再重新开启，都会被报告为已损坏：以未封存方式写入的条目不受保护。写入过程中崩溃会留下被截断的行。服务器会将其结束（在重启时，或在写入不完整时立即进行），并写入一个 `_meta` 行，从最后一个完整条目继续该链；`verify` 会将被截断的行列为警告，并继续检查其后的所有内容。被截断的行后面必须有该 `_meta` 行，并且链从中断处准确延续；否则会被报告为已损坏。

`verify` 的退出状态：`0` 完好；`1` 已损坏，或锚点不匹配；`2` 命令行错误（或带密钥的日志未提供 `--key-file`）；`3` 有文件无法读取。`--output json` 会打印供脚本使用的报告。

## 多实例部署

副本可以通过 PostgreSQL 共享状态。你处于哪种模式取决于存储后端：

### 共享模式：PostgreSQL（v1.0）

在每个副本上设置 `--store-dsn postgres://…`，并为每个副本指定不同的 `--node-id`（默认为主机名；这对 pod 没问题，但对同一主机上的两个进程是错误的）。随后，副本会在每个 `--reconcile-interval`（默认 2s）通过后台对账收敛；策略执行热路径从不等待数据库。

```mermaid
flowchart TB
    accTitle: 通过 PostgreSQL 共享状态的副本
    accDescr: 每个副本依据自身内存应答检查，并在后台与 PostgreSQL 交换状态。
    clients["网关、代理、<br/>钩子、SDK"]
    replicaa["副本 A<br/>依据内存决策"]
    replicab["副本 B<br/>依据内存决策"]
    postgres[("PostgreSQL")]
    clients -->|"检查"| replicaa
    clients -->|"检查"| replicab
    replicaa <-.->|"后台<br/>同步"| postgres
    replicab <-.->|"后台<br/>同步"| postgres

    classDef neutral fill:#6b74821a,stroke:#6b7482
    classDef vanzik fill:#b4453f26,stroke:#b4453f,stroke-width:2px
    class clients,postgres neutral
    class replicaa,replicab vanzik
```

“共享”的确切含义：

- **限流桶和会话成本是有界超限的，而非全局严格。** 每个节点依据其内存视图执行限制，并在下一次对账时得知其他节点的消耗。在最坏情况下，每增加一个副本，放行量会超出限额 ≈ `reconcile-interval × peak rate`；稳态会收敛到全局限额。如果需要全局硬上限，请以上游限流器作为后盾。
- **审批在整个集群内可见。** 在节点 A 上创建的待处理审批可以通过节点 B 的仪表盘批准；处理结果在一个对账间隔内传播。相互冲突的处理结果收敛为 **DENY**，已处理的审批绝不会变回未处理，在任一节点上消费的一次性 ALLOW 一经对账即在整个集群内视为已用（在陈旧窗口内，抢先到达另一节点的重放仍可能在那里得到认可；如果该窗口对你很重要，请相应设定 `--reconcile-interval`）。每个节点自身的拒绝会立即执行（fail-closed）；只有*采纳*远端决策才受该间隔影响。

### 各实例独立模式：SQLite（默认）

有两类状态存储**不会**在副本之间传播（持久化使它们能在*重启*后保留，但每个副本都保有自己的工作副本）：

- **限流桶**（`pkg/ratelimit/ratelimit.go`）：键为 `"<scope>:<tenant>:<agent_id>"`；以轮询方式命中两个副本的智能体，每个时间窗口最多可获得 `2 × max_requests`。每个实例 `MaxBuckets = 10000`。
- **会话成本累加器**（`pkg/policy/engine.go` 的 `sessionCosts`）：以租户和 `session_id` 为键；每个副本依据其本地总额执行 `max_per_session`。`--session-cost-ttl` 会逐出空闲条目，但不会共享状态。

如果必须在*没有* PostgreSQL 的情况下运行多个副本，可采用以下缓解措施：

1. **只运行一个副本。** 纵向扩展。Vanzik 是对延迟敏感的 sidecar，通常不是吞吐量瓶颈：在 2.1.0 验证运行中（Apple M4，回环地址），随着智能体 ID 数量增长到 1000，单次检查的成本保持平稳。未测试更大规模的集群。
2. **固定会话。** 将负载均衡器配置为依据 `session_id`（请求头或 cookie）进行会话亲和。对于多会话智能体，限流桶仍会在副本之间出现偏差，但成本核算会变得准确。
3. **将限额除以副本数。** 如果运行 3 个副本并希望全局上限为 30 req/min，请设置 `max_requests: 10`。仅适用于稳态流量；突发行为仍不精确。
4. **在外部聚合。** 让每个副本向 Prometheus 提供 `/metrics`；针对声明速率与观测速率之间的总体偏差告警。请将 Vanzik 限流视为尽力而为，并以上游限流器（反向代理、CDN 或 API 网关）作为后盾。

---

## 审批队列容量

| 常量 | 值 | 来源 |
|---|---|---|
| `MaxPendingApprovals` | `10000` | `pkg/proxy/server.go` |
| 每个 SSE 订阅者的通道缓冲区 | `64` | `pkg/proxy/server.go` |

达到容量时的行为：

- 新审批进入已满的队列时，会在插入之前逐出最旧的一个**已处理**条目（`evictOldestResolvedLocked`）。未处理的待处理条目绝不会被逐出。
- 如果所有条目都未处理，则需要审批的 `/v1/check` 调用会得到 `503 Service Unavailable`，并带有 `Retry-After: 30`。批准或拒绝操作绝不会返回 `503`。
- 审批**在重启后保留**：`--persist`（默认 `true`）会将队列快照保存到 SQLite 存储，并在启动时恢复。只有使用 `--persist=false` 时，或对于在硬崩溃前最后 ≥1 s 的存储同步窗口内创建的条目，待处理审批才会丢失（此时轮询 `/v1/status/{id}` 的智能体会触发其 SDK 挂钟超时）。参见 [`CLI.md`](CLI.md#持久化与多租户v06)。

运维指南：

- **快速处理审批。** 积压 >1k 几乎总是意味着没有人在处理。
- **将 SDK 审批超时设置得高于你的人工 SLA**，但不要高到让重启悄无声息地挂起智能体。实用规则：`timeout = expected_human_response_time + restart_budget`。
- **避免在工作时间重启。** 如有可能，请在排空审批队列后采用滚动重启。
- **关注 `vanzik_pending_approvals`**（`/metrics` 中的 gauge）。持续增长 = 审批处理跟不上。

---

## 会话存储限制

| 常量 | 值 | 来源 |
|---|---|---|
| `SessionTTL` | `1h` | `pkg/proxy/auth.go`（默认值，可通过 `policy.proxy.session.ttl` 覆盖） |
| `MaxSessions` | `1024` | `pkg/proxy/auth.go`（不可配置） |

达到容量时，登录会先清扫过期会话；活动会话绝不会被逐出。如果存储仍然已满，`/auth/login` 会返回 `503`，并带有 `Retry-After: 5`（例如在异常的登录突发情况下）。

运维指南：

- 大多数部署永远不会接近 1024 个仪表盘会话。如果接近了，通常是机器人在探测 `/auth/login`，请用防火墙将其拦截。
- `MaxSessions` 目前还不能通过 YAML 配置。如果你确有正当需要，请创建 issue 说明使用场景。
- 会话 TTL **可以**配置：

  ```yaml
  proxy:
    session:
      ttl: "8h"   # dashboards stay logged in for an operator shift
  ```

---

## 通知器队列容量

| 常量 | 值 | 来源 |
|---|---|---|
| `DefaultWorkers` | `8` | `pkg/notify/notify.go` |
| `DefaultQueueSize` | `256` | `pkg/notify/notify.go` |
| `DefaultNotifyDispatchTimeout` | `10s` | `pkg/policy/engine.go` |

分发是**非阻塞**的：`Dispatcher.Send(event)` 为每个已配置的通知器将一个任务加入队列。如果队列已满（通常是由于 Slack webhook 缓慢），事件会被丢弃并计数：

- `vanzik_notify_events_dropped_total{notifier, reason}`：Prometheus 计数器。
- `notify.DroppedEvents`：供进程内 Go 使用者使用的原子 `uint64`。
- `vanzik_notify_queue_depth`：所有通知器共用的那个队列的当前深度（没有 `notifier` 标签）。
- `vanzik_notify_dispatch_duration_seconds{notifier}`：各目标 HTTP 延迟的直方图。

调优方式：

- 减少通知器扇出（去掉未使用的目标）。
- 调低各目标的 `timeout`，使不稳定的端点占用更少的工作协程。
- 为 Slack 设置较低的单目标 `timeout`，同时保持 webhook 的 `timeout` 较长（使用 `notifications.dispatch_timeout` + 各目标 `timeout`）。

---

## 会话成本清扫器

如果你的智能体使用长期存在的 `session_id`，`sessionCosts` map 可能会无限增长。有两个标志控制逐出：

```bash
vanzik server \
  --session-cost-ttl 24h \
  --session-cost-sweep-interval 1h \
  ...
```

- `--session-cost-ttl 0`（默认）：条目永不过期。
- `--session-cost-sweep-interval` 未设置时默认为 `max(ttl/4, 1m)`。

逐出数量非零时会记录 `INFO: session-cost sweeper evicted N entries (ttl=…)`。

权衡：如果智能体的空闲时间超过 TTL，较短的 TTL 会在运行途中重置会话总额。请选择大于会话内最长预期空闲间隔的 `ttl`。

---

## MCP 网关和 LLM API 代理

两个线路层执行点都是**无状态**的，会将每个受管控的请求发送到 Vanzik 服务器。可随意重启，启动时没有审计重放。

- **健康检查：** LLM API 代理在其监听端口上提供 `GET /healthz`，请将其用作就绪探针。MCP 网关是没有 HTTP 监听器的 stdio 桥接程序，请探测进程，而不是端口。
- **指标：** 两个代理二进制文件都不暴露 `/metrics`，由中央的 `vanzik server` 提供。在代理处哪些可观测、哪些不可观测，参见 [`OBSERVABILITY.md`](OBSERVABILITY.md#mcp-网关--llm-api-代理指标v05)。
- **审计保真度：** 如果中央服务器设有密钥，请也为 LLM API 代理和 MCP 网关提供 `--api-key`。它们自行作出的拒绝通过 `POST /v1/audit` 记录，而该端点需要密钥。没有密钥时：
  - LLM API 代理（格式错误的工具调用、重复的参数键、无法解码或无法管控的响应）会回退到 `/v1/check`，因此条目中记录的是引擎的裁决，而不是客户端收到的 DENY；对于重复的参数键，该裁决针对的是每个重复键的最后一个值。参见 [`LLM_API_PROXY.md`](LLM_API_PROXY.md#审计保真度)。
  - MCP 网关（参数别名冲突）没有回退方式：记录会被拒绝，只写入其 stderr 日志。DENY 本身不受影响。
- **关闭：** LLM API 代理会缓冲流式响应中的工具调用；收到 SIGTERM 时，它会用 10 s 排空进行中的请求，然后将其关闭。请为宿主设置高于 10 s 的停止超时（systemd 和 Kubernetes 的默认值 90 s 和 30 s 已满足）；更长的超时不会延长 10 s 的排空时间，而强制终止会截断客户端的响应。
- **版本偏差：** `/v1/*` 通信协议在 1.x 和 2.x 中已冻结，因此不同版本的服务器和代理可以互操作。先升级服务器、再升级代理，仍是安全的顺序。
- **拓扑：** 优先采用每个智能体一个 sidecar；共享代理会把所有智能体的生命周期耦合在一起。

---

## 备份

有三样东西值得备份：

1. **策略文件**（`configs/*.yaml`）：对其进行版本控制。每次更改都应通过提交落地，并尽可能经过 CI 中的 `vanzik validate` 检查。
2. **审计日志归档**：日志传输程序存入 S3 / 对象存储的内容。本地的 `audit.jsonl` 是工作副本，归档才是事实依据。请按照合规要求保留。
3. **持久存储**：`--data-dir` 中的 `vanzik.db` 及其 `-wal`/`-shm` 附属文件。它保存着待处理审批、限流桶、成本累加器，以及（使用 `--audit-backend=store` 时）审计追踪。请在进程停止时为其创建快照，或对正在使用的文件采用支持 SQLite 的工具（`sqlite3 .backup`）；在写入过程中仅复制 `vanzik.db` 可能产生残缺的备份。

仪表盘会话存储是唯一在设计上保持临时性的部分，不要备份它。

---

## 重启检查清单

在生产环境中计划重启之前：

- [ ] 已检查待处理审批（`curl .../api/pending`）：使用 `--persist`（默认）时，它们会在重启后保留，但进程停机期间无法处理；使用 `--persist=false` 时会丢失。
- [ ] 智能体处于空闲状态，或配置了宽裕的 `wait_for_approval` / `waitForApproval` 超时。
- [ ] 近期已归档审计日志，因此启动时的重放延迟是有界的。
- [ ] 你知道在新版本出现故障时如何回滚二进制文件（`vanzik version`）。

正常关闭会处理 SIGINT 和 SIGTERM：进程在退出之前会在 `ShutdownTimeout` 时限内排空进行中的请求。

缓冲审计日志记录器（默认）会在关闭时刷写其队列：最多等待 5 s 供写入器完成，然后最多再用 2 s 将溢出文件重放到日志中（最坏情况下共 7 s）；如果审计后端的停滞超过前面的 5 s，仍在排队的条目会写入溢出文件（`<audit-log>.overflow.jsonl`），并在下次启动时重放。强制终止（SIGKILL、OOM kill、断电）则没有机会这样做：日志中可能缺少最多为队列大小加工作协程数（默认为 1024 + 4）的已确认决策，而封存链不会显示缺口，因为序号是在写入时分配的。请为宿主设置高于 `ShutdownTimeout` 加 7 s 的停止超时。

---

## 容量规划

对于现代硬件上的单个副本：

- CPU：在 Apple M4 上通过回环地址测得，一个服务器可持续处理 1k RPS 的 `/v1/check`，p99 为 1.2 ms；开销主要来自策略评估和 JSON 解码。尚未在云端 vCPU 上测量，因此请预留余量，并在你自己的负载下查看 `vanzik_request_duration_ms`。
- 内存：基础 ~50 MB；仅在启动重放期间随审计日志大小线性增长。
- 磁盘：**由审计日志决定**。容量至少应为保留期所需空间的 2×。

如需更高的吞吐量，请在扩展之前用你的实际策略进行基准测试。响应头 `X-Vanzik-Policy-Ms`、`X-Vanzik-Audit-Ms`、`X-Vanzik-Total-Ms` 提供逐请求的耗时明细。

---

## 相关文档

- [`docs/DEPLOYMENT.md`](DEPLOYMENT.md)：反向代理、TLS、CORS、初始设置。
- [`docs/OBSERVABILITY.md`](OBSERVABILITY.md)：`/metrics`、告警。
- [`docs/FILE_FORMATS.md`](FILE_FORMATS.md)：审计日志 schema 和迁移格式。
- [`docs/TROUBLESHOOTING.md`](TROUBLESHOOTING.md)：按症状组织的诊断。
- [`docs/CONFIG.md`](CONFIG.md)：YAML 可调参数（会话 TTL、审计限制、请求体上限）。
