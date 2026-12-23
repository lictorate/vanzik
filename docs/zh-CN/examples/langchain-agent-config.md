# LangChain：Vanzik LLM API 代理

[English](../../../examples/langchain-agent-config.md) | **简体中文**

一个最小的 LangChain 智能体（`langchain_openai.ChatOpenAI` + 通过 `bind_tools` 绑定的 Python 工具），经由 Vanzik LLM API 代理接入。使用 OpenAI 提供商的现有 LangChain 代码，在传入一个 `base_url=` 参数（或导出一个环境变量）之后无需更改即可工作。

> 来源：
> - <https://docs.langchain.com/oss/python/integrations/chat/openai>（验证于 2026-05-05）。langchain-openai 1.x 的签名直接使用 `base_url=`。旧版的 `openai_api_base=` 参数仍被接受，但 `base_url=` 是文档所记录的形式。
> - [`plugins/python/pyproject.toml`](../../../plugins/python/pyproject.toml) 中的 `langchain` 可选依赖约束了 `langchain>=1.3.9,<2.0` 和 `langchain-core>=1.3.3,<2.0`；验证本示例时，langchain 1.2.x 和 langchain-core 1.3.x 是当时的最新版本。

## 前置条件

- Python 3.10+
- `pip install "langchain>=1.3.9,<2.0" "langchain-openai>=1.1.14"`
- 有效的 `OPENAI_API_KEY`（代理会原样转发它）
- `PATH` 中的两个 `vanzik` 二进制文件：

  ```bash
  go install lictorate.com/vanzik/v2/cmd/vanzik@latest
  go install lictorate.com/vanzik/v2/cmd/vanzik-llm-proxy@latest
  ```

## 此配置的作用

```mermaid
flowchart TB
    accTitle: LangChain 通过 LLM API 代理
    accDescr: LangChain 将模型调用发送到代理，代理转发这些调用，并就响应中的每个工具调用向 Vanzik 服务器请求检查。
    client["你的脚本<br/>LangChain ChatOpenAI"]
    proxy["vanzik-llm-proxy<br/>127.0.0.1:8081"]
    server["Vanzik 服务器<br/>127.0.0.1:8080"]
    provider["api.openai.com"]
    client <-->|"模型调用"| proxy
    proxy <-->|"检查，决策"| server
    proxy <-->|"转发的调用"| provider

    classDef neutral fill:#6b74821a,stroke:#6b7482
    classDef vanzik fill:#b4453f26,stroke:#b4453f,stroke-width:2px
    class client,provider neutral
    class proxy,server vanzik
```

LangChain 的 `ChatOpenAI(base_url=...)` 构造函数会设置底层 OpenAI 客户端的 `base_url`。每个 `bind_tools(...).invoke(...)` / `stream(...)` 调用都会先到达代理；响应中的工具调用会被缓冲、管控，然后刷新或改写为合成的拒绝回复。

## 设置（5 个步骤）

1. **安装 LangChain 可选依赖**（与 `plugins/python/pyproject.toml` 中的版本约束一致）：

   ```bash
   pip install "langchain>=1.3.9,<2.0" "langchain-openai>=1.1.14"
   ```

2. **生成 Vanzik 的 API 密钥：**

   ```bash
   export VANZIK_API_KEY="$(openssl rand -hex 32)"
   ```

3. 在一个终端中**启动 Vanzik 中央服务器**：

   ```bash
   vanzik server \
       --policy configs/default.yaml \
       --dashboard \
       --watch \
       --api-key "$VANZIK_API_KEY"
   ```

4. 在第二个终端中**启动 LLM API 代理**：

   ```bash
   vanzik-llm-proxy \
       --listen 127.0.0.1:8081 \
       --policy configs/default.yaml \
       --guard-url http://127.0.0.1:8080 \
       --api-key "$VANZIK_API_KEY"
   ```

5. **将 LangChain 指向代理**并运行示例：

   ```bash
   export OPENAI_API_KEY=sk-...
   export OPENAI_BASE_URL=http://127.0.0.1:8081/v1   # optional;
                                                     # script also
                                                     # passes base_url=
   python examples/langchain-agent-config.py
   ```

## 配置自定义工具名称

该脚本定义了一个名为 `list_tmp_files` 的工具。Vanzik 的默认 LLM 工具作用域映射（位于 [`pkg/llmproxy/scope_map.go`](../../../pkg/llmproxy/scope_map.go)）没有该名称的条目，它不是随附的内置名称之一（`bash`、`read_file`、`write_file`、`web_search`……）。代理会以 `scope: unmapped` 分派该调用，除非存在显式的 `unmapped` 规则，否则引擎会将其视为默认拒绝。

解决方法：在你的策略中将该工具映射到某个作用域，并在那里允许它。

```yaml
# In your policy file (configs/default.yaml or your own)
tool_scope_map:
  - pattern: "list_tmp_files"
    scope: shell

rules:
  - scope: shell
    allow:
      - pattern: "list_tmp_files"
```

`tool_scope_map` 是由 `pattern` / `scope` 条目组成的列表。对于映射到 `shell` 的工具，代理会检查该工具的 `command` 参数；`list_tmp_files` 不接受参数，因此检查会以工具名称作为命令运行，这就是 `allow` 规则使用该名称的原因。在 `configs/default.yaml` 中，请将该映射添加到现有 `tool_scope_map:` 列表的顶部，并将 `pattern:` 行添加到现有 `shell` 配置块的 `allow:` 列表，而不是添加第二个 `shell` 配置块（第二个配置块会合并到第一个中，并且 `vanzik validate` 会就此发出警告）。

当你保存策略文件时，代理会自行重新加载它；`vanzik server` 也是如此。完整的 schema 参见 [`docs/POLICY_REFERENCE.md` § “LLM API 代理工具作用域映射”](../POLICY_REFERENCE.md)。

## 验证

在上述映射和 allow 规则就位之后：

- **ALLOW：** 智能体调用 `list_tmp_files()`；审计会记录作用域 `shell`、命令 `list_tmp_files`、规则 `allow:shell:list_tmp_files`。脚本的 `tool_calls` 分支会运行，本地 Python 函数会执行，并打印结果。仪表盘会记录带有 `transport=llm_api_proxy` 的 `ALLOW`。
- **DENY：** 将 `- pattern: "list_tmp_files"` 添加到 `shell` 配置块的 `deny:` 列表。重新运行，代理会将响应改写为助手文本：`response.tool_calls` 为空，`response.content` 以 `Vanzik denied this action.` 开头，后跟理由和规则。
- **REQUIRE_APPROVAL：** 改为将同一模式放在 `require_approval:` 之下。拒绝文本会包含审批 ID。批准之后如需恢复：(1) 从拒绝回复的 `Approval ID: ap_…` 行复制该 ID；(2) 在仪表盘上或使用 `POST /v1/approve/<id>` 批准它；(3) 带上 `X-Vanzik-Approval-ID` 请求头再次发送相同的请求，例如 `ChatOpenAI(..., default_headers={"X-Vanzik-Approval-ID": approval_id})`。当模型重复相同的工具调用时，它会以 ALLOW 返回。该 ID 只能使用一次，且仅适用于该操作；不带该请求头的重试会得到新的审批。参见 [`docs/LLM_API_PROXY.md`](../LLM_API_PROXY.md) § 11.3。

如果没有任何 `tool_scope_map` 条目，代理会报告 `scope: unmapped`，并应用引擎落入末尾时的默认拒绝：这是有意的 fail-closed 设计（按照约定，策略作者未曾见过的工具会被拒绝）。

## 检查审计日志

```bash
vanzik audit --transport llm_api_proxy --limit 20
```

每个条目都带有 `meta.provider="openai"`、`meta.tool_call_id`（OpenAI 的 `call_xxx` ID），以及从工具作用域映射解析出的作用域。

## 常见易错点

- **`base_url=` 与 `openai_api_base=`。** langchain-openai 1.x 两者都接受；新代码应使用 `base_url=`（今后文档所记录的形式，与底层的 OpenAI SDK 一致）。
- **`bind_tools` 是现代 API。** 较旧的 LangChain 代码使用 `convert_to_openai_function` + 手动提取函数调用。langchain-core 1.x 的 `bind_tools` 返回一个为你处理工具调用解析的 Runnable；该脚本使用的就是这条路径。
- **异步 / 流式传输。** 为清晰起见，该脚本使用同步的 `invoke(...)`。`stream(...)` 和 `ainvoke(...)` 的工作方式相同：代理的暂停/恢复机制位于提供商一侧，而不是框架一侧。
- **`tool_calls` 与 `additional_kwargs.tool_calls`。** 不同的 langchain-openai 版本以不同的属性名呈现工具调用。该脚本读取 `response.tool_calls`，这是现代（1.x）的位置。在较旧的版本上，你可能需要 `response.additional_kwargs["tool_calls"]`。
- **工具的执行由你负责。** Vanzik 管控的是*调用*，而本地 Python 函数的*执行*不受防护。如果你希望两端都受到管控，还请在工具的 `_run` 内接入 Vanzik Python SDK 的 `Guard.check(...)`。参见 [`docs/SDK_PYTHON.md`](../SDK_PYTHON.md)。

## 与 Vanzik LangChain 适配器搭配使用

Python SDK 随附 `GuardedTool` 包装器，它会在工具的 `invoke` 内添加 `Guard.check` 调用。你可以将其叠加在代理之上，以实现纵深防御：代理管控模型*在线路上*发出的内容，而 `GuardedTool` 管控本地 Python 实际运行的内容。包装模式参见 [`docs/ADAPTERS.md`](../ADAPTERS.md)。

## CrewAI

CrewAI 的 `LLM(...)` 包装了 LiteLLM，后者遵循相同的、与 OpenAI 兼容的 base URL。在 CrewAI 中请使用相同的设置：参见 [`crewai-agent-config.md`](crewai-agent-config.md)。
