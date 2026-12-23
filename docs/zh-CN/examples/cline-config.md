# Cline：Vanzik MCP 网关

[English](../../../examples/cline-config.md) | **简体中文**

可直接使用的 `cline_mcp_settings.json`，它让 Cline 的 MCP 工具调用经过 Vanzik 网关。Cline（前身为 Claude Dev）是在编辑器中提供自主智能体的 VS Code 扩展；此配置会根据你的策略管控每个工具调用。

> 来源：<https://docs.cline.bot/mcp/configuring-mcp-servers>（验证于 2026-05-05）。Cline 的 schema 与 Claude Desktop 的 `mcpServers` 形态一致，并为每个条目添加了 `disabled` 和 `alwaysAllow` 键。

## 配置文件路径

Cline 将其 MCP 配置存储在 VS Code 的扩展 `globalStorage` 目录中。打开该文件的最快方式是在 VS Code 内操作：

1. 打开 Cline 面板。
2. 点击 **MCP Servers** 选项卡。
3. 点击 **Configure MCP Servers**，VS Code 会在编辑器选项卡中打开 `cline_mcp_settings.json`。

具体路径（可能随 Cline 版本而变化，请通过 Configure-MCP-Servers 按钮核实）：

| 操作系统 | 路径 |
|----|------|
| macOS | `~/Library/Application Support/Code/User/globalStorage/saoudrizwan.claude-dev/settings/cline_mcp_settings.json` |
| Windows | `%APPDATA%\Code\User\globalStorage\saoudrizwan.claude-dev\settings\cline_mcp_settings.json` |
| Linux | `~/.config/Code/User/globalStorage/saoudrizwan.claude-dev/settings/cline_mcp_settings.json` |

如果你安装的是其他发布者名下的 Cline，扩展的发布者标识（`saoudrizwan.claude-dev`）可能已改变；在这种情况下，请使用 **Configure MCP Servers** 按钮查找实际路径。VS Code 的 Cursor / Codium 分支使用不同的父目录（例如 `~/.config/Cursor/User/...`）。

## 此配置的作用

```mermaid
flowchart TB
    accTitle: Cline 通过 MCP 网关
    accDescr: Cline 通过 stdio 与网关通信。网关就每个工具调用向 Vanzik 服务器请求检查，并转发获准的调用。
    host["Cline"]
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

Cline 特有的键：

- `disabled: false`：保持该服务器启用。设置为 `true` 可跳过它而不移除该条目。
- `alwaysAllow: []`：Cline 会在其自身界面中自动批准的工具名称。请保留为空，使 Cline 的逐操作提示仍会触发，**并且** Vanzik 的策略是权威的执行点。在此处添加工具名称只会抑制 Cline 的提示，**不会**绕过 Vanzik 策略。

## 设置

请为你要保留的上游安装启动器（`npx`、`uvx`、`docker`）；参见[下游服务器](README.md#下游服务器)。

1. **安装二进制文件**（Go 1.26+）：

   ```bash
   go install lictorate.com/vanzik/v2/cmd/vanzik@latest
   go install lictorate.com/vanzik/v2/cmd/vanzik-mcp-gateway@latest
   ```

2. **选择策略。** 该配置将 `--policy` 指向 `/etc/vanzik/default.yaml`；对于用户级安装或 `go install` 设置，参见[策略文件](README.md#策略文件)。

3. 在启动 VS Code 的 shell 中**导出 API 密钥**：

   ```bash
   export VANZIK_API_KEY="$(openssl rand -hex 32)"
   ```

   在 macOS 上，从 Finder/Spotlight 启动的 VS Code 可能看不到你在 `~/.zshrc` 中的导出。请从终端启动 VS Code（`code .`），或将 `VANZIK_API_KEY` 放入 VS Code 的 `terminal.integrated.env.*` 设置，然后将其同步到上述配置的 `env` 块中。

4. **启动 Vanzik 中央服务器：**

   ```bash
   vanzik server \
     --policy /etc/vanzik/default.yaml \
     --dashboard \
     --watch \
     --api-key "$VANZIK_API_KEY"
   ```

5. **保存 JSON。** Cline 会立即获取 MCP 配置更改；文件能够正常解析后，服务器面板就会显示 `vanzik`。

## 验证

在 VS Code 中打开 Cline 对话并提问：

- “Read `/tmp/test.txt`”：Cline 通过网关调用 `fs:read_text_file`，Vanzik 的默认策略予以 ALLOW，仪表盘显示该事件。
- “List recent issues from `<your repo>`”：网关通过 `github:` 进行路由；默认策略要求对每个 `github:*` 调用进行审批，因此该工具返回审批请求，仪表盘将其列出（参见[审批流程](../MCP_GATEWAY.md#6-审批流程)）。
- “Read `/etc/passwd`”：DENY，仪表盘显示该拒绝事件。

## API 密钥处理

Cline 不会对 JSON `args` 中的 `$VAR` 进行 shell 展开：请将密钥放在 `env` 块中，并省略 `--api-key`。参见 [API 密钥处理](README.md#api-密钥处理)。

## 租户 ID

除非你已注册其他租户，否则请保留 `--tenant-id local`；参见[租户 ID](README.md#租户-id)。

## 说明

- `alwaysAllow` 与 Vanzik 的策略可以组合使用：Cline 会跳过它自己针对该工具的提示，而 Vanzik 仍会根据策略检查每个调用。
