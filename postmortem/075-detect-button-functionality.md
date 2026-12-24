# Postmortem: Detect按钮功能修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-075 |
| **严重级别** | P2 - 中等 (功能缺陷影响用户体验) |
| **影响范围** | 所有使用 Telegram 集成功能的用户，特别是首次配置用户ID检测的用户 |
| **发生时间** | 2026-02-18 |
| **持续时间** | 约 23 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

Telegram 设置页面中的 "Detect" 按钮功能存在严重缺陷，导致用户无法有效检测和添加允许的用户ID。具体问题包括：

1. **检测逻辑不完整**：仅依赖 Telegram API 的 `getUpdates` 方法，当API调用失败或无最近消息时，返回空结果
2. **缺少降级方案**：没有备用的本地数据源来检测已知用户
3. **用户体验差**：缺少明确的引导说明和状态反馈，用户不知道如何使用该功能
4. **错误处理不当**：检测失败时没有提供有用的错误信息或建议

这导致用户在配置 Telegram 机器人时遇到困难，无法便捷地添加允许的用户ID，严重影响首次配置体验。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-02-18 21:25:38 | **主要修复**：完善检测逻辑，添加多数据源和用户引导 | `aa0606be` |
| 2026-02-18 21:48:08 | 版本发布：v0.0.564 | `ec6bd039` |

## 根因分析

### 问题 1: 单一数据源导致检测失败

**文件**: `electron/server.ts`

**问题**：原有的检测逻辑过于简单，只依赖 Telegram API 的 `getUpdates` 方法获取用户信息。当API调用失败、超时或机器人没有最近消息时，会返回空的用户列表。

```typescript
// 问题代码 - 仅依赖单一API调用
const base = `https://api.telegram.org/bot${botToken}`;
const updResp = await networkFetch(`${base}/getUpdates?limit=100&timeout=0`, { method: 'GET', timeout: 10000 });
const updData = await updResp.json();
if (!updData.ok) {
    return res.json({ ok: false, error: updData.description || 'Failed to get updates' });
}
// 只从API结果收集用户
for (const update of updData.result || []) {
    const msg = update.message || update.edited_message;
    if (!msg?.from) continue;
    // ...处理用户信息
}
```

**修复**：实现了多层数据源的检测策略，包括主要方案（API调用）和三个降级方案（本地配置文件）。

```typescript
// 修复代码 - 多数据源检测策略
const usersMap = new Map<string, { id: string; firstName: string; username?: string }>();

// Primary: getUpdates from Telegram API
try {
    const base = `https://api.telegram.org/bot${botToken}`;
    const updResp = await networkFetch(`${base}/getUpdates?limit=100&timeout=0`, {
        method: 'GET',
        timeout: 10000,
    });
    const updData = await updResp.json();
    if (updData.ok) {
        for (const update of updData.result || []) {
            // ...处理API数据
        }
    }
} catch {
    /* getUpdates failed — fall through to local data */
}

// Fallback: read from local people profiles if getUpdates returned nothing
if (usersMap.size === 0) {
    // Source 1: People profiles with telegram_id
    // Source 2: Telegram bot state file
    // Source 3: Private chat logs directory
    // ...多个本地数据源
}
```

### 问题 2: 缺乏用户引导和状态反馈

**文件**: `src/components/settings/TelegramSettings.tsx`

**问题**：UI层面缺少用户引导说明，用户不知道如何正确使用检测功能。检测结果为空时也没有提供有用的反馈信息。

```typescript
// 问题代码 - 缺少状态管理和反馈
const [detectStatus, setDetectStatus] = useState<'idle' | 'detecting'>('idle');
const [detectedUsers, setDetectedUsers] = useState<Array<{ id: string; firstName: string; username?: string }>>([]);

// 检测逻辑中缺少状态反馈
if (data.ok && data.users?.length > 0) {
    setDetectedUsers(data.users);
} else {
    setDetectedUsers([]);
    // 没有提供用户反馈
}
```

**修复**：添加了状态消息管理和详细的用户引导文本。

```typescript
// 修复代码 - 完善的状态管理和用户反馈
const [detectMessage, setDetectMessage] = useState('');

const handleDetectUsers = async () => {
    // ...
    setDetectMessage('');
    try {
        // ...
        if (data.ok && data.users?.length > 0) {
            setDetectedUsers(data.users);
            setDetectMessage(`Found ${data.users.length} user(s)`);
        } else {
            setDetectedUsers([]);
            setDetectMessage('No users found. Send a message to the bot first, then try again.');
        }
    } catch {
        setDetectMessage('Detection failed');
    }
};

// UI中添加引导文本
<p className="text-xs text-muted-foreground">
    Only these Telegram users can interact with the bot. Leave empty to allow everyone. Send a message to the bot first, then
    click Detect to auto-discover user IDs.
</p>
{detectMessage && detectedUsers.length === 0 && <p className="text-xs text-muted-foreground mt-1">{detectMessage}</p>}
```

### 问题 3: 本地数据源利用不充分

**文件**: `electron/server.ts`

**问题**：系统中已有多种本地数据源包含用户信息（人员配置文件、机器人状态文件、聊天日志），但检测功能完全没有利用这些数据。

**修复**：实现了三个本地数据源的检测逻辑：

```typescript
// 修复代码 - 多本地数据源整合
// Source 1: People profiles with telegram_id
const peopleDir = path.join(os.homedir(), '.config', 'alma', 'people');
if (fs.existsSync(peopleDir)) {
    for (const file of fs.readdirSync(peopleDir).filter(f => f.endsWith('.md'))) {
        const content = fs.readFileSync(path.join(peopleDir, file), 'utf-8');
        const tidMatch = content.match(/telegram_id:\s*"?(\d+)"?/);
        // ...解析用户信息
    }
}

// Source 2: Telegram bot state file
const stateFile = path.join(os.homedir(), '.config', 'alma', 'groups', 'telegram-state.json');
// ...解析状态文件中的用户信息

// Source 3: Private chat logs directory
const chatsDir = path.join(os.homedir(), '.config', 'alma', 'chats');
// ...从聊天日志文件名推断用户ID
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `aa0606be` | **主要修复**：重构检测逻辑，实现多数据源降级方案，添加用户引导和状态反馈 |
| `ec6bd039` | 版本发布：v0.0.564 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能不可用** | 高 | 检测按钮无法返回有效结果，用户无法自动发现用户ID |
| **配置困难** | 中 | 用户需要手动获取和输入 Telegram 用户ID |
| **用户体验差** | 中 | 缺少引导说明，用户不知道如何正确使用功能 |
| **首次配置受阻** | 中 | 新用户配置 Telegram 集成时遇到障碍 |

## 经验教训

### 1. 设计具有容错性的数据获取策略

依赖单一外部API获取关键数据是不可靠的。应该设计多层降级方案，充分利用本地可用数据源。

**行动项**: 审查所有依赖外部API的功能，为关键功能添加本地数据降级方案。

### 2. 提供清晰的用户引导和状态反馈

功能性按钮应该明确告诉用户：如何使用、当前状态、以及失败时的建议操作。

**行动项**: 建立UI反馈设计规范，确保所有交互元素都有适当的状态反馈。

### 3. 充分利用现有数据资产

在添加新功能时，应该全面评估系统中已有的相关数据源，避免重复收集数据。

**行动项**: 建立数据源映射文档，帮助开发者了解可用的数据源。

## 预防措施

### 短期

- [ ] 添加 Telegram 检测功能的单元测试覆盖
- [ ] 审查其他依赖外部API的功能，识别类似风险
- [ ] 为所有设置页面的交互按钮添加状态反馈

### 长期

- [ ] 实现统一的数据源管理框架，支持多源降级
- [ ] 建立用户引导文案的设计系统和审查流程
- [ ] 添加集成测试覆盖关键配置流程

## 相关文档

- `electron/server.ts` - 后端检测API实现，多数据源整合逻辑
- `src/components/settings/TelegramSettings.tsx` - 前端设置页面，用户界面和状态管理
- `package.json` - 版本管理
- `package-lock.json` - 依赖锁定文件