# Postmortem: Detect按钮功能修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-076 |
| **严重级别** | P2 - 中等 (功能不可用) |
| **影响范围** | 所有使用 Telegram 设置中 Detect 按钮自动发现用户 ID 的用户 |
| **发生时间** | 2026-02-18 21:25:38 ~ 2026-02-18 21:51:50 |
| **持续时间** | 约 26 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

Telegram 设置页面中的 Detect 按钮无法正常工作，用户无法自动发现可用的 Telegram 用户 ID。该功能原本用于从 Telegram Bot API 获取最近交互的用户信息，以便用户快速添加到允许列表中。问题表现为：

1. **API 调用失败**：前端直接使用 `fetch` 调用后端 API 时未使用正确的 baseURL
2. **数据源冲突**：后端使用 `getUpdates` API 与现有的轮询机制产生冲突
3. **用户体验差**：缺乏适当的错误提示和空状态反馈，用户不知道如何正确使用该功能

这影响了用户配置 Telegram 集成的便利性，需要用户手动查找和输入 Telegram 用户 ID。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 02-18 21:25:38 | **主要修复**：改用本地数据源，避免 API 冲突 | `0cc04c9c` |
| 02-18 21:48:08 | 版本更新：清理和回退部分修改 | `9fb1aeab` |
| 02-18 21:51:50 | **API 修复**：使用 settingsApiService 正确处理 baseURL | `9be5d315` |

## 根因分析

### 问题 1: 前端 API 调用缺少 baseURL

**文件**: `src/components/settings/TelegramSettings.tsx`

**问题**：前端组件直接使用 `fetch` 调用 API，没有使用已有的 `settingsApiService`，导致在某些环境下 baseURL 不正确。

```typescript
// 问题代码
const resp = await fetch('/api/settings/detect-telegram-users', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ botToken: telegram.botToken }),
});
const data = await resp.json();
```

**修复**：使用统一的 `settingsApiService` 服务，确保正确的 baseURL 处理。

```typescript
// 修复代码
const data = await settingsApiService.detectTelegramUsers(telegram.botToken);
```

### 问题 2: 后端数据源选择不当

**文件**: `electron/server.ts`

**问题**：后端使用 Telegram Bot API 的 `getUpdates` 方法获取用户数据，与应用中现有的消息轮询机制产生冲突，可能导致消息重复处理或丢失。

```typescript
// 问题代码
const updResp = await networkFetch(`${base}/getUpdates?limit=100&timeout=0`, { method: 'GET', timeout: 10000 });
const updData = await updResp.json();
if (!updData.ok) {
    return res.json({ ok: false, error: updData.description || 'Failed to get updates' });
}
// Collect unique users from recent messages
const usersMap = new Map<string, { id: string; firstName: string; username?: string; isGroup: boolean }>();
for (const update of updData.result || []) {
    const msg = update.message || update.edited_message;
    // ... 处理消息
}
```

**修复**：改为读取本地数据源，包括用户配置文件、Telegram 状态文件和聊天日志，避免与现有轮询机制冲突。

```typescript
// 修复代码
// Read from people profiles (telegram_id) + telegram bot state file
const usersMap = new Map<string, { id: string; firstName: string; username?: string }>();

// Source 1: People profiles with telegram_id
const peopleDir = path.join(os.homedir(), '.config', 'alma', 'people');
if (fs.existsSync(peopleDir)) {
    for (const file of fs.readdirSync(peopleDir).filter(f => f.endsWith('.md'))) {
        const content = fs.readFileSync(path.join(peopleDir, file), 'utf-8');
        const tidMatch = content.match(/telegram_id:\s*"?(\d+)"?/);
        // ... 处理配置文件数据
    }
}
```

### 问题 3: 缺少用户指导和反馈

**文件**: `src/components/settings/TelegramSettings.tsx`

**问题**：用户界面缺乏适当的指导文本和空状态反馈，用户不知道如何正确使用 Detect 功能。

```typescript
// 问题代码 - 缺少状态管理和用户提示
const [detectStatus, setDetectStatus] = useState<'idle' | 'detecting'>('idle');
const [detectedUsers, setDetectedUsers] = useState<Array<{ id: string; firstName: string; username?: string }>>([]);
```

**修复**：添加详细的用户指导文本和状态反馈。

```typescript
// 修复代码
const [detectMessage, setDetectMessage] = useState('');

// 添加用户指导
<p className="text-xs text-muted-foreground">
    Only these Telegram users can interact with the bot. Leave empty to allow everyone. Send a message to the bot first, then
    click Detect to auto-discover user IDs.
</p>

// 添加状态反馈
if (data.ok && data.users?.length > 0) {
    setDetectedUsers(data.users);
    setDetectMessage(`Found ${data.users.length} user(s)`);
} else {
    setDetectedUsers([]);
    setDetectMessage('No users found. Send a message to the bot first, then try again.');
}
```

### 问题 4: API 服务缺少对应方法

**文件**: `src/services/settingsApiService.ts`

**问题**：`settingsApiService` 中缺少 `detectTelegramUsers` 方法，导致前端无法使用统一的 API 服务。

**修复**：在 `settingsApiService` 中添加对应的方法。

```typescript
// 修复代码
async detectTelegramUsers(botToken: string): Promise<{ ok: boolean; users?: Array<{ id: string; firstName: string; username?: string }>; error?: string }> {
    await this.ensureInitialized();
    const response = await fetch(`${this.baseURL}/api/settings/detect-telegram-users`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ botToken }),
    });
    if (!response.ok) {
        throw new Error(`HTTP error! status: ${response.status}`);
    }
    return await response.json();
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `0cc04c9c` | **主要修复**：改用本地数据源读取用户信息，避免 API 冲突，添加用户指导 |
| `9fb1aeab` | 版本更新和中间状态清理 |
| `9be5d315` | **API 修复**：使用 settingsApiService 确保正确的 baseURL 处理 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能不可用** | 中等 | Detect 按钮无法正常工作，用户无法自动发现用户 ID |
| **配置困难** | 中等 | 用户需要手动查找和输入 Telegram 用户 ID |
| **用户困惑** | 低 | 缺乏错误提示和使用指导，用户不知道如何正确操作 |
| **潜在消息冲突** | 低 | 使用 getUpdates 可能与现有轮询机制产生冲突 |

## 经验教训

### 1. 统一使用 API 服务层

直接使用 `fetch` 调用后端 API 容易出现 baseURL 配置问题，特别是在 Electron 应用中。应该始终通过统一的 API 服务层进行调用，确保正确的 URL 处理和错误管理。

**行动项**: 审查所有前端组件，确保使用统一的 API 服务，添加 ESLint 规则禁止直接使用 fetch。

### 2. 避免 API 资源竞争

在使用第三方 API 时，需要考虑与现有功能的冲突。Telegram Bot API 的 `getUpdates` 是独占式的，多个调用会导致消息分发问题。

**行动项**: 建立第三方 API 使用规范，明确哪些 API 是独占式的，设计合适的资源管理机制。

### 3. 提供清晰的用户指导

功能按钮应该有明确的使用说明，特别是需要用户预先操作的功能。空状态和错误状态都需要有适当的反馈。

**行动项**: 制定 UI 设计规范，要求所有交互功能都有相应的指导文本和状态反馈。

### 4. 本地数据优于远程调用

当有多个数据源可选时，优先使用本地数据可以避免网络延迟、API 限制和资源冲突问题。

**行动项**: 评估现有功能中的远程 API 调用，识别可以改用本地数据的场景。

## 预防措施

### 短期

- [ ] 审查所有直接使用 fetch 的前端组件，统一使用 API 服务
- [ ] 添加 Telegram 功能的集成测试，覆盖用户 ID 检测场景
- [ ] 检查其他第三方 API 调用是否存在资源竞争问题

### 长期

- [ ] 建立统一的 API 调用规范和工具
- [ ] 实现本地数据索引机制，减少对远程 API 的依赖
- [ ] 完善 UI 组件库，包含标准的状态反馈组件
- [ ] 建立第三方服务集成的最佳实践文档

## 相关文档

- `src/components/settings/TelegramSettings.tsx` - Telegram 设置页面主组件
- `src/services/settingsApiService.ts` - 设置相关 API 服务层
- `electron/server.ts` - 后端 API 服务器主文件
- `package.json` - 项目版本管理