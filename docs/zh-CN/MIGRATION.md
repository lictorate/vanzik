# 迁移指南

[English](../MIGRATION.md) | **简体中文**

本文档告诉运维人员在 Vanzik 各版本之间升级时会遇到什么。每个更改了磁盘状态、默认行为或运维人员可能依赖的契约的版本，都会在此有一节说明。

**从 AgentGuard 1.x 升级？** 在 2.0 之前，本项目名为 AgentGuard。请阅读 [v1.x 到 v2.0](#v1x-到-v20)：它说明了 2.0 安装程序会为你迁移哪些内容，包括仍在运行 `agentguard` 程序的编程智能体钩子。在它之前的各节描述以 AgentGuard 名称发布的版本，并使用当时的名称。

每项更改的单行摘要参见 `CHANGELOG.md`。深入的发布说明参见 `docs/releases/`。格式版本契约参见 `docs/FILE_FORMATS.md`。

---

## v0.4.0 → v0.4.1

*（在 v1.1.1 中更正：v0.4.1 从未打标签或发布，不存在相应的 Go 模块版本或 PyPI 版本。其更改首次随 v0.5.0 发布，因此这些步骤适用于从 v0.4.0 升级到 v0.5.0 或更高版本的情况。）*

### 自动发生的操作

v0.4.1 二进制文件首次针对由 v0.4.0 写入的审计文件启动时：

1. `v040_to_v041` 迁移检测到无头的 v1 审计文件。
2. 它将逐字节的备份写入 `<audit-log>.v040-backup`（模式 `0600`）。
3. 它就地重写活动文件，以 `schema_version: 2` 头记录作为第一行。
4. 它验证重写后的文件可以正常解析，并且包含与备份相同数量的记录。
5. 启动继续进行。

如果任何步骤失败，服务器会拒绝启动，保持原始文件不变，并打印恢复路径。不会留下部分迁移的状态。

### 你应该做什么

**无需任何操作。** 迁移会在启动时运行。但如果你想预览：

```bash
agentguard migrate --dry-run --audit-log /var/lib/agentguard/audit.jsonl
```

这会记录打算执行的操作而不触及磁盘。请用它确认检测到的文件与你的预期相符。

### 回滚到 v0.4.0

步骤：

1. 停止 v0.4.1 服务器。
2. `cp <audit-log>.v040-backup <audit-log>`：该备份正是 v0.4.0 写入的文件。
3. 将二进制文件替换为 v0.4.0。
4. 启动。

v0.4.0 不理解 schema 2 的头，会拒绝读取已迁移的文件；这正是备份的用途。如果你有意删除了备份，则不支持降级。

**备份会保留。** 原计划在 v0.4.3 中进行的移除从未发布：`v040_to_v041` 迁移及其 `.v040-backup` 仍在 2.0 中（`vanzik migrate --list` 会显示它），没有任何版本会删除该备份。为使降级路径不受磁盘清理影响，请将 `.v040-backup` 复制到服务器之外。

### 值得了解的行为变化

- **审计重放使用检查点。** 首次启动所需时间与以往相同（一次完整重放）。后续启动几乎是即时的：服务器从 `<audit-log>.replay-checkpoint` 处恢复。
- **审计轮转的基础组件已包含在 `pkg/audit` 中，但在 v0.4.1 中默认未接入。** 在此版本上请继续从外部轮转 `audit.jsonl`。轮转将在 v0.5 中默认接入；轮转程序会对已轮转的文件进行 gzip 压缩，并携带 `_meta.rotated_from` 指针，使启动重放能够沿链前进。
- **ApprovalQueue 的逐出采用 LRU**，而不是批量丢弃。在极端负载下，如果没有已处理的条目且队列已满，新的审批会返回 `503` 和 `Retry-After`。之前的行为是静默丢失状态。如果你抓取 `agentguard_approvals_evicted_total{reason}`，就会看到这些事件。
- **会话存储在达到上限时拒绝新的登录**，而不是静默逐出最旧的会话。如果你经常运行超过约 1000 个并发仪表盘会话，新的登录会得到 `503`；请注销空闲标签页以释放槽位。
- **`/v1/audit?limit=` 首次得到遵循。** 仪表盘现有的 `?limit=200` 查询现在最多返回 200 个条目（截取到新的 `proxy.audit.max_limit`，默认 `1000`）。依赖硬编码 `100` 的脚本会看到最多达到所请求数量的条目。

### 首次加载时可能看到的弃用警告

- `WARN deprecation feature=policy.time_window_without_require_prior ...`：解决方法是在策略规则中将 `time_window` 与 `require_prior` 配对，或完全移除 `time_window`。v0.5.0 会在加载时拒绝该策略。

升级到 v0.5.0 之前，请在 `/metrics` 中检查 `agentguard_deprecations_used_total`。

### 强制完整重放

服务器绝不会因检查点而拒绝启动：缺失、损坏或过时的检查点会自动触发完整重放。如需显式强制执行（例如从备份恢复审计文件之后）：

```bash
agentguard migrate --reset-checkpoint --audit-log <path>
```

这会删除 `<path>.replay-checkpoint`，即 `agentguard serve` 读取的文件，并打印 `checkpoint removed` 或 `no checkpoint found`。下次服务器启动会执行完整重放（与 v0.4.0 相同）并写入新的检查点。

---

## v0.4.1 → v0.5.0

### 自动发生的操作

- 审计日志的二进制格式与 v0.4.1 相同（`schema_version: 2`）。不会运行文件重写。
- 由 v0.5+ 二进制文件写入的新审计条目带有额外的顶层 `transport` 字段（`"sdk"`、`"mcp_gateway"` 或 `"llm_api_proxy"`）。该字段纯粹是新增的：现有读取方会忽略未知的顶层键，因此不提升 schema 版本。
- `runServe` 默认构造轮转日志记录器（`--audit-max-size-mb 100`、`--audit-max-backups 5`、`--audit-max-age-days 30`、`--audit-compress true`）。升级后首次重启时，活动的 `audit.jsonl` 会继续追加；一旦超过大小阈值，轮转程序就会启动，已轮转的文件会以 `audit.jsonl.YYYYMMDDTHHMMSSZ.gz`（使用 `--audit-compress=false` 时为 `audit.jsonl.YYYYMMDDTHHMMSSZ`）的形式出现在活动文件旁边。

### 你应该做什么

1. **检查审计日志的轮转链。** 如果你目前针对 `audit.jsonl` 运行 `logrotate`（或任何其他外部轮转程序），请执行以下**一项**操作：
   - **推荐：** 禁用你的外部轮转程序。AgentGuard 内置的轮转程序通过标志处理大小、时间和保留。
   - **或者**保留 `logrotate`，并传入 `--audit-max-size-mb 0` 以禁用 AgentGuard 的轮转程序。请在 `logrotate` 配置中使用 `copytruncate`（参见 [`OPERATIONS.md`](OPERATIONS.md#审计日志轮转)）。

   **不要同时运行两者**：双轮转程序链会损坏 `_meta.rotated_from` 的连续性，并破坏启动重放的沿链遍历。

2. **在策略 YAML 中排查没有 `require_prior` 的 `time_window`。** v0.5.0 将其从 WARNING 提升为加载错误。请找出任何带有 `conditions.time_window` 但没有同级 `conditions.require_prior` 的规则，将它们配对，或从规则中去掉 `time_window`。v0.4.1 的 `agentguard_deprecations_used_total{feature="policy.time_window_without_require_prior"}` 计数器可以告诉你运行时是否触发过该警告。如果计数器为零，并且你的策略在 v0.4.1 下可以正常解析，那么 v0.5 也能正常加载它。

3. **决定是否采用新的策略选项：**
   - **`mcp_tool` 作用域**：如果你使用 MCP 网关，请至少为 `scope: mcp_tool` 编写一条规则（`configs/default.yaml` 随附一个示例；参见 [`POLICY_REFERENCE.md`](POLICY_REFERENCE.md#mcp_tool-作用域)）。网关会对 `mcp_tool` 以及映射到的具体作用域（例如 `shell` 或 `network`）进行双重检查，因此省略 `mcp_tool` 规则会使每个工具调用都被默认拒绝。
   - **`tool_scope_map`**：供运维人员覆盖网关和 LLM 代理的工具→作用域映射。可选；内置默认值适用于大多数设置。如果你的策略需要以不同于默认值的作用域管控某些工具，请为其添加覆盖。
   - **`unmapped` 哨兵值**：如果你运行 LLM API 代理，请决定你的默认拒绝策略：为代理无法分类的工具调用编写 `scope: unmapped` 规则（拒绝或需要审批）。对于 `unmapped` 拒绝，代理会返回合成的拒绝回复。

4. **部署新的二进制文件**（可选，但这是主打功能）：
   - `go install github.com/Caua-ferraz/AgentGuard/cmd/agentguard-mcp-gateway@v0.5.0`
   - `go install github.com/Caua-ferraz/AgentGuard/cmd/agentguard-llm-proxy@v0.5.0`

   两者共用中央服务器的策略文件（将同一个 `policy.yaml` 挂载到全部三个进程中；每个进程都会在其更改时热重载）。

5. **将 Python SDK 安装更新**到 Python 3.9+。v0.5 不再支持 3.8（上游于 2024 年 10 月停止支持）。`pyproject.toml` 的最低版本现在为 `requires-python = ">=3.9"`。

### 值得了解的新标志（`agentguard serve`）

- `--audit-max-size-mb`、`--audit-max-backups`、`--audit-max-age-days`、`--audit-compress`：轮转参数（见上文）。
- `--audit-buffered`（默认 `true`）、`--audit-queue-size`、`--audit-workers`、`--audit-overflow-path`：缓冲异步审计日志记录器。热路径不再阻塞在审计互斥锁上；当队列饱和时，磁盘溢出持久化会写入 `<audit-log>.overflow.jsonl`。`--audit-buffered=false` 恢复 v0.4.x 的同步路径。
- `--debug-pprof` 和 `--debug-pprof-port`（默认 `6060`）：仅限 localhost 的 pprof 监听器。默认关闭；如需远程性能分析，请通过 `kubectl port-forward` 或 `ssh -L` 建立隧道。

### 新的 CLI 子命令

- `agentguard check`：针对本地策略文件的一次性策略检查（或从 JSONL stdin 批量检查），无需经过 HTTP 服务器。适用于 CI 关卡和 pre-commit 钩子。参见 [`CLI.md`](CLI.md#vanzik-check)。

### 值得了解的行为变化

- **仪表盘按 `transport` 为审计条目添加标签。** SDK 调用方仍标记为 `sdk`；MCP 网关和 LLM API 代理的条目分别带有 `mcp_gateway` 和 `llm_api_proxy`。可通过 `/v1/audit?transport=mcp_gateway` 或 `agentguard audit --transport mcp_gateway` 进行过滤。
- **`/v1/check` 在请求体中接受 `schema_version: "v1"`。** 省略时仍默认为 v1；非 v1 的值会以 `400` 被拒绝。v0.4.1 的 SDK 客户端已经与通信格式匹配（该字段对它们不透明）；自行编写 JSON 的自定义客户端应当添加它。
- **`agentguard_*_duration_ms` 的直方图桶扩展到 1 s 以上**（新的 2500 ms、5000 ms、10 000 ms 桶）。现有仪表盘仍可使用；带有新桶的直方图与旧数据点共存（Prometheus 会跨两者计算汇总）。

### 回滚到 v0.4.1

支持，但有一点需要注意：由 v0.5 二进制文件写入的审计条目带有 `transport` 字段，v0.4.1 读取方会忽略它，但该字段会保留在磁盘上。因此，只有当你需要由 v0.5 二进制文件重新读取这些条目并保持该字段完整时，降级才是有损的（v0.4.1 二进制文件会通过 `Logger.Query` 以 `Transport == ""` 发出它们）。

步骤：

1. 停止 v0.5 服务器、MCP 网关和 LLM API 代理。
2. 将中央服务器的二进制文件替换为 v0.4.1。
3. 如果你开启了内置轮转，请在启动 v0.4.1 之前，删除任何已轮转的 `audit-*.jsonl[.gz]` 文件，或将其移出审计目录：v0.4.1 不知道如何遍历轮转链。
4. 如果你关闭了之前的外部轮转配置，请将其恢复。
5. 启动 v0.4.1 服务器。

### 强制完整重放

与 v0.4.0 → v0.4.1 相同：`agentguard migrate --reset-checkpoint --audit-log <path>` 会删除 `<path>.replay-checkpoint`。下次服务器启动会执行完整重放（现在会遍历轮转链）并写入新的检查点。

---

## v0.5.0 → v0.5.1

### 自动发生的操作

- **服务器端没有任何操作。** 没有文件重写，没有策略 schema 更改，没有审计格式更改。
- 中央服务器、MCP 网关和 LLM API 代理全部提升到 v0.5.1；现有的 v0.5.0 审计日志可正常重放，现有的 v0.5.0 策略可原样加载。

### 你应该做什么

1. **将 Python 提升到 ≥ 3.10。** v0.5.1 不再支持 Python 3.9（上游于 2025 年 10 月停止支持；`mcp` 可选依赖此前已要求 >=3.10）。`pyproject.toml` 现在为 `requires-python = ">=3.10"`。仍在使用 3.9 的用户应固定到 `agentguardproxy==0.5.0`，或升级其解释器。

   ```bash
   pip install --upgrade "agentguardproxy==0.5.1"   # 3.10+ only
   ```

2. **更新框架适配器。** 如果你编写的 v0.5.0 代码绕过了组合包装器的 isinstance 问题（例如对 LangChain 使用 `Tool.from_function(func=lambda x: gt.invoke(x))`，或跳过了 `Agent(tools=[GuardedCrewTool(...)])`），现在可以直接传入这些包装器。v0.5.1 的适配器原生继承 `langchain_core.tools.BaseTool` 和 `crewai.tools.BaseTool`。参见 [`ADAPTERS.md`](ADAPTERS.md)。

3. **（可选）关闭新的更新提示。** `agentguard` 二进制文件的每个子命令（自 v1.1.0 起为除 `serve` 之外的每个子命令）会在启动时异步检查 GitHub Releases API，如果发布了更新的版本，则打印一行 stderr。在不希望出现 stderr 干扰的脚本化环境中，请设置 `AGENTGUARD_NO_UPDATE_CHECK=1`。参见 [`CLI.md`](CLI.md#启动时的更新提示v051)。

### 新增接口

- **`AGENTGUARD_NO_UPDATE_CHECK`** 环境变量：禁用 v0.5.1 的启动更新提示。只有 `agentguard` 二进制文件执行该检查；MCP 网关和 LLM 代理从未执行过。
- **`make test-all` / `scripts/test-all.sh`**：Go + 策略 YAML + Python SDK + TypeScript SDK 测试套件的单一入口，带有 PASS / FAIL / SKIP 摘要；如有任何套件失败则以 1 退出。参见 [`CONTRIBUTING.md`](CONTRIBUTING.md#运行完整的测试套件)。

### 回滚到 v0.5.0

很简单。v0.5.1 没有引入磁盘状态、schema 提升或通信协议更改：

1. 重新安装 v0.5.0 二进制文件（`go install …@v0.5.0`）。
2. 重新安装 v0.5.0 版本的 Python SDK：`pip install --upgrade "agentguardproxy==0.5.0"`。
3. 启动。两个方向都不需要数据迁移。

运维人员可能注意到的唯一行为差异：v0.5.0 的 Python SDK 在 CrewAI 1.x + pydantic 2.12 / langgraph 1.0 + langchain_core 1.x 上，无法通过框架的 `isinstance(thing, BaseTool)` 检查，这正是 v0.5.1 修复的缺陷。如果你降级并运行较新的框架，请固定到较旧的 `crewai<1.0` / `langchain<1.0` 系列。

---

## v0.5.x → v0.7.0（包含 v0.6 里程碑）

v0.5.2 是维护版本（工具链更新，无需迁移）。**v0.7.0 从未打标签或发布**：没有 v0.7.0 的 Go 模块版本，也没有 v0.7.0 的 PyPI 版本。v0.6 里程碑（持久化 + 多租户）只打了 `V0.6.0` 标签，这是 `go install` 无法解析的大写标签（PyPI 上确实有 `agentguardproxy==0.6.0`）。以下更改首次随可安装的版本发布是在 **v0.9.0**：请从 v0.5.x 直接升级到 v0.9.0 或更高版本，并将本节与 § v0.7.0 → v0.9.0 一并应用。完整详情：[`releases/v0.7.0.md`](../releases/v0.7.0.md)。*（在 v1.1.1 中更正：本节此前称直接升级到 v0.7.0 是受支持的路径；v0.7.0 从未发布。）*

### 自动发生的操作

- **`serve` 默认变为有状态。** 首次运行会在工作目录中创建 `agentguard.db`（SQLite，WAL）（用 `--data-dir` 更改位置）；审批、限流桶和成本累加器现在在重启后保留。`--persist=false` 恢复旧的纯内存行为。不会重写任何现有文件，存储是新的产物。
- **没有通信或格式更改。** `schema_version: "v1"`、`/v1/...` 和 `/v1/t/{tenant}/...` 路由系列以及审计 JSONL（`schema_version: 2`）都向后兼容。

### 你应该做什么

1. **为该进程提供可写的 `--data-dir`**（或有意以 `--persist=false` 运行），并将 `agentguard.db` + `-wal`/`-shm` 纳入备份计划，参见 [`OPERATIONS.md`](OPERATIONS.md#备份)。
2. **检查以 `action` 为键的文件系统规则。** 裁决现在在各集成路径之间保持一致；此前省略 `action` 的 CrewAI/MCP 路径现在会发送它，因此预计会出现新的（正确的）匹配。
3. **（可选）采用新的运维接口：** `--fail-audit-log`（两个代理上的中断时段拒绝审计）、`--notify-spool`（通知溢出落盘）、`--audit-backend=store`、`agentguard tenant put|list|rm` 和 `agentguard check --watch`。

### 回滚到 v0.5.x

重新安装 v0.5.x 二进制文件。它们会完全忽略 `agentguard.db`（如果你想要干净的目录树，请删除它）；存储在其中的待处理审批会丢失，与 v0.5.x 的内存行为一致。

---

## v0.7.0 → v0.9.0

### 自动发生的操作

- **没有。** v0.9.0 是稳定化版本，而不是功能或格式更改。没有文件重写、策略 schema 更改、通信协议更改或审计格式更改。
- `/v1/check` 的请求/响应形态、审计日志（`schema_version: 2` JSONL）、策略 schema（`version: "1"`）以及每个 CLI 标志/子命令都与 v0.7 **逐字节兼容**。现有审计日志可正常重放；现有策略可原样加载；现有 SDK 客户端和代理无需更改即可互操作。

### 发生了什么变化

- **更正了审计“可察觉篡改（tamper-evident）”的措辞，仅涉及文档。** 审计日志一直是仅追加的 JSON-Lines 日志，没有密码学封存，README 和 FAQ 现在也是这样说明的。没有更改任何代码路径或磁盘字节。如果你的合规状况依赖于 “tamper-evident” 一词，请按照文档现在描述的方式实现：将审计日志转发到仅追加 / WORM 存储（S3 Object Lock、SIEM 或 syslog）。
- **v0.9 的接口面稳定化现已记录**在 [`COMPATIBILITY.md`](COMPATIBILITY.md) 中：策略 schema、通信协议、审计格式和 CLI 已稳定（1.0 的冻结目标），自 1.0 起“只增不改”成为硬性规则。这是意图声明，而不是行为更改。

### 你应该做什么

1. **将二进制文件和 SDK 替换为 0.9.0。** 无需更改配置或数据。

   ```bash
   go install github.com/Caua-ferraz/AgentGuard/cmd/agentguard@v0.9.0
   go install github.com/Caua-ferraz/AgentGuard/cmd/agentguard-mcp-gateway@v0.9.0
   go install github.com/Caua-ferraz/AgentGuard/cmd/agentguard-llm-proxy@v0.9.0
   pip install --upgrade "agentguardproxy==0.9.0"
   # TypeScript SDK: not on npm at 0.9.0 — build it from plugins/typescript
   ```

   *（在 v1.1.1 中更正：此代码块此前以 `npm install @agentguard/sdk@0.9.0` 结尾。该 npm 软件包与 AgentGuard 无关；TypeScript SDK 未在 0.9.0 发布。自 1.1.1 起，它以 `@lictorate/agentguard` 的名称位于 npm 上。）*

2. 如果你需要篡改可察觉性，**（可选）将审计日志转发到 WORM 存储**，参见 README 中关于审计的条目和 [`COMPATIBILITY.md`](COMPATIBILITY.md)。

### 回滚（没有 v0.7.0 构建）

v0.9.0 没有引入磁盘状态、schema 提升或通信协议更改，但 v0.7.0 从未发布，因此没有该版本可供重新安装。请改为回滚到 v0.5.2，参见上文*回滚到 v0.5.x*：v0.5.x 会忽略 `agentguard.db`，因此存储在其中的待处理审批会丢失。*（在 v1.1.1 中更正：此处此前称应重新安装 v0.7.0 的二进制文件/SDK。）*

---

## v0.9.0 → v1.0.0

### 自动发生的操作

- **首次启动时进行新增式的存储 schema 迁移。** `approvals` 表通过带防护的 `ALTER TABLE` 增加三个列（`consumed_at`、`resolved_via`、`resolved_from`，即一次性消费标记和处理者字段），并为多节点对账创建两个新表（`rate_consumption`、`cost_consumption`）。该迁移是幂等的，只增不改，不重写现有行；v1.0 之前的审批会以未消费/未标记的状态加载。无需备份步骤，也不涉及 `agentguard migrate`。
- 其他一切不变：`/v1/check` 的请求/响应形态、审计格式（`schema_version: 2`）和策略 schema（`version: "1"`）与 v0.9 逐字节兼容。

### 值得了解的行为变化

- **审批的处理结果是一次写入的。** 再次批准已批准的 ID（或再次拒绝已拒绝的 ID）仍是幂等的空操作，但*相互冲突的*再次处理现在会返回 `409 Conflict` 和结构化响应体，而不是静默翻转决策。任何依赖通过重新 POST 来翻转的做法都必须停止；那正是“最后写入者胜出”的漏洞。
- **已处理的 ALLOW 是一次性且有时限的。** 携带 `approval_id` 的首次 `/v1/check` 重试会消费它；之后的重放会重新进入审批流程。认可期限由 `--approval-validity`（默认 `5m`；`0` 恢复 v1.0 之前的无限期窗口）限定。以前会被认可的、延迟很久的重试，现在会作为全新的审批请求返回。
- **格式错误的流式工具调用现在以 fail-closed 方式处理。** 如果已完成的工具调用所组装的参数不是有效的 JSON，LLM API 代理会拒绝（并审计）它，而不是静默丢弃它并在流的其余部分失去可见性。
- **域名匹配不区分大小写。** 针对 `evil.com` 的 deny 规则现在匹配 `EVIL.com`。（无意中）依赖区分大小写的域名规则的策略，现在会以不区分大小写的方式评估。
- **多节点需要主动启用。** 除非你设置 `--store-dsn postgres://…`，否则一切不变；零配置的 SQLite 默认行为与 v0.9 完全相同（对账定时器保持关闭）。参见 [`OPERATIONS.md`](OPERATIONS.md#多实例部署)。

### 你应该做什么

1. **将二进制文件和 SDK 替换为 1.0.0。** 单节点部署无需更改配置或数据。

   ```bash
   go install github.com/Caua-ferraz/AgentGuard/cmd/agentguard@v1.0.0
   go install github.com/Caua-ferraz/AgentGuard/cmd/agentguard-mcp-gateway@v1.0.0
   go install github.com/Caua-ferraz/AgentGuard/cmd/agentguard-llm-proxy@v1.0.0
   pip install --upgrade "agentguardproxy==1.0.0"
   # TypeScript SDK: not on npm at 1.0.0 — build it from plugins/typescript
   ```

   *（在 v1.1.1 中更正：此代码块此前以 `npm install @agentguard/sdk@1.0.0` 结尾。该 npm 软件包与 AgentGuard 无关；TypeScript SDK 未在 1.0.0 发布。自 1.1.1 起，它以 `@lictorate/agentguard` 的名称位于 npm 上。）*

2. 如果你运行（或计划运行）多个副本：请配置 PostgreSQL，设置 `--store-dsn postgres://…`，并为每个副本设置不同的 `--node-id`；在确定 `--reconcile-interval` 的大小之前，请阅读 [`COMPATIBILITY.md`](COMPATIBILITY.md#拓扑) 中的有界超限语义。

### 回滚到 v0.9.0

支持。schema 更改是新增式的：v0.9.0 二进制文件可以读取 v1.0 使用过的 SQLite 存储（多出的列和表会被直接忽略）。回滚时有两方面会降级：一次性消费标记不再强制执行（v0.9 早于该功能，因此先前已用掉的 ALLOW 会在其保留窗口内变为可重放），并且任何以 Postgres 为后端的部署都必须恢复为单节点 SQLite（v0.9 没有 Postgres 后端）。

---

## v1.1.0 → v1.1.1

从 1.0.x 升级？请先阅读 [`CHANGELOG.md`](../../CHANGELOG.md) § 1.1.0 的 Compatibility 部分。本节只涵盖 1.1.0 → 1.1.1。

### 自动发生的操作

- 磁盘上没有任何变化：没有存储 schema、审计格式或检查点更改。`/v1/check`、审计格式（`schema_version: 2`）和策略 schema（`version: "1"`）保持不变。

### 值得了解的行为变化

- **`agentguard-llm-proxy --listen :PORT` 在没有 `--proxy-api-key` 时拒绝启动。** 没有主机的监听地址会绑定所有网络接口，但 1.1.0 将其视为回环地址，并在没有入站身份验证的情况下启动。现在它会以状态 2 退出，并提示 `--listen ":8081" has no host, so it binds every interface …`。如果只需要回环地址，请使用 `127.0.0.1:PORT`；如果你确实打算在所有网络接口上监听，请设置 `--proxy-api-key`。
- **随产品提供的 `configs/default.yaml` 针对示例 fetch 和 GitHub MCP 服务器作了更改。** 只有当你直接运行该文件时才有影响；你先前制作的副本保留其旧规则。
  - `fetch:*` 调用需要审批。获批之后，映射到的 `network` 检查仍然适用，因此只有允许列表中的主机才能通过。在 1.1.0 中，官方 fetch 服务器的 `fetch:fetch` 工具不匹配任何规则，因而被默认拒绝。
  - `github:*` 不再位于 `tool_scope_map` 中。GitHub 调用仍需要审批，获批的调用现在可以运行。在 1.1.0 中，映射到的 `network` 检查在 GitHub 的参数中找不到域名，因而拒绝了每个调用，无论是否获批。
- **`go install` 构建会显示更新提示。** 使用 `go install …@vX.Y.Z` 或 `@latest` 安装的二进制文件，其交互式子命令现在会在启动时检查 GitHub Releases API，如 [`CLI.md`](CLI.md#启动时的更新提示v051) 所述；在 1.1.0 中，这些构建报告 `commit=dev` 并跳过检查。`serve` 仍然从不检查。设置 `AGENTGUARD_NO_UPDATE_CHECK=1` 可退出。
- **`agentguard version` 可以标识更多构建。** `go install` 构建打印 `agentguard 1.1.1 (module v1.1.1)` 而不是 `(dev)`；在 git 检出目录中执行的 `go build` 打印短修订号。匹配字面 `(dev)` 的脚本需要更新。
- **`make docker-run` 需要 `AGENTGUARD_API_KEY`。** 它会将密钥传入容器，并在该变量未设置时于构建镜像之前停止。没有密钥时，服务器会绑定容器自身的回环地址，因此发布的端口从未有过应答。

### 你应该做什么

1. **将二进制文件和 Python SDK 替换为 1.1.1。**

   ```bash
   go install github.com/Caua-ferraz/AgentGuard/cmd/agentguard@v1.1.1
   go install github.com/Caua-ferraz/AgentGuard/cmd/agentguard-mcp-gateway@v1.1.1
   go install github.com/Caua-ferraz/AgentGuard/cmd/agentguard-llm-proxy@v1.1.1
   pip install --upgrade "agentguardproxy==1.1.1"
   ```

2. **TypeScript SDK：从 npm 安装并更新你的导入。** 自 1.1.1 起，该 SDK 以 `@lictorate/agentguard` 的名称位于 npm 上。在此之前，它只能从 `plugins/typescript` 构建，其软件包名为 `@agentguard/sdk`，因此导入路径发生变化：

   ```bash
   npm uninstall @agentguard/sdk   # the old package name
   npm install @lictorate/agentguard@1.1.1
   ```

   ```ts
   // before
   import { AgentGuard } from '@agentguard/sdk';
   // after
   import { AgentGuard } from '@lictorate/agentguard';
   ```

3. 如果你以 `--listen :PORT` 启动 LLM 代理，请将其改为 `127.0.0.1:PORT`，或添加 `--proxy-api-key`。
4. 如果你的 MCP 客户端配置仍然启动 `npx -y @modelcontextprotocol/server-fetch`（一个从未在 npm 上存在过的软件包，因此该命名空间始终为空），或已弃用的 `@modelcontextprotocol/server-github`，请切换到 [`examples/`](../../examples/) 中的启动器：`uvx mcp-server-fetch` 和 GitHub 的 `ghcr.io/github/github-mcp-server` 镜像。

### 回滚到 v1.1.0

支持：磁盘上没有任何变化。回滚会重新引入 `--listen :PORT` 漏洞，即代理会在没有入站身份验证的情况下在所有网络接口上启动，因此请在回滚之前使用 `127.0.0.1:PORT` 或设置 `--proxy-api-key`。`@lictorate/agentguard` 在 npm 上没有 1.1.0 版本；要回滚 TypeScript SDK，请在 `v1.1.0` 标签处构建 `plugins/typescript`。

---

## v1.1.x → v1.2.0

本节涵盖 1.1.0 和 1.1.1 → 1.2.0。从 1.0.x 升级？请先阅读 [§ v1.1.0 → v1.1.1](#v110--v111) 以及 [`CHANGELOG.md`](../../CHANGELOG.md) § 1.1.0 的 Compatibility 部分。

1.2.0 修复了一个高严重性的策略绕过，以及在对 1.1.1 进行完整本地测试时发现的九个中等严重性问题。其中几项修复会改变你已有策略作出的决策，因此请在升级之前阅读*行为变化*。

### 自动发生的操作

- 没有磁盘格式更改。存储 schema、审计格式（`schema_version: 2`）、重放检查点和策略 schema（`version: "1"`）保持不变，1.2.0 可以读取 1.1.x 写入的一切。
- 新的审计条目在写入时会对机密信息进行脱敏（见下文）。磁盘上已有的条目不会被重写。
- 文件审计日志记录器会在每次轮转之后以及关闭时重写重放检查点，而不仅是在启动时。

### 值得了解的行为变化

**策略评估**

- **复合 shell 命令会逐条命令检查。** 在 1.1.x 中，shell 规则的 glob 匹配整个命令行，单个 `*` 会匹配其中的每个运算符，因此 `allow: "ls *"` 也会允许 `ls /tmp; rm -rf /`。包含 shell 语法（`;`、`&&`、`||`、`|`、`&`、换行、`$( )`、反引号、`<( )`、子 shell、重定向）的 shell 命令，现在会拆分为 shell 将运行的各条简单命令：
  - 针对整条命令的 `deny` 和 `require_approval` 规则首先运行，与以前相同。
  - 然后对每条命令单独检查（先 deny，再审批，再 allow，最后默认拒绝），并以最严格的裁决为准。
  - 每个重定向目标都会按 `filesystem` 写入（`>`、`>>`）或读取（`<`）检查。`/dev/null` 和 `2>&1` 之类的描述符复制会被忽略。
  - 自身包含 shell 语法的 allow 模式，例如 `cat * | head *`，会逐条命令匹配。
  - 拆分程序无法安全处理的命令（heredoc、`$(( ))`、不成对的引号、嵌套深度超过 8 层）会以 `deny:shell:unparseable_command` 被拒绝。

  没有 shell 语法的命令，其匹配方式与以前完全相同。使用随产品提供的 `configs/default.yaml` 时：

  | 命令 | 1.1.x | 1.2.0 |
  |---|---|---|
  | `ls /tmp; rm -rf /` | ALLOW | REQUIRE_APPROVAL（`rm -rf *`） |
  | `ls /tmp && sudo rm -rf /` | ALLOW | REQUIRE_APPROVAL（`sudo *`） |
  | `echo x > /etc/passwd` | ALLOW | DENY（`deny:filesystem:write`） |
  | `cat README.md \| head -5` | ALLOW | DENY：没有规则允许 `head -5` |
  | `git status && git diff` | ALLOW | ALLOW |

  第四行最有可能影响正常工作的设置：**只有当管道或命令链中的每条命令都被允许时，整体才会被允许。** 请为你的智能体所串接的命令添加 allow 规则，或添加包含该运算符的 allow 模式。详情：[`POLICY_REFERENCE.md`](POLICY_REFERENCE.md#复合-shell-命令)。
- **共用同一作用域的规则配置块会合并。** 1.1.x 会停在某个作用域首个作出决策的配置块上，因此只要第一个匹配，同一作用域的第二个配置块就会被忽略：`allow: "*"` 之后跟着单独的 `deny: "rm *"` 配置块，会允许 `rm -rf /`。具有相同作用域的配置块（位于 `rules:` 中，或某个智能体的 `override:` 中）现在会在加载时合并，每次合并都会记录警告。**如果两个被合并的配置块设置了不同的 `rate_limit` 或不同的成本 `limits`，策略将不再加载**，因为保留任何一个都会静默丢弃另一个。这是在 1.1.x 上能加载的策略在 1.2.0 上无法加载的唯一情形：`serve` 会在启动时退出，而热重载会保留先前的策略并记录 `Policy reload failed`。
- **只携带 `url` 的 `network` 和 `browser` 检查会与 URL 的主机匹配。** `POLICY_REFERENCE.md` 一直是这样说明的，但 1.1.x 只读取 `domain`，因此每个此类检查都会被默认拒绝，即使主机在允许列表中也是如此。1.1.x 所拒绝的检查现在可能会被允许。显式的 `domain` 仍然优先，主机的取法与 HTTP 客户端相同：`https://api.github.com@evil.com/` 按 `evil.com` 检查。
- **MCP 网关检查 URL 的主机，而不是它旁边的 `domain` 参数。** 对于映射到 `network` 或 `browser` 的工具，1.1.x 会先从 `domain`、`host` 或 `hostname` 参数取域名，然后才是 URL，因此模型可以将允许列表中的域名与位于另一主机上的 URL 配对。如果有 `url` 参数，网关（以及 Python MCP 适配器）现在会检查 URL 的主机；相对或格式错误的 URL 不产生域名，因而被拒绝。接受 `domain` 或 `host` 参数而没有 `url` 的工具，其检查方式与以前相同。
- **与内置作用域只差一两处编辑的作用域名称会在加载时给出警告**（`scope "shel" is not a built-in scope — did you mean "shell"?`）。策略仍会加载；自定义作用域仍然有效。

**审计追踪**

- **默认对机密信息进行脱敏。** 在 1.1.x 中，只有通知会被脱敏；智能体命令中的密钥、令牌和密码会原样存储在审计日志中，并由 `GET /v1/audit`、SSE 流、仪表盘和 `/api/pending` 显示。`serve --audit-redact`（默认开启）现在也会在这些地方进行脱敏，使用通知的模式（在 1.2.0 中扩展了 `sk-…` 密钥、Google `AIza…` 密钥、GitHub 令牌类型、JWT、PEM 私钥以及 `Authorization` / `x-api-key` 请求头的值），再加上策略的 `notifications.redaction.extra_patterns`。因此，宽泛的额外模式现在也会对审计内容脱敏。脱敏在审计工作协程中运行，而不在 `/v1/check` 请求路径上。`--audit-redact=false` 恢复原样内容，并记录启动警告。参见 [`OPERATIONS.md`](OPERATIONS.md#审计脱敏)。
- **`agentguard audit` 先显示最新的条目。** 在 1.1.x 中，`--limit 20` 返回最旧的 20 个匹配项。`--order asc` 恢复旧的顺序。`GET /v1/audit` 仍默认最旧的在前；如需最新的在前，请传入 `order=desc`。仪表盘的历史记录现在加载最新的 200 个条目。

**随产品提供的 `configs/default.yaml`**（你先前制作的副本保留其旧规则）

- `find … -exec`、`-ok` 和 `-delete` 需要审批。
- 文件系统 MCP 服务器的 `edit_file`、`move_file` 和 `create_directory` 工具与 `write_file` 一样被拒绝。在 1.1.x 中，它们匹配 `fs:*` 的 allow。

**Python SDK**

- **CrewAI 适配器需要 CrewAI 1.0 或更新版本**，在较旧的版本上会引发 `ImportError`。在 CrewAI 0.19x 上，crew 通过适配器未包装的路径运行智能体工具调用，因此看似受管控的工具实际上并未受管控。`crewai` 可选依赖现在为 `crewai>=1.0,<2.0`，这也修复了 `pip install agentguardproxy[all]` 解析到 CrewAI 0.193 的问题。
- `mcp` 可选依赖允许 MCP 2.x（`mcp>=0.9,<3.0`）。

### 新增接口

- `serve --bind <host>`：在一个地址上监听。没有 `--api-key` 时只接受回环地址；其他任何地址都会以状态 2 退出。
- `serve --audit-redact`、`validate --strict`（策略加载时带有警告则以 1 退出）、`audit --order asc|desc` 和 `agentguard --version`。
- `GET /v1/audit?order=asc|desc`（以及租户镜像）。任何其他值返回 400。
- Python：`agentguard.__version__`。
- Go 包，均为新增：`policy.LoadFromFileWithWarnings`；`proxy.IsLoopbackHost` 以及 `proxy.Config.Redactor` / `BindHost`；`audit.WithTransform`、`audit.EntryTransform`、`audit.Checkpointer`、`(*audit.FileLogger).EnableCheckpoints`、`audit.QueryFilter.Desc` 和 `audit.BufferedAsyncOpts.Transform`；`(*notify.Redactor).RedactRequest` 和 `RedactString`。

### 你应该做什么

1. 在替换服务器之前，**使用 1.2.0 二进制文件验证你的策略**：

   ```bash
   agentguard validate --strict --policy /etc/agentguard/policy.yaml
   ```

   出现错误表示同一作用域的两个配置块设置了不同的限流或成本限制；请保留一个。关于已合并配置块的 `WARN` 告诉你哪些规则现在会一起应用；关于作用域名称的 `WARN` 很可能是拼写错误。
2. **通过 1.2.0 重放你最近的 shell ALLOW**，以查看它会阻止哪些串接的命令。`audit.jsonl` 是你的 1.1.x 服务器的审计日志：

   ```bash
   jq -c 'select(.request.scope == "shell" and .result.decision == "ALLOW") | .request' audit.jsonl \
     | agentguard check --policy /etc/agentguard/policy.yaml --batch \
     | grep -v '^ALLOW'
   ```

   请为希望继续允许的命令添加 allow 规则。
3. **替换二进制文件和 SDK。**

   ```bash
   go install github.com/Caua-ferraz/AgentGuard/cmd/agentguard@v1.2.0
   go install github.com/Caua-ferraz/AgentGuard/cmd/agentguard-mcp-gateway@v1.2.0
   go install github.com/Caua-ferraz/AgentGuard/cmd/agentguard-llm-proxy@v1.2.0
   pip install --upgrade "agentguardproxy==1.2.0"
   npm install @lictorate/agentguard@1.2.0
   ```

4. 如果你在 CrewAI 0.x 上使用 CrewAI 适配器，请将 CrewAI 升级到 1.x。
5. 如果某个脚本按顺序解析 `agentguard audit` 输出，或依赖机密信息出现在审计追踪中，请传入 `--order asc` 或 `--audit-redact=false`。

### 回滚到 v1.1.x

支持：磁盘上没有任何格式更改，1.1.x 可以读取 1.2.0 写入的检查点。回滚会重新引入复合 shell 和重复配置块绕过，并且新的审计条目会再次以未脱敏的形式存储。1.2.0 写入的条目保持脱敏状态。

---

## v1.2.x → v1.3.0

1.3.0 添加了带有单行安装程序的预构建版本、`agentguard setup` 以及 Claude Code 集成，并重新设计了命令行。策略的决策与 1.2.0 完全相同。可能让你意外的是命令行：某些过去会忽略部分输入的命令，现在会据此采取行动。

### 自动发生的操作

- 没有磁盘格式更改。存储 schema、审计格式、重放检查点和策略 schema 保持不变，1.3.0 可以读取 1.2.x 写入的一切。
- 不会替你进行任何设置：只有当你运行 `agentguard setup` 并作出选择时，它才会写入策略、密钥、数据目录和登录服务。

### 值得了解的行为变化

**命令行**

- **参数之后的标志现在生效。** `agentguard approve ap_1 --url https://guard.example` 过去会在 `http://localhost:8080` 上批准，因为标志解析在 `ap_1` 处停止。现在，在每个命令上它都会发往你给出的 URL。
- **多余的参数会报错**（退出码 2），而不会被忽略，适用于每个命令以及 `agentguard-mcp-gateway` 和 `agentguard-llm-proxy`。**请检查你的 MCP 客户端配置：** 如果某个 `--upstream` 命令被拆分到多个 `args` 条目中（`"--upstream", "fs:npx", "/tmp"`），1.2.x 会在没有 `/tmp` 的情况下启动 MCP 服务器；1.3.0 的网关会拒绝启动。请将整个命令放在一个字符串中。
- **`agentguard validate <file>` 会验证该文件。** 1.2.x 会忽略该参数并验证 `configs/default.yaml`。
- **任何命令行错误都以状态 2 退出**，包括在没有命令的情况下运行 `agentguard`，以及没有 ID 的 `approve`/`deny`（以前为退出码 1）。`help`、`-h` 和 `--help` 打印到 stdout 并以 0 退出。
- **输出措辞有变化：** `approve`/`deny` 打印 `Approved <id>` / `Denied <id>`（以前为 `Action approve: approved`），错误消息会说明该怎么做，更新提示会给出执行更新的命令。脚本应依赖退出码。
- **`agentguard server` 是该命令的名称。** `serve` 在整个 1.x 系列中运行相同的代码。

**未给出的设置**

标志始终优先；以下内容仅在没有给出标志时适用：

- `AGENTGUARD_URL` 为 `approve`、`deny`、`status` 和 `audit` 设置服务器，并为 MCP 网关和 LLM 代理设置 `--guard-url`。如果你为 SDK 设置了它，并在没有 `--guard-url` 的情况下运行网关，网关现在会使用该服务器，而不是 `http://127.0.0.1:8080`。
- `server`、`validate` 和 `check` 的 `--policy`：先是 `AGENTGUARD_POLICY`，然后是 `configs/default.yaml`（与以前相同），然后是安装程序的入门策略。`check` 不再要求 `--policy`。
- 当 `--api-key` 和 `AGENTGUARD_API_KEY` 都未设置时，`approve`、`deny`、`status`、`audit`、网关和代理会使用 `agentguard setup` 保存的 API 密钥。服务器绝不会自行读取它；请使用 `--api-key-file`。

**MCP 网关**

- `--reconnect-cap` 现在生效。它过去被忽略；其默认值（60 s）就是旧的固定最大值，因此除非你设置它，否则没有任何变化。

**入门策略**

- 随产品提供的 `configs/default.yaml` 以 `agents: claude-code:` 配置块结尾（[`CLAUDE_CODE.md`](CLAUDE_CODE.md#策略)）。它只适用于来自智能体 `claude-code` 的请求。你已有的副本不会更改；当你连接 Claude Code 时，`agentguard setup` 会提议添加该配置块。

### 新增接口

- `agentguard setup`：通过菜单进行设置、更新和卸载。
- `agentguard help [<command>]` 和 `agentguard hook claude-code`（由 Claude Code 运行，而不是由你运行）。
- `agentguard server --api-key-file <path>`；在 `approve`、`deny`、`status` 和 `audit` 上，`--guard-url` 作为 `--url` 的另一个名称。
- 审计 transport `claude_code`。

参见 [`CLI.md`](CLI.md) 和 [`CLAUDE_CODE.md`](CLAUDE_CODE.md)。

### 你应该做什么

1. 检查调用 `agentguard` 的脚本，看是否存在参数之后的标志、多余的单词，或对 `approve`、`deny` 或 `help` 输出的解析。
2. 检查启动 `agentguard-mcp-gateway` 的 MCP 客户端配置：每个 `--upstream` 值必须是一个字符串。
3. 如果在运行 CLI、网关或代理的地方设置了 `AGENTGUARD_URL` 或 `AGENTGUARD_POLICY`，请确保它指向你想要的位置。
4. 替换二进制文件：重新运行单行安装程序，或执行 `go install github.com/Caua-ferraz/AgentGuard/cmd/...@v1.3.0`。自 1.3.0 起，`agentguard setup` → *Update* 也可以完成此操作。

### 回滚到 v1.2.x

磁盘上没有任何格式更改，因此 1.2.x 可以读取 1.3.0 写入的内容。`agentguard setup` 可能设置的两项内容无法在 1.2.x 上工作：登录服务运行 `agentguard server`，Claude Code 的钩子运行 `agentguard hook claude-code`，而 1.2.x 两个命令都没有。回滚之前，请打开 `agentguard setup`，选择 *Change settings* → start at login：*No*，以及 *Disconnect Claude Code*。然后使用 `AGENTGUARD_VERSION=1.2.0` 和单行安装程序安装 1.2.x。

## v1.3.x → v1.4.0

1.4.0 添加了 Cursor、Gemini CLI 和 Codex CLI 的钩子，使用密钥文件封存时可察觉篡改的审计日志（`--audit-seal --audit-seal-key-file`，文件后端，默认关闭），`agentguard test`、会话关联与回放、`agentguard report`、MCP 网关的 Streamable HTTP 上游，以及 OpenAI Agents SDK 适配器。没有移除或重命名任何内容。有几项行为更加严格，其中两项可能改变策略作出的决策。

### 自动发生的操作

- **存储增加两列。** `audit_entries` 在首次启动时增加 `parent_session_id` 和 `subagent`，适用于 SQLite 和 Postgres。SQLite 会在该次启动期间构建它们的索引，在大型审计表上可能会使启动变慢；它会先记录 `building index … (about N rows)`。Postgres 使用 `CREATE INDEX CONCURRENTLY` 在后台构建它们，每次一个副本；在此期间查询仍可工作。存储中的其他内容没有变化。
- **已轮转的审计文件带有 `segment_id`**，位于其 `_meta` 头中。较旧的文件和检查点仍按 `created_at` 匹配。
- **除非你开启，否则审计日志不会封存**，因此其各行与 1.3 保持逐字节相同。自此由 `agentguard setup` 进行的安装会封存。

### 值得了解的行为变化

**策略决策**

- **历史无法读取时的 `require_prior`。** 如果 `require_prior` 条件背后的查找失败（存储或审计日志错误），受其限制的 deny 或 require_approval 规则现在会触发，而 allow 规则不匹配。在 1.3 中，deny 规则会静默地不触发。如果完全没有配置历史查询器，则没有任何变化：该条件与以前一样，表示“没有先前的操作”。请使用 `prior:` 编写 `agentguard test` 用例，以固定你的规则应有的行为。

**Shell 规则**

- **`bash -c`、`eval` 和启动器内部的命令会受到检查。** 带有 `-c` 的 shell 的脚本、`eval`、传给 shell 的 here-string，以及 `env`、`sudo`、`timeout`、`xargs`、`nohup` 和 [`POLICY_REFERENCE.md`](POLICY_REFERENCE.md#复合-shell-命令) 中列出的其他启动器背后的命令，都会作为独立的命令检查；`curl * | *sh` 之类的整行规则也会在它们内部以及更长的命令行内部匹配。在 1.3 中，`bash -c 'rm -rf /tmp/x'` 会通过全匹配的 allow；现在它需要 `rm -rf` 所需的审批。对命令行任何部分的拒绝现在优先于对整行的审批，因此在允许列表下，当 `X` 被拒绝时，`sudo X` 也会被拒绝。AgentGuard 无法拆分的 `bash -c` 脚本（算术、heredoc、`case`）会请求审批。请对你自己的用例运行 `agentguard test`，以查看你的策略有哪些变化。

**网络规则**

- **主机以一种规范形式进行匹配。** 地址的其他写法（十六进制、十进制或八进制 IPv4，IPv4 映射的 IPv6，Unicode 数字和点号，不可见字符，末尾的点）现在会匹配针对普通形式的规则。请求的 `domain` 字段会去除首尾空白字符、`user@` 前缀和 `:port`。不带端口的规则域名现在匹配该主机的任何端口，URL 请求此前已经如此；带端口的规则域名只匹配该端口。

**API**

- **`GET /v1/audit` 会验证 `since` 和 `until`。** 不是 RFC 3339 的值，或早于 `since` 的 `until`，会得到 400。1.3 会忽略这两个参数并返回所有条目。请将时间偏移中的 `+` 写为 `%2B`（偏移之前未编码的 `+` 会被接受）。

**Python 适配器**

- **相互冲突的别名参数会被拒绝。** 将 `command` 和 `cmd`，或 `path` 和 `file_path` 设置为不同值的工具输入，会在本地被拒绝，不调用服务器，因此该拒绝不在服务器的审计日志中。将它们设置为相同的值，或只设置其中一个的工具输入，其检查方式与以前相同。
- **`parent_session_id` 来自 `Guard` 或调用**，绝不来自工具的输入。

**MCP 网关**

- **没有 id 的宿主消息只有在是通知时才会转发**（`notifications/*`）。没有 id 的请求方法，例如没有 id 的 `tools/call`，会被丢弃并记录。MCP 本来就将其视为无效。

**CLI**

- **针对 1.4 之前的服务器使用带有 `--parent-session`、`--since` 或 `--until` 的 `agentguard audit`** 会以 1 退出，而不会打印所有条目，因为该服务器会忽略这些过滤条件。

### 新增接口

- `agentguard hook cursor`、`hook gemini-cli`、`hook codex`，以及每个钩子上的 `--fail-closed`；从 `agentguard setup` 连接每个智能体。
- `agentguard server --audit-seal`、`--audit-seal-key-file`、`--audit-anchor-interval`；`agentguard audit verify`；`GET /v1/audit/head`。
- `agentguard test`。
- `/v1/check` 上的 `parent_session_id`；`GET /v1/sessions`、`GET /v1/sessions/{id}`；`GET /v1/audit` 上的 `since`、`until` 和 `parent_session_id`；`agentguard audit --session --parent-session --since --until`；仪表盘的会话视图。
- `agentguard report`。
- `agentguard-mcp-gateway --upstream-http` 和 `--upstream-header`。
- Python `agentguard.adapters.openai_agents` 和 `openai-agents` 可选依赖。
- 审计 transport `cursor`、`gemini_cli`、`codex_cli`（以及 `claude_code`）。

参见 [`CLI.md`](CLI.md)、[`CODING_AGENTS.md`](CODING_AGENTS.md)、[`COMPLIANCE.md`](COMPLIANCE.md) 和 [`MCP_GATEWAY.md`](MCP_GATEWAY.md)。

### 你应该做什么

1. 如果你的策略使用 `require_prior`，请决定对无法读取的历史采取更严格的处理是否符合你的需要，并为其添加 `agentguard test` 用例。
2. 使用你的智能体所运行的 shell 命令的用例运行 `agentguard test`，尤其是包装在 `bash -c`、`timeout` 或 `env` 中的命令，以查看哪些现在需要审批。
3. 检查使用 `since` 或 `until` 调用 `GET /v1/audit` 的脚本，确认其格式为 RFC 3339。
4. 替换二进制文件：`agentguard setup` → *Update*，重新运行单行安装程序，或执行 `go install github.com/Caua-ferraz/AgentGuard/cmd/...@v1.4.0`。使用 `pip install --upgrade agentguardproxy==1.4.0` 和 `npm install @lictorate/agentguard@1.4.0` 升级 SDK。
5. 要封存现有安装，请将 `--audit-seal --audit-seal-key-file <file>` 添加到服务器。请将密钥保存在智能体无法写入的位置，并将锚点发布到本机之外的某处（该日志行会到达 journald、syslog 或你的 SIEM）。
6. 如果你使用 Cursor、Gemini CLI 或 Codex CLI，请从 `agentguard setup` 连接它们。

### 回滚到 v1.3.x

1.3 可以读取 1.4 写入的内容：两个新的存储列会被忽略，已封存的审计日志仍是有效的 JSON Lines（1.3 会忽略封存字段）。回滚之前，请在 `agentguard setup` 中断开 Cursor、Gemini CLI 和 Codex CLI，因为 1.3 没有用于它们的钩子；如果你手动添加了 `--audit-seal` 标志，请将其从服务器的命令行中移除。由 1.4 的 `setup` 写入的登录服务会传入 `--audit-seal`；请先选择 *Change settings* → start at login：*No*，然后在使用 `AGENTGUARD_VERSION=1.3.0` 和单行安装程序安装 1.3 之后重新设置它。

---

## v1.x 到 v2.0

2.0.0 将项目从 AgentGuard 重命名为 Vanzik。每个原先写作 AgentGuard 的名称现在都写作 Vanzik，旧名称已不复存在：没有别名，没有第二个二进制文件，没有回退变量，而且已设置的 `AGENTGUARD_*` 变量会使程序停止。这是唯一的破坏性更改：2.0 中的其他一切都是新增（`vanzik migrate --from-agentguard`、服务器接管 `agentguard.db`）或修复。策略 schema、`/v1/*` 通信协议、审计日志格式及其哈希链和封存，以及每个命令的现有标志都与 1.4.0 相同，因此你的策略、审计日志和数据库可以原样沿用。

重命名有一个风险，值得为此阅读本节。`agentguard setup` 所连接的编程智能体钩子位于各智能体自身的设置中（`~/.claude/settings.json`、`~/.cursor/hooks.json`、`~/.gemini/settings.json`、`~/.codex/hooks.json`），并通过路径运行 `agentguard` 程序。当钩子的程序不存在时，大多数智能体会未经检查就放行工具调用。仍指向 `agentguard` 的钩子只有在该程序存在时才会继续工作，而在它被删除的那一天就会停止检查任何内容。因此，2.0 安装程序和 `vanzik setup` 会为你进行迁移。

### 升级通过 `agentguard setup` 或安装程序设置的计算机

请以设置 AgentGuard 的用户身份运行 2.0 安装程序（不要使用 sudo）：

```bash
curl -fsSL https://github.com/lictorate/vanzik/releases/latest/download/install.sh | sh
```

```powershell
irm https://github.com/lictorate/vanzik/releases/latest/download/install.ps1 | iex
```

新程序安装完成后，安装程序会运行 `vanzik migrate --from-agentguard`。`vanzik setup` 也会在其菜单之前运行该命令（你也可以自己运行），它依次执行以下操作：

1. **停止 AgentGuard 服务器并移除其登录服务**：systemd 用户单元 `agentguard.service`、LaunchAgent `com.lictorate.agentguard`，或任务计划程序任务 `AgentGuard`。如果失败，它会停止并且不更改任何内容：AgentGuard 会保持原样继续运行。
2. **移动目录**，采用重命名方式，因此每个文件的字节保持不变：`~/.config/agentguard` → `~/.config/vanzik`（策略、API 密钥、`setup.json`），以及 `~/.local/share/agentguard` → `~/.local/share/vanzik`（审计日志及其已轮转的文件、封存密钥、数据库、服务器日志）。在 Windows 上：`%APPDATA%\agentguard` → `%APPDATA%\vanzik`，以及 `%LOCALAPPDATA%\AgentGuard\data` → `%LOCALAPPDATA%\Vanzik\data`。如果 Vanzik 目录中已有同名文件，则保留 Vanzik 的副本，AgentGuard 的副本留在原处，并将该步骤报告为失败，供你进行比较。（无人编辑过的入门策略是例外：会用你的策略替换它。）
3. **留下一个链接** `~/.config/agentguard` → `vanzik`（在 Windows 上为 junction）。升级期间处于打开状态的智能体会话在启动时读取了其钩子，并会在重启之前一直调用 `agentguard`；通过该链接，该程序仍能找到其 API 密钥和端口，因此其调用仍会受到检查。重启你的智能体之后，请删除该链接。
4. **更新 `setup.json`**：指向已移动目录内的路径会改为指向新目录。其中的其他内容不变。
5. **重命名数据库**，将 `agentguard.db` 改为 `vanzik.db`，连同其 `-wal`/`-shm` 文件。（当 `vanzik server` 使用 `--data-dir` 的默认数据库启动，而该目录中有 `agentguard.db` 时，它会自行执行相同操作，因此你手动运行的服务器同样会保留其审批、限流状态和租户策略。）
6. **将钩子指向 `vanzik`。** 在每个智能体的设置中，AgentGuard 写入的每个条目 `"<…>/agentguard" hook <agent>` 都会改用 `vanzik` 程序的路径；`--fail-closed` 和 PowerShell 的 `& ` 会保留，其他每个键（matcher、你更改过的超时、旁边你自己的钩子）也会保留。AgentGuard 为其 Gemini CLI 和 Codex 条目设置的标签也会重命名。每个更改的文件都会将其旧副本保留为 `<file>.vanzik-backup`。只有与 AgentGuard 所写内容完全一致的条目才会被触及，因此你自己的包装器，例如 `/opt/agentguard-wrapper.sh hook cursor`，会保持不变。不是纯 JSON 的文件（Gemini CLI 允许注释）无法编辑，会报告出来，并说明需要手动更改的内容。
7. **重新设置服务器在登录时启动**，作为 `vanzik.service`、`com.lictorate.vanzik` 或任务 `Vanzik`，使用迁移后的设置，并等待其应答。

再次运行时，它不会找到任何内容，并会如实说明。旧的 `agentguard` 程序不会被删除，旧的 `.agentguard-backup` 文件也不会；摘要会列出留给你处理的事项。

如果任何步骤失败，安装程序仍会安装 Vanzik，但以非零状态退出，并且 `vanzik setup` 会在其菜单之前停止。请解决该步骤所说明的问题，然后再次运行 `vanzik migrate --from-agentguard`。

### 之后你应该做什么

1. **重启你的智能体会话**（Claude Code、Cursor、Gemini CLI、Codex），使其加载新的钩子。
2. **在 Codex 中重新信任该钩子**：输入 `/hooks` 并信任 Vanzik 的钩子。Codex 只有在已更改的钩子受到信任之后才会运行它，因此在此之前，它的工具调用不会受到检查。当迁移更改了 Codex 的钩子时，它会提醒你。
3. **重命名你的环境变量**，无论你在何处设置它们（shell 启动文件、服务、CI、容器定义）。迁移会列出在其自身环境中设置的那些变量。
4. **更新 MCP 客户端配置**，即启动 `agentguard-mcp-gateway` 或 `agentguard-llm-proxy` 的那些配置：Claude Desktop、Cursor 的 `mcp.json`、Cline、Continue、Zed、Codex 的 `config.toml`。请将程序改为 `vanzik-mcp-gateway` / `vanzik-llm-proxy`。迁移会列出它找到的配置，但不会编辑它们。
5. 在没有任何东西运行旧程序之后，**将其删除**：`~/.local/bin/agentguard*`（或 `/usr/local/bin`，或 `%LOCALAPPDATA%\Programs\AgentGuard\bin` 及其 PATH 条目），然后删除链接 `~/.config/agentguard`。
6. **升级 SDK**：`pip uninstall agentguardproxy && pip install vanzik`，以及 `npm uninstall @lictorate/agentguard && npm install @lictorate/vanzik`。请更改导入和类名（见下表）。
7. **更新读取 Vanzik 输出的内容**：Prometheus 查询、仪表盘和告警（`agentguard_*` → `vanzik_*`；旧序列会停止，而不会重命名）、匹配 `User-Agent` 的 webhook 接收方、读取 `X-AgentGuard-*` 响应头或报告的 `agentguard_version` 的脚本，以及查找 `dev.agentguard/` 或 `agentguard-refusal` 的 MCP 或 LLM 客户端。

### 你自行部署的服务器

对于系统级安装，迁移不会更改任何内容：以 root 身份运行时，它只列出找到的内容（`/etc/agentguard`、`/var/lib/agentguard`、`agentguard.service` 系统单元），因为你编写的单元或清单中写有这些路径，将它们移走会使服务器在下次重启时停止。请在准备好之后进行迁移：

- **systemd 系统单元**（如 [`DEPLOYMENT.md`](DEPLOYMENT.md) 所述）：停止它；`mv /etc/agentguard /etc/vanzik` 和 `mv /var/lib/agentguard /var/lib/vanzik`；安装 `vanzik` 二进制文件；将单元重命名为 `vanzik.service`，并将其 `ExecStart`、路径、`User=` 和环境更改为新名称；`systemctl daemon-reload`；启动它。服务器会在首次启动时自行重命名 `agentguard.db`。
- **容器镜像**为 `ghcr.io/lictorate/vanzik`。在其中，策略为 `/etc/vanzik/default.yaml`，数据目录为 `/var/lib/vanzik`，用户为 `vanzik`（uid 同为 10001，因此卷的权限仍然适用）。请将现有卷挂载到 `/var/lib/vanzik` 而不是 `/var/lib/agentguard`，将策略挂载到 `/etc/vanzik/default.yaml`，并将 `-e AGENTGUARD_*` 重命名为 `-e VANZIK_*`。
- **PostgreSQL** 不受影响：存储的表中没有产品名称，你的 DSN 指明的是你所创建的数据库。
- **多节点**：在依赖 2.0 的仪表盘或指标之前，请升级每个节点；通信协议没有变化，因此在此期间，混合的 1.4/2.0 节点以相同的方式检查调用。

### 值得了解的行为变化

- **本应被使用的 `AGENTGUARD_*` 变量会使程序停止。** Vanzik 从不读取旧变量。但是，如果 `vanzik server` 在设置了 `AGENTGUARD_API_KEY`（且没有 `--api-key`、`--api-key-file` 或 `VANZIK_API_KEY`）的情况下启动，它就会在没有运维人员所期望的密钥的情况下运行，因此它会退出并指明 `VANZIK_API_KEY`。以下情况同样如此：`AGENTGUARD_POLICY`（server、`validate`、`check`、`test`）；`AGENTGUARD_URL`（客户端命令、`vanzik-mcp-gateway`、`vanzik-llm-proxy`）；以及 SDK 中的 `AGENTGUARD_URL`、`AGENTGUARD_API_KEY` 和 `AGENTGUARD_TENANT_ID`（`Guard()` 引发 `ValueError`，`new Vanzik()` 引发 `TypeError`）。标志、显式参数或 `VANZIK_*` 变量会使旧变量不再相关。`vanzik hook` 绝不拒绝运行，因为当其钩子失败时，智能体会放行调用；当它无法检查某个调用时，其消息会指明旧变量。
- **仪表盘的 cookie 为 `vanzik_session` 和 `vanzik_csrf`。** 升级会重启服务器，因此无论如何你都需要重新登录。
- **保存在 `_meta["dev.agentguard/approval_id"]` 中的审批 ID** 不会被读取；在审批之后重试的 MCP 客户端必须发送 `dev.vanzik/approval_id`。使用旧键的重试会请求新的审批。
- **LLM 代理自身的身份验证请求头为 `X-Vanzik-Proxy-Auth`。** 仍发送 `X-AgentGuard-Proxy-Auth` 的客户端在更改之前会得到 401。

### 重命名对照

| AgentGuard 1.x | Vanzik 2.0 |
| --- | --- |
| `agentguard`、`agentguard-mcp-gateway`、`agentguard-llm-proxy` | `vanzik`、`vanzik-mcp-gateway`、`vanzik-llm-proxy` |
| `AGENTGUARD_API_KEY`、`_URL`、`_POLICY`、`_TENANT_ID`、`_NO_UPDATE_CHECK`、`_DISTRIBUTION`、`_VERSION`、`_INSTALL_DIR`、`_DOWNLOAD_URL`、`_NO_MODIFY_PATH`、`_UNINSTALL`、`_PURGE` | `VANZIK_API_KEY`、`_URL`、`_POLICY`、`_TENANT_ID`、`_NO_UPDATE_CHECK`、`_DISTRIBUTION`、`_VERSION`、`_INSTALL_DIR`、`_DOWNLOAD_URL`、`_NO_MODIFY_PATH`、`_UNINSTALL`、`_PURGE` |
| `~/.config/agentguard`、`~/.local/share/agentguard` | `~/.config/vanzik`、`~/.local/share/vanzik` |
| `/etc/agentguard`、`/var/lib/agentguard` | `/etc/vanzik`、`/var/lib/vanzik` |
| `%APPDATA%\agentguard`、`%LOCALAPPDATA%\AgentGuard\data`、`%LOCALAPPDATA%\Programs\AgentGuard\bin` | `%APPDATA%\vanzik`、`%LOCALAPPDATA%\Vanzik\data`、`%LOCALAPPDATA%\Programs\Vanzik\bin` |
| `agentguard.db` | `vanzik.db` |
| `agentguard.service`、`com.lictorate.agentguard`、任务 `AgentGuard` | `vanzik.service`、`com.lictorate.vanzik`、任务 `Vanzik` |
| `<file>.agentguard-backup` | `<file>.vanzik-backup` |
| `X-AgentGuard-Policy-Ms`、`-Audit-Ms`、`-Total-Ms`、`-Parent-Session`、`-Proxy-Auth` | `X-Vanzik-Policy-Ms`、`-Audit-Ms`、`-Total-Ms`、`-Parent-Session`、`-Proxy-Auth` |
| MCP `_meta` 前缀 `dev.agentguard/` | `dev.vanzik/` |
| LLM 代理拒绝回复 ID `agentguard-refusal`、错误类型 `agentguard_error`、`User-Agent: agentguard-llm-proxy/…` | `vanzik-refusal`、`vanzik_error`、`vanzik-llm-proxy/…` |
| Webhook `User-Agent: AgentGuard/1.0` | `Vanzik/2.0` |
| 报告字段 `agentguard_version` | `vanzik_version` |
| 指标 `agentguard_*`；示例告警 `AgentGuard*` | `vanzik_*`；`Vanzik*` |
| 仪表盘 cookie `ag_session`、`ag_csrf` | `vanzik_session`、`vanzik_csrf` |
| Go 模块 `github.com/Caua-ferraz/AgentGuard` | `lictorate.com/vanzik/v2` |
| Go `mcpgw.MetaPrefixAgentGuard`、`report.Report.AgentGuardVersion` | `mcpgw.MetaPrefixVanzik`、`report.Report.VanzikVersion` |
| PyPI `agentguardproxy`、`import agentguard` | PyPI `vanzik`、`import vanzik` |
| Python `AgentGuardError`、`AgentGuardDenied`、`AgentGuardApprovalRequired`、`AgentGuardApprovalTimeout`、`AgentGuardAuthError`、`AgentGuardTimeoutError`；`agentguard_tool_guardrail` | `VanzikError`、`VanzikDenied`、`VanzikApprovalRequired`、`VanzikApprovalTimeout`、`VanzikAuthError`、`VanzikTimeoutError`；`vanzik_tool_guardrail` |
| npm `@lictorate/agentguard` | `@lictorate/vanzik` |
| TypeScript `AgentGuard`、`AgentGuardOptions`、`AgentGuardError`、`AgentGuardDeniedError`、`AgentGuardApprovalRequiredError`、`AgentGuardApprovalTimeoutError`、`AgentGuardAuthError` | `Vanzik`、`VanzikOptions`、`VanzikError`、`VanzikDeniedError`、`VanzikApprovalRequiredError`、`VanzikApprovalTimeoutError`、`VanzikAuthError` |
| 镜像 `ghcr.io/caua-ferraz/agentguard` | `ghcr.io/lictorate/vanzik` |
| `github.com/Caua-ferraz/AgentGuard`、`agentguard.lictorate.com` | `github.com/lictorate/vanzik`、`vanzik.lictorate.com` |
| 发布归档 `agentguard_<v>_<os>_<arch>` | `vanzik_<v>_<os>_<arch>` |

`go install lictorate.com/vanzik/v2/cmd/...@v2.0.0` 取代 `go install github.com/Caua-ferraz/AgentGuard/cmd/...`；导入这些包的 Go 程序需要将其导入路径改为 `lictorate.com/vanzik/v2/…`。

1.x 自身的更新路径无法到达 2.0：`agentguard setup` → *Update* 会查找 `agentguard_*` 归档，而 2.0 不发布该归档，因此它会报错停止，且不更改任何内容。请使用 2.0 安装程序。

### 回滚到 v1.4.x

1. 停止 Vanzik 及其登录服务：`vanzik setup` → *Uninstall…* → *Stop the server and don't start it at login*。
2. 将目录恢复原位：删除链接 `~/.config/agentguard`，然后移动 `~/.config/vanzik` → `~/.config/agentguard` 以及 `~/.local/share/vanzik` → `~/.local/share/agentguard`（在 Windows 上为上述 `%APPDATA%` 和 `%LOCALAPPDATA%` 目录），并将 `vanzik.db`（及其 `-wal`/`-shm` 文件）重命名回 `agentguard.db`。将 `setup.json` 中的路径改回。
3. 如果此后没有更改过，请从 `<file>.vanzik-backup` 恢复每个智能体的设置，或在钩子条目中将 `vanzik` 改回 `agentguard`。
4. 安装 1.4：使用 `AGENTGUARD_VERSION=1.4.0` 运行 1.x 安装程序，然后通过 `agentguard setup` → *Change settings* 重新设置其在登录时启动。

两者的策略、审计日志和数据库格式相同，因此 1.4 可以读取 2.0 写入的一切。
