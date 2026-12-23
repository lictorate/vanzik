# CrewAI：Vanzik LLM API 代理

[English](../../../examples/crewai-agent-config.md) | **简体中文**

一个最小的 CrewAI Crew（一个智能体、一个工具、一个任务），通过传入 `base_url=` 设置为代理的 CrewAI `LLM(...)` 实例，经由 Vanzik LLM API 代理接入。CrewAI 将 LLM 调用委托给 LiteLLM，后者将与 OpenAI 兼容的 base URL 转发给其 OpenAI 客户端。

> 来源：<https://docs.crewai.com/en/learn/llm-connections>（验证于 2026-05-05）。`LLM(model=..., base_url=..., api_key=...)` 构造函数是 crewai 1.14.x 的规范形式。`OPENAI_API_BASE` 和 `OPENAI_BASE_URL` 环境变量都会通过 LiteLLM 的解析链作为回退值得到遵循。

## 前置条件

- Python 3.10+
- `pip install "crewai>=1.0,<2.0"`（与 [`plugins/python/pyproject.toml`](../../../plugins/python/pyproject.toml) 中的版本约束一致）
- 有效的 `OPENAI_API_KEY`（由 LiteLLM 经代理转发给 OpenAI）
- `PATH` 中的两个 `vanzik` 二进制文件：

  ```bash
  go install lictorate.com/vanzik/v2/cmd/vanzik@latest
  go install lictorate.com/vanzik/v2/cmd/vanzik-llm-proxy@latest
  ```

## 此配置的作用

```mermaid
flowchart TB
    accTitle: CrewAI 通过 LLM API 代理
    accDescr: CrewAI 将模型调用发送到代理，代理转发这些调用，并就响应中的每个工具调用向 Vanzik 服务器请求检查。
    client["你的 crew<br/>CrewAI LLM<br/>客户端"]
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

CrewAI 智能体循环不作修改。模型在一个轮次中发出的每个工具调用，都会在响应到达 CrewAI 之前受到 Vanzik 管控。

## 设置（5 个步骤）

1. **安装 CrewAI：**

   ```bash
   pip install "crewai>=1.0,<2.0"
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

5. **将 CrewAI 指向代理**并运行示例：

   ```bash
   export OPENAI_API_KEY=sk-...
   export OPENAI_API_BASE=http://127.0.0.1:8081/v1
   export OPENAI_BASE_URL=http://127.0.0.1:8081/v1
   python examples/crewai-agent-config.py
   ```

   该示例还会将 `base_url=` 显式传给 `LLM(...)`，因此这些环境变量是双重保险。

## 配置自定义工具名称

该脚本定义了一个名为 `list_tmp_files` 的 CrewAI 工具。与 LangChain 示例一样，它不在 Vanzik 随附的工具作用域映射中，因此请在你的策略中将其映射到某个作用域，并在那里允许它：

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

当你保存策略文件时，代理会自行重新加载它；`vanzik server` 也是如此。

## 验证

- **ALLOW：** 使用上述映射和 allow 规则时，智能体的 `list_tmp_files` 调用会得到 ALLOW（`allow:shell:list_tmp_files`），并执行本地的 `_run`。CrewAI 的详细日志会显示工具结果；仪表盘会记录带有 `transport=llm_api_proxy` 的 `ALLOW`。
- **DENY：** 将 `- pattern: "list_tmp_files"` 添加到 `shell` 配置块的 `deny:` 列表。重新运行，代理会将 LLM 的响应改写为合成的拒绝文本。CrewAI 的智能体循环会读取该助手文本并调整其计划；最终的 crew 结果是经由智能体推理传递的拒绝文本。
- **REQUIRE_APPROVAL：** 改为将同一模式放在 `require_approval:` 之下。拒绝文本会包含审批 ID。批准之后如需恢复：(1) 从拒绝回复的 `Approval ID: ap_…` 行复制该 ID；(2) 在仪表盘上或使用 `POST /v1/approve/<id>` 批准它；(3) 从 CrewAI 的 LiteLLM 客户端带上 `X-Vanzik-Approval-ID` 请求头再次发送相同的请求。当模型重复相同的工具调用时，它会以 ALLOW 返回。该 ID 只能使用一次，且仅适用于该操作；不带该请求头的重试会得到新的审批。参见 [`docs/LLM_API_PROXY.md`](../LLM_API_PROXY.md) § 11.3。

## 检查审计日志

```bash
vanzik audit --transport llm_api_proxy --limit 20
```

CrewAI 智能体在每次 `kickoff()` 中通常会发出多个工具调用。如需对其进行归属，请从 CrewAI 的 LiteLLM 客户端发送 `X-Agent-ID` 请求头：代理会将其用作该请求的 `agent_id`（没有它时为 `llm-proxy`），因此 `vanzik audit --agent <id>` 可据此过滤。

## 常见易错点

- **中间有 LiteLLM。** CrewAI 的 `LLM(...)` 包装的是 LiteLLM，而不是直接包装 OpenAI SDK。LiteLLM 会将 `base_url=` 解析为其底层 OpenAI 客户端的 `api_base`。`OPENAI_API_BASE`（LiteLLM 的环境变量名）和 `OPENAI_BASE_URL`（OpenAI SDK 的环境变量名）都会得到遵循；为稳妥起见，请像示例那样同时设置两者。
- **CrewAI 1.x 的工具调用形态。** CrewAI 的 BaseTool 子类体系在底层以相同的 OpenAI 形态发出工具调用，因此代理的解析器可以透明地处理它们。
- **流式传输默认值。** 对于大多数模型，CrewAI 默认向 LiteLLM 传入 `stream=True`，这会用到代理的暂停/恢复路径。在 `LLM(...)` 构造函数上设置 `stream=False`，会回退到非流式管控路径（它会缓冲完整的响应，并在转发响应体之前管控 tool_calls）。
- **每个轮次有多个工具调用。** 某些 CrewAI 智能体会在单个助手轮次中发出批量工具调用。代理的累积器以 `tool_calls[i].index`（OpenAI）或内容块 index（Anthropic）为键，因此每个调用都会独立受到管控。单个 DENY 会拒绝整个轮次：模型的其他工具调用也不会送达，这是有意的设计（在一个轮次中混合无害调用与高风险调用的智能体应当重构）。
- **两个 API 密钥，两种用途。** `OPENAI_API_KEY` 经代理流向 OpenAI。`VANZIK_API_KEY` 是中央服务器的 Bearer 令牌，代理使用它为自身的拒绝发送 `POST /v1/audit` 记录；`/v1/check` 本身是开放的，不需要密钥。两者相互独立。
- **CrewAI 的 `verbose=True`。** 该示例在智能体和 crew 上都设置了 `verbose=True`，使你可以在 CrewAI 自身的日志中观察工具调用的触发，同时对照 Vanzik 仪表盘。在生产环境中请去掉 verbose 标志。

## CrewAI 中的 Anthropic 模型

CrewAI/LiteLLM 也支持 Anthropic 模型。请设置 `model="anthropic/claude-sonnet-5-5"` 和 `api_key=os.environ["ANTHROPIC_API_KEY"]`；LiteLLM 会路由到 Anthropic。请将 `base_url=` 指向不带 `/v1` 的代理（`http://127.0.0.1:8081`），与 [`anthropic-sdk-config.md`](anthropic-sdk-config.md) 示例相同。代理在同一监听地址上同时支持两个提供商。

## 与 Vanzik CrewAI 适配器搭配使用

Python SDK 随附 `GuardedCrewTool`（位于 [`plugins/python/vanzik/adapters/crewai.py`](../../../plugins/python/vanzik/adapters/crewai.py)），它会在工具的 `_run` 内添加 `Guard.check` 调用。请将其叠加在代理之上，以实现纵深防御：代理管控线路，适配器管控本地的 Python 执行。参见 [`docs/ADAPTERS.md`](../ADAPTERS.md)。
