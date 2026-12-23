# Deploying Vanzik in Production

**English** | [简体中文](zh-CN/DEPLOYMENT.md)

This guide covers what you **must** get right before exposing Vanzik beyond `localhost`:

1. [Setting an API key](#1-always-set-an-api-key) (and what happens if you do not)
2. [Running behind a TLS-terminating reverse proxy](#2-behind-a-tls-terminating-reverse-proxy)
3. [Configuring CORS](#3-cors)
4. [Understanding the unauthenticated `/v1/check` endpoint](#4-v1check-is-intentionally-open)
5. [Deploying the MCP Gateway and LLM API Proxy](#5-deploying-the-mcp-gateway-and-llm-api-proxy-v05)
6. [Outbound connections](#6-outbound-connections)

```mermaid
flowchart TB
    accTitle: Production deployment
    accDescr: Gates run on each agent host and call the Vanzik server through a TLS reverse proxy. The server connects out only to the store and the notifiers.
    subgraph agenthost["Each agent host"]
        agent["Agent"]
        gates["MCP gateway, LLM proxy"]
    end
    approver["Approver<br/>browser, CLI"]
    upstream["MCP servers,<br/>LLM provider"]
    tls["TLS reverse proxy"]
    server["Vanzik server"]
    data[("Audit log, store")]
    notifiers["Slack, webhooks<br/>optional"]
    agent <-->|"stdio, loopback"| gates
    agent -->|"SDK and hook<br/>checks, HTTPS"| tls
    gates <-->|"traffic"| upstream
    gates -->|"checks, HTTPS"| tls
    approver -->|"HTTPS"| tls
    tls -->|"HTTP"| server
    server --> data
    server -.-> notifiers

    classDef neutral fill:#6b74821a,stroke:#6b7482
    classDef vanzik fill:#b4453f26,stroke:#b4453f,stroke-width:2px
    classDef zone fill:#6b74820d,stroke:#6b7482,stroke-dasharray:4 3
    class agent,upstream,approver,tls,data,notifiers neutral
    class gates,server vanzik
    class agenthost zone
```

Each section shows the exact flag/setting, the failure mode if you skip it, and a worked example.

> **TL;DR** — minimum safe flags for a production server behind an HTTPS proxy:
> ```bash
> vanzik server \
>   --policy /etc/vanzik/policy.yaml \
>   --api-key "$VANZIK_API_KEY" \
>   --base-url https://guard.example.com \
>   --allowed-origin https://app.example.com \
>   --tls-terminated-upstream \
>   --dashboard \
>   --audit-log /var/lib/vanzik/audit.jsonl \
>   --watch
> ```

---

## 1. Always set an API key

Vanzik changes how it binds based on whether `--api-key` is set:

| `--api-key` | Bind address | Who can reach `/v1/approve`, `/v1/deny`, `/v1/audit`, `/api/*` |
|---|---|---|
| **unset** | `127.0.0.1:<port>` **only** | Processes on the same host (all gated endpoints become open) |
| **set** | `0.0.0.0:<port>` (all interfaces) | Anything with the Bearer token (or a valid session cookie) |

`--bind <host>` overrides the address: with `--api-key` set, Vanzik listens on exactly `<host>:<port>`. Without a key only loopback hosts (`127.0.0.1`, `::1`, `localhost`) are accepted; a non-loopback `--bind` without `--api-key` exits 2 at startup rather than exposing the open gated endpoints.

Source: the bind-address logic in `proxy.NewServer` (`pkg/proxy/server.go`) and `validateBind` (`cmd/vanzik/main.go`).

**Symptom if you forget:** agents running on a different host get `connection refused` or `connect: timed out`. The server log shows:

```
INFO: binding to 127.0.0.1:8080 (localhost only) — set --api-key to listen on all interfaces
```

**Fix:**

```bash
export VANZIK_API_KEY="$(openssl rand -hex 32)"
vanzik server --api-key "$VANZIK_API_KEY" ...
```

The same key is used by `vanzik approve|deny|status|audit` (falls back to `VANZIK_API_KEY` env; see `resolveAPIKey` in `cmd/vanzik/main.go`) and by the Python / TypeScript SDKs (`VANZIK_API_KEY` env var).

> **Note:** `/v1/check`, `/health`, `/metrics`, `/auth/login`, and `/auth/logout` are open by design even when `--api-key` is set. See [section 4](#4-v1check-is-intentionally-open).

---

## 2. Behind a TLS-terminating reverse proxy

Most production deployments terminate TLS at an nginx / HAProxy / ALB / Cloudflare edge and speak plaintext HTTP to Vanzik on a private network. Two things break if you do not tell Vanzik about this:

### 2a. Session cookies without `Secure` → login loop

`/auth/login` sets `vanzik_session` (HttpOnly) and `vanzik_csrf` cookies. The `Secure` attribute is decided at emit time by:

```go
Secure: r.TLS != nil || s.cfg.TLSTerminatedUpstream
```

(`handleLogin` in `pkg/proxy/auth.go`.)

Modern browsers reject non-`Secure` cookies from `SameSite=Strict` origins served over HTTPS — so the cookie is set, **then silently dropped on the next request**, and `/dashboard` bounces back to the login form. Users see an infinite redirect loop.

**Fix:** pass `--tls-terminated-upstream`.

```bash
vanzik server --tls-terminated-upstream ...
```

This forces `Secure=true` on session cookies regardless of `r.TLS`. Only use it when TLS is actually terminated upstream — marking cookies `Secure` over plaintext would make them unreadable.

### 2b. Approval links point at the wrong host

`approval_url` in `POST /v1/check` responses and in webhook/Slack notifications is built from `cfg.BaseURL`. If you do not set `--base-url`, Vanzik defaults to `http://localhost:<port>` (`runServe` in `cmd/vanzik/main.go`) — Slack messages will link to `http://localhost:8080/...` which is useless to a human approver on their laptop.

**Fix:** set `--base-url` to the public URL the dashboard is reachable at:

```bash
vanzik server --base-url https://guard.example.com ...
```

### 2c. nginx reference config

```nginx
server {
    listen 443 ssl http2;
    server_name guard.example.com;

    ssl_certificate     /etc/ssl/guard.example.com.crt;
    ssl_certificate_key /etc/ssl/guard.example.com.key;

    # Vanzik uses Server-Sent Events on /api/stream — disable buffering.
    location /api/stream {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 1h;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
        proxy_read_timeout 90s;
    }
}
```

With nginx on the same host, start Vanzik with `--bind 127.0.0.1` as well as `--api-key`, so the plaintext port is reachable only through nginx and not from the network:

```bash
vanzik server --api-key "$VANZIK_API_KEY" --bind 127.0.0.1 --tls-terminated-upstream \
  --base-url https://guard.example.com ...
```

### 2d. Docker Compose reference

Every release publishes a multi-arch image (linux/amd64 and linux/arm64) to
`ghcr.io/lictorate/vanzik`, tagged with the version and `latest`. It
holds all three binaries; the server is the default entrypoint. Pin the
version tag in production so an upgrade is a deliberate change. The image sets
`VANZIK_DISTRIBUTION=container`, so the CLI's update notice (never shown
by `server`) suggests pulling a new image rather than the one-line installer. To build the
image yourself instead, replace `image:` with `build: .` at the repo root.

```yaml
services:
  vanzik:
    image: ghcr.io/lictorate/vanzik:2.1.1
    restart: unless-stopped
    command: >
      serve
      --policy /etc/vanzik/default.yaml
      --audit-log /var/lib/vanzik/audit.jsonl
      --api-key ${VANZIK_API_KEY}
      --base-url https://guard.example.com
      --allowed-origin https://app.example.com
      --tls-terminated-upstream
      --dashboard --watch
    environment:
      - VANZIK_API_KEY
    volumes:
      - ./policy.yaml:/etc/vanzik/default.yaml:ro
      - vanzik-audit:/var/lib/vanzik
    expose:
      - "8080"
    networks: [internal]

  nginx:
    image: nginx:stable
    ports: ["443:443"]
    volumes:
      - ./nginx.conf:/etc/nginx/conf.d/default.conf:ro
      - /etc/ssl:/etc/ssl:ro
    depends_on: [vanzik]
    networks: [internal]

volumes:
  vanzik-audit:
networks:
  internal:
```

In the `nginx.conf` you mount here, point both `proxy_pass` lines at the Compose service, `http://vanzik:8080`, not §2c's `http://127.0.0.1:8080`: inside the nginx container, `127.0.0.1` is nginx itself.

Mount your own policy over `/etc/vanzik/default.yaml` — **not** the whole `/etc/vanzik` directory, which would hide the image's baked-in default.

### 2e. Kubernetes stub

```yaml
apiVersion: apps/v1
kind: Deployment
metadata: { name: vanzik }
spec:
  replicas: 1   # ⚠ per-instance limits on the default SQLite store; replicas > 1 needs --store-dsn postgres:// — see docs/OPERATIONS.md
  selector:
    matchLabels: { app: vanzik }
  template:
    metadata:
      labels: { app: vanzik }
    spec:
      containers:
        - name: vanzik
          # Published per release; or build the Dockerfile and push it to a
          # registry your cluster can pull from.
          image: ghcr.io/lictorate/vanzik:2.1.1
          args:                   # replaces the image's CMD, so --policy must be repeated
            - serve
            - --policy=/etc/vanzik/default.yaml
            - --api-key=$(VANZIK_API_KEY)
            - --base-url=https://guard.example.com
            - --tls-terminated-upstream
            - --allowed-origin=https://app.example.com
            - --audit-log=/var/lib/vanzik/audit.jsonl
            - --dashboard
          env:
            - name: VANZIK_API_KEY
              valueFrom: { secretKeyRef: { name: vanzik, key: api-key } }
          volumeMounts:
            - name: audit
              mountPath: /var/lib/vanzik
          readinessProbe:
            httpGet: { path: /health, port: 8080 }
      volumes:
        - name: audit
          persistentVolumeClaim: { claimName: vanzik-audit }
```

> **Multi-instance:** on the default SQLite store, rate-limit buckets and session-cost accumulators are per-instance — `replicas: > 1` lets an agent burst past per-scope limits by hitting different pods. Point every replica at PostgreSQL (`--store-dsn postgres://…`) with a distinct `--node-id` (in Kubernetes, pass the pod name) to share approval / rate-limit / cost state; distributed limiting is bounded-overshoot, converging every `--reconcile-interval` (default 2s). See [`docs/OPERATIONS.md`](OPERATIONS.md#multi-instance-deployments).

---

## 3. CORS

`--allowed-origin` has two modes:

| Value | Behavior | Use when |
|---|---|---|
| **unset** (default) | **Permissive-localhost**: reflects any `http://localhost:*` or `http://127.0.0.1:*` origin. Everything else is rejected. | Local development, same-host deployments. |
| `https://app.example.com` (exact) | **Strict**: only the named origin gets `Access-Control-Allow-Origin` back. | Production, dashboard served from a known SPA origin. |

Source: `withCORS` in `pkg/proxy/server.go`.

Permissive-localhost is safe because:

- Session cookies are `SameSite=Strict`, so cross-site pages cannot ride them.
- State-changing endpoints require a CSRF token (`X-CSRF-Token`) that a cross-origin page cannot read.
- Origins like `http://localhost.evil.com` are **rejected** — the trailing `:` on the localhost prefix blocks DNS-rebinding-style lookalikes.

**Keyless servers do not serve other origins.** Without `--api-key` the approve, deny, audit and `/api/*` endpoints answer only a request whose `Host` is loopback (`localhost`, `127.0.0.0/8`, `[::1]`) and whose `Origin`, when present, is the same origin as that `Host`; anything else gets `403` before the handler runs. A page on another localhost port (a dev UI on `:3000`), a DNS-rebound hostname, `host.docker.internal`, a tunnel and a reverse proxy all fail that test, and `--allowed-origin` does not change it, because with no key there is no secret that tells a hostile page from a friendly one. To serve a UI from another origin or reach the server by another name, set `--api-key` and name the origin with `--allowed-origin`. `POST /v1/audit` additionally requires `Content-Type: application/json` in every mode.

For production, set the exact origin of whatever frontend calls the Vanzik HTTP API directly. If the only consumer is agents (which speak HTTP, not browsers), you can leave `--allowed-origin` empty — agents do not send `Origin`.

---

## 4. `/v1/check` is intentionally open

Every other endpoint that accepts state-changing input (`/v1/approve`, `/v1/deny`, `/v1/audit`, all `/api/*`) requires either a Bearer token or a valid session + CSRF. `/v1/check` does **not**.

**Why this is safe by design:**

- `/v1/check` answers a policy question; it does not execute anything. The agent still has to perform the action itself after receiving `ALLOW`.
- The response (ALLOW / DENY / REQUIRE_APPROVAL + matched rule name) leaks nothing that a determined attacker could not also derive by reading the policy file.
- Requiring auth on `/v1/check` would force every guarded agent to hold a long-lived secret, which is a much larger attack surface than the policy decision itself.

**If your threat model requires L7 auth on `/v1/check` anyway** (e.g., a multi-tenant deployment where policy decisions must not leak between tenants), gate it at your reverse proxy:

```nginx
location = /v1/check {
    # Only allow requests from the agent subnet.
    allow 10.0.0.0/8;
    deny all;
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
}
```

Or require a header set by an authenticating proxy (e.g., Cloudflare Access, oauth2-proxy) and reject at the edge.

---

## 5. Deploying the MCP Gateway and LLM API Proxy (v0.5+)

These are the wire-level enforcement points. Both are stateless — they fan every gated request out to the Vanzik server above.

**Shape:** one per agent host, bound to `127.0.0.1`, with `--guard-url` pointing at the server.

```bash
vanzik-llm-proxy   --listen 127.0.0.1:8081 --guard-url https://guard.example.com --policy /etc/vanzik/policy.yaml
vanzik-mcp-gateway --upstream "fs:npx -y @modelcontextprotocol/server-filesystem /tmp" \
                       --guard-url https://guard.example.com --policy /etc/vanzik/policy.yaml
```

**Production defaults that matter:**

- `--fail-mode=deny` — if the Vanzik server is unreachable, refuse rather than passthrough.
- `--listen 127.0.0.1:<port>` — inbound is not authenticated unless you set `--proxy-api-key`. The LLM proxy refuses any non-loopback `--listen` without that key, including `:<port>` with no host (which binds every interface).
- A stop timeout above 10 s (systemd `TimeoutStopSec`, Kubernetes `terminationGracePeriodSeconds`; their defaults, 90 s and 30 s, already are). On SIGTERM the LLM proxy drains in-flight requests for 10 s, then closes them; a longer host timeout doesn't extend that. It buffers tool calls inside streaming responses, so a hard kill truncates the client's response.
- Keep the proxies and the server on the same release. The `/v1/check` wire protocol is frozen across 1.x and 2.x ([`COMPATIBILITY.md`](COMPATIBILITY.md)), so a mixed pair interoperates, but only same-release pairs are tested together.

Examples (systemd unit, Kubernetes sidecar, MCP client configs): [`QUICKSTART_MCP.md`](QUICKSTART_MCP.md), [`QUICKSTART_LLM_PROXY.md`](QUICKSTART_LLM_PROXY.md). Wire-format reference: [`MCP_GATEWAY.md`](MCP_GATEWAY.md), [`LLM_API_PROXY.md`](LLM_API_PROXY.md).

---

## 6. Outbound connections

`vanzik server` opens exactly the outbound connections you configure and nothing else:

| Connection | Configured by | Notes |
|---|---|---|
| Durable store | `--store-dsn` | PostgreSQL only; the default SQLite store is a local file. |
| Notifiers (webhook, Slack) | `notifications:` in the policy YAML | Payloads pass through the notifier redactor. |

There is no telemetry, no crash reporting, and no update check from `server`. The interactive `vanzik` subcommands (`check`, `status`, `migrate`, …) do query the GitHub Releases API once at startup for the update notice; set `VANZIK_NO_UPDATE_CHECK=1` in scripted or air-gapped environments ([`CLI.md`](CLI.md#update-notice-on-startup-v051)). The MCP gateway connects only to `--guard-url` and the downstream MCP servers it spawns; the LLM proxy connects only to `--guard-url` and the configured upstream provider. The complete actor and boundary list is in [`THREAT_MODEL.md`](THREAT_MODEL.md).

---

## Related docs

- [`docs/OPERATIONS.md`](OPERATIONS.md) — audit log rotation, multi-instance caveats, capacity limits.
- [`docs/OBSERVABILITY.md`](OBSERVABILITY.md) — `/metrics`, alert rules, response-header timings.
- [`docs/TROUBLESHOOTING.md`](TROUBLESHOOTING.md) — symptom-keyed diagnostics for the footguns above.
- [`docs/CONFIG.md`](CONFIG.md) — policy-file tunables (`proxy.session.ttl`, body caps, audit query bounds).
