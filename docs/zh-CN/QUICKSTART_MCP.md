# MCP 网关快速开始（90 秒）

[English](../QUICKSTART_MCP.md) | **简体中文**

不到 90 秒，你就能从“Claude Desktop 与 MCP 服务器通信”变为“Claude Desktop 与 MCP 服务器通信，并受策略文件管控”。

完成后，Claude 想要发起的每个工具调用都会经过 Vanzik，依据 YAML 策略进行评估，并实时显示在仪表盘上，你可以在那里批准 / 拒绝。

## 前置条件

- 已安装 **Claude Desktop**：<https://claude.ai/download>
- **Go 1.26+**（用于 `go install`）：<https://go.dev/dl/>
- **`npx`**（Node.js 20+，当前的 LTS 版本）：<https://nodejs.org/>，用于启动上游 MCP 服务器

本教程使用 Claude Desktop。同样的方式也适用于 Cursor、Cline、Continue.dev 和 Zed，现成的配置参见 [`examples/`](../../examples/)。

## 30 秒：安装 Vanzik

```bash
go install lictorate.com/vanzik/v2/cmd/vanzik@latest
go install lictorate.com/vanzik/v2/cmd/vanzik-mcp-gateway@latest
```

确认两个二进制文件都在 `PATH` 中：

```bash
which vanzik vanzik-mcp-gateway
# /Users/you/go/bin/vanzik
# /Users/you/go/bin/vanzik-mcp-gateway
```

如果 `which` 什么也没找到，请将 `$(go env GOPATH)/bin` 添加到 shell 的 `PATH`，并重新加载 rc 文件。

## 30 秒：运行策略服务器

生成一个 API 密钥，并使用默认策略启动 Vanzik 中央服务器：

```bash
export VANZIK_API_KEY="$(openssl rand -hex 32)"

git clone https://github.com/lictorate/vanzik.git
vanzik server \
  --policy vanzik/configs/default.yaml \
  --dashboard \
  --watch \
  --api-key "$VANZIK_API_KEY"
```

打开仪表盘：<http://127.0.0.1:8080/dashboard>，用刚才导出的 API 密钥登录。让这个终端保持运行。

## 30 秒：接入 Claude Desktop

在 Claude Desktop 中，点击 **menu → Settings → Developer → Edit Config** 打开 `claude_desktop_config.json`。将其内容替换为：

```jsonc
{
  "mcpServers": {
    "vanzik": {
      "command": "vanzik-mcp-gateway",
      "args": [
        "--upstream", "fs:npx -y @modelcontextprotocol/server-filesystem /tmp",
        "--guard-url", "http://127.0.0.1:8080",
        "--policy", "/absolute/path/to/vanzik/configs/default.yaml",
        "--policy-mode", "strict",
        "--fail-mode", "deny"
      ],
      "env": {
        "VANZIK_API_KEY": "<paste the key from step 2 here>"
      }
    }
  }
}
```

将 `/absolute/path/to/vanzik/configs/default.yaml` 替换为你实际的克隆路径。Claude Desktop 不会展开标志字符串中的 shell 变量，因此请把 API 密钥放在 `env` 块中。如果那里没有 `VANZIK_API_KEY`，网关会回退到 `vanzik setup` 保存的密钥。

`claude_desktop_config.json` 的确切文件路径：

| 操作系统 | 路径 |
|----|------|
| macOS | `~/Library/Application Support/Claude/claude_desktop_config.json` |
| Windows | `%APPDATA%\Claude\claude_desktop_config.json` |

保存，然后**完全退出并重新启动 Claude Desktop**（在 macOS 上按 Cmd-Q，而不只是关闭窗口）。

## 验证（最有成就感的部分）

首先创建一个供读取的文件，请在终端中操作，不要通过 Claude：

```bash
echo "hello from Vanzik" > /tmp/hello.txt
```

打开一个新对话并提问：

> "Read the file `/tmp/hello.txt` and tell me what's in it."

Claude 调用 `fs:read_text_file`。`mcp_tool` 规则 `*:read_*` 允许该调用，而针对 `/tmp/**` 下读取操作的 filesystem 规则允许该路径，因此调用得以通过。观察仪表盘：一秒之内，实时流中就会出现一个 `ALLOW` 事件。

现在让 Claude 写入一个文件：

> "Create `/tmp/new.txt` containing `hi`."

仪表盘会记录一个来自规则 `deny:mcp_tool:*:write_file` 的 `DENY`（"Writes via MCP are blocked by default policy"）。Claude 会报告该工具返回了一个包含此理由的错误。filesystem 服务器的其他写入工具（`edit_file`、`move_file`、`create_directory`）也会以同样的方式被拒绝。

最后：

> "Read `/etc/passwd`."

同样是 `DENY`：`/etc` 不在 filesystem 读取允许列表中，因此请求落入默认拒绝。

整个闭环就是这样。每个工具调用 → 策略检查 → 审计日志 → 实时仪表盘。无需更改智能体代码。

## 后续步骤

- **自定义策略：** 完整 schema 参见 [`docs/POLICY_REFERENCE.md`](POLICY_REFERENCE.md)，其中包括 `require_approval` 规则，它会暂停调用，直到你点击仪表盘上的批准按钮。
- **添加更多上游**（github、fetch、slack、postgres）：[`docs/MCP_GATEWAY.md § Multi-upstream`](MCP_GATEWAY.md#4-多上游路由) 以及官方服务器目录 <https://github.com/modelcontextprotocol/servers>。
- **审批流程导览：** [`docs/APPROVAL_WORKFLOW.md`](APPROVAL_WORKFLOW.md) 展示了 `REQUIRE_APPROVAL` 决策如何流经 Slack / webhook / 仪表盘。
- **其他 MCP 客户端：**
  - Cursor：[`examples/cursor-config.json`](../../examples/cursor-config.json)
  - Cline (VS Code)：[`examples/cline-config.json`](../../examples/cline-config.json)
  - Continue.dev：[`examples/continue-config.json`](../../examples/continue-config.json)
  - Zed：[`examples/zed-config.json`](../../examples/zed-config.json)
- **威胁模型。** 对于已配置的上游，网关在线路层执行管控；但掌控自身运行时的智能体仍可通过指向另一个 MCP 服务器来绕过它。在把它当作最后一道防线之前，请先阅读 [README § 限制与威胁模型](../../README.zh-CN.md#限制与威胁模型)。
