# OpenAI Agents SDK：Vanzik 适配器

[English](../../../examples/openai-agents-config.md) | **简体中文**

一个最小的 OpenAI Agents SDK 智能体（一个智能体、一个 shell 工具），其函数工具由 Vanzik Python 适配器管控。`guard_tools` 返回智能体 `FunctionTool` 的副本，这些副本会在工具主体运行之前调用 `Guard.check`，因此被拒绝的调用绝不会执行。

> 来源：<https://openai.github.io/openai-agents-python/tools/>（验证于 2026-10-14）。该适配器支持 `openai-agents>=0.3.3,<1.0`（[`plugins/python/pyproject.toml`](../../../plugins/python/pyproject.toml) 中的版本约束）；0.23.x 是经过验证的版本。

## 前置条件

- Python 3.10+
- `pip install 'vanzik[openai-agents]'`
- 用于智能体模型的有效 `OPENAI_API_KEY`
- `PATH` 中的 `vanzik` 二进制文件：

  ```bash
  go install lictorate.com/vanzik/v2/cmd/vanzik@latest
  ```

## 此配置的作用

```mermaid
flowchart TB
    accTitle: OpenAI Agents SDK 中受管控的工具
    accDescr: 模型流量直接发往 OpenAI。每个受防护的工具在运行之前都会询问 Vanzik 服务器。
    model["OpenAI 模型"]
    runner["Runner.run"]
    tool["受防护的工具"]
    server["Vanzik 服务器<br/>127.0.0.1:8080"]
    runs["run_shell 运行"]
    raises["Runner.run<br/>引发异常"]
    model <-->|"不受管控"| runner
    runner -->|"工具调用"| tool
    tool <-->|"检查，决策"| server
    tool -->|"ALLOW"| runs
    tool -->|"DENY 或<br/>REQUIRE_APPROVAL"| raises

    classDef neutral fill:#6b74821a,stroke:#6b7482
    classDef vanzik fill:#b4453f26,stroke:#b4453f,stroke-width:2px
    classDef allow fill:#2da44e26,stroke:#2da44e,stroke-width:2px
    classDef deny fill:#e5534b26,stroke:#e5534b,stroke-width:2px
    class model,runner neutral
    class tool,server vanzik
    class runs allow
    class raises deny
```

只有工具经过 Vanzik；模型流量直接发往 OpenAI。如需同时在线路上管控模型的工具调用，参见[与 LLM API 代理叠加使用](#与-llm-api-代理叠加使用)。

## 设置（3 个步骤）

1. **安装 SDK 及其可选依赖：**

   ```bash
   pip install 'vanzik[openai-agents]'
   ```

2. 在一个终端中**启动 Vanzik 中央服务器**：

   ```bash
   export VANZIK_API_KEY="$(openssl rand -hex 32)"
   vanzik server \
       --policy configs/default.yaml \
       --dashboard \
       --watch \
       --api-key "$VANZIK_API_KEY"
   ```

3. 在第二个终端中**运行示例**：

   ```bash
   export OPENAI_API_KEY=sk-...
   python examples/openai-agents-config.py "list the files in /tmp"
   ```

   `VANZIK_URL` 会覆盖服务器地址（默认 `http://localhost:8080`）。

## 验证

使用 `configs/default.yaml` 时：

- **ALLOW：** `"list the files in /tmp"`。模型调用 `run_shell({"command": "ls /tmp"})`，它匹配 `shell` 作用域中的 `allow: ls *`。工具会运行，智能体以文件列表作答。
- **REQUIRE_APPROVAL：** `"delete /tmp/vanzik-demo recursively"`。`rm -rf /tmp/vanzik-demo` 匹配 `require_approval: rm -rf *`。工具不会运行；`Runner.run` 引发 `VanzikApprovalRequired`，脚本打印审批 URL 并以 3 退出。请在仪表盘上批准，然后重新运行。
- **DENY：** 策略所拒绝的任何命令（例如被 `dd if=/dev/*` 规则阻止的 `dd if=/dev/zero of=/tmp/x`）都会引发 `VanzikDenied`；脚本打印理由并以 1 退出。

仪表盘会实时显示每个决策，智能体 ID 为 `openai-agents-example`。

## 常见易错点

- **拒绝会结束运行。** 执行点位于工具自身的 `failure_error_function` 之外，因此模型不会将拒绝视为工具结果：`Runner.run` 会引发异常。如果模型应当看到理由并选择其他操作，请改为（或同时）将 `vanzik_tool_guardrail(guard)` 附加为工具输入 guardrail。参见 [`docs/ADAPTERS.md`](../ADAPTERS.md) 的 OpenAI Agents SDK 一节。
- **用作工具的智能体。** 如果受管控的工具属于由外层智能体通过 `inner.as_tool()` 调用的内层智能体，外层工具默认的 `failure_error_function` 会将拒绝转换为通用的工具错误，外层运行会继续。请传入 `inner.as_tool(..., failure_error_function=None)` 以使其向外传播。无论哪种方式，被拒绝的工具都绝不会运行。
- **只有函数工具可以受管控。** `WebSearchTool` 之类的托管工具在 OpenAI 的服务器上运行，因此 `guard_tools` 会为它们引发 `TypeError`。来自智能体 `mcp_servers` 的工具不经过 `tools`；请使用 [`vanzik-mcp-gateway`](../MCP_GATEWAY.md) 管控它们。
- **工具未声明的参数会被忽略。** 检查所看到的是投影到工具 JSON schema 上的参数，也就是 SDK 传给工具的内容。如果某个调用将同一参数的两个名称设置为不同的值（`command` 和 `cmd`，或 `path` 和 `file_path`），则会在不与服务器往返的情况下被拒绝。
- **两个 API 密钥，两种用途。** `OPENAI_API_KEY` 用于模型。`VANZIK_API_KEY` 是中央服务器审批端点的 Bearer 令牌；`/v1/check` 不需要它。

## 与 LLM API 代理叠加使用

`vanzik-llm-proxy` 支持 OpenAI Chat Completions 通信格式，而不支持 Agents SDK 默认使用的 Responses API。如需让模型同样经过代理，请将 SDK 切换到 Chat Completions，并将 OpenAI 客户端指向代理：

```python
from agents import set_default_openai_api

set_default_openai_api("chat_completions")
# and export OPENAI_BASE_URL=http://127.0.0.1:8081/v1
```

代理只知道其默认映射中的工具名称，而 `run_shell` 不在其中：未映射时，它会以作用域 `unmapped` 到达 `/v1/check` 并被拒绝。请在代理所加载的策略中将其映射到 `shell`（将该条目添加到 `configs/default.yaml` 中现有的 `tool_scope_map:` 列表）：

```yaml
tool_scope_map:
  - pattern: run_shell
    scope: shell
```

对于映射到 `shell` 的工具，代理会检查其 `command` 参数，这与适配器所检查的命令相同。随后，代理管控模型响应中的工具调用，适配器管控本地 Python 运行的内容。代理的设置参见 [`openai-sdk-config.md`](openai-sdk-config.md)。
