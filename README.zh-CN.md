<p align="center">
  <img src="docs/assets/banner.svg" alt="Vanzik" width="720" />
</p>

<p align="center">
  <a href="README.md">English</a> | <strong>简体中文</strong>
</p>

<p align="center">
  <strong>面向 AI 智能体的防火墙。</strong><br/>
  智能体客户端执行的每个工具调用都经过 Vanzik：由策略管控、写入日志，并按需转交人工审批。线路层组件位于智能体的必经路径上，智能体只有改动自身配置才能绕开；服务器无法应答时，它们默认拒绝调用。编程智能体的钩子在这种情况下会放行调用并给出警告，除非你选择阻止（对于新建连接，<code>vanzik setup</code> 会预先选中阻止）。SDK 层需要主动接入。<a href="docs/zh-CN/THREAT_MODEL.md#已知限制">已知限制</a> · <a href="docs/zh-CN/THREAT_MODEL.md#fail-open-与-fail-closed">fail-open 与 fail-closed</a>。<br/>
  由 <a href="https://lictorate.com">Lictorate</a> 构建 · <a href="https://vanzik.lictorate.com">vanzik.lictorate.com</a>
</p>

<p align="center">
  <a href="https://github.com/lictorate/vanzik/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/lictorate/vanzik/ci.yml?branch=master&label=CI" alt="CI 状态" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/lictorate/vanzik" alt="许可证" /></a>
  <a href="https://github.com/lictorate/vanzik/releases"><img src="https://img.shields.io/github/v/release/lictorate/vanzik?include_prereleases&sort=semver" alt="最新版本" /></a>
  <a href="https://pkg.go.dev/lictorate.com/vanzik/v2"><img src="https://pkg.go.dev/badge/lictorate.com/vanzik/v2.svg" alt="Go 参考文档" /></a>
  <a href="https://pypi.org/project/vanzik/"><img src="https://img.shields.io/pypi/v/vanzik?label=PyPI%20%28vanzik%29" alt="PyPI 版本" /></a>
</p>

<p align="center">
  <a href="#快速开始">快速开始</a> •
  <a href="#为什么选择-vanzik">为什么选择 Vanzik</a> •
  <a href="#架构">架构</a> •
  <a href="#限制与威胁模型">限制与威胁模型</a> •
  <a href="#生产环境">生产环境</a> •
  <a href="https://vanzik.lictorate.com/docs">文档</a> •
  <a href="docs/zh-CN/CONTRIBUTING.md">参与贡献</a>
</p>

> **AgentGuard 现已更名为 Vanzik。** 2.0 版本对项目进行了更名；更名（包括拒绝旧的 `AGENTGUARD_*` 变量名）是该版本唯一的破坏性更改。要从 AgentGuard 1.x 升级？像以前一样运行[安装程序](#快速开始)即可：它会迁移你的现有配置，包括仍在运行 `agentguard` 的编程智能体钩子。参见 [`docs/MIGRATION.md`](docs/zh-CN/MIGRATION.md#v1x-到-v20)。

## Vanzik Cloud（预览）

Vanzik Cloud 是托管的多租户版本：同样的策略引擎，同样的审计日志，由我们代为运行。**目前处于设计阶段。** 可在 [https://vanzik.lictorate.com](https://vanzik.lictorate.com) 加入等候名单。本仓库中采用 Apache-2.0 许可的自托管版本将始终保持功能完整。

## 问题所在

每个热门 AI 项目都在赋予智能体更多自主权：运行 shell 命令、浏览网页、调用 API、转移资金，甚至执行渗透测试。但**没有人在构建护栏。**

目前，大多数部署 AI 智能体的团队只是……寄希望于它们守规矩。**Vanzik** 就是来解决这个问题的。

## 为什么选择 Vanzik

Vanzik 是线路层的检查点，位于你的智能体与它所触及的一切之间：

- **受策略管控的工具调用。** 每条 shell 命令、文件写入、网络调用、浏览器操作或模型支出，在执行前都会依据 YAML 策略进行评估。
- **人在回路的审批。** 高风险操作会暂停，向 Slack/webhook 发送通知，显示在实时仪表盘上，只有在有人批准之后才会继续。
- **仅追加的审计追踪。** 以 JSON Lines 日志记录每一次决策，包含智能体 ID、作用域、命令、时间戳和理由，可通过 CLI、仪表盘或 Prometheus 指标查询。请求中的机密信息（API 密钥、令牌、密码）在存储或显示之前会被脱敏（`serve --audit-redact`）。还可以选择将日志封存为带密钥的哈希链（`serve --audit-seal --audit-seal-key-file`），由 `vanzik audit verify` 检查是否有条目被编辑、删除或重新排序（如果没有密钥文件，该链只是普通的 SHA-256，只能发现简单粗糙的改动）；请将发布的锚点或日志送往 WORM 存储（S3 Object Lock、SIEM 或 syslog），这样最新的条目就无法在不被察觉的情况下被截掉。
- **按智能体、按环境、按工具划分作用范围。** 一个策略文件，可针对每个智能体身份进行细粒度覆盖。

## 快速开始

Vanzik 提供**三种集成路径**，按“无需改代码”到“控制最深入”的顺序排列：

### 1. MCP 网关

对于 Claude Desktop 以及任何支持 MCP 的客户端（Cursor、Cline、Continue、Zed），将配置指向 `vanzik-mcp-gateway`，模型发出的每个 `tools/call` 在到达真正的 MCP 服务器之前都会经过策略检查：

```bash
# Installs all three binaries (Windows and other options: see "Install the server" below)
curl -fsSL https://github.com/lictorate/vanzik/releases/latest/download/install.sh | sh
```

然后将网关添加到 `claude_desktop_config.json`：可从 90 秒上手教程 [`docs/QUICKSTART_MCP.md`](docs/zh-CN/QUICKSTART_MCP.md) 或 [`examples/claude-desktop-config.json`](examples/claude-desktop-config.json) 复制现成的配置块。Cursor、Cline、Continue、Zed 的现成配置：[`examples/`](examples/)。通信格式设计与客户端集成注意事项：[`docs/MCP_GATEWAY.md`](docs/zh-CN/MCP_GATEWAY.md)。

### 2. LLM API 代理

对于任何已在使用 OpenAI / Anthropic SDK 的代码，只需设置一个环境变量，现有客户端的流量就会经过 Vanzik：

```bash
# Installs all three binaries (Windows and other options: see "Install the server" below)
curl -fsSL https://github.com/lictorate/vanzik/releases/latest/download/install.sh | sh

vanzik-llm-proxy \
    --listen 127.0.0.1:8081 \
    --policy configs/default.yaml \
    --guard-url http://127.0.0.1:8080 \
    --api-key "$VANZIK_API_KEY" &

export OPENAI_BASE_URL=http://127.0.0.1:8081/v1
# Anthropic SDK: ANTHROPIC_BASE_URL=http://127.0.0.1:8081 (no /v1 suffix)
```

响应流中的工具调用会被拦截，依据你的策略进行管控，然后要么以逐字节相同的形式转交给你的代码（ALLOW），要么被改写为合成的拒绝回复（DENY），要么提交人工审批（REQUIRE_APPROVAL）。OpenAI / Anthropic SDK 无需知道代理的存在。

90 秒上手教程：[`docs/QUICKSTART_LLM_PROXY.md`](docs/zh-CN/QUICKSTART_LLM_PROXY.md)。通信格式设计与客户端集成注意事项：[`docs/LLM_API_PROXY.md`](docs/zh-CN/LLM_API_PROXY.md)。适用于 OpenAI SDK、Anthropic SDK、LangChain 和 CrewAI 的现成脚本：[`examples/`](examples/)。

### 3. SDK（兼容层）

Python 和 TypeScript SDK 仍然获得完整支持，适用于直接调用方，以及不便使用 MCP 网关或 LLM API 代理的代码路径（离线工具、嵌入式脚本、自定义传输）。它们通过显式的 `Guard.check(...)` 调用主动接入：

```bash
pip install vanzik
```

PyPI 包名和导入名都是 `vanzik`。

```python
from vanzik import Guard

guard = Guard("http://localhost:8080", agent_id="my-bot")

result = guard.check("shell", command="rm -rf ./old_data")
# result.decision = "REQUIRE_APPROVAL"
# result.approval_url = "http://localhost:8080/v1/approve/ap_..."

if result.allowed:
    execute(command)
```

TypeScript/Node.js（`npm install @lictorate/vanzik`）：

```typescript
import { Vanzik } from '@lictorate/vanzik';

const guard = new Vanzik({ baseUrl: 'http://localhost:8080', agentId: 'my-bot' });
const result = await guard.check('network', { url: 'https://api.production.internal/deploy' });
```

SDK 并未被弃用。当你掌控智能体的源代码，并希望使用显式的、带作用域标记的检查点时，它们就是正确的选择。轮询审批、装饰器/高阶函数、成本护栏、框架适配器（LangChain、CrewAI、browser-use、MCP、OpenAI Agents SDK）：[`docs/SDK_PYTHON.md`](docs/zh-CN/SDK_PYTHON.md) • [`docs/ADAPTERS.md`](docs/zh-CN/ADAPTERS.md)。

### 安装服务器

一条命令即可安装全部三个二进制文件（`vanzik`、`vanzik-mcp-gateway`、`vanzik-llm-proxy`）和一份入门策略。它不需要 Go 工具链，并且会在安装任何内容之前，用该版本的 `checksums.txt` 校验下载文件。**再次运行同一条命令即可更新。**

```bash
# Linux / macOS — installs to ~/.local/bin (or /usr/local/bin as root)
curl -fsSL https://github.com/lictorate/vanzik/releases/latest/download/install.sh | sh
```

```powershell
# Windows (PowerShell) — installs to %LOCALAPPDATA%\Programs\Vanzik\bin and adds it to your PATH
irm https://github.com/lictorate/vanzik/releases/latest/download/install.ps1 | iex
```

然后运行 **`vanzik setup`**：这是一个菜单，可让 Vanzik 在登录时带 API 密钥启动，并说明如何连接你的智能体；以后也可以用它来更新或卸载。在使用 **Claude Code**、**Cursor**、**Gemini CLI** 或 **Codex CLI**？在菜单中为它选择 *Connect*，它的 shell 命令、文件编辑、网页抓取和 MCP 工具就会依据你的策略进行检查（[`docs/CODING_AGENTS.md`](docs/zh-CN/CODING_AGENTS.md)；Claude Code：[`docs/CLAUDE_CODE.md`](docs/zh-CN/CLAUDE_CODE.md)）。

用 `VANZIK_VERSION=2.0.0` 固定版本，或用 `VANZIK_INSTALL_DIR` 选择安装目录。要卸载，请将 `| sh` 换成 `| sh -s -- --uninstall`（Windows：在命令前加上 `$env:VANZIK_UNINSTALL=1;`）；你的策略会被保留，除非同时传入 `--purge`（Windows：`$env:VANZIK_PURGE=1`），参见 [`docs/SETUP.md`](docs/zh-CN/SETUP.md#卸载)。如果要手动安装，每个[发布版本](https://github.com/lictorate/vanzik/releases)都附有适用于 Linux、macOS 和 Windows（amd64 和 arm64）的归档文件、一份 `checksums.txt`，以及经过签名的构建来源证明，可用 `gh attestation verify <file> --repo lictorate/vanzik` 核验。

```bash
# Docker — multi-arch image with all three binaries; the server is the default entrypoint
docker run -d -p 8080:8080 \
  -e VANZIK_API_KEY="$VANZIK_API_KEY" \
  -v vanzik-audit:/var/lib/vanzik \
  ghcr.io/lictorate/vanzik:latest

# Go
go install lictorate.com/vanzik/v2/cmd/vanzik@latest

# From source
git clone https://github.com/lictorate/vanzik.git
cd vanzik && go build -o vanzik ./cmd/vanzik
```

> **`-e VANZIK_API_KEY` 是必需的，不是可选项。** 没有 API 密钥时，Vanzik 会绑定到 `127.0.0.1`，而在容器内部，这是*容器*自身的回环地址，因此 `-p 8080:8080` 发布的是一个没有任何进程监听的端口，主机会得到 connection-refused。请设置密钥；如果你确实想要一个仅监听回环地址的服务器，则使用 `--network host`。

前置条件：使用安装程序、发布归档或 Docker 时无任何要求；使用 `go install` 或从源码构建需要 Go 1.26+；Python 3.10+（可选，用于 SDK；不支持 3.8 和 3.9，其上游支持已分别于 2024 年 10 月和 2025 年 10 月终止）。详见 [`docs/SETUP.md`](docs/zh-CN/SETUP.md)。

### 最小策略

`configs/default.yaml`：仓库中自带一份开箱即用的默认策略。下面是一个最小示例：

```yaml
version: "1"
name: "development-sandbox"
rules:
  - scope: shell
    require_approval:
      - pattern: "sudo *"
      - pattern: "rm -rf *"
    allow:
      - pattern: "ls *"
      - pattern: "cat *"
  - scope: network
    allow:
      - domain: "api.openai.com"
      - domain: "api.anthropic.com"
```

完整 schema（文件系统、成本、按智能体覆盖、限流、条件规则、通知）：[`docs/POLICY_REFERENCE.md`](docs/zh-CN/POLICY_REFERENCE.md)。

### 启动服务器

```bash
# Uses the starter policy the installer wrote (or pass --policy <file>)
vanzik server --dashboard
```

CLI 标志与子命令：[`docs/CLI.md`](docs/zh-CN/CLI.md)。

## 架构

智能体通过四条路径接入 Vanzik。四条路径共用 Vanzik 服务器上的同一份策略、同一份审计日志和同一个审批队列。

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/architecture-dark.zh-CN.svg">
    <img src="docs/assets/architecture-light.zh-CN.svg" alt="Vanzik 架构。MCP 宿主通过 vanzik-mcp-gateway 访问 MCP 服务器，OpenAI 或 Anthropic 客户端通过 vanzik-llm-proxy 访问 LLM 提供商；二者都位于流量路径中。编程智能体在自行运行工具之前调用 vanzik hook，自定义代码则调用 SDK。四者都向同一个 Vanzik 服务器请求决策；审批人在那里处理被挂起的调用。" width="860" />
  </picture>
</p>

| 路径 | 使用者 | 检查内容 | 执行方式 |
|---|---|---|---|
| [`vanzik-mcp-gateway`](docs/zh-CN/MCP_GATEWAY.md) | Claude Desktop、Cursor、Cline、Continue、Zed | 每个 MCP `tools/call` | 位于流量路径中 |
| [`vanzik-llm-proxy`](docs/zh-CN/LLM_API_PROXY.md) | OpenAI 和 Anthropic SDK 代码 | 模型响应中的工具调用 | 位于流量路径中 |
| [`vanzik hook`](docs/zh-CN/CODING_AGENTS.md) | Claude Code、Cursor、Gemini CLI、Codex CLI | 受支持的工具，每次调用之前 | 由编程智能体运行 |
| [Python 和 TypeScript SDK](docs/zh-CN/ADAPTERS.md) | LangChain、CrewAI、browser-use、自定义代码 | 每个 `guard.check(...)` | 主动接入 |

Vanzik 服务器只应答检查请求：它从不承载你的流量，也从不运行工具。

规则优先级：`deny → require_approval → allow → default deny`。策略作用域：`shell`、`filesystem`、`network`、`browser`、`cost`、`data`、`mcp_tool`（另有哨兵值 `unmapped`，当工具调用没有对应的 `tool_scope_map` 条目时由 LLM API 代理发出）。参见 [`docs/POLICY_REFERENCE.md`](docs/zh-CN/POLICY_REFERENCE.md)。架构详解：[`docs/PROXY_ARCHITECTURE.md`](docs/zh-CN/PROXY_ARCHITECTURE.md)。

## 限制与威胁模型

Vanzik 是策略执行与审计层，**不是**操作系统沙箱。在把它当作最后一道防线之前，请先阅读本节。

- **四条路径中有两条属于线路层。** MCP 网关和 LLM API 代理位于智能体与其工具/模型之间。除非智能体把自己的客户端指向另一个 MCP 服务器或 base URL，否则无法跳过它们。掌控智能体环境（环境变量、网络出口、MCP 客户端配置）的运维人员得到的是一道强制执行边界，而不仅仅是建议性的边界。
- **线路层组件管控的是由客户端运行的工具调用。** 由模型提供商自行运行的工具（Anthropic 的服务端工具，例如网页搜索，以及 MCP connector 的调用）会直接通过，既不受管控也不被审计；非流式的 `/v1/completions` 也不受管控。每个调用对每种角色只检查一个参数（一个路径、一条命令、一个 URL），因此复制操作的源路径不会被检查。参见[已知限制](docs/zh-CN/THREAT_MODEL.md#已知限制)。
- **SDK 层需要主动接入。** 智能体必须调用 `guard.check(...)`（直接调用、通过 `@guarded` 或通过框架适配器），因此它是建议性的。当线路层组件不便使用时（离线脚本、自定义传输）使用它；凡是两者都适用的场合，请将它与网关 / LLM 代理搭配使用。
- **Vanzik 不对主机做沙箱隔离，也不拦截系统调用。** 一个掌控自身运行时的蓄意智能体，可以通过忽略 `OPENAI_BASE_URL`、连接另一个 MCP 服务器或直接调用 shell 来绕过 Vanzik。当威胁模型包含恶意智能体时，请将 Vanzik 与操作系统级隔离（容器、seccomp、AppArmor、网络出口规则）结合使用。
- **模式匹配是字符串 glob，而非语义匹配。** 针对 `rm -rf *` 的拒绝规则匹配的是字面字符串；智能体（或富有创造力的人）可以换用等价写法（`find / -delete`、base64 载荷等）。请把策略视为高信号的第一道过滤，而不是完整的授权模型。串联多条命令的 shell 命令（`;`、`&&`、`|`、`$( )`、重定向）会逐条检查，因此 `allow: "ls *"` 并不涵盖 `ls /tmp; rm -rf /`，参见[复合 shell 命令](docs/zh-CN/POLICY_REFERENCE.md#复合-shell-命令)。单个 `*` 也会跨 `/` 匹配，所以像 `/workspace/*` 这样的 **ALLOW** 路径模式授予的是**整个子树**（`/workspace/a/b/secret.env`），而不只是顶层；请用 `**` 限定路径允许规则。参见 [`docs/POLICY_REFERENCE.md`](docs/zh-CN/POLICY_REFERENCE.md#模式匹配语义必读)。
- **MCP 网关只代理工具。** 它管控 `tools/call` 并聚合 `tools/list`，但**不**路由 `resources/*` 或 `prompts/*`（这些能力在握手中被屏蔽，不会对外声明），**不**支持服务器发起的请求（来自下游的 `sampling/createMessage`、`roots/list`、`elicitation/create` 会被丢弃，绝不转发给宿主），并将 `notifications/cancelled` 视为尽力而为的空操作。依赖这些流程的下游 MCP 服务器，其工具仍会正常受到管控，而这些特定功能则会静默失效。宿主只能通过 stdio 连接网关；下游服务器可以是 stdio（`--upstream`）或 Streamable HTTP（`--upstream-http`）。参见 [`docs/MCP_GATEWAY.md`](docs/zh-CN/MCP_GATEWAY.md#10-目前不在范围内)。
- **默认为单节点；通过 PostgreSQL 支持多节点。** 使用默认的 SQLite 存储时，审批队列、限流器和成本累加器在本地持久化，重启后仍然保留（采用 write-behind 异步回写，不在热路径上），但它们是**各实例独立**的。唯一的例外是 `/v1/t/<tenant>/…` 路由上的租户查找：尚未进入内存缓存的租户在首次查找时会从存储中读取，而未注册的租户 ID 在每个 `--tenant-policy-refresh-interval` 内最多引发一次存储读取（间隔为 0 时，每次查找一次）。将 `--store-dsn` 指向 PostgreSQL，并为每个副本指定 `--node-id`，即可在副本之间共享这些状态。关于共享模式，有两点需要如实说明：分布式限流/成本限制是**有界超限**的，而非全局严格——在最坏情况下，每增加一个副本，放行量可能超出限额约 `reconcile-interval × peak rate`，这是为了不在策略执行热路径上进行同步数据库调用而有意做出的取舍；跨节点的审批状态会在一个 `--reconcile-interval`（默认 2s）内收敛：在一个节点上已被消费的审批，一经对账即在整个集群内视为已用；相互冲突的处理结果始终收敛为 DENY。设置 `--persist=false` 可将所有状态仅保存在内存中。

## 仪表盘

<p align="center">
  <img src="docs/assets/dashboard.svg" alt="Vanzik 仪表盘：带有 allow/deny/pending 条目的实时操作流，以及一键审批侧边栏" width="900" />
</p>

基于 SSE 的实时操作流、一键批准/拒绝、累计统计、智能体上下文。使用 `--dashboard` 启动，然后打开 `http://localhost:8080/dashboard`。使用导览：[`docs/DASHBOARD.md`](docs/zh-CN/DASHBOARD.md)。

## 生产环境

> **要在生产环境运行 Vanzik？** 四种最常见的错误配置——没有 API 密钥（→ 仅绑定 localhost）、位于 HTTPS 代理之后却缺少 `--tls-terminated-upstream`、`--base-url` 错误，以及未挂载审计卷——都只需一行即可修复。在将 Vanzik 暴露到 localhost 之外以前，请逐项完成下面的检查清单。

- [ ] **设置 `--api-key`**（或 `VANZIK_API_KEY`）。如果不设置，Vanzik 只绑定到 `127.0.0.1`。
- [ ] **反向代理在同一台主机上？添加 `--bind 127.0.0.1`**，这样 Vanzik 的明文端口只能通过代理访问。
- [ ] **设置 `--base-url`** 为公网 URL。否则 Slack/webhook 中的审批链接会指向 `http://localhost:8080`。
- [ ] **传入 `--tls-terminated-upstream`**，如果 TLS 在上游终止；否则仪表盘登录会陷入循环。
- [ ] **设置 `--allowed-origin`** 为你的前端的精确来源（origin）。
- [ ] **挂载可写卷**用于存放审计日志；不挂载的话，重启后日志会丢失。
- [ ] **运行多个副本？使用 PostgreSQL。** 在默认的 SQLite 存储上，限流桶和会话成本累加器是各实例独立的；`replicas: > 1` 会让智能体的突发请求超出各作用域的限额。设置 `--store-dsn postgres://…`，并为每个副本指定不同的 `--node-id`，即可共享状态（限额为有界超限，参见 [`docs/OPERATIONS.md`](docs/zh-CN/OPERATIONS.md)）。

完整的参考配置（nginx + Docker Compose + Kubernetes）、身份验证/CORS/TLS 细节以及日常运维：[`docs/DEPLOYMENT.md`](docs/zh-CN/DEPLOYMENT.md) • [`docs/OPERATIONS.md`](docs/zh-CN/OPERATIONS.md) • [`docs/TROUBLESHOOTING.md`](docs/zh-CN/TROUBLESHOOTING.md)。

## 文档

**在 [vanzik.lictorate.com/docs](https://vanzik.lictorate.com/docs) 阅读文档**：下列每篇指南各占一页，对应最新发布版本。[`docs/`](docs/) 中的 Markdown 是源文件；网站在每次发布时从中同步。

| 主题 | 文档 |
|---|---|
| 入门 | [`docs/SETUP.md`](docs/zh-CN/SETUP.md) |
| 快速开始：MCP 网关（Claude Desktop / Cursor / Cline / Continue / Zed） | [`docs/QUICKSTART_MCP.md`](docs/zh-CN/QUICKSTART_MCP.md) |
| 快速开始：LLM API 代理（OpenAI / Anthropic SDK） | [`docs/QUICKSTART_LLM_PROXY.md`](docs/zh-CN/QUICKSTART_LLM_PROXY.md) |
| MCP 网关参考与集成注意事项 | [`docs/MCP_GATEWAY.md`](docs/zh-CN/MCP_GATEWAY.md) |
| LLM API 代理参考与集成注意事项 | [`docs/LLM_API_PROXY.md`](docs/zh-CN/LLM_API_PROXY.md) |
| 端到端架构（代理 + 中央服务器） | [`docs/PROXY_ARCHITECTURE.md`](docs/zh-CN/PROXY_ARCHITECTURE.md) |
| 策略 YAML schema 与注意事项 | [`docs/POLICY_REFERENCE.md`](docs/zh-CN/POLICY_REFERENCE.md) |
| HTTP API（中央服务器） | [`docs/API.md`](docs/zh-CN/API.md) |
| 通信协议（SDK ↔ 中央服务器） | [`docs/WIRE_PROTOCOL.md`](docs/zh-CN/WIRE_PROTOCOL.md) |
| CLI 参考 | [`docs/CLI.md`](docs/zh-CN/CLI.md) |
| Python SDK | [`docs/SDK_PYTHON.md`](docs/zh-CN/SDK_PYTHON.md) |
| 框架适配器（LangChain、CrewAI、browser-use、MCP、OpenAI Agents SDK） | [`docs/ADAPTERS.md`](docs/zh-CN/ADAPTERS.md) |
| 仪表盘导览 | [`docs/DASHBOARD.md`](docs/zh-CN/DASHBOARD.md) |
| 端到端审批流程 | [`docs/APPROVAL_WORKFLOW.md`](docs/zh-CN/APPROVAL_WORKFLOW.md) |
| 部署 / TLS / CORS | [`docs/DEPLOYMENT.md`](docs/zh-CN/DEPLOYMENT.md) |
| 日常运维 | [`docs/OPERATIONS.md`](docs/zh-CN/OPERATIONS.md) |
| 合规证据报告（`vanzik report`、SOC 2 映射） | [`docs/COMPLIANCE.md`](docs/zh-CN/COMPLIANCE.md) |
| 指标与告警 | [`docs/OBSERVABILITY.md`](docs/zh-CN/OBSERVABILITY.md) |
| 可调参数 | [`docs/TUNING.md`](docs/zh-CN/TUNING.md) |
| SLO 目标与实测基线 | [`docs/SLO.md`](docs/zh-CN/SLO.md) |
| 故障排查 | [`docs/TROUBLESHOOTING.md`](docs/zh-CN/TROUBLESHOOTING.md) |
| 常见问题 | [`docs/FAQ.md`](docs/zh-CN/FAQ.md) |
| 配置 schema | [`docs/CONFIG.md`](docs/zh-CN/CONFIG.md) |
| 兼容性与稳定性（已冻结的接口面） | [`docs/COMPATIBILITY.md`](docs/zh-CN/COMPATIBILITY.md) |
| 威胁模型（参与者、信任边界、非目标） | [`docs/THREAT_MODEL.md`](docs/zh-CN/THREAT_MODEL.md) |
| 从早期版本迁移 | [`docs/MIGRATION.md`](docs/zh-CN/MIGRATION.md) |
| 弃用说明 | [`docs/DEPRECATIONS.md`](docs/zh-CN/DEPRECATIONS.md) |
| 文件格式与迁移 | [`docs/FILE_FORMATS.md`](docs/zh-CN/FILE_FORMATS.md) |
| 参与贡献 | [`docs/CONTRIBUTING.md`](docs/zh-CN/CONTRIBUTING.md) |

## 路线图

### 现状（v2.0）

上文介绍的所有内容均已发布：覆盖全部七个作用域的策略引擎；三条执行路径（支持 stdio 和 Streamable HTTP 上游的 MCP 网关、LLM API 代理、SDK + 适配器）；带轮转、机密脱敏和可选密钥哈希链的审计日志，该哈希链使编辑行为可被察觉（`--audit-seal --audit-seal-key-file`，文件后端；`vanzik setup` 会为全新安装同时配置这两项；没有密钥文件时该链只是普通的 SHA-256，任何能写入该文件的人都可以重新计算），并配有 `vanzik audit verify`；审批队列、仪表盘和会话回放；成本护栏和限流；基于 SQLite 的持久化状态与多租户策略，或通过 PostgreSQL 在副本间共享；复合 shell 命令检查；策略测试（`vanzik test`）；合规报告（`vanzik report`）；预构建二进制文件、安装程序、`vanzik setup`，以及适用于 Claude Code、Cursor、Gemini CLI 和 Codex CLI 的钩子。v2.0 将 AgentGuard 更名为 Vanzik，并新增 `vanzik migrate --from-agentguard`。各版本详情：[`CHANGELOG.md`](CHANGELOG.md)；已冻结的接口面与“只增不改”承诺：[`docs/COMPATIBILITY.md`](docs/zh-CN/COMPATIBILITY.md)。

### v1.4 已发布
- [x] 策略即代码：`vanzik test` 在 CI/CD 中用测试用例运行策略
- [x] 适用于 Cursor、Gemini CLI 和 Codex CLI 的钩子，以及面向所有钩子的 fail-closed 选项
- [x] 篡改可察觉的审计日志，前提是使用密钥文件启用封存（`--audit-seal --audit-seal-key-file`，仅限文件后端；`vanzik server` 默认关闭，`vanzik setup` 为全新安装启用）：HMAC 哈希链、锚定和 `vanzik audit verify`。没有密钥文件时该链只是普通的 SHA-256，只能发现简单粗糙的改动。
- [x] 多智能体会话关联
- [x] 仪表盘中的会话回放
- [x] OpenAI Agents SDK 适配器
- [x] SOC 2 / 合规报告生成
- [x] MCP 网关的 Streamable HTTP 上游

### 后续计划
- [ ] 仪表盘中的策略编辑器
- [ ] 用于编写策略的 VS Code 扩展

## 参与贡献

参见 [CONTRIBUTING.md](docs/zh-CN/CONTRIBUTING.md)。优先方向：更多智能体框架的适配器、新的作用域类型和匹配策略、仪表盘 UI、文档。

## 许可证

Apache 2.0，参见 [LICENSE](LICENSE)。

---

<p align="center">
  <strong>别再寄希望于智能体守规矩。做到心中有数。</strong>
</p>
