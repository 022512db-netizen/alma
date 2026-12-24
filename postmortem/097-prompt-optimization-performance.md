# Postmortem: 提示词优化和性能改进

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-097 |
| **严重级别** | P2 - 性能问题 (上下文膨胀导致响应缓慢) |
| **影响范围** | 所有使用 Telegram、Discord、Feishu 集成的用户 |
| **发生时间** | 2026-03-08 |
| **持续时间** | 约 2 分钟 (连续修复) |
| **修复 Commits** | 2 个 |

## 事故描述

系统在每次 AI 对话轮次中都会向系统提示词注入完整的人员档案列表、群组成员列表和 Discord 频道列表。这种设计导致了严重的性能问题：

1. **上下文膨胀**：随着已知人员和群组数量增长，每轮对话的 token 消耗呈线性增长
2. **响应延迟**：大量冗余信息被反复发送给 AI，造成不必要的处理开销
3. **资源浪费**：每次对话都携带 50-200+ 额外 tokens，即使用户并不需要这些信息
4. **可扩展性问题**：系统无法支持大量用户和群组，性能会随规模恶化

这种"预加载所有信息"的方式违背了按需查询的原则，应该改为 CLI 命令驱动的动态查询模式。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 03-08 14:32 | 修复群组和频道列表注入 | `b3d4bd3d` |
| 03-08 14:34 | 修复人员档案列表注入 | `cc61f002` |

## 根因分析

### 问题 1: 人员档案列表无条件注入

**文件**: `electron/channels/discord-bridge.ts`, `electron/channels/feishu-bridge.ts`, `electron/channels/message-bridge.ts`

**问题**：三个聊天桥接服务都会读取 `~/.config/alma/people/*.md` 中的所有人员档案，并将摘要信息注入到每个系统提示词中，造成 token 消耗随人员数量线性增长。

```typescript
// 问题代码 - Discord Bridge
const files = fs.readdirSync(profileDir).filter((f: string) => f.endsWith('.md'));
const summaries: string[] = [];
for (const f of files) {
    const name = f.replace('.md', '');
    const content = fs.readFileSync(path.join(profileDir, f), 'utf-8').trim();
    if (content) {
        const firstLine = content.split('\n')[0].substring(0, 80);
        const lineCount = content.split('\n').filter((l: string) => l.trim()).length;
        const avatarPath = path.join(profileDir, `${name}.avatar.jpg`);
        const hasAvatar = fs.existsSync(avatarPath);
        const avatarHint = hasAvatar ? ` [avatar: ${avatarPath}]` : '';
        summaries.push(`- ${name}: ${firstLine} (${lineCount} lines${avatarHint} — use \`alma people show ${name}\` for full profile)`);
    }
}
if (summaries.length > 0) {
    peopleContext = `\n\nKNOWN PEOPLE (summaries — run \`alma people show <name>\` to see full profile before responding to someone):\n${summaries.join('\n')}`;
}
```

**修复**：改为只注入总数和 CLI 查询提示，对于 Telegram/Discord 还会包含当前发言人的档案（限制 500 字符）。

```typescript
// 修复代码 - Discord Bridge
const allFiles = fs.readdirSync(profileDir).filter((f: string) => f.endsWith('.md'));
const totalCount = allFiles.length;

// Try to find the current speaker's profile
const senderName = message.author?.username || message.author?.displayName || '';
let senderProfile = '';
for (const f of allFiles) {
    const name = f.replace('.md', '');
    if (name.toLowerCase() === senderName.toLowerCase()) {
        const content = fs.readFileSync(path.join(profileDir, f), 'utf-8').trim();
        if (content) {
            senderProfile = `\n\nCURRENT SPEAKER PROFILE (${name}):\n${content.substring(0, 500)}`;
        }
        break;
    }
}

peopleContext = `\n\nPEOPLE PROFILES — You know ${totalCount} people. Use CLI to look up profiles on demand:
- \`alma people list\` — list all known people
- \`alma people show <name>\` — read someone's full profile
When someone talks to you, check their profile if you need context about them.${senderProfile}`;
```

### 问题 2: 群组成员列表和频道列表完整注入

**文件**: `electron/server.ts`

**问题**：系统会读取 `~/.config/alma/groups/README.md` 的完整内容（包含所有群组的所有成员列表）和所有 Discord 频道列表，直接注入到系统提示词中。

```typescript
// 问题代码
const groupsDir = path.join(os.homedir(), '.config', 'alma', 'groups');
const readmePath = path.join(groupsDir, 'README.md');
if (fs.existsSync(readmePath)) {
    const readme = fs.readFileSync(readmePath, 'utf-8');
    groupListInfo = `\n\nTELEGRAM GROUPS DIRECTORY (auto-maintained at ~/.config/alma/groups/README.md):\n${readme}`;
} else if (fs.existsSync(groupsDir)) {
    const files = fs.readdirSync(groupsDir).filter(f => f.endsWith('.log'));
    const groupIds = [...new Set(files.map(f => f.split('_')[0]))].filter(id => id.startsWith('-'));
    if (groupIds.length > 0) {
        groupListInfo = `\n\nACTIVE TELEGRAM GROUPS — You are currently in these group chats:\n${groupIds.map(id => `- Chat ID: ${id} (use \`alma group history ${id}\` to see recent messages)`).join('\n')}\nUse \`alma group list\` for full details. Use \`alma group search <keyword>\` to search across all groups.`;
    }
}
```

**修复**：改为只提供 CLI 查询指令，不预加载任何群组或成员信息。

```typescript
// 修复代码
// Only tell Alma how to look up groups — don't inject the full directory into prompt
// (the README.md can grow unbounded as groups/members increase)
const groupListInfo = `\n\nTELEGRAM GROUPS — Use CLI to look up group info on demand:
- \`alma group list\` — list all groups with chat IDs and member counts
- \`alma group history <chatId> [limit]\` — read recent messages from a group
- \`alma group search <keyword>\` — search across all group logs
- \`cat ~/.config/alma/groups/README.md\` — full group directory with member lists
Do NOT memorize or cache group member lists — always query fresh when needed.`;
```

### 问题 3: Discord 频道列表冗余注入

**文件**: `electron/server.ts`

**问题**：扫描所有 Discord 日志文件并提取频道 ID，构建完整的活跃频道列表注入提示词。

```typescript
// 问题代码
const groupsDir = path.join(os.homedir(), '.config', 'alma', 'groups');
if (fs.existsSync(groupsDir)) {
    const files = fs.readdirSync(groupsDir).filter((f: string) => f.startsWith('discord_') && f.endsWith('.log'));
    const channelIds = [...new Set(files.map((f: string) => f.replace('discord_', '').split('_')[0]))];
    if (channelIds.length > 0) {
        discordListInfo = `\n\nACTIVE DISCORD CHANNELS — You are also connected to these Discord channels:\n${channelIds.map(id => `- Channel ID: ${id} (use \`alma discord send ${id} "message"\` to send)`).join('\n')}\nTo send to Discord: \`alma discord send <channelId> "message"\`. To DM: \`alma discord dm <userId> "message"\`.`;
    }
}
```

**修复**：完全移除 Discord 频道列表注入，依赖现有的 Discord 桥接文档。

```typescript
// 修复代码
// Same principle: don't inject channel lists into prompt — query on demand
const discordListInfo = '';
try {
    // Keep the try/catch structure but don't inject lists
    // Discord commands are documented in the Discord channel prompt section
} catch {
    // ignore
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `b3d4bd3d` | 停止向系统提示词注入群组/频道列表 |
| `cc61f002` | 停止向每个提示词注入所有人员档案 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **响应延迟** | 中 | 大量冗余信息导致 AI 处理时间增加 |
| **Token 消耗** | 中 | 每轮对话额外消耗 50-200+ tokens |
| **内存占用** | 低 | 重复读取文件系统造成不必要的 I/O |
| **扩展性限制** | 高 | 无法支持大规模用户和群组 |

## 经验教训

### 1. 避免预加载所有上下文信息

在设计 AI 系统时，**不要将所有可能相关的信息都预加载到提示词中**。应该采用按需查询的模式：
- 提供查询命令而不是完整数据
- 只在用户明确需要时才加载详细信息
- 考虑信息的时效性和相关性

**行动项**: 审查所有系统提示词，识别可以改为按需查询的信息块。

### 2. 上下文大小要考虑可扩展性

系统设计时必须考虑数据规模增长对性能的影响：
- 线性增长的 token 消耗是不可持续的
- 大型组织可能有数百个群组和联系人
- 提示词长度直接影响响应时间和成本

**行动项**: 建立提示词大小监控和告警机制。

### 3. 智能上下文注入策略

对于确实需要的上下文信息，应该智能选择：
- 当前发言人的档案比所有人的列表更有用
- 限制注入内容的长度（如 500 字符限制）
- 优先注入与当前对话直接相关的信息

**行动项**: 开发上下文相关性评分系统。

## 预防措施

### 短期

- [ ] 监控所有桥接服务的提示词长度
- [ ] 添加 token 消耗的性能测试
- [ ] 审查其他可能存在冗余注入的模块

### 长期

- [ ] 实现智能上下文管理系统
- [ ] 开发提示词模板优化工具
- [ ] 建立按需查询的统一接口

## 相关文档

- `electron/channels/discord-bridge.ts` - Discord 桥接服务主要修改
- `electron/channels/feishu-bridge.ts` - 飞书桥接服务优化
- `electron/channels/message-bridge.ts` - Telegram 桥接服务优化  
- `electron/server.ts` - 主服务器群组信息注入优化