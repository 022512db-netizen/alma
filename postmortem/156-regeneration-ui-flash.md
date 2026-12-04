# Postmortem: 重新生成时界面闪烁

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-156 |
| **严重级别** | P2 - 一般 (用户体验问题) |
| **影响范围** | 所有使用“重新生成” (regenerate) 功能的用户 |
| **发生时间** | 2026-07-18 |
| **持续时间** | 约 13 小时 |
| **修复 Commits** | 2 个 |

## 事故描述

当用户针对某条助手消息点击“重新生成”(Regenerate) 时，界面出现明显的三段式闪烁：该消息下方的对话先消失，紧接着瞬间重新出现，数秒后新版本送达时才真正消失并替换为新内容。这一行为严重破坏交互流畅感，让用户误以为操作失败或系统卡顿。问题根源有两处：一是重试流程错误地在空闲线程上调用了 `stopGeneration()`，触发了意料之外的线程状态广播并清除了重试 UI 状态；二是消息消失保护机制 (VanishGuard) 不了解重试语义，将重试期间合法移除的旧消息当作异常丢失而强制恢复。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-18 01:57 | 修复 VanishGuard 误恢复重试中的旧消息，引入重试豁免标记和 slot 替换的 pathDropped 记录 | `06cc12be` |
| 2026-07-18 14:53 | 修复空闲线程上的无意义 stopGeneration 调用导致的闪烁，在重试前仅当线程正在生成时才调用 stop | `14112c74` |

## 根因分析

### 问题 1: 空闲线程上的 stopGeneration 广播破坏重试状态

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：`retryAssistantMessage` 和 `retryFromConversationEnd` 两个重试回调在执行前无条件调用了 `chatThreadManager.stopGeneration(threadId)`。即使线程当前处于空闲（IDLE）状态，服务端的 stop 处理程序仍会广播 `thread_generating:false`——这是为解除陈旧“停止”按钮而故意设计的语义（参见 `ba6de015`）。该广播大约在重试开始后 50ms 到达 Chat 组件的 completion handler，导致其错误地将 `retryingMessageId` 清空，使刚才因重试而隐藏的消息重新显示出来，直至几秒后新版本真正抵达，造成“消失-闪回-再次消失”的视觉跳变。

```typescript
// 问题代码 (retryAssistantMessage 和 retryFromConversationEnd 内均有)
await chatThreadManager.stopGeneration(threadId).catch(() => {});
```

**修复**：在调用 `stopGeneration` 前检查 `isLoading` 状态，仅在线程确实处于生成状态时才发送停止指令。空闲线程不再触发无意义的广播，重试状态的清除仅由真正的完成或错误事件负责。

```typescript
// 修复代码
if (isLoading) {
    await chatThreadManager.stopGeneration(threadId).catch(() => {});
}
```

### 问题 2: VanishGuard 不了解重试语义，恢复已移除的旧消息

**文件**: `src/lib/threadStateLedger.ts`, `src/pages/Chat.tsx`, `src/components/ChatLayout.tsx`

**问题**：VanishGuard 是一个防止消息非预期消失的保护机制。当用户点击重新生成时，旧版本助手消息会在新版本生成并广播之前就从线程状态中移除。由于新旧版本之间存在数秒的时间窗，此时槽位连续性无法证明移除的合法性，VanishGuard 会将这些消息判定为“非法丢失”并立即恢复，导致刚隐藏的旧消息瞬间闪回——与问题 1 叠加，进一步加剧闪烁。

此前，`mergeMessageIntoThread` 在处理 slot 替换时也未将替换掉的版本及尾部截断的消息标记为 `pathDropped`，使得由编辑或重新生成触发的服务端权威移除也可能会被 VanishGuard 恢复。

```typescript
// 问题逻辑 (VanishGuard 中缺少重试豁免)
export function findIllegitimatelyLostMessages(prev, next) {
   // ... 
   if (isPathDropped(m.id)) return false;
   // 未检查是否正在重试
   // ...
}

// mergeMessageIntoThread 中缺少对 pathDropped 的记录
if (existingSlotIndex !== -1) {
   const updatedMessages = thread.messages.slice(0, existingSlotIndex);
   updatedMessages.push(messageWithSlotId);
   return { ...thread, messages: updatedMessages };
   // 被截断的消息未标记为 pathDropped
}
```

**修复**：
1. **引入 pendingReplacements 机制**：在 `threadStateLedger` 中新增 `markPendingReplacement` / `clearPendingReplacement` / `isPendingReplacement`。当重试开始时（`handleRetryStart`），调用 `markPendingReplacement(messageId)` 注册目标 ID；VanishGuard 检查到此标记后直接放行，不再认为消失非法。当重试完成或出错时，由相应的广播处理器清除标记，并附带 5 分钟 TTL 自清理。
2. **mergeMessageIntoThread 中记录 pathDropped**：在 slot 替换分支，将截断的所有消息（替换掉的旧版本及其后续尾部）标记为 `pathDropped`，确保服务端发起的合法移除不会被 VanishGuard 复活。
3. **改进 VanishGuard 日志**：将数组形式的日志改为字符串拼接，便于远程排查。
4. **精细控制 clearPendingReplacement 时机**：在 Chat 组件的“消息已不存在” effect 中刻意不清除标记，因为该 effect 与 VanishGuard 在同一 commit 内（且子组件先执行），过早清除会抵消豁免效果。清除仅在 completion/error 的广播回调中执行。

```typescript
// 新增字段与函数 (threadStateLedger.ts)
const pendingReplacements = new Map<string, number>();

export function markPendingReplacement(messageId: string): void { ... }
export function clearPendingReplacement(messageId: string): void { ... }
export function isPendingReplacement(messageId: string): boolean { ... }

// VanishGuard 内增加豁免
if (isPendingReplacement(m.id)) return false;

// mergeMessageIntoThread 记录 pathDropped
if (existingSlotIndex !== -1) {
    for (const droppedMessage of thread.messages.slice(existingSlotIndex)) {
        if (droppedMessage.id !== newMessage.id) {
            pathDropped.set(droppedMessage.id, Date.now());
        }
    }
    // ...
}

// Chat.tsx 重试开始处注册
const handleRetryStart = useCallback((messageId: string) => {
    if (messageId) {
        markPendingReplacement(messageId);
    }
    setRetryingMessageId(messageId);
    handleIsLoadingChange(true);
}, [...]);

// completion/error 处理中清除
setRetryingMessageId(prev => {
    if (prev) clearPendingReplacement(prev);
    return null;
});

// 避免在“消息不存在” effect 中清除
if (!messageStillExists) {
    // 故意不调用 clearPendingReplacement，由完成/错误回调或 TTL 负责
    setRetryingMessageId(null);
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `06cc12be` | 修复 VanishGuard 在重试时恢复旧消息的闪烁问题：引入 pendingReplacements 和 pathDropped 豁免逻辑，完善 slot 替换时的记录 |
| `14112c74` | 修复空闲线程上无意义的 stopGeneration 调用导致的重试状态清除：重试前仅在线程生成中时才调用 stopGeneration |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **界面闪烁** | 高 | 消息短暂消失并立即重新出现，视觉体验极差 |
| **操作困惑** | 中 | 用户难以判断重新生成是否已生效或卡住 |
| **重试延迟感知** | 低 | 闪烁可能被误认为性能瓶颈，尽管实际生成时间未变 |

## 经验教训

### 1. 避免在未知状态下产生副作用调用

许多 API 在设计时包含了“防呆”行为（如空闲线程也广播 `thread_generating:false` 以解锁 UI），但调用方若无条件触发，极易引发意外的状态回写。任何可能触发全局状态变更的操作（如 `stopGeneration`）都应严格基于当前上下文（如 `isLoading`）执行。

**行动项**：审查项目中所有调用 `stopGeneration` 或类似改变全局生成状态的方法，确保在调用前进行状态前置检查，并添加调用条件注释。

### 2. 全局防护机制必须感知业务上下文

VanishGuard 作为防止消息丢失的通用兜底机制，在重试、编辑、分支切换等合法移除场景下缺乏豁免通道，反而成为故障制造者。类似的基础防护层需要提供“意图注册”能力，让上层业务操作能临时关闭或跳过保护。

**行动项**：建立模式，为所有守护性机制（如状态校验、数据一致性检查）设计豁免接口，并在关键业务流程中主动注册。

### 3. 跨组件的时间顺序依赖需文档化

此次修复中刻意不在 `useEffect` 清理 pending replacement 标记，原因在于该 effect 与 VanishGuard 位于同一渲染提交且执行顺序为子组件优先。这种精妙的时间依赖若没有明确注释极易在未来重构中被破坏。

**行动项**：对包含执行顺序假设的逻辑添加详细注释，并在相关模块中增加集成测试以捕获顺序变化导致的问题。

## 预防措施

### 短期
- [ ] 为重试流程添加 E2E 测试，覆盖“选择消息 → 重新生成 → 无闪烁，旧消息持续隐藏直至新版本出现”的场景
- [ ] 审查 VanishGuard 触发日志，验证不存在其他合法移除被误报的情况
- [ ] 为 `stopGeneration` 所有调用点添加条件检查并添加代码注释说明

### 长期
- [ ] 抽象“用户意图操作”上下文，通过全局状态或 AsyncLocalStorage 传递至底层防护模块，使豁免逻辑更解耦
- [ ] 改进线程生成状态管理，考虑将 UI 状态（如重试中）与底层广播状态解耦，避免一个 `thread_generating:false` 冲突
- [ ] 建立消息生命周期与 UI 保护的规范文档，明确各类操作（重试、编辑、删除）对应的合法消息移除行为及保护器行为

## 相关文档

- `src/components/ChatMessageCard.tsx` - 重试按钮逻辑，修复 stopGeneration 调用条件
- `src/lib/threadStateLedger.ts` - 线程状态账本，VanishGuard 核心及新增 pendingReplacements、pathDropped 支持
- `src/lib/threadStateLedger.test.ts` - 针对再生豁免的新增测试
- `src/pages/Chat.tsx` - Chat 页面，重试开始/完成/错误事件处理，pendingReplacements 注册与清除
- `src/components/ChatLayout.tsx` - VanishGuard 日志输出优化及消息恢复逻辑