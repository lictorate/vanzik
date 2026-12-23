# 合规证据报告

[English](../COMPLIANCE.md) | **简体中文**

`vanzik report` 将审计日志转换为可以交给审计师的报告：Vanzik 在一段时间内作出了哪些决策，记录这些决策的日志是否被更改过，以及这些证据与哪些 SOC 2 标准相关。

**该报告是支持性证据。它不是 SOC 2 报告、认证或审计意见。** 它展示的是审计日志所记录的内容。这些内容能证明什么、是否充分，由审计师决定。

## 生成报告

从审计日志文件生成（默认）。这也会像 `vanzik audit verify` 那样验证封存链。没有 `--key-file` 时，使用密钥封存的日志仍会接受除哈希之外的每项检查（封存之后的每个条目都已封存，`seq` 没有缺口，每个 `prev_hash` 相互衔接），并且报告会说明哈希未经检查：

```bash
vanzik report --since 2026-09-01 --until 2026-10-01 \
  --audit-log /var/lib/vanzik/audit.jsonl \
  --key-file /var/lib/vanzik/audit-seal.key \
  --policy /etc/vanzik/default.yaml \
  --output html --out-file september.html
```

当你无法读取服务器的文件时，从正在运行的服务器生成：

```bash
vanzik report --url https://guard.internal --api-key "$KEY" \
  --since 7d --output json > week.json
```

没有 `--since` 和 `--until` 时，报告涵盖此刻之前的 24 小时。`--since` 为包含边界，`--until` 为不包含边界，因此首尾相接的报告（`--since 2026-09-01 --until 2026-10-01`，然后是 `--since 2026-10-01 …`）绝不会重复计算或遗漏条目。时间可以是 RFC 3339、日期（UTC 午夜），或向前回溯的时长：`90m`、`24h`、`7d`（`d` 为 24 小时；Go 的时长没有“天”这一单位，因此由报告添加）。所有标志：[CLI.md § vanzik report](CLI.md#vanzik-report)。

格式：`md`（Markdown，默认）、`json`（下文的稳定形态）和 `html`（带内联 CSS、不含脚本的单个页面，因此可以原样通过邮件发送或归档）。取自日志的每个值在 Markdown 和 HTML 中都会转义，因此智能体 ID 无法向报告中添加标记，其中的 URL 或地址也不会变成链接。在这两种格式中，控制字符（制表符和换行符除外）以及会重新排列文本的双向控制字符都会替换为 U+FFFD，因此任何值都无法移动终端的光标，也无法显示成其他内容。JSON 会完全按照日志记录保留每个值；其编码器会转义 C0 控制字符。

退出状态：`0` 已写入；`1` 已写入，但审计日志未通过验证；`2` 命令行错误；`3` 无法读取日志、密钥文件、策略文件或服务器。

### 文件或服务器

| | 文件（`--audit-log`） | 服务器（`--url`） |
|---|---|---|
| 读取的条目 | 活动文件以及与其链接的每个已轮转归档（gzip 或纯文本） | `GET /v1/audit`，最旧的在前，分页读取。使用文件后端的服务器只从其活动文件应答，不包括其归档 |
| 租户 | 全部 | 一个：`local` 或 `--tenant-id` |
| 封存链 | 经过验证（对于使用密钥封存的日志，需要 `--key-file`） | 未经验证。链头来自 `GET /v1/audit/head` |
| 无法读取的行 | 计数 | 未知（服务器会跳过它们） |
| API 密钥检查 | 未知 | 经过检查：报告会在不带密钥、不跟随重定向的情况下请求一个条目。401 或 403 表示必须提供；条目的 JSON 列表表示开放；其他任何情况为未知 |
| 策略文件 | `--policy`，否则为 `vanzik server` 会加载的文件 | 仅 `--policy` |

报告会使用 `since` 和 `until` 向服务器请求该时间段，`GET /v1/audit` 自 1.4 起接受这两个参数（它们随会话功能一同引入）。早于它们的服务器会忽略这两个参数；报告会自行去除时间段之外的条目，因此数字相同，并由 `source.outside_period` 说明去除了多少条目。早于 1.4 的服务器也没有 `GET /v1/audit/head`，因此此时的封存状态为 “unknown”。

报告按时间而不是按偏移量分页：每一页从前一页最后一个条目之前的片刻开始，出现两次的条目只计算一次。当文件轮转时，指向服务器活动文件的偏移量就失去了意义。轮转仍会丢失留在旧文件中的条目，因为服务器不再提供它们；对于启用封存的服务器，报告会注意到这一点（之后封存链头会指明一个新文件），并向报告添加警告。如果服务器反复发送同一页，或在读取 50,000 页、1000 万个条目或经过 30 分钟之后，报告会以退出码 3 停止：对于如此大量的数据，请从文件生成报告。

`--url` 不得包含用户名或密码（`http://user:pass@host`）：它们会被写入报告。请使用 `--api-key` 提供密钥。

## 报告包含的内容

- **摘要。** 时间段、报告生成时间、Vanzik 版本、条目的来源，以及策略文件及其 SHA-256。
- **审计日志完整性。** `intact`、`broken`、`not_sealed`、`not_verified`（日志声称已封存，但哈希未经检查：服务器模式，或没有 `--key-file`）或 `unknown`。同时包含封存类型（HMAC 密钥或普通 SHA-256）、最新的封存锚点（seq 和哈希）、读取的文件以及 audit verify 的警告。
- **活动。** 按决策（始终列出 ALLOW、DENY 和 REQUIRE_APPROVAL）、作用域、传输、租户和智能体统计的条目。与其他各处一样，写入时没有传输的条目计为 `sdk`，没有租户的条目计为 `local`。
- **主要规则。** DENY 和 REQUIRE_APPROVAL 决策背后的规则，按计数排列。没有任何规则匹配的 DENY 显示为 `(default deny)`。
- **审批。** 该时间段内送交审批的审批 ID、由人批准的、由人拒绝的，以及没有结果记录的（参见“限制”）。“超时”始终为未知。
- **智能体和会话。** 出现过多少个，以及它们的 ID（按名称排列的前 100 个）。
- **状况检查。** 每项为 `pass`、`warn`、`fail` 或 `unknown`：

  | 检查项 | 判定方式 |
  |---|---|
  | 审计日志已封存 | 只有当链通过验证时才为通过。链断裂时为失败。报告无法验证的封存只是一种声称：可能是任何能够写入该文件的人都可以伪造的 `_meta` 头（警告，在没有 `--key-file` 的情况下读取文件），或服务器的一面之词（未知） |
  | 封存使用密钥 | HMAC-SHA256 只有在使用 `--key-file` 验证之后才为通过；从未经验证的头中读取时为未知。普通 SHA-256 为警告（任何能够写入该文件的人都可以重新计算它） |
  | 封存链已验证 | audit verify 的结果；在服务器模式下为未知 |
  | 封存链之外的条目 | 文件：封存开始之前写入的条目；当链断裂时为失败（断裂之后的内容均不受保护）。服务器：该时间段内没有 `seq` 或 `hash` 的条目 |
  | 无法读取的行 | 文件中不是条目的行，或提前结束的文件 |
  | 日志中的机密信息已掩盖 | 当请求或理由仍匹配 `--audit-redact` 的内置机密模式时为失败。否则为未知：存在已掩盖的值（`[REDACTED]`）而没有未掩盖的机密信息，与掩盖已开启的情况相符，但并非证明，因为智能体自身的文本可能包含该标记；两者都没有时，日志无法显示这一点 |
  | 审计 API 需要 API 密钥 | 服务器模式：`GET /v1/audit` 是否在没有密钥的情况下应答 |

- **控制映射。** 见下文。
- **限制。** 报告无法展示的内容，在报告本身中说明。

## 控制映射

报告将其证据映射到五项 SOC 2 Trust Services Criteria（信任服务标准）。每一行说明报告展示了什么以及位于哪些章节。它从不声称某项标准已得到满足。

| 标准 | 报告展示的内容 | 章节 |
|---|---|---|
| CC6.1 对受保护资产的逻辑访问受到限制 | 智能体操作已根据指明的策略（SHA-256）进行检查；按作用域和智能体统计的允许和拒绝数量 | 摘要、活动、主要规则、状况检查 |
| CC6.6 来自系统边界之外的访问受到控制 | 网络、浏览器、MCP 工具和 LLM 工具调用操作经过了 Vanzik；按作用域和传输统计的放行和阻止内容 | 活动、主要规则 |
| CC7.2 对系统组件进行异常监控 | 每个决策都在审计日志中；日志是否已封存且完整；无法读取的行；未掩盖的机密信息 | 审计日志完整性、活动、状况检查 |
| CC7.3 对安全事件进行评估 | 送交人工审批的操作以及记录在案的决策；阻止了高风险操作的规则 | 审批、主要规则 |
| CC8.1 更改经过授权 | 策略文件的 SHA-256，用于与已批准的更改进行比对；策略送交审批的操作（部署、写入）需要人工同意 | 摘要、审批 |

## 限制

- 报告统计的是审计日志所记录的内容。从未到达 Vanzik 的操作（未接入它的智能体、网关之外的工具）不在其中。
- 当操作送交审批时，审计日志有一个条目；当有人批准或拒绝它时，有一个条目（`matched_rule: approval:resolved:<via>`，包含该调用的身份验证方式和调用方地址，而不是具名的人员）；当智能体带着审批 ID 返回时，还有另一个条目。它不会记录已超时的请求。报告的“已批准”和“已拒绝”计数来自智能体返回时写入的条目，因此“没有结果记录”涵盖已超时的、已作出决定但未重试的、在该时间段之后作出决定的，或仍待处理的请求。处理条目会计入决策总数，而拒绝所对应的规则会显示在拒绝规则之中。
- 策略的 SHA-256 是生成报告时该文件的哈希。日志不会记录每个决策由策略的哪个版本作出；请将策略纳入版本控制，并将该哈希与某次提交对应起来。
- 机密信息检查只使用内置模式，不使用策略的 `notifications.redaction.extra_patterns`。
- 读取文件时：没有文件链接到的归档，以及已被清理的归档（`--audit-max-backups`、`--audit-max-age-days`），不会被读取。正在运行的服务器仍保留在其缓冲区或溢出文件中的条目尚未进入日志。请将归档保留至你的审计期所需的时长。
- 服务器模式：不验证链，不包含文件后端的已轮转归档，并且只涵盖一个租户。
- 验证通过表明日志未被任何没有密钥的人更改；它并不排除最新的条目被截去的可能。对此，请使用 `vanzik audit verify --anchor` 检查已发布的锚点（[OPERATIONS § 封存与锚定](OPERATIONS.md#封存与锚定)）。

## JSON 形态

`--output json` 打印一个对象。其形态在 2.x 中保持稳定：字段只会新增，绝不会重命名或移除。`format_version`（目前为 `1`）只有在这一点不再成立时才会改变。时间为 RFC 3339 UTC。

| 字段 | 含义 |
|---|---|
| `format_version` | `1` |
| `generated_at` | 报告的生成时间 |
| `vanzik_version` | 例如 `"2.0.0 (abc1234)"` |
| `period.since`、`period.until` | 时间段；`since` 为包含边界，`until` 为不包含边界 |
| `source.mode` | `"file"` 或 `"server"` |
| `source.audit_log`、`source.files`、`source.bad_lines`、`source.read_errors` | 文件模式：活动文件、读取的文件（最旧的在前）、不是条目的行、提前结束的文件 |
| `source.server`、`source.tenant`、`source.fetched`、`source.outside_period`、`source.auth_required` | 服务器模式：URL、租户、获取到的不同条目数、因在时间段之外而去除的条目数、审计 API 是否需要密钥（未知时不存在） |
| `source.warnings` | 条目可能不完整的原因，例如在报告读取期间服务器的活动文件发生了轮转 |
| `policy` | `{path, sha256, found}` 或 `null`。`found` 为 `--policy`、`VANZIK_POLICY`、`the default` 或 `found automatically` |
| `integrity.method` | `"verify"` 或 `"seal_head"` |
| `integrity.status` | `intact`、`broken`、`not_sealed`、`not_verified` 或 `unknown` |
| `integrity.summary` | 一句话 |
| `integrity.seals`、`integrity.key_based` | 条目的封存方式，以日志的 `_meta` 头所述为准；未知时 `key_based` 为 `null`。只有当 `status` 为 `intact` 时才得到确认 |
| `integrity.head` | `{seq, hash, segment_id?, at?}`：最新的封存锚点 |
| `integrity.verify` | audit verify 的完整报告，与 `audit verify --output json` 的打印内容相同（文件模式） |
| `activity.entries`、`activity.first_entry`、`activity.last_entry` | 该时间段内的条目及其时间跨度 |
| `activity.decisions` | `[{name, count}]`，ALLOW、DENY、REQUIRE_APPROVAL 在前 |
| `activity.scopes`、`.transports`、`.tenants`、`.agents`、`.deny_rules`、`.approval_rules` | `{distinct, top: [{name, count}]}`：有多少个值，以及出现最频繁的值（作用域和传输为全部，其余为前 10 个） |
| `activity.agents_seen`、`activity.sessions_seen` | `{count, names, truncated}`：按名称排列的前 100 个 ID |
| `activity.redacted_entries`、`activity.unmasked_secret_entries` | 带有已掩盖机密信息的条目，以及带有疑似未掩盖机密信息文本的条目 |
| `activity.unsealed_entries` | 该时间段内没有 `seq` 或 `hash` 的条目 |
| `approvals` | `{requested, approved, denied, no_outcome, timed_out}`；`timed_out` 始终为 `null` |
| `posture` | `[{name, status, detail}]` |
| `controls` | `[{criterion, title, shows, where}]` |
| `limits` | `[string]` |

渲染程序和数值计算位于 `pkg/report` 中，每种格式的黄金文件位于 `pkg/report/testdata/` 中。
