# Vanzik 策略配置参考

[English](../CONFIG.md) | **简体中文**

本文是 Vanzik 策略 YAML 文件中**非规则**键的参考，即 `proxy:` 和 `notifications:` 这两类服务端可调参数，包括每个键的默认值、验证规则和运行时作用。规则级字段（`scope`、`allow`、`deny`、`require_approval`、`pattern`、`paths`、`domain`、`action`、`conditions`、`rate_limit`、`limits`、`tool_scope_map`）在 [`POLICY_REFERENCE.md`](POLICY_REFERENCE.md) 和 `configs/` 下的示例中介绍。

此处列出的每个键都是可选的：未设置的键会回退到编译时默认值，因此策略文件可以一个都不写。`version` 和 `name` 仍是必需的：缺少它们的文件无法加载（`policy missing required 'version' field`）。[`TUNING.md`](TUNING.md) 介绍何时更改这些键；本文介绍它们的作用。

## 快速参考

```yaml
version: "1"
name: my-policy

# Server-side tunables.
proxy:
  session:
    ttl: "1h"                  # duration; default 1h
  request:
    max_body_bytes: 1048576    # bytes; default 1048576 (1 MiB)
  audit:
    default_limit: 100         # rows returned when ?limit is omitted; default 100
    max_limit: 1000            # hard ceiling on ?limit; default 1000

# Notification dispatcher tunables.
notifications:
  dispatch_timeout: "10s"      # default timeout for webhook/slack; default 10s
  approval_required:
    - type: webhook
      url: "https://hooks.example/approval"
      timeout: "5s"            # optional per-target override
```

## `proxy`

适用于 HTTP 接口本身的服务端可调参数，与策略评估无关。所有字段都是可选的。

### `proxy.session.ttl`

| | |
|---|---|
| **类型** | 时长（Go `time.ParseDuration`） |
| **默认值** | `1h` |
| **影响** | 仪表盘会话 cookie 的有效期 |
| **验证** | 必须能正确解析且 `> 0`。无效值会导致策略加载失败。 |

控制 `/auth/login` 成功后 `vanzik_session` cookie 的有效时长。较短的值会迫使仪表盘操作员更频繁地重新进行身份验证；较长的值会减少登录的麻烦，但会延长失窃笔记本电脑可用于处理审批的时间窗口。配套的 `vanzik_csrf` cookie 以相同的过期时间签发。

### `proxy.request.max_body_bytes`

| | |
|---|---|
| **类型** | 整数（字节） |
| **默认值** | `1048576`（1 MiB） |
| **影响** | `POST /v1/check` 对请求体的接受 |
| **验证** | `0`（或未设置）表示使用默认值；负值会导致策略加载失败。 |

限制 `/v1/check` 请求体的大小。超过此值的请求会收到 HTTP `413 Request Entity Too Large`，同时写入一行包含来源、`Content-Length` 和有效上限的警告日志，并使 Prometheus 计数器 `vanzik_request_rejected_total{reason="body_too_large"}` 递增。在敌意环境中，如果较小的请求面属于威胁模型的一部分，请调低该值；只有当合法智能体确实会产生很大的 `meta` 载荷时才调高。

### `proxy.audit.default_limit`

| | |
|---|---|
| **类型** | 整数（行数） |
| **默认值** | `100` |
| **影响** | 省略 `?limit=` 时的 `GET /v1/audit` |
| **验证** | `0`（或未设置）表示使用默认值；负值会导致策略加载失败。必须 `<= proxy.audit.max_limit`。 |

调用方未传入 `?limit=` 时 `/v1/audit` 返回的行数。它只影响省略 `?limit=` 的调用方，例如直接使用 `curl`：仪表盘始终发送 `limit=200`，`vanzik audit` 始终发送其 `--limit`（默认 50），而 SDK 不调用 `/v1/audit`。

### `proxy.audit.max_limit`

| | |
|---|---|
| **类型** | 整数（行数） |
| **默认值** | `1000` |
| **影响** | `GET /v1/audit` 中 `?limit=` 的上限 |
| **验证** | `0`（或未设置）表示使用默认值；负值会导致策略加载失败。必须 `>= proxy.audit.default_limit`。 |

`?limit=` 的硬上限。请求超过此值的客户端会收到此数量的行（静默截取到上限，而不是拒绝）。设置该上限是为了防止调用方传入 `?limit=2147483647` 而引发对审计文件的无界扫描。

## `notifications`

除 `approval_required`、`on_deny` 和 `redaction`（[POLICY_REFERENCE § 通知](POLICY_REFERENCE.md#通知)）之外，`notifications` 部分还接受以下超时设置。

### `notifications.dispatch_timeout`

| | |
|---|---|
| **类型** | 时长 |
| **默认值** | `10s` |
| **影响** | webhook 和 Slack 通知器使用的 `http.Client.Timeout` |
| **验证** | 必须能正确解析且 `> 0`。 |

webhook 和 Slack 目标的默认单次通知 HTTP 超时。console 和 log 通知器会忽略它，因为它们是同步且本地的。调低该值，可避免缓慢的 webhook 在整整 10s 内占用分发器的工作协程。

### `notifications.approval_required[].timeout`, `notifications.on_deny[].timeout`

| | |
|---|---|
| **类型** | 时长 |
| **默认值** | 继承 `notifications.dispatch_timeout` |
| **影响** | 该特定目标的 `http.Client.Timeout` |
| **验证** | 如果存在，必须能正确解析且 `> 0`。 |

按目标覆盖。当你有一个始终缓慢但可靠的 webhook，而另一个应当快速失败时，请使用它。

## 与热重载的交互

策略热重载（始终开启；`--watch` 只是为每次重新加载增加一行日志）会重新解析文件，并切换 `policy.Engine` 的策略指针。**在启动时解析的运行时可调参数不会随重新加载而改变**：`proxy.session.ttl` 和 `proxy.request.max_body_bytes` 被固定到 `Server` 结构体中，而通知分发器中每个通知器的 `http.Client.Timeout` 在构造各客户端时设定。在策略文件中更改这些值后，新值会在下次进程重启时生效。

规则级键（allow/deny/require_approval、限流、成本限制）会实时重新加载。

## 验证错误

`vanzik validate <policy.yaml>` 和 `vanzik server` 运行相同的验证器。失败时会打印出错的 YAML 路径：

```
INVALID: proxy.session.ttl: time: unknown unit "hr" in duration "1hr"
INVALID: proxy.audit.max_limit (50) must be >= proxy.audit.default_limit (200)
INVALID: notifications.dispatch_timeout: must be > 0, got "0s"
```

运维人员可以在 CI 中运行 `vanzik validate`，在错误配置到达服务器之前将其拦下。

## 默认值一览

| 键 | 默认值 | 默认值的定义位置 |
|---|---|---|
| `proxy.session.ttl` | `1h` | `policy.DefaultSessionTTL` |
| `proxy.request.max_body_bytes` | `1048576` | `policy.DefaultMaxRequestBodyBytes` |
| `proxy.audit.default_limit` | `100` | `policy.DefaultAuditDefaultLimit` |
| `proxy.audit.max_limit` | `1000` | `policy.DefaultAuditMaxLimit` |
| `notifications.dispatch_timeout` | `10s` | `policy.DefaultNotifyDispatchTimeout` |

这些常量位于 `pkg/policy/engine.go` 并已导出，因此测试和外部调用方可以引用相同的值，而无需再次硬编码。
