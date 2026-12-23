# Threat Model

**English** | [简体中文](zh-CN/THREAT_MODEL.md)

This document states who Vanzik defends against, what it trusts, and what it deliberately does not attempt. It is written from the code: every defence named below points at the function that implements it, and every non-goal is one the README or a design decision already records. Treat it as binding — a change that moves an actor across a boundary is a security decision, not a refactor.

Related: [`README.md` § Limitations & Threat Model](../README.md#limitations--threat-model) (the short form), [`SECURITY.md`](../SECURITY.md) (reporting, out-of-scope list), [`DEPLOYMENT.md`](DEPLOYMENT.md) (the flags that move the boundaries).

## What Vanzik is

A policy enforcement and audit layer at two protocol boundaries — the MCP stdio gateway and the OpenAI/Anthropic HTTP proxy — plus an advisory SDK layer. Every gated action becomes a `/v1/check` question to the central server, which answers `ALLOW`, `DENY`, or `REQUIRE_APPROVAL` from in-memory policy state and writes an append-only audit entry.

## Actors, from most to least trusted

### Operator and approver — trusted

Owns the policy file, the API key, the process environment, and the approve/deny decision. Control-plane endpoints (`/v1/approve`, `/v1/deny`, `/v1/status`, `/v1/audit`, `/api/*`) require a Bearer token or a session cookie plus CSRF header (`pkg/proxy/auth.go`, constant-time comparison). Without an API key the server binds `127.0.0.1` only (`pkg/proxy/server.go`, `NewServer`) and prints a startup warning; exposing it further is an explicit operator act. A browser can still reach a loopback listener (another localhost port, or a DNS-rebound name that resolves to `127.0.0.1`), so without a key those endpoints also answer only a loopback `Host` and a same-origin or absent `Origin`, and refuse the rest with `403`; `POST /v1/audit` takes only `application/json`.

A compromised operator host is out of scope: whoever can edit the policy file or read the API key can disable enforcement.

### Embedder — trusted, fallible

Go code that imports `pkg/proxy`, `pkg/llmproxy`, or `pkg/mcpgw` directly. The packages are nil-safe rather than fail-closed on missing wiring: a nil `PolicyCheck` hook allows every call with an identifiable rule string, and the legacy `HistoryQuerier` answers `require_prior` without a tenant filter behind a one-time warning. Both shipped binaries wire every hook; an embedder must do the same.

### Co-tenants — mutually untrusted

Tenants share one process and one store. Every enforcement key carries the tenant: rate-limit buckets (`scope:tenant:agent`), session-cost accumulators (`{tenant, session}`), the approval queue (`tenantsMatch` on every lookup, resolve, and status read), the `require_prior` index (`{tenant, agent, scope}`), audit queries, and every store function (`tenant_id` is a required explicit parameter; `ErrTenantRequired` otherwise). Tenant-aware routes validate the tenant before dispatch (`pkg/proxy/tenant.go`, `withTenant`). Cross-tenant reads are a bug even in tests.

Metrics are process-wide and carry no tenant label by design: aggregate counters leak nothing tenant-specific, and per-tenant series would make `/metrics` cardinality client-controlled. The one client-influenced label, `vanzik_ratelimit_bucket_evictions_total{scope}`, is bounded by the union of policy scope names.

### The agent and its model — untrusted

Prompt injection is assumed. Everything the agent emits is attacker-controlled input: tool-call arguments, scope strings, `agent_id`, `session_id`, `meta`, and any `approval_id` it presents. Defences:

- **Approval replay is shape-bound and one-shot.** An `approval_id` is honoured only when the retry's operationally-meaningful fields match the original request (`matchesOriginalRequest`), only for the same tool arguments when the original came through the LLM API Proxy or the MCP Gateway and the central server runs 2.1.0 or later (`meta.args_digest`, the gate's keyed digest of the unredacted arguments; a retry without it is not honoured. A pre-2.1.0 central server ignores the digest, so during a rolling upgrade there is no argument binding; see [`COMPATIBILITY.md` § Approvals during a rolling upgrade](COMPATIBILITY.md#approvals-during-a-rolling-upgrade). Anyone holding the gates' API key can derive the digest key, and so test guesses of a redacted argument value against the `args_digest` in the audit log), only within `--approval-validity`, and only once for an ALLOW (`ConsumeResolved`, compare-and-consume under the write lock; across PostgreSQL replicas, see [Known limits](#known-limits)). Mismatches fall through to fresh evaluation rather than a 4xx, so the endpoint is not an oracle. Counted in `vanzik_approval_replay_mismatch_total` and `vanzik_approval_replay_refused_total`.
- **Duplicate JSON keys in tool arguments are a hard deny** (`pkg/llmproxy/streaming.go`, `runPolicyCheck`). The gate projects a Go map (last-wins) while the ALLOW path replays the raw bytes; a first-wins executor would act on a different value than the one gated. This deny is not subject to `--fail-mode allow`, and it is recorded in the central audit trail through the forced-audit path, like the conflicting-alias deny.
- **Secrets in requests are masked before they are stored or shown** (`server --audit-redact`, default on): the audit trail, `GET /v1/audit`, the SSE stream, the dashboard and the pending list see `[REDACTED]` for keys, tokens and passwords an agent puts in a command. The approval store keeps the original request for replay matching. See [OPERATIONS § Audit redaction](OPERATIONS.md#audit-redaction).
- **Input normalisation before matching** (`pkg/policy/engine.go`, `normalizeRequest`): control bytes stripped, domains lower-cased, paths cleaned — so `EVIL.com` cannot slip past a `evil.com` deny.
- **Malformed tool-call JSON at completion is refused fail-closed** and audited as a forced `malformed_tool_call` deny (`denyMalformedOpenAI` / `denyMalformedAnthropic`), never forwarded.
- **Shell commands are split before matching** (`pkg/policy/shell_segments.go`). Chained commands, substitutions, subshells, command strings run by another shell (`bash -c`, `eval`, a here-string fed to a shell), line breaks and redirections are evaluated one command at a time, so an allow rule for the first command can't carry the rest. The command behind a wrapper or launcher (`env`, `timeout`, `sudo`, `pkexec`, `xargs`, `npm exec`, …) is matched against deny and approval rules too, and whole-string rules are matched against each command string and each pipeline; a whole-line approval doesn't hide a deny on a part. Redirection targets are checked as filesystem access. A command line that can't be split safely is denied (`deny:shell:unparseable_command`); a script inside it that can't be split asks for approval (`require_approval:shell:unparseable_script`). See [POLICY_REFERENCE § Compound shell commands](POLICY_REFERENCE.md#compound-shell-commands).
- **Glob matching is string matching.** An agent can express the same action differently (`find / -delete` for `rm -rf`), and a single allowed command can run others through its arguments or its input (`find -exec`, `git -c core.sshCommand=…`, `python -c`, `echo … | bash`, `bash -c "$(curl …)"`); see [POLICY_REFERENCE § Compound shell commands](POLICY_REFERENCE.md#compound-shell-commands) for what the splitter can't see. Policies are a high-signal filter, not a semantic authorisation model — pair with OS isolation (README).

Anything the agent does outside the gated transport — shelling out directly, pointing itself at a different MCP server or base URL — is out of scope. Vanzik is not a sandbox.

### The upstream LLM provider — semi-trusted

The provider is trusted for the *content* of its answers but **not for the structure of its stream**. A non-conformant or hostile stream is in scope, and these fail-closed defences exist for exactly this actor. Where the firewall and the client SDKs used to read a response differently, 2.1.0 reads it as the SDKs do or refuses it: SSE lines ending in a bare CR, an Anthropic event whose `event:` name is not its JSON `type`, an OpenAI or Anthropic body the firewall cannot decode that still carries a tool call, a BOM-prefixed line in an Anthropic stream, and case-variant keys in a non-streaming Anthropic body. Each has a row below.

| Defence | Where | What it refuses |
|---|---|---|
| Interleaved second `tool_use` block | `anthropic_parser.go` (`FeedEvent`) | A second block opening while one is still buffering would be flushed ungated when the first cycle resets. The whole stream is refused. |
| `tool_use` out of its content position | `anthropic_parser.go` | The SDKs apply a delta to `content[index]`. A `tool_use` whose index is not its position in the message, or reuses an earlier block's index, would be gated with deltas the SDKs hand to another block. Refused (`deny:llm_api_proxy:tool_use_interleaved`). |
| Tool input for another block during a cycle | `anthropic_parser.go` | An `input_json_delta` for any index but the open `tool_use`'s would be buffered, forwarded after the gate without being read by it, and applied by the SDKs to that block, possibly a `tool_use` an earlier cycle already gated. Refused (`deny:llm_api_proxy:orphaned_tool_input`). |
| Start-seeded input plus streamed deltas | `anthropic_parser.go` | Two argument sources would concatenate into invalid JSON and the gate would evaluate a truncated view. Refused. |
| Case-variant keys in an event, a block start or a delta | `anthropic_parser.go` | Go's JSON decoder folds key case and the SDKs don't, so `"Type"` beside `"type"` would let the gate and the client read different event types, block types, delta types or arguments. Checked on every event's own keys, on each `content_block` and on each `content_block_delta`'s `delta`. Refused (`deny:llm_api_proxy:tool_use_interleaved`). |
| Null or missing `partial_json` | `anthropic_parser.go` | The gate reads it as empty, while `@anthropic-ai/sdk` appends the literal `null` or `undefined` to the arguments. Refused (`deny:llm_api_proxy:tool_use_interleaved`). |
| Null or duplicate envelope keys | `anthropic_parser.go` (`readAnthropicEvent`) | A struct decode keeps the first value when a later one is `null`, and merges a second `delta` object into the first; the SDKs keep the last value. The gate reads every value last-wins from the decoded maps, and refuses a non-string `type`, a non-integer `index` on a content-block event, and a `tool_use` with a non-string `id` or `name` (`deny:llm_api_proxy:tool_use_interleaved`). |
| Content in `message_start` | `anthropic_parser.go` (`readAnthropicEvent`) | Both SDKs start the message from `message_start.message.content`, so a `tool_use` there would never pass the gate. Anything but `[]` is refused (`deny:llm_api_proxy:tool_use_interleaved`). |
| SSE `event:` name vs JSON `type` | `anthropic_parser.go` (`extractAnthropicEvent`) | The Anthropic SDKs dispatch on the `event:` name and skip `ping` and unnamed events; the gate dispatches on the JSON `type`. An input delta sent as `event: ping` was gated while the SDKs dropped it. An event with data whose name is missing, empty or not its type is refused (`deny:llm_api_proxy:event_type_mismatch`). |
| Function name sent in fragments | `openai_parser.go` | A second name fragment for the same call, identical or not, would make the gate evaluate a different name than some client executes: openai-python concatenates name fragments and openai-node keeps the last. The stream is refused (`deny:llm_api_proxy:tool_name_conflict`). |
| Legacy `function_call` mixed with `tool_calls` | `openai_parser.go` | Clients disagree on which shape they execute. The stream is refused (`deny:llm_api_proxy:mixed_function_call`). A legacy `function_call` on its own is gated like any tool call. |
| SSE lines that end in a bare CR | `streaming.go` (`readSSEEvent`), both parsers | Every client SDK ends an SSE line at CRLF, a bare CR or a bare LF. Reading LF alone, the gate took `: x\rdata: {call}` for one comment line and forwarded a call the SDKs ran. Lines are split the way the SDKs split them, so such a call is gated like any other. |

Each refusal is a synthetic refusal to the client, counted in `vanzik_llmproxy_protocol_violation_total{provider}`, and the buffered bytes are discarded. Oversized argument accumulation is capped by `--max-buffer-bytes` with a built-in 64 MiB ceiling. The same fail-closed rule covers the rest of the stream structure: a non-streaming body that fails strict decode but still carries a tool call (including a legacy `function_call`, a call behind a UTF-8 byte order mark, a UTF-16 or UTF-32 body, or a body even the lenient probe cannot read, such as a wrong-typed `choices` or `content` element or a `NaN` literal, judged then by its `tool_calls` / `function_call` keys or, for Anthropic, its `tool_use` type) is refused (`vanzik_llmproxy_undecodable_tool_call_total`), as is an OpenAI stream event the parser cannot decode that carries such a call, as is an OpenAI or Anthropic stream with a line that starts with a UTF-8 byte order mark (openai-node and @anthropic-ai/sdk drop the mark and read the line) once it carries a tool call; an OpenAI body or stream event, or an Anthropic non-streaming body, whose envelope carries a key differing only in case from one the gate reads, which Go folds onto it and the SDKs don't, is refused (`deny:llm_api_proxy:case_variant_key`); a 2xx response whose `Content-Encoding` the proxy cannot decode is refused (`deny:llm_api_proxy:undecodable_content_encoding`); tool input with no block open (other than a provider-executed `server_tool_use` or `mcp_tool_use` block open at its own content position, which clients never execute and which passes through) and tool calls spread across several OpenAI choices are protocol-violation refusals (rule strings in [`LLM_API_PROXY.md`](LLM_API_PROXY.md) §5.4); a stream that ends with a cycle still open is gated or refused, never dropped; and an empty Anthropic seed with whitespace does not trip the conflict refusal.

### The downstream MCP server — untrusted for framing and liveness

Its frames are untrusted bytes: oversized frames are skipped per-frame with the reader resynchronised (`pkg/mcpgw/framing.go`), a wedged reader is killed and the supervisor respawns it, explicit `"id": null` is answered with an error, and server-initiated requests (`sampling/createMessage`, `roots/list`, `elicitation/create`) are dropped, never forwarded to the host. Its **tool results** are not inspected — data exfiltration through a result payload is a non-goal (see `#data-pii` in `pkg/policy/engine.go`).

### The MCP host or client application — trusted for framing, untrusted for intent

The host speaks JSON-RPC to the gateway over stdio and is assumed well-formed, but the tool-call arguments it forwards originate from the model and are treated as agent input above.

### Anyone who can reach `/v1/check` or `/metrics` — untrusted, by design reachable

Both endpoints are unauthenticated ([`DEPLOYMENT.md` §4](DEPLOYMENT.md#4-v1check-is-intentionally-open), [`OBSERVABILITY.md`](OBSERVABILITY.md)). A network peer can:

- consume rate-limit budget for any scope and agent id it names,
- fill the approval queue (bounded at 10 000; refused with 503 and `Retry-After` when full, resolved entries evicted first),
- learn policy decisions for requests it composes, and read aggregate counters and policy scope names from `/metrics`.

It cannot approve, deny, read the audit trail, or reuse an approval it did not obtain the id for without also matching the original request shape. Volumetric abuse is delegated to the network layer (`SECURITY.md`). Gate `/v1/check` at a reverse proxy when the threat model needs L7 auth.

### Outbound connections

The enforcement server initiates only the connections the operator configured: the PostgreSQL store (`--store-dsn`) and the policy's notifiers. `vanzik server` performs no update check and sends no telemetry. The interactive `vanzik` subcommands, `vanzik setup` included, query the GitHub Releases API once at startup unless `VANZIK_NO_UPDATE_CHECK` is set. When you choose Update in `vanzik setup`, it downloads the release archive and `checksums.txt` from GitHub (or `VANZIK_DOWNLOAD_URL`) and replaces its binaries only if the checksum matches — the same trust as the one-line installers: the checksum catches a corrupted or swapped download, not a compromised release; `gh attestation verify` checks provenance. CI, not the binaries, talks to OSV.dev, PyPI, npm, and the Go module proxy (`pkg/depaudit`). The MCP gateway reaches `--guard-url` and the MCP servers it spawns; the LLM proxy reaches `--guard-url` and the configured provider. Each of these peers is a trust decision the operator made; The update check only parses a tag name; setup's Update, which you choose, is the only place Vanzik installs code.

### Supply chain — checked in CI

`govulncheck` (reachability-based) and `pkg/depaudit` (live OSV.dev per pinned version plus a curated performance-regression registry) gate every push. Python extras are version ranges and Go pseudo-versions are not point-queryable, so those are registry-only; transitive npm packages are covered by the `npm audit` step, which blocks on high and critical findings. See `pkg/depaudit/advisories.md`.

## Trust boundaries in one picture

```mermaid
flowchart TB
    accTitle: Vanzik trust boundaries
    accDescr: Input from the agent is untrusted. The gates and the server are run by the operator. MCP servers are untrusted and the LLM provider is semi-trusted.
    tools["MCP servers<br/>untrusted"]
    agent["Agent and model<br/>untrusted"]
    provider["LLM provider<br/>semi-trusted"]
    outside["Shell, other endpoints<br/>outside Vanzik"]
    subgraph operated["Trusted"]
        gateway["MCP gateway"]
        proxy["LLM proxy"]
        server["Vanzik server"]
        store[("Store")]
        human["Operator, approver"]
    end
    tools <--> gateway
    agent -->|"tool calls"| gateway
    agent -->|"model calls"| proxy
    provider <--> proxy
    agent -.->|"SDK and<br/>hook checks"| server
    agent -.->|"bypass"| outside
    gateway -->|"check"| server
    proxy -->|"check"| server
    server --> store
    human --> server

    classDef neutral fill:#6b74821a,stroke:#6b7482
    classDef vanzik fill:#b4453f26,stroke:#b4453f,stroke-width:2px
    classDef deny fill:#e5534b26,stroke:#e5534b,stroke-width:2px
    classDef zone fill:#6b74820d,stroke:#6b7482,stroke-dasharray:4 3
    class agent,tools,provider,human,store neutral
    class gateway,proxy,server vanzik
    class outside deny
    class operated zone
```

Enforcement is only as strong as the operator's control over the agent's environment (`OPENAI_BASE_URL`, MCP client config, network egress). The SDK layer is opt-in and therefore advisory; it exists for offline scripts and custom transports and should be paired with a wire-level layer whenever both apply.

## Fail-open versus fail-closed

- Central server unreachable: both proxies default to `--fail-mode deny` (`deny:<gateway>:fail_closed`), with `fail-closed-with-audit` writing the denial to a local fallback file. `allow` is an explicit opt-in for trusted development environments; neither proxy logs the mode at startup.
- `/v1/check` answers 2xx with an unparseable or unknown decision: hard deny (`InvalidResponseRule`), regardless of `--fail-mode`.
- SDKs: fail-closed by default; `fail_mode="allow"` / `failMode: 'allow'` is an explicit opt-in.
- Coding-agent hooks (`vanzik hook <agent>`): when the hook gets no verdict (server stopped, input it can't read, an API key refused while an approval is pending), it **lets the call through with a warning** unless the hook command has `--fail-closed`, which blocks it. Letting it through is the hook command's own default; `vanzik setup` preselects blocking for a new connection. See [`CODING_AGENTS.md`](CODING_AGENTS.md#failing-open-or-closed).
- Audit backend saturated: with the default buffered logger (`--audit-buffered`), entries spill to an overflow file and the request is still answered — the audit path never blocks or fails the decision. With `--audit-buffered=false` the write is synchronous, so a stalled disk delays the response. The log is not synced to disk per entry. With the buffered logger, a hard kill (SIGKILL, OOM kill, power loss) loses the acknowledged decisions still queued, up to the queue size plus the worker count (1024 + 4 by default). A clean shutdown flushes them, waiting up to 7 s. See [`OPERATIONS.md`](OPERATIONS.md).
- Approval queue full: 503, not a silent allow.

## Known limits

What 2.1.0 does not check, or checks only partly. Each item says whether it is out of scope by decision or an open gap; open gaps are tracked.

- **Provider-executed tools are not gated or audited** (out of scope for 2.1.0, by decision). Anthropic server tools (`server_tool_use`: web search, web fetch, code execution) and MCP-connector calls (`mcp_tool_use`) run at the provider. Their blocks pass through the LLM API Proxy, streaming and non-streaming, with no policy check and no audit entry. The request field that turns the MCP connector on, `mcp_servers`, is not inspected either, so an agent can have the provider call an MCP server of its choosing and Vanzik records nothing. If that matters, block the feature upstream (API key settings, organisation policy) or at the network egress.
- **Non-streaming `/v1/completions` is not gated** (open gap, low risk). The legacy Completions API is forwarded as-is when not streaming, with no audit entry. No client SDK runs a tool call from a Completion. Streaming `/v1/completions` goes through the gated stream loop.
- **One argument per role** (open gap). Each call is checked on one key per field: one path, one command, one URL. A copy or move source is never checked (a `source` key), and a call with a path-like key and `destination` or `src` is checked on the path-like key only. The bundled policies deny `copy_file` and `append_file` for this reason; a custom policy that allows them inherits the gap.
- **Argument-name precedence in the MCP gateway** (accepted by decision in 2.1.0). Since 2.1.0 the gateway reads the same argument names as the LLM API Proxy, and checks a newly read name instead of the one it checked before. Eight shapes that were denied are now forwarded: `copy_file` with `{target, destination}`, `{file, src}`, `{notebook_path, dst}` or `{filename, destination}`; `run` with `{code, args}`; `fetch` with `{uri, domain}` or `{endpoint, host}`; and a browser call with `{target_url, domain}`. The LLM API Proxy already behaved this way. A per-role check, which reads every argument of a role, is the planned fix for this and the previous item.
- **Some alias forms are still forwarded** (open gap). Two names for one argument with different values are denied, but these are not caught: an empty alias; a non-string alias (`{"cmd":"ls","command":["rm","-rf","/"]}` is checked as `ls`); a differently cased key (`CMD`); and a key nested inside another argument. The Python SDK adapters deny the non-string case, but their alias list is shorter than the gates' (it lacks `script`, `code`, several path names and the URL, domain, destination and value groups), so they check fewer names.
- **Approvals can be spent once per node across PostgreSQL replicas** (open gap). An approval is consumed under a node-local lock, and the store keeps the first consumption without rejecting a second, so until the other node loads the consumption from the store (about one second plus one `--reconcile-interval`, so about 3 s by default) the same approval can be honoured once on each node. With approval reconciliation off (`--reconcile-interval 0`, or an empty `--node-id`), that lasts for as long as the approval is valid (`--approval-validity`, 5 minutes by default). This comes from reading the code; it has not been reproduced. A single node, or SQLite, is not affected.
- **The bundled self-protection rules stop the plain forms only** (open gap). The agent policies deny the approve endpoints, `vanzik approve`, the config folder, stop commands and hook-settings writes by glob on the command text and path. A control-plane URL fetched with a web tool, another loopback spelling (`127.1`, `0.0.0.0`, `LOCALHOST`), a config folder moved by environment variable, or a hook file written with `cp` or an editor gets past them, and the audit log and data folder are not covered. Treat them as defence in depth; see [`CODING_AGENTS.md`](CODING_AGENTS.md#the-policy).

## Explicit non-goals

These are documented decisions, not gaps:

- **OS sandboxing or syscall interception.** Use containers, seccomp, AppArmor, egress rules.
- **Semantic understanding of commands.** Matching is glob on strings; a single `*` crosses `/` (see `POLICY_REFERENCE.md`).
- **Tamper-proof audit storage.** The audit log is append-only JSONL. `--audit-seal` (file backend, off by default) makes changes *detectable*: an HMAC-SHA256 hash chain that `vanzik audit verify` checks, plus anchors (`seq` and `hash` of the head) logged and served on `GET /v1/audit/head`. It does not stop a writer who holds the key, or without a key anyone who can write the file, from rewriting the chain, and it cannot by itself show that the newest entries were cut off. Anchors copied off the box, or WORM storage, cover that. Signed seals and Merkle proofs are not planned.
- **RBAC or multi-key auth.** One bearer key; capability-scoped keys are post-v1.
- **PII or secret detection in data flows.** Deferred (`#data-pii`) — a weak classifier would create false confidence.
- **MCP resources, prompts, sampling, elicitation, cancellation.** Masked out of the handshake or dropped; tools only.
- **Global strictness across replicas.** Multi-node limiting is bounded-overshoot by design (≈ `reconcile-interval × peak rate` per extra replica).
- **A compromised operator host or a hostile embedder.**

## Keeping this document true

When a change adds an outbound connection, a new unauthenticated endpoint, a new actor whose bytes reach a parser, or relaxes one of the defences in the table above, update this file in the same change. `cmd/vanzik/docs_consistency_test.go` pins the claims that are cheap to check mechanically.
