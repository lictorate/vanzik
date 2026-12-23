# 端到端审批流程

[English](../APPROVAL_WORKFLOW.md) | **简体中文**

从策略返回 `REQUIRE_APPROVAL` 的那一刻，到智能体继续执行（或放弃）的那一刻，其间发生了什么。在你确定审批超时、安排值班轮换或接入通知时，本文会有所帮助。

---

## 五步生命周期

```mermaid
sequenceDiagram
    accTitle: 审批生命周期
    accDescr: 一次检查需要审批，由人处理，随后智能体携带审批 ID 重放该检查。
    participant agent as 智能体
    participant server as Vanzik 服务器
    participant human as 审批人
    agent->>server: 1. POST /v1/check
    server-->>agent: REQUIRE_APPROVAL，approval_id
    server-)human: 2. 通知
    loop 每 2 s 一次，直到处理完成
        agent->>server: 3. GET /v1/status/{id}
        server-->>agent: pending
    end
    human->>server: 4. 批准或拒绝
    agent->>server: GET /v1/status/{id}
    server-->>agent: resolved，ALLOW 或 DENY
    opt 已批准
        agent->>server: 5. POST /v1/check，携带 approval_id
        server-->>agent: ALLOW，仅一次有效
        agent->>agent: 执行操作
    end
```

步骤编号与下文各节对应。

---

## 1. 策略返回 REQUIRE_APPROVAL

有三条策略路径会到达这里：

- 相关作用域中的**显式 `require_approval:` 规则匹配**。
- **成本告警阈值**：`est_cost` 高于 `alert_threshold` 但不高于 `max_per_action` 时，返回 `require_approval:cost:alert_threshold`。重要：此时**不会**对 `sessionCosts` 进行**预留**，只有当获批的操作重新执行 `/v1/check` 时才会预留成本。
- **（未来）** 基于条件的审批（例如 `require_prior` 未满足时产生审批而不是拒绝）——尚未实现。

响应体：

```json
{
  "decision": "REQUIRE_APPROVAL",
  "reason": "Matches approval rule in shell scope",
  "matched_rule": "require_approval:shell:<pattern>",
  "approval_id": "ap_1a2b3c4d5e6f7890abcdef1234567890",
  "approval_url": "http://localhost:8080/v1/approve/ap_1a2b..."
}
```

`approval_url` 由 `--base-url` 构造（未设置时为 `http://localhost:<port>`），指向**仅接受 POST 的处理端点** `/v1/approve/{id}`；它用于 CLI/脚本化处理，而不是浏览器页面（人工在仪表盘中审批，参见第 4 步）。在反向代理之后运行时，请设置 `--base-url https://guardrails.example`，使通知中的 URL 指向可访问的主机。

---

## 2. 通知扇出

`Notifier.Send` 对事件进行脱敏，并为每个已配置的通知器将一个任务加入队列。各目标**异步**分发，因此缓慢的 Slack webhook 绝不会阻塞请求线程。

### 事件载荷（发送前已脱敏）

```json
{
  "type": "approval_required",
  "timestamp": "2026-04-19T12:03:44Z",
  "request": {
    "agent_id": "researcher-01",
    "scope": "shell",
    "command": "sudo apt upgrade"
  },
  "result": {
    "decision": "REQUIRE_APPROVAL",
    "reason": "Matches approval rule in shell scope",
    "approval_id": "ap_1a2b…",
    "approval_url": "https://guardrails.example/v1/approve/ap_1a2b…"
  },
  "approval_url": "https://guardrails.example/v1/approve/ap_1a2b…"
}
```

脱敏器（位于 `pkg/notify/notify.go`，即 `DefaultRedactor`）会清除：
- `Bearer <token>`
- `AKIA[0-9A-Z]{16}`（AWS）
- `ghp_[A-Za-z0-9]{36,}`（GitHub PAT）
- `xox[baprs]-…`（Slack）
- `(secret|token|password|api_key)=<value>`
- `sk-…` API 密钥、Google `AIza…` 密钥、GitHub `gho_` / `ghu_` / `ghs_` / `ghr_` / `github_pat_` 令牌、JWT、PEM 私钥，以及 `Authorization:` / `x-api-key:` / `api-key:` 请求头的值

同一个脱敏器还会对审计追踪、`GET /v1/audit`、SSE 流和 `/api/pending` 进行脱敏（`serve --audit-redact`），参见 [OPERATIONS § 审计脱敏](OPERATIONS.md#审计脱敏)。

脱敏作用于 `Command`、`Path`、`Domain`、`Action`、`URL`、`Reason` 以及每个 `Meta` 值。

### Slack 载荷（审批人实际看到的内容）

`SlackNotifier` 将事件包装在一个附件中（`pkg/notify/notify.go`）：

```json
{
  "attachments": [{
    "color": "#ecb22e",
    "text": ":warning: *REQUIRE_APPROVAL* | scope: `shell` | action: `sudo apt upgrade`\n>Matches approval rule in shell scope\n><https://guardrails.example/v1/approve/ap_1a2b…|Approve this action>",
    "footer": "Vanzik",
    "ts": 1745064224,
    "mrkdwn_in": ["text"]
  }]
}
```

### Webhook 载荷

将原始事件 JSON 以 POST 方式发送到配置的 URL，带有 `User-Agent: Vanzik/2.0`，超时为 10 s。

### 被丢弃的事件

如果通知器队列（`DefaultQueueSize=256`）已满，事件会被丢弃并计数：

```
vanzik_notify_events_dropped_total{notifier="slack",reason="queue_full"}
```

调优方法参见 [`OPERATIONS.md`](OPERATIONS.md#通知器队列容量)。

---

## 3. 智能体轮询 `/v1/status/{id}`

SDK 将其封装在 `wait_for_approval`（Python）/ `waitForApproval`（TypeScript）中。行为如下：

- 每 2 s 轮询一次（`pollIntervalMs: 2_000` / `poll_interval=2`）。
- 每次轮询都发送 Bearer 令牌：`/v1/status` 需要身份验证。
- 遇到 `status: "resolved"` **或**达到挂钟超时即停止。

### 超时

SDK 默认为 **5 分钟**：

- Python：`guard.wait_for_approval(id, timeout=300, poll_interval=2)`
- TypeScript：`guard.waitForApproval(id, 300_000, 2_000)`

请根据你的人工响应 SLA 调整：

- **5 分钟**：适合全天候值守的运维轮班。
- **30–60 分钟**：非紧急审批的典型值。
- **8 小时**：一个操作员班次；需接受重启风险（见下文）。

超时后，SDK 返回：

```python
CheckResult(decision="DENY", reason="Approval timed out", approval_id="ap_...")
```

这是逻辑上的拒绝，而不是传输错误；`approval_id` 会被保留，因此你可以在带外处理该审批。

### 重启与进行中的审批

审批队列**默认持久化**（`--persist`，由 SQLite 支持，参见 [`CLI.md`](CLI.md#持久化与多租户v06)）：待处理条目会在启动时恢复，在重启期间轮询 `/v1/status/{id}` 的智能体会从中断处继续。有两点需要注意：

1. 存储按 ≥1 s 的后台节拍刷写，因此在硬崩溃前最后时刻创建的审批可能尚未写入，从而丢失。
2. 使用 `--persist=false`（仅内存）时，重启会丢失所有待处理条目；智能体在 `/v1/status/{id}` 上会得到 `404`，最终触发其 SDK 超时，收到 fail-deny 响应。

**经验法则**仍然适用：`SDK timeout = expected_human_response_time + restart_budget`。即使状态能在重启后保留，进程停机期间也没有人能处理审批。

---

## 4. 人工处理

三种处理渠道，效果完全等同：

### a) 仪表盘（最常用）

审批人打开位于 `<base-url>/dashboard` 的仪表盘，其中实时（SSE）列出待处理的审批。每一项都显示请求内容（作用域、命令、智能体，以及待处理列表所提供的、经过脱敏的工具参数），并带有 **Approve** / **Deny** 按钮；点击后会携带 CSRF 请求头 POST 到 `/v1/approve/{id}` 或 `/v1/deny/{id}`。（检查响应中的 `approval_url` 字段是供下文 b、c 两种渠道使用的、仅接受 POST 的 API 端点，而不是仪表盘深层链接。）

### b) CLI

```bash
VANZIK_API_KEY=$KEY vanzik approve ap_1a2b…
# Approved ap_1a2b…

vanzik deny ap_1a2b… --url https://guardrails.example
```

适用于脚本化审批（例如运维手册中的某个步骤），或仪表盘无法访问时。

### c) HTTP API

```bash
curl -X POST -H "Authorization: Bearer $KEY" \
  https://guardrails.example/v1/approve/ap_1a2b…
# {"id":"ap_1a2b…","status":"approved"}
```

参见 [`API.md`](API.md#post-v1approveid--post-v1denyid--租户感知镜像)。

### 服务端发生了什么

`ApprovalQueue.Resolve(id, decision)`：

1. 加锁；如果条目已处理，则要么不执行任何操作（决策相同，对重试请求是幂等的），要么以 `409` 冲突拒绝（决策相反：处理结果是**一次写入**的；DENY 事后绝不能被翻转为 ALLOW，反之亦然）。
2. 否则将 `Resolved=true`，并记录 `Decision`、`ResolvedAt` 以及操作者（`resolved_via`：`bearer`/`session`/`open` + 对端主机）。
3. 广播一个 `resolved` SSE 事件（仪表盘实时更新），每个审批恰好一次；重试不会再次广播。
4. 返回。

它**不会**解除任何等待方的阻塞；智能体的 SDK 会在下一次轮询时得知处理结果（≤ 2 s 之内）。

### 一次性消费与有效期

已处理的 **ALLOW** 是一种单次使用、有时间限制的授权凭据：

```mermaid
stateDiagram-v2
    accTitle: 审批状态
    accDescr: 待处理的审批只会被批准或拒绝一次。批准会被首次重放消费。两种处理结果都会过期。
    state "待处理" as pending
    state "已批准" as approved
    state "已拒绝" as denied
    state "已消费" as consumed
    state "已过期" as expired
    [*] --> pending: REQUIRE_APPROVAL
    pending --> approved: 批准
    pending --> denied: 拒绝
    approved --> consumed: 首次重放，ALLOW
    approved --> expired: 有效期结束
    denied --> expired: 有效期结束
    denied --> denied: 重放，DENY
```

重放已消费或已过期的审批，会启动一次全新的策略评估。

- 首个携带 `approval_id`（且与原始请求形态匹配；当原始请求来自 LLM API 代理或 MCP 网关时，还包括 `meta.args_digest`）的 `/v1/check` 重试会得到认可，返回 `matched_rule: "allow:approved"`，并**消费**该审批。对同一 ID 的任何后续重放都会落入全新的策略评估，并以新的 ID 重新进入审批流程：人的一次点击最多授权一次执行。
- 认可受 `--approval-validity` 限制（默认 `5m`，与 SDK 的 `wait_for_approval` 时间窗口一致；`0` 表示禁用）：早于该时间窗口的处理结果不再可重放。
- 已处理的 **DENY** 在有效期内保持不变（重试的模型会立即得到拒绝，而不会产生新的审批请求），并且永远不会被“消费”。
- `GET /v1/status/{id}` 是只读的：SDK 的轮询循环和仪表盘绝不会消耗该授权凭据。
- 被拒绝的重放可通过 `vanzik_approval_replay_refused_total{reason="consumed"|"expired"}` 观察到；`consumed` 计数上升意味着有某个程序正试图将一次审批复用于多次执行。
- 消费状态在重启后仍然保留（随审批一同持久化），因此重启不会让已用过的 ALLOW 复活。
- **多节点（PostgreSQL 存储）：** 上述各项在整个集群范围内最终成立：在一个节点上处理的审批，会在一个 `--reconcile-interval`（默认 2s）内对每个节点可见；已消费的 ALLOW 在其消费标记完成对账后，在所有节点上均视为已用。在该陈旧窗口内，如果重放抢先到达尚未对账的节点，则可能在那里被认可一次；如果该窗口对你的威胁模型很重要，请缩短 `--reconcile-interval`。跨节点的冲突处理结果始终收敛为 **DENY**，并且共享存储的合并是单调的（处理结果绝不会变回未处理，已处理的 DENY 绝不会被非 DENY 覆盖，消费标记绝不会被清除）。因此，无论是重启还是滞后的副本，都无法让已用过或已拒绝的审批复活。

---

## 5. 智能体通过 `/v1/check` 重放审批

`wait_for_approval` 返回它从 `/v1/status/{id}` 读取到的处理结果。该读取是被动的，不会消耗任何东西。**执行的授权来自于设置 `approval_id` 后通过 `/v1/check` 重放该审批**，并使用与原始请求相同的作用域和对操作有实际意义的字段。这次重放会：

- 消费一次性的 ALLOW，并强制执行 `--approval-validity`（§4）；
- 为 **cost 作用域**的操作预留成本：最初的检查在 `checkCost` 运行之前就返回了 `REQUIRE_APPROVAL`，因此没有对 `sessionCosts[session_id]` 进行任何预留；
- 写入 `allow:approved` 审计条目，将这次执行与人工决策关联起来。

如果仅凭状态轮询的 `result.allowed` 就采取行动，则会跳过以上三项：审批从未被消费，成本没有预留，审计日志中只有处理结果而没有对应的执行记录。

```python
final = guard.wait_for_approval(result.approval_id, timeout=300)
if final.allowed:
    replay = guard.check("shell", command=cmd, approval_id=result.approval_id)
    if replay.allowed:                     # matched_rule == "allow:approved"
        execute(cmd)
```

```typescript
const final = await guard.waitForApproval(result.approvalId!, 300_000);
if (final.allowed) {
  const replay = await guard.check('shell', { command: cmd, approvalId: result.approvalId });
  if (replay.allowed) await execute(cmd);
}
```

被拒绝的重放（ID 已被消费，或早于 `--approval-validity`）在通信层面不是错误：请求会落入全新的策略评估，并以**新的** ID 返回 `REQUIRE_APPROVAL`。请将其视为一个新的审批请求，绝不要视为许可。

### SDK 便捷方式：`guarded` 搭配 `wait_for_approval=True`

两个 SDK 都允许你选择阻塞直到处理完成：

```python
# Python
@guarded("cost", guard=guard, wait_for_approval=True, approval_timeout=300)
def expensive_call(prompt): ...
```

```typescript
// TypeScript
const gated = guarded(guard, 'cost', makeExpensiveCall, {
  waitForApproval: true,
  approvalTimeoutMs: 60_000,
});
```

装饰器/高阶函数的内部流程：`check` → 如果是 REQUIRE_APPROVAL，则 `wait_for_approval` → 处理结果为 ALLOW 时，携带 `approval_id` 重放 `check`（消费审批并预留成本）→ 仅当重放允许时才运行被包装的函数。处理结果为 DENY、重放被拒绝或超时，会抛出 `VanzikDenied` / `VanzikApprovalTimeout`；重放未被认可而重新进入审批流程时，会抛出携带**新** ID 的 `VanzikApprovalRequired`，包装器绝不会自行再等待一次。

---

## 运维指南

### 审批队列的容量规划

- `MaxPendingApprovals = 10000`（硬编码）。
- **优先逐出已处理的条目**，因此健康的审批处理流程永远不会触及上限。
- 积压 > 1000 几乎总是意味着**没有人在处理审批**，请对 `vanzik_pending_approvals > 100 for 15m` 设置告警。

### 选择通知目标

- **Slack / Discord / Teams**：最适合人工处理（可交互链接、彩色附件）。
- **Webhook**：用于接入你的事件响应平台（PagerDuty、Opsgenie）。
- **Console / log**：仅用于开发，或在其他目标不可用时作为后备。

### 可审计性

每次处理都会在作出时记录到审计日志中：一个条目，包含 `decision: ALLOW` 或 `DENY`、`matched_rule: approval:resolved:<via>`（`bearer`、`session` 或 `open`，即该调用的身份验证方式）、`approval_id`、原始请求，以及 `reason` 中的调用方地址。重复相同的决策不会写入第二个条目。后续重新执行的检查也会被记录（`allow:approved` / `deny:approved`）。超时的审批不会被记录。你可以查询 `/v1/audit?agent_id=X` 并沿着 `approval_id` 的值追踪，从而还原完整链条。

---

## 常见故障模式

| 症状 | 原因 | 解决方法 |
|---|---|---|
| 审批人始终看不到 Slack/webhook 通知 | 端点缓慢导致队列丢弃，或 `notifications.approval_required` 中的过滤条件不匹配 | 观察 `vanzik_notify_events_dropped_total`；核实策略中通知器的 `type` 配置块。 |
| 在代理之后，Slack 中的 `approval_url` 是 `http://localhost:8080` | 未设置 `--base-url` | 使用 `--base-url https://guardrails.example` 启动服务器。 |
| 审批在仪表盘中正常，但从脚本 `POST /v1/approve/{id}` 返回 401 | 缺少 Bearer | 设置 `Authorization: Bearer $KEY`。 |
| 重启后审批“卡住” | 以 `--persist=false` 运行，或条目是在崩溃前最后一个存储同步窗口内创建的 | 从智能体重新发起 `check()`；处理过期的 ID 是空操作。 |
| 智能体看到 ALLOW，但操作在成本检查时失败 | 成本只在审批后的 `check(approval_id=...)` 重放时预留 | 重放该审批（§5）；带有 `wait_for_approval=True` 的 `guarded` 包装器会为你完成。 |

---

## 相关文档

- [`docs/API.md`](API.md)：approve/deny/status 端点的数据格式。
- [`docs/DASHBOARD.md`](DASHBOARD.md)：面向审批人的 UI 导览。
- [`docs/OPERATIONS.md`](OPERATIONS.md#审批队列容量)：队列容量规划与重启行为。
- [`docs/POLICY_REFERENCE.md`](POLICY_REFERENCE.md)：何时触发 REQUIRE_APPROVAL。
