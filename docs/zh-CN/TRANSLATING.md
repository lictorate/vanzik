# Maintaining the Simplified Chinese documentation

For maintainers and translators. Vanzik's documentation exists in two languages: English, the source, and Simplified Chinese (`zh-CN`). Both live in this repository and ship in the same release.

**Review status.** The first translation (written against 2.1.1) and its review were done by an AI model. No native speaker or human translator has reviewed it. Security documents need that review most: see [Coverage](#coverage).

## Where things are

| English | Simplified Chinese |
|---|---|
| `README.md` | `README.zh-CN.md` |
| `docs/X.md` | `docs/zh-CN/X.md` |
| any other `path/X.md` | `docs/zh-CN/path/X.md` |

Images without text are shared. `docs/assets/architecture-*.zh-CN.svg` are generated from the English diagram by `scripts/architecture-dark.py`, which holds the translated labels.

`i18n.json` records, for each document, the git blob id of the English text the translation was last reviewed against. Nothing else is stored.

## Commands

| Command | What it does |
|---|---|
| `make i18n-status` | Lists every document as `current`, `outdated`, `not reviewed` or `missing` |
| `make i18n-check` | Fails on broken translations, warns about outdated ones. CI runs this |
| `make i18n-review DOC="docs/API.md docs/CLI.md"` | Records that these translations match the English as it is now |

Without `make`: `python scripts/i18n.py status`, `check`, `review FILE...`. Only Python and git are needed.

`check` **warns** about a missing or outdated translation and about a Markdown file that is on neither list in `scripts/i18n.py`. It **fails** on:

- a relative link or heading anchor that does not resolve, in either language
- a code block that is not byte-for-byte the English one (compared with the reviewed English when the translation is outdated)
- a Mermaid diagram with other nodes, edges, grouping or styling than the English one (labels are ignored)
- different headings, tables, links, inline code or version numbers in a translation that is supposed to be up to date
- a translation whose English file is gone, or a missing language selector
- `**bold**` that will not render because of the punctuation next to it

It cannot tell whether the Chinese says the same thing as the English. That is what the review is for.

## When the English changes

1. Edit the English and merge as usual. An outdated translation never blocks a merge or a release.
2. `make i18n-check` names the outdated files and the `git diff` command that shows what changed since the last review.
3. Update the Chinese file. Read the changed passages against the English, including warnings, negations and numbers.
4. `make i18n-review DOC=docs/X.md`, and commit `i18n.json` with the translation.

`review` is the only command that changes `i18n.json`, takes only files you name, and refuses a translation whose structure differs from the English. Run it when you have compared the two texts, not to silence a warning.

A new English document: create the Chinese file at the path in the table above, add the selector line under both titles, then review it. A renamed one: rename the Chinese file too. If a document should stay English, add it to `NOT_TRANSLATED` in `scripts/i18n.py` with the reason.

Before a release: `scripts/bump-version.sh` updates the version examples in both languages, and a change of version numbers alone does not make a translation outdated. Run `make i18n-status` and update what is outdated, security documents first. The website publishes both languages from the release tag.

## Writing rules

- Translate completely. Do not summarise, drop warnings or add explanations the English does not have. If the English looks wrong, fix the English first.
- Keep the strength of every claim: *can* 可以, *may* 可能, *must* 必须, *should* 应当 / 请, *by default* 默认, *only* 只有 / 仅, *never* 绝不.
- Do not change code blocks, commands, flags, configuration keys and values, environment variables, endpoints, file names, error messages, log lines or version numbers. Comments and prompts inside code blocks stay English too.
- UI labels, CLI output and the decisions `ALLOW`, `DENY` and `REQUIRE_APPROVAL` stay English, because the product shows them in English.
- In Mermaid diagrams translate labels, `accTitle` and `accDescr`; never ids, arrows or `classDef` lines.
- Links point to the Chinese copy of a document where there is one, with the anchor of the Chinese heading.
- Full-width punctuation in Chinese text; a space between Chinese and Latin words or numbers; one paragraph per line, since a line break inside Chinese text renders as a space.
- `**粗体：** 正文` needs the space after `**`. Without it, punctuation just inside the asterisks stops the bold.

## Glossary

Vanzik, Lictorate, product names and the acronyms MCP, SDK, API, CLI, HTTP, HTTPS, JSON, JSON-RPC, YAML, SQL, SSE, LLM, RBAC, TLS and URL stay as they are.

| English | 简体中文 | Note |
|---|---|---|
| AI agent, agent | AI 智能体，智能体 | not 代理, which is *proxy* |
| coding agent; sub-agent | 编程智能体；子智能体 | |
| tool call | 工具调用 | |
| policy; rule; scope | 策略；规则；作用域 | |
| enforcement; to gate | 策略执行；管控 | |
| enforcement point, the gate | 执行点 | |
| wire level | 线路层 | |
| decision; verdict | 决策；裁决 | |
| allow; deny | 允许 / 放行；拒绝 | |
| approval; approver; to approve | 审批；审批人；批准 | |
| to resolve (an approval) | 处理 | |
| fail-open; fail-closed | fail-open；fail-closed | kept in English: 故障时放行；故障时拒绝 |
| default deny | 默认拒绝 | |
| first match wins | 首个匹配项生效 | |
| MCP gateway; LLM API proxy | MCP 网关；LLM API 代理 | |
| reverse proxy | 反向代理 | |
| MCP host; host (machine) | MCP 宿主；主机 | |
| upstream; downstream | 上游；下游 | |
| hook | 钩子 | |
| dashboard | 仪表盘 | |
| audit log; audit trail; audit entry | 审计日志；审计追踪；审计条目 | |
| to seal; chain head; to anchor | 封存；链头；锚定 | |
| tamper-evident | 可察觉篡改 / 篡改可察觉 | not 防篡改, which means tamper-proof |
| redaction | 脱敏 | |
| rotation; to prune; archive | 轮转；清理；归档 | log files |
| replay | 重放 | 回放 for the dashboard's session replay |
| rate limit; bucket | 限流；限流桶 | |
| session cost | 会话成本 | |
| replica; reconcile; bounded overshoot | 副本；对账；有界超限 | |
| loopback | 回环地址 | |
| bearer token | Bearer 令牌 | |
| tenant; multi-tenant | 租户；多租户 | |
| prompt injection | 提示词注入 | |
| trust boundary; threat model | 信任边界；威胁模型 | |
| self-hosted | 自托管 | |
| opt-in | 需要主动接入 / 显式选择 | |
| advisory (not enforced); security advisory | 建议性；安全公告 | |
| synthetic refusal | 合成的拒绝回复 | |
| provider | 提供商 | LLM provider |
| operator | 运维人员 | |
| hot path; hot reload | 热路径；热重载 | |
| stateless | 无状态 | |
| breaking change; deprecation; additive-only | 破坏性更改；弃用；只增不改 | |
| best-effort | 尽力而为 | |
| one-shot | 一次性 | |

## Coverage

**Translated:** `README.md`, `SECURITY.md`, `SUPPORT.md`, every `docs/*.md`, every `examples/*.md` and both `plugins/*/README.md`. `make i18n-status` prints the list. Mermaid diagrams are translated inside their documents, the README diagram as a generated SVG.

**Shared, not copied:** the banner, the dashboard picture, and all code, configuration and example scripts.

**Not translated:**

| File | Why |
|---|---|
| `LICENSE`, `NOTICE` | Legal text; the original is the one that applies |
| `CODE_OF_CONDUCT.md` | The English text is the authoritative one |
| `CHANGELOG.md`, `docs/releases/` | Release history |
| `docs/archive/` | Retired documents |
| `.github/` | Contributor templates |
| `pkg/depaudit/advisories.md`, `pkg/report/testdata/` | Generated file and test data |

**Needs a human reviewer first**, because a wrong word there can mislead someone about their protection: `THREAT_MODEL.md`, `SECURITY.md`, `POLICY_REFERENCE.md`, `DEPLOYMENT.md`, `CODING_AGENTS.md`, `COMPLIANCE.md`, `LLM_API_PROXY.md`, `MCP_GATEWAY.md`, `APPROVAL_WORKFLOW.md` and the README.
