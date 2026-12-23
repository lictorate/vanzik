# Python SDK 深入参考

[English](../SDK_PYTHON.md) | **简体中文**

简短的 [`plugins/python/README.md`](plugins/python/README.md) 的配套文档。本页涵盖出现问题时你需要的细节：故障模式、超时、异常语义、适配器内部机制和测试模式。

PyPI 上的软件包：`vanzik`。导入名称：`vanzik`。在 2.0 之前，该软件包为 `agentguardproxy`，以 `agentguard` 导入（参见 [`MIGRATION.md`](MIGRATION.md#v1x-到-v20)）。

源代码：`plugins/python/vanzik/core.py`（Guard 客户端、异常、常量）、`plugins/python/vanzik/decorators.py`（`@guarded`）和 `plugins/python/vanzik/adapters/*.py`（框架集成）。软件包的 `__init__.py` 会重新导出公共接口面，请始终从软件包根导入。

---

## 目录

- [安装与导入](#安装与导入)
- [环境变量](#环境变量)
- [`Guard` 构造函数详解](#guard-构造函数详解)
- [`check()` 参数指南](#check-参数指南)
- [故障模式语义](#故障模式语义)
- [超时](#超时)
- [`approve`、`deny`、`wait_for_approval`](#approvedenywait_for_approval)
- [异常层次结构](#异常层次结构)
- [`@guarded` 装饰器](#guarded-装饰器)
- [适配器](#适配器)
- [针对模拟服务器进行测试](#针对模拟服务器进行测试)

---

## 安装与导入

```bash
pip install vanzik            # core only
pip install vanzik[langchain]
pip install vanzik[crewai]
pip install vanzik[browser-use]
pip install vanzik[mcp]
pip install 'vanzik[openai-agents]'
pip install vanzik[all]       # everything
pip install vanzik[dev]       # pytest, coverage, etc.
```

```python
from vanzik import (
    Guard, CheckResult, guarded,
    VanzikError, VanzikDenied,
    VanzikApprovalRequired, VanzikApprovalTimeout,
    VanzikAuthError,
)
```

`vanzik.__version__` 是 SDK 的版本字符串，例如 `"1.2.0"`，与它所随附的 `vanzik` 版本相同。

核心 SDK **没有运行时依赖**，只使用标准库（`urllib`、`json`、`dataclasses`、`functools`、`time`）。适配器通过 PyPI 可选依赖引入各自的框架。

---

## 环境变量

| 变量 | 默认值 | 使用者 |
|---|---|---|
| `VANZIK_URL` | `http://localhost:8080` | `Guard(base_url="")` 的回退值。 |
| `VANZIK_API_KEY` | *（空）* | `Guard(api_key="")` 的回退值。在 `/v1/approve/{id}`、`/v1/deny/{id}` 以及 `wait_for_approval` 内对 `/v1/status/{id}` 的每次轮询中，以 `Authorization: Bearer <key>` 发送。 |
| `VANZIK_TENANT_ID` | *（空）* | `Guard(tenant_id=None)` 的回退值。`local` 以外的值会将每个调用路由到 `/v1/t/<tenant>/…`（参见 [`API.md`](API.md#url-系列旧版与租户感知v05)）。 |

显式参数始终优先于环境变量；环境变量始终优先于软件包默认值。服务器和 CLI 的变量：[`CLI.md` § 环境变量](CLI.md#环境变量)。

---

## `Guard` 构造函数详解

```python
Guard(
    base_url: str = "",
    agent_id: str = "",
    timeout: int = 5,
    api_key: str = "",
    fail_mode: str = "deny",   # or "allow"
    tenant_id: Optional[str] = None,
    parent_session_id: Optional[str] = None,   # v1.4
)
```

- `base_url`：会去除末尾的 `/`。空字符串会回退到 `VANZIK_URL`，然后回退到 `"http://localhost:8080"`。
- `agent_id`：在每次 `check()` 中作为 `agent_id` JSON 字段发送。策略的 `agents.<id>.override` 配置块以此值为键。
- `timeout`：每次 HTTP 调用的超时，以秒为单位。适用于 `/v1/check`、`/v1/approve`、`/v1/deny` 以及 `wait_for_approval` 内的每次轮询。
- `api_key`：空字符串会回退到 `VANZIK_API_KEY`。只要服务器以 `--api-key` 启动，就必须提供。
- `fail_mode`：参见[故障模式语义](#故障模式语义)。无效值会在构造时引发 `ValueError`，使错误配置在启动时而不是在请求中途失败。
- `tenant_id`：`None` 会回退到 `VANZIK_TENANT_ID`；显式的 `""` 会忽略该环境变量。空值或 `"local"` 使用旧版 `/v1/…` URL；任何其他值使用 `/v1/t/<tenant>/…`，其中租户会进行 URL 编码。
- `parent_session_id`：在每次 `check()` 中作为 `parent_session_id` 发送，除非该调用传入自己的值。参见[关联子智能体会话](#关联子智能体会话)。

### 关联子智能体会话

当编排器启动子智能体时，请为每个子智能体提供其自己的 `session_id`，并将编排器的会话指定为其父会话。策略会忽略父会话；审计日志会记录它，而 [`GET /v1/sessions`](API.md#get-v1sessions--租户感知镜像) 和仪表盘的会话视图会显示相互关联的会话。

```python
orchestrator = Guard(agent_id="planner")
orchestrator.check("shell", command="ls", session_id="run-42")

researcher = Guard(agent_id="researcher", parent_session_id="run-42")
researcher.check("network", domain="api.github.com", session_id="run-42/researcher")
```

`@guarded` 接受它。框架适配器使用 Guard 的 `parent_session_id`，绝不会从工具输入中读取：工具参数由模型编写，而模型不得选择其调用归入哪个会话。

`Guard` 实例对并发的 `check()` 调用是线程安全的（初始化之后所有状态均为只读）。它们的开销很小；每个请求创建一个也没有问题，而重用一个的开销会略小一些。

---

## `check()` 参数指南

```python
guard.check(
    scope: str,
    *,
    action: str = "",
    command: str = "",
    path: str = "",
    domain: str = "",
    url: str = "",
    session_id: str = "",
    est_cost: float = 0.0,
    meta: Optional[dict] = None,
    approval_id: str = "",
    parent_session_id: str = "",   # v1.4
) -> CheckResult
```

`parent_session_id` 指明启动 `session_id` 的会话（参见[关联子智能体会话](#关联子智能体会话)）。它默认为 Guard 的 `parent_session_id`，为空时会从请求体中省略。

`approval_id` 会在 `wait_for_approval` 处理为 ALLOW 之后，重放先前签发的审批：服务器会消费该一次性授权凭据，强制执行 `--approval-validity`，预留成本，并将该执行审计为 `allow:approved`（参见 [`APPROVAL_WORKFLOW.md`](APPROVAL_WORKFLOW.md#5-智能体通过-v1check-重放审批)）。为空时会从请求体中省略。

`scope` 之后的所有字段都只能以关键字传入。请填写你的作用域所关注的字段：

| 作用域 | 要设置的字段 |
|---|---|
| `shell` | `command`（可选 `action`） |
| `filesystem` | `action` + `path` |
| `network` | `domain` 或 `url` |
| `browser` | `domain` 或 `url` |
| `cost` | `est_cost` 和 `session_id` |
| `data`（或任何通用作用域） | 你的规则所匹配的任何字符串 |

未设置的字段会从请求体中去除，以保持审计条目整洁。`est_cost=0.0` 也会被去除（如果你希望成本引擎考虑该调用，请使用非零值）。

请求体始终是带有 `Content-Type: application/json` 的 JSON，并由服务器限制在 1 MiB 以内（可通过策略的 `proxy.request.max_body_bytes` 键配置）。

### 返回的 `CheckResult`

```python
@dataclass
class CheckResult:
    decision: str           # "ALLOW", "DENY", "REQUIRE_APPROVAL"
    reason: str
    matched_rule: str = ""
    approval_id: str = ""
    approval_url: str = ""
```

便捷布尔值：`.allowed`、`.denied`、`.needs_approval`。

---

## 故障模式语义

`check()` 的以下故障会归并为由 `fail_mode` 控制的合成 `CheckResult`：

- `urllib.error.URLError`：连接阶段的故障（连接被拒绝、DNS、SSL 握手）以及 HTTP 错误状态（对于 `4xx`/`5xx`，urllib 会引发 `HTTPError`，它是 `URLError` 的子类）。
- `OSError`：连接之后的故障（`ConnectionResetError`、`BrokenPipeError`、从 `resp.read()` 抛出的 `socket.timeout`）。
- `json.JSONDecodeError`：响应体不是 JSON；从调用方的角度看，这与服务器不可达无法区分。
- 不是有效决策的响应：`application/json` 以外的 `Content-Type`，或没有 `decision` 字段的 JSON 响应体（理由为 `Vanzik returned unexpected content-type …` / `Vanzik returned malformed response body`）。

```python
# fail_mode="deny" (default)
CheckResult(decision="DENY",  reason="Vanzik unreachable (deny): <original error>")

# fail_mode="allow"
CheckResult(decision="ALLOW", reason="Vanzik unreachable (allow): <original error>")
```

**何时使用 `"allow"`：** 极少使用。只有在以下条件下才可接受：(a) 你的智能体已处于受信任的环境中，(b) Vanzik 是建议性的而非权威性的，并且 (c) 你针对 `"Vanzik unreachable"` 理由记录日志并发出告警，使中断可见。

**何时坚持使用 `"deny"`：** 任何无人监督的智能体不得擅自行动的生产路径。这是安全的默认值。

---

## 超时

| 参数 | 默认值 | 效果 |
|---|---|---|
| `Guard(timeout=5)` | 5s | 每次 HTTP 调用的超时。 |
| `wait_for_approval(timeout=300)` | 300s | 整个轮询循环的挂钟截止时间。 |
| `wait_for_approval(poll_interval=2)` | 2s | 两次轮询之间的休眠时间。 |

`wait_for_approval` 会静默忽略单次轮询失败（`URLError`、`401`/`403` 以外的 HTTP 错误、其他 `OSError` 以及不是 JSON 的响应体），并持续重试直到截止时间；其假设是服务器暂时不可达，但会在审批窗口内恢复。最终错过截止时间会返回 `CheckResult(decision="DENY", reason="Approval timed out")`，而 `@guarded(wait_for_approval=True)` 包装器会将其呈现为 `VanzikApprovalTimeout`。

**请将 `timeout` 设置得高于你的人工 SLA。** 如果审批人平均需要 15 分钟，`timeout=300` 会产生误拒。

**重启会暂停审批，而不会终止它们。** 服务器默认持久化审批队列（`--persist`），因此待处理的 ID 在重启后保留，你的轮询循环会从中断处继续。例外情况是：以 `--persist=false` 运行的服务器会在重启时丢失每个待处理的 ID；而在硬崩溃之前最后 ≥1 s 的存储同步窗口内创建的条目可能会丢失。在任一情况下，轮询循环都会针对不再包含该条目的队列重试，请捕获该超时并重新发出 `check` 调用（这会创建新的审批 ID）。

---

## `approve`、`deny`、`wait_for_approval`

```python
guard.approve("ap_1a2b3c…")               # True / False
guard.deny("ap_1a2b3c…")                  # True / False
guard.wait_for_approval("ap_1a2b3c…",
                        timeout=300,
                        poll_interval=2)  # CheckResult
```

设置了 `api_key` 时，三者都会发送 `Authorization: Bearer <api_key>`。如果服务器启动时没有 `--api-key`，则会忽略该密钥。如果服务器启动时**带有** `--api-key`，而你没有在 SDK 侧设置密钥，服务器会应答 `401`：`approve`/`deny` 返回 `False`，而 `wait_for_approval` 会在首个 `401`/`403` 时引发 `VanzikAuthError`（带有 `.status`），而不会轮询到截止时间。

`approve`/`deny` 将任何 `URLError` 视为失败并返回 `False`。它们**不会**区分网络错误与 4xx。如果你需要这种区分，请直接调用 HTTP API。

---

## 异常层次结构

前三个子类由 `@guarded` 装饰器引发；`VanzikAuthError` 在状态轮询得到 `401`/`403` 时由 `wait_for_approval` 引发（因此也会通过 `@guarded(wait_for_approval=True)` 引发）。它们全部继承 `PermissionError`，因此旧有的 `except PermissionError:` 可继续工作。

```
PermissionError
└── VanzikError         .result: Optional[CheckResult]
    ├── VanzikDenied
    ├── VanzikApprovalRequired   .approval_id, .approval_url
    ├── VanzikApprovalTimeout    .approval_id
    └── VanzikAuthError          .status
```

`.result` 属性让你无需重新解析理由字符串：

```python
try:
    do_thing()
except VanzikDenied as e:
    log.warning("blocked by rule %s: %s",
                e.result.matched_rule, e.result.reason)
except VanzikApprovalRequired as e:
    notify_slack(f"Action {e.approval_id} waiting at {e.approval_url}")
```

---

## `@guarded` 装饰器

```python
@guarded(
    scope: str,
    guard: Optional[Guard] = None,
    *,
    wait_for_approval: bool = False,
    approval_timeout: int = 300,
    approval_poll_interval: int = 2,
    **check_kwargs,
)
```

行为：

1. 如果 `guard=None`，则创建默认的 `Guard()`（会读取环境变量）。
2. 提取 `command` 字符串：首个位置参数，否则为 `command=` 或 `cmd=` 关键字参数，否则为 `""`。
3. 调用 `guard.check(scope, command=..., **check_kwargs)`。
4. 根据决策分支处理：
   - `ALLOW` → 运行被包装的函数。
   - `REQUIRE_APPROVAL` + `wait_for_approval=False` → 立即引发 `VanzikApprovalRequired`。
   - `REQUIRE_APPROVAL` + `wait_for_approval=True` → 阻塞在 `wait_for_approval` 上。处理结果为 ALLOW 时，会通过 `guard.check(..., approval_id=...)` 重放（消费一次性审批并预留成本），并且只有该重放允许时函数才会运行；处理结果为 DENY 或重放被拒绝时，会引发 `VanzikDenied`；未被接受而重新进入审批流程的重放，会引发带有新 ID 的 `VanzikApprovalRequired`；超时会引发 `VanzikApprovalTimeout`。
   - `DENY` → 引发 `VanzikDenied`。

你传入的任何 `**check_kwargs` 都会原样转发给 `Guard.check()`。这可用于固定 `session_id=`、`meta=` 等。

---

## 适配器

所有适配器都采用惰性导入：你未安装的可选依赖绝不会被导入，也绝不会使核心 SDK 崩溃。

| 框架 | 入口点 | 一句话说明 |
|---|---|---|
| LangChain | `vanzik.adapters.langchain` — `GuardedTool`、`GuardedToolkit` | 包装工具列表；每次 `run`/`arun` 都会经过策略检查。 |
| CrewAI | `vanzik.adapters.crewai` — `GuardedCrewTool`、`guard_crew_tools` | 同上，同时挂接 `run` 和 `_run`。 |
| browser-use | `vanzik.adapters.browseruse` — `GuardedBrowser` | 管控导航、操作和表单输入；`wrap_page` 返回一个页面，其 14 个操作方法（`goto`、`click`、`fill`、`type`、`evaluate`……）会先接受检查。 |
| MCP | `vanzik.adapters.mcp` — `GuardedMCPServer`（或 `python -m vanzik.adapters.mcp`） | 受防护的 stdio MCP 服务器；每个 `tools/call` 都会先接受检查。 |
| OpenAI Agents SDK | `vanzik.adapters.openai_agents` — `guard_tool`、`guard_tools`、`vanzik_tool_guardrail` | 智能体的 `FunctionTool` 的受管控副本；拒绝会从 `Runner.run` 中引发，或由 guardrail 将其展示给模型。 |

各框架的用法、作用域推断规则（关键字表、运行时升级、`default_scope` 回退）、版本约束以及拒绝/审批的返回语义，统一记录在 [`ADAPTERS.md`](ADAPTERS.md) 中。

---

## 针对模拟服务器进行测试

### 选项 A：运行真实的二进制文件

本仓库的 `tests/test_end_to_end_real_server.py` 正是这样做的：在随机端口上启动 `./vanzik serve --policy <test-policy.yaml>`，用 `Guard` 与其通信，并断言决策。这是最贴近实际的路径，也是 CI 所使用的方式。

### 选项 B：标准库 `http.server` 桩

对于单元测试，请搭建一个以预设决策应答 `/v1/check` 的本地 HTTP 服务器。SDK 使用 `urllib` 发送请求，因此修补 `requests` 库的模拟工具（例如 `responses`）永远看不到该调用：检查会以 fail-closed 方式处理，测试只是看起来通过了。`127.0.0.1` 上的真实套接字可以工作，并且只需要标准库：

```python
import json
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer

import pytest
from vanzik import Guard


class StubVanzik(BaseHTTPRequestHandler):
    """Answers every POST /v1/check with one canned decision."""

    def do_POST(self):
        if self.path != "/v1/check":
            self.send_error(404)
            return
        length = int(self.headers.get("Content-Length", 0))
        self.server.requests.append(json.loads(self.rfile.read(length)))
        body = json.dumps({
            "decision": "DENY",
            "reason": "destructive command",
            "matched_rule": "deny:shell:rm-rf",
        }).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):  # keep pytest output quiet
        pass


@pytest.fixture
def stub_vanzik():
    server = HTTPServer(("127.0.0.1", 0), StubVanzik)  # port 0: any free port
    server.requests = []
    threading.Thread(target=server.serve_forever, daemon=True).start()
    yield server
    server.shutdown()
    server.server_close()


def test_denies_rm_rf(stub_vanzik):
    guard = Guard(f"http://127.0.0.1:{stub_vanzik.server_port}")
    r = guard.check("shell", command="rm -rf /")
    assert r.denied
    assert "destructive" in r.reason
    assert stub_vanzik.requests[0]["command"] == "rm -rf /"
```

### 选项 C：用于离线测试的 `fail_mode="allow"`

如果你有意不在单元测试中运行 Vanzik 服务器，并希望 `check()` 成功，请构造 `Guard(..., fail_mode="allow")`。只应在测试中这样做；在其他任何地方，它都是错误的默认值。

---

## 相关文档

- [`docs/DEPLOYMENT.md`](DEPLOYMENT.md)：设置服务器，使 SDK 能够访问它。
- [`docs/POLICY_REFERENCE.md`](POLICY_REFERENCE.md)：你传给 `check()` 的内容。
- [`docs/TROUBLESHOOTING.md`](TROUBLESHOOTING.md)：“Python SDK 始终返回 DENY”、“重启后审批消失”等。
- [`docs/ADAPTERS.md`](ADAPTERS.md)：各框架的深入说明（单独编写，以免本文件过于臃肿）。
