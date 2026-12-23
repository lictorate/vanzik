# Continue.dev：Vanzik MCP 网关

[English](../../../examples/continue-config.md) | **简体中文**

可直接使用的 MCP 配置，它让 Continue 的智能体模式工具调用经过 Vanzik 网关。

> 来源：<https://docs.continue.dev/customize/deep-dives/mcp>（验证于 2026-05-05）。Continue 接受 `.continue/mcpServers/` 之下的 YAML 块文件（首选），**或**旧版 `~/.continue/config.json` 中的 `mcpServers` 块。下文记录了这两种形态。
>
> 其文档指出：“MCP can only be used in **agent** mode”（MCP 只能在智能体模式下使用）。斜杠命令和聊天模式不会调用工具。

## 选项 A：YAML 块文件（首选，符合当前文档）

将以下内容保存到 `<workspace>/.continue/mcpServers/vanzik.yaml`：

```yaml
name: Vanzik MCP Gateway
version: 0.0.1
schema: v1
mcpServers:
  - name: vanzik
    type: stdio
    command: vanzik-mcp-gateway
    args:
      - "--upstream"
      - "fs:npx -y @modelcontextprotocol/server-filesystem /tmp"
      - "--upstream"
      - "fetch:uvx mcp-server-fetch"
      - "--upstream"
      - "github:docker run -i --rm -e GITHUB_PERSONAL_ACCESS_TOKEN ghcr.io/github/github-mcp-server"
      - "--guard-url"
      - "http://127.0.0.1:8080"
      - "--policy"
      - "/etc/vanzik/default.yaml"
      - "--tenant-id"
      - "local"
      - "--policy-mode"
      - "strict"
      - "--fail-mode"
      - "deny"
      - "--log-level"
      - "info"
    env:
      VANZIK_API_KEY: set-from-shell-or-secret-store
      GITHUB_PERSONAL_ACCESS_TOKEN: set-from-shell-or-secret-store
```

> 不要将 `--api-key "$VANZIK_API_KEY"` 添加到 `args`；有 `env:` 块就足够了。参见下文“API 密钥处理”。

该文件会被自动检测，采用 YAML 方式时无需重启 Continue（为稳妥起见，可重启聊天面板）。

## 选项 B：`~/.continue/config.json` 中的 JSON

如果你使用的 Continue 版本仍采用 `config.json`，请将 `continue-config.json` 的内容粘贴到顶层对象中（如果已有 `mcpServers` 块，请与其合并）。

| 操作系统 | 路径 |
|----|------|
| macOS / Linux | `~/.continue/config.json` |
| Windows | `%USERPROFILE%\.continue\config.json` |

## 此配置的作用

```mermaid
flowchart TB
    accTitle: Continue 通过 MCP 网关
    accDescr: Continue 通过 stdio 与网关通信。网关就每个工具调用向 Vanzik 服务器请求检查，并转发获准的调用。
    host["Continue"]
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

## 设置

请为你要保留的上游安装启动器（`npx`、`uvx`、`docker`）；参见[下游服务器](README.md#下游服务器)。

1. **安装二进制文件**（Go 1.26+）：

   ```bash
   go install lictorate.com/vanzik/v2/cmd/vanzik@latest
   go install lictorate.com/vanzik/v2/cmd/vanzik-mcp-gateway@latest
   ```

2. **选择策略。** 该配置将 `--policy` 指向 `/etc/vanzik/default.yaml`；对于用户级安装或 `go install` 设置，参见[策略文件](README.md#策略文件)。

3. 在启动编辑器的 shell 中**导出 API 密钥**：

   ```bash
   export VANZIK_API_KEY="$(openssl rand -hex 32)"
   ```

4. **启动 Vanzik 中央服务器：**

   ```bash
   vanzik server --policy /etc/vanzik/default.yaml --dashboard --watch --api-key "$VANZIK_API_KEY"
   ```

5. **保存 YAML / JSON。** 将 Continue 切换到智能体模式，并尝试使用工具的提示词。

## 验证

在 Continue 的智能体模式对话中：

- “Read `/tmp/notes.txt`” → ALLOW（默认策略），仪表盘显示事件。
- “Fetch `https://example.com`” → 在默认策略下为 REQUIRE_APPROVAL（`fetch:*`）。即使批准之后，它也会被拒绝，因为 `example.com` 不在默认的 `network` 允许列表中；请将其添加到 `scope: network` 之下以放行（参见[审批流程](../MCP_GATEWAY.md#6-审批流程)）。
- “Read `/etc/passwd`” → DENY，仪表盘显示事件。

## API 密钥处理

Continue 不会对 JSON 或 YAML `args` 中的 `$VAR` 进行 shell 展开：请将密钥放在 `env` 块中，并省略 `--api-key`。参见 [API 密钥处理](README.md#api-密钥处理)。

## 租户 ID

除非你已注册其他租户，否则请保留 `--tenant-id local`；参见[租户 ID](README.md#租户-id)。

## 说明

- Continue 的文档明确指出，来自 Claude Desktop 和 Cursor 的 JSON 配置可以放在 `.continue/mcpServers/` 之下，因此本目录中的 `claude-desktop-config.json` 同样适用。
- 如果你在对话中看不到工具，请将模式下拉菜单切换到 **Agent**。
