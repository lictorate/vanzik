# Vanzik Python SDK

[English](../../../../plugins/python/README.md) | **简体中文**

[Vanzik](https://github.com/lictorate/vanzik)（面向 AI 智能体的防火墙）的轻量级 Python 客户端。

- 核心 SDK **零运行时依赖**（标准库 `urllib`）。
- **默认 fail-closed**：如果 Vanzik 服务器不可达，`check()` 返回 `DENY`。
- 面向 LangChain、CrewAI、browser-use、MCP 和 OpenAI Agents SDK 的**框架适配器**，通过可选依赖提供。

> **深入参考：** [`docs/SDK_PYTHON.md`](../../SDK_PYTHON.md)，包含完整 API、异常层次结构、故障模式细节和适配器内部机制。

## 安装

```bash
pip install vanzik

# With framework adapters
pip install vanzik[langchain]
pip install vanzik[crewai]
pip install vanzik[browser-use]
pip install vanzik[mcp]
pip install 'vanzik[openai-agents]'
pip install vanzik[all]
```

软件包和导入名称都是 `vanzik`。

## 快速入门

```python
from vanzik import Guard

guard = Guard(
    base_url="http://localhost:8080",   # or set VANZIK_URL
    agent_id="my-agent",
    api_key="…",                        # or set VANZIK_API_KEY (needed for approve/deny/status)
)

command = "rm -rf ./old_data"
result = guard.check("shell", command=command)

if result.allowed:
    execute(command)
elif result.needs_approval:
    print(f"Approve at: {result.approval_url}")
    # Block until a human resolves it, or 5 min deadline, whichever first
    final = guard.wait_for_approval(result.approval_id, timeout=300)
    if final.allowed:
        # Replay the approval: consumes the one-shot ALLOW, reserves cost,
        # and audits the execution. The status poll alone spends nothing.
        replay = guard.check("shell", command=command, approval_id=result.approval_id)
        if replay.allowed:
            execute(command)
else:
    print(f"Blocked: {result.reason}")
```

### 环境变量

| 变量 | 默认值 | 使用者 |
|---|---|---|
| `VANZIK_URL` | `http://localhost:8080` | `Guard(base_url="")` 的回退值 |
| `VANZIK_API_KEY` | *（空）* | `Guard(api_key="")` 的回退值；在 `/v1/approve`、`/v1/deny`、`/v1/status` 上以 `Authorization: Bearer <key>` 发送 |
| `VANZIK_TENANT_ID` | *（空）* | `Guard(tenant_id=None)` 的回退值；`local` 以外的值会将调用路由到 `/v1/t/<tenant>/…` |

### 故障模式

```python
# Default: fail closed. Server unreachable → CheckResult(decision="DENY", reason="Vanzik unreachable (deny): …")
guard = Guard("http://localhost:8080")

# Opt in to fail open. Server unreachable → CheckResult(decision="ALLOW", reason="Vanzik unreachable (allow): …")
# Use only when your threat model treats Vanzik as advisory.
guard = Guard("http://localhost:8080", fail_mode="allow")
```

故障模式适用于传输故障：`urllib.error.URLError`（连接被拒绝 / DNS / SSL，以及 HTTP 错误状态）、`OSError`（连接之后的超时和重置）、`json.JSONDecodeError`（响应体为无效内容）；也适用于不是有效决策的响应（非 JSON 的 `Content-Type`，或没有 `decision` 的响应体）。

## `@guarded` 装饰器

```python
from vanzik import Guard, guarded, VanzikDenied, VanzikApprovalRequired

guard = Guard("http://localhost:8080", agent_id="my-agent")

@guarded("shell", guard=guard)
def run_command(cmd: str):
    os.system(cmd)

try:
    run_command("ls")
    run_command("dd if=/dev/zero of=/dev/sda")  # raises VanzikDenied
except VanzikDenied as e:
    log(f"blocked: {e.result.reason}")
```

在 `REQUIRE_APPROVAL` 时，该装饰器会立即引发 `VanzikApprovalRequired`。如需阻塞直到有人处理它，请显式选择：

```python
@guarded("cost", guard=guard, wait_for_approval=True, approval_timeout=300)
def expensive_call(prompt: str): ...
```

所有 Vanzik 异常（`VanzikDenied`、`VanzikApprovalRequired`、`VanzikApprovalTimeout`、`VanzikAuthError`）都继承 `PermissionError`，因此现有的 `except PermissionError:` 处理程序无需更改即可继续工作。

## 框架适配器

### LangChain

```python
from vanzik.adapters.langchain import GuardedToolkit

toolkit = GuardedToolkit(
    tools=my_tools,
    guard_url="http://localhost:8080",
    agent_id="langchain-agent",
)
agent = create_react_agent(llm, toolkit.tools, prompt)
```

作用域根据每个工具的名称/描述推断（`http/api`→network、`file/path`→filesystem、`browser`→browser、`shell`→shell），如果输入字典包含 `url`、`domain` 或 `path` 键，则在调用时升级。

### CrewAI

```python
from vanzik.adapters.crewai import guard_crew_tools

guarded_tools = guard_crew_tools(
    tools=my_crew_tools,
    guard_url="http://localhost:8080",
    agent_id="crew-agent",
)
```

同时挂接 `run` 和 `_run`（CrewAI 在内部调用 `_run`）。

### browser-use

```python
from vanzik.adapters.browseruse import GuardedBrowser

browser = GuardedBrowser(guard_url="http://localhost:8080")

if browser.check_navigation("https://example.com").allowed:
    await page.goto("https://example.com")

# Or wrap the page directly so its action methods enforce policy for you:
guarded_page = browser.wrap_page(page)
await guarded_page.goto("https://example.com")   # raises PermissionError on deny/approval
```

`wrap_page` 管控 14 个页面方法：`goto`、`click`、`fill`、`type`、`press`、`select_option`、`check`、`uncheck`、`evaluate`、`evaluate_handle`、`set_extra_http_headers`、`route`、`expose_function` 和 `add_init_script`。`fill` 和 `type` 使用 `data` 作用域。只有 `url`、`title` 和 `content` 之类的只读属性会透传；其他任何属性都会引发 `AttributeError`。参见 [ADAPTERS.md](../../ADAPTERS.md#browser-useguardedbrowser--guardedpage)。

### MCP

```python
from vanzik.adapters.mcp import GuardedMCPServer

server = GuardedMCPServer(guard_url="http://localhost:8080")
server.add_tool("my_tool", "Description", handler=my_handler)
server.run()   # stdio JSON-RPC MCP server; pins MCP_PROTOCOL_VERSION
```

或作为可直接替换的 stdio 服务器：

```bash
python -m vanzik.adapters.mcp --guard-url http://localhost:8080
```

### OpenAI Agents SDK

```python
from agents import Agent, Runner, function_tool
from vanzik import VanzikDenied, Guard
from vanzik.adapters.openai_agents import guard_tools

@function_tool
def run_shell(command: str) -> str:
    ...

guard = Guard("http://localhost:8080", agent_id="ops-agent")
agent = Agent(name="ops", tools=guard_tools([run_shell], guard))

try:
    result = await Runner.run(agent, "clean up the build directory")
except VanzikDenied as e:
    print("blocked:", e.result.reason)
```

`guard_tools` 返回 `FunctionTool` 的受管控副本；DENY 和 REQUIRE_APPROVAL 会在工具运行之前从 `Runner.run` 中引发。如需让模型看到理由并继续，请将 `vanzik_tool_guardrail(guard)` 附加为工具输入 guardrail。托管工具（`WebSearchTool` 等）无法受管控。可运行的示例：[`examples/openai-agents-config.py`](../../../../examples/openai-agents-config.py)。

## API 参考（摘要）

### `Guard(base_url="", agent_id="", timeout=5, api_key="", fail_mode="deny", tenant_id=None, parent_session_id=None)`

| 方法 | 行为 |
|---|---|
| `check(scope, *, action, command, path, domain, url, session_id, est_cost, meta, approval_id, parent_session_id)` | POST `/v1/check`（`approval_id` 重放已处理的审批，参见快速入门）。返回 `CheckResult`。传输故障 → fail-closed 的 `DENY`（如果 `fail_mode="allow"` 则为 `ALLOW`）。 |
| `approve(id)` / `deny(id)` | POST `/v1/approve/{id}` / `/v1/deny/{id}`。返回表示是否成功的 `bool`。如果设置了 `api_key`，则发送 Bearer。 |
| `wait_for_approval(id, timeout=300, poll_interval=2)` | 轮询 `GET /v1/status/{id}`，直到 `resolved` 或截止时间。超时 → `CheckResult(DENY, "Approval timed out")`。 |

### `CheckResult`

字段：`decision`、`reason`、`matched_rule`、`approval_id`、`approval_url`。属性：`.allowed`、`.denied`、`.needs_approval`。

### 异常层次结构（全部继承 `PermissionError`）

- `VanzikError`：基类；携带 `.result: CheckResult`。
- `VanzikDenied`：策略的决策为 DENY。
- `VanzikApprovalRequired`：策略的决策为 REQUIRE_APPROVAL，且装饰器未配置为等待。携带 `.approval_id`、`.approval_url`。
- `VanzikApprovalTimeout`：`wait_for_approval` 的截止时间已过。携带 `.approval_id`。
- `VanzikAuthError`：`wait_for_approval` 的状态轮询得到 `401`/`403`（API 密钥缺失或错误）。携带 `.status`。

## 许可证

Apache 2.0
