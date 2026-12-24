# Postmortem: 聊天上下文信息展示调整

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-243 |
| **严重级别** | P2 - 中等 (用户界面体验问题) |
| **影响范围** | 所有查看聊天消息的上下文信息（注入的记忆、工具、技能）以及展开纯思考（pure-thinking）活动段的用户 |
| **发生时间** | 2026-09-16 00:59:49 ~ 2026-09-16 01:38:55 |
| **持续时间** | 约 39 分钟（两个修复提交的间隔） |
| **修复 Commits** | 2 个 |

## 事故描述

在聊天界面中，AI 助手消息上方长期显示一行 "X memories · Y tools · Z skills" 的统计信息，该信息原用于展示在请求发出前注入到上下文中的记忆、工具和技能。该行为存在以下问题：

1. **元数据当作正文展示**：该统计信息并不是 AI 的回复内容，而是上下文注入的元数据，却永久固定显示在每条助手消息的正文上方，造成视觉噪声，且容易让用户误以为这是回复的一部分。
2. **悬浮层视口裁剪**：将上下文统计信息移入 hover 工具条的 more-menu 后，新引入的 "Context" 悬浮层使用固定 `max-height: min(360px, calc(100vh-24px))` 并相对菜单项居中定位。当上下文列表很长时，悬浮层底部内容被视口边缘裁切，用户无法看到完整的上下文信息。
3. **纯思考活动段重复文案**：在纯思考（所有阶段均为 thinking）的活动段展开时，时间线时间轴中重复显示了与头部相同的 "Thought for Ns" 标题，造成信息重复。

该事故属于 UI/UX 层面的功能缺陷，未造成数据丢失或安全风险，但明显影响了用户对上下文信息的获取和整体界面整洁度。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-16 00:59:49 | 将注入上下文统计信息移出消息正文，放入 more-menu 的 Context 悬浮层 | `83f364d4` |
| 2026-09-16 01:38:55 | 修复 Context 悬浮层视口内定位与高度限制；移除纯思考段重复标题 | `b337d16d` |

## 根因分析

### 问题 1: 上下文统计信息被作为永久头部渲染在消息正文中

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：`showToolsMemoriesIndicator` 条件为真时，会在每条助手消息正文上方渲染一行统计信息。该行由 `ContextInjectIcon` 加上记忆、工具、技能的数量组成，并通过 Tooltip 提供详情。这段 UI 从设计上把**元数据**当作了**正文内容**的一部分，导致消息顶部始终有一行额外信息，干扰用户阅读真实的 AI 回复。该统计信息在消息流中固定存在，不随消息状态变化而隐藏，造成持久的视觉杂乱。

```typescript
// 问题代码 - 永久头部渲染上下文统计信息
const showToolsMemoriesIndicator =
    message.message.role === 'assistant' &&
    ((autoSelectedTools && autoSelectedTools.length > 0) ||
        (autoSelectedSkills && autoSelectedSkills.length > 0) ||
        (displayMemories && displayMemories.length > 0));

{showToolsMemoriesIndicator && !messageContentEmpty && (
    <div className="flex h-8 items-center gap-2.5 text-sm text-muted-foreground">
        <span className="flex size-6 shrink-0 items-center justify-center">
            <ContextInjectIcon className="size-3" />
        </span>
        <span className="flex min-w-0 items-center gap-2 truncate">
            {displayMemories && displayMemories.length > 0 && (
                <Tooltip>
                    <TooltipTrigger asChild>
                        <span className="cursor-help transition-colors hover:text-foreground">
                            {t('chat.memory.retrievedCount', { count: displayMemories.length })}
                        </span>
                    </TooltipTrigger>
                    <TooltipContent>...</TooltipContent>
                </Tooltip>
            )}
            {autoSelectedTools && autoSelectedTools.length > 0 && ...}
            {autoSelectedSkills && autoSelectedSkills.length > 0 && ...}
        </span>
    </div>
)}
```

**修复**：完全移除了消息正文中的统计信息头部，并将其重构为 more-menu 中的 "Context" 悬浮层。`usagePopoverPosition` 状态增加 `kind` 字段以区分 `'usage'` 和 `'context'` 两种悬浮层。上下文数据（记忆、工具、技能）统一通过 `contextCounts` 汇总，在菜单项上显示数量摘要，并在悬浮层中展示详细列表。

```typescript
// 修复代码 - 将上下文信息放入 more-menu 的 Context 悬浮层
const contextMemories = retrievedMemories?.length ? retrievedMemories : usedMemories;
const contextTools = autoSelectedTools?.length ? autoSelectedTools : message.metadata?.autoSelectedTools || [];
const contextSkills = useMemo(() => {
    const ids = autoSelectedSkills?.length ? autoSelectedSkills : message.metadata?.autoSelectedSkills || [];
    return ids.map(id => enabledSkills.find(s => s.id === id)?.name || id);
}, [autoSelectedSkills, message.metadata?.autoSelectedSkills, enabledSkills]);
const hasContext = !isUser && (contextMemories.length > 0 || contextTools.length > 0 || contextSkills.length > 0);
const contextCounts = [
    contextMemories.length > 0 && t('chat.memory.retrievedCount', { count: contextMemories.length }),
    contextTools.length > 0 && t('chat.tools.selectedCount', { count: contextTools.length }),
    contextSkills.length > 0 && t('chat.skills.selectedCount', { count: contextSkills.length }),
].filter((label): label is string => typeof label === 'string');
```

---

### 问题 2: 悬浮层最大高度受限且居中定位导致内容被视口裁切

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：more-menu 的悬浮层使用 `transform: translateY(-50%)` 相对菜单项居中定位，且 `max-height` 被限制为 `min(360px, calc(100vh-24px))`。当上下文列表内容高度超过 360px 时，悬浮层最多只能显示 360px 高度，并且由于居中定位，超出部分可能超出视口顶部或底部，造成内容被视口边缘裁切，用户无法滚动查看底部信息，视觉上像是被裁剪了。

```typescript
// 问题代码 - 固定 360px 最大高度且不进行视口碰撞调整
className="fixed z-[2100] w-[240px] max-h-[min(360px,calc(100vh-24px))] overflow-y-auto ..."
style={{
    top: usagePopoverPosition.top,
    left: usagePopoverPosition.left,
    transform: 'translateY(-50%)',
}}
```

**修复**：将 `max-height` 改为 `calc(100vh-24px)`，允许悬浮层在视口内尽可能展开。同时新增一个 `useLayoutEffect`，在悬浮层绘制后通过 `getBoundingClientRect()` 测量其实际位置，如果在视口顶部/底部超出 `gap`（12px）则计算偏移量并调整 `top`，确保悬浮层始终完整位于视口内。

```typescript
// 修复代码 - 允许高度增长至视口，并在绘制后调整位置
className="fixed z-[2100] w-[240px] max-h-[calc(100vh-24px)] overflow-y-auto ..."
style={{ top: usagePopoverPosition.top, left: usagePopoverPosition.left, transform: 'translateY(-50%)' }}

useLayoutEffect(() => {
    if (typeof window === 'undefined' || !usagePopoverPosition || !usagePopoverRef.current) return;
    const gap = 12;
    const rect = usagePopoverRef.current.getBoundingClientRect();
    let delta = 0;
    if (rect.top < gap) delta = gap - rect.top;
    else if (rect.bottom > window.innerHeight - gap) delta = window.innerHeight - gap - rect.bottom;
    if (Math.abs(delta) < 0.5) return;
    setUsagePopoverPosition(prev => (prev ? { ...prev, top: prev.top + delta } : prev));
}, [usagePopoverPosition]);
```

---

### 问题 3: 纯思考活动段重复显示 "Thought for Ns" 文案

**文件**: `src/components/ai-elements/activity-segment.tsx`

**问题**：在活动段（`ActivitySegment`）的时间线展开视图中，对于所有阶段均为 `thinking` 的"纯思考"段，渲染逻辑在每个 `phase.kind === 'thinking'` 的时间线项下都生成了 `phaseLabel(phase, false, secondsForThinkingPhase(phase))`。然而，纯思考段的头部已经显示了一次 "Thought for Ns" 标题，时间线中再次出现同样的标题，导致同一信息重复展示两遍，造成视觉冗余和用户困惑。

```typescript
// 问题代码 - 纯思考段下，时间线中再次渲染思考标题
{phases.map((phase, i) => {
    if (phase.kind === 'thinking') {
        const label = phaseLabel(phase, false, secondsForThinkingPhase(phase));
        return (
            <div key={`${segmentKey}-tl-${i}`} className="space-y-1">
                {/* ... 重复的 "Thought for Ns" ... */}
            </div>
        );
    }
})}
```

**修复**：在渲染时间线项时，增加 `!allThinking` 条件判断。当 `allThinking` 为 `true`（即所有阶段均为思考）时，跳过时间线中对思考阶段的标题渲染，避免与头部标题重复。

```typescript
// 修复代码 - 纯思考段的头部已显示标题，时间线不再重复
// 纯思考段的头部已显示 "Thought for Ns"；下方时间线不再重复标题
if (phase.kind === 'thinking' && !allThinking) {
    const label = phaseLabel(phase, false, secondsForThinkingPhase(phase));
    return (
        <div key={`${segmentKey}-tl-${i}`} className="space-y-1">
            {/* ... */}
        </div>
    );
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `83f364d4` | fix(chat): injected-context tally leaves the message body for the more-menu — 将注入上下文统计信息移出消息正文，改为 more-menu 中的 Context 悬浮层 |
| `b337d16d` | fix(chat): context flyout stays inside the viewport; pure-thinking rail drops its duplicate caption — 修复 Context 悬浮层视口内定位与高度限制；移除纯思考段重复标题 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉噪声** | 中 | 每条助手消息上方固定显示一行元数据统计，干扰正文阅读 |
| **信息混淆** | 中 | 用户可能将 "X memories · Y tools · Z skills" 误认为 AI 回复的一部分 |
| **内容裁切** | 中 | 长上下文列表的悬浮层被视口边缘裁切，用户无法查看完整的记忆/工具/技能详情 |
| **重复信息** | 低 | 纯思考段展开后同一标题出现两次，造成轻微困惑 |

## 经验教训

### 1. 元数据与消息正文必须分离

上下文注入统计信息（记忆、工具、技能）本质上是请求的元数据，不应占据消息正文的视觉层级。将其嵌入正文会导致信息架构混乱，用户难以区分什么是 AI 的回复内容、什么是系统注入的辅助信息。正确的做法是将元数据收纳到次级操作（如 hover 工具条、more-menu）中，按需展开。

**行动项**: 审查其他消息组件（如用户消息、系统提示）中是否存在类似将元数据内嵌正文的情况，并统一收归到次级菜单。

### 2. 悬浮层定位必须考虑动态高度与视口边界

使用 `transform: translateY(-50%)` 配合固定 `max-height` 是最常见的浮层裁剪原因。悬浮层的内容高度可能动态变化（如上下文列表长度不同），固定高度限制会导致底部内容无法滚动或被视口裁切。应在绘制后测量元素实际尺寸和位置，并根据视口边界进行二次调整。

**行动项**: 建立悬浮层（Popover/Flyout）定位的统一规范，包括视口碰撞检测、动态高度计算和 `gap` 缓冲，并形成可复用的 Hook 或组件。

### 3. 条件渲染需要覆盖所有状态组合

`ActivitySegment` 组件在渲染时间线时未考虑 `allThinking = true` 时头部已显示思考时长的情况，导致重复标题。此类边界条件（全部阶段均为同一类型）容易被忽略，需要针对不同阶段组合进行充分的单元测试和视觉回归测试。

**行动项**: 为 `ActivitySegment` 组件编写覆盖 `allThinking`、混合阶段、空阶段等状态的单元测试，并纳入 CI 流程。

## 预防措施

### 短期

- [ ] 为消息组件的上下文信息展示添加快照测试，确保元数据不会重新出现在正文中
- [ ] 添加 E2E 测试覆盖长上下文列表的悬浮层在视口边缘的显示情况
- [ ] 为 `ActivitySegment` 组件添加单元测试，覆盖纯思考和混合阶段场景
- [ ] 审查现有悬浮层组件，统一替换为带视口碰撞检测的定位方案

### 长期

- [ ] 抽象出通用的 `useViewportAwarePosition` Hook，用于所有浮层组件的定位
- [ ] 建立 UI 组件库的设计规范，明确元数据展示的层级和交互模式
- [ ] 在组件库中增加自动视口检测的 Popover 基础组件，避免重复实现定位逻辑
- [ ] 引入视觉回归测试（如 Playwright snapshot）覆盖关键交互状态

## 相关文档

- `src/components/ChatMessageCard.tsx` - 主要修改：移除消息正文中的上下文统计头部，新增 more-menu 的 Context 悬浮层，以及悬浮层视口定位调整
- `src/components/ai-elements/activity-segment.tsx` - 修改纯思考活动段时间线渲染逻辑，避免重复标题
- `src/locales/en.json` - 英文文案调整（如有新增或移除的 i18n key）
- `src/locales/ja.json` - 日语文案调整
- `src/locales/zh.json` - 中文文案调整