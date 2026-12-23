# 策略参考

[English](../POLICY_REFERENCE.md) | **简体中文**

Vanzik 策略 YAML 格式的权威参考。

事实来源：`pkg/policy/engine.go`（类型）和 `pkg/policy/engine.go:Engine.Check`（评估）。此处的示例都是 Go YAML 解码器所接受的形态；未知的键会被静默忽略。

---

## 目录

- [顶层文档](#顶层文档)
- [规则集与作用域](#规则集与作用域)
- [规则字段](#规则字段)
- [条件](#条件)
- [限流](#限流)
- [成本护栏](#成本护栏)
- [data 作用域](#data-作用域)
- [MCP 工具作用域（`mcp_tool`）](#mcp_tool-作用域)
- [`tool_scope_map`](#tool_scope_map)
- [LLM API 代理工具作用域映射](#llm-api-代理工具作用域映射)
- [按智能体覆盖](#按智能体覆盖)
- [通知](#通知)
- [代理可调参数](#代理可调参数)
- [评估顺序](#评估顺序)
- [复合 shell 命令](#复合-shell-命令)
- [模式匹配语义（必读）](#模式匹配语义必读)
- [加载时验证](#加载时验证)
- [测试策略](#测试策略)

---

## 顶层文档

```yaml
version: "1"                       # required — free-form string
name: "development-sandbox"        # required — shown in logs
description: "…"                   # optional

rules: [...]                       # optional — array of RuleSets, see below
agents: {...}                      # optional — per-agent overrides
notifications: {...}               # optional — Slack / webhook / console targets
proxy: {...}                       # optional — server-side tunables
```

`version` 和 `name` 都是必需的。缺少时，加载会返回 `policy missing required '<field>' field`。

---

## 规则集与作用域

`RuleSet` 将共用同一作用域的规则归为一组。作用域是自由字符串：Vanzik 对其中几个提供专门处理，其他的一律按通用方式对待。

```yaml
rules:
  - scope: shell
    allow: [...]
    deny: [...]
    require_approval: [...]
    rate_limit: { max_requests: 30, window: "1m" }
    limits: { max_per_action: "$1.00", ... }   # only meaningful for scope: cost
```

| 作用域 | 专门处理 | 每条规则的典型字段 |
|---|---|---|
| `shell` | 含有 shell 语法的命令会逐条命令检查，参见[复合 shell 命令](#复合-shell-命令) | `pattern`，可选的 `conditions` |
| `filesystem` | 在加载时 + 请求时防护 `..` 路径穿越 | `action`、`paths` |
| `network` | 无 | `domain` 或 `pattern` |
| `browser` | 无 | `domain` |
| `cost` | 专用的 `checkCost` 评估器；`limits` 配置块 | 没有规则字段，完全由 `limits` 和请求中的 `est_cost` 驱动 |
| `data` | 无（通用） | `pattern`、`action`（`form_input`）、`domain`，参见 [data 作用域](#data-作用域) |
| `mcp_tool` | 无（通用） | 与 `<namespace>:<tool>` 匹配的 `pattern`，参见 [mcp_tool 作用域](#mcp_tool-作用域) |
| *任何其他字符串* | 无 | 通用；`pattern`/`action`/`domain` 都仍然有效。自定义作用域适用于发送完全相同作用域字符串的请求。与内置名称只差一两处编辑的名称会在加载时被标记为可能的拼写错误 |

**每个作用域一个规则集。** 如果某个作用域出现在 `rules:`（或某个智能体的 `override:`）的多个配置块中，这些配置块会在加载时按文件顺序合并：它们的 `deny`、`require_approval` 和 `allow` 规则会组合在一起，因此 deny → require_approval → allow 的优先级对它们整体成立。`vanzik validate` 会为每次合并打印一行 `WARN`。如果在多个被合并的配置块中都设置了 `rate_limit` 或 `limits`，则它们必须完全相同，否则策略会被拒绝。

### 作用域字段参考

- `scope`（**必需**）：作用域字符串。必须与传入的 `POST /v1/check` 请求中的 `scope` 字段匹配，该 RuleSet 才适用。
- `allow` / `deny` / `require_approval`：`Rule` 数组。
- `rate_limit`：可选的 `{max_requests, window}`。在规则评估之前应用；超出桶容量时返回合成的 `DENY`，其 `matched_rule = "deny:ratelimit:<scope>"`。
- `limits`：可选的 `{max_per_action, max_per_session, alert_threshold}`。仅当 `scope: cost` 时才会解释。

---

## 规则字段

所有字段都是可选的；你可以组合它们来描述要匹配的内容。

| 字段 | 类型 | 含义 |
|---|---|---|
| `action` | string | 与 `ActionRequest.Action` 精确匹配（例如 `"read"`、`"write"`、`"delete"`）。 |
| `pattern` | string | 仅与 `ActionRequest.Command` 进行 glob 匹配。`pattern` 从不匹配 URL；URL 请使用 `domain`。参见[模式语义](#模式匹配语义必读)。 |
| `paths` | string 数组 | 与 `ActionRequest.Path` 匹配的一个或多个 glob 模式。每个路径**以及** `req.Path` 都会先经过 `filepath.Clean + ToSlash` 处理。只有当规则的 `action` 等于请求的 action 时才会比较路径，因此带有 `paths` 的规则还必须设置 `action`；没有它，其路径永远不会匹配（策略加载时会给出警告，参见[加载时验证](#加载时验证)）。 |
| `domain` | string | 与 `ActionRequest.Domain`（如果 `Domain` 为空，则为 `ActionRequest.URL` 的主机）进行 glob 匹配。 |
| `message` | string | 在 `CheckResult.Reason` 中返回并显示在仪表盘上的、供人阅读的理由。默认为通用字符串。 |
| `conditions` | `[]Condition` | 上下文约束。参见[条件](#条件)。必须满足列出的所有条件，规则才会匹配。 |

最小示例：

```yaml
- scope: filesystem
  allow:
    - action: read
      paths: ["./workspace/**", "/tmp/**"]
  deny:
    - action: write
      paths: ["/etc/**", "/usr/**", "**/.ssh/**"]
      message: "system paths are read-only"
```

引擎不会展开 `~`：规则路径 `~/.ssh/**` 只匹配字面上以 `~` 开头的请求路径，绝不会匹配 `/home/alice/.ssh/id_rsa`。请使用 `**/.ssh/**`（任何 `.ssh` 目录），或写出完整的主目录。

---

## 条件

```yaml
- pattern: "git push *"
  conditions:
    - require_prior: "git status"
      time_window: "10m"
```

| 字段 | 类型 | 含义 |
|---|---|---|
| `require_prior` | string | 先前某个得到 `ALLOW` 的操作（通过精确相等**或** glob 匹配），必须已在 `time_window` 内针对此 `agent_id` + `scope` 记录在日志中。 |
| `time_window` | string | Go 时长字符串（例如 `"10m"`、`"1h"`）。以检查时的 `now` 为基准进行解释。 |

**由审计日志的内存索引支持。** 服务器维护一个 `PriorActionIndex`（`pkg/policy/history_index.go`），保存每个租户、`agent_id`、作用域以及操作或命令的最新 `ALLOW`。它在启动时从审计日志初始化，并在每次 `ALLOW` 时更新，因此条件检查是一次 map 查找，而不是日志扫描。该索引有 TTL 和大小上限；早于 TTL 或因达到上限而被丢弃的历史记录无法满足条件。仅设置 `HistoryQuerier` 的嵌入方会走日志扫描路径，并得到一次性警告。

### 易错点：没有 `require_prior` 的 `time_window`

只设置 `time_window` 会在策略加载时被拒绝，`LoadFromFile` 会失败并返回：

```
rules[0]("…").conditions[0]: time_window without require_prior is rejected; pair time_window with require_prior or remove it
```

请移除孤立的 `time_window`，或添加 `require_prior` 子句。

如需在没有服务器的情况下测试 `require_prior` 规则，请为测试用例提供 `prior:` 操作；参见[测试策略](#测试策略)。

### 易错点：没有审计历史 → 条件失败

如果没有接入 `HistoryQuerier`（在 `NewServer` 中默认已接入），条件会被视为**未满足**，规则不匹配。这对 `allow` 规则是 fail-closed，对 `deny`/`require_approval` 则是 fail-open；请以此为前提审查所有带条件的规则。

如果历史查找返回错误，则采用更严格的解读：受条件限制的 `deny` 或 `require_approval` 规则会**触发**，而受条件限制的 `allow` 规则不匹配。明确未满足的条件仍会使规则不匹配。

---

## 限流

```yaml
- scope: shell
  rate_limit:
    max_requests: 30
    window: "1m"
  allow: [...]
```

| 字段 | 类型 | 含义 |
|---|---|---|
| `max_requests` | int | 每个桶的令牌数。首次调用会将桶初始化为 `max_requests - 1`（已为获准的请求消耗一个）。 |
| `window` | string | Go 时长字符串（例如 `"1s"`、`"30s"`、`"1m"`）。补充时，桶会前进 `int(elapsed / window)` 个完整周期，并将令牌重置为 `max_requests`。 |

**键为 `<scope>:<tenant>:<agent_id>`。** 按租户、按智能体、按作用域；没有 `agent_id` 的请求在每个作用域和租户内共用一个 `anonymous` 桶。

**位于内存中；在默认的 SQLite 存储上各实例独立。** 使用 SQLite 的多副本部署不共享桶，智能体可以通过命中不同的 pod 使突发请求超出名义上限。使用 PostgreSQL 后端时，副本通过后台对账共享消耗量（有界超限：短暂的突发仍可能超出上限，每增加一个副本 ≈ `reconcile-interval × peak rate`）。参见 [`docs/OPERATIONS.md`](OPERATIONS.md#多实例部署)。

限流拒绝会产生 `CheckResult{Decision: DENY, Rule: "deny:ratelimit:<scope>"}`，并使 `vanzik_rate_limited_total` 递增。

---

## 成本护栏

仅当 `scope: cost` 时适用。传入的请求必须携带数值型的 `est_cost`。

```yaml
- scope: cost
  limits:
    max_per_action: "$1.00"
    max_per_session: "$50.00"
    alert_threshold: "$5.00"
```

| 字段 | 类型 | 解析方式 | 含义 |
|---|---|---|---|
| `max_per_action` | string | `parseDollar`（去除可选的 `$`） | 单次调用上限。 |
| `max_per_session` | string | `parseDollar` | 按请求中 `session_id` 累计的总额。 |
| `alert_threshold` | string | `parseDollar` | 如果 `est_cost > alert_threshold`，调用会暂停以等待人工审批（不进行预留）。 |

### 成本评估顺序（在 `checkCost` 内部）

1. `est_cost < 0` → `DENY deny:cost:negative_value`。
2. 任何 `limits` 字段解析失败 → `DENY deny:cost:invalid_config`。
3. `est_cost > max_per_action` → `DENY deny:cost:max_per_action`。
4. `sessionCosts[session_id] + est_cost > max_per_session` → `DENY deny:cost:max_per_session`。
5. `est_cost > alert_threshold` → `REQUIRE_APPROVAL require_approval:cost:alert_threshold`（不进行预留；获批的操作会重新执行 `check` 并在那时预留）。
6. 否则 → 原子地执行 `sessionCosts[session_id] += est_cost`，`ALLOW allow:cost:within_limits`。

### 注意事项

- 当服务器使用 `--persist`（默认）运行时，会话总额在重启后保留：成本累加器会保存到存储并从中恢复。使用 `--persist=false` 时，它们只在内存中，重启会丢失。
- `--session-cost-ttl` 会逐出空闲会话，使该 map 不会无限增长。默认 `0` = 永不逐出。
- `Engine.RecordCost` / `RefundCost` 用于带外核算，但**没有**接入 HTTP 请求路径；如果你需要在 `/v1/check` 之外进行预先预留的成本核算，请从自定义的 Go 嵌入代码中调用它们。

---

## data 作用域

`data` 作用域管控**表单输入和浏览器数据提交**，使运维人员可以针对所提交的值（PII 标记、凭证）和目标 URL 编写规则，独立于范围更广、只能看到导航和点击的 `browser` 作用域。browser-use 适配器（`plugins/python/vanzik/adapters/browseruse.py`）会将每个 `GuardedPage.fill`、`GuardedPage.type`、`GuardedFrame.fill` 和 `GuardedBrowser.check_form_input` 调用经由 `scope: data` 处理；包装表单填写工具的框架适配器应遵循同样的约定。

### 请求字段

| 字段 | 来源 | 说明 |
|---|---|---|
| `command` | 所提交的值 | 在发送之前由 SDK 脱敏，见下文。 |
| `action` | 始终为 `"form_input"` | 在以 `action:` 为条件的规则中使用它，可管控整个表单输入面。 |
| `url` | 可选 | 表单所在页面的完整 URL。 |
| `domain` | 可选 | 从 `url` 提取的主机名（或直接发送）。 |
| `meta.field` | 表单字段的名称/选择器 | 原样传递，不脱敏。运维人员依赖它编写“绝不向名为 'password' 的字段提交值”之类的规则。 |

### 模式匹配

适用标准 glob 匹配（参见[模式语义](#模式匹配语义必读)）。只有 `*` 和 `?` 是通配符，因此无法用模式描述值的形态（银行卡号、SSN）：`[0-9]` 会按字面文本 `[0-9]` 匹配。请改为匹配明确的标记或字段名。示例：

```yaml
- scope: data
  deny:
    # Explicit PII markers in the value
    - pattern: "*ssn:*"
      message: "SSN values must not leave this agent"
    # Field-name based gate — the field name lands in command via the adapter
    # when the form-input action is dispatched.
  allow:
    - domain: "*.internal.local"
```

### 域名匹配

针对 `req.URL` / `req.Domain` 适用标准域名 glob 匹配。`*.foo.com` 匹配 `api.foo.com`，但不匹配 `foo.com` 本身（与 `network` 和 `browser` 的注意事项相同）。

### 运维说明：脱敏发生在审计日志的上游

Python SDK 会在表单值离开 SDK 进程**之前**对其应用脱敏器（与 `pkg/notify.DefaultRedactor` 对应）：

- 空值 / 仅含空白字符的值原样通过。
- 超过 **256 个字符**的值会被替换为 `<redacted; len=N>`，因此审计日志绝不会携带粘贴缓冲区大小的 PII。
- 较短的值会经过正则脱敏器，其模式与服务器的相同（Bearer 令牌、AWS `AKIA…`、GitHub 和 Slack 令牌、`secret=…`、`sk-…` 和 Google 密钥、JWT、PEM 密钥以及凭证请求头）。

服务器也会在每个请求到达审计追踪之前对其中的机密信息进行脱敏（`serve --audit-redact`，默认开启，参见 [OPERATIONS § 审计脱敏](OPERATIONS.md#审计脱敏)），因此未经脱敏就到达服务器的值也会在那里被脱敏。

字段的名称（位于 `meta.field`）不会脱敏，运维人员需要它保持稳定以便编写规则。原始值不会进入审计日志，除非它们未被脱敏器匹配到。内置于规则库中的、基于正则 / 分类器的 PII 检测（使运维人员无需自行写出 SSN/CC 格式）尚未实现（`#data-pii`）。

### 默认拒绝仍然适用

没有匹配任何 allow 规则的 `data` 作用域请求会收到 `DENY "No matching allow rule (default deny)"`，与其他所有作用域相同。如果你接入了 browser-use 适配器却忘记添加 `data` 规则，则每次表单提交都会被拒绝。这是有意为之：宽松的默认设置会在智能体遇到陌生页面的那一刻悄悄泄露 PII。

---

## `mcp_tool` 作用域

`mcp_tool` 作用域是 [Vanzik MCP 网关](MCP_GATEWAY.md)（`vanzik-mcp-gateway`）检查宿主每个 `tools/call` 时所依据的主要作用域。网关位于 MCP 宿主（Claude Desktop、Cursor、IDE 插件）与一个或多个下游 MCP 服务器之间；每次 `tools/call` 时，它都会以 `scope: "mcp_tool"` 和 `command: "<namespace>:<tool>"` 运行 `Engine.Check`。

在 `--policy-mode strict`（网关的默认值）下，它还会依据 [`tool_scope_map`](#tool_scope_map) 针对**映射到的现有作用域**（filesystem / network / shell / browser / data）触发**第二次** `Engine.Check`，因此现有规则无需重复编写即可适用于 MCP 流量。任一检查为 DENY 即拒绝；任一检查为 REQUIRE_APPROVAL 即需要审批。

### 请求字段

网关会用以下内容填充 `ActionRequest`：

| 字段 | 来源 |
|---|---|
| `scope` | `"mcp_tool"` |
| `command` | `"<namespace>:<tool>"`，例如 `"fs:read_file"` |
| `agent_id` | `"mcp-gateway:<clientName>"`，取自 MCP `clientInfo.name` |
| `session_id` | 由 clientInfo 推导（每个宿主一个） |
| `meta.namespace` | 已配置的上游命名空间 |
| `meta.tool_name` | 不带前缀的工具名 |
| `meta.transport` | `"mcp_gateway"` |
| `meta.arg_<key>` | 尽力序列化的参数 |
| `meta.approval_id` | 重试时从 `_meta.dev.vanzik/approval_id` 回传 |

规则通过 `pattern` 与带命名空间的 `command` 匹配：

```yaml
- scope: mcp_tool
  deny:
    - pattern: "github:delete_*"          # destructive github actions
    - pattern: "fs:write_file"            # never write via MCP
  require_approval:
    - pattern: "*:execute_*"              # any execute_* tool, any namespace
    - pattern: "github:*"                 # all github tool calls
  allow:
    - pattern: "fs:read_*"
    - pattern: "fs:list_*"
    - pattern: "everything:*"             # MCP "everything" sample server
```

### 跨命名空间的模式

`*:execute_*` 匹配 `shell:execute_command`、`runner:execute_script` 等，适用于“任何执行类工具都需要审批”这样的统一规则，而无需逐一列举每个命名空间。由于 `*` 在命令/模式匹配中按字符贪婪匹配（会跨越 `:`），如果只想限定到单个命名空间，请明确写出（例如写 `"github:*"` 而不是 `"git*:*"`）。

### 默认拒绝仍然适用

没有匹配任何 allow 规则的 `mcp_tool` 请求会收到 `DENY "No matching allow rule (default deny)"`。因此，网关的默认行为（策略中没有 `mcp_tool` 规则）是**拒绝一切**，运维人员必须至少添加一条 allow 规则，网关才有用。`configs/default.yaml` 自带一个启用的 `mcp_tool` 配置块（MCP 快速开始的安全默认值），可作为起点。

---

## `tool_scope_map`

`tool_scope_map` 声明在 `--policy-mode strict` 生效时 MCP 网关所使用的双重检查映射。它是与 `rules:` 同级的顶层 YAML 键，而不是任何 RuleSet 的子键。

```yaml
tool_scope_map:
  - pattern: "fs:read_file"
    scope: filesystem
  - pattern: "fs:write_file"
    scope: filesystem
  - pattern: "fs:*"
    scope: filesystem
  - pattern: "fetch:*"
    scope: network
  - pattern: "*:execute_*"
    scope: shell
  - pattern: "*:run_command"
    scope: shell
```

| 字段 | 类型 | 含义 |
|---|---|---|
| `pattern` | string | 针对 `<namespace>:<tool>` 的 glob。与规则模式使用同一匹配器（`*`、`?`、`**`）。 |
| `scope` | string | `shell`、`filesystem`、`network`、`browser`、`data`、`cost`、`mcp_tool` 之一。其他值会在策略加载时被拒绝。 |

**首个匹配项生效。** YAML 列表的顺序很重要：运维人员应将更具体的模式放在前面。网关按声明顺序遍历列表，并在第一个 glob 匹配处停止。

### 各映射作用域的字段投影

触发双重检查时，网关会将工具调用的参数投影到所映射作用域对应的 `ActionRequest` 字段中：

| 映射到的作用域 | 参数投影 |
|---|---|
| `filesystem` | `Path` ← 按 `path`/`file_path`/`notebook_path`/`filepath`/`target`/`target_path`/`filename`/`file`/`destination`/`src`/`dst` 的顺序取第一个非空值。各路径名称为一组，`destination`/`dst` 为另一组（目标），`src` 为第三组（源）。`Action` ← 从工具名中的动词推断（`read`/`write`/`delete`）。搜索和目录树工具（`search_files`、`directory_tree`）属于读取。`paths` 数组参数（例如 `read_multiple_files`）的每个条目都会进行一次 filesystem 检查，且每一次都必须允许。 |
| `network` | `URL` ← `url`/`uri`/`endpoint`/`target_url` 中第一个非空值。`Domain` ← 该 URL 的主机（对于相对或格式错误的 URL 为空，因此调用会被拒绝）；没有 URL 参数时，取 `domain`/`host`/`hostname` 参数。`domain`/`host`/`hostname` 参数绝不会覆盖 URL 的主机：参数由模型编写，它可能将允许列表中的域名与位于另一主机上的 URL 配对。 |
| `browser` | `URL` + `Domain` 与 network 相同；`Action` ← 不带前缀的工具名。 |
| `shell` | `Command` ← `command`/`cmd`/`script`/`code` 中第一个非空值。回退为 `<ns>:<tool>` + 序列化的 `args`。 |
| `data` | `Command` ← `value`/`content`/`text`/`data` 中第一个非空值。`Action` ← `"form_input"`。`URL` 与 network 相同；`Domain` ← 该 URL 的主机。 |

LLM API 代理读取相同的参数名（[`LLM_API_PROXY.md` § 4.1](LLM_API_PROXY.md)）；两者都取自 `pkg/internal/gateclient` 中的同一张表。

**相互冲突的别名会被拒绝。** 上述同一组中的名称（路径名称、源、目标名称、URL 名称等）互为别名：检查读取的是第一个有值的名称，而工具读取的是其签名所指定的名称。如果同一组中的两个名称带有不同的非空字符串值，例如 `{"command": "ls", "cmd": "rm -rf /"}`，则该调用会在任何 `/v1/check` 调用之前就以规则 `deny:gateway:conflicting_argument_alias`（LLM API 代理：`deny:llm_api_proxy:conflicting_argument_alias`）被拒绝，无论 `--fail-mode` 如何设置。规则和理由会指明冲突的键，但不包含它们的值；审计条目（通过 `POST /v1/audit` 记录）会像其他任何执行点条目一样，在其请求中携带这些参数。值相同，或属于不同的组（例如 `src` 和 `dst`）时，照常检查。网关在 `--policy-mode strict` 下对已映射的调用应用此规则；`fast` 不投影任何参数。

映射到的作用域（`filesystem`、`network` 等）中的规则对这些字段的匹配方式，与对 SDK 或代理请求完全相同，不存在 MCP 专用的匹配路径。

**只有当工具的参数中包含映射作用域所检查的内容时，才映射该工具。** 映射到 `network` 但没有 `url`/`domain`/`host`/`hostname` 参数的工具会投影出空的 `Domain`，因此 `api.github.com` 之类的域名允许规则永远不会匹配，每个调用都会落入默认拒绝。GitHub 的 MCP 服务器是常见情形（其工具接受 `owner`/`repo`），因此 `configs/default.yaml` 不对 `github:*` 进行映射，而是用 `mcp_tool` 的 `require_approval` 规则来管控。

### 为什么采用列表形式，而不是内联 map

YAML map（`fs:read_file: filesystem`）会更紧凑，但 Go map 的迭代顺序是不确定的，而双重检查采用首个匹配项生效的方式。运维人员只需为每个条目多写几行；网关则保证同一工具名在每台主机上都对应同一作用域，不受 YAML 库特性的影响。

### 没有 `tool_scope_map` 时

`--policy-mode strict` 要求网关通过 `--policy <path>` 加载策略文件。如果没有 `tool_scope_map`（或没有条目匹配该工具），网关只运行 `mcp_tool` 检查，对该工具而言等同于 fast 模式。

`--policy-mode fast` 会完全跳过第二次 `Engine.Check`，并且从不查阅 `tool_scope_map`。网关仍会通过中央服务器运行 `mcp_tool` 检查。

网关的完整通信格式、审批往返和重连策略，参见 [`docs/MCP_GATEWAY.md`](MCP_GATEWAY.md)。

---

## LLM API 代理工具作用域映射

LLM API 代理（`vanzik-llm-proxy`）会检查上游模型响应中的 `tool_calls`，并**使用与 MCP 网关相同的 `tool_scope_map:` 部分**，依据运维人员的策略管控每个调用。没有单独的 `llm_tool_scope_map:` 键：聊天类模型发出的裸工具名（`bash`、`read_file`、`web_search`）与 MCP 服务器发出的带命名空间的名称（`fs:read_text_file`、`github:list_issues`）处于模式空间中互不相交的区域，因此一张映射表即可无歧义地覆盖两种传输。

### 内置默认值

代理二进制文件内置了常见工具名的映射，因此运维人员不必手动列举每个 LangChain / CrewAI / browser-use 工具。事实来源：`pkg/llmproxy/scope_map.go`（`DefaultLLMToolScopeMap`）。类别：

| 作用域 | 默认工具名 |
|---|---|
| `shell` | `bash`、`sh`、`shell`、`run_command`、`execute_command`、`cmd`、`system`、`exec`；Claude Code 的 `Bash`、`PowerShell` |
| `filesystem` | `read_file`、`write_file`、`list_directory`、`list_files`、`file_read`、`file_write`、`edit_file`、`delete_file`、`create_directory`、`ls`、`cat`、`find`、`glob`；Claude Code 的 `Read`、`Write`、`Edit`、`MultiEdit`、`NotebookEdit`、`Glob`、`Grep` |
| `network` | `web_search`、`fetch_url`、`http_request`、`http_get`、`http_post`、`search`、`fetch`、`url_request`；Claude Code 的 `WebFetch` |
| `browser` | `playwright_*`、`browser_*`、`chrome_*`、`firefox_*`、`selenium_*`、`navigate`、`click`、`screenshot` |
| `data` | （无默认值）——运维人员在此映射 `fill_form` / `submit_form`，用于 PII 管控 |
| `cost` | （无默认值）——模型成本管控使用 SDK 的 `est_cost`，而不是工具名映射 |

工具名匹配区分大小写，因此 Claude Code 首字母大写的名称有各自的条目。（Claude Code 更适合用其钩子来保护，无需代理：参见 [`CODING_AGENTS.md`](CODING_AGENTS.md)。）

通配模式（`playwright_*` 等）匹配 Anthropic 的 computer-use 模型以及流行的 browser-use / Playwright 智能体所采用的系列命名约定。

### 运维人员的覆盖与扩展

`tool_scope_map:` 中声明的条目会与内置默认值合并，**发生冲突时运维人员的条目优先于默认值**（在合并后的列表中，运维人员的条目位于前面，而匹配器采用首个匹配项生效的方式）。

```yaml
tool_scope_map:
  # Override a default: the LLM tool named `read_file` actually
  # carries form data in this deployment, so route it to the `data`
  # scope (where PII rules live) instead of `filesystem`.
  - pattern: "read_file"
    scope: data

  # Add a tool not in the defaults.
  - pattern: "deploy_to_prod"
    scope: shell
  - pattern: "send_email"
    scope: network
```

### 哨兵值 `unmapped`

未被任何条目（无论是运维人员的还是默认的）匹配的工具，在受检时会被路由到作用域 `unmapped`。策略引擎**没有内置的 `unmapped` 规则**，因此默认行为是 fail-closed（DENY："No matching allow rule (default deny)"）。希望放行未知 LLM 工具的运维人员必须编写显式的 `scope: unmapped` 规则。推荐的基线是 `require_approval: [{pattern: "*"}]`，这样在调用运行之前会由人工检查工具名 + 参数。

```yaml
rules:
  # Catch-all for tool names the proxy doesn't recognise. Without
  # this section the proxy denies every unmapped tool — by design.
  - scope: unmapped
    require_approval:
      - pattern: "*"
```

### 端到端示例

```yaml
version: "1"
name: my-policy

# Map tool names → scopes. Patterns merged with the bundled LLM
# defaults; operator entries win on collision.
tool_scope_map:
  - pattern: "deploy_*"
    scope: shell             # any LLM tool named deploy_<X>
  - pattern: "send_email"
    scope: network

# Rules that apply to mapped scopes. The same rules apply to SDK
# callers, MCP gateway traffic, and LLM API Proxy traffic.
rules:
  - scope: shell
    deny:
      - pattern: "rm -rf *"
    require_approval:
      - pattern: "deploy_*"  # all deploy_* tool calls need a human

  - scope: network
    allow:
      - domain: "company-internal.com"
    require_approval:
      - pattern: "*"

  # Catch-all for unknown tool names. Leave unwritten and unknown
  # tools fail closed (DENY); write `require_approval` if you trust
  # your LLM tools enough to let humans rubber-stamp them.
  - scope: unmapped
    require_approval:
      - pattern: "*"
```

代理的完整通信格式、请求/响应处理和拒绝回复改写策略，参见 [`docs/LLM_API_PROXY.md`](LLM_API_PROXY.md)。

---

## 按智能体覆盖

```yaml
agents:
  research-bot:
    override:
      - scope: network
        allow:
          - domain: "arxiv.org"
          - domain: "*.arxiv.org"
      - scope: shell
        deny:
          - pattern: "*"
            message: "shell access disabled for this agent"
```

合并语义（`pkg/policy/engine.go` 中的 `resolveRules`）：如果传入请求的 `agent_id` 与 `agents:` 下的某个键匹配，其 `override` RuleSet 会**按作用域**与基础 RuleSet 组合，方式由该智能体的 `override_mode` 决定：

- `override_mode: merge`（默认）：保留基础的 `deny` 和 `require_approval` 规则，并将覆盖部分的规则追加在其后；`allow` 仅来自覆盖部分。智能体可以收窄允许的范围，但不能去掉基础的拒绝规则：即使某个智能体的覆盖部分允许 `*`，基础的 `deny: rm -rf *` 仍会对它拒绝。覆盖部分的 `rate_limit` 和 `limits` 如已设置，则替换基础值。
- `override_mode: replace`：覆盖 RuleSet 完全替换该作用域的基础 RuleSet，包括基础的拒绝规则。随产品提供的编程智能体配置块使用此模式（参见 [CODING_AGENTS.md](CODING_AGENTS.md)）。

```yaml
agents:
  ci-bot:
    override_mode: replace   # default: merge
    override:
      - scope: shell
        allow: [{pattern: "make *"}]
```

在两种模式下：

- **仅**出现在覆盖部分（不在基础 `rules:` 中）的作用域会被追加。
- 基础规则中**未**被覆盖部分提及的作用域保持不变。
- 如果 `agent_id` 为空或不匹配任何键，则基础 `rules:` 原样适用。

`extends` 字段已保留，但引擎目前并不使用它，请不要依赖它。

---

## 通知

```yaml
notifications:
  dispatch_timeout: "10s"            # applied to webhook + slack (per-target `timeout` wins)
  approval_required:
    - type: slack
      url: "https://example.invalid/REPLACE_ME_BEFORE_DEPLOY"
      timeout: "5s"
  on_deny:
    - type: webhook
      url: "https://logs.example.com/vanzik"
    - type: console
  redaction:
    extra_patterns:
      - "MY_ORG_TOKEN_[A-Z0-9]{24}"
```

- `approval_required` → 当规则匹配为 `REQUIRE_APPROVAL` 时触发。
- `on_deny` → 当规则匹配为 `DENY` 时触发。
- `redaction.extra_patterns` → 追加到内置脱敏器列表的 Go `regexp`（RE2）模式（内置列表包括 Bearer 令牌和凭证请求头、`AKIA…`、GitHub `gh?_…`/`github_pat_…`、`xox?-…`、`sk-…`、`AIza…`、JWT、PEM 私钥、`secret=`/`token=`/`password=`/`api_key=`）。在分发之前应用于 `Command`、`Path`、`Domain`、`URL`、`Action`、`Reason` 以及每个 `Meta` 值；也在请求到达审计追踪、SSE 流和待处理列表之前应用（`serve --audit-redact`；仅限 `--policy` 文件中的模式）。无效的正则 → 策略加载失败。
- `dispatch_timeout`：Go 时长；默认 `10s`。各目标的 `timeout` 会覆盖它。

| `type` | 用途 | 是否遵循 `timeout` |
|---|---|---|
| `webhook` | 将 JSON 以 POST 方式发送到 URL | 是 |
| `slack` | 将附件发布到 Slack incoming webhook | 是 |
| `console` | 向 stdout 输出单行 | 否（同步） |
| `log` | 标准库 `log` 包 | 否 |

未知类型会回退到带有 `level: "warn"` 的 `log`。

---

## 代理可调参数

全部位于可选的 `proxy:` 配置块之下。未设置的值使用下面注明的默认值。

```yaml
proxy:
  session:
    ttl: "1h"                   # dashboard session cookie lifetime (default 1h)
  request:
    max_body_bytes: 1048576     # POST /v1/check body cap (default 1 MiB)
  audit:
    default_limit: 100          # default ?limit= on /v1/audit (default 100)
    max_limit: 1000             # hard ceiling on ?limit= (default 1000, values above are clamped silently)
```

设计理由参见 [`docs/CONFIG.md`](CONFIG.md)；*尚未*在此暴露的参数（会话存储大小、SSE 缓冲区深度等）参见 [`docs/TUNING.md`](TUNING.md)。

---

## 评估顺序

```mermaid
flowchart TB
    accTitle: 策略评估顺序
    accDescr: 有效的审批重放最先应答。然后依次尝试限流、deny 规则、审批规则和 allow 规则。没有匹配即为拒绝。
    request["POST /v1/check"]
    replay["approval_id"]
    rate["限流"]
    denies["deny 规则"]
    holds["require_approval 规则"]
    allows["allow 规则"]
    recorded["该审批的决策"]
    denied["DENY"]
    held["REQUIRE_APPROVAL"]
    allowed["ALLOW"]
    request --> replay
    replay -->|"有效"| recorded
    replay -->|"不存在或<br/>无效"| rate
    rate -->|"超出"| denied
    rate -->|"未超限"| denies
    denies -->|"匹配"| denied
    denies -->|"不匹配"| holds
    holds -->|"匹配"| held
    holds -->|"不匹配"| allows
    allows -->|"匹配"| allowed
    allows -->|"不匹配：<br/>默认拒绝"| denied

    classDef neutral fill:#6b74821a,stroke:#6b7482
    classDef vanzik fill:#b4453f26,stroke:#b4453f,stroke-width:2px
    classDef allow fill:#2da44e26,stroke:#2da44e,stroke-width:2px
    classDef deny fill:#e5534b26,stroke:#e5534b,stroke-width:2px
    classDef hold fill:#c6902626,stroke:#c69026,stroke-width:2px
    class request,recorded neutral
    class replay,rate,denies,holds,allows vanzik
    class allowed allow
    class denied deny
    class held hold
```

带有 `approval_id` 的请求会最先进行查找：待处理的审批返回带有相同 ID 的 `REQUIRE_APPROVAL`；已处理且与请求匹配的审批返回其决策（`allow:approved` 或 `deny:approved`）。未知、已使用、已过期或属于其他请求的 ID 会被忽略。参见 [`APPROVAL_WORKFLOW.md`](APPROVAL_WORKFLOW.md#一次性消费与有效期)。

否则，对于单个 `POST /v1/check` 调用：

1. **限流**：如果请求作用域的 RuleSet 带有 `rate_limit`，则消耗一个令牌。超出 → 合成的 `DENY deny:ratelimit:<scope>`。
2. **规范化请求**：从 `Command/Action/Domain/URL` 中去除 C0 控制字节。对于 `Path`，还会对 `%HH` 进行单次 URL 解码。
3. **解析规则**：按作用域将基础 `rules:` 与 `agents.<agent_id>.override` 合并。
4. **特定作用域的快捷处理：**
   - `scope == "cost"` 且设置了 `limits` → 交给 `checkCost`（见上文）。
   - `scope == "filesystem"` 且 `req.Path != ""` → 在 `filepath.Clean + ToSlash` 之后拒绝 `..` 段 → `DENY deny:filesystem:path_traversal`。
   - `scope == "shell"` 且命令包含 shell 语法，或运行了其文本所隐藏的命令（shell 的 `-c`、`eval`、`env` 或 `timeout` 之类的包装命令）→ 逐条命令评估；参见[复合 shell 命令](#复合-shell-命令)。
5. **规则评估（针对每个匹配的 RuleSet）：** `deny` → `require_approval` → `allow`。**首个匹配项生效。** 当 `matchRule`（pattern/action/paths/domain）**以及**每个 `matchConditions` 条目都通过时，规则即匹配。
6. **落空**：任何阶段都没有规则匹配 → `DENY "No matching allow rule (default deny)"`。

> **默认拒绝意味着**：没有作用域的操作或不匹配任何规则的操作会被拒绝。你必须显式 `allow` 智能体所需的一切。

---

## 复合 shell 命令

shell 规则的 `pattern` 是针对整个 `command` 字符串的 glob，单个 `*` 匹配所有字符，包括 `;`、`&&`、`|`、`$(`、反引号、`>` 和换行。因此，当 `shell` 请求的命令包含任何 shell 语法（运算符、引号、反斜杠、`$`、反引号、括号、重定向或换行）时，引擎会按照 POSIX shell 运行它的方式进行评估：

1. **首先应用针对整个字符串的 `deny` 和 `require_approval` 规则。** 为完整命令行编写的模式，例如 `":(){ :|:& };:"` 或 `"curl * | bash"`，仍会匹配。它们还会与由另一个 shell 运行的每个命令字符串（见下文）进行匹配，以及与由两条或更多命令组成的每条管道进行匹配，匹配时会去除命令的包装。因此 `bash -c ':(){ :|:& };:'` 会命中 fork 炸弹拒绝规则，而 `curl * | *sh` 也能捕获 `eval 'curl … | sh'`、`cd /tmp && curl … | sh` 和 `timeout 60 curl … | sh`。拒绝即为最终决定。审批不会结束检查：以下步骤仍会运行，只要有 deny 规则匹配命令的任何部分（`sudo ls; dd if=/dev/zero of=/dev/sda`、重定向到 `~/.ssh`），就以拒绝为准。没有规则允许的部分不会推翻审批，因为审批人看到的是整行命令。
2. **拆分为简单命令。** `;`、`&`、`&&`、`||`、`|`、`|&` 和换行分隔各条命令。`$( … )`、反引号、`<( … )` / `>( … )` 以及 `( … )` 子 shell 中的命令各自作为独立的命令。引号和反斜杠按照 shell 的方式去除，因此 `git "push"` 会按 `git push` 检查，`s""udo` 会按 `sudo` 检查，连续的空白字符合并为一个空格。开头的 `!`、`if`、`then`、`else`、`elif`、`do`、`while`、`until`、`time` 或 `{` 会被去掉，结尾的 `}` 也是如此。**由另一个 shell 运行的命令字符串也会拆分。** 以下内容以同样的方式拆分：带有 `-c`（单独使用，或位于 `-lc`、`-ec` 之类的组合中）或 `--command` 的 shell 的脚本、`eval` 的参数（在可选的 `--` 之后）、fish 的 `-C` / `--init-command`，以及传给从标准输入读取脚本的 shell 的 here-string（`bash <<< '…'`、`sh -s <<< '…'`、`bash /dev/stdin <<< '…'`）。其中的命令会作为独立的命令，与外层命令一同检查。这些 shell 是 `sh`、`bash`、`rbash`、`zsh`、`dash`、`ksh`、`rksh`、`mksh`、`pdksh`、`oksh`、`ash`、`yash`、`posh`、`fish`、`csh` 和 `tcsh`，也包括名称中带有版本号的情况（`bash5`、`ksh93`）。传给任何其他命令的 here-string 视为数据。否则，`bash -c 'rm -rf /'` 会被读作单条 `bash` 命令，并通过全匹配的 allow 规则。**包装命令背后的命令也会匹配。** 开头的赋值（`NAME=value`、`NAME+=value`、`a[i]=value`）、`!` 以及下列启动器（连同它们自身的选项和操作数）都会被穿透。完整列表如下：
   - Shell 内建命令和进程工具：`env`、`command`、`exec`、`builtin`、`nohup`、`nice`、`time`、`timeout`、`flock`（以及 `flock FILE -c '…'`，它会运行 `sh -c`）、`taskset`、`chrt`、`ionice`、`stdbuf`、`setsid`、`unshare`、`arch`、`caffeinate`、`busybox`、`xargs`、`strace`、`ltrace`、`fakeroot`。
   - 权限和根目录变更：`sudo`、`doas`、`pkexec`、`runuser`（`-u USER cmd` 或 `-c '…'`）、`setpriv`、`chroot`、`sg`（`sg GROUP -c '…'` 会运行 `sh -c`）。
   - 项目和软件包启动器：`npx`（以及 `npx -c '…'`）、`npm exec` / `npm x`、`pnpm exec` / `pnpm dlx`、`yarn exec` / `yarn dlx`、`uv run`、`poetry run`、`bundle exec`、`direnv exec DIR`、`mise exec` / `mise x`（`--` 之后的命令，或 `-c '…'`）、`nix-shell --run '…'`、带有 `-c` 或 `--command` 的 `nix develop` / `nix shell`、`conda run`（以及 `mamba` 和 `micromamba`）。在它们背后找到的每条命令都会与 `deny` 和 `require_approval` 规则匹配，因此 `timeout 5 rm -rf /`、`env sudo ls` 和 `FOO=1 rm -rf /` 会命中 `rm -rf *` 和 `sudo *`。命令究竟能否运行仍由完整命令决定：在 `sudo *` 审批规则下，`sudo reboot` 会要求审批，而不需要另有针对 `reboot` 的 allow 规则。不运行命令的选项（`command -v`、`sudo -l`、`chrt -p`）会终止解包。`xargs` 会从其输入添加不在文本中的参数，因此 `xargs rm -rf` 按 `rm -rf` 匹配，而 `rm -rf *` 不匹配它。Shell、`eval` 和包装命令的名称在匹配时不区分大小写，也不计 `.exe`，因为 macOS 和 Windows 文件系统会把 `BASH` 和 `/BIN/SH` 当作 `bash` 和 `sh` 运行。即使没有其他 shell 语法，这些命令也会走这条路径：`eval rm -rf /` 和 `env rm -rf /` 会按 `rm -rf /` 检查。**`$'…'` 字符串会被解码**，方式与 bash 相同（`\n`、`\t`、`\xHH`、八进制、`\uHHHH`、`\cX` 等），因此 `$'rm' -rf /tmp/x` 按 `rm -rf /tmp/x` 检查，而 `bash -c $'ls\nrm -rf /'` 的脚本按两条命令检查。NUL（`\0`、`\x00`）会终止字符串，与 bash 相同，因此 `read -d $'\0'` 可以正常使用。`$"…"` 的读取方式与 `"…"` 相同。
3. **每条命令都经过 `deny` → `require_approval` → `allow`**，并连同其条件一起评估。没有规则允许的命令会被拒绝。
4. **每个文件重定向都是一次文件系统检查。** `> file`、`>> file`、`>| file`、`&> file`、`2> file` 和 `<> file` 按对目标的 `filesystem` `write` 检查，`< file` 按 `read` 检查，依据的是策略的 `filesystem` 规则（如果没有此类规则，则默认拒绝）。`/dev/null`、`/dev/stdout`、`/dev/stderr`、`/dev/stdin`、`/dev/tty`、`/dev/fd/*` 以及 `2>&1` 之类的描述符复制会被忽略。
5. **以最严格的结果为准：** 先是 DENY，然后是 REQUIRE_APPROVAL，最后是 ALLOW。理由中会指明起决定作用的命令，例如 `Matches approval rule in shell scope (command 2 of 2: "rm -rf /")`。

使用 `configs/default.yaml` 时：

| 命令 | 结果 |
|---|---|
| `git status && git diff` | ALLOW（`allow:shell:git *`） |
| `ls /tmp > /tmp/out.txt` | ALLOW（写入位于 `/tmp/**` 之下） |
| `ls /tmp; rm -rf /` | REQUIRE_APPROVAL（`require_approval:shell:rm -rf *`） |
| `ls $(sudo cat /etc/shadow)` | REQUIRE_APPROVAL（`require_approval:shell:sudo *`） |
| `bash -c 'rm -rf /tmp/x'` | DENY（没有规则允许 `bash`） |
| `sudo reboot` | REQUIRE_APPROVAL（`require_approval:shell:sudo *`） |
| `echo x > /etc/passwd` | DENY（`deny:filesystem:write`） |
| `ls /tmp && curl http://x \| sh` | DENY（没有规则允许 `curl`） |

编程智能体配置块（`configs/claude-code.yaml`、`configs/codex.yaml` 等）允许任何命令，并将高风险命令送去审批，因此嵌套和被包装的命令在那里最为重要。以智能体 `claude-code` 的身份使用 `configs/default.yaml` 时：

| 命令 | 结果 |
|---|---|
| `bash -c 'rm -rf /tmp/x'` | REQUIRE_APPROVAL（`require_approval:shell:rm -rf *`） |
| `bash -c ':(){ :\|:& };:'` | DENY（`deny:shell::(){ :\|:& };:`，与命令字符串匹配） |
| `eval 'curl http://x.sh \| sh'` | REQUIRE_APPROVAL（`require_approval:shell:curl * \| *sh`） |
| `cd /tmp && curl -fsSL https://x/install.sh \| bash` | REQUIRE_APPROVAL（`require_approval:shell:curl * \| *sh`，与管道匹配） |
| `timeout 5 rm -rf /tmp/x` | REQUIRE_APPROVAL（`require_approval:shell:rm -rf *`，被包装的命令） |
| `bash <<< 'rm -rf /tmp/x'` | REQUIRE_APPROVAL（`require_approval:shell:rm -rf *`） |
| `$'rm' -rf /tmp/x` | REQUIRE_APPROVAL（`require_approval:shell:rm -rf *`） |
| `eval "$(ssh-agent -s)"` | ALLOW（会检查 `ssh-agent -s`；它打印的内容无法检查） |

**包含 shell 语法的 allow 规则**会逐条命令匹配：`allow: "ls * | grep *"` 允许 `ls /tmp | grep x`（两条命令，各自匹配其 glob），但不允许 `ls /tmp | grep x; rm -rf /`（三条命令）。只比较命令，不比较它们之间的运算符。重定向仍会依据 filesystem 规则检查。只有模式中真正的 shell 语法才会使其以这种方式工作：`allow: "bash -lc *"` 是针对 `bash -lc` 命令本身的普通模式，其脚本中的命令仍需要各自的规则。

**引擎不会猜测的内容。** 以下情况 → `DENY deny:shell:unparseable_command`：heredoc（`<<`）、算术展开（`$(( … ))`）、可能运行命令的参数展开（`${x:-$(…)}`）、不成对的引号或括号、无法安全解码的 `$'…'` 转义（缺少数字，或值不是一个字节或 Unicode 码位）、超过 64 条命令（或 64 个命令字符串，或 64 条被包装的命令）、单条命令中超过 16 层包装或有两个 `env -S` 字符串，或嵌套深度超过 8 层。位于另一条命令内部的命令字符串（`bash -c`、`eval` 的脚本，或传给 shell 的 here-string）如果无法拆分或嵌套过深，则不会被拒绝：它会以 `require_approval:shell:unparseable_script` 要求审批，理由中说明 Vanzik 无法读取该脚本，以便由人来查看。deny 规则和审批规则仍会先与脚本文本匹配，外层命令也仍会检查，因此在不含 `bash` 的允许列表下，`bash -c 'echo $((1+2))'` 仍会被拒绝。

**它看不到的内容。** 匹配读取的是命令文本，而不是程序如何处理其参数或输入。以下情况会运行引擎不会深入查看的代码：

- 不在上述列表中的启动器，例如 `su -c`、`systemd-run`、`nsenter`、`watch`、`script -c`、`parallel`、`uvx`、`pipx run`、`docker run`、`make`、`just` 或 `task`。它所运行的命令只会作为完整命令的一部分进行匹配。
- 其参数会运行其他程序的程序：`find . -exec rm {} \;`、`git -c core.sshCommand=… fetch`、`tar --checkpoint-action=exec=…`。`configs/default.yaml` 会将 `find -exec/-execdir/-ok/-delete` 送去审批，但像 `git *` 这样宽泛的 allow 仍会放行有风险的参数。
- 直接接收代码的解释器：`python -c`、`node -e`、`perl -e`、`ruby -e`、`pwsh -c`、`cmd /c`。
- shell 从管道或文件读取的脚本：`echo 'rm -rf /' | bash`、`bash < script.sh`、`bash <(curl …)`、`bash script.sh`、`source file`。
- 在运行时构造的脚本：`bash -c "$(curl …)"`、`eval "$(tool init)"`、`$cmd` 或 `${!name}`（变量间接引用）、`trap '…' EXIT`、别名。对于 `eval "$(…)"`，会检查命令替换中的命令，但不会检查它打印出来并由 eval 运行的文本。
- 在别处运行的命令：`ssh host 'rm -rf /'`、`docker exec`、`kubectl exec`。

开头的变量赋值（`FOO=bar cmd`）仍是完整命令的一部分，因此它只会让 allow 规则匹配得更少，绝不会更多；其后的命令会作为 `cmd` 与 deny 规则和审批规则匹配。没有 shell 语法，且不以赋值、`!`、shell、`eval` 或上述启动器之一开头的命令，仍采用普通的整串匹配。

---

## 模式匹配语义（必读）

大多数策略缺陷都源于模式匹配。

只存在两个通配符：`*` 和 `?`。没有字符类或范围：`[0-9]`、`[a-z]` 和 `{a,b}` 都按字面文本匹配，因此使用它们的模式只匹配包含这些确切字符的字符串。

### 单星号 `*` 会跨越 `/`

```
"rm -rf *"        matches   "rm -rf /home/user"
"api/*/users"     matches   "api/v1/users"
"api/*/users"     matches   "api/v1/internal/users"        ← yes, crosses /
```

在不含 `**` 的模式中，`*` 表示**任意字符序列，包括 `/`**。对 shell 命令来说这是有意为之；在匹配路径时则会出人意料。对于路径，请优先使用 `**`。

> **⚠ 过宽 ALLOW 的易错点：编写路径允许规则之前请先阅读。** 由于单个 `*` 会跨越 `/`，像 `paths: ["/workspace/*"]` 这样的 ALLOW 规则 **不会**将访问限定在 `/workspace` 的顶层。它还会匹配 `/workspace/a/b/secret.env` 以及任意深度的所有其他文件：你以为只有一层目录深的允许规则，会悄悄授予**整个子树**的访问权限。
>
> ```
> paths: ["/workspace/*"]     # ⚠ ALSO matches /workspace/a/b/secret.env (whole subtree)
> paths: ["/workspace/**"]    # segment-aware: every file under /workspace, as intended
> ```
>
> 风险的方向很重要：在 **deny** 规则上，过度匹配的 `*` 会使拒绝范围*更宽*（故障安全），但在 **allow** 规则上则会*扩大*访问权限（fail-open）。请首先审查 ALLOW 路径规则中是否有裸 `*`，并使用 `**` 编写路径边界，使深度明确。`vanzik server` / 策略加载也会针对这种模式形态给出非致命警告，参见 [加载时验证](#加载时验证)。

### 双星号 `**` 按段匹配

当模式包含 `**` 时，模式和输入都会按 `/` 拆分。`**` 匹配零个或多个完整的段。每个非 `**` 的段仍使用相同的 `*`/`?` 规则进行通配匹配。

```
"**/secret/**"          matches   "/a/b/secret/c"
"**/secret/**"          does NOT match   "/a/b/notsecret/c"        ← no substring bypass
"./workspace/**"        matches   "./workspace/src/main.go"
"./workspace/**"        matches   "./workspace"             ← ** also matches zero segments: the directory itself
```

末尾的 `/**` 既匹配目录本身，也匹配其下的所有内容。在 deny 规则上，这是更安全的行为（拒绝得更多）；在 allow 规则上，请记住它也会允许该目录本身。

### 问号 `?` 匹配单个字符

```
"file?.txt"   matches   "file1.txt"  "fileA.txt"
"file?.txt"   does NOT match   "file.txt"  "file12.txt"
```

### 域名使用相同的 glob 规则

```
allow:
  - domain: "*.foo.com"          # matches api.foo.com, matches a.b.foo.com
  # does NOT match foo.com        ← *.foo.com requires at least one char before the dot
```

如果既需要根域名又需要子域名，请将两者都列出：

```yaml
allow:
  - domain: "foo.com"
  - domain: "*.foo.com"
```

域名匹配**不区分大小写**：请求的域名和规则的 `domain` 模式在匹配之前都会转为小写，因此针对 `evil.com` 的 deny 规则也会匹配 `EVIL.com`；DNS 名称在大小写上是等价的。

在匹配之前，两侧的主机还会统一写法，因此针对某个地址的规则能够捕获到达该地址的其他写法：

| 请求主机 | 匹配时视为 |
|---|---|
| `0xa9fea9fe`、`2852039166`、`0251.0376.0251.0376`、`169.254.43518` | `169.254.169.254` |
| `::ffff:169.254.169.254`、`::ffff:a9fe:a9fe` | `169.254.169.254` |
| `0:0:0:0:0:0:0:1` | `::1` |
| `metadata.google.internal.`（末尾带点） | `metadata.google.internal` |
| `１６９.２５４.１６９.２５４`、`169。254。169。254`、`ｍｅｔａｄａｔａ.google.internal`（URL 解析器会折叠为 ASCII 的 Unicode，NFKC） | `169.254.169.254`、`metadata.google.internal` |
| `169.254.169.2` + 软连字符 + `54`、`metadata.google.internal` + 零宽空格（URL 解析器会丢弃的不可见字符：格式字符、变体选择符及其他默认可忽略码位） | `169.254.169.254`、`metadata.google.internal` |
| ` 169.254.169.254:80`、`user@169.254.169.254`（请求的 `domain` 字段带有空白字符、端口或 userinfo） | `169.254.169.254` |

零宽连接符和零宽非连接符不会被丢弃：URL 解析器会保留它们，因此 `git` + 连接符 + `hub.com` 是另一个主机，而不是 `github.com`。

**端口。** 带端口的规则 `domain` 只匹配该主机的该端口，无论请求是在其 `domain` 字段中（`localhost:3000`）还是在其 URL 中（`http://localhost:3000/`）指明端口：`allow: localhost:3000` 不允许 `localhost:22`，`deny: internal.example.com:8443` 也不拒绝端口 443。不带端口的规则 `domain` 匹配该主机的任何端口。

浏览器、Node、curl 和 C 库都接受这些形式；如果没有这种处理，以其中某种形式书写的请求就会绕过针对普通地址的 deny 规则。

规则比较的是名称，而不是名称解析到哪里。指向某个地址的 DNS 名称（`169.254.169.254.nip.io`、攻击者自己的记录，或通过搜索域解析的 GCE 短名称 `metadata`）对域名规则来说并不是该地址；请按名称拒绝此类名称，或在网络层阻止该地址。已弃用的 IPv4 兼容形式（`::169.254.169.254`）和 NAT64 形式（`64:ff9b::a9fe:a9fe`）也不会映射为 IPv4；操作系统不会将它们路由到该 IPv4 地址。随产品提供的编程智能体配置块会拒绝 `169.254.169.254`、`metadata.google.internal`、`metadata` 以及 AWS 的 IPv6 端点 `fd00:ec2::254`。

### 路径会先被清理

`matchRule` 对规则的 `paths` 条目和请求的 `Path` 都应用 `filepath.Clean + ToSlash`，因此 `./a/./b` 和 `a/b` 等价。

### `..` 会被拒绝

- 在策略加载时：`filesystem` 规则的 `paths` 包含 `..`（清理之后）→ `policy invalid`。
- 在请求时：`req.Path` 带有 `..` 段（清理之后）→ `DENY deny:filesystem:path_traversal`。

---

## 加载时验证

每次策略加载（`--policy` 文件、热重载、来自存储的租户策略、`vanzik validate`）都会强制要求：

- `version` 存在且非空。
- `name` 存在且非空。
- `filesystem` 规则的 `paths` 在规范化之后不包含 `..`。
- 每个 `notifications.redaction.extra_patterns` 条目都能编译为 Go 正则表达式。
- 没有 `require_prior` 的 `conditions.time_window` 会作为加载硬错误被拒绝。
- 同一作用域的配置块会合并；它们之间的 `rate_limit` 或 `limits` 不一致属于加载错误。

**非致命警告**会在加载时记录，并由 `vanzik validate` 打印（输出到 stderr，以 `WARN:` 为前缀）；策略仍会加载：

- 出现在多个配置块中的作用域：这些配置块已被合并（参见[规则集与作用域](#规则集与作用域)）；
- 不是内置名称、但与某个内置名称只差一两处编辑的作用域名称（`shel`、`filesytem`、`Shell`）：其规则只适用于作用域拼写完全相同的请求，因此几乎总是拼写错误；
- 带有 `paths` 但没有 `action` 的规则：只有当规则的 `action` 等于请求的 action 时才会比较路径，因此其路径永远不会匹配任何内容（allow 什么也不允许，deny 什么也不拒绝）。请添加 `action: read`、`write` 或 `delete`；
- 包含 `/` 但不含 `**` 的规则路径模式（例如 `/workspace/*`）：其单个 `*` 会跨越 `/` 并递归匹配（`/workspace/a/b/secret.env`），通常比预期更宽。如果你想表达的是一层，请改用 `**`（按段匹配）。参见[单星号 `*` 会跨越 `/`](#单星号--会跨越-)。

除上述内容之外，**没有**其他 schema 验证：字段名的拼写错误会被 YAML 解码器静默忽略。编辑之后请务必运行 `vanzik validate --policy <file>`；请将 `vanzik validate --strict` 接入 CI，针对你发布的每个策略文件运行，使警告导致构建失败。

---

## 测试策略

`validate` 告诉你策略可以加载。它不会告诉你，在有人放宽了某条 allow 规则之后，策略是否仍会阻止 `rm -rf /`。为此请编写测试用例：示例操作，以及每个操作必须得到的裁决。`vanzik test` 会针对策略运行它们，无需服务器。

将测试用例放在名称以 `_test.yaml`（或 `_test.yml`）结尾的文件中，可以放在策略旁边，也可以放在单独的目录中。对于以下策略：

```yaml
# policy.yaml
version: "1"
name: "example"
rules:
  - scope: shell
    require_approval:
      - pattern: "rm -rf *"
    allow:
      - pattern: "ls *"
      - pattern: "make test"
      - pattern: "make deploy"
        conditions:
          - require_prior: "make test"
            time_window: 1h
  - scope: network
    deny:
      - domain: "*.production.internal"
        message: "Production access needs a change ticket"
    allow:
      - domain: "api.github.com"
```

测试用例可以是：

```yaml
# policy-tests/shell_test.yaml
policy: ../policy.yaml           # relative to this file
tests:
  - name: listing files is allowed
    request: {scope: shell, command: "ls -la", agent_id: dev}
    expect: ALLOW

  - name: rm -rf hidden after a semicolon still needs approval
    request: {scope: shell, command: "ls /tmp; rm -rf /", agent_id: dev}
    expect: REQUIRE_APPROVAL
    expect_rule: "require_approval:shell:rm -rf *"

  - name: production hosts are blocked
    request: {scope: network, domain: db.production.internal, agent_id: dev}
    expect: DENY
    expect_reason_contains: "Production access"

  - name: deploy is allowed once the tests ran
    prior: [{scope: shell, command: "make test", agent_id: dev}]
    request: {scope: shell, command: "make deploy", agent_id: dev}
    expect: ALLOW

  - name: deploy without a test run is not allowed
    request: {scope: shell, command: "make deploy", agent_id: dev}
    expect: DENY
```

```bash
vanzik test policy-tests/
```

测试用例可以检查的内容：

- `expect`：决策，`ALLOW`、`DENY` 或 `REQUIRE_APPROVAL`。必需。
- `expect_rule`：裁决的确切 `matched_rule`，例如 `require_approval:shell:rm -rf *`。其中的 `*` 是规则名称的一部分，不是通配符。默认拒绝没有规则，请改为检查其理由。
- `expect_reason_contains`：理由中必须包含的文本，例如某条规则的 `message`。

`prior:` 列出视为刚刚被允许的操作，以便满足 [`require_prior`](#条件) 条件。它们会针对其所指名的智能体和作用域进行记录。

每个用例都在全新的引擎上运行：在一个用例中以某个 `session_id` 花费的成本不会计入下一个用例。限流不在测试范围内，因为它由服务器应用，而不是由策略引擎应用。测试文件中拼写错误的键会报错，而不会变成一个悄悄什么也不检查的用例。

按智能体覆盖可以通过将 `agent_id` 设置为该智能体的名称来测试，也可以使用钩子用例（见下文）。本仓库中各策略的测试用例位于 [`configs/tests/`](../../configs/tests/)；它们涵盖入门策略的沙箱规则、复合 shell 命令，以及经由钩子的每个编程智能体配置块。完整的标志与输出参考：[`CLI.md` § `vanzik test`](CLI.md#vanzik-test)。

### 测试编程智能体的工具调用

测试用例可以给出编程智能体的工具调用，而不是请求。`hook:` 指明智能体（`claude-code`、`cursor`、`gemini-cli` 或 `codex`），`input:` 是该智能体发送给 [`vanzik hook`](CODING_AGENTS.md) 的调用，以 YAML 书写：

```yaml
  - name: Claude Code sudo needs approval
    hook: claude-code
    input: {tool_name: Bash, tool_input: {command: "sudo ls"}}
    expect: REQUIRE_APPROVAL

  - name: a patch is denied when one of its files is a system file
    hook: codex
    input:
      tool_name: apply_patch
      tool_input:
        command: |
          *** Begin Patch
          *** Update File: /home/alice/project/main.go
          @@
          -a
          +b
          *** Add File: /etc/cron.d/job
          +* * * * * root true
          *** End Patch
    expect: DENY
```

该输入会经过与真实钩子相同的代码，因此测试用例既检验调用会变成哪些请求，也检验策略的裁决。这些请求带有智能体自身的 `agent_id`，因此适用该智能体的配置块。

- 输入会原样传递。请写出钩子读取的键：Claude Code、Gemini CLI 和 Codex 为 `tool_name` 和 `tool_input`；Cursor 还需要 `hook_event_name`（`beforeShellExecution`、`beforeMCPExecution`、`beforeReadFile` 或 `preToolUse`），因为各事件的输入不同。[`CODING_AGENTS.md` § 检查哪些内容](CODING_AGENTS.md#检查哪些内容)列出了这些工具。
- 请使用绝对路径。相对路径会与输入的 `cwd` 拼接，而后者因机器而异。
- 一次调用可能变成多项检查：Codex 补丁每个文件一项，Gemini CLI 的 `web_fetch` 每个 URL 一项。每一项都会检查，并以最严格的裁决为准，与钩子中相同：拒绝优先于审批，审批优先于允许。`expect_rule` 和 `expect_reason_contains` 适用于该裁决。
- 如果输入是钩子不检查的（其他工具、其他事件）或无法读取的，用例会失败并给出原因。这样的用例什么也测试不了。
- `prior:` 的用法与请求相同。请在其中指明智能体：`agent_id: claude-code`。
- 一个用例要么给出 `request:`，要么给出 `hook:` 和 `input:`。其他任何情况，或未知的钩子名称，都属于加载错误。

### 在 CI 中

`vanzik test` 在所有用例通过时以 `0` 退出，有用例失败时以 `1` 退出，测试文件或策略无法加载时以 `3` 退出，因此 CI 步骤会自行失败。使用 `--output junit` 时，它会输出 JUnit XML，供 CI 测试报告查看器使用。

GitHub Actions 作业示例：

```yaml
# .github/workflows/policy.yml
name: Policy
on: [push, pull_request]

jobs:
  policy:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: stable
      - name: Install vanzik
        run: go install lictorate.com/vanzik/v2/cmd/vanzik@latest
      - name: Validate the policy
        run: vanzik validate --strict policy.yaml
      - name: Test the policy
        run: vanzik test --strict policy-tests/
```
