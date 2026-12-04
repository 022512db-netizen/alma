# Postmortem: OAuth/MCP Token 管理问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-010 |
| **严重级别** | P1 - 高 (认证功能大面积失效) |
| **影响范围** | 使用 OAuth 认证的 MCP 服务器用户 |
| **发生时间** | 2025-12-26 ~ 2025-12-27 |
| **持续时间** | 约 48 小时 |
| **修复 Commits** | 12 个 |

## 事故描述

OAuth token 管理系统存在一系列级联问题，导致 MCP 服务器连接失败：

1. **Token 键名不一致**：token 存储在 `pending:URL` / `url:URL` / `serverName` 三种不同键下
2. **Token 迁移失败**：创建服务器时 token 未正确迁移
3. **Token 刷新缺失**：应用重启后不主动刷新过期 token
4. **OAuth 授权后无自动重连**：用户需要手动点击重连
5. **无效 scope 错误**：`offline_access` scope 不被所有服务器支持
6. **User-Agent 验证失败**：Claude OAuth 拒绝非预期的 User-Agent
7. **redirect_uri 不匹配**：重新授权时端口可能已变化

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 12-26 | 修复授权结果直接处理 | `a172708` |
| 12-26 | Token 从 pending:URL 迁移到服务器名 | `ec431c2` |
| 12-26 | 修复迁移时 token 合并逻辑 | `f30ec08` |
| 12-26 | 使用服务器名作为 OAuth 标识符 | `d6bfb72` |
| 12-26 | 添加连接状态轮询 | `2d428aa` |
| 12-26 | 主动刷新启动时的 token | `d8bc252` |
| 12-26 | 修复 token 迁移和刷新边缘情况 | `164c220` |
| 12-26 | OAuth 授权后自动重连 | `c0c00da` |
| 12-26 | 移除 offline_access scope | `43b114c` |
| 12-26 | 传递空 scope 防止 SDK 自动请求 | `4e82b20` |
| 12-27 | 添加 User-Agent 头到 Claude OAuth | `5109267` |
| 12-27 | redirect_uri 不匹配时自动清除 | `7b97e4d` |

## 根因分析

### 核心问题：Token 键名不一致

这是导致多个问题的根本原因。OAuth token 被存储在多个不同的键下：

```
添加服务器对话框中: pending:URL
MCP 客户端连接时: url:URL
MCPOAuthBadge 期望: serverName
```

这导致 token "丢失"——它们存在于数据库中但无法被找到，因为查找使用了不同的键。

### Bug 1: IPC 回调不可靠 (`a172708`)

**问题**：OAuth 完成只通过 IPC 回调通知，如果回调的 server ID 不匹配，UI 永远不更新。

**修复**：直接处理 `startAuth` 的返回值而非等待 IPC 回调：

```typescript
// 修复后 - 直接处理结果
const result = await window.mcpOAuth.startAuth(tempServerId, url);
setIsAuthorizing(false);
if (result.success) {
    setOauthCompleted(true);
} else {
    setError(result.error);
}
```

### Bug 2: Token 迁移失败 (`ec431c2`, `f30ec08`)

**问题**：创建服务器时，token 未从 `pending:URL` 迁移到服务器名。

**修复**：添加迁移逻辑，并正确处理目标已存在的情况（合并而非删除）：

```typescript
// 迁移时正确合并 token
if (target) {
    // 从源（新鲜授权）复制 token 到目标
    if (source.accessToken) updates.accessToken = source.accessToken;
    if (source.refreshToken) updates.refreshToken = source.refreshToken;
    this.deleteMCPOAuthToken(fromServerId);
    return true;
}
```

### Bug 3: 无主动 Token 刷新 (`d8bc252`, `164c220`)

**问题**：Token 只在收到 401 响应时被动刷新。应用重启后，过期 token 不会被主动刷新。

**修复**：启动时主动检查并刷新即将过期的 token：

```typescript
async refreshTokenIfNeeded(serverId: string): Promise<'refreshed' | 'valid' | 'no_token' | 'needs_reauth'> {
    const tokenData = db.getMCPOAuthTokenByServerId(serverId);
    if (!tokenData?.accessToken) return 'no_token';

    const now = Math.floor(Date.now() / 1000);
    // Token 有效期超过 5 分钟则视为有效
    if (expiresAt && expiresAt - now > 300) return 'valid';

    // 尝试刷新...
}
```

### Bug 4: invalid_scope 错误 (`43b114c`, `4e82b20`)

**问题**：
1. 请求 `offline_access` scope，但不是所有服务器都支持
2. SDK 自动请求服务器 metadata 中列出的所有 scope，但某些服务器会拒绝自己广告的 scope

**修复**：

```typescript
// 不请求 offline_access
// 传递空 scope 防止 SDK 自动请求所有 scope
const result = await auth(provider, {
    serverUrl: serverUrl,
    scope: '',
});
```

### Bug 5: Claude OAuth User-Agent 验证 (`5109267`)

**问题**：Anthropic 的 OAuth 端点验证 User-Agent 头。生产 Electron 构建中 `net.fetch` 发送的 User-Agent 与预期不符，导致 403 错误。

**修复**：添加明确的 User-Agent 头：

```typescript
const response = await net.fetch(CONFIG.API_URLS.TOKEN, {
    method: 'POST',
    headers: {
        'Content-Type': 'application/json',
        'User-Agent': 'ai-sdk/anthropic/2.0.50 ai-sdk/provider-utils/3.0.18 runtime/bun/1.3.5',
    },
});
```

### Bug 6: redirect_uri 不匹配 (`7b97e4d`)

**问题**：重新授权时，旧的客户端注册可能使用了不同的 `redirect_uri`（如回调服务器端口变化）。

**修复**：检测 redirect_uri 错误并自动清除客户端信息后重试：

```typescript
if (callbackResult.error.includes('invalid_redirect_uri') && !retryAfterClientClear) {
    await provider.invalidateCredentials('client');
    return this.startOAuth(serverId, serverUrl, true); // 重试
}
```

## 用户影响

| 影响类型 | 描述 |
|---------|------|
| **授权后仍显示"需要重新授权"** | Token 键名不匹配导致查找失败 |
| **应用重启后连接失败** | 过期 token 未刷新 |
| **UI 卡在"授权中"** | IPC 回调未到达 |
| **invalid_scope 错误** | 不兼容的 scope 请求 |
| **Claude OAuth 403 错误** | User-Agent 验证失败 |
| **重新授权失败** | redirect_uri 不匹配 |

## 经验教训

### 1. 统一的标识符系统

Token 存储和查找必须在整个系统中使用相同的标识符。`pending:URL` → `url:URL` → `serverName` 的不一致是多个问题的根源。

**行动项**: 重构为使用单一、明确的标识符（服务器名）。

### 2. 主动 Token 刷新

等待 401 错误是不够的。Token 应该在启动时主动刷新，以确保无缝重连。

**行动项**: 为所有 OAuth 集成实现启动时 token 检查。

### 3. OAuth 服务器兼容性差异大

不同的 OAuth 服务器在支持的 scope、User-Agent 验证、redirect_uri 处理上都有差异。

**行动项**:
- 记录各 OAuth 提供商的特殊要求
- 实现更健壮的错误处理和自动恢复

### 4. 状态恢复机制

OAuth 流程可能在中途失败。系统需要处理：
- 创建服务器时自动迁移 token
- 授权后自动重连
- redirect_uri 不匹配时自动重试

**行动项**: 建立 OAuth 流程的状态机模型，明确所有状态转换。

## 预防措施

### 短期

- [ ] 添加 OAuth 流程的端到端测试
- [ ] 记录各 MCP/OAuth 服务器的兼容性要求
- [ ] 添加 token 状态的调试日志

### 长期

- [ ] 重构 token 存储使用统一键名
- [ ] 实现 OAuth 流程状态机
- [ ] 添加 token 健康检查仪表板

## OAuth 标识符统一方案

```
建议的单一标识符: 服务器名称 (serverName)

存储: tokens[serverName] = { accessToken, refreshToken, ... }
查找: getToken(serverName)
迁移: 仅在创建服务器时执行 pending:URL → serverName
```

## 相关文档

- `electron/mcp-oauth-manager.ts` - OAuth 管理器
- `electron/database-sqlite.ts` - Token 存储
- `src/components/settings/MCPSettings.tsx` - UI 组件
