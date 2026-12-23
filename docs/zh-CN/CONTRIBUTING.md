# 为 Vanzik 作贡献

[English](../CONTRIBUTING.md) | **简体中文**

感谢你有兴趣让 AI 智能体更加安全。以下是参与方式。

## 开发环境设置

```bash
git clone https://github.com/lictorate/vanzik.git
cd vanzik
go build ./...
go test -race ./...
```

完整的本地设置指南参见 [SETUP.md](SETUP.md)。

## 项目结构

```
cmd/vanzik/              CLI and policy server (serve, check, validate, status, ...)
cmd/vanzik-mcp-gateway/  MCP Gateway binary
cmd/vanzik-llm-proxy/    LLM API Proxy binary
cmd/internal/buildinfo/      Version and commit reporting shared by the three binaries
pkg/policy/                  Policy engine (YAML parsing, rule evaluation, per-agent overrides)
pkg/proxy/                   HTTP policy server + embedded dashboard
pkg/mcpgw/                   MCP Gateway (stdio bridge, upstream processes, dual-check)
pkg/llmproxy/                LLM API Proxy (OpenAI / Anthropic parsers, streaming rewrite)
pkg/internal/gateclient/     Shared /v1/check client used by both proxies
pkg/audit/                   Audit logging (JSON lines, rotation, async buffering)
pkg/store/                   Durable store (SQLite, PostgreSQL)
pkg/persist/                 Write-behind sync between in-memory state and the store
pkg/migrate/                 On-disk schema migrations
pkg/notify/                  Webhook/Slack/console notifications
pkg/ratelimit/               Token-bucket rate limiter
pkg/metrics/                 In-process metrics with Prometheus text output
pkg/depaudit/                Dependency safety auditor
pkg/deprecation/             Warnings for features scheduled for removal
plugins/python/              Python SDK + framework adapters (LangChain, CrewAI, browser-use, MCP, OpenAI Agents SDK)
plugins/typescript/          TypeScript SDK
configs/                     Policy files and examples
docs/                        Documentation
```

## 优先领域

1. **适配器**：增加对更多智能体框架以及更多编程智能体钩子的支持
2. **策略规则**：新的作用域类型、匹配策略和上下文条件
3. **仪表盘**：会话回放、策略编辑器、更丰富的分析
4. **文档**：教程、集成指南、示例策略

## 发布新版本

版本字符串出现在 16 个文件中（15 个 `bump-version.sh` 目标 + `package-lock.json`），如表所列。请在打标签之前使用版本提升脚本，绝不要手动编辑。

```bash
./scripts/bump-version.sh 1.2.0     # whatever the new version is
```

这会更新：

| 文件 | 字段 |
|------|-------|
| `cmd/vanzik/main.go` | `version = "..."` |
| `cmd/vanzik-mcp-gateway/main.go` | `version = "..."` |
| `cmd/vanzik-llm-proxy/main.go` | `version = "..."` |
| `plugins/python/pyproject.toml` | `[project]` 下的 `version = "..."` |
| `plugins/python/vanzik/__init__.py` | `__version__ = "..."` |
| `plugins/python/vanzik/adapters/mcp.py` | `SDK_VERSION = "..."` |
| `plugins/typescript/package.json` | `"version": "..."` |
| `plugins/typescript/package-lock.json` | 顶层 + 根软件包的 `"version"`（已提交；CI 使用 `npm ci` 安装） |
| `Makefile` | `VERSION=...` |
| `docs/SETUP.md` | `/health` curl 示例 |
| `docs/API.md` | `/health` 和 `/v1/health` 响应示例 |
| `docs/MCP_GATEWAY.md` | `initialize` 示例中的 `serverInfo` 版本 |
| `docs/PROXY_ARCHITECTURE.md` | `/health` 响应示例 |
| `docs/POLICY_REFERENCE.md` | 自我标注 `as of **vX.Y.Z**` |
| `docs/DEPLOYMENT.md` | Compose 和 Kubernetes 示例的镜像标签 |
| `docs/CLI.md` | `vanzik version` 示例输出 |

`docs/zh-CN/` 中这些文档的中文副本会随之更新。随后，该脚本会检查是否有文件在其规范位置仍带有旧版本，如果有则以非零状态退出。它不会触及 `CHANGELOG.md`、`docs/releases/` 或 `SECURITY.md`，因此在提交版本提升之前，还请：

- 将该版本的章节添加到 `CHANGELOG.md`，并编写 `docs/releases/vX.Y.Z.md`。
- 在**次版本或主版本**提升时，更新 `SECURITY.md` 中的受支持版本表和 “currently X.Y.x” 一行，它们只支持最新的次版本系列。

然后提交、打标签并推送。发布工作流在你**发布 GitHub Release** 时触发（而不是仅推送标签时）：

```bash
git add -p
git commit -m "release: v1.2.0"
git tag v1.2.0
git push && git push --tags

# Then: GitHub UI → Releases → Draft a new release → Tag: v1.2.0 → Publish
# That fires .github/workflows/publish-pypi.yml (uploads vanzik==1.2.0)
# and .github/workflows/publish-npm.yml (stages @lictorate/vanzik@1.2.0;
# approve it on npmjs.com to make it public, see below).
```

发布还会触发 `release-assets.yml`，它会构建归档、安装程序和容器镜像并将其附加到该版本，大约需要三分钟。在它完成之前，`…/releases/latest/download/install.sh` 已经指向新版本，但会返回 404。它成功之后，`installer-smoke.yml` 会在 Linux、macOS 和 Windows 上运行已发布的单行安装命令以及容器镜像；请在宣布该版本之前确认其状态为绿色。

`docs/` 中的文档也会从发布标签作为页面发布在 [vanzik.lictorate.com/docs](https://vanzik.lictorate.com/docs)。版本发布之后，请在网站的仓库中重新同步它们（`npm run docs:sync -- <path-to-this-repo> vX.Y.Z`）。`docs/` 中的新文件还需要在网站的 `src/lib/docs.ts` 中占有一个位置，否则网站的构建会失败。

发布工作流只在 `release: [published]` 事件或通过手动 `workflow_dispatch` 触发。仅推送标签**不会**触发它们：在起草并发布该版本之前，PyPI 和 npm 会保留先前的版本。

`publish-npm.yml` 使用 npm 可信发布，因此没有需要存储或轮换的 npm 令牌。在 npmjs.com 上，`@lictorate/vanzik` 的可信发布者指定了仓库 `lictorate/vanzik` 和工作流文件 `publish-npm.yml`。如果你重命名该工作流文件，也请更新该设置，否则发布会失败。当发布标签与 `plugins/typescript/package.json` 的版本不匹配时，该工作流会拒绝发布；对于已在 npm 上的版本，则会跳过。每个版本都带有将其关联到工作流运行的来源证明。

**npm 发布需要维护者的批准。** 可信发布者仅限暂存，因此该工作流运行 `npm stage publish`：该版本会在 npm 的暂存区中等待，npm 会对其进行恶意软件扫描，并且只有在维护者通过 2FA 批准之后才可安装，方式是在 npmjs.com 上软件包页面的 **Staged Packages** 选项卡 → **Approve**，或使用 `npm stage approve <stage-id>`。遭到入侵的工作流运行可以暂存某个版本，但绝不能使其公开。已暂存的版本无法再次暂存，因此请批准或拒绝它，而不是重新运行该工作流。

### 如何确定版本号

版本格式：`MAJOR.MINOR.PATCH` → `0.0.0`

- **MAJOR** → 破坏性更改（某些内容不再与旧版本兼容）
- **MINOR** → 新功能（向后兼容）
- **PATCH** → 缺陷修复或小幅改进

> 如果版本以 `0` 开头（例如 `0.4.1`），则该项目仍在开发中，可能随时更改。

> **PyPI 说明：** 绝不要重复使用版本号。即使在删除之后，PyPI 也会永久拒绝重复上传。请始终在发布之前提升版本。

## 运行完整的测试套件

在提交 PR 之前，请使用 `test-all` 脚本一次性运行全部四个测试套件：

```bash
make test-all
# or
./scripts/test-all.sh
```

它按顺序运行：

| 套件 | 作用 |
|-------|--------------|
| `go` | `go test -race -coverprofile=coverage.out ./...` |
| `policy` | 构建二进制文件，对 `configs/default.yaml` 和 `configs/examples/` 中的每个 YAML 运行 `vanzik validate --strict`（`configs/` 中的智能体配置块只能在策略内加载），然后运行 `vanzik test configs/tests`；任何无效文件或失败用例都会使该套件失败 |
| `python` | `plugins/python` 中的 `pip install -e ".[dev,langchain,crewai,mcp,openai-agents]"`（CI 安装的可选依赖）+ `pytest -v --cov=vanzik` |
| `ts` | `plugins/typescript` 中的 `npm install` + `npm run build` + `npm test` |

该脚本**不会**在首次失败时停止：每个套件都会运行，使你一次就能看到全貌。缺少工具链（没有 `python`、没有 `npm`）的套件会报告为 `SKIP` 而不是 `FAIL`，因此只贡献 Go 代码的人不会因环境不完整而受影响。如果没有套件失败，该脚本以 0 退出；如果有任何套件失败，则以 1 退出。

有用的标志：

- `--skip-go` / `--skip-policy` / `--skip-python` / `--skip-ts`：缩小运行范围
- `--no-race`：去掉 Go 竞态检测器，以更快地运行 Go 套件
- `-h`、`--help`：完整用法

跨平台：可在 Windows 上的 Git Bash、macOS 和 Linux 下运行。该脚本会根据操作系统自动检测 `vanzik.exe` 或 `vanzik`。

## 测试指标

`/metrics` 端点公开与 Prometheus 兼容的计数器和直方图。在处理热路径（`handleCheck`、策略引擎、审计日志记录器）时，请验证你的更改不会使延迟退化：

```bash
# 1. Start the server
vanzik server --policy configs/default.yaml --port 8080

# 2. Send a few test checks
curl -s -X POST http://localhost:8080/v1/check \
  -H "Content-Type: application/json" \
  -d '{"scope":"shell","command":"ls -la","agent_id":"test"}'

# 3. Inspect per-phase timing headers on a single request
curl -si -X POST http://localhost:8080/v1/check \
  -H "Content-Type: application/json" \
  -d '{"scope":"shell","command":"ls -la","agent_id":"test"}' \
  | grep -i x-vanzik
# X-Vanzik-Policy-Ms: 0.143
# X-Vanzik-Audit-Ms:  0.891
# X-Vanzik-Total-Ms:  1.034

# 4. Scrape all metrics (counters + histograms)
curl -s http://localhost:8080/metrics
```

贡献代码时需要关注的关键指标：

| 指标 | 度量内容 |
|--------|-----------------|
| `vanzik_policy_eval_duration_ms` | 在 `Engine.Check` 中的耗时：策略规则匹配 |
| `vanzik_audit_write_duration_ms` | 在 `Logger.Log` 中的耗时：磁盘 I/O |
| `vanzik_request_duration_ms` | 端到端的 `/v1/check` 延迟 |
| `vanzik_denied_total` | 累计拒绝数（用于策略测试的合理性检查） |
| `vanzik_pending_approvals` | 当前审批队列深度 |

直方图桶从 0.05 ms 到 10,000 ms，外加 `+Inf`。SLO 目标为 p99 `request_duration_ms` 低于 5 ms；2.1.0 验证运行在 Apple M4 上通过回环地址以 1k RPS 测得完整路径的 p99 为 1.2 ms（参见 [`SLO.md`](SLO.md)）。

## 延迟预算

Vanzik 位于每个工具调用之前，因此执行热路径有硬性预算：`/v1/check` 决策的 **p99 < 3 ms**。热路径为：

- `pkg/proxy`：`handleCheck`
- `pkg/policy`：`Engine.Check` 和规则匹配器
- `pkg/ratelimit`：`Allow`
- `pkg/llmproxy`：逐字节读取 / 转发路径上的流式传输、转发和解析器代码
- `pkg/internal/gateclient`：两个代理都使用的 `/v1/check` 客户端

在该路径上，不要添加同步数据库调用、阻塞 I/O 或新的逐请求内存分配。这正是持久化、多节点对账以及（默认情况下）审计写入在后台运行的原因。

CI 在 `latency-gate` 作业中强制执行该预算，该作业在没有 `-race` 的情况下运行，因为竞态检测器会使计时失真。在提交热路径更改之前，请在本地运行相同的关卡：

```bash
go test ./pkg/policy/ -run TestEngineCheck_P99LatencyGate -v -count=1
go test ./pkg/persist/ -run TestIntegration_HotPathLatencyWithPersistence -v -count=1
VANZIK_SOAK_P99_GATE=1 go test ./pkg/persist/ -run TestIntegration_ConcurrentHotPathLatencyWithPersistence -v -count=1
make bench   # compare allocations per op before and after your change
```

## Pull Request 流程

- Fork 本仓库，创建功能分支
- 为新功能编写测试
- 提交之前运行 `make test-all`（或运行 `go test -race ./...` 进行仅限 Go 的快速检查）
- 保持 PR 聚焦：每个 PR 只包含一项功能或修复
- 如果行为发生变化，请更新文档

## 代码风格

- 遵循标准的 Go 惯例（`gofmt`、`go vet`）
- 保持包小而聚焦
- 优先采用显式错误处理，而不是 panic
- 尽可能编写表驱动测试

## 图表

`docs/` 和 `examples/` 中的图表是 Markdown 内的 Mermaid 代码块。GitHub 会渲染它们，网站也会在同步时渲染相同的代码块，因此没有第二份副本需要更新。更改图表或代码中的任何一方时，请将两者相互核对。

- **ID：** 简短的小写英文单词（`gateway`、`server`），同一组件在每个图表中都相同，并始终带有单独的、加引号的标签。这样，翻译图表时只需更改标签。
- **标签：** 几个词即可。解释应写在图表旁边的正文中。请为每个图表提供 `accTitle` 和 `accDescr`。
- **颜色：** 从现有图表复制 `classDef` 行，并且不设置主题，使其在浅色和深色模式下都保持可读。`vanzik` 表示 Vanzik 自身的组件，`neutral` 表示其他一切，而 `allow` / `deny` / `hold` 表示决策。始终同时以文字写出决策。
- **语法：** 只使用流程图、时序图和状态图。GitHub 的 Mermaid 版本早于最新发布版本。

要在本地渲染某个文件中的每个图表（需要 Node；只写入输出文件夹）：首次运行会下载浏览器；如需改用已安装的 Chrome 或 Edge，请设置 `PUPPETEER_SKIP_DOWNLOAD=1` 和 `PUPPETEER_EXECUTABLE_PATH`：

```bash
mkdir -p /tmp/diagrams
npx -y @mermaid-js/mermaid-cli -i docs/MCP_GATEWAY.md -o /tmp/diagrams/MCP_GATEWAY.md
```

README 的图表是 SVG，因为 pkg.go.dev 也会显示 README，而它不渲染 Mermaid。请手动编辑 `docs/assets/architecture-light.svg`，然后生成深色版本和中文版本（翻译后的标签位于该脚本中）；`--check` 会报告过时的版本：

```bash
python scripts/architecture-dark.py
```

## 翻译

文档同时提供简体中文版，位于 `README.zh-CN.md` 和 `docs/zh-CN/`。英文为源文本：你可以只更改英文而不触及译文，过时的译文绝不会阻止合并。`make i18n-check` 会列出过时的内容，并在链接损坏、代码示例被更改以及图表不再匹配时失败。更新译文的方法、术语表和涵盖范围：[`zh-CN/TRANSLATING.md`](TRANSLATING.md)。

## 策略贡献

我们欢迎社区在 `configs/examples/` 中贡献策略模板。请附上对使用场景以及该策略所防范内容的清晰说明。

## 报告安全问题

如果你在 Vanzik 中发现安全漏洞，请发送电子邮件至 hello@lictorate.com，而不要提交公开 issue。我们认真对待安全问题：这正是我们所做的事情。
