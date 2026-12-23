# Zed：Vanzik MCP 网关

[English](../../../examples/zed-config.md) | **简体中文**

可直接使用的配置，它让 Zed 的 Assistant 工具调用经过 Vanzik 网关。Zed 将其 MCP 集成称为*上下文服务器（context servers）*；顶层配置键为 `context_servers`，而不是 `mcpServers`。

> 来源：<https://zed.dev/docs/ai/mcp.html>（验证于 2026-05-05）。Zed 的 MCP 支持是稳定的，但其文档指出 schema 仍在持续迭代，请在部署时对照当前文档核实键名和各服务器的字段。

## 配置文件路径

Zed 将 MCP 配置存储在其主 `settings.json` 中。路径：

| 操作系统 | 路径 |
|----|------|
| macOS | `~/.config/zed/settings.json` |
| Linux | `~/.config/zed/settings.json` |
| Windows | `%APPDATA%\Zed\settings.json` |

可在 Zed 内通过命令面板打开它：`zed: open settings`。

## 合并到你的设置

本目录中的 `zed-config.json` 是一个完整的文件，只有当 `settings.json` 为空时，你才能原样使用它。否则，请将 `context_servers` 块合并到你现有的设置中：

```jsonc
{
  // ... your existing Zed settings ...

  "context_servers": {
    "vanzik": {
      "command": "vanzik-mcp-gateway",
      "args": [
        "--upstream", "fs:npx -y @modelcontextprotocol/server-filesystem /tmp",
        "--guard-url", "http://127.0.0.1:8080",
        "--policy", "/etc/vanzik/default.yaml",
        "--tenant-id", "local",
        "--policy-mode", "strict"
      ],
      "env": {
        "VANZIK_API_KEY": "set-from-shell-or-secret-store"
      }
    }
  }
}
```

## 此配置的作用

```mermaid
flowchart TB
    accTitle: Zed 通过 MCP 网关
    accDescr: Zed 通过 stdio 与网关通信。网关就每个工具调用向 Vanzik 服务器请求检查，并转发获准的调用。
    host["Zed"]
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

3. 在启动 Zed 之前**导出 API 密钥**：

   ```bash
   export VANZIK_API_KEY="$(openssl rand -hex 32)"
   ```

   在 macOS 上，从 Finder/Spotlight 启动的 Zed 可能不会继承你的 shell rc 文件。请从终端启动（`zed .`），或将该变量设置为 launchd / GUI 环境变量，然后将其同步到上述 `env` 块中。

4. **启动 Vanzik 中央服务器：**

   ```bash
   vanzik server --policy /etc/vanzik/default.yaml --dashboard --watch --api-key "$VANZIK_API_KEY"
   ```

5. **保存 settings.json。** Zed 会实时重新加载它；Assistant 应会在 Vanzik 上下文服务器之下显示合并后的工具列表。

## 验证

在 Zed 的 Assistant 面板中：

- 让模型读取 `/tmp` 中的文件 → ALLOW（默认策略）。
- 让它读取 `/etc/passwd` → DENY，可在仪表盘上看到。
- 打开 <http://127.0.0.1:8080/dashboard> 以查看实时事件流。

## API 密钥处理

Zed 不会对 JSON `args` 中的 `$VAR` 进行 shell 展开，并且没有 `${env:VAR}` 语法（与 Cursor 不同），因此上下文服务器的 `env` 块是向网关提供密钥的唯一方式；请省略 `--api-key`。参见 [API 密钥处理](README.md#api-密钥处理)。

## 租户 ID

除非你已注册其他租户，否则请保留 `--tenant-id local`；参见[租户 ID](README.md#租户-id)。

## 说明

- Zed 还通过 `url`+`headers` 形态支持远程 / HTTP 上下文服务器。Zed 通过 stdio 与 Vanzik 网关通信；要防护远程服务器，请为网关提供 `--upstream-http "<ns>:<url>"`，而不是将 Zed 指向该 URL（参见 [`MCP_GATEWAY.md` § 8.5](../MCP_GATEWAY.md#85-streamable-http-上游)）。
- 为避免在 `settings.json` 中保留原始密钥，请使用一个小型启动脚本从你的 shell 环境中导出它们。
