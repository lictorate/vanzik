# 编程智能体

[English](../CODING_AGENTS.md) | **简体中文**

Vanzik 在四种编程智能体的工具调用（shell 命令、文件读取和编辑、网页抓取、MCP 工具）运行之前，依据你的策略对其进行检查：**Claude Code**、**Cursor**、**Gemini CLI** 和 **Codex CLI**。它借助的是各智能体自身的钩子：智能体在每次此类调用之前运行 `vanzik hook <agent>`，由该钩子询问正在运行的 Vanzik 服务器。

| 智能体 | 钩子 | setup 编辑的设置文件 | 检查时使用的智能体身份 | 审计 transport |
|---|---|---|---|---|
| Claude Code | `vanzik hook claude-code`（[PreToolUse](https://code.claude.com/docs/en/hooks)） | `~/.claude/settings.json`（或 `$CLAUDE_CONFIG_DIR/settings.json`） | `claude-code` | `claude_code` |
| Cursor | `vanzik hook cursor`（[hooks](https://cursor.com/docs/hooks)） | `~/.cursor/hooks.json`（或 `$CURSOR_CONFIG_DIR/hooks.json`） | `cursor` | `cursor` |
| Gemini CLI | `vanzik hook gemini-cli`（[BeforeTool](https://geminicli.com/docs/hooks/reference/)） | `~/.gemini/settings.json`（或 `$GEMINI_CLI_HOME/.gemini/settings.json`） | `gemini-cli` | `gemini_cli` |
| Codex CLI | `vanzik hook codex`（[PreToolUse](https://learn.chatgpt.com/docs/hooks)） | `~/.codex/hooks.json`（或 `$CODEX_HOME/hooks.json`） | `codex` | `codex_cli` |

每次检查都会连同智能体的 ID、会话 ID 和 transport 一起进入审计日志和仪表盘。

## 连接智能体

```bash
vanzik setup
```

选择 **Connect Claude Code**（或 Cursor、Gemini CLI、Codex CLI）。当智能体看起来已安装时（其设置目录存在，或其命令在你的 `PATH` 中），该菜单项就会显示。setup 会询问两件事：

1. **如果你的策略没有针对该智能体的规则**：是否添加（参见[策略](#策略)）。
2. **如果 Vanzik 没有运行**：阻止调用（新建连接会预先选中），或放行调用并给出警告。参见 [fail-open 或 fail-closed](#fail-open-或-fail-closed)。

随后，它会将 Vanzik 的条目添加到该智能体的用户级设置中，从而覆盖每个项目，并将旧文件保留为 `<file>.vanzik-backup`。文件中的其他内容保持不变。智能体的新会话会读取该设置。同一菜单中的 **Disconnect** 会移除该条目，而卸载 Vanzik 会移除每个智能体的条目。

**Codex CLI** 只有在你信任新增或更改过的钩子之后才会运行它：连接之后（或更改故障模式之后），请在 Codex 中输入 `/hooks` 并信任 Vanzik 的钩子。在此之前，Codex 会跳过它，并在启动时给出警告。

## 会发生什么

| Vanzik 的答复 | 智能体的行为 |
|---|---|
| **ALLOW** | 继续执行。Claude Code、Gemini CLI 和 Codex 不会收到任何答复，因此它们自身的权限规则和确认提示仍然适用：Vanzik 只会收回权限。Cursor 要求每个权限钩子都给出答复，因此它会得到 `{"permission":"allow"}`；Cursor 的文档没有说明这是否会跳过 Cursor 自身的审批提示。 |
| **DENY** | 阻止该调用。智能体会看到原因，例如 *Vanzik blocked this: Keys and cloud credentials are off-limits to Claude Code (rule deny:filesystem:read)*。 |
| **REQUIRE_APPROVAL** | 最多等待 5 分钟，由他人批准：在仪表盘中（`http://127.0.0.1:8080/dashboard`）、使用 `vanzik approve <id>`，或通过你在策略中配置的通知器。获得批准后，调用会运行并在审计中记录为已批准；被拒绝或无人答复时，调用会被阻止，并告知智能体原因。 |
| *无应答*（服务器未运行、钩子无法读取输入、审批待处理期间 API 密钥错误） | fail-open（钩子的默认行为）：调用继续执行，并给出未经检查的警告。fail-closed：调用被阻止。 |

调用等待审批期间，智能体会显示钩子正在运行；请保持仪表盘打开，或配置通知器。setup 为钩子设置 330 秒（对于以毫秒计的 Gemini CLI 为 330000 ms），长于 5 分钟的等待时间：钩子超时时，智能体会放行调用，因此要让钩子总是先给出答复。

当一次调用对应多项检查时（例如涉及三个文件的 Codex 补丁、Gemini 的 `read_many_files`），会逐项检查，并以最严格的裁决为准：只要有一个文件被拒绝，整个补丁都会被阻止。

## fail-open 或 fail-closed

没有 `--fail-closed` 时（这是钩子命令自身的默认行为，也是你选择 **Let calls through with a warning** 时 setup 写入的内容），无法获得裁决的钩子会放行调用并给出警告，因此服务器停止时智能体仍能继续工作。如果钩子命令带有 `--fail-closed`（setup 为新建连接预先选中，并在你选择 **Block them** 时写入），此类调用则会被阻止，并附带原因和规则 `deny:hook:fail_closed`：

```
Vanzik blocked this Bash call because it couldn't check it: can't reach it at http://localhost:8080 (connection refused). Start the server with 'vanzik setup', then ask Claude to try again. (rule deny:hook:fail_closed)
```

这涵盖以下情况：服务器停机或应答缓慢、API 密钥被拒绝（只有需要审批的调用才会遇到：`/v1/check` 本身不需要密钥，但等待审批需要）、审批无法完成，以及钩子无法读取输入。对于 Cursor，setup 还会设置 Cursor 自身的 `failClosed: true`，因此钩子崩溃或超时也会阻止调用。对于其他智能体，无论该标志如何设置，钩子本身崩溃或超时时它们都会放行调用。

如果未经检查的调用比停滞的智能体更糟糕，请选择 fail-closed。要切换模式，请重新连接该智能体并选择另一个答案（对于 Codex，还要在 `/hooks` 下信任更改后的钩子）。

## 检查哪些内容

### Claude Code

| Claude Code 工具 | 检查方式 |
|---|---|
| `Bash`、`PowerShell` | `shell`：命令 |
| `Write`、`Edit`、`MultiEdit`、`NotebookEdit` | `filesystem`，操作 `write`：文件 |
| `Read` | `filesystem`，操作 `read`：文件 |
| `WebFetch` | `network`：URL 的主机 |
| `mcp__<server>__<tool>` | `mcp_tool`：`<server>:<tool>`，即 [MCP 网关](MCP_GATEWAY.md)使用的形式，因此适用相同的规则 |

其他工具（子智能体、待办列表、搜索）不会发送给 Vanzik。

### Cursor

setup 会为四个 Cursor 事件注册钩子，因为 Cursor 记录了各个按类型划分的事件的输入，但没有记录 `preToolUse` 对文件工具的输入：

| Cursor 事件 | 检查方式 |
|---|---|
| `beforeShellExecution` | `shell`：命令 |
| `beforeMCPExecution` | `mcp_tool`：`<server>:<tool>`，服务器名称取自 `mcp.json` |
| `beforeReadFile` | `filesystem`，操作 `read`：文件 |
| `preToolUse`，匹配器 `Write` | `filesystem`，操作 `write`：`tool_input.file_path` |

Cursor 通过其 `Delete` 工具执行的删除不会被检查（其输入没有文档说明）；通过 shell 执行的删除会被检查。Cursor 没有在网页抓取之前触发的钩子。

### Gemini CLI

| Gemini CLI 工具 | 检查方式 |
|---|---|
| `run_shell_command` | `shell`：命令 |
| `write_file`、`replace` | `filesystem`，操作 `write`：文件 |
| `read_file` | `filesystem`，操作 `read`：文件 |
| `read_many_files` | `filesystem`，操作 `read`：每个 `include` 条目（路径或 glob） |
| `web_fetch` | `network`：Gemini CLI 直接抓取时检查 `url` 参数，以及提示词中每个包含 `://` 的词，与 Gemini CLI 的读取方式一致。主机按照 Gemini 的 URL 解析器的方式读取，因此大写的 scheme、`@` 之前的用户名，或写成 `0xa9fea9fe` 的 IP 都无法隐藏其实际访问的主机。如果 `web_fetch` 中没有钩子能读取的 URL，则得不到裁决：调用继续执行并给出警告，或者在使用 `--fail-closed` 时被阻止。 |
| `mcp_<server>_<tool>` | `mcp_tool`：`<server>:<tool>`，当 Gemini CLI 发送 `mcp_context` 时，名称取自其中 |

`google_web_search` 和其他工具不会发送给 Vanzik。

### Codex CLI

| Codex 工具 | 检查方式 |
|---|---|
| `Bash`（shell 命令和 unified exec） | `shell`：命令。以参数列表形式给出的命令，会按照 shell 读回后得到相同参数的命令行来检查，并在需要时为各参数加引号。`["apply_patch", "<patch>"]`（或 `applypatch`，Codex 对它的另一个称呼）的检查方式与 `apply_patch` 相同；只有裸名称才算数，因此 `["./apply_patch", …]` 是一条 shell 命令。携带补丁的命令（`*** Begin Patch`，例如 `apply_patch <<'EOF' …`）还会像 `apply_patch` 一样检查，每个文件一次写入。 |
| `apply_patch` | `filesystem`，操作 `write`：补丁添加、更新、删除或移动到的每个文件 |
| `mcp__<server>__<tool>` | `mcp_tool`：`<server>:<tool>` |

网页搜索等托管工具不经过 Codex 的钩子。

## 策略

编程智能体在你的真实项目上工作，因此入门策略的沙箱规则（文件仅限 `./workspace` 之下、一份简短的命令列表）会阻止它的大部分工作。所以，入门策略的末尾包含针对智能体 `claude-code` 的规则，仅为 Claude Code 替换那些沙箱规则；在你连接其他智能体时，setup 会为它们提供同样的规则：

- **文件：** 可在任何位置读写，但密钥和云凭证（`.ssh`、`.aws`、`.gnupg`：拒绝）以及系统目录（`/etc`、`/usr`、`C:/Windows`：禁止写入）除外。`.env` 文件需要审批。
- **Shell：** 任何命令，但 fork 炸弹和裸磁盘写入除外（拒绝）；`sudo`、`rm -rf`、`git push --force`、`git reset --hard`、`git clean`、`curl … | sh` 和 `Remove-Item -Recurse` 需要审批。链式命令会逐段检查，因此 `git status && rm -rf /` 也需要审批。`bash -c`、`eval` 的脚本或传给 shell 的 here-string，以及 `env`、`timeout`、`sudo` 或 `npm exec` 等包装命令背后的命令，也同样如此（参见[复合 shell 命令](POLICY_REFERENCE.md#复合-shell-命令)）。Vanzik 无法读取的 `bash -c` 脚本（算术运算、heredoc、`case`）需要审批，而不是被阻止。
- **Web：** 除云元数据端点之外的任何站点。
- **Vanzik 自身：** 以下操作会被拒绝：通过 shell 调用服务器位于 `localhost`、`127.0.0.1` 或 `[::1]` 上的 approve、deny 和 audit 端点；`vanzik approve` 和 `vanzik deny`；读取或写入 Vanzik 的配置目录（`~/.config/vanzik`、`%APPDATA%\vanzik`：API 密钥和策略）；停止 Vanzik 的命令（指名 `vanzik` 的 `pkill`、`killall`、`kill` 或 `taskkill`；带有 stop、kill、disable、mask、unload、remove 或 bootout 动词的 `launchctl` 或 `systemctl`）；以及写入各智能体的钩子设置（`~/.claude/settings.json`、`~/.cursor/hooks.json`、`~/.gemini/settings.json`、`~/.codex/hooks.json`；项目自身的 `.claude/settings.json` 也会匹配）。`kill 1234`、`pkill node` 和 `systemctl status vanzik` 仍然允许。这些都是对命令文本和路径的 glob 匹配，因此它们能阻止智能体首先会尝试的直白形式，但无法阻止蓄意绕过：通过其他主机名、脚本或变量访问服务器就能避开端点规则。对于钩子设置，文件工具和 shell 重定向在覆盖范围内，但 `cp` 或编辑器不在其中；通过 `XDG_CONFIG_HOME`（Vanzik 的配置）或 `CLAUDE_CONFIG_DIR`、`CURSOR_CONFIG_DIR`、`GEMINI_CLI_HOME`、`CODEX_HOME`（各智能体的目录）移动过的目录也不在其中。请同时借助操作系统（独立用户、沙箱），让智能体无法触及 API 密钥和配置目录。
- **MCP 工具和浏览器：** 适用策略的常规规则。

每个配置块都使用 `override_mode: replace`，因此基础的拒绝和审批列表不会叠加生效（否则 `python -m pytest` 之类的日常命令也会需要审批）。它就是普通的策略 YAML，可以像编辑其他规则一样编辑；保存后服务器会重新加载该文件。这些配置块是 [`configs/claude-code.yaml`](../../configs/claude-code.yaml)、[`configs/cursor.yaml`](../../configs/cursor.yaml)、[`configs/gemini-cli.yaml`](../../configs/gemini-cli.yaml) 和 [`configs/codex.yaml`](../../configs/codex.yaml)；按智能体划分的规则在 [`POLICY_REFERENCE.md`](POLICY_REFERENCE.md#按智能体覆盖) 中说明。

要检查你的策略会如何处理某个智能体的工具调用，请编写测试用例，按智能体发送的形式给出调用（`hook: codex` 和 `input: {tool_name: apply_patch, ...}`），然后运行 `vanzik test`：参见[测试编程智能体的工具调用](POLICY_REFERENCE.md#测试编程智能体的工具调用)。上述配置块的测试用例位于 [`configs/tests/`](../../configs/tests/)。

当策略中没有你所连接的智能体的配置块时，setup 会提议将其作为文本添加到策略的 `agents:` 部分之下（或在末尾新建该部分），并将旧文件保留为 `.vanzik-backup`。如果结果无法加载，或会更改策略中的其他任何内容（例如你的 `agents:` 条目使用了不同的缩进），则该文件保持原样：请自行将 `configs/` 中的配置块复制到 `agents:` 之下。

## 不使用 setup

如果你更愿意手动添加，以下就是 setup 写入的条目。请使用 `vanzik` 的完整路径；如需 fail-closed，请在智能体名称之后添加 ` --fail-closed`。

Claude Code，位于 `~/.claude/settings.json`：

```json
{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash|PowerShell|Write|Edit|MultiEdit|NotebookEdit|Read|WebFetch|mcp__.*",
        "hooks": [
          { "type": "command", "command": "\"/home/you/.local/bin/vanzik\" hook claude-code", "timeout": 330 }
        ]
      }
    ]
  }
}
```

Cursor，位于 `~/.cursor/hooks.json`（如需 fail-closed，请在每个条目上设置 `"failClosed": true`）：

```json
{
  "version": 1,
  "hooks": {
    "beforeShellExecution": [{ "command": "\"/home/you/.local/bin/vanzik\" hook cursor", "timeout": 330 }],
    "beforeMCPExecution": [{ "command": "\"/home/you/.local/bin/vanzik\" hook cursor", "timeout": 330 }],
    "beforeReadFile": [{ "command": "\"/home/you/.local/bin/vanzik\" hook cursor", "timeout": 330 }],
    "preToolUse": [{ "command": "\"/home/you/.local/bin/vanzik\" hook cursor", "timeout": 330, "matcher": "Write" }]
  }
}
```

Gemini CLI，位于 `~/.gemini/settings.json`（超时以毫秒为单位；在 Windows 上，Gemini CLI 使用 PowerShell 运行钩子，因此命令要以 `& ` 开头）：

```json
{
  "hooks": {
    "BeforeTool": [
      {
        "matcher": "^(run_shell_command|write_file|replace|read_file|read_many_files|web_fetch|mcp_.*)$",
        "hooks": [
          { "type": "command", "command": "\"/home/you/.local/bin/vanzik\" hook gemini-cli", "name": "vanzik", "timeout": 330000, "description": "Checks tool calls against your Vanzik policy" }
        ]
      }
    ]
  }
}
```

Codex CLI，位于 `~/.codex/hooks.json`（然后在 `/hooks` 下信任它）：

```json
{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash|apply_patch|mcp__.*",
        "hooks": [
          { "type": "command", "command": "\"/home/you/.local/bin/vanzik\" hook codex", "timeout": 330, "statusMessage": "Checking with Vanzik" }
        ]
      }
    ]
  }
}
```

钩子查找服务器的顺序是：`VANZIK_URL`，否则使用 `vanzik setup` 运行的服务器，再否则使用 `http://localhost:8080`；查找 API 密钥的顺序是：`VANZIK_API_KEY`，否则使用 setup 保存的密钥。

## 须知事项

- **MCP 工具只按名称检查**，与网关的 `fast` 模式相同：策略看到的是 `github:create_issue`，而不是它的参数。
- **网页搜索不会被检查**：它们携带的是查询，而不是站点。
- **Gemini CLI 的设置可能包含注释**；setup 只编辑纯 JSON。如果文件中有注释，setup 会保持原样并告知你：请手动添加条目。如果 Vanzik 的钩子已经位于带注释的文件中，*Disconnect* 和卸载会停下来并要求你手动移除该条目，而不是删除钩子所运行的程序。
- **setup 只改动自己的条目。** 只有当条目的命令与 setup 写入的内容完全一致时（`"<path to vanzik>" hook <agent>`，可带 `--fail-closed`），才会被视为 Vanzik 的条目。你自己的钩子会保留，即使其名称中提到 Vanzik。
- **被阻止的调用不会留下待处理的审批。** 当补丁中的一个文件被拒绝时，其他文件发起的审批请求会被撤回（拒绝），因此不会有人被要求批准一个无法运行的调用。每个文件仍会被检查和审计。
- **Cursor 也会运行 Claude Code 的钩子。** 当 *Include Third-Party Plugins, Skills, and Other Configs* 开启时（Cursor 的默认设置），Cursor 也会加载 `~/.claude/settings.json` 中的钩子，因此在连接了 Claude Code 的情况下，`vanzik hook claude-code` 也可能针对 Cursor 的调用运行，并将其审计为智能体 `claude-code`。要让 Cursor 的调用归于它自己的智能体身份和规则，请连接 Cursor 并关闭该设置（Cursor Settings → Agents → Third-Party Imports）。参见 [Cursor 的第三方钩子](https://cursor.com/docs/reference/third-party-hooks)。
- **钩子是护栏，不是沙箱。** 哪些调用会经过钩子由各智能体决定；Codex 的文档也是这样说的。智能体以其他方式运行的命令不会被看到。
- **LLM API 代理**同样认识 Claude Code 的工具名称，前提是你改用 `ANTHROPIC_BASE_URL` 将 Claude Code 的流量经由它转发：参见 [`LLM_API_PROXY.md`](LLM_API_PROXY.md)。钩子是更简单的途径：智能体与其模型之间没有任何中间环节。
