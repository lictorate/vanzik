# Anthropic Python SDK — Vanzik LLM API Proxy

**English** | [简体中文](../docs/zh-CN/examples/anthropic-sdk-config.md)

Same shape as [`openai-sdk-config.md`](./openai-sdk-config.md) but for
the Anthropic Python SDK. The proxy speaks both `/v1/chat/completions`
(OpenAI) and `/v1/messages` (Anthropic) on the same listen address —
one proxy, two providers.

> Sources:
> - <https://github.com/anthropics/anthropic-sdk-python> (verified
>   2026-05-05). anthropic==0.100.0 is the latest published release.
>   `src/anthropic/_client.py` defines `base_url` (constructor) and
>   `ANTHROPIC_BASE_URL` (env var) with default `https://api.anthropic.com`
>   (no `/v1` suffix — the SDK appends it itself).
> - <https://platform.claude.com/docs/en/api/client-sdks> (verified
>   2026-05-05) — official SDK landing page.

## Prerequisites

- Python 3.10+
- `pip install "anthropic>=0.87.0"`
- A valid `ANTHROPIC_API_KEY` (forwarded verbatim by the proxy as
  `x-api-key` to api.anthropic.com)
- Two `vanzik` binaries on `PATH`:

  ```bash
  go install lictorate.com/vanzik/v2/cmd/vanzik@latest
  go install lictorate.com/vanzik/v2/cmd/vanzik-llm-proxy@latest
  ```

## What this config does

```mermaid
flowchart TB
    accTitle: The Anthropic SDK through the LLM API proxy
    accDescr: The Anthropic SDK sends model calls to the proxy, which forwards them and checks each tool call in the response with the Vanzik server.
    client["Your script<br/>Anthropic SDK"]
    proxy["vanzik-llm-proxy<br/>127.0.0.1:8081"]
    server["Vanzik server<br/>127.0.0.1:8080"]
    provider["api.anthropic.com"]
    client <-->|"model calls"| proxy
    proxy <-->|"check, decision"| server
    proxy <-->|"forwarded calls"| provider

    classDef neutral fill:#6b74821a,stroke:#6b7482
    classDef vanzik fill:#b4453f26,stroke:#b4453f,stroke-width:2px
    class client,provider neutral
    class proxy,server vanzik
```

The proxy buffers `tool_use` content blocks (between
`content_block_start` and `content_block_stop` for that index) until
each one is complete, runs `Engine.Check`, and either flushes the
upstream bytes byte-identically (ALLOW) or replaces the block in place
with a synthetic `text` block (DENY / REQUIRE_APPROVAL). The
`message_delta`'s `stop_reason` is rewritten from `tool_use` to
`end_turn` on a refusal so the SDK doesn't wait for a tool result.

## Setup (4 steps)

1. **Generate Vanzik's API key:**

   ```bash
   export VANZIK_API_KEY="$(openssl rand -hex 32)"
   ```

2. **Start the central Vanzik server** in one terminal:

   ```bash
   vanzik server \
       --policy configs/default.yaml \
       --dashboard \
       --watch \
       --api-key "$VANZIK_API_KEY"
   ```

3. **Start the LLM API Proxy** in a second terminal:

   ```bash
   vanzik-llm-proxy \
       --listen 127.0.0.1:8081 \
       --policy configs/default.yaml \
       --guard-url http://127.0.0.1:8080 \
       --api-key "$VANZIK_API_KEY"
   ```

4. **Point the Anthropic SDK at the proxy** and run the example:

   ```bash
   export ANTHROPIC_API_KEY=sk-ant-...
   export ANTHROPIC_BASE_URL=http://127.0.0.1:8081   # NO /v1 suffix
   python examples/anthropic-sdk-config.py
   ```

## Path convention — Anthropic differs from OpenAI

| SDK | Set env / `base_url=` to | Path appended by SDK |
|---|---|---|
| OpenAI Python | `http://127.0.0.1:8081/v1` | `/chat/completions`, `/embeddings`, … |
| Anthropic Python | `http://127.0.0.1:8081` | `/v1/messages` |

If you mistakenly add `/v1` to `ANTHROPIC_BASE_URL`, requests land at
`/v1/v1/messages` and the proxy returns 404. This is the most common
configuration mistake — double-check the env var when debugging.

### Supported endpoints

The firewall routes `/v1/messages` (Anthropic), plus `/v1/chat/completions`,
`/v1/completions`, `/v1/embeddings` and `/v1/models` (OpenAI shape).

Anthropic's **legacy Text Completions** API (`/v1/complete`, reached via
`client.completions.create()`) is **not supported** and returns 404. Use the
Messages API (`client.messages.create()`) instead.

An unsupported endpoint is *rejected*, never silently passed through — the
firewall does not forward traffic it cannot inspect. Do not work around a 404 by
routing that traffic around Vanzik: that bypasses enforcement entirely.

## Verification

- **ALLOW (default policy):** the model calls `bash` with
  `command: "ls /tmp"` — the proxy gates it as `scope: shell`,
  ALLOWs, and your script prints the tool-input deltas as they arrive.
- **DENY:** modify the prompt to ask for `dd if=/dev/zero of=/dev/sda`
  (the default policy's `deny:shell:dd if=/dev/*` rule). The proxy
  emits a synthetic `text` block at the same `content_block` index
  starting with `Vanzik denied this action.`, followed by the
  reason and rule. The
  `message_delta`'s `stop_reason` is rewritten to `end_turn` and
  carries `usage`, so `messages.stream()` ends cleanly: the final
  message has `stop_reason` `end_turn`, one text block and
  `usage.output_tokens` 0 (verified with anthropic 1.17.0, for DENY and
  approval refusals alike).
- **REQUIRE_APPROVAL:** prompt for `sudo *` — the synthetic text
  includes the approval URL and approval ID.
  To resume after approval: (1) copy the id from the refusal's
  `Approval ID: ap_…` line; (2) approve it on the dashboard or with
  `POST /v1/approve/<id>`; (3) send the same request again with the
  `X-Vanzik-Approval-ID` header, e.g. `client.messages.stream(..., extra_headers={"X-Vanzik-Approval-ID": approval_id})`. When the model repeats the
  same tool call it comes back ALLOWed. The id works once, for that
  action only; a retry without the header gets a new approval. See
  [`docs/LLM_API_PROXY.md`](../docs/LLM_API_PROXY.md) § 11.3.

## Inspecting the audit log

```bash
vanzik audit --transport llm_api_proxy --limit 20
```

Audit entries from the Anthropic side have `meta.provider="anthropic"`
and `meta.tool_call_id` carrying the upstream-assigned `toolu_...` id
(useful for correlating with Anthropic's own server-side logs).

## Common gotchas

- **No `/v1` in `ANTHROPIC_BASE_URL`.** The SDK appends `/v1/messages`
  itself. Setting `http://127.0.0.1:8081/v1` produces double-prefixed
  paths.
- **`x-api-key` not `Authorization`.** The Anthropic SDK uses the
  `x-api-key` header (not `Authorization: Bearer`). The proxy
  forwards both header families verbatim, so this works without
  configuration — but if you have request-tracing logic looking for
  one or the other, expect Anthropic traffic to use `x-api-key`.
- **Streaming uses SSE event types.** Unlike OpenAI's "single delta
  field with `tool_calls[i]`", Anthropic streams emit explicit event
  types (`content_block_start`, `content_block_delta`,
  `content_block_stop`, `message_delta`, `message_stop`). The proxy's
  parser handles both shapes — see
  [`docs/LLM_API_PROXY.md` § 5.2](../docs/LLM_API_PROXY.md) for the
  wire-format design.
- **`message.stream(...)` context manager.** This example uses the
  raw event stream so we can see tool-input deltas as they assemble.
  If you only care about text output, `stream.text_stream` is the
  convenience iterator that yields plain text deltas only.
- **Stop reason rewrite on refusal.** When Vanzik DENIES a
  `tool_use` block, the proxy rewrites the message's `stop_reason`
  from `tool_use` to `end_turn`. This prevents your code from waiting
  for a `tool_result` user message it would otherwise expect.

## Trimming the example

Replace the `bash` tool definition with whatever your real agent
needs. The default LLM tool-scope map covers `read_file`,
`write_file`, `web_search`, `fetch_url`, `playwright_*`, `browser_*`,
etc. — see [`pkg/llmproxy/scope_map.go`](../pkg/llmproxy/scope_map.go).
For custom names, add a `tool_scope_map:` entry to your policy YAML
(see [`docs/POLICY_REFERENCE.md`](../docs/POLICY_REFERENCE.md)).
