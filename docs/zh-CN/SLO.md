# 服务级别目标：Vanzik v2.0

[English](../SLO.md) | **简体中文**

**状态：** 已建立基线（见下文 §基线）。以下目标是对单副本部署的运行预期，该部署使用进程内、由文件支持的审计日志记录器（默认）；当部署采用由存储支持的审计（`--audit-backend=store`）时，应重新审视。多节点部署（PostgreSQL，参见 [`COMPATIBILITY.md`](COMPATIBILITY.md#拓扑)）**按副本**适用这些目标；对账仅在后台进行，不涉及 `/v1/check` 路径。

## 范围内的服务

`POST /v1/check`：AI 智能体在每次敏感操作之前调用的策略执行端点。其他所有接口（审批、审计查询、仪表盘、SSE）均为尽力而为，**不**属于本 SLO。

## 工作负载假设

以下目标假定：

- **单副本** Vanzik 进程运行在普通硬件上（现代 x86 笔记本电脑 / 小型云虚拟机，≥4 核，≥8 GiB RAM，本地 SSD）。
- **进程内、由文件支持的审计日志记录器**（`audit.FileLogger` 写入本地 SSD）。网络附加存储会使审计写入的尾延迟恶化。
- **热路径中没有上游网络调用**：`/v1/check` 在同步应答时不会访问 webhook 或 Slack（通知通过非阻塞队列扇出；参见 `pkg/notify`）。
- **所有规则都能放入内存。** 引擎在读锁下依据单个 `*Policy` 快照进行评估；我们没有对超过几百条规则的策略建模。
- **`require_prior` 条件是 map 查找。** 服务器从其内存中的 `PriorActionIndex` 应答，而不是扫描审计日志（参见 [`POLICY_REFERENCE.md`](POLICY_REFERENCE.md)），因此它们处于这些目标之内。只有仅接入 `HistoryQuerier` 的嵌入方才会走日志扫描路径。
- **cost 作用域的流量只占总量的少数。** cost 请求会获取写锁；cost 作用域上持续的高争用不在范围内。

## 目标

| 指标                        | 目标                 | 原因                                              |
| --------------------------- | -------------------- | ------------------------------------------------- |
| `/v1/check` p50 延迟        | **< 1 ms**           | 引擎路径在内存中；使用默认的 `--audit-buffered` 时，审计条目会排队等待后台写入器。 |
| `/v1/check` p95 延迟        | **< 3 ms**           | 请求路径上没有任何环节等待磁盘：Vanzik 自身的代码从不调用 fsync；使用默认的 `--audit-buffered` 时，审计写入在后台写入器中运行（使用 `--audit-buffered=false` 时，写入位于请求路径上）；SQLite 存储在请求路径之后写入（WAL，`synchronous=NORMAL`，仅在检查点时同步）。 |
| `/v1/check` p99 延迟        | 1k RPS 下 **< 5 ms** | 为 GC 暂停和调度预留余量。实测：1.2 ms（见下文）。 |
| 吞吐量（持续）              | **≥ 1 000 RPS**      | 每个副本；使用 PostgreSQL 后端横向扩展（各副本目标不变，对账仅在后台进行）。 |
| 审计写入持久性延迟          | **< 100 ms**         | 从 `Log()` 返回到该条目可被 `Query` 读取之间的时间。 |
| 需要审批时的发出延迟        | **< 250 ms**         | `notify.Dispatcher` 队列深度 + 一次 webhook 跳转。 |

这些目标有两方面的支撑：下文 §基线 中的微基准测试，以及一个 CI 延迟关卡（`TestEngineCheck_P99LatencyGate`，`pkg/policy`）；当持久化同步器处于活动状态时，如果 `Engine.Check` 的 p99 超出 3 ms 预算，该关卡会使构建失败。在 2.1.0 验证运行中，完整的 HTTP `/v1/check` 路径在 **Apple M4 上通过回环地址、持续 1k RPS 时测得 p99 为 1.2 ms**。这是 p99，不是任何单个请求的上限：在那次 60 s 的运行中，最慢的请求耗时 11 ms。目前尚未在云端 vCPU 上进行任何测量。针对真实工作负载（实际的策略规模和并发度）的生产验证仍未完成，参见 §验证计划。

## 不属于本 SLO 的范围

- **高争用下的 cost 作用域。** `Engine.Check(scope="cost")` 会获取写锁，使成本预留和决策成为原子操作。针对同一 `Engine` 实例的大量并发成本检查会串行化。我们不对这种情况下的 p99 设定界限。
- **启动重放。** `NewServer` 会重新读取审计日志，以初始化内存中的决策计数器。数 GiB 的日志会推迟首次准确的 `/metrics` 抓取；这记录在 [`OPERATIONS.md`](OPERATIONS.md#审计日志轮转) 中，不属于稳态 SLO。
- 仪表盘身份验证路径上的 **CSRF / 会话存储争用**。仪表盘是开发者工具，不是承载负载的接口。

## 基线（在 v0.5.0 上采集，仍是记录在案的下限）

以下数字于 `2026-05-05` 使用 `make bench` 在 AMD Ryzen 7 5800X（16 线程，Windows 11，Go 1.26.1）上采集，使用本地 SSD。它们是热路径基本操作的微基准测试，而不是完整的端到端 RPS 测量，但它们界定了每个请求的下限。

| 基准测试                                     | ns/op   | B/op   | allocs/op |
| -------------------------------------------- | ------: | -----: | --------: |
| `BenchmarkEngineCheck_AllowFastPath`         |   284.9 |    104 |         6 |
| `BenchmarkEngineCheck_DenyDeepMatch`（100 条 allow + 1 条匹配的 deny） | 215.6 | 72 | 4 |
| `BenchmarkGlobMatch_DoubleStar/Match`        |   200.0 |    144 |         2 |
| `BenchmarkGlobMatch_DoubleStar/NoMatch`      |   196.9 |    144 |         2 |
| `BenchmarkFileLogger_Log`（单线程追加） | 4 546 | 336 | 2 |
| `BenchmarkDispatcher_Send_QueueFull`（饱和状态下的丢弃路径） | 3 010 | 483 | 30 |

**解读这些数字：**

- 引擎 `Check` 在常见的 allow 路径上 ≈ 285 ns / 6 次分配。加上每个请求 ≈ 4.5 µs 的审计写入，`/v1/check` 的同步下限远低于 **p50 < 1 ms** 的目标，为 HTTP 组帧和操作系统调度留有三个数量级的余量。
- 深层拒绝匹配路径（越过 100 条 allow 到达一条 deny）的单次操作成本实际上比 allow 快速路径*更低*：deny 匹配会在进行任何 allow 分配之前短路，而且 `formatRule` 对匹配的 deny 所做的字符串操作比 allow 消息格式更少，因此位于匹配的 deny 之前的长 allow 列表不会拖慢 deny 路径。
- 使用 `**` 的 `globMatch` 针对 5 段路径 ≈ 200 ns，无论匹配与否。两次分配的成本来自按段拆分的切片。
- `FileLogger.Log` 为 4.5 µs / 2 次分配 / 336 B，与以 `O_APPEND` 写入一行 ≈ 200 B JSON 的系统调用下限处于同一数量级之内。用批量写入取代逐记录的 `json.Encoder` 是显而易见的下一步优化。
- 在本次采集中，对完全卡死的队列执行 `Dispatcher.Send` 的成本 ≈ 3 µs。当前的构建在丢弃事件时不进行分配（0 B/op，0 allocs/op）；表中的 483 B / 30 次分配来自基线构建。

## 重新运行基线

```bash
make bench
```

该目标运行 `go test -bench=. -benchmem -run=^$ ./...`，因此只会触发基准测试（`-run=^$` 跳过常规测试），并报告分配情况。当基准测试发生实质性变化（退化 ≥ 10 %）时，请采集数字并替换上表。

## 验证计划

上述基准测试是记录在案的下限。CI 在每次推送时通过 `TestEngineCheck_P99LatencyGate` 以及启用持久化的 HTTP 路径检查（`TestIntegration_HotPathLatencyWithPersistence`）强制执行引擎路径预算。完整的 SLO 验证还需要：

1. 一个 `vegeta`/`hey` 测试框架，针对使用 `--policy configs/default.yaml` 和由 tmpfs 支持的审计日志运行的 `vanzik server`，以 1 kRPS 持续施压 5 分钟。**尚未自动化**（目前最接近的替代是 `pkg/persist` 测试套件内的并发浸泡测试 `TestIntegration_ConcurrentHotPathLatencyWithPersistence`，它对 p99 把关）。
2. 通过 `/metrics` 导出的延迟直方图（`vanzik_request_duration_ms`、`vanzik_policy_eval_duration_ms`、`vanzik_audit_write_duration_ms`）。
3. 由 Prometheus 的 `histogram_quantile(0.99, …)` 在 30 秒窗口上报告的 p99。

在该测试框架自动化之前，上述进程内微基准测试就是契约。
