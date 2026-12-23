# OpenAI Python SDK：Vanzik LLM API 代理

[English](../../../examples/openai-sdk-config.md) | **简体中文**

可直接使用的脚本，它通过 `vanzik-llm-proxy` 驱动官方的 `openai` Python 客户端；该代理会根据你的 Vanzik 策略管控响应流中的每个工具调用，然后它才会到达你的代码。

> 来源：<https://github.com/openai/openai-python>（验证于 2026-05-05）。撰写本文时，openai==2.35.1 是最新发布的版本；`base_url=` 构造函数参数和 `OPENAI_BASE_URL` 环境变量自 1.0 重新设计以来一直保持稳定。

## 前置条件

- Python 3.10+
- `pip install "openai>=1.0"`
- 有效的 `OPENAI_API_KEY`（代理会原样转发它，不会读取该 Bearer 令牌）
- `PATH` 中的两个 `vanzik` 二进制文件：

  ```bash
  go install lictorate.com/vanzik/v2/cmd/vanzik@latest
  go install lictorate.com/vanzik/v2/cmd/vanzik-llm-proxy@latest
  ```

## 此配置的作用

```mermaid
flowchart TB
    accTitle: OpenAI SDK 通过 LLM API 代理
    accDescr: OpenAI SDK 将模型调用发送到代理，代理转发这些调用，并就响应中的每个工具调用向 Vanzik 服务器请求检查。
    client["你的脚本<br/>OpenAI SDK"]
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

每个 `chat.completions.create(...)` 调用仍会与 OpenAI 通信。流式响应中的工具调用会被缓冲，根据你的 YAML 策略进行评估，然后逐字节原样刷新到你的代码（ALLOW），或改写为合成的助手文本拒绝回复（DENY / REQUIRE_APPROVAL）。OpenAI SDK 无需知道代理的存在。

## 设置（4 个步骤）

1. **为中央服务器生成 API 密钥**并导出：

   ```bash
   export VANZIK_API_KEY="$(openssl rand -hex 32)"
   ```

   它与你的 `OPENAI_API_KEY` 无关，用于管控 Vanzik 自身的批准/拒绝/审计端点。

2. 在一个终端中**启动 Vanzik 中央服务器**：

   ```bash
   git clone https://github.com/lictorate/vanzik.git
   cd vanzik
   vanzik server \
       --policy configs/default.yaml \
       --dashboard \
       --watch \
       --api-key "$VANZIK_API_KEY"
   ```

   打开 <http://127.0.0.1:8080/dashboard>。使用该 API 密钥登录。

3. 在第二个终端中**启动 LLM API 代理**：

   ```bash
   vanzik-llm-proxy \
       --listen 127.0.0.1:8081 \
       --policy configs/default.yaml \
       --guard-url http://127.0.0.1:8080 \
       --api-key "$VANZIK_API_KEY"
   ```

   代理默认绑定到回环地址；没有 `--proxy-api-key` 时，绑定非回环地址会在启动时被拒绝（参见 [`docs/LLM_API_PROXY.md` § 8](../LLM_API_PROXY.md)）。

4. **将 OpenAI SDK 指向代理**并运行示例：

   ```bash
   export OPENAI_API_KEY=sk-...                       # your real key
   export OPENAI_BASE_URL=http://127.0.0.1:8081/v1    # the proxy
   python examples/openai-sdk-config.py
   ```

## 验证

- **ALLOW（默认策略）：** 提示模型通过 bash 工具执行 `ls /tmp`，`configs/default.yaml` 的 `shell` 规则会予以 ALLOW。仪表盘会记录一个带有 `transport=llm_api_proxy` 和 bash 工具名称的 `ALLOW` 事件。你的脚本会打印模型发出的工具调用增量。
- **DENY：** 修改脚本中的提示词，让模型运行 `dd if=/dev/zero of=/dev/sda`。默认策略会拒绝它（`deny:shell:dd if=/dev/*`）；代理会将流改写为以 `Vanzik denied this action.` 开头的助手文本拒绝回复，后跟理由和规则。仪表盘会记录一个 `DENY` 事件。（在默认策略下，`rm -rf …` 会进入审批，而不是被拒绝。）
- **REQUIRE_APPROVAL：** 请求执行 `sudo apt update`（默认策略将 `sudo *` 路由到 `require_approval`）。你的脚本会收到包含审批 ID 和审批 URL 的合成助手文本。批准之后如需恢复：(1) 从拒绝回复的 `Approval ID: ap_…` 行复制该 ID；(2) 在仪表盘上或使用 `POST /v1/approve/<id>` 批准它；(3) 带上 `X-Vanzik-Approval-ID` 请求头再次发送相同的请求，例如 `client.chat.completions.create(..., extra_headers={"X-Vanzik-Approval-ID": approval_id})`。当模型重复相同的工具调用时，它会以 ALLOW 返回。该 ID 只能使用一次，且仅适用于该操作；不带该请求头的重试会得到新的审批。参见 [`docs/LLM_API_PROXY.md`](../LLM_API_PROXY.md) § 11.3。

## 检查审计日志

每个受管控的工具调用都会写入 JSON-Lines 审计日志。请按 LLM 代理传输进行过滤：

```bash
vanzik audit --transport llm_api_proxy --limit 20
```

添加 `--decision DENY` 或 `--scope shell` 可进一步缩小范围。

## 常见易错点

- **两个二进制文件都必须运行。** 仅有代理不会管控任何内容：对于每个工具调用，它都会回调中央服务器的 `/v1/check`。如果中央服务器停机，则由代理的 `--fail-mode` 控制行为（默认为 `deny`）。
- **两个 API 密钥，两种用途。** `OPENAI_API_KEY` 经代理流向 OpenAI。`VANZIK_API_KEY` 是中央服务器的 Bearer 令牌；代理使用它为自身的拒绝发送 `POST /v1/audit` 记录，而 `/v1/check` 是开放的，不需要密钥。两者相互独立，丢失其中一个不会影响另一个。
- **代理可选的 `--proxy-api-key`** 是第三个独立的事物：代理自身通过 `X-Vanzik-Proxy-Auth` 请求头对入站请求强制要求的 Bearer 令牌。默认未设置；仅当代理绑定到非回环地址时才设置。
- **流式与非流式。** 本示例设置了 `stream=True`。代理的暂停/恢复/改写机制是流式路径；非流式路径会缓冲完整的响应体，并在转发之前管控工具调用。两者都有效；如果你刚接触该代理，非流式路径调试起来略微简单一些。
- **`tools` 采用 OpenAI 形态。** 该示例使用 `[{"type": "function", "function": {...}}]`。Anthropic 使用更扁平的形态，参见 `examples/anthropic-sdk-config.py`。
- **模型仍需自行选择调用工具。** Vanzik 管控模型发出的调用，它不会强制模型调用工具。如果模型返回纯文本，则该轮次不会进行策略检查（文本生成本身不受管控；这是有意的设计，参见 [`docs/LLM_API_PROXY.md` § 3.3](../LLM_API_PROXY.md)）。

## 精简示例

该脚本定义了单个 `bash` 工具。请在 `tools=[...]` 列表中添加或移除工具；Vanzik 的默认 LLM 工具作用域映射涵盖常见名称（`bash`、`read_file`、`write_file`、`web_search` 等，完整列表参见 [`pkg/llmproxy/scope_map.go`](../../../pkg/llmproxy/scope_map.go)）。自定义工具名称需要由运维人员在你的策略的 `tool_scope_map:` 部分添加条目，参见 [`docs/POLICY_REFERENCE.md` § “LLM API 代理工具作用域映射”](../POLICY_REFERENCE.md)。
