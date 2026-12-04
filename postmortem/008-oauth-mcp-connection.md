# Postmortem: OAuth 和 MCP 连接问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-008 |
| **严重级别** | P1 - 高 (认证功能不稳定) |
| **影响范围** | 使用 OAuth 认证或 MCP 服务器的用户 |
| **发生时间** | 2026-01-07 ~ 2026-01-08 |
| **持续时间** | 约 28 小时 |
| **修复 Commits** | 5 个 |

## 事故描述

OAuth 认证流程和 MCP (Model Context Protocol) 服务器连接存在多个问题：

1. **MCP 传输回退失败**：当 Streamable HTTP 传输失败时，无法正确回退到 SSE 传输
2. **OAuth 端口占用**：完成 OAuth 流程后端口未释放，导致后续认证失败
3. **OAuth 重复解析**：竞态条件导致 Promise 被多次 resolve，引发未定义行为
4. **OAuth 状态污染**：取消认证后会影响后续重试

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-07 14:35 | 修复 MCP 传输回退 | `f445ea7` |
| 01-07 19:00 | 修复 OAuth 端口释放 | `849ba2b` |
| 01-08 18:41 | （错误尝试）清除 OAuth 错误 | `b5ad3c8` |
| 01-08 18:43 | 回滚上一个提交 | `00c0455` |
| 01-08 18:51 | **最终修复**：防止重复 resolve | `ca6a62e` |

## 根因分析

### Bug 1: MCP 传输回退逻辑错误 (`f445ea7`)

**文件**: `electron/mcp-client.ts`

MCP 客户端应该先尝试 Streamable HTTP 传输，失败后回退到 SSE 传输。但回退逻辑有误：

```typescript
// 问题代码
try {
    const transport = new StreamableHTTPClientTransport(url, options);
    // StreamableHTTPClientTransport 构造函数永远不会抛出错误！
    return transport;
} catch (error) {
    // 这里永远不会执行
    return new SSEClientTransport(url);
}

// 实际连接错误发生在这里，但已经在 try-catch 外面
await client.connect(transport);
```

**修复方案**：重构连接流程，在 try-catch 内进行实际连接：

```typescript
async connectRemoteServer(url: string) {
    // 尝试 Streamable HTTP
    const httpTransport = new StreamableHTTPClientTransport(url);
    const httpClient = new Client({ name: 'alma', version: '1.0' });

    try {
        await httpClient.connect(httpTransport);  // 在 try 内连接
        return { client: httpClient, transport: httpTransport };
    } catch (httpError) {
        // 连接失败，关闭并清理
        await httpClient.close().catch(() => {});

        // 回退到 SSE
        const sseTransport = new SSEClientTransport(url);
        const sseClient = new Client({ name: 'alma', version: '1.0' });

        try {
            await sseClient.connect(sseTransport);
            return { client: sseClient, transport: sseTransport };
        } catch (sseError) {
            await sseClient.close().catch(() => {});
            throw new Error(`Both transports failed. HTTP: ${httpError}. SSE: ${sseError}`);
        }
    }
}
```

### Bug 2: OAuth 端口未正确释放 (`849ba2b`)

**文件**: `electron/plugins/context.ts`

OAuth 回调服务器在流程完成后调用 `server.close()`，但 Node.js 的 `server.close()` 不会立即释放端口——它会等待所有活动连接关闭。HTTP keep-alive 连接可能持续很长时间。

```typescript
// 问题代码
const cleanup = () => {
    server.close();  // 不会立即释放端口
};

// 修复代码
const sockets = new Set<import('net').Socket>();

server.on('connection', socket => {
    sockets.add(socket);
    socket.on('close', () => sockets.delete(socket));
});

const cleanup = () => {
    // 先销毁所有活动连接
    for (const socket of sockets) {
        socket.destroy();
    }
    sockets.clear();
    // 再关闭服务器
    server.close();
};
```

### Bug 3: OAuth 重复 resolve (`ca6a62e`)

**文件**: `electron/plugins/context.ts`

OAuth 流程有多个可能的完成路径：
- 成功接收回调
- 超时
- 回调缺少 code 参数
- 服务器错误
- 浏览器打开失败

问题是这些路径可能同时触发（如超时和成功回调同时发生），导致 Promise 被多次 resolve。

```typescript
// 问题代码
return new Promise((resolve, reject) => {
    server.on('request', (req, res) => {
        // 路径 1
        resolve(code);
        cleanup();
    });

    setTimeout(() => {
        // 路径 2 - 可能和路径 1 同时执行
        resolve(null);
        cleanup();
    }, 60000);
});

// 修复代码
return new Promise((resolve, reject) => {
    let isResolved = false;

    const safeResolve = (value) => {
        if (!isResolved) {
            isResolved = true;
            cleanup();  // 先清理
            resolve(value);  // 再 resolve
        }
    };

    server.on('request', (req, res) => {
        safeResolve(code);
    });

    setTimeout(() => {
        safeResolve(null);
    }, 60000);
});
```

### Bug 4: 错误的修复尝试 (`b5ad3c8`, `00c0455`)

第一次尝试修复是在新 OAuth 流程开始时清除之前的错误状态：

```typescript
// 这个修复被回滚了
startOAuth() {
    this.oauthError = null;  // 清除之前的错误
    // ...
}
```

这个方法没有解决根本问题（重复 resolve），只是掩盖了症状，因此被回滚。

## 复现步骤

### MCP 回退失败
1. 配置一个只支持 SSE 的 MCP 服务器
2. 尝试连接
3. 观察：连接失败，没有回退到 SSE

### OAuth 端口占用
1. 完成一次 OAuth 认证流程
2. 立即尝试对另一个服务进行 OAuth 认证
3. 观察："端口已被占用" 错误

### OAuth 状态污染
1. 开始 OAuth 认证
2. 取消认证（关闭浏览器窗口）
3. 再次尝试认证
4. 观察：第二次尝试可能静默失败

## 修复方案

### 可靠的传输回退

```typescript
async function connectWithFallback(url: string, transports: Transport[]) {
    const errors: Error[] = [];

    for (const Transport of transports) {
        const transport = new Transport(url);
        const client = new Client(clientInfo);

        try {
            await client.connect(transport);
            return { client, transport };
        } catch (error) {
            errors.push(error);
            await client.close().catch(() => {});
        }
    }

    throw new AggregateError(errors, 'All transports failed');
}
```

### 安全的 HTTP 服务器关闭

```typescript
function createCleanupableServer(handler: RequestHandler) {
    const server = http.createServer(handler);
    const sockets = new Set<Socket>();

    server.on('connection', socket => {
        sockets.add(socket);
        socket.once('close', () => sockets.delete(socket));
    });

    return {
        server,
        forceClose() {
            for (const socket of sockets) {
                socket.destroy();
            }
            sockets.clear();
            return new Promise<void>(resolve => {
                server.close(() => resolve());
            });
        }
    };
}
```

### 单次 resolve 保护

```typescript
function createSingleResolver<T>() {
    let resolved = false;
    let resolver: (value: T) => void;
    let rejecter: (error: Error) => void;

    const promise = new Promise<T>((resolve, reject) => {
        resolver = resolve;
        rejecter = reject;
    });

    return {
        promise,
        resolve(value: T) {
            if (!resolved) {
                resolved = true;
                resolver(value);
            }
        },
        reject(error: Error) {
            if (!resolved) {
                resolved = true;
                rejecter(error);
            }
        },
        isResolved: () => resolved,
    };
}
```

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| MCP 回退 | 对异步错误时机的误解 |
| OAuth 端口 | 对 server.close() 行为的误解 |
| OAuth 重复 | 多个异步完成路径未协调 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `f445ea7` | 在 try-catch 内进行实际连接 |
| `849ba2b` | 追踪并销毁 socket 连接 |
| `b5ad3c8` | （回滚）清除 OAuth 错误 |
| `00c0455` | 回滚上一个提交 |
| `ca6a62e` | **safeResolve 防止重复 resolve** |

## 用户影响

| 影响类型 | 描述 |
|---------|------|
| **连接失败** | 只支持 SSE 的 MCP 服务器无法连接 |
| **认证失败** | 重复 OAuth 尝试失败 |
| **状态污染** | 取消认证影响后续操作 |

## 经验教训

### 1. 理解异步错误时机

构造函数通常是同步的，不会抛出异步操作的错误。实际的网络错误发生在异步操作（如 `connect()`）中。

**行动项**: 审查所有网络相关的 try-catch，确保覆盖实际的异步操作。

### 2. 理解 Node.js server.close()

`server.close()` 不会立即关闭服务器——它只是停止接受新连接，会等待所有现有连接关闭。需要手动销毁 socket 来立即释放端口。

**行动项**: 创建服务器关闭的工具函数，标准化这个行为。

### 3. 多完成路径需要协调

当一个 Promise 可能从多个地方被 resolve 时，必须使用标志位或其他机制防止重复 resolve。

**行动项**: 建立异步流程的设计模式库。

### 4. 修复根因而非症状

commit `b5ad3c8` 试图通过清除错误状态来修复问题，但这只是掩盖症状。正确的修复是解决根本的竞态条件。

**行动项**: 在修复 bug 时，确保理解并解决根本原因。

## 预防措施

### 短期

- [ ] 添加 MCP 连接的集成测试
- [ ] 添加 OAuth 流程的端到端测试
- [ ] 添加端口释放的验证测试

### 长期

- [ ] 建立网络资源管理的最佳实践
- [ ] 实现可靠的清理机制
- [ ] 添加资源泄漏检测

## 设计模式：可靠的异步流程

```
                 ┌─────────────┐
                 │   Start     │
                 └──────┬──────┘
                        │
         ┌──────────────┼──────────────┐
         │              │              │
         ▼              ▼              ▼
    ┌─────────┐   ┌─────────┐   ┌─────────┐
    │ Success │   │ Timeout │   │  Error  │
    └────┬────┘   └────┬────┘   └────┬────┘
         │              │              │
         └──────────────┼──────────────┘
                        │
                        ▼
                 ┌─────────────┐
                 │ safeResolve │  ← 单一出口，保证只执行一次
                 └──────┬──────┘
                        │
                        ▼
                 ┌─────────────┐
                 │   Cleanup   │  ← 清理资源
                 └──────┬──────┘
                        │
                        ▼
                 ┌─────────────┐
                 │   Resolve   │  ← 完成 Promise
                 └─────────────┘
```

## 相关文档

- `electron/mcp-client.ts` - MCP 客户端实现
- `electron/plugins/context.ts` - OAuth 流程实现
- [Node.js net.Server 文档](https://nodejs.org/api/net.html#serverclosecallback)
