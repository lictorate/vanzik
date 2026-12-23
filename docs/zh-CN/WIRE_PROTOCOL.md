# Vanzik 通信协议 — v1

[English](../WIRE_PROTOCOL.md) | **简体中文**

本文档面向运维人员，描述 Vanzik `/v1/check` 端点的 JSON 通信格式。它是 Vanzik 服务器（Go）与任何客户端 SDK（Python、TypeScript 或第三方）之间的公开契约。

机器可读的规范位于 [`pkg/proxy/schema/v1/schema.json`](../../pkg/proxy/schema/v1/schema.json)（JSON Schema draft-07）。权威的 Go 类型位于 [`pkg/policy`](../../pkg/policy/engine.go)（`ActionRequest`、`CheckResult`），并从 [`pkg/proxy/schema/v1`](../../pkg/proxy/schema/v1/types.go) 作为类型别名重新导出。

## Schema 版本控制

每个响应都带有 `schema_version: "v1"`。请求可以省略它（官方 SDK 就是如此；见下文）。服务器接受以下任意一种：

- 省略 `schema_version` → 默认为 `"v1"`
- `schema_version: "v1"` → 接受
- 任何其他值 → 以 `HTTP 400` 和结构化错误响应体拒绝
  ```json
  {"error":"unsupported schema_version; expected v1","received":"v2"}
  ```

该常量位于 `pkg/proxy.SchemaVersionV1`（Go）和 `pkg/proxy/schema/v1.Version`。

### 演进策略

`v1` 已**冻结**：

1. 绝不移除任何字段。
2. 绝不更改任何字段的 JSON 名称或类型。
3. **可以**在 v1 下添加新的可选字段。SDK 必须容忍未知的响应字段（忽略并透传）。服务器必须容忍未知的请求字段（Go 解码器默认如此）。
4. 破坏性更改会作为单独的 `pkg/proxy/schema/v2` 包发布，并带有自己的 `Version = "v2"` 常量。服务器会通过检查请求中的 `schema_version` 在 v1 与 v2 之间进行协商。

拒绝未知响应字段的严格客户端（需要主动选择的安全加固模式）须自行负责与其服务器协调升级窗口。

## 跨语言契约测试

[`pkg/proxy/schema/v1/testdata/`](../../pkg/proxy/schema/v1/testdata/) 下的同一组夹具由全部三种语言的测试加载。任意两者之间（Go ↔ Python ↔ TypeScript）出现偏差都会使 CI 失败：

| 语言 | 测试文件 |
|----------|-----------|
| Go | `pkg/proxy/schema/v1/types_test.go` |
| Python | `plugins/python/tests/test_wire_format.py` |
| TypeScript | `plugins/typescript/src/__tests__/wire_format.test.ts` |

## `POST /v1/check` 请求 — `ActionRequest`

字段采用 JSON 编码；只有 `scope` 是必需的。

| 字段 | 类型 | 必需 | 说明 |
|------------------|-------------------|----------|-------------|
| `schema_version` | string（`"v1"`） | 可选 | 通信格式版本。为空 → 默认为 `"v1"`；任何其他值 → 400。 |
| `scope` | string | **必需** | 策略规则作用域。内置作用域：`filesystem`、`shell`、`network`、`browser`、`cost`、`data`、`mcp_tool`（由 MCP 网关使用）。策略中定义的自定义作用域同样有效。 |
| `action` | string | 可选 | 操作型作用域的操作动词（例如 `filesystem` 上的 `read`、`write`、`delete`）。 |
| `command` | string | 可选 | `shell` 作用域的 shell 命令字符串。与规则的 `pattern` 匹配。 |
| `path` | string | 可选 | 文件系统路径。服务器会对 `%HH` 进行一次 URL 解码，然后在 `filepath.Clean` 之后拒绝任何 `..` 段。 |
| `domain` | string | 可选 | `network` / `browser` 作用域的主机名。 |
| `url` | string | 可选 | `network` 作用域的完整 URL。 |
| `agent_id` | string | 可选 | 稳定的智能体标识符。用作按智能体覆盖的键和限流的键。 |
| `session_id` | string | 可选 | 使用 `cost.max_per_session` 累计时必需；也是审计 `Query` 的键。 |
| `parent_session_id` | string | 可选 | 启动此会话的会话（对子智能体而言是编排器的会话）。策略不使用它；它记录在审计条目的 `request` 中，使 `GET /v1/sessions` 能够关联父会话与子会话。为空时省略，因此不含它的请求保持不变。 |
| `est_cost` | number ≥ 0 | 可选 | 此操作的预估成本，单位为美元（USD）。`cost` 作用域必需。当其值为 `0` 时，SDK 会丢弃此字段，以避免不必要的 cost 作用域评估。 |
| `meta` | object<string,string> | 可选 | 以字符串为键的自由形式元数据。会转发给通知器和审计日志；可能会被 `notify.DefaultRedactor` 脱敏。有一个键用于绑定审批：`args_digest`，即 LLM API 代理和 MCP 网关所发送的、对工具名和参数计算的 HMAC-SHA256 的十六进制值。如果创建审批的请求带有它，则携带该 `approval_id` 的重试只有在 `args_digest` 相同时才会得到认可；否则会重新评估。SDK 请求不发送它，其审批的绑定方式与之前相同。 |

### 示例

```json
{
  "schema_version": "v1",
  "agent_id": "test-agent-001",
  "session_id": "sess-abc",
  "scope": "shell",
  "command": "ls -la",
  "meta": {"source": "ci-fixture"}
}
```

这是位于 [`pkg/proxy/schema/v1/testdata/sample_request.json`](../../pkg/proxy/schema/v1/testdata/sample_request.json) 的权威夹具。

## `POST /v1/check` 响应 — `CheckResult`

| 字段 | 类型 | 是否始终设置 | 说明 |
|------------------|-------------------|------------|-------------|
| `schema_version` | string（`"v1"`） | 是 | 服务器发出的通信格式版本。 |
| `decision` | enum | 是 | `"ALLOW"`、`"DENY"`、`"REQUIRE_APPROVAL"` 之一。 |
| `reason` | string | 是 | 供人阅读的说明。其稳定程度足以用于日志聚合，但不属于策略契约，措辞可能演变。 |
| `matched_rule` | string | 通常 | 产生该决策的规则的标识符（例如 `"allow:shell:ls"`、`"deny:filesystem:path_traversal"`、`"deny:ratelimit:shell"`）。仅在不对应单条规则的合成结果上为空。 |
| `approval_id` | string | 在 `REQUIRE_APPROVAL` 时，以及在重放审批所返回的 `ALLOW` / `DENY` 上（`matched_rule` 为 `allow:approved` / `deny:approved`）；其他情况下省略 | 格式：`ap_` 后跟 32 个十六进制字符。传递给 `/v1/approve/{id}`、`/v1/deny/{id}`、`/v1/status/{id}`。 |
| `approval_url` | string (URL) | 仅当 `decision == REQUIRE_APPROVAL` 时 | 客户端可以呈现给人工审核者的绝对 URL。 |

### 示例

```json
{
  "schema_version": "v1",
  "decision": "ALLOW",
  "reason": "matched allow rule",
  "matched_rule": "allow:shell:ls"
}
```

这是位于 [`pkg/proxy/schema/v1/testdata/sample_result.json`](../../pkg/proxy/schema/v1/testdata/sample_result.json) 的权威夹具。

## 向后兼容规则

这些规则适用于对 v1 的每一项更改，无论由谁提出：

- **绝不移除字段。** 即使是未使用的字段也会保留在通信中：今天读取它们的客户端，升级后必须仍能读取。
- **绝不更改字段的类型。** `string` 字段保持 `string`；`number` 保持 `number`。可空性不变。
- **绝不更改字段的 JSON 名称。** 重命名作为 v2 发布。
- **允许新的可选字段。** 它们必须默认不存在（Go 一侧为 `omitempty`；Python 和 TS 采用等效做法）。在新字段不存在或未知的情况下，现有 SDK 版本必须继续正常工作。
- **必需字段保持必需。** 添加新的必需字段属于破坏性更改，必须等到 v2。
- **决策枚举保持封闭。** 向响应决策添加 `REVIEW` 或 `RATE_LIMITED`，对每个依据该值进行分支的客户端都是破坏性更改。请改用现有的值加上 `matched_rule` 的细分（例如 `deny:ratelimit:shell`）。

## SDK 行为

两个官方 SDK（Python 和 TypeScript）发出的请求体，其键集合都是 v1 schema 的子集。具体来说：

- 它们发出 `snake_case` 的 JSON 键（Go 服务器对名称要求严格）。
- 当 `est_cost` 的值为 `0` 时，它们会丢弃该字段。
- 它们目前**不**发出 `schema_version`；由服务器填入默认值。这是一项有文档说明的优化：为每个请求添加 `schema_version: "v1"` 不会产生任何效果，并且向前兼容。
- 当服务器不可达时，两者默认都是 fail-closed（DENY 决策，Python 的理由为 `reason: "Vanzik unreachable (deny): …"`，TypeScript 的为 `"Vanzik unreachable: …"`）。对于威胁模型将 Vanzik 视为尽力而为的调用方，两者都接受 fail-open：Python 中为 `Guard(fail_mode="allow")`，TypeScript 中为 `failMode: 'allow'`。此时决策为 `ALLOW`，理由仍为 `Vanzik unreachable`（Python 的带有 `(allow)`）。

## 相关文档

- [`API.md`](API.md)：端点参考（HTTP 方法、状态码、身份验证）。
- [`SDK_PYTHON.md`](SDK_PYTHON.md)：Python SDK 指南。
- [`POLICY_REFERENCE.md`](POLICY_REFERENCE.md)：YAML 策略 schema（与通信 schema 相互独立）。
- [`MIGRATION.md`](MIGRATION.md)：面向运维人员的升级说明。
