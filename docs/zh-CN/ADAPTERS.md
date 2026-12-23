# 框架适配器

[English](../ADAPTERS.md) | **简体中文**

Vanzik 随附用于包装流行智能体框架的 Python 适配器，使每个工具调用、导航或 MCP 请求在执行之前都经过 `/v1/check`。所有适配器都位于 `plugins/python/vanzik/adapters/` 之下，并通过 pip 可选依赖提供（`pip install vanzik[langchain]` 等）。

| 集成 | 层级 | 模块 / 二进制文件 | 可选依赖 | 文档 |
|---|---|---|---|---|
| **MCP 网关** | 主推（线路层） | `vanzik-mcp-gateway` 二进制文件 | 不适用（Go 二进制文件） | [`MCP_GATEWAY.md`](MCP_GATEWAY.md)、[`QUICKSTART_MCP.md`](QUICKSTART_MCP.md) |
| **LLM API 代理** | 主推（线路层） | `vanzik-llm-proxy` 二进制文件 | 不适用（Go 二进制文件） | [`LLM_API_PROXY.md`](LLM_API_PROXY.md)、[`QUICKSTART_LLM_PROXY.md`](QUICKSTART_LLM_PROXY.md) |
| LangChain | 兼容（SDK） | `vanzik.adapters.langchain` | `[langchain]` | 本文档 |
| CrewAI | 兼容（SDK） | `vanzik.adapters.crewai` | `[crewai]` | 本文档 |
| OpenAI Agents SDK | 兼容（SDK） | `vanzik.adapters.openai_agents` | `[openai-agents]` | 本文档 |
| browser-use | 兼容（SDK） | `vanzik.adapters.browseruse` | `[browser-use]` | 本文档 |
| MCP（Python 适配器） | 兼容（SDK） | `vanzik.adapters.mcp` | `[mcp]`（旧版安装则为核心包） | 本文档 |

MCP 网关和 LLM API 代理是**主推**的集成路径：它们位于智能体与其工具 / 模型 API 之间，在线路层执行策略，无需智能体代码主动接入。本文档中的 Python 适配器构成面向直接调用方（离线脚本、自定义传输、建议性执行）的**兼容层级**：每个适配器都管控其目标框架的现代 API，并且智能体必须调用被包装的对象，执行点才会触发。

## 兼容性矩阵

版本约束位于 [`plugins/python/pyproject.toml`](../../plugins/python/pyproject.toml) 的 `[project.optional-dependencies]` 之下。CI 的 `integration-tests` 作业会在每次推送和 PR 时，以及按每周的 cron 计划（周一 06:00 UTC），针对真实的上游软件包（各约束范围内的最新版本）运行每个适配器，因此破坏性的上游版本会在客户遇到之前暴露出来。每个分支作业都会运行该框架的 `test_real_*` 套件及其 `test_at_*` 套件（端到端的真实智能体循环）；langchain 分支作业还会驱动真实的 `vanzik-llm-proxy` 二进制文件（`test_at_llm_proxy_e2e.py`），`mcp` 分支作业通过 stdio 针对本项目自己的 MCP 桩服务器驱动 Python MCP 网关适配器（它不导入 MCP SDK），而 `openai-agents` 分支作业使用离线的模拟模型（无需 API 密钥）驱动真实的 `Agent` + `Runner` 循环。`python-extras-all` 作业会将 `.[all,dev]` 安装到全新环境中，运行 `pip check`，并运行整个 Python 套件，因此无法再解析的可选依赖集合，或解析到不受支持的框架版本的集合，都会显现出来。

| Vanzik | LangChain | CrewAI | browser-use | MCP | OpenAI Agents SDK |
|---|---|---|---|---|---|
| 2.1.1 | `langchain >=1.3.9,<2.0`、`langchain-core >=1.3.3,<2.0` | `crewai >=1.0,<2.0` | `browser-use >=0.4,<0.12`（不含 0.6.0–0.11.2）、`mcp >=1.30.0,<2.0`、`playwright >=1.40` | `mcp >=1.30.0,!=2.0.*,!=2.1.*,<3.0` | `openai-agents >=0.3.3,<1.0` |
| 2.1.0 | `langchain >=1.3.9,<2.0`、`langchain-core >=1.3.3,<2.0` | `crewai >=1.0,<2.0` | `browser-use >=0.4,<1.0`、`playwright >=1.40` | `mcp >=1.28.1,<3.0` | `openai-agents >=0.3.3,<1.0` |
| 2.0.x | `langchain >=0.3,<2.0`、`langchain-core >=0.3,<2.0` | `crewai >=1.0,<2.0` | `browser-use >=0.4,<1.0`、`playwright >=1.40` | `mcp >=0.9,<3.0` | `openai-agents >=0.3.3,<1.0` |
| 1.4.x | `langchain >=0.3,<2.0`、`langchain-core >=0.3,<2.0` | `crewai >=1.0,<2.0` | `browser-use >=0.4,<1.0`、`playwright >=1.40` | `mcp >=0.9,<3.0` | `openai-agents >=0.3.3,<1.0` |
| 1.2.x – 1.3.x | `langchain >=0.3,<2.0`、`langchain-core >=0.3,<2.0` | `crewai >=1.0,<2.0` | `browser-use >=0.4,<1.0`、`playwright >=1.40` | `mcp >=0.9,<3.0` | — |
| 0.5.x – 1.1.x | `langchain >=0.3,<2.0`、`langchain-core >=0.3,<2.0` | `crewai >=0.80,<2.0` | `browser-use >=0.4,<1.0`、`playwright >=1.40` | `mcp >=0.9,<2.0` | — |
| 0.4.x | `>=0.1`（没有上限，会静默失效） | `>=0.1` | `>=0.1`（仅 `goto`） | 通信协议 `2024-11-05` | — |

下限涵盖了 Vanzik 适配器所依据并经过加固的 API 接口面（LangChain 0.3+ 拆分出的 `langchain-core` 软件包、CrewAI 1.0+（见下文），以及 browser-use 0.4+ 稳定的 Page 接口面）。每个上限都设在下一个上游主版本处，因此新的主版本在经过验证之前无法安装；出于下文所述原因，browser-use 的上限更低。截至 2026-12-21，最新的 LangChain（1.x）、CrewAI（1.x）和 MCP（2.x）版本都在其约束范围内，而最新的 browser-use（1.0）不在。

截至 2026-12-21，在 Python 3.11 上，**`pip install vanzik[all]`** 会解析到 crewai 1.15、browser-use 0.11、langchain 1.7、mcp 1.30、openai-agents 0.20 和 pydantic 2.14，并且 `pip check` 没有问题。crewai 1.x 需要 `mcp<2` 和 `openai<3`，因此 pip 会选择符合条件的最新 openai-agents；每个适配器套件都在该组合上通过。

### 版本约束的理由

设置上限，是因为仅有 `>=0.1` 下限会使适配器在框架重命名方法或添加新的绕过路径时静默失效。具体而言：

- **LangChain** 从 0.1 的单一 `langchain` 软件包，变为 0.3 的拆分形式：`langchain-core`（Runnable 协议）+ `langchain`（智能体 / 链）。此后 LangChain 已达到 1.x，`<2.0` 上限已接纳该系列，CI 目前安装的也是它；在上调上限之前，会对 2.0 重新进行验证。
- **CrewAI** 在 0.80 前后将其 `BaseTool` 改为继承 `langchain_core.runnables.Runnable`，公开了现代的 `invoke` / `ainvoke` / `stream` / `batch` 接口面。下限为 **1.0**：在 0.19x 上，crew 的 kickoff 会通过适配器未包装的路径分派智能体工具调用（工具在没有 `/v1/check` 调用的情况下运行），因此适配器会以 `ImportError` 拒绝 1.0 以下的 CrewAI，而不是返回看似受管控、实际并未受管控的工具。
- **browser-use** 0.4 是 `Browser` / `Page` API 足够稳定、使我们能够针对其编写严格允许列表的首个版本。更早的版本会在各次版本之间改变页面代理的形态。范围为 `>=0.4,!=0.6.*,!=0.7.*,!=0.8.*,!=0.9.*,!=0.10.*,!=0.11.0,!=0.11.1,!=0.11.2,<0.12`。0.6.0 到 0.11.2 版本固定了某个 aiohttp 版本，0.12.0 到 0.13.14 固定了某些 mcp、anyio、Pillow 和 pypdf 版本，这些被固定的版本都存在已知的安全公告；1.0 是适配器不支持的重写版本。因此，安装该可选依赖会将 browser-use 0.12 或 0.13 降到 0.11.13，并将 0.6.0–0.11.2 升到该版本；直接使用较新 browser-use API 的代码需要自己的环境。该可选依赖还要求 `mcp<2`：browser-use 自身的 MCP 客户端和服务器在 MCP SDK 2.x 上会失败（它们使用了 2.0 所更改的名称），不过如果安装了 `pydantic-settings`，该软件包仍可导入。适配器本身不使用它们。browser-use 需要 Python 3.11 或更高版本。browser-use 0.4.x 和 0.5.0 会向 Playwright 传入一个已在 1.58 中移除的选项，因此使用这些版本时请安装 `playwright<1.58`；0.5.2 及更高版本可与当前的 Playwright 配合使用。
- **MCP** Python SDK（PyPI 上的 `mcp`）：范围为 `>=1.30.0,!=2.0.*,!=2.1.*,<3.0`，排除了存在已知安全公告的版本；适配器自行实现 MCP 消息，不导入该 SDK；其测试套件针对桩运行，因此不测试与 SDK 的兼容性。1.x 保留在范围内，因为 CrewAI 和 browser-use 需要它。
- **OpenAI Agents SDK**（PyPI 上的 `openai-agents`，导入名称 `agents`）：下限为 **0.3.3**，即首个具有工具输入 guardrail 和 `ToolContext.tool_arguments` 的版本；适配器会以 `ImportError` 拒绝更早的版本。单元和集成套件在 0.3.3 以及 0.23.1（适配器落地时的最新版本）上通过。该软件包尚未达到 1.0，因此上限遵循 browser-use 的规则：`<1.0`，而不是下一个次版本。适配器只触及 `FunctionTool.on_invoke_tool` 和公共的 guardrail API，而每周的集成运行会捕获破坏性的 0.x 次版本。

### 提升上限

1. 在本地：针对新的主版本执行 `pip install -e ".[<framework>,dev]"`。
2. 运行 `pytest -m integration tests/integration/test_real_<framework>.py -v`。所有测试都必须通过。
3. 在 `plugins/python/pyproject.toml` 中更新上限。
4. 更新此表。
5. 检查该框架的更新日志中是否有新的方法名称。如果框架添加了绕过我们执行点的方法（`Runnable.with_listeners` 在 `langchain-core` 0.3.x 中就是如此），请在提升版本约束**之前**扩展适配器的受管控集合。

### 哪些 integration-tests 分支作业会阻止 CI

全部都会，`python-extras-all` 作业也是如此。两者都以 `--fail-on-skip`（定义在 `tests/conftest.py` 中）运行 pytest，它会使自行跳过的测试或测试文件失败：作业已安装该框架，因此跳过意味着安装有问题。本仓库中的测试在本地对 browser-use 遵循相同的规则：未安装时跳过，已安装但无法导入时失败。

唯一允许失败的步骤是 Chromium 下载（从 CDN 下载约 200 MB，已知不稳定）；安装其系统软件包是必须通过的单独步骤。此时该次运行会打印警告，并略去会打开页面的测试；安装、`pip check`、导入和其余测试仍必须通过。每个分支作业都针对实际的上游版本进行测试，因此红色的分支作业可能意味着上游发生了偏移，而不是 Vanzik 出现回归；即使没有打开的 PR，每周的 cron 运行也会使其显现。

仍然期望适配器更改的作者在合并之前，在本地使集成作业全部通过：在 `plugins/python` 中运行 `pytest -v -m integration tests/integration/test_real_<framework>.py`（与 CI 使用的调用方式相同）。

所有适配器都遵循相同的理念：**先由策略作出决策，只有在 `ALLOW` 时才调用被包装的可调用对象**。在 `DENY` 或 `REQUIRE_APPROVAL` 时，LangChain、CrewAI、OpenAI Agents SDK 和 browser-use 适配器会引发 `PermissionError`（CrewAI 和 OpenAI Agents SDK 适配器引发其子类 `VanzikDenied` 和 `VanzikApprovalRequired`）。唯一的例外是 LangChain 旧版的 `run` / `arun` 入口点，它们会为依赖该行为的调用方返回标记字符串。MCP 适配器返回带有 `isError: true` 的 JSON-RPC 结果。

---

## LangChain：`GuardedToolkit`

源代码：`plugins/python/vanzik/adapters/langchain.py`。

### 用法

```python
from vanzik.adapters.langchain import GuardedToolkit
from langchain_core.tools import Tool

tools = [
    Tool(name="http_get", description="Fetch a URL", func=requests.get),
    Tool(name="file_read", description="Read a file from disk", func=open),
    Tool(name="shell", description="Run a shell command", func=os.system),
]

toolkit = GuardedToolkit(
    tools=tools,
    guard_url="http://localhost:8080",
    agent_id="my-langchain-agent",
    default_scope="shell",  # fallback when nothing else matches
)

agent = create_react_agent(llm, toolkit.tools, prompt)
```

`toolkit.tools` 可直接替换原始列表：每个工具都包装在 `GuardedTool` 中，它会保留 `.name`、`.description` 和 `.args_schema`，并通过 `__getattr__` 将所有其他属性代理回原始工具。

### 作用域推断

LangChain 工具具有自由格式的 `name + description`。工具包分两遍来确定作用域。

**静态推断（构造时）** 会扫描 `name + description` 中的关键字：

| 关键字组 | 作用域 |
|---|---|
| `http`、`api`、`fetch`、`request`、`url`、`web` | `network` |
| `file`、`read`、`write`、`directory`、`path` | `filesystem` |
| `browser`、`navigate`、`click`、`page` | `browser` |
| `shell`、`command`、`exec`、`terminal`、`bash` | `shell` |
| 以上均不符合 | `default_scope`（默认 `shell`） |

**运行时升级（调用时）** 会查看工具输入字典，如果出现更具体的键，则提升作用域：

- 输入中有任何 `url` 或 `domain` → `network`。
- 输入中有任何 `path` 或 `file_path` → `filesystem`。

运行时升级始终优先于静态推测。静态归类为 `shell`、但以 `{"path": "/etc/passwd"}` 调用的工具，会根据 `filesystem` 规则集进行检查。

### 参数提取

`_infer_check_params` 会向 `/v1/check` 转发：

- `command` ← `tool_input`（如果是字符串）或 `tool_input["command"] / ["cmd"]`
- `url`、`domain`（通过 `urlparse` 得出）
- `path` ← `tool_input["path"] / ["file_path"]`
- `action` 从工具自身的名称推断：`read`/`get` → `read`；`write`/`save`/`create` → `write`；`delete`/`remove` → `delete`
- `session_id`、`est_cost`（如果输入中存在，使成本作用域的策略可以工作）

### 审批 / 拒绝行为

现代入口点（`invoke`、`ainvoke`、`_run`、`_arun`、`stream`、`astream`、`batch`、`abatch`）在拒绝时引发 `PermissionError`：

- `DENY`：`"[Vanzik] Tool '<name>' denied: <policy reason>"`
- `REQUIRE_APPROVAL`：`"[Vanzik] Tool '<name>' requires approval. Approve at: <url>\nReason: <reason>"`

`batch` 会在首个被拒绝的输入处整体失败。旧版的 `run` / `arun` 入口点保留其原有行为，**返回**标记字符串而不是引发异常：

- `DENY`：`"[Vanzik] Action denied.\nReason: <policy reason>"`
- `REQUIRE_APPROVAL`：`"[Vanzik] Action requires approval. Approve at: <url>\nReason: <reason>"`

除非你的代码捕获它，否则所引发的 `PermissionError` 会传播到智能体运行之外。LangChain 的 `handle_tool_error` 不适用：它只处理 `ToolException`。

如果你希望阻塞直到有人批准，请在你自己的工具包装器中调用 `guard.wait_for_approval(...)`；适配器不会自动这样做，因为这会使每个工具调用都变成可能长达 5 分钟的阻塞操作。

### 异步工具

`arun` 与 `run` 相对应。策略检查本身是同步的（urllib），但会 await 被包装工具的 `arun`。如果你的 LangChain 工具只有 `run`，包装器仍可工作，它只会调用你所调用的那个方法。

---

## CrewAI：`guard_crew_tools`

源代码：`plugins/python/vanzik/adapters/crewai.py`。

### 用法

```python
from vanzik.adapters.crewai import guard_crew_tools
from crewai import Agent, Task

guarded = guard_crew_tools(
    tools=[my_search_tool, my_filesystem_tool],
    guard_url="http://localhost:8080",
    agent_id="crew-researcher",
    default_scope="shell",
)

agent = Agent(role="Researcher", tools=guarded, ...)
```

### 为什么 `run` *和* `_run` 都受管控

CrewAI 的 `BaseTool` 公开了用于直接调用的公共 `run(...)` 方法，以及其执行器在智能体编排期间内部调用的受保护 `_run(...)`（`invoke` 和 `to_structured_tool` 也会到达它）。包装器会管控**每一个**：

```python
def run(self, *args, **kwargs):
    # policy check, then self._tool.run(...)

def _run(self, *args, **kwargs):
    # policy check, then self._tool._run(...)
```

如果我们只管控 `run`，编排工具的 CrewAI 智能体就会通过直接调用 `_run` 绕过策略。两个方法互不调用，因此每个调用只检查一次。`run` 会转发到被包装工具自身的 `run`，因此在 `ALLOW` 时 CrewAI 的使用次数统计仍会运行；而检查首先触发，因此被拒绝的调用不会消耗使用次数。

### 与 LangChain 在作用域推断上的差异

CrewAI 的作用域推断采用相同的两遍方法（输入键 → 关键字推断 → 配置的默认值），但有一个行为差异：**`shell` 关键字组不包含 CrewAI 默认的 `"shell"` 词**，因为 CrewAI 工具的名称很少包含该字面词。如果你想固定某个作用域，请显式构造 `GuardedCrewTool(tool, scope="shell")`。

### 拒绝 / 审批行为

每个入口点（`run`、`_run`、`invoke` 及其异步对应方法）都会在被包装的工具运行之前引发异常：`REQUIRE_APPROVAL` 时为 `VanzikApprovalRequired`，`DENY` 时为 `VanzikDenied`。两者都是 `PermissionError` 的子类，并以 `.result` 携带 `CheckResult`。被拒绝的调用不会消耗 CrewAI 的使用次数。

---

## OpenAI Agents SDK：`guard_tools`

源代码：`plugins/python/vanzik/adapters/openai_agents.py`。使用 `pip install 'vanzik[openai-agents]'` 安装。

### 用法

```python
from agents import Agent, Runner, function_tool
from vanzik import VanzikDenied, Guard
from vanzik.adapters.openai_agents import guard_tools

@function_tool
def run_shell(command: str) -> str:
    """Run a shell command."""
    ...

guard = Guard("http://localhost:8080", agent_id="ops-agent")
agent = Agent(name="ops", tools=guard_tools([run_shell], guard))

try:
    result = await Runner.run(agent, "clean up the build directory")
except VanzikDenied as e:
    print("blocked:", e.result.reason)
```

`guard_tool(tool, guard, scope=None)` 管控一个工具；`guard_tools(tools, guard, scope=None)` 使用一个共享的 `Guard` 管控一个列表。两者都返回具有相同名称、描述和 JSON schema 的 `FunctionTool` 副本；调用方的工具不会被更改。副本的 `on_invoke_tool` 会先运行 `Guard.check`，只有在 `ALLOW` 时才调用原始方法。

只有函数工具可以受管控：即 `@function_tool` 或 `Agent.as_tool()` 返回的任何内容。`WebSearchTool` 之类的托管工具在 OpenAI 的服务器上运行，因此 `guard_tool` 会为它们引发 `TypeError`，而不是让它们在未受管控的情况下通过。来自智能体 `mcp_servers` 的工具不经过 `tools`；请使用 [`vanzik-mcp-gateway`](MCP_GATEWAY.md) 管控它们。

### 作用域推断

传入 `scope=` 可为每个调用固定作用域。否则会按以下顺序逐个调用进行推断：

1. 有 `url` 或 `domain` 参数 → `network`。
2. 有 `path` 或 `file_path` 参数 → `filesystem`。
3. 工具名称和描述中的关键字，分组与 CrewAI 相同：`http`、`api`、`fetch`、`request`、`url`、`web` → `network`；`file`、`read`、`write`、`directory`、`path` → `filesystem`；`browser`、`navigate`、`click`、`page` → `browser`。
4. 否则为 `shell`。

### 参数提取

SDK 将模型的参数以 JSON 字符串形式传给 `on_invoke_tool`。适配器会解析它，并转发与其他适配器相同的字段：`command`（或 `cmd`）、`url` 及其 `domain`、`path`（或 `file_path`）以及从工具名称动词推断出的 `action`（`read_file` → `read`）、`session_id` 和 `est_cost`。

如果参数不是有效的 JSON，则将原始字符串作为 `command` 检查。原始字符串仍会传给工具，因此在 `ALLOW` 之后，SDK 自身的验证会拒绝它。

在提取参数之前，`guard_tool` 会将其投影到工具的 `params_json_schema` 所声明的属性上（除非该 schema 允许额外属性）。SDK 的参数模型会丢弃未声明的键，因此检查所看到的正是工具所接收的内容：多余的 `path` 无法将 shell 调用移到 `filesystem` 作用域。

如果同一参数的两个名称同时存在且值不同（`{"command": "ls", "cmd": "rm -rf /"}`，或 `path` 和 `file_path`），该调用会在不与服务器往返的情况下被拒绝，因为适配器无法知道工具读取的是哪一个。这适用于使用共享提取逻辑的每个适配器（LangChain、CrewAI、MCP 以及 OpenAI Agents 的两个入口点）。

### 审批 / 拒绝行为

在 `DENY` 时，适配器引发 `VanzikDenied`；在 `REQUIRE_APPROVAL` 时，引发 `VanzikApprovalRequired`（带有 `.approval_id` 和 `.approval_url`）。两者都在工具主体运行之前引发。未知的决策会按拒绝处理。

模型看到的内容：什么都看不到。执行点位于工具自身的错误处理之外，因此 SDK 的 `failure_error_function` 绝不会将拒绝转换为工具输出。这一点很重要，因为 SDK 的默认处理程序会以通用的 “An error occurred while running the tool. Please try again.” 应答模型（自 0.23 起；更早的版本会附加错误文本），这会促使模型重试。取而代之的是，该次运行会结束，并且 `Runner.run`（或 `Runner.run_streamed` 的 `stream_events()` 循环）会将异常引发到你的代码中。所引发的对象同时也是 SDK 的 `AgentsException` 的子类，运行器会将其原样重新引发，而不是包装在 `UserError` 中，因此 `except VanzikDenied` 和 `except PermissionError` 都有效。

嵌套智能体是例外。如果受防护的工具属于由外层智能体通过 `inner.as_tool()` 调用的内层智能体，拒绝仍会结束内层运行，但它是在外层智能体的工具内部引发的，而该工具默认的 `failure_error_function` 会将其转换为工具错误。外层运行会继续，外层模型会看到 SDK 的通用错误消息（自 0.23 起不含 Vanzik 的理由；更早的版本会附加它）。要同时结束外层运行，请使用 `inner.as_tool(..., failure_error_function=None)` 构建内层工具（适用于 `as_tool` 接受该参数的版本）；这样，外层智能体上的 `Runner.run` 就会引发 `VanzikDenied`。无论哪种方式，被拒绝的工具都绝不会运行。

如果模型应当看到理由并继续，请添加工具输入 guardrail：

```python
from vanzik.adapters.openai_agents import vanzik_tool_guardrail

@function_tool(tool_input_guardrails=[vanzik_tool_guardrail(guard)])  # 0.7.0+
def run_shell(command: str) -> str:
    ...

# On 0.3.3 – 0.6.x, set the field instead:
# run_shell.tool_input_guardrails = [vanzik_tool_guardrail(guard)]
```

在 `DENY` 或 `REQUIRE_APPROVAL` 时，guardrail 会拒绝该调用：工具不会运行，模型会得到作为工具结果的 Vanzik 消息（`[Vanzik] Action denied.` 加上理由，或审批 URL），并且运行会继续。使用 `raise_on_block=True` 时，它会改为触发 tripwire，`Runner.run` 会引发 `ToolInputGuardrailTripwireTriggered`；guardrail 结果的 `output_info` 保存着 `CheckResult`。guardrail 可以看到工具名称和参数，但看不到描述，因此其作用域推断会跳过描述中的关键字。

guardrail 只在 SDK 运行器内运行；直接调用工具的 `on_invoke_tool` 会跳过它们。`guard_tool` 才是始终触发的执行点。对同一个工具同时使用两者，会对每个调用检查两次。

### 异步

SDK 在 asyncio 事件循环上运行工具，而 `Guard.check` 是阻塞的 HTTP 调用。适配器使用 `asyncio.to_thread` 运行检查，因此缓慢的检查不会使其他任务停滞，并且并行的工具调用会并行接受检查。

---

## browser-use：`GuardedBrowser` + `GuardedPage`

源代码：`plugins/python/vanzik/adapters/browseruse.py`。

### 两种集成方式

**1. 先检查，后操作。** 调用 `check_*` 方法，检查结果，然后自行驱动浏览器：

```python
from vanzik.adapters.browseruse import GuardedBrowser

browser = GuardedBrowser(guard_url="http://localhost:8080", agent_id="browse-bot")

nav = browser.check_navigation("https://example.com")
if nav.allowed:
    await page.goto("https://example.com")
elif nav.needs_approval:
    print(f"Awaiting approval: {nav.approval_url}")
else:
    print(f"Blocked: {nav.reason}")
```

**2. 包装页面。** `wrap_page(page)` 返回 `GuardedPage`。它的每个操作方法都会先检查策略，在拒绝/需要审批时引发 `PermissionError`，否则转发到真实页面：

```python
guarded_page = browser.wrap_page(page)
await guarded_page.goto("https://example.com")  # may raise PermissionError
```

`page` 可以是任何 Playwright 页面。使用 browser-use 0.4 和 0.5 时，来自 `BrowserSession.get_current_page()` 的页面就是 Playwright 页面。browser-use 0.11 返回其自己的页面类型，它具有 `goto` 和 `evaluate`，但没有 `click`、`fill` 或下面的大多数其他方法；通过 `GuardedPage` 调用这些方法时，会先接受检查，然后引发错误。要在 0.11 中使用它们，请将 Playwright 连接到同一浏览器（`chromium.connect_over_cdp(session.cdp_url)`），并包装其页面。

`GuardedPage` 管控以下 14 个方法：

| 方法 | 发送的作用域 | 发送的 `action` |
|---|---|---|
| `goto` | `browser` | `goto` |
| `click`、`press`、`select_option`、`check`、`uncheck` | `browser` | 方法名称 |
| `fill`、`type` | **`data`** | `form_input`（载荷与下文的 `check_form_input` 相同） |
| `evaluate`、`evaluate_handle`、`add_init_script` | `browser` | 方法名称；脚本会脱敏，超过 256 个字符时替换为 `<redacted; len=N>` |
| `set_extra_http_headers` | `browser` | `set_headers`；只发送请求头名称 |
| `expose_function` | `browser` | `expose_function` |
| `route` | `network` | `route` |

只有只读属性 `url`、`title`、`content`、`viewport_size`、`is_closed`、`main_frame` 和 `context` 会透传到真实页面。任何其他属性都会引发 `AttributeError`，而不会在未受管控的情况下到达页面；要覆盖新的 Page 方法，请向 `GuardedPage` 添加受管控的包装器。`guarded_page.frame(...)` 和 `guarded_page.frames` 返回 `GuardedFrame` 对象，它们以相同方式管控 `goto`、`click`、`fill`、`type` 和 `evaluate`（`action` 会带有 `frame.` 前缀，但 `fill` / `type` 除外，它们发送带有 `meta.frame: "true"` 的 `form_input`）。

### 方法

| 方法 | 发送的作用域 | 检查内容 |
|---|---|---|
| `check_navigation(url)` | `browser` | 导航目标 + 提取出的 `domain`。 |
| `check_action(action, target, meta=...)` | `browser` | 点击、截图等。发送 `command: "<action> <target>"`。 |
| `check_form_input(url, field_name, value)` | **`data`** | 在表单字段中输入。使用 `data` 作用域，使策略能够区分内容外发与导航。 |

`check_form_input` 以及 `GuardedPage` 和 `GuardedFrame` 的 `fill` / `type` 方法使用 `data` 作用域，该作用域旨在防止 PII/凭据泄露到 Web 表单中。它们发送 `action: "form_input"`、页面的 `url` 及其 `domain`、`meta.field` = 字段名称（对于 `fill` / `type` 则为选择器），以及 `command` = 经过脱敏的值：长于 256 个字符的值变为 `<redacted; len=N>`，较短的值则会清除标准的机密模式（Bearer 令牌、AWS 密钥、`secret=…` 键值对、`ghp_…`、`xox?-…`）。`data` 作用域的规则可以匹配该 `command`（例如 `pattern: "*ssn:*"`）或 `domain`。审计日志记录的是脱敏后的值。请求字段参见 [Data 作用域](POLICY_REFERENCE.md#data-作用域)。

### 为什么 `goto` 引发异常而不是返回字符串

浏览器导航具有副作用，并且没有自然的“向 LLM 返回文本”的位置：如果 `goto` 在拒绝时静默地不执行任何操作，下游的 `page.content()` 就会针对过时的页面运行。引发 `PermissionError` 会迫使智能体框架进入其重试/失败路径。

---

## MCP：`GuardedMCPServer`

源代码：`plugins/python/vanzik/adapters/mcp.py`。

### 什么是 MCP

[Model Context Protocol](https://modelcontextprotocol.io) 是基于 stdio 的 JSON-RPC 协议，Claude Desktop、Cursor 及类似客户端使用它与工具服务器通信。`GuardedMCPServer` 实现服务器端：它从 stdin 读取 JSON-RPC 请求，对其进行路由，并在 stdout 上写入响应。在真实的处理程序运行之前，每个 `tools/call` 请求都会经过 Vanzik。

### 支持的方法

| 方法 | 行为 |
|---|---|
| `initialize` | 返回固定的 `protocolVersion: "2024-11-05"` + `serverInfo` + `capabilities.tools`。 |
| `notifications/initialized` | 予以确认（没有响应体；JSON-RPC 通知）。 |
| `tools/list` | 返回每个已注册工具的 `name`、`description`、`inputSchema`。 |
| `tools/call` | 策略检查 → 处理程序 → 内容块。 |
| 任何其他方法 | `{ "error": { "code": -32601, "message": "Unknown method: ..." } }` |

### 协议版本固定

`MCP_PROTOCOL_VERSION = "2024-11-05"`。如果客户端在 `initialize.params.protocolVersion` 中请求不同的版本，服务器会**向 stderr 记录 WARN**，并仍以固定的版本响应。在 stdio 传输上，stdout 专用于 JSON-RPC，因此该警告不得写入 stdout。

Python 适配器不协商协议版本；如需完整的版本协商，请改用 `vanzik-mcp-gateway` Go 二进制文件（参见 [`docs/MCP_GATEWAY.md`](MCP_GATEWAY.md)）。如果你在使用 Python 适配器时反复看到该警告，请将客户端降级到 `2024-11-05`。

### 注册工具

```python
from vanzik.adapters.mcp import GuardedMCPServer

server = GuardedMCPServer(
    guard_url="http://localhost:8080",
    agent_id="mcp-claude-desktop",
)

server.add_tool(
    name="read_file",
    description="Read a file from disk",
    input_schema={"type": "object", "properties": {"path": {"type": "string"}}, "required": ["path"]},
    scope="filesystem",
    handler=lambda path: open(path).read(),
)

server.run()  # blocks, reads stdin forever
```

### `tools/call` 上的作用域推断

在 `add_tool` 时为每个工具设置的 `scope` 是默认值。适配器会根据参数升级到更具体的作用域：

- `arguments["url"]` 或 `arguments["domain"]` → `network`（通过 `urlparse` 提取 `domain`）。
- `arguments["path"]` 或 `arguments["file_path"]` → `filesystem`。

参数映射与其他适配器相同：`command`/`cmd`、`url`、`path`/`file_path`，以及用于成本作用域的 `session_id` / `est_cost`。如果工具的作用域为 `shell`，并且没有 `command`/`cmd`，适配器会合成一个：`f"{tool.name} {json.dumps(arguments)}"`，因此即使工具由参数驱动，策略仍可匹配工具名称模式。

### 错误脱敏

如果被包装的处理程序引发异常，适配器会返回：

```
Error (<ExceptionType>): <redacted message>
```

脱敏正则表达式列表就是 `pkg/notify/notify.go` 的 `DefaultRedactor`，逐个模式对应（有测试检查两者完全相同）：Bearer 令牌、AWS `AKIA...`、Slack 令牌（`xox[baprs]-...`）、`secret/token/password/api_key` 的 `key=value`，以及自 1.2.0 起的 `sk-...` LLM 密钥、Google `AIza...` 密钥、GitHub `gh[pousr]_...` 和 `github_pat_...` 令牌、JWT、PEM 私钥以及 `Authorization` / `x-api-key` 请求头的值。未经脱敏的原始异常会写入 stderr，供运维人员查看；只有脱敏后的形式才会越过 JSON-RPC 边界返回给 MCP 客户端。

这一点很重要，因为 MCP 客户端可以是任意程序（Claude Desktop、Cursor、脚本）。简单地用 `str(e)` 泄露 Bearer 令牌，会使其越过信任边界。

### 作为独立的 MCP 服务器运行

模块入口点有两种模式：网关和空服务器。

#### 网关模式（首选，v0.5+）

`--upstream "<command>"` 会启动给定的下游 MCP 服务器，在客户端（Claude Desktop、Cursor……）与上游之间中转 JSON-RPC 帧，并通过 Vanzik 管控每个 `tools/call`：

```bash
python -m vanzik.adapters.mcp \
  --guard-url http://localhost:8080 \
  --upstream "npx -y @modelcontextprotocol/server-filesystem /tmp"
```

Claude Desktop 配置（`~/Library/Application Support/Claude/claude_desktop_config.json`）：

```json
{
  "mcpServers": {
    "vanzik-fs": {
      "command": "python",
      "args": [
        "-m", "vanzik.adapters.mcp",
        "--guard-url", "http://localhost:8080",
        "--upstream", "npx -y @modelcontextprotocol/server-filesystem /tmp"
      ]
    }
  }
}
```

Python 网关是生产环境 `vanzik-mcp-gateway` Go 二进制文件的兼容层级替代方案（参见 [`docs/MCP_GATEWAY.md`](MCP_GATEWAY.md)）。与 Go 二进制文件相比的限制：

- 仅支持单个上游，不合并功能。
- 没有工具名称的命名空间 / 前缀。
- 不转发由服务器发起的通知（`notifications/tools/list_changed`）。
- 只管控 `tools/*`；不管控 `prompts/*` 和 `resources/*`。

#### 空服务器模式（向后兼容）

在没有 `--upstream` 的情况下运行入口点，会启动不注册任何工具的服务器。它适合在自定义代码中通过 `GuardedMCPServer.add_tool(...)` 进行编程式嵌入；原样接入 Claude Desktop 则毫无用处。适配器会在启动时向 stderr 记录 WARN，使完全照搬文档的运维人员能立即看到这一错误配置：

```bash
python -m vanzik.adapters.mcp --guard-url http://localhost:8080
# WARN vanzik.mcp: starting with NO tools registered. Pass --upstream …
```

对于编程式使用，你通常不会调用 `python -m`，而是直接导入该类（见上文“注册工具”）。

---

## 各适配器的通用模式

### 配置底层的 `Guard`

所有适配器都接受 `guard=<Guard instance>`（重用）或 `guard_url=... + agent_id=...`（构造），但 OpenAI Agents SDK 适配器除外，它只接受 `Guard`。请在同一进程中的各适配器之间共享一个 `Guard`，使环境变量回退行为保持一致：

```python
from vanzik import Guard
from vanzik.adapters.langchain import GuardedToolkit
from vanzik.adapters.crewai import guard_crew_tools

shared = Guard("http://localhost:8080", agent_id="multi-framework-agent", api_key="…")
langchain_tools = GuardedToolkit(my_lc_tools, ...).tools  # or inject shared via custom construction
crew_tools = guard_crew_tools(my_crew_tools, ...)
```

### 默认 fail-closed

每个适配器都委托给 `Guard.check(...)`。除非以 `fail_mode="allow"` 构造，否则底层的 `Guard` 为 fail-closed。如果 Vanzik 服务器在开发期间停机，工具会返回拒绝标记；请设置 `fail_mode="allow"` 或在本地运行服务器。

### 成本作用域提示

每个适配器都会将工具输入中的 `session_id` 和 `est_cost` 转发给策略检查。如果你的工具带有这些键（即使只是象征性的），成本作用域规则无需额外接线即可跨框架工作。

### 适配器*不*做的事情

- 它们**不会**在本地限流。限流位于 Vanzik 服务器中。
- 它们**不会**在 `REQUIRE_APPROVAL` 上阻塞。如果你希望阻塞，请自行调用 `guard.wait_for_approval(...)`。
- 它们**不会**修改工具的输入或输出。只有决策会管控执行。
- 它们**不会**尝试根据 `inputSchema`（MCP）对 `arguments` 进行 schema 验证，那是上游协议的职责。

---

## 相关文档

- [`docs/SDK_PYTHON.md`](SDK_PYTHON.md)：底层 `Guard` 客户端参考。
- [`docs/POLICY_REFERENCE.md`](POLICY_REFERENCE.md)：各适配器所发出的作用域（`shell`、`filesystem`、`network`、`browser`、`data`、`cost`）。
- [`docs/TROUBLESHOOTING.md`](TROUBLESHOOTING.md)：与适配器相关的故障症状。
- `plugins/python/vanzik/adapters/*.py`：事实来源；上文记录的所有行为都有代码支撑。
