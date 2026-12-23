# 常见问题

[English](../FAQ.md) | **简体中文**

issue 和交流中经常出现的问题。如需按症状排查，参见 [`TROUBLESHOOTING.md`](TROUBLESHOOTING.md)。

---

### Vanzik 究竟是什么？

**一个线路层检查点**，位于 AI 智能体与它所触及的一切之间：shell、文件、网络、浏览器、MCP 服务器，以及模型本身。每个操作都会依据 YAML 策略进行评估，得出 `ALLOW` / `DENY` / `REQUIRE_APPROVAL`，其背后是仅追加的审计日志和人在回路的审批队列。

该检查点运行在三个层上，共用同一份策略 + 审计 + 审批队列：

- **MCP 流量** → `vanzik-mcp-gateway`（Claude Desktop、Cursor、Cline、Continue、Zed）
- **LLM API 调用** → `vanzik-llm-proxy`（OpenAI / Anthropic SDK 代码，通过 `OPENAI_BASE_URL` / `ANTHROPIC_BASE_URL`）
- **直接调用** → Python / TypeScript SDK + 框架适配器（LangChain、CrewAI、browser-use）

### 它是沙箱吗？

不是。Vanzik 不拦截系统调用，也不将进程容器化。一个掌控自身运行时的蓄意智能体，可以通过连接另一个 MCP 服务器或忽略 `OPENAI_BASE_URL` 来绕过检查点。如需强隔离，请将 Vanzik 与操作系统级沙箱（容器、seccomp、AppArmor）和网络出口控制搭配使用。

### 我需要修改智能体代码吗？

取决于所在的层：

- **MCP 网关**和 **LLM API 代理**：无需更改智能体代码。修改客户端配置的指向，或设置一个环境变量即可。
- **SDK**：每次调用显式执行 `guard.check(...)`（或使用 `@guarded`），或者用适配器包装框架工具。这是需要主动接入的层；适用于离线脚本、自定义传输，或者在你掌控每个调用点时作为建议性关卡。

### 我应该使用哪一层？

| 使用场景 | 最合适的选择 |
|---|---|
| Claude Desktop / Cursor / Cline / Continue / Zed | MCP 网关 |
| 已在使用 OpenAI / Anthropic SDK 的代码 | LLM API 代理 |
| 你掌控每个工具调用的自定义智能体代码 | SDK |
| 基于框架的智能体（LangChain、CrewAI、browser-use） | SDK 适配器 + 可选的 LLM API 代理 |
| 离线脚本 / 路径中没有网络监听器 | SDK |

各层可以组合使用：让网关*和* LLM 代理*和* SDK 使用同一份策略，是典型的生产环境形态。

### 为什么 `/v1/check` 不需要身份验证？

为了让智能体无需任何逐请求配置即可调用它。设置 `--api-key` 后，需要身份验证的端点是 approve、deny 和 status，`/v1/audit`（`GET` 和 `POST`）和 `/v1/audit/head`，`/v1/sessions`，仪表盘的 `/api/*` 路由，以及它们的 `/v1/t/<tenant>/…` 镜像；`/v1/check`、`/health`、`/v1/health` 和 `/metrics` 保持开放。如果你的威胁模型要求 `/v1/check` 经过身份验证，请在反向代理处设置关卡（源 IP 允许列表，或要求额外的请求头），参见 [`DEPLOYMENT.md`](DEPLOYMENT.md)。

### 我的智能体无法远程连接，但 `curl localhost:8080/health` 正常。

你在没有 `--api-key` 的情况下运行。没有它，服务器只绑定到 `127.0.0.1`。设置 `--api-key`（或 `VANZIK_API_KEY`）后，服务器会绑定 `0.0.0.0`。

### 必须在反向代理后面运行吗？

在生产环境中，是的：TLS 终止、连接池、静态 IP 和缓冲调优都属于边缘层。Vanzik 没有内置 TLS。nginx/Docker Compose/K8s 示例参见 [`DEPLOYMENT.md`](DEPLOYMENT.md)。

### 可以运行多个副本吗？

可以。将每个副本都指向 PostgreSQL（`--store-dsn postgres://…`）并指定不同的 `--node-id`，审批、限流桶和会话成本就会通过后台对账在整个集群中共享（默认每 2s 一次；策略执行热路径从不等待数据库）。请了解其语义：分布式限额是**有界超限**的，即在各节点收敛之前，短暂的突发可能超出上限，每增加一个副本约超出 `reconcile-interval × peak rate`；在一个节点上处理的审批会在一个对账间隔内到达其他节点，发生冲突时始终收敛为 DENY。使用默认的 SQLite 存储时，状态仍是**各实例独立**的：可通过负载均衡器亲和性固定会话、将限额除以副本数，或只用一个副本（通常绰绰有余，Vanzik 每个 vCPU 可处理 500+ RPS）。参见 [`OPERATIONS.md`](OPERATIONS.md#多实例部署)。

### 重启后我的审批队列是空的。审批去哪了？

不应该是空的：队列**默认持久化**。`--persist`（默认 `true`）会将审批、限流桶和会话成本累加器的快照保存到 SQLite 存储（`vanzik.db`），并在启动时恢复。如果重启后队列为空，请检查你是否在使用 `--persist=false`（仅内存），以及进程能否写入其 `--data-dir`。请注意，存储按 ≥1 s 的节拍同步，因此在崩溃前最后一秒内创建的审批仍可能丢失；在该窗口期间轮询的智能体会触发 SDK 超时，并收到 fail-deny 响应。参见 [`CLI.md`](CLI.md#持久化与多租户v06)。

### 审计日志会轮转吗？

会，轮转**默认开启**，由 `--audit-max-size-mb`（默认 100 MiB）、`--audit-max-backups`（默认 5）、`--audit-max-age-days`（默认 30）和 `--audit-compress`（默认 true）控制。**不要**再对 `audit.jsonl` 配置 `logrotate`：两个轮转程序作用于同一个文件会损坏轮转索引。参见 [`OPERATIONS.md`](OPERATIONS.md#审计日志轮转)。如需关闭（例如由外部日志传输程序处理轮转时），请设置 `--audit-max-size-mb 0`。另请注意启动重放：启动时会重新读取活动文件以及轮转链中已记录检查点的前段，用于初始化计数器。

### 为什么 `*.foo.com` 不匹配 `foo.com`？

这是标准的 glob 语义：`*.foo.com` 要求在 `foo.com` 之前至少有一个字符 + `.`。它匹配 `api.foo.com`，但不匹配根域名。如果两者都需要，请同时显式添加：

```yaml
- domain: "foo.com"
- domain: "*.foo.com"
```

完整的模式表参见 [`POLICY_REFERENCE.md`](POLICY_REFERENCE.md#模式匹配语义必读)。

### 可以只用 `time_window` 而不用 `require_prior` 吗？

不可以，这是**策略加载硬错误**。`time_window` 只有作为 `require_prior` 条件的修饰项才有意义（即“只有当先前的操作发生在此时间窗口内时才匹配”）。请移除孤立的 `time_window`，或添加 `require_prior` 子句。参见 [`DEPRECATIONS.md`](DEPRECATIONS.md)。

### Python 的 fail-closed 与 TypeScript 的 failMode：应该用哪个？

两个 SDK 都默认 **fail-closed**（Vanzik 服务器不可达 → `DENY`）。这符合通常的安全态势：防护服务器停机时，不执行操作。

- Python：`Guard(fail_mode="allow")` 选择启用 fail-open。
- TypeScript：`new Vanzik({ failMode: 'allow' })` 选择启用 fail-open。

仅当 Vanzik 只起建议作用时才使用 fail-open（例如，你在下游还有另一个执行层）。

### SQLite 审计后端可以用了吗？

可以，即持久存储后端：使用 `--persist --audit-backend=store` 运行，审计追踪就会写入 SQLite 存储中带索引的 `audit_entries` 表（写入通过异步缓冲区完成，不占用 /v1/check 热路径；store 后端会强制启用该缓冲区）。默认仍是带轮转的 JSON Lines 文件日志记录器。

### 管理审批人 / RBAC 的管理 API 在哪里？

没有这样的 API。只有**一个 API 密钥**，任何持有它的人都拥有对 approve/deny/audit/status 和仪表盘的完全访问权限。多租户策略和状态隔离是有的（`/v1/t/{tenant}/...` 路由加上 `vanzik tenant` CLI，参见 [`API.md`](API.md) 和 [`CLI.md`](CLI.md#vanzik-tenantv06)），但没有按审批人区分的身份，也没有 RBAC。目前，请像对待 root 密码一样对待 API 密钥。

### 可以在仪表盘中编辑策略吗？

不可以。策略是 YAML 文件，请在磁盘上编辑；服务器会在发生更改时热重载（通过文件系统事件，外加每 2 s 重新读取一次以补上遗漏的事件）。仪表盘端的策略编辑器已列入路线图。

### Vanzik 是否支持流式响应 / LLM 输出过滤？

流式响应：支持。LLM API 代理会管控 OpenAI 和 Anthropic SSE 流中的工具调用，扣留每个工具调用，直到 `/v1/check` 应答（参见 [`LLM_API_PROXY.md`](LLM_API_PROXY.md)）。输出过滤：不支持。Vanzik 对离散的操作（shell 命令、HTTP 调用、文件写入）作出决策，而不是对模型的文本 token。如需在生成时过滤内容，请使用另一层（例如提示词过滤库或输出扫描中间件）。Vanzik 关注的是智能体*做*什么，而不是它*说*什么。

### 如何在没有真实智能体的情况下测试策略？

三种方式：

1. **CLI validate**：语法 + 加载时检查：`vanzik validate --policy configs/my-policy.yaml`。
2. **直接使用 curl**：检查语义：
   ```bash
   curl -X POST http://localhost:8080/v1/check \
     -H 'Content-Type: application/json' \
     -d '{"agent_id":"test","scope":"shell","command":"rm -rf /"}'
   ```

3. **在 CI 中测试策略**：`vanzik test` 用包含请求和预期决策的 YAML 夹具文件运行策略，无需服务器，有用例失败时以非零状态退出。参见 [`CLI.md` § `vanzik test`](CLI.md#vanzik-test)。

### 运行 Vanzik 的开销有多大？

在 AMD Ryzen 7 5800X 上的微基准测试基线中，allow 路径上一次 `Engine.Check` 平均 ≈ 285 ns。在 Apple M4 上通过回环地址测得，完整的 `/v1/check` 路径在持续 1k RPS 下的 p99 为 1.2 ms；这是 p99，不是每个请求的上限，并且尚未在云端 vCPU 上测量（参见 [`SLO.md`](SLO.md)）。内存只在启动重放期间随审计日志大小线性增长。

### 可以把它当作库使用，而不运行防火墙吗？

Go 策略引擎（`pkg/policy`）、审计日志记录器（`pkg/audit`）、MCP 网关核心（`pkg/mcpgw`）和 LLM 代理核心（`pkg/llmproxy`）都是可导入的 Go 包。三个二进制文件（`vanzik`、`vanzik-mcp-gateway`、`vanzik-llm-proxy`）是它们的薄包装，而 SDK + 框架适配器则假定存在一个 HTTP 服务器端点；在进程内嵌入 SDK 这套用法并不常见，也不受支持。如果你想直接嵌入策略引擎而省去 HTTP 跳转，请取用 `pkg/policy/engine.go` 中的 `policy.Engine.Check`。

### 为什么用 YAML 而不是 JSON / HCL / Rego？

对于带注释的规则列表，YAML 对人友好。JSON 对嵌套规则来说过于繁杂；HCL/Rego 会增加外部运行时依赖。策略引擎足够小，更换语言是可行的，但 YAML 已覆盖所有已知的使用场景。如果你想要可编程的策略，请在自己的工具中封装 YAML 的生成。

### 我认为我发现了一个安全问题。应该向哪里报告？

发送电子邮件至 `hello@lictorate.com`。**请勿**创建公开的 issue。披露政策参见 [`SECURITY.md`](SECURITY.md)。

---

## 相关文档

- [`docs/TROUBLESHOOTING.md`](TROUBLESHOOTING.md)：按症状组织的诊断。
- [`docs/POLICY_REFERENCE.md`](POLICY_REFERENCE.md)：精确的策略 schema。
- [`docs/OPERATIONS.md`](OPERATIONS.md)：上文提到的日常运维事项。
