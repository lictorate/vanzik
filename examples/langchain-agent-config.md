# LangChain — Vanzik LLM API Proxy

**English** | [简体中文](../docs/zh-CN/examples/langchain-agent-config.md)

A minimal LangChain agent (`langchain_openai.ChatOpenAI` + a Python
tool bound via `bind_tools`) wired through the Vanzik LLM API
Proxy. Existing LangChain code that uses the OpenAI provider works
unchanged after passing one `base_url=` argument (or exporting one env
var).

> Sources:
> - <https://docs.langchain.com/oss/python/integrations/chat/openai>
>   (verified 2026-05-05). The langchain-openai 1.x signature uses
>   `base_url=` directly. The legacy `openai_api_base=` parameter is
>   still accepted but `base_url=` is the documented form.
> - The `langchain` extra in
>   [`plugins/python/pyproject.toml`](../plugins/python/pyproject.toml)
>   pins `langchain>=1.3.9,<2.0` and `langchain-core>=1.3.3,<2.0`;
>   langchain 1.2.x and langchain-core 1.3.x were the current releases
>   when this example was verified.

## Prerequisites

- Python 3.10+
- `pip install "langchain>=1.3.9,<2.0" "langchain-openai>=1.1.14"`
- A valid `OPENAI_API_KEY` (the proxy forwards it verbatim)
- Two `vanzik` binaries on `PATH`:

  ```bash
  go install lictorate.com/vanzik/v2/cmd/vanzik@latest
  go install lictorate.com/vanzik/v2/cmd/vanzik-llm-proxy@latest
  ```

## What this config does

```mermaid
flowchart TB
    accTitle: LangChain through the LLM API proxy
    accDescr: LangChain sends model calls to the proxy, which forwards them and checks each tool call in the response with the Vanzik server.
    client["Your script<br/>LangChain ChatOpenAI"]
    proxy["vanzik-llm-proxy<br/>127.0.0.1:8081"]
    server["Vanzik server<br/>127.0.0.1:8080"]
    provider["api.openai.com"]
    client <-->|"model calls"| proxy
    proxy <-->|"check, decision"| server
    proxy <-->|"forwarded calls"| provider

    classDef neutral fill:#6b74821a,stroke:#6b7482
    classDef vanzik fill:#b4453f26,stroke:#b4453f,stroke-width:2px
    class client,provider neutral
    class proxy,server vanzik
```

LangChain's `ChatOpenAI(base_url=...)` constructor sets the underlying
OpenAI client's `base_url`. Every `bind_tools(...).invoke(...)` /
`stream(...)` call lands on the proxy first; tool calls inside the
response are buffered, gated, and either flushed or rewritten as a
synthetic refusal.

## Setup (5 steps)

1. **Install the LangChain extras** (matches the pin in
   `plugins/python/pyproject.toml`):

   ```bash
   pip install "langchain>=1.3.9,<2.0" "langchain-openai>=1.1.14"
   ```

2. **Generate Vanzik's API key:**

   ```bash
   export VANZIK_API_KEY="$(openssl rand -hex 32)"
   ```

3. **Start the central Vanzik server** in one terminal:

   ```bash
   vanzik server \
       --policy configs/default.yaml \
       --dashboard \
       --watch \
       --api-key "$VANZIK_API_KEY"
   ```

4. **Start the LLM API Proxy** in a second terminal:

   ```bash
   vanzik-llm-proxy \
       --listen 127.0.0.1:8081 \
       --policy configs/default.yaml \
       --guard-url http://127.0.0.1:8080 \
       --api-key "$VANZIK_API_KEY"
   ```

5. **Point LangChain at the proxy** and run the example:

   ```bash
   export OPENAI_API_KEY=sk-...
   export OPENAI_BASE_URL=http://127.0.0.1:8081/v1   # optional;
                                                     # script also
                                                     # passes base_url=
   python examples/langchain-agent-config.py
   ```

## Configure custom tool names

The script defines a tool called `list_tmp_files`. Vanzik's
default LLM tool-scope map (in
[`pkg/llmproxy/scope_map.go`](../pkg/llmproxy/scope_map.go)) does not
have an entry for that name — it's not one of the bundled built-ins
(`bash`, `read_file`, `write_file`, `web_search`, …). The proxy will
dispatch the call as `scope: unmapped`, which the engine treats as
default-deny unless an explicit `unmapped` rule exists.

The fix: map the tool to a scope in your policy, and allow it there.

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

`tool_scope_map` is a list of `pattern` / `scope` entries. For a tool mapped to `shell`, the proxy checks the tool's `command` argument; `list_tmp_files` takes no arguments, so the check runs with the tool name as the command — that's why the `allow` rule names it. In `configs/default.yaml`, add the mapping at the top of the existing `tool_scope_map:` list and the `pattern:` line to the existing `shell` block's `allow:` list, rather than a second `shell` block (a second block is merged into the first, and `vanzik validate` warns about it).

The proxy reloads its policy file on its own when you save it; so does `vanzik server`. See
[`docs/POLICY_REFERENCE.md` § "LLM API Proxy tool scope mapping"](../docs/POLICY_REFERENCE.md)
for the full schema.

## Verification

With the mapping and the allow rule above in place:

- **ALLOW:** the agent calls `list_tmp_files()`; the audit records
  scope `shell`, command `list_tmp_files`, rule
  `allow:shell:list_tmp_files`. The script's `tool_calls` branch runs,
  the local Python function executes, and the result prints. The
  dashboard logs `ALLOW` with `transport=llm_api_proxy`.
- **DENY:** add `- pattern: "list_tmp_files"` to the `shell` block's
  `deny:` list. Re-run — the proxy rewrites the response as assistant
  text: `response.tool_calls` is empty and `response.content` starts
  with `Vanzik denied this action.`, followed by the reason and
  rule.
- **REQUIRE_APPROVAL:** put the same pattern under `require_approval:`
  instead. The refusal text contains the approval ID.
  To resume after approval: (1) copy the id from the refusal's
  `Approval ID: ap_…` line; (2) approve it on the dashboard or with
  `POST /v1/approve/<id>`; (3) send the same request again with the
  `X-Vanzik-Approval-ID` header, e.g. `ChatOpenAI(..., default_headers={"X-Vanzik-Approval-ID": approval_id})`. When the model repeats the
  same tool call it comes back ALLOWed. The id works once, for that
  action only; a retry without the header gets a new approval. See
  [`docs/LLM_API_PROXY.md`](../docs/LLM_API_PROXY.md) § 11.3.

Without any `tool_scope_map` entry, the proxy reports
`scope: unmapped` and the engine's fall-through default-deny applies —
fail-closed by design (a tool the policy author has not seen is, by
contract, denied).

## Inspecting the audit log

```bash
vanzik audit --transport llm_api_proxy --limit 20
```

Each entry has `meta.provider="openai"`, `meta.tool_call_id` (the
OpenAI `call_xxx` id), and the resolved scope from the tool-scope map.

## Common gotchas

- **`base_url=` vs `openai_api_base=`.** langchain-openai 1.x accepts
  both; new code should use `base_url=` (the documented form going
  forward, matching the underlying OpenAI SDK).
- **`bind_tools` is the modern API.** Older LangChain code used
  `convert_to_openai_function` + manual function-call extraction.
  langchain-core 1.x's `bind_tools` returns a Runnable that handles
  tool-call parsing for you; the script uses this path.
- **Async / streaming.** The script uses synchronous `invoke(...)`
  for clarity. `stream(...)` and `ainvoke(...)` work the same way —
  the proxy's pause/resume mechanism is provider-side, not
  framework-side.
- **`tool_calls` vs `additional_kwargs.tool_calls`.** Different
  langchain-openai versions surface tool calls under different
  attribute names. The script reads `response.tool_calls`, which is
  the modern (1.x) location. On older versions you may need
  `response.additional_kwargs["tool_calls"]`.
- **Tool execution is your responsibility.** Vanzik gates the
  *call* — the *execution* of the local Python function is
  unguarded. If you want both ends gated, also wire the Vanzik
  Python SDK's `Guard.check(...)` inside the tool's `_run`. See
  [`docs/SDK_PYTHON.md`](../docs/SDK_PYTHON.md).

## Pairing with the Vanzik LangChain adapter

The Python SDK ships a `GuardedTool` wrapper that adds a `Guard.check`
call inside the tool's `invoke`. You can stack it on top of the proxy
for defense-in-depth: the proxy gates what the model emits *over the
wire*, and `GuardedTool` gates what the local Python actually runs.
See [`docs/ADAPTERS.md`](../docs/ADAPTERS.md) for the wrapping
pattern.

## CrewAI

CrewAI's `LLM(...)` wraps LiteLLM, which honors the same
OpenAI-compatible base URL. Use the same setup with CrewAI: see
[`crewai-agent-config.md`](./crewai-agent-config.md).
