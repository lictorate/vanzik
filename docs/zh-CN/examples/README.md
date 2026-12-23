# 集成示例

[English](../../../examples/README.md) | **简体中文**

适用于 Vanzik 各集成路径、可直接复制粘贴使用的配置。每个示例最近一次对照上游客户端文档的验证日期为 **2026-05-05**；每个 `<client>-config.md` 文件都注明了来源 URL 和验证日期。

## MCP 网关

网关二进制文件为 `vanzik-mcp-gateway`（Go 1.26+，`go install lictorate.com/vanzik/v2/cmd/vanzik-mcp-gateway@latest`）。它位于 MCP 客户端与一个或多个下游 MCP 服务器之间，通过 Vanzik 中央服务器的 `/v1/check` 管控每个 `tools/call`。通信格式的设计参见 [`docs/MCP_GATEWAY.md`](../MCP_GATEWAY.md)，90 秒教程参见 [`docs/QUICKSTART_MCP.md`](../QUICKSTART_MCP.md)。

| 客户端 | 配置文件 | 所在位置 |
|---|---|---|
| Claude Desktop | [`claude-desktop-config.json`](../../../examples/claude-desktop-config.json) | macOS `~/Library/Application Support/Claude/claude_desktop_config.json`；Windows `%APPDATA%\Claude\claude_desktop_config.json` |
| Cursor | [`cursor-config.json`](../../../examples/cursor-config.json) | 全局 `~/.cursor/mcp.json`，或按项目 `<workspace>/.cursor/mcp.json` |
| Cline（VS Code） | [`cline-config.json`](../../../examples/cline-config.json) | 位于 VS Code 的 `globalStorage/saoudrizwan.claude-dev/settings/cline_mcp_settings.json`（请使用应用内的 “Configure MCP Servers” 按钮） |
| Continue.dev | [`continue-config.json`](../../../examples/continue-config.json)（旧版）或 [`continue-config.md`](continue-config.md) 中的 YAML | `~/.continue/config.json` 或 `<workspace>/.continue/mcpServers/*.yaml` |
| Zed | [`zed-config.json`](../../../examples/zed-config.json) | `~/.config/zed/settings.json`（键：`context_servers`，而不是 `mcpServers`） |

每个 `<client>-config.json` 都有一个对应的 `<client>-config.md`，其中包含权威的文件路径、特定于操作系统的易错点、来源文档 URL + 验证日期，以及具体的验证步骤。这些指南共用下面的设置，只说明各自客户端的不同之处。

### 下游服务器

这些配置会启动三个下游 MCP 服务器，各有自己的启动器：

| 上游 | 启动器 | 安装 |
|---|---|---|
| `fs`：文件系统服务器 | `npx` | [Node.js](https://nodejs.org/) 20+ |
| `fetch`：fetch 服务器 | `uvx` | [uv](https://docs.astral.sh/uv/getting-started/installation/) |
| `github`：[GitHub 的 MCP 服务器](https://github.com/github/github-mcp-server) | `docker` | [Docker](https://docs.docker.com/get-started/get-docker/) |

请为你要保留的上游安装启动器，并删除不需要的 `--upstream` 条目；每个条目都是网关随自身启动的一个子进程。更多服务器：<https://github.com/modelcontextprotocol/servers>。缺少某个启动器只会禁用对应的命名空间：网关会记录 `info mcpgw: startup: upstream "fetch" failed to spawn: …`，并继续提供其他上游。GitHub 服务器从配置的 `env` 块中读取 `GITHUB_PERSONAL_ACCESS_TOKEN`；网关会将其环境传给每个上游，而 `docker run -e GITHUB_PERSONAL_ACCESS_TOKEN` 会将该变量转发到容器中。

### 策略文件

这些配置将 `--policy` 指向 `/etc/vanzik/default.yaml`，即以 root 身份运行[单行安装程序](../SETUP.md#1-安装)时写入的入门策略；请使用同一文件启动中央服务器。用户级安装之后，入门策略位于 `~/.config/vanzik/default.yaml`：请在配置中填写其绝对路径（例如 `/home/you/.config/vanzik/default.yaml`），因为没有任何程序会在那里展开 `~`。使用 `go install` 安装？请将本仓库中的 `configs/default.yaml` 复制到位：

```bash
sudo mkdir -p /etc/vanzik
sudo cp configs/default.yaml /etc/vanzik/default.yaml
```

使用 `--policy-mode strict` 时，如果该文件不存在，网关会以 1 退出。

### API 密钥处理

**不要**将 `--api-key "$VANZIK_API_KEY"` 作为 `args` 条目传入。这些客户端都不会对 `args` 中的 `$VAR` 进行 shell 展开，因此网关会收到字面字符串 `$VANZIK_API_KEY`，并将其作为密钥发送。请将密钥放在配置的 `env` 块中（从你的 shell 或机密存储中填充，而不是直接粘贴原文），并省略 `--api-key`：没有该标志时，网关会从其环境中读取 `VANZIK_API_KEY`。将密钥原文写入 `args` 也可以工作，但会将机密信息固化到配置文件中。

目前，网关只调用 `/v1/check`，而服务器对其保持开放，因此密钥缺失或为字面变量名并不会使它停止工作。尽管如此，该密钥仍是它在每次调用中发送的 Bearer 令牌，因此请设置真实的密钥。

### 租户 ID

`--tenant-id` 选择由哪个租户的策略来评估网关的调用（它们会发往 `/v1/t/<tenant>/check`）。请保留 `local`（即服务器通过 `--policy` 加载的策略），除非你已使用 `vanzik tenant put <id> --policy <file.yaml>` 在中央服务器上注册了其他租户。对于服务器未知的租户，会应答 `404`，网关将其视同服务器不可达：由 `--fail-mode` 决定，因此使用 `deny` 时，每个调用都会被拒绝。

## LLM API 代理

代理二进制文件为 `vanzik-llm-proxy`（Go 1.26+，`go install lictorate.com/vanzik/v2/cmd/vanzik-llm-proxy@latest`）。它支持 OpenAI Chat Completions 和 Anthropic Messages 通信格式，将流量转发到真实的上游，并通过 Vanzik 中央服务器的 `/v1/check` 管控响应流中的工具调用。已经使用 OpenAI / Anthropic SDK 的现有代码，在设置一个环境变量之后无需更改即可工作。通信格式的设计参见 [`docs/LLM_API_PROXY.md`](../LLM_API_PROXY.md)，90 秒教程参见 [`docs/QUICKSTART_LLM_PROXY.md`](../QUICKSTART_LLM_PROXY.md)。

| SDK | 示例 | 路径约定 |
|---|---|---|
| OpenAI Python | [`openai-sdk-config.py`](../../../examples/openai-sdk-config.py) + [`openai-sdk-config.md`](openai-sdk-config.md) | `OPENAI_BASE_URL=http://127.0.0.1:8081/v1`（带 `/v1`） |
| Anthropic Python | [`anthropic-sdk-config.py`](../../../examples/anthropic-sdk-config.py) + [`anthropic-sdk-config.md`](anthropic-sdk-config.md) | `ANTHROPIC_BASE_URL=http://127.0.0.1:8081`（不带 `/v1`） |
| LangChain | [`langchain-agent-config.py`](../../../examples/langchain-agent-config.py) + [`langchain-agent-config.md`](langchain-agent-config.md) | `ChatOpenAI(base_url="http://127.0.0.1:8081/v1")` |
| CrewAI | [`crewai-agent-config.py`](../../../examples/crewai-agent-config.py) + [`crewai-agent-config.md`](crewai-agent-config.md) | `LLM(base_url="http://127.0.0.1:8081/v1", ...)` |

每个示例都可以端到端运行（在 `pip install` 之后执行 `python <file>.py`），包括拒绝的情况：DENY 或 REQUIRE_APPROVAL 会以普通助手文本的形式到达，通过 Anthropic 的 `messages.stream()` 时也是如此。配套的 `.md` 会逐步说明两个二进制文件的设置、使用随附默认策略时预期的 ALLOW / DENY / REQUIRE_APPROVAL 行为（`dd if=/dev/zero of=/dev/sda` 被拒绝；`sudo …` 和 `rm -rf …` 需要审批；LangChain 和 CrewAI 的工具首先需要一个 `tool_scope_map` 条目和一条 allow 规则）、如何使用 `X-Vanzik-Approval-ID` 请求头恢复已批准的调用，以及特定于 SDK 的易错点。快速开始：[`docs/QUICKSTART_LLM_PROXY.md`](../QUICKSTART_LLM_PROXY.md)。

## 其他集成路径

- **OpenAI Agents SDK 适配器。** [`openai-agents-config.py`](../../../examples/openai-agents-config.py) + [`openai-agents-config.md`](openai-agents-config.md)：一个 OpenAI Agents SDK 智能体，其函数工具通过 `guard_tools` 在进程内受管控。LLM API 代理支持 Chat Completions，而不支持 Agents SDK 默认使用的 Responses API；该指南展示了如何将两者叠加使用。
- **SDK（兼容层级）。** [`quickstart.py`](../../../examples/quickstart.py)：Python SDK 示例，在智能体代码中显式调用 `Guard.check(...)`。该 SDK 的文档位于 [`docs/SDK_PYTHON.md`](../SDK_PYTHON.md)。请在代理不适用时（离线脚本、自定义传输）使用它；只要两者都可用，就请将其与代理搭配使用。
