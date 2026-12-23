# 磁盘文件格式

[English](../FILE_FORMATS.md) | **简体中文**

Vanzik 会在少数几处将状态持久化到磁盘。它写入的每个文件都带有 schema 版本，使版本为 `N` 的读取方能够判断所看到的是它能理解的数据、仍可处理的旧版本数据，还是必须拒绝的较新版本数据。

本文档是这些格式的契约。如果你添加了新的磁盘产物，请在同一个提交中将其添加到此处。

## 版本控制规则

1. **审计日志带有 `schema_version` 头记录。** 有少数文件不带：重放检查点、`vanzik.db` 存储（其 schema 由下文的幂等 DDL 管理）、代理的 `--fail-audit-log`、`--notify-spool` 文件和 `--audit-overflow-path` 溢出文件。后三者保存的是普通的 `audit.Entry` 或事件 JSON 行。
2. **读取方容忍 `N-1`。** schema 为 `N` 的服务器必须能够读取上一个主要的磁盘格式。如果可以读取，则升级是透明的；如果需要重写旧格式，服务器会在启动序列的其余部分开始之前，运行 `pkg/migrate/` 中已注册的迁移。
3. **读取方以明确的消息拒绝 `N+1`。** 如果文件由较新的服务器写入，较旧的服务器会以状态 1 退出，并给出：`audit file <path> has schema_version=<N+1>; this binary understands up to <N> — upgrade the binary or downgrade the file`；不会静默降级，也不会尽力解析。
4. **Schema 版本是单调递增的整数。** 它们不是 semver；`schema_version: 2` 表示“磁盘格式的第二次迭代”，与引入它的发布版本无关。
5. **提升 schema 版本是一项审慎的操作。** 它需要：(a) `pkg/migrate/vNNN_to_vMMM/` 下的新迁移；(b) `docs/DEPRECATIONS.md` 中针对旧格式的条目，并给出移除目标；(c) CHANGELOG 说明。

## 当前的磁盘产物

### `audit.jsonl` — 审计日志

默认路径：`audit.jsonl`（CLI `--audit-log`）。JSON-Lines，每行一条记录，仅追加，模式 `0600`。

| schema_version | 发布版本 | 形态 |
|---|---|---|
| 1（无头） | v0.3.x、v0.4.0 | 第一行是一条 `audit.Entry` 记录。没有头。 |
| 2 | v0.4.1 起 | 第一行是元记录：`{"_meta": {"schema_version": 2, "created_at": "...", "segment_id": "...", "rotated_from": "..."}}`。其余各行为 `audit.Entry` 记录，每行一条。 |

**元记录字段。** `created_at` 是文件的创建时间（RFC 3339，UTC）。`segment_id`（新增字段）是标识此文件的 32 个随机十六进制字符；较旧的文件没有它。`rotated_from` 是此文件所接续的归档的**基本名称**（例如 `audit.jsonl.20261010T120000Z.gz`），在链的起始文件上省略。

**读取方契约。** 读取方会预读第一个非空行：
- 如果它包含 `_meta.schema_version == 2`，则正常读取。
- 如果它包含 `_meta.schema_version >= 3`，则以上述升级消息拒绝启动。
- 如果它不包含 `_meta`，但是一条 `audit.Entry`（具有 `timestamp` 和 `request`），则假定为 schema 1，并调用 `v040_to_v041` 迁移（参见 `pkg/migrate/`），该迁移在 2.x 中仍随附。迁移会就地重写文件并加上头，同时将原文件保留在 `<path>.v040-backup`，该备份会一直保留（见下文）。

**损坏的元记录。** 如果第一个非空行可解析为 JSON，但既没有 `_meta`，也不具备 `audit.Entry` 的形态，则服务器拒绝启动。第一行**之后**的损坏行会被静默跳过。

**`Entry.Transport` 字段（新增字段，schema_version 保持为 2）。** 每条 `audit.Entry` 都带有顶层的 `transport` 字符串，标识该条目由哪条集成路径产生：

| 值 | 来源 |
|---|---|
| `"sdk"` | 直接的 `/v1/check` 调用方：Python SDK、TypeScript SDK、框架适配器、自行编写的 HTTP 客户端 |
| `"mcp_gateway"` | `vanzik-mcp-gateway` 二进制文件 |
| `"llm_api_proxy"` | `vanzik-llm-proxy` 二进制文件 |
| `"claude_code"` | `vanzik hook claude-code`，Claude Code 的钩子 |
| `"cursor"` | `vanzik hook cursor`，Cursor 的钩子 |
| `"gemini_cli"` | `vanzik hook gemini-cli`，Gemini CLI 的钩子 |
| `"codex_cli"` | `vanzik hook codex`，Codex CLI 的钩子 |
| （省略 / 空字符串） | 来自早于该字段的写入方的条目；读取方在过滤时应将其视为 `"sdk"` |

该字段纯粹是新增的：schema_version 仍为 `2`。较旧的读取方会忽略未知的顶层键而不报错。写入方必须在每个新条目上设置 `Transport`；中央服务器的 `/v1/check` 处理程序依据传入请求中的 `meta["transport"]` 写入它，该字段不存在时默认为 `"sdk"`。依据此格式实现的外部审计消费方必须容忍旧数据中缺少该字段，并且在重新序列化条目时应当原样保留它。

**`request.parent_session_id`（新增字段，schema_version 保持为 2）。** 条目的 `request` 是所收到的 `/v1/check` 请求，因此当调用方发送了可选的 `parent_session_id`（[WIRE_PROTOCOL](WIRE_PROTOCOL.md)）时，它会带有该字段：即启动此条目的 `session_id` 的会话。为空时省略，因此它绝不会改变不含该字段的条目的字节或封存哈希。`GET /v1/sessions` 会将其与 `request.meta.subagent` 一同读取，用于对会话分组。

**已封存的日志（新增内容，schema_version 保持为 2）。** 使用 `vanzik server --audit-seal` 时，日志是一条可由 `vanzik audit verify` 检查的哈希链。封存不是加密：条目仍然可读。关闭封存时，下列字段都不会写入。

每个已封存的条目都以三个字段结尾，它们始终位于最后并按以下顺序排列：

| 字段 | 含义 |
|---|---|
| `seq` | 第一个已封存的条目为 `1`，此后每个条目加一。它跨越轮转和重启持续计数。 |
| `prev_hash` | 前一个条目的 `hash`。在链的第一个条目（`seq` 1）上省略。 |
| `hash` | 64 个小写十六进制字符，按下文方式计算。 |

`_meta` 行会增加四个字段：

| 字段 | 含义 |
|---|---|
| `seal` | 此行之后的条目如何封存：使用 `--audit-seal-key-file` 时为 `{"alg":"hmac-sha256","key_id":"<16 hex>"}`，否则为 `{"alg":"sha256"}`。`key_id` 是 SHA-256(key) 前 8 个字节的十六进制值。它标识密钥而不泄露密钥。 |
| `chain_prev` | 此行之前最后一个已封存条目的 `hash`。在轮转时写入的头中，这就是归档的最后一个条目，正是它将各文件链接起来。没有时省略。 |
| `chain_seq` | 该条目的 `seq`。 |
| `node_id` | 写入方服务器的 `--node-id`。 |

`_meta` 行也可能出现在文件中间。当服务器以开启封存的方式启动而活动文件已经存在时，会追加一行；它说明其后的条目如何封存。无论 `_meta` 行位于何处，读取方都会跳过。首次开启封存时文件中已有的条目保持未封存状态，链在它们之后从 `seq` 1 开始。关闭封存后再次开启会开始一条新链，`verify` 会将其报告为损坏。

**哈希规则。** 取写入时的条目行，不含换行符。移除末尾的 `,"hash":"<64 hex>"}` 并追加 `}`。所得结果即为正文。`hash` 是 HMAC-SHA256(key, body) 的十六进制值；没有密钥时为 SHA-256(body) 的十六进制值。密钥是密钥文件的内容，并去除首尾空白字符。不会重新编码任何内容，因此任何语言都可以逐字节地检查一行。

完整示例（没有密钥）。以下行

```
{"timestamp":"2026-10-01T12:00:00Z","session_id":"s1","agent_id":"bot","request":{"scope":"shell","command":"ls"},"result":{"decision":"ALLOW","reason":"ok"},"duration_ms":1,"seq":1,"hash":"278a4467f2999e6ef5146da29743b304f7f309fde7f36676b5a976c5ba434c8d"}
```

的正文为

```
{"timestamp":"2026-10-01T12:00:00Z","session_id":"s1","agent_id":"bot","request":{"scope":"shell","command":"ls"},"result":{"decision":"ALLOW","reason":"ok"},"duration_ms":1,"seq":1}
```

而 `printf '%s' "$body" | sha256sum` 打印 `278a4467f2999e6ef5146da29743b304f7f309fde7f36676b5a976c5ba434c8d`。如有密钥，请改用 `openssl dgst -sha256 -hmac "$(cat audit-seal.key)"`。下一个条目带有 `"seq":2,"prev_hash":"278a4467f2999e6ef5146da29743b304f7f309fde7f36676b5a976c5ba434c8d"`。

**已脱敏的值。** 使用 `serve --audit-redact`（默认）时，请求字段和理由中形似机密的子串会在写入条目之前替换为 `[REDACTED]`，参见 [OPERATIONS § 审计脱敏](OPERATIONS.md#审计脱敏)。条目形态和 `schema_version` 不变；现有文件不会被重写。

### `<audit-log>.replay-checkpoint` — 审计重放检查点

默认路径：`<audit-log>.replay-checkpoint`，例如 `audit.jsonl.replay-checkpoint`。单条 JSON 记录，以原子方式写入（临时文件 + 重命名）：由服务器在启动重放完成后写入；在文件审计后端上，还由审计日志记录器在每次轮转之后（清理旧归档之前）以及关闭时写入。`vanzik migrate --reset-checkpoint` 和 v0.4.0 → v0.4.1 迁移会删除的正是此文件；它没有 schema 版本信封。

| 发布版本 | 形态 |
|---|---|
| v0.4.1 – v1.0.0 | `{"offset": <bytes>, "audit_size": <bytes>}` |
| v1.1.0+ | `{"offset": <bytes>, "audit_size": <bytes>, "file_id": "<live file's identity>", "counts": {"total": N, "allow": N, "deny": N, "require_approval": N}}` |
| v1.4.0+，已封存的日志 | v1.1.0 形态加上 `"last_seq": N, "last_hash": "<hex>"` |

`last_seq` 和 `last_hash`（仅限已封存的日志，否则省略）是写入检查点时封存链的链头。启动时，日志记录器会将它们与活动文件的末尾进行比较。如果文件在它们之前就已结束，则会记录 `WARNING`（可能被截断），并使 `vanzik_audit_seal_tail_mismatch_total` 递增；服务器仍会启动。

`file_id` 说明 `offset` 指的是哪个活动文件；对于无头文件，它不存在。它是文件的 `_meta.segment_id`；对于没有该字段的文件，则是其 `_meta.created_at`，因此较旧的检查点仍能匹配。（仅凭 `created_at` 可能重复：在粗粒度的时钟上，接连快速创建的两个文件可能具有相同的值，重放就会在错误的文件中恢复。不认识 `segment_id` 的二进制文件找不到匹配的文件，会重放仍可到达的一切，并沿用 `counts`。）`counts` 是截至 `offset` 的累计决策总数：下次启动时会用它初始化 `vanzik_checks_total` 及其同类指标，并且只重放此后写入的条目，计数器正是以此方式在重启后得以保留。没有 `counts` 的检查点仍会被接受，并触发一次对活动文件的完整重放以建立总数。总数从首个写入检查点的启动开始计算；在该次启动之前就已存在的归档不会被扫描。

启动时：`file_id` 匹配则从 `offset` 处恢复。不同则表示日志在此期间发生过轮转，初始化程序会沿 `_meta.rotated_from` 回溯各归档（gzip 或未压缩），直到检查点所在的分段，从 `offset` 处重放该分段，并从头重放每个更新的分段；如果该分段已被清理，则重放仍可到达的一切，并沿用 `counts`。由于日志记录器在每次轮转时都会重写检查点，检查点所在的分段在正常关闭之后始终是当前的活动文件，在崩溃之后最多落后一次轮转，清理无法使其失去依托。缺失、损坏或因截断而过时的检查点绝不会阻止启动，而是触发对活动文件的完整重放。如需显式强制执行，请使用 `vanzik migrate --reset-checkpoint --audit-log <path>`，或删除该文件。

### `<audit-log>.<timestamp>[.gz]` — 已轮转的审计文件

#### 已轮转文件的头

由日志记录器按大小触发轮转。归档命名为 `<audit-log>.<timestamp>`，使用 `20060102T150405Z`，因此字典序即为时间顺序，清理时对名称排序而无需解析。该格式的分辨率为一秒，因此一秒内多次轮转的突发情况会两次计算出相同的名称。每当时钟读数等于或早于磁盘上最新归档的时间时，轮转程序会选取比该归档晚一秒的名称，因此名称可能略晚于其实际轮转的时刻，但绝不会落在现有归档上，也绝不会重用因清理而释放的名称：名称顺序始终是写入顺序，`audit verify` 依赖于此。每个文件都带有 schema 2 的头。日志记录器轮转时，会将活动文件重命名为归档名称，并启动一个新的活动文件，其 `_meta.rotated_from` 保存该归档的基本名称，因此每个文件都指向其前一个文件。压缩只应用于已轮转的文件；活动文件保持未压缩，以使追加保持低开销。启动重放会沿 `_meta.rotated_from` 反向遍历该链，直到到达重放检查点的 `file_id` 所标识的分段。在已封存的日志上，新头的 `chain_prev` 和 `chain_seq` 指明归档的最后一个条目；`vanzik audit verify` 以同样的方式沿 `rotated_from` 前进，并检查每个链接是否成立。当清理移除了最旧的文件时，剩余的最旧文件仍指明最后一个被清理的条目，`verify` 会报告该链在其之后开始。

### `.v040-backup` — 一次性回滚产物

默认路径：`<audit-log-path>.v040-backup`。由 v0.4.0 → v0.4.1 迁移创建，模式为 `0600`。它是迁移前无头审计文件的逐字节副本，保留它是为了让运维人员可以用此文件覆盖迁移后的文件，从而降级到 v0.4.0。

生命周期：在迁移时写入，此后保持不变。该迁移和此备份约定仍在二进制文件中。在 `docs/DEPRECATIONS.md` 中以 `audit.backup.v040` 跟踪。希望长期保留备份的运维人员仍应将其复制到服务器之外。

### `vanzik.db`（+ `-wal` / `-shm` 附属文件）— 持久运行时存储（v0.6+）

默认路径：`<data-dir>/vanzik.db`（CLI `--data-dir`，默认 `.`；或显式的 `--store-dsn`）。采用 WAL 模式的 SQLite，除非使用 `--persist=false`，否则在首次运行时自动创建。模式 `0600`：该文件及其附属文件在创建时仅限所有者访问，权限更宽松的现有文件或附属文件会在每次打开时收紧。

各表（`pkg/store/sqlite.go`）：`approvals`（包括一次性消费标记 `consumed_at`，以及处理者列 `resolved_via` / `resolved_from`）、`rate_buckets`、`session_costs`、`policies`，均以租户为键；使用 `--audit-backend=store` 运行时还有 `audit_entries`（带有 `parent_session_id` 和 `subagent` 列，在首次针对缺少这些列的存储启动时就地添加；较旧的行读出为空。其上的两个索引会针对已有的行构建一次：SQLite 在该次启动期间构建它们，启动会记录 `building index … on audit_entries (about N rows)`，在有数百万行时可能需要数秒；PostgreSQL 则在服务器运行期间，用 `CREATE INDEX CONCURRENTLY` 在后台构建，每次一个副本。没有这些索引，审计和会话查询仍可工作，只是更慢）；以及多节点对账表 `rate_consumption` / `cost_consumption`（按节点的消耗行；仅在 PostgreSQL 后端上填充）。后台同步器以 ≥1 s 的间隔刷写内存状态，并在启动时恢复；存储绝不在 `/v1/check` 热路径上。

Schema 管理与上述 JSONL 产物不同：没有 `_meta`/`schema_version` 记录；`SQLiteStore.Migrate` 在打开时应用幂等的 `CREATE TABLE IF NOT EXISTS` DDL，并对表首次发布之后引入的列（例如上述审批列）使用带防护的新增式 `ALTER TABLE`。备份该文件时请停止进程，或使用 `sqlite3 .backup`；在写入过程中仅复制 `vanzik.db`（不含其 `-wal` 附属文件）可能产生残缺的快照。

**PostgreSQL 变体。** 使用 `--store-dsn postgres://…` 时，相同的 schema 位于 PostgreSQL 中（`pkg/store/postgres.go`，仅有方言差异），没有本地数据库文件；请使用你常用的 PostgreSQL 工具进行备份。多个副本共享它；每个副本将自己的行写入以 `--node-id` 为键的消耗表。

## 有意不写入磁盘的内容

- **会话令牌。** 仅存储在内存中（`pkg/proxy/auth.go`）。服务器重启会使所有仪表盘会话失效。

只要开启了 `--persist`（默认），审批队列、限流桶和会话成本核算就位于 `vanzik.db`（见上文）中。使用 `--persist=false` 时，它们在内存中，按进程独立，重启后丢失。

## 看起来像版本号的非版本标识符

并非所有看起来像版本号的内容都跟随发布版本。在此列出，以免有人误改：

- **`pkg/notify/notify.go` — `User-Agent: Vanzik/2.0`。** 这是 webhook 通知器发送的 HTTP 客户端协议标识符。它固定为 `2.0`，代表 webhook 载荷契约，而不是服务器发布版本。除此之外，只有当出站 webhook 载荷形态以下游消费方必须加以区分的方式发生变化时，它才会改变，与 Vanzik 的发布节奏无关。不要将它添加到 `scripts/bump-version.sh`。
- **`plugins/python/vanzik/adapters/mcp.py` — `MCP_PROTOCOL_VERSION`。** 固定为与客户端协商的 MCP 协议版本（例如 `"2024-11-05"`），而不是 Vanzik 发布版本。这是 Model Context Protocol 规范的版本，只有当 MCP 规范变动时才会变动。不要添加到 `scripts/bump-version.sh`。

如果你添加了另一个此类标识符，请在此明确列出：未来的发布会用 grep 查找零散的 `X.Y.Z` 字符串，没有记录的标识符看起来会像是缺陷。
