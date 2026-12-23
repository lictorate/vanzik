# 故障排查

[English](../TROUBLESHOOTING.md) | **简体中文**

以症状为先的参考。如果出了问题，请浏览下面的标题，找到与你所见情况相符的一条。

---

## 智能体得到 `connection refused` / `connect: timed out`

**可能的原因：** 未设置 `--api-key`，因此服务器只绑定到 `127.0.0.1:<port>`。在任何其他主机上运行的智能体都无法访问它。

**确认：** 服务器启动时的日志会显示：

```
INFO: binding to 127.0.0.1:8080 (localhost only) — set --api-key to listen on all interfaces
```

**解决方法：** 设置 Bearer 令牌。

```bash
export VANZIK_API_KEY="$(openssl rand -hex 32)"
vanzik server --api-key "$VANZIK_API_KEY" ...
```

详情：[`docs/DEPLOYMENT.md` §1](DEPLOYMENT.md#1-始终设置-api-密钥)。

---

## 仪表盘登录循环回到登录页面

**可能的原因：** 你在终止 HTTPS 的反向代理之后运行，但 Vanzik 签发的会话 cookie 没有 `Secure`。浏览器会设置它们，但随后在下一个 HTTPS 请求中拒绝将其发回。

**确认：** 在浏览器开发者工具中（Application → Cookies），`vanzik_session` 存在，但 `Secure` 列为空。

**解决方法：** 添加 `--tls-terminated-upstream`。

```bash
vanzik server --tls-terminated-upstream ...
```

详情：[`docs/DEPLOYMENT.md` §2a](DEPLOYMENT.md#2a-会话-cookie-缺少-secure--登录循环)。

---

## Slack / webhook 审批链接指向 `localhost`

**可能的原因：** 未设置 `--base-url`，因此 `approval_url` 回退到 `http://localhost:<port>`。

**解决方法：**

```bash
vanzik server --base-url https://guard.example.com ...
```

---

## 策略编辑没有生效

**可能的原因 (a)：** 服务器加载的文件与你编辑的不是同一个。启动日志会指明该文件：`Loaded policy: <name> from <path> …`。没有 `--policy` 时，服务器会自行选择文件（参见 [`CLI.md`](CLI.md#策略文件)）。重新加载始终开启；`--watch` 只是为每次重新加载添加一行 `Policy reloaded: …` 日志，用于显示某次编辑是否已被获取：

```bash
vanzik server --policy ./my-policy.yaml --watch ...
```

**可能的原因 (b)：** 服务器尚未看到新的内容。文件系统事件会触发立即重新加载；服务器还会每 2s 重新读取一次 `--policy` 路径，以补上没有产生事件的更改，例如对该路径所链接到的、位于另一目录中的文件的编辑。两者都取决于服务器所在主机在该路径上读到的内容：在另一台主机更改文件之后，网络挂载可能仍继续提供缓存的内容。请将从服务器所在主机（或其容器内部）看到的文件与你的编辑进行比较。文件的修改时间无关紧要，`touch` 也不会强制重新加载：只有内容更改才会。

**可能的原因 (c)：** 你的编辑在语法上无效。解析错误会被记录（每个损坏的版本一次，而不是每次重新读取都记录），但**不会**使监视器停止：旧策略会继续提供服务。请在服务器日志中查找 `Policy reload failed:`，并运行 `vanzik validate --policy configs/default.yaml` 以定位错误。

---

## 限流在本地有效，但在生产环境中被绕过

**可能的原因：** 你在默认的 SQLite 存储上运行了多个 Vanzik 副本。限流桶位于各实例的内存中（`pkg/ratelimit/ratelimit.go`）；智能体可以通过轮流命中不同的 pod / VM，使突发请求超出上限。

**缓解措施：**

- 在副本之间共享状态：`--store-dsn postgres://…`，并为每个副本设置不同的 `--node-id`。请注意，共享模式是有界超限的：在节点收敛之前，短暂的突发仍可能超出上限，每增加一个副本 ≈ `reconcile-interval × peak rate`。
- 编写策略时，将每个作用域的 `max_requests` 除以副本数。
- 通过会话亲和性将智能体固定到单个 Vanzik 实例。
- 保持 `replicas: 1` 并进行纵向扩展。

详情：[`docs/OPERATIONS.md`](OPERATIONS.md#多实例部署)。

---

## 重启后审批消失

**原因：** 队列默认是持久的，因此这种情况只应在以下条件下发生：(a) 你以 `--persist=false` 运行（仅内存）；(b) 进程无法写入其 `--data-dir`（请检查启动日志中的存储错误）；或 (c) 条目是在硬崩溃之前最后 ≥1 s 的存储同步窗口内创建的。

**缓解措施：**

- 使用 `--persist`（默认）运行，并确认 `vanzik.db` 存在于 `--data-dir` 中且在增长。
- 将 SDK 的 `wait_for_approval(timeout=...)` 设置为切合实际的人工 SLA：审批在重启后保留，但进程停机期间没有人能够处理它们。
- 对于关键任务流程，请让调用方智能体为其状态设置检查点，以便重新发出 `check` 并获得全新的审批 ID。

---

## `/metrics` 或 `/api/stats` 在刚启动后缓慢 / 不准确

**原因：** 启动时，Vanzik 会通过 `metrics.IncDecision` 重放审计日志，以初始化决策计数器，使 `/metrics` 在重启后仍保有准确的总数。重放从已保存的字节偏移检查点恢复，因此通常只读取自上一个检查点以来写入的条目；只有在首次启动、重置之后，或检查点无法读取时（日志会显示 `replaying full log`），才会重放整个日志。对于数 GB 的 `audit.jsonl`，这种完整扫描可能需要数秒到数分钟。

**解决方法：**

- 保持轮转启用（默认开启：`--audit-max-size-mb 100`，5 个备份），使活动文件保持有界。
- 将历史审计数据传送到外部聚合器，并在计划维护期间截断本地文件。

详情：[`docs/OPERATIONS.md`](OPERATIONS.md)。

---

## Webhook / Slack 事件丢失

**原因：** 通知分发器有一个有界队列（`DefaultQueueSize = 256`）。如果通知器缓慢或队列已满，`Dispatcher.Send` 会丢弃该事件，并使 `vanzik_notify_events_dropped_total{notifier, reason}` 递增。

**确认：**

```bash
curl -s http://127.0.0.1:8080/metrics | grep notify_events_dropped_total
```

**缓解措施：**

- 在策略文件中调低通知器超时（`notifications.dispatch_timeout`，或目标自身的 `timeout`），使缓慢或不稳定的端点占用工作协程的时间更短。更长的超时会使工作协程一直忙碌，更容易发生丢弃。
- 减少通知器扇出（移除未使用的目标）。
- 如果单个 Slack 频道是瓶颈，请分片到多个 webhook 端点。
- 监视 `vanzik_notify_queue_depth`（一个共用的队列，因此没有 `notifier` 标签）：持续增长意味着工作协程无法排空队列。

---

## Python SDK 在测试中始终返回 `DENY`

**原因：** 发生任何网络错误时，Python SDK **默认为 fail-closed**（`urllib.error.URLError`、`OSError` 或非 JSON 响应体 → 合成的 `DENY`，其理由为 `"Vanzik unreachable (deny): ..."`）。如果你的测试环境无法访问 Vanzik 服务器 URL，每个调用都会以 fail-closed 方式处理。

**确认：** 检查 `result.reason`，它会包含 `"Vanzik unreachable"`。

**解决方法：**

- 将测试的 `Guard(base_url=...)` 指向正在运行的测试服务器，或使用 [`SDK_PYTHON.md`](SDK_PYTHON.md) 中的标准库桩（“选项 B”）对 HTTP 层打桩。`responses` 无法拦截 SDK 的调用：它只修补 `requests`，而 SDK 使用 `urllib`。
- 对于需要 fail-open 行为的测试，请显式传入 `fail_mode="allow"`。**不要**在生产环境中切换它，除非你的威胁模型将 Vanzik 视为建议性的；`"deny"` 默认值正是在 Vanzik 服务器停机时保障智能体安全的关键。

---

## 升级到 1.2 后，串接或通过管道连接的 shell 命令被拒绝

**症状：** 1.1.x 所允许的命令，例如 `cat README.md | head -5` 或 `ls | grep foo`，现在为 `DENY` 或 `REQUIRE_APPROVAL`，并且理由指明了其中的一部分：`No matching allow rule (default deny) (command 2 of 2: "head -5")`。

**原因：** 自 v1.2.0 起，带有 shell 语法（`;`、`&&`、`||`、`|`、`&`、换行、`$( )`、反引号、重定向）的 shell 命令会拆分为 shell 将运行的各条命令，并且其中每一条都必须被允许。在 1.1.x 中，整行会匹配第一条命令的规则，这就是 `allow: "ls *"` 也会允许 `ls /tmp; rm -rf /` 的原因。单独的命令自成一段，而 `ls *` 要求 `ls` 之后有内容，因此 `ls | grep foo` 中的 `ls` 不被 `ls *` 允许。

**解决方法：** 为你的智能体所串接的命令添加 allow 规则（`head *`、`grep *`，或单独的 `ls`），或编写包含该运算符的 allow 模式，它会逐条命令匹配：

```yaml
- scope: shell
  allow:
    - pattern: "head *"
    - pattern: "ls"
    - pattern: "cat * | head *"
```

`deny:shell:unparseable_command` 裁决表示该命令使用了 Vanzik 不拆分的语法（heredoc、`$(( ))`、不成对的引号，或嵌套深度超过 8 层）；请改写命令以避免使用它。要查看 1.2.0 对你的智能体已运行过的命令会作出什么决策，请用 `vanzik check --batch` 重放它们，参见 [`MIGRATION.md`](MIGRATION.md#v11x--v120)。

---

## `*.foo.com` 不匹配 `foo.com`

**这不是缺陷。** Vanzik 使用标准的 glob 语义：`*.foo.com` 要求点号之前至少有一个字符。请注意路径上相反的意外情况：单个 `*` **确实**会跨越 `/`（`api/*/users` 匹配 `api/v1/internal/users`，而 `/workspace/*` 匹配 `/workspace` 之下的每个文件），因此请改用 `**` 段来限定路径 allow 的边界。参见 [POLICY_REFERENCE § 单星号 `*` 会跨越 `/`](POLICY_REFERENCE.md#单星号--会跨越-)。

**解决方法：** 显式添加两个模式。

```yaml
allow:
  - domain: "foo.com"
  - domain: "*.foo.com"
```

详情：[`docs/POLICY_REFERENCE.md`](POLICY_REFERENCE.md)。

---

## 条件带有 `time_window`，但被忽略

**原因：** 没有 `require_prior` 的 `time_window` **会在策略加载时报错**。`LoadFromFile` 返回验证错误；在策略修复之前，服务器拒绝启动。请移除孤立的 `time_window`，或添加 `require_prior` 子句。参见 [`DEPRECATIONS.md`](DEPRECATIONS.md)。

**确认：** 策略加载失败，错误类似于：

```
rules[0]("deploy_*").conditions[0]: time_window without require_prior is rejected; pair time_window with require_prior or remove it
```

**解决方法：** 添加 `require_prior`（必须已在时间窗口内被允许的模式/操作），或移除孤立的 `time_window`。

详情：[`docs/DEPRECATIONS.md`](DEPRECATIONS.md) 和 [`docs/POLICY_REFERENCE.md`](POLICY_REFERENCE.md)。

---

## 仪表盘显示红色的 LIVE 徽标

**原因：** `/api/stream` 上的 SSE 连接断开：可能是服务器重启、网络短暂中断，或你的反向代理因缓冲而使流中断（nginx 默认为 `proxy_buffering on`）。

**解决方法：**

- 等待几秒钟：仪表盘会自行重新连接，期间其徽标显示 `RECONNECTING...`。如果一直停留在该状态，说明服务器停机，或者你与服务器之间有某个环节阻塞了流。
- 如果位于 nginx 之后，请在 `/api/stream` 上设置 `proxy_buffering off`。参见 [`docs/DEPLOYMENT.md` §2c](DEPLOYMENT.md#2c-nginx-参考配置)。

---

## 在 `/v1/check` 或 `/auth/login` 上看到 `503 Service Unavailable`

**原因：** 审批队列或仪表盘会话存储已满。（`/v1/approve` 和 `/v1/deny` 绝不返回 503。）

- 审批队列，在 `/v1/check` 上：`MaxPendingApprovals = 10000`（`pkg/proxy/server.go`）。当新的审批在达到容量时到达，会逐出最旧的已处理条目以腾出空间；如果每个条目都仍待处理，则需要审批的检查会得到 503 和 `Retry-After: 30`。
- 会话存储，在 `/auth/login` 上：`MaxSessions = 1024`（硬编码在 `pkg/proxy/auth.go` 中）。达到容量时，会先清扫已过期的会话；活动会话绝不会被逐出，因此如果全部为活动状态，登录会得到 503 和 `Retry-After: 5`。

**缓解措施：** 更快地处理未完成的审批，或注销未使用的仪表盘会话（或等待其过期），以缩小会话表。

---

## 来自生产前端的 CORS 预检失败

**原因：** 未设置 `--allowed-origin`，因此 Vanzik 处于**宽松 localhost** 模式：任何非 localhost 的 `Origin` 都会被拒绝。

**解决方法：** 设置确切的前端来源。

```bash
vanzik server --allowed-origin https://app.example.com ...
```

详情：[`docs/DEPLOYMENT.md` §3](DEPLOYMENT.md#3-cors)。

---

## Docker：容器重启后审计日志为空

**原因：** 审计日志写入容器内的 `/var/lib/vanzik/audit.jsonl`。没有挂载卷时，移除容器会销毁其文件系统。

**解决方法：**

```bash
docker run -d -p 8080:8080 \
  -e VANZIK_API_KEY="$VANZIK_API_KEY" \
  -v vanzik-audit:/var/lib/vanzik \
  vanzik:latest
```

请保留 `-e VANZIK_API_KEY`：没有 API 密钥时，服务器会绑定容器内的 `127.0.0.1`，所发布的端口会拒绝连接。

---

## MCP 网关 / LLM API 代理问题（v0.5+）

### 指向 `vanzik-mcp-gateway` 后，MCP 客户端显示零个工具

网关已启动，但没有接入任何 `--upstream`，或上游子进程在启动时崩溃。请在前台运行网关，并留意 `info mcpgw: startup: upstream "<name>" failed to spawn: …`（缺少 `npx`、`uvx` 或 `docker` 之类的启动器会在此显示）。请确认上游命令可以独立运行。详情：[`MCP_GATEWAY.md`](MCP_GATEWAY.md)。

### LLM API 代理：SDK 挂起 / `unexpected end of stream`

代理在流传输中途被终止，缓冲的工具调用载荷从未刷新。收到 SIGTERM 时，代理会用 10 s 排空进行中的请求（固定值，`pkg/llmproxy/server.go`），然后关闭剩余的请求。请让宿主环境在终止该进程之前至少等待这么长时间（`TimeoutStopSec=15s` / `terminationGracePeriodSeconds: 15`）；更长的宽限期不会延长 10 s 的排空时间，因此超过该时间的流仍会被切断。

### LLM API 代理：智能体看到 `502 Bad Gateway`

代理无法访问模型提供商：响应体显示 `upstream error: …`（例如 `connection refused`）。请检查 `--upstream-openai` / `--upstream-anthropic`，并确认代理主机能够访问提供商（DNS、出站防火墙、企业代理）。

Vanzik 服务器（`--guard-url`）不可达**不会**导致 502。使用 `--fail-mode=deny`（默认）时，智能体会得到 HTTP 200 的合成拒绝回复，直到服务器恢复；`curl -sf <guard-url>/health` 可确认可达性，并且两侧的 `VANZIK_API_KEY` 必须一致。

### 代理拒绝每个传入连接

它绑定到了 `127.0.0.1`。如果你的智能体在单独的容器或主机中运行，回环绑定会阻止它。请改为 `--listen 0.0.0.0:<port>` 并设置 `--proxy-api-key`：没有它时，代理会拒绝在非回环地址上启动（退出码 2）；设置之后，则要求每个客户端在 `X-Vanzik-Proxy-Auth` 请求头中发送该密钥。参见 [`LLM_API_PROXY.md`](LLM_API_PROXY.md)。

### 工具调用经过 LLM API 代理，但从未到达 Vanzik 服务器

客户端的 `OPENAI_BASE_URL` 缺少 `/v1` 后缀，或请求是普通的聊天补全（有意透传：没有工具调用就没有可管控的内容）。请检查中央服务器的审计日志（`vanzik audit --transport llm_api_proxy`）；如果在工具调用运行时没有任何内容写入其中，说明流量没有到达代理。请设置 `OPENAI_BASE_URL=http://127.0.0.1:8081/v1`（包含 `/v1`）；对于 Anthropic，请使用 `ANTHROPIC_BASE_URL=http://127.0.0.1:8081`（没有 `/v1`）。详情：[`QUICKSTART_LLM_PROXY.md`](QUICKSTART_LLM_PROXY.md)。

---

## 仍未解决？

- 运行 `vanzik status`：显示 `/health` 的可达性和待处理队列。
- 检查中央服务器上的 `/metrics`：计数器、仪表、直方图、分发丢弃。LLM API 代理和 MCP 网关不提供 `/metrics`；它们的决策会显示在中央服务器的指标和审计日志中。
- `/v1/check` 上的响应头：`X-Vanzik-Policy-Ms`、`X-Vanzik-Audit-Ms`、`X-Vanzik-Total-Ms`（以 ms 为单位的耗时，3 位小数）。
- 版本不一致：全部三个二进制文件都通过 `vanzik version` / `vanzik-mcp-gateway --version` / `vanzik-llm-proxy --version` 报告其版本。版本不匹配是部分升级之后最常见的运维问题。
- 提交 issue，并附上：所有二进制文件的版本、经过清理的策略片段，以及来自代理和中央服务器的相关日志行。涉及安全的报告请发送至 `hello@lictorate.com`，不要提交到 issue 跟踪器。
