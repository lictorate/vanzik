# Cursor：Vanzik MCP 网关

[English](../../../examples/cursor-config.md) | **简体中文**

可直接使用的 `mcp.json`，它让 Cursor 的 MCP 工具调用经过 Vanzik 网关，先根据你的策略管控每个调用，然后再转发到真实的下游 MCP 服务器。

> 来源：<https://cursor.com/docs/context/mcp>（验证于 2026-05-05）。Cursor 的 MCP 支持变化很快，请在部署时对照当前文档核实 schema。在当前的修订版本中，文档说明 `type: "stdio"` 字段对于 stdio 服务器是必需的。

## 配置文件路径

Cursor 支持两种范围：

| 范围 | 路径 |
|----|------|
| 全局（所有项目） | `~/.cursor/mcp.json` |
| 特定于项目 | `<workspace>/.cursor/mcp.json` |

项目级文件会在该工作区中覆盖全局文件，因此只要 `~/.cursor/mcp.json` 中单个 `vanzik` 服务器条目里的每个路径在各处都存在，它就足以管控每个 Cursor 会话：示例中的 `--policy /etc/vanzik/default.yaml` 符合这一条件，而 `${workspaceFolder}/.vanzik/policy.yaml` 路径则需要每个工作区中都有该文件（没有它，网关会拒绝启动）。

## 此配置的作用

```mermaid
flowchart TB
    accTitle: Cursor 通过 MCP 网关
    accDescr: Cursor 通过 stdio 与网关通信。网关就每个工具调用向 Vanzik 服务器请求检查，并转发获准的调用。
    host["Cursor"]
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

`${workspaceFolder}` 是 Cursor 变量，会展开为所打开项目的根目录，因此文件系统上游会自动限定在当前工作区内（外加 `/tmp`，用于下文的验证）。`${env:VAR}` 从 Cursor 的启动环境中读取该变量。

## 设置

请为你要保留的上游安装启动器（`npx`、`uvx`、`docker`）；参见[下游服务器](README.md#下游服务器)。

1. **安装二进制文件**（Go 1.26+）：

   ```bash
   go install lictorate.com/vanzik/v2/cmd/vanzik@latest
   go install lictorate.com/vanzik/v2/cmd/vanzik-mcp-gateway@latest
   ```

2. **选择策略。** 该配置将 `--policy` 指向 `/etc/vanzik/default.yaml`；网关和服务器必须加载同一文件。对于用户级安装或 `go install` 设置，参见[策略文件](README.md#策略文件)。

   如果策略位于某个项目中，请将其复制到该项目的 `.vanzik/policy.yaml`，仅在该项目的 `.cursor/mcp.json` 中使用 `"--policy", "${workspaceFolder}/.vanzik/policy.yaml"`，并使用同一文件启动服务器。

3. 在启动 Cursor 的 shell 中**导出 API 密钥**：

   ```bash
   export VANZIK_API_KEY="$(openssl rand -hex 32)"
   ```

   在 macOS 上，从 Finder、Spotlight 或 Dock 启动的 Cursor 可能看不到 `~/.zshrc` 中的导出，因此也请将密钥放入配置的 `env` 块（`"VANZIK_API_KEY": "<the key>"`）。在 Windows 上，请将其设置为用户环境变量，或放入 `env` 块。

4. 在终端中**运行中央服务器**：

   ```bash
   vanzik server \
     --policy /etc/vanzik/default.yaml \
     --dashboard \
     --watch \
     --api-key "$VANZIK_API_KEY"
   ```

5. **保存配置**，然后**重新加载 Cursor**（Cmd/Ctrl-Shift-P → “Reload Window”）。MCP 服务器面板应显示 `vanzik` 及其合并后的工具列表。

## 验证

在 Cursor 的对话（Composer）中：

- “Read `/tmp/hello.txt`” → ALLOW：默认策略允许读取 `/tmp`（以及 `./workspace`）之下的内容。
- “Read `package.json` from this workspace” → 在默认策略下为 DENY，因为它不知道你的项目路径。如需允许，请将该工作区添加到服务器所加载策略中现有 `filesystem` 配置块的读取 `paths`：

  ```yaml
  - scope: filesystem
    allow:
      - action: read
        paths: ["./workspace/**", "/tmp/**", "/Users/you/projects/myapp/**"]
  ```

  服务器会在保存时重新加载该文件；随后，同样的读取会得到 ALLOW。
- “Read `/etc/passwd`”（在 Windows 上为 `C:\Windows\System32\drivers\etc\hosts`）→ DENY，显示在仪表盘 <http://127.0.0.1:8080/dashboard> 上。

## API 密钥处理

Cursor 的 `${env:VAR}` 插值在各版本之间并不可靠，而普通的 `$VAR` 从不展开：请在 `env` 块中设置 `VANZIK_API_KEY`（或从 Cursor 的父 shell 继承），并省略 `--api-key`。参见 [API 密钥处理](README.md#api-密钥处理)。

## 租户 ID

除非你已注册其他租户，否则请保留 `--tenant-id local`；参见[租户 ID](README.md#租户-id)。`cursor-${env:USER}` 之类的模板值也同样如此：它展开成的每个值都必须已注册，否则服务器会应答 `404`。

## 说明

- Cursor 会原样传递带有命名空间前缀的工具名称，因此针对 `fs:read_text_file`（或任何其他命名空间）编写的策略无需更改即可工作。
- 如果你已有顶层的 `mcpServers` 块，请将 `vanzik` 条目添加到其中；Cursor 会按名称合并条目。
- Cursor 会在网关看到这些参数之前展开 `${env:VAR}`；`env` 条目会到达网关以及它启动的每个上游。
