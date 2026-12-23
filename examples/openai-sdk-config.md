# OpenAI Python SDK — Vanzik LLM API Proxy

**English** | [简体中文](../docs/zh-CN/examples/openai-sdk-config.md)

Drop-in script that drives the official `openai` Python client through
`vanzik-llm-proxy`, which gates every tool call inside the response
stream against your Vanzik policy before it reaches your code.

> Source: <https://github.com/openai/openai-python> (verified 2026-05-05).
> openai==2.35.1 is the latest published release as of writing; the
> `base_url=` constructor arg and `OPENAI_BASE_URL` env var have been
> stable since the 1.0 redesign.

## Prerequisites

- Python 3.10+
- `pip install "openai>=1.0"`
- A valid `OPENAI_API_KEY` (the proxy forwards it verbatim — it does
  not read the bearer token)
- Two `vanzik` binaries on `PATH`:

  ```bash
  go install lictorate.com/vanzik/v2/cmd/vanzik@latest
  go install lictorate.com/vanzik/v2/cmd/vanzik-llm-proxy@latest
  ```

## What this config does

```mermaid
flowchart TB
    accTitle: The OpenAI SDK through the LLM API proxy
    accDescr: The OpenAI SDK sends model calls to the proxy, which forwards them and checks each tool call in the response with the Vanzik server.
    client["Your script<br/>OpenAI SDK"]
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

Every `chat.completions.create(...)` call still talks to OpenAI. Tool
calls inside the streamed response are buffered, evaluated against your
YAML policy, and either flushed to your code byte-identically (ALLOW)
or rewritten as a synthetic assistant text refusal (DENY /
REQUIRE_APPROVAL). The OpenAI SDK does not need to know the proxy
exists.

## Setup (4 steps)

1. **Generate an API key for the central server** and export it:

   ```bash
   export VANZIK_API_KEY="$(openssl rand -hex 32)"
   ```

   This is unrelated to your `OPENAI_API_KEY` — it gates Vanzik's
   own approve/deny/audit endpoints.

2. **Start the central Vanzik server** in one terminal:

   ```bash
   git clone https://github.com/lictorate/vanzik.git
   cd vanzik
   vanzik server \
       --policy configs/default.yaml \
       --dashboard \
       --watch \
       --api-key "$VANZIK_API_KEY"
   ```

   Open <http://127.0.0.1:8080/dashboard>. Log in with the API key.

3. **Start the LLM API Proxy** in a second terminal:

   ```bash
   vanzik-llm-proxy \
       --listen 127.0.0.1:8081 \
       --policy configs/default.yaml \
       --guard-url http://127.0.0.1:8080 \
       --api-key "$VANZIK_API_KEY"
   ```

   The proxy binds to loopback by default — non-loopback binds without
   `--proxy-api-key` are refused at startup (see
   [`docs/LLM_API_PROXY.md` § 8](../docs/LLM_API_PROXY.md)).

4. **Point the OpenAI SDK at the proxy** and run the example:

   ```bash
   export OPENAI_API_KEY=sk-...                       # your real key
   export OPENAI_BASE_URL=http://127.0.0.1:8081/v1    # the proxy
   python examples/openai-sdk-config.py
   ```

## Verification

- **ALLOW (default policy):** prompt the model to `ls /tmp` via the
  bash tool — `configs/default.yaml`'s `shell` rules ALLOW it. The
  dashboard logs an `ALLOW` event with `transport=llm_api_proxy` and
  the bash tool name. Your script prints the tool-call deltas the
  model emitted.
- **DENY:** modify the prompt in the script to ask the model to run
  `dd if=/dev/zero of=/dev/sda`. The default policy denies it
  (`deny:shell:dd if=/dev/*`); the proxy rewrites the stream as an
  assistant text refusal starting with `Vanzik denied this action.`,
  followed by the reason and rule. The dashboard logs a `DENY` event.
  (`rm -rf …` goes to approval under the default policy, not deny.)
- **REQUIRE_APPROVAL:** ask for `sudo apt update` (the default policy
  routes `sudo *` to `require_approval`). Your script receives a
  synthetic assistant text including the approval ID and approval URL.
  To resume after approval: (1) copy the id from the refusal's
  `Approval ID: ap_…` line; (2) approve it on the dashboard or with
  `POST /v1/approve/<id>`; (3) send the same request again with the
  `X-Vanzik-Approval-ID` header, e.g. `client.chat.completions.create(..., extra_headers={"X-Vanzik-Approval-ID": approval_id})`. When the model repeats the
  same tool call it comes back ALLOWed. The id works once, for that
  action only; a retry without the header gets a new approval. See
  [`docs/LLM_API_PROXY.md`](../docs/LLM_API_PROXY.md) § 11.3.

## Inspecting the audit log

Each gated tool call lands in the JSON-Lines audit log. Filter by the
LLM proxy transport:

```bash
vanzik audit --transport llm_api_proxy --limit 20
```

Add `--decision DENY` or `--scope shell` to narrow further.

## Common gotchas

- **Both binaries must be running.** The proxy alone does not gate
  anything — it calls back to the central server's `/v1/check` for
  every tool call. If the central server is down, the proxy's
  `--fail-mode` controls behaviour (`deny` is the default).
- **Two API keys, two purposes.** `OPENAI_API_KEY` flows through the
  proxy to OpenAI. `VANZIK_API_KEY` is the central server's
  bearer; the proxy uses it for the `POST /v1/audit` records of its own
  refusals, while `/v1/check` is open and needs no key. These are
  independent — losing one does not affect the other.
- **The proxy's optional `--proxy-api-key`** is a third, separate
  thing: a bearer the proxy itself enforces on inbound requests via
  the `X-Vanzik-Proxy-Auth` header. Unset by default; only set
  when the proxy binds to a non-loopback address.
- **Stream vs non-stream.** This example sets `stream=True`. The
  proxy's pause/resume/rewrite mechanism is the streaming path; the
  non-streaming path buffers the full response body and gates tool
  calls before forwarding. Both work — the non-streaming path is
  marginally simpler to debug if you're new to the proxy.
- **`tools` is OpenAI-shape.** The example uses
  `[{"type": "function", "function": {...}}]`. Anthropic uses a flatter
  shape — see `examples/anthropic-sdk-config.py`.
- **The model still needs to choose to call the tool.** Vanzik
  gates calls the model emits — it does not force the model to call
  tools. If the model returns plain text, no policy check happens
  for that turn (text generation itself is not gated; that's by
  design — see [`docs/LLM_API_PROXY.md` § 3.3](../docs/LLM_API_PROXY.md)).

## Trimming the example

The script defines a single `bash` tool. Add or remove tools in the
`tools=[...]` list; Vanzik's default LLM tool-scope map covers the
common names (`bash`, `read_file`, `write_file`, `web_search`, etc. —
see [`pkg/llmproxy/scope_map.go`](../pkg/llmproxy/scope_map.go) for the
full list). Custom tool names need an operator entry in your policy's
`tool_scope_map:` section — see
[`docs/POLICY_REFERENCE.md` § "LLM API Proxy tool scope mapping"](../docs/POLICY_REFERENCE.md).
