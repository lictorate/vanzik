# 在生产环境部署 Vanzik

[English](../DEPLOYMENT.md) | **简体中文**

本指南介绍在将 Vanzik 暴露到 `localhost` 之外以前**必须**正确处理的事项：

1. [设置 API 密钥](#1-始终设置-api-密钥)（以及不设置的后果）
2. [在终止 TLS 的反向代理之后运行](#2-在终止-tls-的反向代理之后)
3. [配置 CORS](#3-cors)
4. [了解无需身份验证的 `/v1/check` 端点](#4-v1check-有意保持开放)
5. [部署 MCP 网关和 LLM API 代理](#5-部署-mcp-网关和-llm-api-代理v05)
6. [出站连接](#6-出站连接)

```mermaid
flowchart TB
    accTitle: 生产环境部署
    accDescr: 执行点在每台智能体主机上运行，并通过 TLS 反向代理调用 Vanzik 服务器。服务器只向存储和通知器发起出站连接。
    subgraph agenthost["每台智能体主机"]
        agent["智能体"]
        gates["MCP 网关、LLM 代理"]
    end
    approver["审批人<br/>浏览器、CLI"]
    upstream["MCP 服务器、<br/>LLM 提供商"]
    tls["TLS 反向代理"]
    server["Vanzik 服务器"]
    data[("审计日志、存储")]
    notifiers["Slack、webhook<br/>可选"]
    agent <-->|"stdio、回环"| gates
    agent -->|"SDK 与钩子<br/>检查，HTTPS"| tls
    gates <-->|"流量"| upstream
    gates -->|"检查，HTTPS"| tls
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

每一节都给出确切的标志/设置、跳过它时的故障表现，以及一个实际示例。

> **要点速览**：在 HTTPS 代理之后运行生产服务器所需的最小安全标志：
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

## 1. 始终设置 API 密钥

Vanzik 会根据是否设置 `--api-key` 改变其绑定方式：

| `--api-key` | 绑定地址 | 谁可以访问 `/v1/approve`、`/v1/deny`、`/v1/audit`、`/api/*` |
|---|---|---|
| **未设置** | **仅** `127.0.0.1:<port>` | 同一主机上的进程（所有受保护端点都变为开放） |
| **已设置** | `0.0.0.0:<port>`（所有网络接口） | 任何持有 Bearer 令牌（或有效会话 cookie）的一方 |

`--bind <host>` 会覆盖该地址：设置 `--api-key` 后，Vanzik 只在 `<host>:<port>` 上监听。没有密钥时，只接受回环主机（`127.0.0.1`、`::1`、`localhost`）；非回环的 `--bind` 如果没有 `--api-key`，会在启动时以状态码 2 退出，而不是暴露开放的受保护端点。

来源：`proxy.NewServer`（`pkg/proxy/server.go`）中的绑定地址逻辑，以及 `validateBind`（`cmd/vanzik/main.go`）。

**忘记设置时的症状：** 在其他主机上运行的智能体会得到 `connection refused` 或 `connect: timed out`。服务器日志显示：

```
INFO: binding to 127.0.0.1:8080 (localhost only) — set --api-key to listen on all interfaces
```

**解决方法：**

```bash
export VANZIK_API_KEY="$(openssl rand -hex 32)"
vanzik server --api-key "$VANZIK_API_KEY" ...
```

`vanzik approve|deny|status|audit` 使用同一个密钥（回退到 `VANZIK_API_KEY` 环境变量；参见 `cmd/vanzik/main.go` 中的 `resolveAPIKey`），Python / TypeScript SDK 也是如此（`VANZIK_API_KEY` 环境变量）。

> **注意：** 即使设置了 `--api-key`，`/v1/check`、`/health`、`/metrics`、`/auth/login` 和 `/auth/logout` 在设计上也是开放的。参见[第 4 节](#4-v1check-有意保持开放)。

---

## 2. 在终止 TLS 的反向代理之后

大多数生产部署在 nginx / HAProxy / ALB / Cloudflare 边缘终止 TLS，并在私有网络上以明文 HTTP 与 Vanzik 通信。如果不把这一点告知 Vanzik，会有两处出问题：

### 2a. 会话 cookie 缺少 `Secure` → 登录循环

`/auth/login` 会设置 `vanzik_session`（HttpOnly）和 `vanzik_csrf` cookie。`Secure` 属性在签发时由以下代码决定：

```go
Secure: r.TLS != nil || s.cfg.TLSTerminatedUpstream
```

（`pkg/proxy/auth.go` 中的 `handleLogin`。）

现代浏览器会拒绝来自通过 HTTPS 提供服务的 `SameSite=Strict` 来源的非 `Secure` cookie，因此 cookie 会被设置，**然后在下一个请求时被静默丢弃**，`/dashboard` 又跳回登录表单。用户看到的是无限重定向循环。

**解决方法：** 传入 `--tls-terminated-upstream`。

```bash
vanzik server --tls-terminated-upstream ...
```

这会强制会话 cookie 使用 `Secure=true`，而不考虑 `r.TLS`。只有在 TLS 确实于上游终止时才使用它：在明文连接上将 cookie 标记为 `Secure` 会使其无法读取。

### 2b. 审批链接指向错误的主机

`POST /v1/check` 响应和 webhook/Slack 通知中的 `approval_url` 由 `cfg.BaseURL` 构造。如果不设置 `--base-url`，Vanzik 默认使用 `http://localhost:<port>`（`cmd/vanzik/main.go` 中的 `runServe`），Slack 消息会链接到 `http://localhost:8080/...`，这对使用自己笔记本电脑的审批人毫无用处。

**解决方法：** 将 `--base-url` 设置为可访问仪表盘的公网 URL：

```bash
vanzik server --base-url https://guard.example.com ...
```

### 2c. nginx 参考配置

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

当 nginx 位于同一主机时，启动 Vanzik 除了使用 `--api-key`，还应使用 `--bind 127.0.0.1`，这样明文端口只能通过 nginx 访问，而不能从网络访问：

```bash
vanzik server --api-key "$VANZIK_API_KEY" --bind 127.0.0.1 --tls-terminated-upstream \
  --base-url https://guard.example.com ...
```

### 2d. Docker Compose 参考

每个版本都会向 `ghcr.io/lictorate/vanzik` 发布多架构镜像（linux/amd64 和 linux/arm64），标签为版本号和 `latest`。镜像包含全部三个二进制文件，默认入口点是服务器。在生产环境中请固定版本标签，使升级成为有意为之的更改。该镜像设置了 `VANZIK_DISTRIBUTION=container`，因此 CLI 的更新提示（`server` 从不显示）会建议拉取新镜像，而不是使用单行安装程序。如果要自行构建镜像，请在仓库根目录将 `image:` 替换为 `build: .`。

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

在此处挂载的 `nginx.conf` 中，请将两行 `proxy_pass` 都指向 Compose 服务 `http://vanzik:8080`，而不是 §2c 的 `http://127.0.0.1:8080`：在 nginx 容器内部，`127.0.0.1` 就是 nginx 自身。

请将你自己的策略挂载到 `/etc/vanzik/default.yaml` 之上，**不要**挂载整个 `/etc/vanzik` 目录，那样会遮蔽镜像内置的默认策略。

### 2e. Kubernetes 示例骨架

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

> **多实例：** 在默认的 SQLite 存储上，限流桶和会话成本累加器是各实例独立的，`replicas: > 1` 会让智能体通过命中不同的 pod 使突发请求超出各作用域的限额。请将每个副本都指向 PostgreSQL（`--store-dsn postgres://…`）并指定不同的 `--node-id`（在 Kubernetes 中传入 pod 名称），以共享审批 / 限流 / 成本状态；分布式限额是有界超限的，每个 `--reconcile-interval`（默认 2s）收敛一次。参见 [`docs/OPERATIONS.md`](OPERATIONS.md#多实例部署)。

---

## 3. CORS

`--allowed-origin` 有两种模式：

| 值 | 行为 | 适用场景 |
|---|---|---|
| **未设置**（默认） | **宽松 localhost**：回显任何 `http://localhost:*` 或 `http://127.0.0.1:*` 来源。其他来源一律拒绝。 | 本地开发、同主机部署。 |
| `https://app.example.com`（精确） | **严格**：只有指定的来源会得到 `Access-Control-Allow-Origin`。 | 生产环境、仪表盘由已知的 SPA 来源提供。 |

来源：`pkg/proxy/server.go` 中的 `withCORS`。

宽松 localhost 之所以安全，是因为：

- 会话 cookie 为 `SameSite=Strict`，因此跨站页面无法借用它们。
- 会改变状态的端点要求提供 CSRF 令牌（`X-CSRF-Token`），跨源页面无法读取它。
- `http://localhost.evil.com` 之类的来源会被**拒绝**：localhost 前缀末尾的 `:` 会拦住 DNS 重绑定式的仿冒来源。

**没有密钥的服务器不为其他来源提供服务。** 没有 `--api-key` 时，approve、deny、audit 和 `/api/*` 端点只应答 `Host` 为回环地址（`localhost`、`127.0.0.0/8`、`[::1]`）且 `Origin`（如果存在）与该 `Host` 同源的请求；其他任何请求在处理程序运行之前就会得到 `403`。位于另一个 localhost 端口的页面（`:3000` 上的开发 UI）、经 DNS 重绑定的主机名、`host.docker.internal`、隧道和反向代理都无法通过这项检查，而 `--allowed-origin` 不会改变这一点，因为没有密钥，就没有任何秘密可以区分恶意页面与友好页面。要从其他来源提供 UI，或通过其他名称访问服务器，请设置 `--api-key` 并用 `--allowed-origin` 指定来源。在所有模式下，`POST /v1/audit` 还要求 `Content-Type: application/json`。

在生产环境中，请设置直接调用 Vanzik HTTP API 的前端的精确来源。如果唯一的使用者是智能体（它们使用 HTTP，而不是浏览器），可以将 `--allowed-origin` 留空：智能体不会发送 `Origin`。

---

## 4. `/v1/check` 有意保持开放

其他每个接受状态变更输入的端点（`/v1/approve`、`/v1/deny`、`/v1/audit`、所有 `/api/*`）都要求提供 Bearer 令牌，或有效会话 + CSRF。`/v1/check` 则**不**要求。

**为什么这在设计上是安全的：**

- `/v1/check` 回答的是一个策略问题，它不执行任何操作。智能体在收到 `ALLOW` 之后仍需自行执行操作。
- 响应内容（ALLOW / DENY / REQUIRE_APPROVAL + 匹配的规则名称）不会泄露任何蓄意攻击者无法通过阅读策略文件推导出的信息。
- 如果要求 `/v1/check` 进行身份验证，就会迫使每个受保护的智能体持有长期机密，其攻击面远大于策略决策本身。

**如果你的威胁模型仍然要求对 `/v1/check` 进行 L7 身份验证**（例如策略决策不得在租户之间泄露的多租户部署），请在反向代理处设置关卡：

```nginx
location = /v1/check {
    # Only allow requests from the agent subnet.
    allow 10.0.0.0/8;
    deny all;
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
}
```

或者要求提供由身份验证代理（例如 Cloudflare Access、oauth2-proxy）设置的请求头，并在边缘拒绝其他请求。

---

## 5. 部署 MCP 网关和 LLM API 代理（v0.5+）

它们是线路层执行点。两者都是无状态的，会将每个受管控的请求发送到上文的 Vanzik 服务器。

**形态：** 每台智能体主机一个，绑定到 `127.0.0.1`，`--guard-url` 指向服务器。

```bash
vanzik-llm-proxy   --listen 127.0.0.1:8081 --guard-url https://guard.example.com --policy /etc/vanzik/policy.yaml
vanzik-mcp-gateway --upstream "fs:npx -y @modelcontextprotocol/server-filesystem /tmp" \
                       --guard-url https://guard.example.com --policy /etc/vanzik/policy.yaml
```

**重要的生产环境默认值：**

- `--fail-mode=deny`：如果 Vanzik 服务器不可达，则拒绝，而不是直接放行。
- `--listen 127.0.0.1:<port>`：除非设置了 `--proxy-api-key`，否则入站请求不经身份验证。没有该密钥时，LLM 代理会拒绝任何非回环的 `--listen`，包括不带主机的 `:<port>`（它会绑定所有网络接口）。
- 停止超时应高于 10 s（systemd 的 `TimeoutStopSec`、Kubernetes 的 `terminationGracePeriodSeconds`；其默认值 90 s 和 30 s 已满足）。收到 SIGTERM 时，LLM 代理会用 10 s 排空进行中的请求，然后将其关闭；更长的宿主超时不会延长这一时间。它会缓冲流式响应中的工具调用，因此强制终止会截断客户端的响应。
- 让代理与服务器保持在同一版本。`/v1/check` 通信协议在 1.x 和 2.x 中已冻结（[`COMPATIBILITY.md`](COMPATIBILITY.md)），因此混合版本可以互操作，但只有同版本的组合才会一起测试。

示例（systemd 单元、Kubernetes sidecar、MCP 客户端配置）：[`QUICKSTART_MCP.md`](QUICKSTART_MCP.md)、[`QUICKSTART_LLM_PROXY.md`](QUICKSTART_LLM_PROXY.md)。通信格式参考：[`MCP_GATEWAY.md`](MCP_GATEWAY.md)、[`LLM_API_PROXY.md`](LLM_API_PROXY.md)。

---

## 6. 出站连接

`vanzik server` 只会打开你所配置的出站连接，除此之外别无其他：

| 连接 | 配置方式 | 说明 |
|---|---|---|
| 持久存储 | `--store-dsn` | 仅限 PostgreSQL；默认的 SQLite 存储是本地文件。 |
| 通知器（webhook、Slack） | 策略 YAML 中的 `notifications:` | 载荷会经过通知脱敏器。 |

`server` 没有遥测、没有崩溃报告，也没有更新检查。交互式的 `vanzik` 子命令（`check`、`status`、`migrate`……）确实会在启动时查询一次 GitHub Releases API，用于显示更新提示；在脚本化或物理隔离的环境中，请设置 `VANZIK_NO_UPDATE_CHECK=1`（[`CLI.md`](CLI.md#启动时的更新提示v051)）。MCP 网关只连接 `--guard-url` 和它启动的下游 MCP 服务器；LLM 代理只连接 `--guard-url` 和已配置的上游提供商。完整的参与者与边界列表见 [`THREAT_MODEL.md`](THREAT_MODEL.md)。

---

## 相关文档

- [`docs/OPERATIONS.md`](OPERATIONS.md)：审计日志轮转、多实例注意事项、容量限制。
- [`docs/OBSERVABILITY.md`](OBSERVABILITY.md)：`/metrics`、告警规则、响应头计时。
- [`docs/TROUBLESHOOTING.md`](TROUBLESHOOTING.md)：针对上述易错点按症状组织的诊断。
- [`docs/CONFIG.md`](CONFIG.md)：策略文件可调参数（`proxy.session.ttl`、请求体上限、审计查询范围）。
