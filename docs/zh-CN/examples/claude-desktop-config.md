# Claude Desktop：Vanzik MCP 网关

[English](../../../examples/claude-desktop-config.md) | **简体中文**

可直接使用的 `claude_desktop_config.json`，它让 Claude Desktop 的 MCP 工具调用经过 `vanzik-mcp-gateway`，后者会先根据你的 Vanzik 策略管控每个工具调用，然后再转发到真实的下游 MCP 服务器。

> 来源：<https://modelcontextprotocol.io/quickstart/user>（验证于 2026-05-05）。Claude Desktop 的配置格式是稳定的；请在部署时对照当前文档进行核实。

## 配置文件路径

| 操作系统 | 路径 |
|----|------|
| macOS | `~/Library/Application Support/Claude/claude_desktop_config.json` |
| Windows | `%APPDATA%\Claude\claude_desktop_config.json` |
| Linux | Claude Desktop 目前未提供官方支持 |

打开该文件的最快方式是应用内的 **Settings → Developer → Edit Config** 按钮：如果文件不存在，Claude Desktop 会创建它，并在你的默认编辑器中打开。

## 此配置的作用

```mermaid
flowchart TB
    accTitle: Claude Desktop 通过 MCP 网关
    accDescr: Claude Desktop 通过 stdio 与网关通信。网关就每个工具调用向 Vanzik 服务器请求检查，并转发获准的调用。
    host["Claude Desktop"]
    gateway["vanzik-mcp-gateway"]
    server["Vanzik 服务器<br/>127.0.0.1:8080"]
    tools["MCP 服务器<br/>fs、fetch、github"]
    host <-->|"stdio"| gateway
    gateway <-->|"检查，决策"| server
    gateway <-->|"获准的调用"| tools

    classDef neutral fill:#6b74821a,stroke:#6b7482
    classDef vanzik fill:#b4453f26,stroke:#b4453f,stroke-width:2px
    class host,tools neutral
    class gateway,server vanzik
```

网关按上游为工具添加命名空间：Claude 看到的是 `fs:read_text_file`、`fetch:fetch`、`github:list_issues` 等。审计日志中会出现相同的名称，因此每个决策都不会产生歧义。

## 设置（5 个步骤）

请为你要保留的上游安装启动器（`npx`、`uvx`、`docker`）；参见[下游服务器](README.md#下游服务器)。

1. **安装二进制文件**（Go 1.26+）：

   ```bash
   go install lictorate.com/vanzik/v2/cmd/vanzik@latest
   go install lictorate.com/vanzik/v2/cmd/vanzik-mcp-gateway@latest
   ```

   确认两者都位于 `PATH` 中：

   ```bash
   which vanzik vanzik-mcp-gateway
   ```

   Claude Desktop 将网关作为子进程启动，并从启动该应用的父 shell 继承其 `PATH`；如果 `which` 失败，请将 JSON 中的 `"command": "vanzik-mcp-gateway"` 替换为该二进制文件的绝对路径。

2. **选择策略。** 该配置将 `--policy` 指向 `/etc/vanzik/default.yaml`；对于用户级安装或 `go install` 设置，参见[策略文件](README.md#策略文件)。

3. **生成 API 密钥**，并将其放入 JSON 的 `env` 块（参见下文“API 密钥处理”）：

   ```bash
   export VANZIK_API_KEY="$(openssl rand -hex 32)"
   ```

4. **启动 Vanzik 中央服务器：**

   ```bash
   vanzik server \
     --policy /etc/vanzik/default.yaml \
     --dashboard \
     --watch \
     --api-key "$VANZIK_API_KEY"
   ```

   在 <http://127.0.0.1:8080/dashboard> 打开仪表盘。

5. **保存 JSON，然后完全退出并重新启动 Claude Desktop**（按 Cmd-Q，而不只是关闭窗口）。重新启动后，你应当能在聊天输入区域看到 MCP 服务器指示器。

## 验证

在 Claude Desktop 对话中：

- “Read `/tmp/hello.txt`” → Vanzik 的默认策略允许读取 `/tmp` 之下的内容，调用成功，仪表盘显示一个 `ALLOW` 事件。
- “Read `/etc/passwd`” → 策略拒绝，Claude 报告该工具返回了错误，仪表盘显示一个 `DENY` 事件。
- “Fetch `https://api.github.com/zen`” → 默认策略要求对 `fetch:*` 进行审批：该工具返回审批请求（ID + URL），仪表盘将其列为待处理。只有当客户端带着该审批 ID 重试时，调用才会运行（参见[审批流程](../MCP_GATEWAY.md#6-审批流程)），并且仅限策略 `network` 允许列表中的主机：`api.github.com` 在其中；其他大多数主机即使在批准之后也会被拒绝。

如果操作出现在 Claude 中，却从未显示在仪表盘上，请参见 [`docs/MCP_GATEWAY.md`](../MCP_GATEWAY.md#11-客户端集成) 中的**常见易错点**一节。

## API 密钥处理

Claude Desktop 不会对 JSON `args` 中的 `$VAR` 进行 shell 展开：请将密钥放在 `env` 块中，并省略 `--api-key`。参见 [API 密钥处理](README.md#api-密钥处理)。

## 租户 ID

除非你已注册其他租户，否则请保留 `--tenant-id local`；参见[租户 ID](README.md#租户-id)。

## 基于 HTTP 的远程 MCP 服务器

在其他位置运行并支持 MCP Streamable HTTP 的服务器，通过 `--upstream-http` 而不是 `--upstream` 加入。请将其令牌放在 `env` 块中，并在 `--upstream-header` 中引用它；网关会自行展开 `${VAR}`，因此令牌绝不会出现在 `args` 中：

```json
"args": [
  "--upstream", "fs:npx -y @modelcontextprotocol/server-filesystem /tmp",
  "--upstream-http", "docs:https://mcp.example.com/mcp",
  "--upstream-header", "docs:Authorization=Bearer ${DOCS_TOKEN}",
  "--guard-url", "http://127.0.0.1:8080",
  "--policy", "/etc/vanzik/default.yaml"
],
"env": {
  "VANZIK_API_KEY": "set-from-shell-or-secret-store",
  "DOCS_TOKEN": "set-from-shell-or-secret-store"
}
```

URL 必须为 `https`，或指向 `localhost` 的 `http`。其工具显示为 `docs:<tool>`，并与其他工具一样受到管控。如果该服务器停机，`docs` 命名空间将不可用，网关会持续重试；参见 [`MCP_GATEWAY.md` § 8.5](../MCP_GATEWAY.md#85-streamable-http-上游)。

## 精简示例

随附的配置接入了 `fs`、`fetch` 和 `github` 上游；如需去除或添加，参见[下游服务器](README.md#下游服务器)。
