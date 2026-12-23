# 本地安装指南

[English](../SETUP.md) | **简体中文**

在 5 分钟内让 Vanzik 在你的机器上运行起来。

## 前置条件

| 工具 | 版本 | 检查 |
|------|---------|-------|
| Go（仅在从源码构建或使用 `go install` 时需要） | 1.26+ | `go version` |
| Git（仅在从源码构建时需要） | 任意 | `git --version` |
| Python（可选，用于 SDK） | 3.10+ | `python --version` |
| Node.js（可选，用于 TS SDK） | 20+ | `node --version` |
| Docker（可选） | 任意 | `docker --version` |

## 你将搭建什么

Vanzik 是位于你的智能体与它所触及的一切之间的**线路层检查点**。它以三个执行层中的一个或多个来运行，外加负责策略 + 审计 + 审批的 Vanzik 服务器。

| 层 | 二进制文件 | 适用于 | 代码改动 |
|---|---|---|---|
| MCP 流量 | `vanzik-mcp-gateway` | Claude Desktop、Cursor、Cline、Continue、Zed | 无 |
| LLM API 调用 | `vanzik-llm-proxy` | OpenAI / Anthropic SDK 代码 | 一个环境变量 |
| 直接调用 | Python / TypeScript SDK + 适配器 | 自定义代码、框架集成 | 每次调用执行 `guard.check(...)` |

各层的快速开始：[`QUICKSTART_MCP.md`](QUICKSTART_MCP.md) · [`QUICKSTART_LLM_PROXY.md`](QUICKSTART_LLM_PROXY.md)。本指南的其余部分介绍如何构建二进制文件、运行服务器和使用 SDK。

## 快速开始

### 1. 安装

安装程序会下载适用于你的操作系统和 CPU 的预构建二进制文件，用该版本的 `checksums.txt` 进行校验，安装全部三个二进制文件，并在你还没有策略时写入一份入门策略。再次运行同一条命令会更新到最新版本。

要从 AgentGuard 1.x（本项目在 2.0 之前的名称）升级？同样的命令会通过 `vanzik migrate --from-agentguard` 迁移你的 AgentGuard 环境（包括其目录、数据库、登录服务和编程智能体钩子）；参见 [`MIGRATION.md`](MIGRATION.md#v1x-到-v20)。

```bash
# Linux / macOS — binaries in ~/.local/bin (or /usr/local/bin as root),
# starter policy in ~/.config/vanzik/default.yaml (or /etc/vanzik/ as root)
curl -fsSL https://github.com/lictorate/vanzik/releases/latest/download/install.sh | sh
```

```powershell
# Windows — binaries in %LOCALAPPDATA%\Programs\Vanzik\bin (added to your user PATH),
# starter policy in %APPDATA%\vanzik\default.yaml
irm https://github.com/lictorate/vanzik/releases/latest/download/install.ps1 | iex
```

| 变量 | 作用 |
|---|---|
| `VANZIK_VERSION` | 安装指定版本（例如 `2.0.0`）而不是最新版本。只能安装 2.x 版本：1.x 版本属于 AgentGuard，使用 `agentguard_*` 归档 |
| `VANZIK_INSTALL_DIR` | 将二进制文件安装到此处 |
| `VANZIK_DOWNLOAD_URL` | 从此基础 URL 下载发布文件（镜像站，或供物理隔离主机使用的内部服务器） |
| `VANZIK_NO_MODIFY_PATH=1` | 仅限 Windows：不更改用户 PATH |

安装程序绝不会覆盖已有的入门策略。如果除校验和之外还要核验来源，请从[发布页面](https://github.com/lictorate/vanzik/releases)下载归档，并运行 `gh attestation verify <archive> --repo lictorate/vanzik`。

接下来，运行 **`vanzik setup`**。它通过菜单让 Vanzik 在登录时启动（无需管理员权限），用一个只有你能读取的 API 密钥保护它，并说明如何连接 SDK 和 Claude Desktop；以后也可以用同一个菜单更新和卸载（[`CLI.md`](CLI.md#vanzik-setup)）。

如果你更愿意自己运行服务器，下面的命令去掉开头的 `./` 也能用，并且可以省略 `--policy configs/default.yaml`：`server`、`validate` 和 `check` 会自行找到安装程序写入的入门策略（[`CLI.md`](CLI.md#策略文件)）。

#### 更新

运行 `vanzik setup` 并选择 **Update**：它会下载新版本，用 `checksums.txt` 进行校验，替换二进制文件并重启服务器。也可以再次运行同一条安装命令。它会替换三个二进制文件，保留你的策略，并说明发生了哪些变化：`Updated Vanzik <current> -> <latest>`、`Reinstalled Vanzik <version> (it was already on this version)`，或者在 `VANZIK_VERSION` 固定了旧版本时显示 `Downgraded Vanzik <current> -> <older>`，后面跟一条警告。当有更新的版本发布时，`vanzik` CLI 会打印一行提示，其中包含正确的命令（`server` 从不检查；参见 [`CLI.md`](CLI.md#启动时的更新提示v051)）。

#### 卸载

运行 `vanzik setup` 并选择 **Uninstall…**：它还会移除登录服务，可离线使用，并询问是否保留你的策略、密钥和数据。或者使用安装程序：

```bash
# Linux / macOS (add --purge to delete the policy folder too)
curl -fsSL https://github.com/lictorate/vanzik/releases/latest/download/install.sh | sh -s -- --uninstall
```

```powershell
# Windows (also set $env:VANZIK_PURGE=1 to delete the policy folder too)
$env:VANZIK_UNINSTALL=1; irm https://github.com/lictorate/vanzik/releases/latest/download/install.ps1 | iex
```

卸载会移除三个二进制文件（在 Windows 上还包括用户 PATH 中该目录的条目），保留你的策略目录并打印其位置。审计日志和状态数据库位于你运行 `vanzik server` 的位置，因此卸载程序无法得知其路径，会保持原样。请以安装时的同一用户运行（如果是以 root 安装在 `/usr/local/bin`，则使用 `sudo`）；如果设置了 `VANZIK_INSTALL_DIR`，它会从该目录中移除。在 Windows 上，请先停止所有正在运行的 Vanzik：否则卸载会拒绝执行，而不是只移除一半。`VANZIK_UNINSTALL=1` 在 Linux 和 macOS 上同样有效；在 Windows 上，该变量一经读取就会被清除，因此之后在同一窗口中执行安装时会正常安装。

对于容器镜像，停止并删除容器即可；`docker volume rm vanzik-audit`（或你挂载到 `/var/lib/vanzik` 的任何卷）会删除审计追踪。

#### 或从源码构建

```bash
git clone https://github.com/lictorate/vanzik.git
cd vanzik

# Central server (always needed)
go build -o vanzik ./cmd/vanzik

# MCP Gateway (only if you're integrating MCP clients)
go build -o vanzik-mcp-gateway ./cmd/vanzik-mcp-gateway

# LLM API Proxy (only if you're proxying OpenAI / Anthropic SDK traffic)
go build -o vanzik-llm-proxy ./cmd/vanzik-llm-proxy
```

在 Windows 上，请为每个 `-o` 目标追加 `.exe`。或者从远程标签安装全部内容：

```bash
go install lictorate.com/vanzik/v2/cmd/vanzik@latest
go install lictorate.com/vanzik/v2/cmd/vanzik-mcp-gateway@latest
go install lictorate.com/vanzik/v2/cmd/vanzik-llm-proxy@latest
```

### 2. 验证默认策略

```bash
./vanzik validate --policy configs/default.yaml
# Output: VALID: default-sandbox — 61 rules across 5 scopes  (numbers vary as the default ships more rules)
```

### 3. 启动服务器

```bash
# Basic
./vanzik server --policy configs/default.yaml

# With the dashboard, logging each policy reload (reloading is always on)
./vanzik server --policy configs/default.yaml --dashboard --watch

# Custom port
./vanzik server --policy configs/default.yaml --port 9090 --dashboard
```

### 4. 确认服务器正在运行

```bash
curl http://localhost:8080/health
# {"status":"ok","version":"2.1.1"}
```

在浏览器中打开 `http://localhost:8080/dashboard` 查看实时仪表盘。

### 5. 测试一次策略检查

```bash
# This should be ALLOWED (ls is in the allow list)
curl -X POST http://localhost:8080/v1/check \
  -H "Content-Type: application/json" \
  -d '{"scope": "shell", "command": "ls -la", "agent_id": "test"}'

# This should be DENIED (fork bomb)
curl -X POST http://localhost:8080/v1/check \
  -H "Content-Type: application/json" \
  -d '{"scope": "shell", "command": ":(){ :|:& };:", "agent_id": "test"}'

# This should REQUIRE_APPROVAL (sudo)
curl -X POST http://localhost:8080/v1/check \
  -H "Content-Type: application/json" \
  -d '{"scope": "shell", "command": "sudo apt install vim", "agent_id": "test"}'

# Filesystem scope — DENIED by the system-directories write deny ("Writing to system directories is blocked")
curl -X POST http://localhost:8080/v1/check \
  -H "Content-Type: application/json" \
  -d '{"scope": "filesystem", "action": "write", "path": "/etc/passwd", "agent_id": "test"}'

# Network scope — ALLOWED (api.openai.com is whitelisted)
curl -X POST http://localhost:8080/v1/check \
  -H "Content-Type: application/json" \
  -d '{"scope": "network", "domain": "api.openai.com", "agent_id": "test"}'
```

---

## 身份验证

默认情况下（未设置 `--api-key`），服务器只绑定到 `127.0.0.1`。这对本地开发是安全的，但 approve/deny/audit/status 不经身份验证，并且只应答 `Host` 为回环地址且没有跨源 `Origin` 的请求（来自另一个 localhost 端口的 UI、`host.docker.internal`、隧道或反向代理会得到 `403`）。对于本地开发以外的任何用途，请设置 API 密钥：

```bash
./vanzik server \
  --policy configs/default.yaml \
  --api-key YOUR_SECRET \
  --dashboard

# Or via environment (server + CLI both read this):
export VANZIK_API_KEY=YOUR_SECRET
./vanzik server --policy configs/default.yaml --dashboard
```

该密钥保护哪些端点（以及哪些保持开放）、仪表盘的登录/CSRF 流程、Bearer 与会话两种方式的 `curl` 用法，以及 CORS（`--allowed-origin`），统一记录在 [`DEPLOYMENT.md`](DEPLOYMENT.md) 中，端点表则在 [`API.md`](API.md) 中。

---

## 使用 Python SDK

### 安装

```bash
# From PyPI
pip install vanzik

# With framework adapters
pip install vanzik[langchain]
pip install vanzik[crewai]
pip install vanzik[browser-use]
pip install vanzik[all]

# Or from source (editable / development)
cd plugins/python
pip install -e ".[dev]"
```

### 基本用法

```python
from vanzik import Guard

# base_url / api_key fall back to VANZIK_URL / VANZIK_API_KEY.
guard = Guard("http://localhost:8080", agent_id="my-agent", api_key="YOUR_SECRET")

result = guard.check("shell", command="ls -la")
if result.allowed:
    run_it()
```

核心循环就是这些。SDK 的其余接口——审批流程（`wait_for_approval`）、以编程方式批准/拒绝、成本护栏、`@guarded` 装饰器、故障模式以及测试方法——统一记录在 [`SDK_PYTHON.md`](SDK_PYTHON.md) 中。框架适配器（LangChain、CrewAI、browser-use、MCP）及其作用域推断规则和各框架的注意事项见 [`ADAPTERS.md`](ADAPTERS.md)。

---

## 使用 TypeScript SDK

### 安装

```bash
# From npm
npm install @lictorate/vanzik

# Or from source: build the package, then install it into your project
cd plugins/typescript
npm ci
npm run build
cd /path/to/your-project && npm install /path/to/vanzik/plugins/typescript
```

### 用法

```typescript
import { Vanzik } from '@lictorate/vanzik';

const guard = new Vanzik({
  baseUrl: 'http://localhost:8080',
  agentId: 'my-bot',
  apiKey: process.env.VANZIK_API_KEY,
  // failMode: 'deny' (default) — server unreachable ⇒ check() returns DENY.
});

const result = await guard.check('shell', { command: 'ls -la' });
if (result.allowed) { /* proceed */ }
```

TypeScript 接口与 Python 接口对应：`waitForApproval`、`approve`/`deny`、成本检查，以及高阶包装函数 `guarded`。完整 API 参见 [`plugins/typescript/`](../../plugins/typescript/) 中的包 README。

---

## 使用 CLI

```bash
# Start the server
vanzik server --policy configs/default.yaml --dashboard --watch

# With authentication (also reads VANZIK_API_KEY from the environment)
vanzik server --policy configs/default.yaml --api-key YOUR_SECRET --dashboard

# Validate policy files (no server needed)
vanzik validate --policy configs/default.yaml

# Approve / deny — accept --api-key or VANZIK_API_KEY env var.
vanzik approve --api-key YOUR_SECRET ap_abc123def456
VANZIK_API_KEY=YOUR_SECRET vanzik deny ap_abc123def456

# Check server status and pending approvals (auth required if server is gated)
vanzik status --api-key YOUR_SECRET

# Query the audit log with filters
vanzik audit --agent my-bot --decision DENY --limit 20 --api-key YOUR_SECRET

# Print version
vanzik version
```

完整的 `server` 标志表（持久化、审计轮转、缓冲异步日志记录器、会话成本 TTL、base-url/CORS）见 [`CLI.md`](CLI.md#vanzik-server)；`vanzik server -h` 会打印同样的列表。

### 线路层执行点

另有两个二进制文件在线路层执行策略。两者都通过 `--guard-url` 访问 `vanzik server`，其默认值为 `$VANZIK_URL`，否则为 `http://127.0.0.1:8080`；两者都读取 `VANZIK_API_KEY` 用于经过身份验证的服务器调用。

- **`vanzik-mcp-gateway`**：位于 MCP 客户端与一个或多个 MCP 服务器之间。附可直接复制的配置的快速开始：[`QUICKSTART_MCP.md`](QUICKSTART_MCP.md)。参考：[`MCP_GATEWAY.md`](MCP_GATEWAY.md)。
- **`vanzik-llm-proxy`**：位于 OpenAI / Anthropic SDK 代码与提供商之间。快速开始：[`QUICKSTART_LLM_PROXY.md`](QUICKSTART_LLM_PROXY.md)。参考：[`LLM_API_PROXY.md`](LLM_API_PROXY.md)。

---

## 使用 Docker

```bash
docker build --no-cache-filter runtime -t vanzik:latest .   # re-applies OS package updates

# The API key is required: without it the server binds 127.0.0.1 inside
# the container and the published port is unreachable.
# Default policy is baked in; mount a named volume so the audit log
# survives container restarts.
export VANZIK_API_KEY="$(openssl rand -hex 32)"
docker run -d -p 8080:8080 --name vanzik \
  -e VANZIK_API_KEY="$VANZIK_API_KEY" \
  -v vanzik-audit:/var/lib/vanzik \
  vanzik:latest
```

`make docker-run` 执行同样的构建和运行；如果没有设置 `VANZIK_API_KEY`，它会提前停止。

自定义策略挂载、非 root 用户 uid-10001 的卷权限注意事项、Compose 以及 Kubernetes 清单，参见 [`DEPLOYMENT.md`](DEPLOYMENT.md)。

---

## 配置

### 策略文件

策略是位于 `configs/` 中的 YAML 文件。参见自带的示例：

| 文件 | 使用场景 |
|------|----------|
| `configs/default.yaml` | 安全的沙箱默认值 |
| `configs/examples/research-agent.yaml` | 宽松的研究智能体 |
| `configs/examples/trading-bot.yaml` | 严格的金融交易智能体 |

### 策略热重载

执行规则的更改无需重启即可生效：服务器始终监视 `--policy` 文件。文件系统事件会触发立即重新加载；服务器还会每 2 s 重新读取一次该文件，以补上没有产生事件的更改。`notifications:` 和 `proxy:` 设置在启动时读取，因此更改它们需要重启。`--watch` 只是为每次重新加载增加一行日志：

```bash
vanzik server --policy configs/default.yaml --watch
# 2026/09/23 21:59:11 Policy reloaded: default-sandbox (61 rules)
```

### 策略文件中的其他内容

按智能体覆盖（`agents:`）、通知（Slack / webhook / console）、各作用域限流、成本护栏、条件规则以及 `tool_scope_map` 都是策略 YAML 的一部分；其 schema 及各自的示例见 [`POLICY_REFERENCE.md`](POLICY_REFERENCE.md)，服务端可调参数（会话 TTL、请求体上限、审计查询限制）见 [`CONFIG.md`](CONFIG.md)。

---

## 运行测试

最快的方式是 `make test-all`，它依次运行全部四个测试套件（Go、策略 YAML 验证、Python SDK、TypeScript SDK），并打印 PASS / FAIL / SKIP 汇总。无效的策略或失败的 `configs/tests` 用例会使策略套件失败，而 Python 套件安装的 extras 与 CI 相同（`.[dev,langchain,crewai,mcp,openai-agents]`）。缺少工具链（没有 `python`、没有 `npm`）时会干净地报告 SKIP，因此只使用 Go 的贡献者不会受到影响。如果没有套件失败，脚本以 0 退出；如果有任何套件失败，则以 1 退出。参见 [`CONTRIBUTING.md`](CONTRIBUTING.md#运行完整的测试套件)。

```bash
make test-all                   # everything
# or, narrow:
./scripts/test-all.sh --skip-ts
./scripts/test-all.sh --no-race      # drop the Go race detector for speed
```

各套件的手动调用方式：

```bash
# Go tests with race detection + coverage
go test -v -race -coverprofile=coverage.out ./...
go tool cover -html=coverage.out

# Policy YAML validation (configs/default.yaml and every configs/examples/*.yaml; builds ./vanzik)
make validate

# Python SDK tests (adapter unit tests need framework extras)
cd plugins/python
pip install -e ".[dev,langchain,crewai,mcp,openai-agents]"
pytest -v --cov=vanzik

# TypeScript SDK tests
cd plugins/typescript && npm install && npm run build && npm test
```

---

## 项目结构

以下是主要目录和文件；列表并不完整（`pkg/` 中还有 `depaudit`、`deprecation`、`internal`、`metrics`、`persist`、`report` 和 `store`，Python 适配器还包括 `openai_agents.py` 和共享的 `_common.py`）。

```
vanzik/
├── cmd/
│   ├── vanzik/                  # Central server CLI (serve / validate / check / migrate / …)
│   │   ├── main.go
│   │   ├── check_cmd.go
│   │   └── update_check.go
│   ├── vanzik-mcp-gateway/      # MCP Gateway binary
│   │   └── main.go
│   └── vanzik-llm-proxy/        # LLM API Proxy binary
│       └── main.go
├── pkg/
│   ├── policy/                      # Policy engine (YAML parsing, rule evaluation, providers)
│   ├── proxy/                       # Central HTTP server + dashboard + approval queue
│   ├── audit/                       # Audit logging (JSON lines + rotation + buffered async)
│   ├── notify/                      # Webhook / Slack / console notifications
│   ├── ratelimit/                   # Token-bucket rate limiter
│   ├── mcpgw/                       # MCP Gateway core (upstream multiplexing, namespacing)
│   ├── llmproxy/                    # LLM API Proxy core (OpenAI / Anthropic stream gating)
│   └── migrate/                     # On-disk schema migrations (audit / checkpoint format)
├── plugins/
│   ├── python/                      # Python SDK + framework adapters
│   │   ├── vanzik/
│   │   │   ├── __init__.py          # Guard, @guarded, exception hierarchy
│   │   │   └── adapters/
│   │   │       ├── langchain.py     # GuardedTool, GuardedToolkit (subclasses BaseTool)
│   │   │       ├── crewai.py        # GuardedCrewTool (subclasses crewai BaseTool)
│   │   │       ├── browseruse.py    # GuardedBrowser / Page / Frame
│   │   │       └── mcp.py           # GuardedMCPServer + Python MCP gateway
│   │   ├── pyproject.toml
│   │   └── README.md
│   └── typescript/                  # TypeScript SDK
│       ├── src/index.ts
│       └── package.json
├── configs/                         # Policy files
│   ├── default.yaml
│   └── examples/
├── examples/                        # MCP-client + SDK config snippets ready to copy
├── docs/                            # Documentation
├── Dockerfile                       # Image shipping the `vanzik` server binary
├── Makefile                         # build / test / test-all / docker / …
└── README.md
```
