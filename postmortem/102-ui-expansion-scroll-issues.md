# Postmortem: 用户界面展开和滚动异常

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-102 |
| **严重级别** | P2 - 中等 (用户体验问题) |
| **影响范围** | 使用任务工具(Task Tool)和子代理卡片的所有用户 |
| **发生时间** | 2026-03-10 |
| **持续时间** | 约 5 小时 |
| **修复 Commits** | 2 个 |

## 事故描述

用户在使用任务工具(Task Tool)时遇到了两个主要的用户界面异常问题：

1. **子代理卡片自动展开问题**：当用户手动折叠子代理卡片后，卡片会在流式生成过程中自动重新展开，违背了用户的操作意图
2. **滚动冲突问题**：在 AI 生成内容期间，当用户主动向上滚动查看历史消息时，新消息到达会强制将用户拉回到底部，造成滚动"打架"现象

这些问题严重影响了用户体验，特别是在长时间的 AI 生成过程中，用户无法稳定地控制界面状态。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 03-10 12:30 | 修复重复类成员 | `372aa4c1` |
| 03-10 17:28 | **主要修复**：子代理卡片展开和滚动冲突 | `0bd793ba` |

## 根因分析

### 问题 1: 子代理卡片忽略用户折叠意图

**文件**: `src/components/ai-elements/task-tool.tsx`

**问题**：组件的自动展开逻辑没有考虑用户的手动操作状态，每次流式更新或有新内容时都会强制展开卡片。

```typescript
// 问题代码
export const TaskToolBlock = memo(function TaskToolBlock({ part, subagentMessage, durationLabel }: TaskToolBlockProps) {
    const [isOpen, setIsOpen] = useState(false);
    
    // Auto-expand when streaming starts or when there are parts
    useEffect(() => {
        if (isStreaming || (subagentMessage?.message?.parts && subagentMessage.message.parts.length > 0)) {
            setIsOpen(true);
        }
    }, [isStreaming, subagentMessage?.message?.parts]);

    return (
        <Collapsible open={isOpen} onOpenChange={setIsOpen}>
```

**修复**：添加 `userCollapsedRef` 来追踪用户的手动折叠状态，实现状态记忆机制。

```typescript
// 修复代码
export const TaskToolBlock = memo(function TaskToolBlock({ part, subagentMessage, durationLabel }: TaskToolBlockProps) {
    const [isOpen, setIsOpen] = useState(false);
    // Track whether the user explicitly collapsed — once collapsed, don't auto-expand
    const userCollapsedRef = useRef(false);

    // Auto-expand when streaming starts or when there are parts,
    // but only if the user hasn't explicitly collapsed the card
    useEffect(() => {
        if (userCollapsedRef.current) return;
        if (isStreaming || (subagentMessage?.message?.parts && subagentMessage.message.parts.length > 0)) {
            setIsOpen(true);
        }
    }, [isStreaming, subagentMessage?.message?.parts]);

    // Reset the user-collapsed flag when streaming ends, so a new
    // streaming session on the same task can auto-expand again
    useEffect(() => {
        if (!isStreaming) {
            userCollapsedRef.current = false;
        }
    }, [isStreaming]);

    const handleOpenChange = useCallback((open: boolean) => {
        if (!open) {
            userCollapsedRef.current = true;
        }
        setIsOpen(open);
    }, []);

    return (
        <Collapsible open={isOpen} onOpenChange={handleOpenChange}>
```

### 问题 2: 新消息滚动与用户滚动冲突

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：新消息到达时的自动滚动逻辑没有检查用户是否已经暂停了自动滚动，导致在用户向上查看历史消息时被强制拉回底部。

```typescript
// 问题代码
// If messages were added and we were at bottom, scroll to bottom
if (currentLength > prevLength && isAtBottomRef.current) {
    requestAnimationFrame(() => {
        virtuaRef.current?.scrollToIndex(currentLength - 1, { align: 'end', smooth: false });
    });
}
```

**修复**：在滚动条件中添加 `autoScrollSuspendedRef.current` 检查，尊重用户的滚动状态。

```typescript
// 修复代码
// If messages were added and we were at bottom, scroll to bottom.
// Also respect autoScrollSuspended — if the user scrolled up during
// streaming, don't yank them back down when new messages arrive.
if (currentLength > prevLength && isAtBottomRef.current && !autoScrollSuspendedRef.current) {
    requestAnimationFrame(() => {
        virtuaRef.current?.scrollToIndex(currentLength - 1, { align: 'end', smooth: false });
    });
}
```

### 问题 3: Discord Bot 重复类成员

**文件**: `electron/channels/discord-bot.ts`

**问题**：类中存在重复定义的成员变量，可能导致编译警告和潜在的逻辑错误。

```typescript
// 问题代码
export class DiscordBot {
    private replyToMentions: boolean;
    private ignoreNonMentionMessages: boolean;
    
    // ... 其他代码 ...
    
    private replyToMentions: boolean;
    private ignoreNonMentionMessages: boolean;
```

**修复**：移除重复的类成员定义。

```typescript
// 修复代码
export class DiscordBot {
    private replyToMentions: boolean;
    private ignoreNonMentionMessages: boolean;
    
    // 移除重复定义
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `372aa4c1` | 修复 discord-bot.ts 中的重复类成员 |
| `0bd793ba` | 修复子代理卡片用户折叠后自动展开 + 生成期间滚动冲突 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **用户操作被覆盖** | 中 | 用户手动折叠的卡片会自动重新展开 |
| **滚动体验异常** | 中 | 查看历史消息时被强制拉回底部 |
| **操作效率降低** | 低 | 需要反复进行折叠和滚动操作 |
| **编译警告** | 低 | Discord Bot 重复成员可能导致编译问题 |

## 经验教训

### 1. 状态管理需要区分系统行为和用户意图

在设计自动行为时，必须考虑用户的显式操作。系统的便利功能不应该覆盖用户的明确选择。

**行动项**: 建立用户意图追踪的设计模式，为所有自动化 UI 行为添加用户状态检查。

### 2. 滚动行为需要协调多个状态

滚动相关的功能涉及多个状态变量的协调，包括位置状态、用户操作状态等，需要综合考虑。

**行动项**: 创建滚动行为的统一管理机制，避免不同逻辑之间的冲突。

### 3. 代码重复检测需要自动化

重复的类成员定义应该通过工具自动检测，而不是在运行时发现。

**行动项**: 配置 ESLint 规则检测重复的类成员和变量定义。

## 预防措施

### 短期

- [ ] 为所有自动展开/折叠的组件添加用户状态追踪
- [ ] 审查其他可能存在滚动冲突的组件
- [ ] 添加 ESLint 规则检测重复的类成员

### 长期

- [ ] 设计统一的用户意图管理系统
- [ ] 建立 UI 组件自动化行为的设计指南
- [ ] 实现滚动行为的集中管理机制

## 相关文档

- `src/components/VirtualizedMessageList.tsx` - 虚拟化消息列表滚动管理
- `src/components/ai-elements/task-tool.tsx` - 任务工具子代理卡片组件
- `electron/channels/discord-bot.ts` - Discord 机器人频道处理