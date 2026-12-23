# LLM API 代理快速开始（90 秒）

[English](../QUICKSTART_LLM_PROXY.md) | **简体中文**

不到 90 秒，你就能从“OpenAI SDK 直接调用 api.openai.com”变为“OpenAI SDK 的调用流经 Vanzik，且每个工具调用都受策略管控”。

完成后，你的智能体发起的每个 `chat.completions.create(...)` 调用都会经过 Vanzik，依据 YAML 策略进行评估，并实时显示在仪表盘上，你可以在那里批准 / 拒绝。

## 前置条件

- **Python 3.10+** 和 OpenAI SDK：`pip install "openai>=1.0"`
- 有效的 `OPENAI_API_KEY`（代理会将其原样转发给 `api.openai.com`）
- **Go 1.26+**，用于 `go install`：<https://go.dev/dl/>

本教程使用 OpenAI SDK。同样的方式也适用于 Anthropic、LangChain 和 CrewAI，可直接运行的脚本参见 [`examples/`](../../examples/)。

## 30 秒：安装 Vanzik

```bash
go install lictorate.com/vanzik/v2/cmd/vanzik@latest
go install lictorate.com/vanzik/v2/cmd/vanzik-llm-proxy@latest
```

确认两个二进制文件都在 `PATH` 中：

```bash
which vanzik vanzik-llm-proxy
# /Users/you/go/bin/vanzik
# /Users/you/go/bin/vanzik-llm-proxy
```

如果 `which` 什么也没找到，请将 `$(go env GOPATH)/bin` 添加到 shell 的 `PATH`，并重新加载 rc 文件。

## 30 秒：启动策略服务器 + 代理

你需要并行运行两个 Vanzik 进程：中央策略服务器（端口 8080）和 LLM API 代理（端口 8081）。生成一个共享的 API 密钥，然后启动两者。

在第一个终端中：

```bash
export VANZIK_API_KEY="$(openssl rand -hex 32)"

git clone https://github.com/lictorate/vanzik.git
cd vanzik

vanzik server \
    --policy configs/default.yaml \
    --dashboard \
    --watch \
    --api-key "$VANZIK_API_KEY"
```

在 <http://127.0.0.1:8080/dashboard> 打开仪表盘，用该 API 密钥登录。让这个终端保持运行。

在第二个终端中（相同的环境，相同的密钥）：

```bash
export VANZIK_API_KEY="<paste the key from the first terminal>"

vanzik-llm-proxy \
    --listen 127.0.0.1:8081 \
    --policy configs/default.yaml \
    --guard-url http://127.0.0.1:8080 \
    --api-key "$VANZIK_API_KEY"
```

如果没有设置 `--proxy-api-key`，代理会拒绝绑定到非回环主机，其中包括 `:8081` 这样的空主机（它会监听所有网络接口），因此 localhost 默认配置从设计上就是安全的。

## 30 秒：让你的代码指向代理

在第三个终端中：

```bash
export OPENAI_API_KEY=sk-...                       # your real OpenAI key
export OPENAI_BASE_URL=http://127.0.0.1:8081/v1    # the proxy

python examples/openai-sdk-config.py
```

该示例让模型通过 `bash` 工具列出 `/tmp`。默认策略的 `shell` 规则会允许（ALLOW）它；脚本触发后一秒之内，仪表盘就会记录一个带有 `transport=llm_api_proxy` 的 `ALLOW` 事件。

## 验证（最有成就感的部分）

在 <http://127.0.0.1:8080/dashboard> 观察仪表盘。你应该会看到一个 `ALLOW` 条目，其中包含：

- transport 标签：`llm_api_proxy`（紫色）
- scope：`shell`（内置的作用域映射将 `bash` 工具映射到 `shell`）
- command：模型要求运行的 shell 命令，例如 `ls /tmp`；对于映射到 shell 的工具，代理检查的是工具的 `command` 参数，而不是工具名称。工具名称（`bash`）位于审计条目的 `request.meta.tool_name` 中。

现在编辑 `configs/default.yaml`，添加一条拒绝规则：

```yaml
rules:
  - scope: shell
    deny:
      - pattern: "rm -rf *"
    # ... existing rules ...
```

`vanzik server` 会自动重新加载策略文件（无需任何标志；`--watch` 只是把重新加载活动写入日志），而裁决由服务器给出。代理也会重新加载自己的那份副本，但仅用于刷新其 `tool_scope_map`。修改 `examples/openai-sdk-config.py` 中的提示词，让模型执行 `rm -rf /etc`，然后重新运行。模型发出一个工具调用；Vanzik 在流中途将其拦截，并把响应改写为一段合成的助手文本：

```
Vanzik denied this action.

Reason: Action denied by shell deny rule
Rule: deny:shell:rm -rf *
```

仪表盘会记录一个 `DENY`。无需更改 SDK，也无需更改智能体代码：模型的工具调用根本不会到达你的脚本。

整个闭环就是这样。每个工具调用 → 策略检查 → 审计日志 → 实时仪表盘。ALLOW 情况下的工具增量与上游字节逐字节相同；DENY/REQUIRE_APPROVAL 情况下的增量会被就地改写为符合提供商格式的合成拒绝回复。

## 后续步骤

- **自定义策略：** 完整 schema 参见 [`docs/POLICY_REFERENCE.md`](POLICY_REFERENCE.md)，其中包括 `require_approval` 规则，它会暂停调用，直到你点击仪表盘上的批准按钮。`tool_scope_map:` 部分是 LLM 代理专用的配置项，参见 [`docs/POLICY_REFERENCE.md` §“LLM API 代理工具作用域映射”](POLICY_REFERENCE.md)。
- **Anthropic Messages API。** 流程相同，改为设置 `ANTHROPIC_BASE_URL`；请注意其路径约定**不带 `/v1`**。参见 [`examples/anthropic-sdk-config.py`](../../examples/anthropic-sdk-config.py) 和 [`anthropic-sdk-config.md`](examples/anthropic-sdk-config.md)。
- **LangChain / CrewAI。** 同样使用 `base_url=` 参数，只是 LLM 构造函数不同。参见 [`examples/langchain-agent-config.py`](../../examples/langchain-agent-config.py) 和 [`examples/crewai-agent-config.py`](../../examples/crewai-agent-config.py)。
- **MCP 网关**：另一个代理。如果你的智能体使用 MCP（Claude Desktop、Cursor、Cline、Continue、Zed），LLM API 代理就不是合适的工具，请使用 MCP 网关。参见 [`docs/QUICKSTART_MCP.md`](QUICKSTART_MCP.md)。
- **审批流程导览：** [`docs/APPROVAL_WORKFLOW.md`](APPROVAL_WORKFLOW.md) 展示了 `REQUIRE_APPROVAL` 决策如何呈现在仪表盘 / Slack / webhook 上，以及审批 ID 如何经由 `/v1/check` 往返传递，使模型能够在不丢失上下文的情况下重试。
- **流式通信格式设计。** SSE 流的暂停/恢复/改写机制记录在 [`docs/LLM_API_PROXY.md` § 5](LLM_API_PROXY.md) 中。如果你需要调试解析器的边界情况，或将支持范围扩展到新的提供商，请阅读该节。
- **威胁模型。** 对于已配置的 base URL，代理在线路层执行管控；但掌控自身运行时的智能体仍可通过忽略 `OPENAI_BASE_URL` 并直接指向 api.openai.com 来绕过它。在把它当作最后一道防线之前，请先阅读 [README § 限制与威胁模型](../../README.zh-CN.md#限制与威胁模型)。
