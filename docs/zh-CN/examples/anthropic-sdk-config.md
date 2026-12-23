# Anthropic Python SDK：Vanzik LLM API 代理

[English](../../../examples/anthropic-sdk-config.md) | **简体中文**

形式与 [`openai-sdk-config.md`](openai-sdk-config.md) 相同，但针对 Anthropic Python SDK。代理在同一监听地址上同时支持 `/v1/chat/completions`（OpenAI）和 `/v1/messages`（Anthropic）：一个代理，两个提供商。

> 来源：
> - <https://github.com/anthropics/anthropic-sdk-python>（验证于 2026-05-05）。anthropic==0.100.0 是最新发布的版本。`src/anthropic/_client.py` 定义了 `base_url`（构造函数）和 `ANTHROPIC_BASE_URL`（环境变量），默认值为 `https://api.anthropic.com`（没有 `/v1` 后缀，由 SDK 自行追加）。
> - <https://platform.claude.com/docs/en/api/client-sdks>（验证于 2026-05-05）：官方 SDK 首页。

## 前置条件

- Python 3.10+
- `pip install "anthropic>=0.87.0"`
- 有效的 `ANTHROPIC_API_KEY`（代理将其作为 `x-api-key` 原样转发到 api.anthropic.com）
- `PATH` 中的两个 `vanzik` 二进制文件：

  ```bash
  go install lictorate.com/vanzik/v2/cmd/vanzik@latest
  go install lictorate.com/vanzik/v2/cmd/vanzik-llm-proxy@latest
  ```

## 此配置的作用

```mermaid
flowchart TB
    accTitle: Anthropic SDK 通过 LLM API 代理
    accDescr: Anthropic SDK 将模型调用发送到代理，代理转发这些调用，并就响应中的每个工具调用向 Vanzik 服务器请求检查。
    client["你的脚本<br/>Anthropic SDK"]
    proxy["vanzik-llm-proxy<br/>127.0.0.1:8081"]
    server["Vanzik 服务器<br/>127.0.0.1:8080"]
    provider["api.anthropic.com"]
    client <-->|"模型调用"| proxy
    proxy <-->|"检查，决策"| server
    proxy <-->|"转发的调用"| provider

    classDef neutral fill:#6b74821a,stroke:#6b7482
    classDef vanzik fill:#b4453f26,stroke:#b4453f,stroke-width:2px
    class client,provider neutral
    class proxy,server vanzik
```

代理会缓冲 `tool_use` 内容块（在该 index 的 `content_block_start` 与 `content_block_stop` 之间），直到每个块完整，然后运行 `Engine.Check`，并逐字节原样刷新上游字节（ALLOW），或就地将该块替换为合成的 `text` 块（DENY / REQUIRE_APPROVAL）。拒绝时，`message_delta` 的 `stop_reason` 会从 `tool_use` 改写为 `end_turn`，使 SDK 不会等待工具结果。

## 设置（4 个步骤）

1. **生成 Vanzik 的 API 密钥：**

   ```bash
   export VANZIK_API_KEY="$(openssl rand -hex 32)"
   ```

2. 在一个终端中**启动 Vanzik 中央服务器**：

   ```bash
   vanzik server \
       --policy configs/default.yaml \
       --dashboard \
       --watch \
       --api-key "$VANZIK_API_KEY"
   ```

3. 在第二个终端中**启动 LLM API 代理**：

   ```bash
   vanzik-llm-proxy \
       --listen 127.0.0.1:8081 \
       --policy configs/default.yaml \
       --guard-url http://127.0.0.1:8080 \
       --api-key "$VANZIK_API_KEY"
   ```

4. **将 Anthropic SDK 指向代理**并运行示例：

   ```bash
   export ANTHROPIC_API_KEY=sk-ant-...
   export ANTHROPIC_BASE_URL=http://127.0.0.1:8081   # NO /v1 suffix
   python examples/anthropic-sdk-config.py
   ```

## 路径约定：Anthropic 与 OpenAI 不同

| SDK | 将环境变量 / `base_url=` 设置为 | SDK 追加的路径 |
|---|---|---|
| OpenAI Python | `http://127.0.0.1:8081/v1` | `/chat/completions`、`/embeddings`…… |
| Anthropic Python | `http://127.0.0.1:8081` | `/v1/messages` |

如果你误将 `/v1` 添加到 `ANTHROPIC_BASE_URL`，请求会到达 `/v1/v1/messages`，代理会返回 404。这是最常见的配置错误，调试时请仔细检查该环境变量。

### 支持的端点

防火墙会路由 `/v1/messages`（Anthropic），以及 `/v1/chat/completions`、`/v1/completions`、`/v1/embeddings` 和 `/v1/models`（OpenAI 形态）。

Anthropic 的**旧版 Text Completions** API（`/v1/complete`，通过 `client.completions.create()` 访问）**不受支持**，会返回 404。请改用 Messages API（`client.messages.create()`）。

不受支持的端点会被*拒绝*，绝不会静默透传：防火墙不会转发它无法检查的流量。不要通过让该流量绕过 Vanzik 来规避 404：那会完全绕过策略执行。

## 验证

- **ALLOW（默认策略）：** 模型以 `command: "ls /tmp"` 调用 `bash`，代理以 `scope: shell` 对其进行管控并予以 ALLOW，你的脚本会在工具输入增量到达时将其打印出来。
- **DENY：** 修改提示词，请求执行 `dd if=/dev/zero of=/dev/sda`（默认策略的 `deny:shell:dd if=/dev/*` 规则）。代理会在相同的 `content_block` index 处发出合成的 `text` 块，以 `Vanzik denied this action.` 开头，后跟理由和规则。`message_delta` 的 `stop_reason` 会改写为 `end_turn` 并携带 `usage`，因此 `messages.stream()` 会正常结束：最终消息的 `stop_reason` 为 `end_turn`，包含一个文本块，且 `usage.output_tokens` 为 0（已使用 anthropic 1.17.0 验证，DENY 和需要审批的拒绝均是如此）。
- **REQUIRE_APPROVAL：** 使用提示词请求 `sudo *`，合成文本会包含审批 URL 和审批 ID。批准之后如需恢复：(1) 从拒绝回复的 `Approval ID: ap_…` 行复制该 ID；(2) 在仪表盘上或使用 `POST /v1/approve/<id>` 批准它；(3) 带上 `X-Vanzik-Approval-ID` 请求头再次发送相同的请求，例如 `client.messages.stream(..., extra_headers={"X-Vanzik-Approval-ID": approval_id})`。当模型重复相同的工具调用时，它会以 ALLOW 返回。该 ID 只能使用一次，且仅适用于该操作；不带该请求头的重试会得到新的审批。参见 [`docs/LLM_API_PROXY.md`](../LLM_API_PROXY.md) § 11.3。

## 检查审计日志

```bash
vanzik audit --transport llm_api_proxy --limit 20
```

来自 Anthropic 一侧的审计条目带有 `meta.provider="anthropic"`，以及携带上游所分配 `toolu_...` ID 的 `meta.tool_call_id`（可用于与 Anthropic 自身的服务器端日志进行关联）。

## 常见易错点

- **`ANTHROPIC_BASE_URL` 中不带 `/v1`。** SDK 会自行追加 `/v1/messages`。设置为 `http://127.0.0.1:8081/v1` 会产生前缀重复的路径。
- **是 `x-api-key` 而不是 `Authorization`。** Anthropic SDK 使用 `x-api-key` 请求头（而不是 `Authorization: Bearer`）。代理会原样转发这两类请求头，因此无需配置即可工作；但如果你的请求跟踪逻辑在查找其中某一个，请注意 Anthropic 流量使用 `x-api-key`。
- **流式传输使用 SSE 事件类型。** 与 OpenAI 的“带有 `tool_calls[i]` 的单一 delta 字段”不同，Anthropic 流会发出显式的事件类型（`content_block_start`、`content_block_delta`、`content_block_stop`、`message_delta`、`message_stop`）。代理的解析器可以处理两种形态，通信格式的设计参见 [`docs/LLM_API_PROXY.md` § 5.2](../LLM_API_PROXY.md)。
- **`message.stream(...)` 上下文管理器。** 本示例使用原始事件流，以便在工具输入增量组装时看到它们。如果你只关心文本输出，`stream.text_stream` 是只产生纯文本增量的便捷迭代器。
- **拒绝时改写停止原因。** 当 Vanzik 对某个 `tool_use` 块作出 DENY 时，代理会将消息的 `stop_reason` 从 `tool_use` 改写为 `end_turn`。这可以防止你的代码等待它原本会期待的 `tool_result` 用户消息。

## 精简示例

请将 `bash` 工具定义替换为你的实际智能体所需的内容。默认的 LLM 工具作用域映射涵盖 `read_file`、`write_file`、`web_search`、`fetch_url`、`playwright_*`、`browser_*` 等，参见 [`pkg/llmproxy/scope_map.go`](../../../pkg/llmproxy/scope_map.go)。对于自定义名称，请在你的策略 YAML 中添加 `tool_scope_map:` 条目（参见 [`docs/POLICY_REFERENCE.md`](../POLICY_REFERENCE.md)）。
