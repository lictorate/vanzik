# CLI 参考

[English](../CLI.md) | **简体中文**

`vanzik`（中央服务器）的每个子命令、每个标志、每个环境变量回退。事实来源：`cmd/vanzik/main.go` 和 `cmd/vanzik/cli.go`。

> **范围：** 本页记录 `vanzik` 二进制文件，即负责策略引擎、审计日志、审批队列和仪表盘的中央服务器。线路层代理二进制文件参见 [`MCP_GATEWAY.md`](MCP_GATEWAY.md)（`vanzik-mcp-gateway`）和 [`LLM_API_PROXY.md`](LLM_API_PROXY.md)（`vanzik-llm-proxy`）。

```
vanzik <command> [flags]

Set up and run:
  setup       Set up, update or remove Vanzik on this computer (a menu)
  server      Start Vanzik: policy engine, approvals, audit log, dashboard

Policies:
  validate    Check that a policy file loads
  check       Evaluate one action against a policy file (no server needed)
  test        Run a policy against test cases in YAML files (for CI)
  tenant      Manage per-tenant policies in the store (put|list|rm)

Work with a running server:
  status      Show server health and pending approvals
  approve     Approve a pending action by ID
  deny        Deny a pending action by ID
  audit       Query the audit log

Other:
  hook        Check a coding agent's tool calls (its hook; setup connects it)
  migrate     Upgrade the audit log's format (the server does this at startup)
  report      Write a compliance evidence report from the audit log
  version     Print version information (also: --version)
  help        Show help for a command

Get started:
  vanzik setup
      Set Vanzik up to run at login, with a policy and an API key
  vanzik server --dashboard
      Or start the server yourself, then open http://localhost:8080/dashboard
  vanzik check --scope shell --command "rm -rf /"
      Try the policy on one action, no server needed

Also installed:
  vanzik-mcp-gateway   Guards the tools of an MCP client (Claude Desktop,
                           Cursor, …)
  vanzik-llm-proxy     Guards tool calls in OpenAI / Anthropic SDK code

Run 'vanzik help <command>' (or 'vanzik <command> -h') for its flags.
```

每个命令的帮助（`vanzik help <command>`）都有示例，并说明其退出码的含义；完整列表还会显示环境变量，以及指向与已安装版本对应的本页面的链接。

全局约定：
- `vanzik serve` 与 `vanzik server` 是同一个命令，并在整个 2.x 系列中持续有效（[`COMPATIBILITY.md`](COMPATIBILITY.md#冻结的接口面-4--cli-标志与子命令)）。
- 标志可以放在位置参数之前或之后：`vanzik approve <id> --url <url>` 与 `vanzik approve --url <url> <id>` 相同。`--` 表示标志结束，其后的一切都是参数。
- `vanzik help`、`-h` 和 `--help` 将帮助打印到 stdout 并以 `0` 退出；`vanzik help <command>` 和 `vanzik <command> -h` 也是如此。输错的命令或标志会得到建议：`vanzik: unknown command "--serve". Did you mean 'vanzik server'?`
- `server` 和各客户端子命令（`approve`、`deny`、`status`、`audit`）的 `--api-key` 会回退到 `VANZIK_API_KEY` 环境变量；客户端子命令的 `--url` 会回退到 `VANZIK_URL`；`server`、`validate`、`check` 和 `test` 的 `--policy` 在未给出时会自动查找（参见[策略文件](#策略文件)）。
- 退出码 `0` = 成功，`1` = 失败，`2` = 命令行有误（未知的命令或标志、缺少或多余的参数）。`check` 和 `test` 有各自的退出码，见下文；`audit verify` 和 `report` 另外用 `3` 表示无法读取某个文件（或服务器）。

---

## `vanzik setup`

通过菜单在本机上设置 Vanzik、保持其更新以及将其移除：用 ↑/↓ 移动，用 Enter 选择，用 Esc 返回。它没有标志，每个操作都是一个菜单项。它需要终端：脚本请使用[单行安装程序](SETUP.md#1-安装)，它们同样可以安装、更新和卸载。

**设置**（首次运行）会询问两个问题：是否在登录时启动 Vanzik？是否用 API 密钥保护它？然后执行以下步骤，跳过已经存在的内容：

| 步骤 | Linux / macOS | Windows |
|---|---|---|
| 入门策略（保留已有的策略） | `~/.config/vanzik/default.yaml` | `%APPDATA%\vanzik\default.yaml` |
| 数据目录：审计日志、状态数据库、服务器日志 | `~/.local/share/vanzik` | `%LOCALAPPDATA%\Vanzik\data` |
| API 密钥，仅你可读 | `~/.config/vanzik/api-key` | `%APPDATA%\vanzik\api-key` |
| 审计封存密钥，仅你可读（新安装） | `~/.local/share/vanzik/audit-seal.key` | `%LOCALAPPDATA%\Vanzik\data\audit-seal.key` |
| 登录时启动，无需管理员权限 | systemd 用户服务 `vanzik.service` / LaunchAgent `com.lictorate.vanzik` | 任务计划程序任务 `Vanzik`，在你登录时运行 |

该服务运行 `vanzik server --policy … --data-dir … --audit-log … --port 8080 --bind 127.0.0.1 --dashboard --api-key-file … --audit-seal --audit-seal-key-file …`；如果 8080 已被占用，则使用下一个空闲端口。密钥以文件形式传入，因此绝不会出现在服务定义或进程列表中。新安装会封存审计日志（参见 [`vanzik audit verify`](#vanzik-audit-verify)）；对已有安装再次运行 setup 时，会保留其命令行。`XDG_CONFIG_HOME` 和 `XDG_DATA_HOME` 可改变 Linux 和 macOS 上的目录位置。

**后续运行**会显示服务器是否正在运行，并提供以下选项：打开仪表盘（API 密钥会复制到剪贴板以供登录）、更新、启动或重启服务器、连接详情（URL、密钥位置、供 SDK 使用的代码行，以及不含机密的 Claude Desktop 配置块）、打开策略文件、更改设置，以及位于最后、分隔线之下的卸载。

**更新**会像安装程序一样，从 GitHub 或 `VANZIK_DOWNLOAD_URL` 安装适用于此操作系统和 CPU 的最新版本（或 `VANZIK_VERSION`）。它用该版本的 `checksums.txt` 校验归档，就地替换三个二进制文件（正在运行的服务器会继续运行直到重启），然后重启服务。通过 `go install` 安装的副本得到的是 `go install` 命令；从源码构建的副本和容器镜像不会自行更新。

**Connect Claude Code**、**Connect Cursor**、**Connect Gemini CLI** 和 **Connect Codex CLI**（仅在安装了相应智能体时显示）会将 Vanzik 的钩子添加到该智能体的设置中，使其工具调用受到检查。每一项都会提议将该智能体的规则添加到尚无此类规则的策略中，并询问 Vanzik 未运行时如何处理：阻止调用（新建连接会预先选中，写为 `--fail-closed`），或放行调用并给出警告（钩子命令在没有该标志时自身的默认行为）。**Disconnect** 会移除该钩子。参见 [`CODING_AGENTS.md`](CODING_AGENTS.md)。

**卸载**按以下顺序提供选项：停止服务器并不再于登录时启动；卸载并保留策略、密钥和数据；全部卸载；取消。它会移除登录服务、各编程智能体设置中的 Vanzik 钩子，以及三个二进制文件（在 Windows 上还包括安装程序添加的 PATH 条目，以及在 setup 退出后立即移除正在运行的 `.exe`）；它可离线使用，并打印一个反馈链接。不会发送任何内容。

**AgentGuard 1.x 安装**（本项目在 2.0 之前的名称）会在菜单打开之前通过 [`vanzik migrate --from-agentguard`](#vanzik-migrate---from-agentguard) 迁移；如果某个步骤失败，setup 会就此停止。在没有终端的情况下，setup 只会提示存在这样的安装。

打开菜单时会检查 GitHub 是否有更新的版本，除非设置了 `VANZIK_NO_UPDATE_CHECK`；此时菜单会提供 “Check for updates”。setup 拒绝以 root 身份运行（它是为你自己的用户设置 Vanzik；系统级服务器参见 [`DEPLOYMENT.md`](DEPLOYMENT.md)），也拒绝在容器镜像内运行。

---

## `vanzik hook <agent>`

```
vanzik hook claude-code|cursor|gemini-cli|codex [--fail-closed]
```

`vanzik setup` 连接编程智能体之后，该智能体在每条 shell 命令、文件读取或编辑、网页抓取和 MCP 工具调用之前运行的命令。它以智能体自身的格式从 stdin 读取 JSON 形式的调用，以该智能体的身份在正在运行的服务器上检查，并以智能体自身的格式应答：策略允许时继续执行，拒绝时阻止并附带原因；需要审批的调用最多等待 5 分钟。它通过 `VANZIK_URL` 查找服务器，否则使用 setup 运行的服务器；通过 `VANZIK_API_KEY` 查找密钥，否则使用已保存的密钥。你不需要自己运行它；参见 [`CODING_AGENTS.md`](CODING_AGENTS.md)。

| 智能体 | 检查时使用的智能体身份 | 审计 transport |
|---|---|---|
| `claude-code` | `claude-code` | `claude_code` |
| `cursor` | `cursor` | `cursor` |
| `gemini-cli` | `gemini-cli` | `gemini_cli` |
| `codex` | `codex` | `codex_cli` |

| 标志 | 默认值 | 说明 |
|---|---|---|
| `--fail-closed` | `false` | 阻止 Vanzik 无法检查的调用（服务器停机、API 密钥被拒绝、输入无法读取），规则为 `deny:hook:fail_closed`，而不是放行并给出警告。可放在智能体名称之前或之后。 |

---

## `vanzik server`

启动 Vanzik 服务器。这是唯一运行长期进程的子命令。`vanzik serve` 是同一个命令。

`vanzik server -h` 按主题分组打印下列标志（网络、安全、策略、审计日志、审计封存、存储、多节点、通知、调试）。

| 标志 | 默认值 | 说明 |
|---|---|---|
| `--policy <path>` | 自动查找 | 策略 YAML 的路径。未给出时参见[策略文件](#策略文件)。如果缺失或无效，会在启动时被拒绝；启动日志会指明所加载的文件。 |
| `--port <int>` | `8080` | TCP 端口。绑定行为见下文。 |
| `--bind <host>` | *（空）* | 要监听的主机或 IP，例如位于同主机反向代理之后时使用 `127.0.0.1`。为空则保持下文的默认绑定行为。没有 `--api-key` 的非回环 `--bind` 会在启动时被拒绝（退出码 2）。 |
| `--dashboard` | 关闭 | 提供 `/dashboard` HTML + `/api/stream` SSE。人工审批 UI 需要它。 |
| `--watch` | 关闭 | 每次重新加载策略文件时记录一行日志。重新加载本身不依赖此标志：服务器会在文件内容更改时重新加载，对执行规则的更改随后无需重启即可生效。文件系统事件会触发立即重新加载；服务器还会每 2 s 重新读取一次该文件，以补上没有产生事件的更改。只在启动时读取的设置仍需重启：`notifications:` 和 `proxy:` 下的一切（会话 TTL、请求体上限、审计查询限制）。如果编辑没有生效，参见 [`TROUBLESHOOTING.md`](TROUBLESHOOTING.md#策略编辑没有生效)。 |
| `--audit-log <path>` | `audit.jsonl` | 仅追加的 JSON Lines 文件。模式 `0600`。轮转默认开启；可通过 `--audit-max-size-mb`、`--audit-max-backups`、`--audit-max-age-days`、`--audit-compress` 配置。不要再对 `audit.jsonl` 配置 logrotate：两个轮转程序作用于同一个文件会损坏轮转索引。参见 [`OPERATIONS.md`](OPERATIONS.md#审计日志轮转)。 |
| `--api-key <key>` | `$VANZIK_API_KEY` | 受保护端点的 Bearer 令牌。**如果为空，服务器只绑定到 `127.0.0.1`**（仅限 localhost）。 |
| `--api-key-file <path>` | *（空）* | 从该文件的第一行读取 API 密钥，而不是从命令行读取（本机的其他用户可能看到命令行）。`--api-key` 优先于它；它优先于 `VANZIK_API_KEY`。如果文件无法读取或为空，服务器会拒绝启动，而不是在没有保护的情况下运行。`vanzik setup` 使用它。 |
| `--base-url <url>` | `http://localhost:<port>` | 在检查响应中构造 `approval_url` 时使用的外部 URL。位于反向代理之后时请设置它。 |
| `--allowed-origin <url>` | *（空）* | 精确的 CORS 来源。为空 = 宽松 localhost（接受任何 `http://localhost:*` 或 `http://127.0.0.1:*`）。设置为 `https://app.example` 可实现严格的单一来源。 |
| `--tls-terminated-upstream` | 关闭 | 即使 `r.TLS == nil`，也签发带有 `Secure` 的会话 cookie。当位于终止 TLS 且不转发 `X-Forwarded-Proto` 的代理之后时请设置它。参见 [`DEPLOYMENT.md`](DEPLOYMENT.md)。 |
| `--session-cost-ttl <dur>` | `0`（永不过期） | 逐出空闲的会话成本累加器条目。示例：`24h`。 |
| `--session-cost-sweep-interval <dur>` | `max(ttl/4, 1m)` | 清扫器的运行间隔。`--session-cost-ttl 0` 时忽略。 |
| `--approval-validity <dur>` | `5m` | 已处理的审批在携带审批 ID 的 `/v1/check` 重试中得到认可的时长，从处理时起算。超过该时间窗口后，重试会以新的 ID 重新进入审批流程。`0` 取消该限制。默认值与 SDK 的 `wait_for_approval` 轮询窗口一致。此外，无论此标志如何设置，已处理的 ALLOW 都是**一次性**的，参见 [`APPROVAL_WORKFLOW.md`](APPROVAL_WORKFLOW.md#一次性消费与有效期)。 |
| `--audit-max-size-mb <int>` | `100` | 当活动审计文件达到此 MiB 数时轮转。`0` 完全禁用轮转（无限增长）。参见 [`OPERATIONS.md`](OPERATIONS.md#审计日志轮转)。 |
| `--audit-max-backups <int>` | `5` | 保留的已轮转归档的最大数量。`0` 无限期保留所有归档。 |
| `--audit-max-age-days <int>` | `30` | 已归档审计文件的最长保留时间（天）。更旧的归档在轮转时清理。`0` 禁用按时间清理。 |
| `--audit-compress` | `true` | 对已轮转的归档进行 gzip 压缩。禁用后为普通的 JSONL 同级文件。 |
| `--audit-redact` | `true` | 在请求到达审计日志、`GET /v1/audit`、SSE 流、仪表盘和待处理审批列表之前，对其中的机密信息进行脱敏（API 密钥、令牌、密码、私钥、凭证请求头，参见 [OPERATIONS § 审计脱敏](OPERATIONS.md#审计脱敏)）。策略的 `notifications.redaction.extra_patterns` 同样适用。`false` 会按原样存储请求，并在启动时记录警告。 |
| `--audit-buffered` | `true` | 将审计日志记录器包装在有界异步队列中，并通过磁盘溢出保证持久性，使 `/v1/check` 不必等待审计互斥锁。`false` 会同步写入文件。 |
| `--audit-queue-size <int>` | `1024` | 缓冲异步日志记录器的有界队列大小。未启用 `--audit-buffered` 时忽略。 |
| `--audit-workers <int>` | `4` | 排空缓冲审计队列的工作协程数。未启用 `--audit-buffered` 时忽略。 |
| `--audit-overflow-path <path>` | `<audit-log>.overflow.jsonl` | 缓冲队列饱和时使用的磁盘溢出文件。未启用 `--audit-buffered` 时忽略。 |
| `--audit-seal` | 关闭 | 将审计日志封存为哈希链，由 [`vanzik audit verify`](#vanzik-audit-verify) 检查是否有条目被编辑、移除或重新排序。仅限文件后端：使用 `--audit-backend=store` 时服务器会拒绝启动（退出码 2）。它不是加密。参见 [OPERATIONS § 封存与锚定](OPERATIONS.md#封存与锚定)。 |
| `--audit-seal-key-file <path>` | *（空）* | `--audit-seal` 的 HMAC-SHA256 密钥：即文件的内容，忽略首尾空白字符。如果文件缺失、为空，或（在 Unix 上）对所有用户可读，服务器会拒绝启动。没有它时，该链只是普通的 SHA-256，任何能写入该文件的人都可以重新计算；服务器会在启动时发出警告。如果给出它却没有 `--audit-seal`，则属于用法错误。`vanzik setup` 使用它。 |
| `--audit-anchor-interval <dur>` | `5m` | 当有新内容被封存时，记录封存链链头（`audit anchor segment=… seq=… hash=…`）并设置 `vanzik_audit_seal_seq` 的频率。锚点还会在启动时、每次轮转时和关闭时发布。`0` 关闭周期性锚点。未启用 `--audit-seal` 时忽略。 |
| `--notify-spool <path>` | *（空）* | 用于存放溢出分发队列的通知事件的 JSONL 落盘文件：已落盘的事件会由恢复循环重新投递（包括前一个进程遗留的事件），而不会被丢弃。为空则禁用（队列满即丢弃）。 |
| `--debug-pprof` | 关闭 | 在**单独的、仅限 localhost 的**监听器（`--debug-pprof-port`）上暴露 Go pprof 处理程序。默认关闭；仅在排查性能问题时启用。如需远程访问，请通过 `kubectl port-forward` / `ssh -L` 建立隧道；该监听器绝不会绑定到 `127.0.0.1` 之外。 |
| `--debug-pprof-port <int>` | `6060` | 仅限 localhost 的 pprof 监听器的端口。未启用 `--debug-pprof` 时忽略。 |
| `--persist` | `true` | 将运行时状态（审批、限流桶、成本累加器）持久化到持久存储，使其在重启后保留。零配置：自动创建 `vanzik.db`（SQLite）。设置为 `false` 则状态仅存于内存。除首次租户查找外，存储不在 `/v1/check` 热路径上，参见[持久化与多租户](#持久化与多租户v06)。 |
| `--store-dsn <dsn>` | *（空）* | 持久存储的位置。为空 ⇒ 零配置 SQLite，位于 `<data-dir>/vanzik.db`；也接受 SQLite 文件路径。`postgres://` / `postgresql://` DSN 会选择 PostgreSQL 后端，这是[多节点部署](OPERATIONS.md#多实例部署)所必需的。`--persist=false` 时忽略。 |
| `--data-dir <path>` | `.` | 零配置 SQLite 数据库的目录（`vanzik.db` + 其 `-wal`/`-shm` 附属文件）。设置了 `--store-dsn` 或 `--persist=false` 时忽略。 |
| `--node-id <id>` | *（主机名）* | 此副本在共享 PostgreSQL 存储中的身份。每个副本必须各不相同（同一主机上的两个进程需要显式指定；在 Kubernetes 中请传入 pod 名称）。对 SQLite 后端没有作用。 |
| `--reconcile-interval <dur>` | `2s` | 后台对账的间隔：将其他节点的限流/成本消耗和审批状态合并到此节点的内存视图中（并发布此节点的状态）。仅限 Postgres：在 SQLite 后端上强制关闭。越小 ⇒ 限流超限界限越紧、跨节点审批越新鲜，但存储流量越多。绝不涉及 `/v1/check` 热路径。 |
| `--audit-backend <file\|store>` | `file` | 审计追踪的存放位置。`file` = JSONL（轮转 + 迁移，默认）。`store` = 持久存储中带索引的 `audit_entries` 表（单文件部署、带索引的 `/v1/audit` 查询）。`store` 需要 `--persist`，并且始终以缓冲（异步）方式运行：每个请求进行一次同步数据库写入会突破 <3 ms 预算，因此强制启用缓冲。 |

### 策略文件

未给出 `--policy` 时，`server`、`validate`、`check` 和 `test` 使用以下各项中最先找到的一个：

1. `$VANZIK_POLICY`。
2. 当前目录中的 `configs/default.yaml`（该标志的默认值，因此可直接在检出的仓库中运行）。
3. [安装程序](SETUP.md#1-安装)写入的入门策略：`$XDG_CONFIG_HOME/vanzik/default.yaml`（否则为 `~/.config/vanzik/default.yaml`，macOS 上也是如此），然后是 `/etc/vanzik/default.yaml`（root 安装，以及容器镜像）。在 Windows 上为 `%APPDATA%\vanzik\default.yaml`。

如果都不存在，命令会停止并列出查找过的位置。如果文件不是通过 `--policy` 指定的，`validate`、`check` 和 `test` 会在 stderr 上打印 `Using policy file <path> (…)`；服务器的启动日志始终会指明文件（`Loaded policy: <name> from <path> …`）。

### 绑定行为

- **设置**了 `--api-key`：绑定到 `0.0.0.0:<port>`（所有网络接口）。
- **未设置** `--api-key`：只绑定到 `127.0.0.1:<port>`。启动时会记录一行 INFO 日志。远程智能体无法连接。这是新用户遇到 “connection refused” 的头号（#1）原因。
- `--bind <host>`：改为绑定到 `<host>:<port>`。有 `--api-key` 时接受任何地址；没有时只接受回环地址（`127.0.0.1`、`::1`、`localhost`），其他任何地址都会在监听之前以状态码 2 退出。当同一主机上的反向代理是唯一客户端时，请将 `--bind 127.0.0.1` 与 `--api-key` 搭配使用。

### 持久化与多租户（v0.6）

默认情况下 `server` 是**有状态的**：运行时状态在重启后保留。全新运行时，`vanzik server` 会在工作目录中创建 `vanzik.db`（可用 `--data-dir` 覆盖），并且：

- 在启动时从存储**恢复**内存中的审批队列、限流桶和成本累加器，然后
- 通过后台定时器（≥ 1 s）以及在正常关闭时以 **write-behind 方式同步**回存储。

存储是*冷路径*组件：在 `/v1/check` 请求路径上从不读取或写入它，因此 <3 ms p99 预算不受影响。唯一的例外是 `/v1/t/<tenant>/…` 路由上的租户查找：尚未进入内存缓存的租户在首次查找时会从存储中读取，而未注册的租户 ID 在每个 `--tenant-policy-refresh-interval` 内最多引发一次存储读取（间隔为 0 时，每次查找一次）。`--persist=false` 将所有状态仅保存在内存中。

**多节点。** 使用 `--store-dsn postgres://…` 时，每个副本共享同一个持久层，并且每个 `--reconcile-interval`（默认 2s）还会与其他节点对账其内存状态，以 `--node-id` 标识身份。各节点仍以内存为准：对账仅在后台进行，因此分布式限流/成本限制是有界超限的，而非全局严格，跨节点审批的陈旧程度最多为一个间隔。语义与容量规划指南：[`OPERATIONS.md`](OPERATIONS.md#多实例部署)。

**租户。** `local` 租户的策略来自 `--policy`。其他租户通过 [`vanzik tenant`](#vanzik-tenantv06) 在存储中注册，并通过 `/v1/t/<tenant>/...` 路由系列访问；每个租户都依据其**自己的**策略进行评估，审批、限流、成本累加器和审计相互隔离。没有注册策略的租户会通过 HTTP 被拒绝，返回 `404 {"error":"tenant not found"}`（参见 [`API.md`](API.md#url-系列旧版与租户感知v05)）；离线的 [`vanzik check --tenant-id`](#vanzik-check) 路径则返回合成的 DENY，其 `matched_rule="deny:tenant:not_found"`。

### 示例

```bash
# Local dev — localhost-only, dashboard on, a log line per policy reload.
vanzik server --policy configs/default.yaml --dashboard --watch

# After the one-line installer: the starter policy is found automatically.
vanzik server --dashboard

# Production behind a reverse proxy.
vanzik server \
  --policy /etc/vanzik/policy.yaml \
  --audit-log /var/lib/vanzik/audit.jsonl \
  --api-key "$VANZIK_API_KEY" \
  --base-url https://guardrails.example \
  --allowed-origin https://app.example \
  --tls-terminated-upstream \
  --session-cost-ttl 24h \
  --dashboard

# Multi-node (v1.0) — every replica points at the same PostgreSQL and
# carries its own --node-id (here: the pod name).
vanzik server \
  --policy /etc/vanzik/policy.yaml \
  --store-dsn "postgres://vanzik:$PGPASS@pg.internal:5432/vanzik" \
  --node-id "$POD_NAME" \
  --reconcile-interval 2s \
  --api-key "$VANZIK_API_KEY"
```

### 信号

`SIGINT`/`SIGTERM` → 正常关闭（在内部关闭超时时限内排空进行中的请求，关闭审计日志记录器和通知器）。

---

## `vanzik validate`

加载策略文件并报告规则数 / 作用域数。可将文件作为参数给出（`vanzik validate policy.yaml`），或使用 `--policy`；如果两者都没有，则验证服务器会加载的那个文件（参见[策略文件](#策略文件)）。在解析错误、加载时验证失败（例如文件系统路径中包含 `..`）或缺少必需字段（`version`、`name`）时以 `1` 退出。

非致命警告以 `WARN: …` 行的形式输出到 stderr，并且不会改变退出码，除非传入 `--strict`。这些警告包括：出现在多个配置块中的作用域（配置块会被合并）、与内置名称只差一两处编辑的作用域名称（`shel` → “did you mean `shell`?”）、单个 `*` 会跨越 `/` 的路径模式，以及带有 `paths` 但没有 `action` 的规则（其路径永远不会匹配，因此它什么也不允许或拒绝）：`WARN: policy: rules[0](filesystem).deny[0] has paths but no action, so its paths never match; add an action (read, write or delete) to the rule.` 位置会有所不同（`rules[i](<scope>).<list>[j]` 或 `agents.<id>.override[i](<scope>).<list>[j]`），任何作用域中的路径规则都会触发该警告。参见 [POLICY_REFERENCE § 加载时验证](POLICY_REFERENCE.md#加载时验证)。

| 标志 | 默认值 | 说明 |
|---|---|---|
| `--policy <path>` | 自动查找 | 要验证的策略文件。与作为参数给出相同；两者同时传入会报错。 |
| `--strict` | `false` | 如果策略加载时有任何警告，则以 `1` 退出。 |

```bash
vanzik validate configs/examples/trading-bot.yaml
# VALID: trading-bot-policy — 13 rules across 4 scopes

vanzik validate /tmp/broken.yaml
# INVALID: parsing policy YAML: yaml: unmarshal errors:
#   line 6: cannot unmarshal !!seq into string

vanzik validate /tmp/typo.yaml --strict
# WARN: policy: rules[1] scope "shel" is not a built-in scope — did you mean "shell"? …
# INVALID (--strict): my-policy loads, but with 1 warning(s)
```

在 CI 中使用：

```bash
for f in configs/default.yaml configs/examples/*.yaml; do
  vanzik validate --strict "$f" || exit 1
done
```

---

## `vanzik check`

针对本地策略文件运行单次策略检查（或从 stdin 读取一批），**无需经过 HTTP 服务器**。适用于 CI 流水线、pre-commit 钩子，以及希望对候选操作获得确定性裁决的一次性脚本。

### 概要

```
vanzik check [flags]
```

### 输入模式（互斥）

请求进入该子命令的方式由以下各项中的恰好一项决定。指定多项会返回退出码 `3`。

| 模式 | 方式 |
|---|---|
| 逐字段标志（默认） | `--scope`、`--command`、`--path`、`--domain`、`--url`、`--action`、`--agent-id`、`--session-id`、`--est-cost`、`--meta` |
| `--request '<json>'` | 在命令行上内联一个 JSON 对象 |
| `--stdin` | 从 stdin 读取一个 JSON 对象 |
| `--batch` | 从 stdin 读取 JSON Lines（每行一个请求） |
| `--watch <file>` | 跟踪一个 JSONL 文件（tail -f），并对每个追加的请求作出裁决：整个流只加载一次策略，编辑策略时会热重载。持续运行直到 SIGINT/SIGTERM，然后以汇总退出码退出 |

### 标志

| 标志 | 默认值 | 说明 |
|---|---|---|
| `--policy <path>` | 自动查找 | 评估所依据的策略 YAML。未给出时参见[策略文件](#策略文件)；什么也没找到 → 退出码 3。在启动时验证；缺失或格式错误 → 退出码 3。 |
| `--tenant-id <id>` | `local` | 租户标识符。离线的 `check` 命令只依据所提供的策略文件进行评估；未知租户会解析为合成的 `DENY`，其 `matched_rule="deny:tenant:not_found"`。 |
| `--request <json>` | *（空）* | 来自 JSON 字符串的单次检查。与 `--stdin`/`--batch` 互斥。 |
| `--stdin` | 关闭 | 从 stdin 读取单个 JSON 请求对象。 |
| `--batch` | 关闭 | 从 stdin 读取 JSONL（每行一个请求）。 |
| `--watch <file>` | *（空）* | 跟踪一个 JSONL 文件，并对每个追加的请求作出裁决。与 `--request`/`--stdin`/`--batch` 互斥。只处理以换行结尾的行（追加中途的残缺写入会被缓冲，直到完成）；格式错误的行会使其以退出码 3 中止。 |
| `--output <fmt>` | `text` | 输出格式：`text`（便于人阅读）或 `json`（每个请求一个 JSON 对象，与 `/v1/check` 响应的形态一致）。 |
| `--scope <name>` | *（空）* | 逐字段标志模式必需。`shell`、`filesystem`、`network`、`cost`、`data` 等。 |
| `--command <str>` | *（空）* | 要评估的 shell 命令（shell 作用域）。 |
| `--action <name>` | *（空）* | 操作名称（`read`、`write`、`delete`……），通常与 `--path` 搭配使用。 |
| `--path <p>` | *（空）* | 文件系统路径。 |
| `--domain <d>` | *（空）* | 网络域名。 |
| `--url <u>` | *（空）* | 请求 URL。 |
| `--agent-id <id>` | *（空）* | 智能体标识符（决定策略中按智能体的覆盖）。 |
| `--session-id <id>` | *（空）* | 会话标识符（成本累加器的键）。 |
| `--est-cost <f>` | `0` | 预估成本（cost 作用域）。 |
| `--meta <pairs>` | *（空）* | 以逗号分隔的 `k=v` 键值对（例如 `team=ml,prio=high`）。如果元数据包含逗号/引号，请改用 `--request '{"meta":{}}'`。 |

### 退出码

该子命令返回结构化的退出码，使 shell 流水线可以依据结果进行分支。

| 退出码 | 含义 |
|---|---|
| `0` | ALLOW：单次模式；或在批处理模式下所有条目均为 ALLOW。 |
| `1` | DENY：单次模式；或在批处理模式下有任何条目为 DENY。 |
| `2` | REQUIRE_APPROVAL：单次模式；或在批处理模式下有任何审批且没有拒绝。 |
| `3` | 错误：策略缺失/无效、JSON 格式错误、标志误用（包括意外的参数）、互斥模式同时使用。 |

批处理模式下的严重性优先级为 **error > deny > approval > allow**，与数值顺序无关：拒绝（`1`）高于审批（`2`）。

### 示例

```bash
# Per-field flag mode — the simplest form.
vanzik check --policy configs/default.yaml \
  --scope shell --command "rm -rf ./old_data" --agent-id my-bot

# Single check via inline JSON request.
vanzik check --policy configs/default.yaml \
  --request '{"scope":"shell","command":"ls","agent_id":"my-bot"}'

# Single check via stdin.
echo '{"scope":"shell","command":"ls","agent_id":"my-bot"}' | \
  vanzik check --policy configs/default.yaml --stdin

# Batch mode (JSONL via stdin).
cat <<EOF | vanzik check --policy configs/default.yaml --batch
{"scope":"shell","command":"ls","agent_id":"bot1"}
{"scope":"shell","command":"rm -rf /","agent_id":"bot1"}
{"scope":"network","domain":"api.openai.com","agent_id":"bot1"}
EOF

# Watch mode: follow a JSONL file and verdict requests as they are
# appended (one policy load for the whole stream; Ctrl-C to stop and
# get the aggregate exit code).
vanzik check --policy configs/default.yaml --watch actions.jsonl

# JSON output for downstream tooling.
vanzik check --policy configs/default.yaml \
  --request '{"scope":"shell","command":"ls"}' --output json
# {"schema_version":"v1","decision":"DENY","reason":"...","matched_rule":"..."}
```

### CI 关卡示例

如果有任何部署命令会被拒绝，则使流水线失败：

```bash
# deploy_actions.jsonl contains one ActionRequest per line.
if ! vanzik check --policy ci-policy.yaml --batch --output json \
       < deploy_actions.jsonl > /tmp/check_out.jsonl; then
  echo "Policy violation in deploy plan; see /tmp/check_out.jsonl"
  exit 1
fi
```

### 行为说明

- 没有 `--watch` 时，该子命令是**一次性**的，不会热重载策略。每次调用都会重新加载策略，因此对每个操作重复调用 `check` 的流水线每次都要付出加载成本；`--watch <jsonl-file>` 则会让请求流经单次加载的策略。
- 解码器会拒绝未知的 JSON 字段。诸如 `"actions":"read"`（而不是 `"action":"read"`）之类的拼写错误会返回退出码 `3`，因此不可能对格式错误的请求静默执行默认拒绝。
- cost 作用域的评估**会**在进程的生命周期内将会话成本预留到内存累加器中，但累加器会在退出时丢弃。连续两次 `vanzik check` 调用看不到彼此的预留；那是服务器功能，而不是 CLI 功能。

---

## `vanzik test`

用测试用例运行策略，并报告哪些通过。每个用例是一个操作以及策略必须对其给出的裁决。请在 CI 中使用它，使允许或阻止了错误内容的策略更改导致构建失败。无需服务器。

### 概要

```
vanzik test [flags] <fixture.yaml | folder>...
```

给出夹具文件、目录，或两者兼有。会在目录中查找 `*_test.yaml` 和 `*_test.yml` 文件；不会搜索其子目录。每个文件包含一个 YAML 文档：`---` 之后的第二个文档属于加载错误，而不会被跳过。

### 夹具文件

```yaml
policy: ../default.yaml          # optional; relative to this file's folder
tenant: ""                       # optional; see below
tests:
  - name: plain ls is allowed
    request: {scope: shell, command: "ls -la", agent_id: dev}
    expect: ALLOW                    # ALLOW, DENY or REQUIRE_APPROVAL
    expect_rule: "allow:shell:ls *"  # optional: the exact rule
    expect_reason_contains: "shell"  # optional
  - name: deploy once the tests ran
    prior: [{scope: shell, command: "make test", agent_id: dev}]
    request: {scope: shell, command: "make deploy", agent_id: dev}
    expect: ALLOW
  - name: Claude Code sudo needs approval
    hook: claude-code                # instead of request:
    input: {tool_name: Bash, tool_input: {command: "sudo ls"}}
    expect: REQUIRE_APPROVAL
```

| 键 | 含义 |
|---|---|
| `policy` | 用于此文件中每个用例的策略文件，相对于夹具所在目录。如果没有：使用 `--policy`，否则使用服务器会加载的文件（参见[策略文件](#策略文件)）。 |
| `tenant` | 检查时使用的租户身份。默认 `local`。夹具的策略会提供给该租户，因此其用例会按该租户所得到的方式测试该策略（历史和成本按租户保存）。 |
| `tests[].name` | 必需，且在文件内唯一。`--run` 与其匹配。 |
| `tests[].request` | 操作，使用 `/v1/check` 请求字段：`scope`（必需）、`action`、`command`、`path`、`domain`、`url`、`agent_id`、`session_id`、`est_cost`、`meta`。给出此项，或给出 `hook` 和 `input`。 |
| `tests[].hook` | 代替 `request`：`input` 所属的编程智能体，为 `claude-code`、`cursor`、`gemini-cli`、`codex` 之一。需要 `input`。 |
| `tests[].input` | 该智能体发送给 [`vanzik hook`](CODING_AGENTS.md) 的工具调用，以 YAML 书写。它由该智能体自身的钩子代码原样读取；Cursor 的输入需要其 `hook_event_name`。当它变成多项检查时（Codex 补丁，每个文件一项），以最严格的裁决为准。参见 [POLICY_REFERENCE § 测试编程智能体的工具调用](POLICY_REFERENCE.md#测试编程智能体的工具调用)。 |
| `tests[].expect` | 必需。`ALLOW`、`DENY` 或 `REQUIRE_APPROVAL`。 |
| `tests[].expect_rule` | 可选。裁决必须具有的确切 `matched_rule`，例如 `allow:shell:ls *`。它按书写内容比较：其中的 `*` 是规则名称的一部分，不是通配符，因此用例不会因另一条更宽泛的规则而通过。默认拒绝没有规则，请改为检查其理由。 |
| `tests[].expect_reason_contains` | 可选。裁决理由中必须包含的文本。 |
| `tests[].prior` | 可选。在检查之前记录为刚刚被允许的操作，用于 [`require_prior`](POLICY_REFERENCE.md#条件) 条件。字段与 `request` 相同；每项都需要 `scope` 以及 `action` 或 `command`。 |

未知的键在每一层都会报错，因此拼写错误的 `expect_rul:` 会使加载失败，而不会让一个什么也不检查的用例通过。

### 标志

| 标志 | 默认值 | 说明 |
|---|---|---|
| `--policy <path>` | 自动查找 | 用于没有 `policy:` 行的夹具的策略。夹具自身的 `policy:` 优先。 |
| `--strict` | `false` | 将策略加载警告视为加载失败（退出码 `3`），与 `validate --strict` 相同。没有它时，警告会以 `WARN:` 行的形式打印到 stderr。 |
| `--run <regexp>` | *（全部）* | 只运行名称与此 Go 正则表达式匹配的用例。 |
| `--output <fmt>` | `text` | `text`、`json`（一个包含 `passed`、`failed` 和每个用例的文档），或 `junit`（JUnit XML，每个夹具文件一个 `<testsuite>`，供 CI 测试报告查看器使用）。钩子用例的结果会指明其钩子：在 JSON 中为 `"hook"`，在 JUnit `<testcase>` 上为 `hook` 属性。 |

### 退出码

| 退出码 | 含义 |
|---|---|
| `0` | 所有用例均通过。 |
| `1` | 有用例失败，或 `--run` 没有匹配任何用例。 |
| `2` | 命令行错误：未给出夹具、未知标志、错误的 `--output` 或 `--run`。 |
| `3` | 夹具或策略无法加载（文件缺失、未知的键、无效的策略、使用 `--strict` 时出现警告）。不会运行任何用例。 |

### 示例

```bash
vanzik test configs/tests
# configs/tests/default_test.yaml (policy configs/default.yaml)
#   PASS  plain ls is allowed
#   ...
# PASS: 162 case(s) passed

vanzik test --run 'claude-code' configs/tests

# A failed case shows what was expected and what the policy said.
#   FAIL  deploy once the tests ran
#         want ALLOW, got DENY
#         rule:   (none: no rule matched)
#         reason: "No matching allow rule (default deny)"
# FAIL: 1 of 2 case(s) failed

vanzik test --output junit configs/tests > policy-tests.xml
```

### 行为说明

- 每个用例都在同一份已加载策略之上的全新引擎中运行。在一个用例中为某个 `session_id` 预留的成本不会计入下一个用例，并且用例除自身的 `prior:` 条目外看不到任何历史。
- 不检查限流：服务器在策略引擎之前应用限流，而 `test` 只运行引擎。`check` 也是如此。
- 此处的 `REQUIRE_APPROVAL` 没有 `approval_id`，因为没有审批队列。
- 如果钩子用例的输入是钩子不检查的（其他工具或事件）或无法读取的，用例会失败并给出原因，因为它什么也测试不了。它所变成的每项检查都在全新的引擎上运行，并带有该用例的 `prior:` 条目。
- 本仓库中各策略的测试用例位于 `configs/tests/`，由 CI 运行。参见 [POLICY_REFERENCE § 测试策略](POLICY_REFERENCE.md#测试策略)。

---

## `vanzik approve <id>` / `vanzik deny <id>`

POST 到 `/v1/approve/{id}` 或 `/v1/deny/{id}`。供人工或脚本处理 `REQUIRE_APPROVAL` 决策。

| 标志 | 默认值 | 说明 |
|---|---|---|
| `--url <url>` | `$VANZIK_URL`，否则 `http://localhost:8080` | 服务器 URL。必须包含 scheme（`http://` 或 `https://`）。 |
| `--guard-url <url>` | | 与 `--url` 相同（MCP 网关和 LLM 代理使用的名称）。 |
| `--api-key <key>` | `$VANZIK_API_KEY` | Bearer 令牌。如果服务器以 `--api-key` 启动，则为必需。 |

```bash
vanzik approve ap_1a2b3c4d5e6f7890abcdef1234567890
# Approved ap_1a2b3c4d5e6f7890abcdef1234567890

VANZIK_API_KEY=$KEY vanzik deny ap_deadbeef… --url https://guardrails.example
# Denied ap_deadbeef…
```

当服务器不可达或以错误应答时以 `1` 退出，每种情况都会给出说明该怎么做的消息：`Cannot connect to Vanzik at … (connection refused). Is 'vanzik server' running there?`、`the server requires an API key (HTTP 401)`、`no pending approval ap_… (…)`、`ap_… was already approved`。缺少或多余参数时以 `2` 退出。审批 ID 的形式为 `ap_<32hex>`，由 `/v1/check` 返回。

---

## `vanzik status`

便于人阅读的健康状态 + 待处理列表速览。先访问 `/health`（无需身份验证），再访问 `/api/pending`（需要身份验证）。

| 标志 | 默认值 | 说明 |
|---|---|---|
| `--url <url>` | `$VANZIK_URL`，否则 `http://localhost:8080` | 服务器 URL。 |
| `--guard-url <url>` | | 与 `--url` 相同。 |
| `--api-key <key>` | `$VANZIK_API_KEY` | Bearer 令牌。 |

```bash
vanzik status
# Vanzik server: OK (http://localhost:8080)
# Pending approvals: 2
#   [ap_123…] scope=shell action="rm -rf ./old_data" agent=researcher-01
#   [ap_456…] scope=cost  action=""                   agent=trading-bot
```

如果服务器在没有 `--api-key` 的情况下运行，则无需身份验证即可看到待处理审批。如果在服务器上设置了 `--api-key` 而在此处没有设置，待处理列表会显示 “unauthorized”。只有当服务器以 `--dashboard` 运行时才有 `/api/pending`；否则该行显示 `Pending approvals: unavailable (the server was started without --dashboard)`。只有在服务器不可达时退出码才为 `1`。

---

## `vanzik audit`

查询 `/v1/audit` 以获取近期决策。所有过滤条件都是可选的，并以 AND 组合。

| 标志 | 默认值 | 说明 |
|---|---|---|
| `--url <url>` | `$VANZIK_URL`，否则 `http://localhost:8080` | 服务器 URL。 |
| `--guard-url <url>` | | 与 `--url` 相同。 |
| `--agent <id>` | *（无）* | 按精确的 `agent_id` 过滤。 |
| `--decision <D>` | *（无）* | `ALLOW`、`DENY` 或 `REQUIRE_APPROVAL`。 |
| `--scope <name>` | *（无）* | `shell`、`filesystem`、`network`、`browser`、`cost`、`data`、`mcp_tool`。 |
| `--transport <name>` | *（无）* | 按审计 `transport` 标签过滤：`sdk`、`mcp_gateway`、`llm_api_proxy`，或编程智能体钩子的 `claude_code`、`cursor`、`gemini_cli`、`codex_cli`。没有 transport 标签的条目按 `sdk` 计：`transport=sdk` 会匹配它们，其他任何值都会将其排除。 |
| `--session <id>` | *（无）* | 按精确的 `session_id` 过滤。 |
| `--parent-session <id>` | *（无）* | 仅限由此会话启动的会话的调用（其请求将它指明为 `parent_session_id` 的条目）。 |
| `--since <time>` | *（无）* | 此时间及之后的条目。时长表示从现在往回计算（`2h`、`30m`、`90s`）；否则为 RFC 3339 时间（`2026-10-14T09:00:00Z`）。 |
| `--until <time>` | *（无）* | 此时间之前的条目（不含）。形式与 `--since` 相同。不属于任一形式的值属于用法错误（退出码 2）。 |
| `--limit <int>` | `50` | 最大条目数。服务器会静默截取到所配置的上限（默认 1000）。 |
| `--order <desc\|asc>` | `desc` | `desc` 先显示最新的条目；`asc` 先显示最旧的条目。 |
| `--api-key <key>` | `$VANZIK_API_KEY` | Bearer 令牌。 |

早于 1.4 的服务器会忽略 `--since`、`--until` 和 `--parent-session` 背后的参数，并返回所有条目。因此，当设置了其中某个标志时，CLI 会先询问服务器是否读取这些参数（发送一个 `since` 不是时间的 `/v1/audit` 请求：会读取它的服务器应答 `400`，较旧的服务器应答 `200`），如果不读取则以 1 退出。采用询问而不是比较版本号的方式，也适用于开发构建。

```bash
vanzik audit --session sess-42 --since 2h --order asc
vanzik audit --decision DENY --scope shell --limit 20
# Showing 20 audit entries:
#
#   2026-04-19T12:03:44Z  DENY                transport=sdk           scope=shell         agent=researcher-01    dd if=/dev/zero of=/dev/sda
#     reason: Raw disk operations are blocked
#   ...
```

CLI 直接使用 `/v1/audit?limit=N`；HTTP API 支持分页（`?offset=`），但尚未作为 CLI 标志提供；如需分页导出，请使用 `curl`，或使用 `--since` 和 `--until` 按时间翻页。要查看分组后的会话及其父会话和子会话，请使用仪表盘的会话视图或 [`GET /v1/sessions`](API.md#get-v1sessions--租户感知镜像)。

## `vanzik audit verify`

检查已封存的审计日志（`server --audit-seal`）是否被篡改。它只读取文件，因此无需运行服务器，也可以对副本使用。它会找到活动文件，沿 `_meta.rotated_from` 回溯已轮转的归档（gzip 或未压缩），并从最旧到最新进行检查：每个条目的哈希、条目之间的 `seq` 和 `prev_hash` 链接，以及每个文件与其前一个文件之间的链接。

```
vanzik audit verify [--audit-log <path>] [--key-file <file> ...] [--anchor <seq>:<hash> ...] [--output text|json]
```

| 标志 | 默认值 | 说明 |
|---|---|---|
| `--audit-log <path>` | `audit.jsonl` | 活动审计日志（服务器的 `--audit-log`）。 |
| `--key-file <file>` | *（无）* | HMAC 密钥（服务器的 `--audit-seal-key-file`）。对于用多个密钥封存的日志，请重复使用此标志。用密钥封存的日志需要它。 |
| `--anchor <seq>:<hash>` | *（无）* | 要检查的已发布锚点（来自 `audit anchor` 日志行或 `GET /v1/audit/head`）。可重复。 |
| `--output <text\|json>` | `text` | `json` 以 JSON 形式打印报告。 |

报告会列出：文件；已封存的 `seq` 范围；在更旧的文件已被清理时链从哪里开始；封存开始之前写入了多少条目（不受保护）；第一个损坏的 `file:line` 及其损坏情况（哈希不匹配、seq 缺口、prev_hash 不匹配、分段链接损坏、行不完整）；以及每个锚点的状态：匹配、不匹配、缺失（日志在其之前就已结束：有条目被移除），或无法检查（其 `seq` 位于已清理的部分）。

```bash
vanzik audit verify --audit-log /var/lib/vanzik/audit.jsonl \
  --key-file /var/lib/vanzik/audit-seal.key --anchor 1200:3f9a…
# Audit log: /var/lib/vanzik/audit.jsonl
# Files:     3, oldest first
#   audit.jsonl.20261012T080000Z.gz
#   audit.jsonl.20261013T020000Z.gz
#   audit.jsonl
# Sealed:    1312 entries, seq 801 to 2112
# Seal:      hmac-sha256 key 3eb1bd439947eb76
# The chain starts at seq 801 (older files were pruned).
# Anchor 1200:3f9a…: matches
# OK: the chain is intact.
```

退出状态：`0` 链完好；`1` 链已损坏，或没有任何条目被封存（`NOT SEALED`：日志中有条目，但没有一个处于封存之下，因此未验证任何内容；使用 `--key-file` 时这属于损坏），或锚点不匹配；`2` 命令行错误（另外：日志用密钥封存但未给出 `--key-file`）；`3` 有文件无法读取。通过 `verify` 能证明什么、不能证明什么：[OPERATIONS § 封存与锚定](OPERATIONS.md#封存与锚定)。

---

## `vanzik report`

为某一时段生成合规证据报告：按决策、作用域、transport、租户和智能体划分的决策；最常触发的 deny 和 `require_approval` 规则；记录在案的审批；出现过的智能体和会话；审计日志是否已封存且完好；安全态势检查；以及与 SOC 2 标准的映射。它是审计的支持性证据，而不是认证。报告包含的内容、其 JSON 形态及其局限：[`COMPLIANCE.md`](COMPLIANCE.md)。

```
vanzik report [--since <time>] [--until <time>]
                  [--audit-log <path> [--key-file <file> ...] | --url <url> [--api-key <key>] [--tenant-id <id>]]
                  [--policy <file>] [--output md|json|html] [--out-file <file>]
```

| 标志 | 默认值 | 说明 |
|---|---|---|
| `--since <time>` | `--until` 之前 24h | 时段的起点（含）。 |
| `--until <time>` | 现在 | 时段的终点（不含）。 |
| `--audit-log <path>` | `audit.jsonl` | 活动审计日志。其已轮转的归档（gzip 或未压缩）也会读取。 |
| `--key-file <file>` | *（无）* | HMAC 封存密钥，传递给审计验证检查。可重复。 |
| `--url <url>` | *（无）* | 从此服务器而不是从文件读取审计日志。`--guard-url` 与之相同。`VANZIK_URL` 不会切换到服务器模式。 |
| `--api-key <key>` | `$VANZIK_API_KEY`，然后是 `setup` 保存的密钥 | 用于 `--url` 的 Bearer 令牌。 |
| `--tenant-id <id>` | `local` | 使用 `--url` 时要报告的租户（使用 `/v1/t/<id>/audit`）。 |
| `--policy <file>` | 见下文 | 在报告中连同其 SHA-256 一起指明的策略文件。 |
| `--output <md\|json\|html>` | `md` | Markdown、JSON（稳定的形态）或一个自包含的 HTML 页面。 |
| `--out-file <file>` | stdout | 将报告写入此文件（模式 `0600`），并打印一行说明写入位置。 |

时间可以是 RFC 3339（`2026-10-01T09:00:00Z`）、日期（`2026-10-01`，UTC 午夜），或往回计算的时长（`90m`、`24h`、`7d`、`1d12h`；`d` 为 24 小时）。`--until` 为时长时从现在往回计算；`--since` 为时长时从 `--until` 往回计算。

读取文件时（默认），报告会运行与 `audit verify` 相同的检查，然后读取其遍历过的文件中的每个条目。使用 `--url` 时，它按时间从最旧开始对 `GET /v1/audit` 翻页（`since` 逐页前移），并自行丢弃时段之外的任何条目，因此早于 `since` 和 `until` 的服务器仍能给出正确的报告。它会在前后各从 `GET /v1/audit/head` 读取一次封存链头，但不验证该链。使用文件后端的服务器只从其活动文件应答，因此不包含已轮转的归档，并且在报告读取期间被轮转出去的条目会丢失；对于已封存的服务器，报告会说明这一点。要包含归档，请针对文件运行报告。`--url` 不得包含用户名或密码；请用 `--api-key` 提供密钥。

没有 `--policy` 时，针对文件的报告会指明 `server` 会加载的策略（[策略文件](#策略文件)）；使用 `--url` 时，只有 `--policy` 才会指明策略。

```bash
vanzik report --since 2026-09-01 --until 2026-10-01 \
  --audit-log /var/lib/vanzik/audit.jsonl \
  --key-file /var/lib/vanzik/audit-seal.key \
  --output html --out-file september.html
# Report written to september.html (audit entries in the period: 48211; audit log: intact).
```

退出状态：`0` 报告已写入；`1` 报告已写入，但审计日志验证失败；`2` 命令行错误；`3` 日志、某个密钥文件、策略文件或服务器无法读取。日志用密钥封存而没有 `--key-file`，在这里不是错误：报告会检查除哈希之外的一切（封存之后的每个条目都已封存、`seq` 没有缺口、每个 `prev_hash` 都能衔接），并说明未检查哈希。

---

## `vanzik tenant`（v0.6）

管理持久存储中各租户的策略。直接对存储数据库进行操作。服务器无需处于运行状态（SQLite WAL 允许并发写入方）。正在运行的服务器会在下一次查找时看到新租户（如果该租户 ID 在注册之前曾被查询过，则在 `--tenant-policy-refresh-interval` 之内）；替换和移除会在 `--tenant-policy-refresh-interval`（默认 30s）内到达服务器。需要持久化（存储）；这些命令直接打开它。

```
vanzik tenant put <tenant-id> --policy <file.yaml> [--store-dsn <dsn>] [--data-dir <dir>]
vanzik tenant list                                 [--store-dsn <dsn>] [--data-dir <dir>]
vanzik tenant rm  <tenant-id>                      [--store-dsn <dsn>] [--data-dir <dir>]
```

| 子命令 | 说明 |
|---|---|
| `put <id> --policy <f>` | 验证 `<f>`（与 `validate` 的检查相同），并将其注册为租户 `<id>` 的策略。再次运行会替换它。格式错误的策略会被拒绝，绝不会存储。租户 ID 可以放在标志之前或之后。 |
| `list` | 列出每个已注册的租户 ID（`local` 租户由 `--policy` 提供，而不是来自存储，因此不会列出）。 |
| `rm <id>` | 移除租户的策略。报告是否存在相应的行。 |

`--store-dsn` / `--data-dir` 解析数据库的方式与 [`server`](#vanzik-server) 完全相同（DSN 为空 ⇒ `<data-dir>/vanzik.db`）。

```bash
# Register a tenant, then check it via its tenant-aware route.
vanzik tenant put acme --policy acme-policy.yaml
vanzik tenant list
#   Registered tenants (1):
#     acme
curl -s -X POST localhost:8080/v1/t/acme/check \
  -H 'Content-Type: application/json' \
  -d '{"scope":"shell","command":"deploy app"}'
# → evaluated against acme's policy, independently of the local tenant
```

> 在服务器运行期间添加的租户，会在其首个 `/v1/t/<id>/...` 请求时延迟加载（一次存储读取，然后缓存）。启动时已存在的租户会预先加载。

---

## `vanzik migrate`

运行已注册的磁盘审计 schema 迁移。每个迁移都有一个 `Detect()` 步骤，只有当磁盘上的格式匹配时才会运行。schema 历史参见 [`FILE_FORMATS.md`](FILE_FORMATS.md)。

| 标志 | 默认值 | 说明 |
|---|---|---|
| `--audit-log <path>` | `audit.jsonl` | 要就地迁移的审计日志。 |
| `--checkpoint <path>` | `<audit-log>.replay-checkpoint` | `vanzik server` 在启动时读取和写入的重放检查点。 |
| `--backup-dir <path>` | `<audit-dir>` | 回滚副本的写入位置。 |
| `--dry-run` | 关闭 | 记录打算执行的操作而不写入。 |
| `--list` | 关闭 | 打印已注册的迁移并退出。 |
| `--id <name>` | *（无）* | 只运行指定名称的迁移，即使 `Detect()` 返回 false（运维人员覆盖）。 |
| `--reset-checkpoint` | 关闭 | 先删除重放检查点（强制在下次服务器启动时完整重放）。删除了文件时打印 `checkpoint removed (<path>)`，否则打印 `no checkpoint found at <path>`；对于原本不存在的文件，它绝不会报告成功。 |

```bash
vanzik migrate --list
vanzik migrate --dry-run
vanzik migrate --audit-log /var/lib/vanzik/audit.jsonl
```

启动迁移会在 `vanzik server` 内部、审计日志记录器打开之前自动运行；`migrate` 子命令用于由运维人员主导的带外运行。

### `vanzik migrate --from-agentguard`

将此用户的 AgentGuard 1.x 安装迁移到 Vanzik。它不接受其他标志。它依次执行以下操作：停止并移除 AgentGuard 的登录服务（如果做不到，则不更改任何内容）；通过重命名将 `~/.config/agentguard` 和数据目录移到 Vanzik 的位置（文件内容不变）；在旧配置目录的位置留下一个链接；更新 `setup.json` 中的路径；将 `agentguard.db` 重命名为 `vanzik.db`；将 AgentGuard 写入的 Claude Code、Cursor、Gemini CLI 和 Codex 钩子条目指向 `vanzik`（将每个旧文件保留为 `.vanzik-backup`）；然后重新设置服务器在登录时启动。最后它会列出仍需完成的事项。再次运行时，它不会找到任何需要迁移的内容。

安装程序会在安装之后运行它，`vanzik setup` 会在其菜单之前运行它。以 root 身份运行时，它不更改任何内容：只会列出需要手动迁移的系统级安装。退出码：0 已迁移或没有可迁移的内容；1 某个步骤失败（摘要会说明是哪一步以及该怎么做）；2 用法错误。参见 [`MIGRATION.md`](MIGRATION.md#v1x-到-v20)。

```bash
vanzik migrate --from-agentguard
```

---

## `vanzik version`

`vanzik --version`（或 `-version`）是同一个命令，与 MCP 网关和 LLM 代理的标志一致。

```bash
vanzik version
# vanzik 2.1.1 (abc1234)
```

版本号来自源代码；括号中的部分标识构建：

| 构建方式 | 显示内容 |
|---|---|
| `make build`（`-ldflags "-X main.commit=…"`） | git 短哈希，例如 `abc1234` |
| `go install …/cmd/vanzik@vX.Y.Z` 或 `@latest` | `module vX.Y.Z`（来自 Go 构建信息） |
| 在 git 检出目录中执行 `go build` | VCS 短修订号，如果工作树有本地更改则带有 `-dirty` |
| `make docker`（`--build-arg COMMIT=…`） | git 短哈希 |
| 既没有 ldflags 也没有 VCS 信息的任何构建 | `dev` |

### 启动时的更新提示（v0.5.1+）

除 `server`、`help` 和 `hook` 之外的每个子命令（即 `setup`、`validate`、`check`、`test`、`tenant`、`status`、`approve`、`deny`、`audit`、`migrate`、`report` 和 `version`）都会在启动时针对 GitHub Releases API 发起一次尽力而为的异步检查（800 ms 等待预算，1.5 s HTTP 超时）。如果存在更新的版本，会在子命令输出之前向 stderr 输出一行；否则保持静默。

```
Notice: Vanzik v<latest> is available (you have v<current>). Update: vanzik setup — what's new: https://github.com/lictorate/vanzik/releases/latest
```

其中给出的命令取决于此副本的安装方式：

| 安装方式 | 提示中的更新命令 |
|---|---|
| 单行安装程序或发布归档 | `vanzik setup`（选择 Update）；重新运行安装程序同样有效 |
| `go install …@vX.Y.Z` / `@latest` | `go install lictorate.com/vanzik/v2/cmd/vanzik@latest` |
| 容器镜像（它设置了 `VANZIK_DISTRIBUTION=container`） | `docker pull ghcr.io/lictorate/vanzik:latest`，然后重新创建容器 |

两者都会替换二进制文件并保留你的策略，并说明是更新还是降级（附带警告）。参见 [`SETUP.md`](SETUP.md#更新)。

`server` 从不执行该检查（`serve` 是同一个命令，也不执行）：执行服务器不会打开运维人员未配置的任何出站连接（参见 [`THREAT_MODEL.md`](THREAT_MODEL.md#出站连接)）。开发构建也会跳过该检查，即版本字符串包含 `dev`，或没有 `-ldflags` 提交信息（`commit=dev`）*并且* Go 构建信息中没有带标签的发布版本，例如在未打标签或已修改的检出目录中执行 `go build`。`go install …@vX.Y.Z` 和 `@latest` 构建会记录发布标签，因此会进行检查。当 `VANZIK_NO_UPDATE_CHECK` 设置为 `0` 以外的任何值，或 HTTP 请求失败时，也会跳过。对于 `vanzik help` 或输错的命令同样不会运行；`vanzik hook` 也不会，因为它在编程智能体的每个工具调用之前运行，必须在毫秒级内应答。它绝不涉及 stdout，也绝不影响退出码。只有 `vanzik` 二进制文件有该检查；MCP 网关和 LLM 代理没有。

---

## 环境变量

| 变量 | 使用者 | 默认值 |
|---|---|---|
| `VANZIK_API_KEY` | `server`、`approve`、`deny`、`status`、`audit`、`report --url`（未设置 `--api-key` 时）；MCP 网关和 LLM 代理；各 SDK | 空 |
| `VANZIK_URL` | `approve`、`deny`、`status`、`audit`（未设置 `--url` 时）；MCP 网关和 LLM 代理（未设置 `--guard-url` 时）；各 SDK | `http://localhost:8080`（CLI、SDK），`http://127.0.0.1:8080`（网关、代理） |
| `VANZIK_POLICY` | `server`、`validate`、`check`、`test`（未设置 `--policy` 时），参见[策略文件](#策略文件) | 未设置 |
| `VANZIK_NO_UPDATE_CHECK` | 除 `server`、`help` 和 `hook`（它们从不检查）之外的每个子命令；设置为 `0` 以外的任何值时，禁用启动时的 GitHub Releases 检查 | 未设置 |
| `VANZIK_TENANT_ID` | 仅限 SDK；`local` 以外的值会将调用路由到 `/v1/t/<tenant>/…` | 未设置 |
| `VANZIK_DISTRIBUTION` | 更新提示；容器镜像将其设置为 `container` | 未设置 |

标志始终优先于其环境变量。这些变量在 AgentGuard 1.x 中的名称（`AGENTGUARD_*`）从不读取：如果某个命令本应回退到其中一个已设置的变量，而对应的 `VANZIK_*` 名称未设置，该命令会退出并指明新名称（参见 [`MIGRATION.md`](MIGRATION.md#v1x-到-v20)）。`vanzik hook` 是例外；它仍会运行，并在无法检查调用时指明该变量。完全没有给出密钥时，`approve`、`deny`、`status`、`audit`、`report --url`、MCP 网关和 LLM 代理会使用 [`vanzik setup`](#vanzik-setup) 保存的密钥（`~/.config/vanzik/api-key`、`%APPDATA%\vanzik\api-key`）。服务器绝不会自行读取该文件（密钥会改变它所监听的网络接口），只会通过 `--api-key-file` 读取。

安装程序读取 `VANZIK_VERSION`、`VANZIK_INSTALL_DIR`、`VANZIK_DOWNLOAD_URL`、`VANZIK_NO_MODIFY_PATH`、`VANZIK_UNINSTALL` 和 `VANZIK_PURGE`（[`SETUP.md`](SETUP.md#1-安装)）；`vanzik setup` 的 Update 也读取 `VANZIK_VERSION` 和 `VANZIK_DOWNLOAD_URL`。

---

## 相关文档

- [`docs/SETUP.md`](SETUP.md)：在 10 分钟内让服务器运行起来。
- [`docs/DEPLOYMENT.md`](DEPLOYMENT.md)：反向代理、TLS、CORS、绑定行为。
- [`docs/API.md`](API.md)：CLI 调用的 HTTP 接口。
- [`docs/POLICY_REFERENCE.md`](POLICY_REFERENCE.md)：`validate` 检查的内容。
- [`docs/MCP_GATEWAY.md`](MCP_GATEWAY.md)：`vanzik-mcp-gateway` 二进制文件的标志和配置。
- [`docs/LLM_API_PROXY.md`](LLM_API_PROXY.md)：`vanzik-llm-proxy` 二进制文件的标志和配置。
