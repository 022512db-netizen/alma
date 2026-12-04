# Postmortem: 聊天消息发送时间提示与日期分隔修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-241 |
| **严重级别** | P3 - 轻微（界面体验问题） |
| **影响范围** | 所有使用聊天界面的用户，涉及消息发送时间与日期分隔符的渲染 |
| **发生时间** | 2026-09-15 22:32:25 ~ 22:36:53 (+0800) |
| **持续时间** | 约 4 分钟（修复窗口） |
| **修复 Commits** | 2 个 |

## 事故描述

聊天界面中消息发送时间的呈现与日期分隔逻辑存在多处体验缺陷。原实现将“日期变化分隔符”与“逐条消息发送时间”耦合在同一个组件中，导致线程第一条消息上方错误出现日期分隔线；同时每条消息始终显示一个小号时间戳，造成视觉噪音。用户若要查看完整发送时间，需要点击时间戳展开，操作不直观，且完整时间依赖浏览器原生 `title` 提示，响应慢、易被忽略，且未能显示到秒。

2026-09-15 通过两个修复提交完成了如下改进：

1. 将发送时间从常驻展示移至悬停工具栏，随复制、重试、编辑、更多操作一起出现；
2. 日期分隔线仅在实际跨天时显示，首条消息上不再出现分隔线；
3. 发送时间的完整提示改用应用内统一 `Tooltip`，完整格式包含星期、日期和秒。

该问题属于界面信息架构与视觉细节层面的轻微缺陷，未造成数据错误、功能阻塞或安全问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-15 22:32:25 | fix(chat): send time moves onto the hover toolbar; day divider only when the day actually changes | `ad9685c7` |
| 2026-09-15 22:36:53 | fix(chat): hovering the send time shows the full date and time in the app tooltip | `74897d68` |

## 根因分析

### 问题 1: `MessageTimeBoundary` 组件职责耦合，且将“首条消息”误判为“新的一天”

**文件**: `src/components/MessageTimeBoundary.tsx`

**问题**：

`MessageTimeBoundary` 原本同时承担了两个职责：
1. 在跨天消息之间渲染日期分隔线；
2. 为每条消息渲染一个可点击的时间按钮，用于展开完整发送时间。

更关键的是，日期分隔逻辑使用 `!previousDate` 判断是否为新的一天。当消息是线程第一条消息、没有 `previous` 时，`previousDate` 为 `null`，`!previousDate` 为 `true`，导致 `newDay` 被错误置为 `true`，从而在该消息上方渲染出日期分隔线，仿佛其前还有其他历史消息。同时，每条消息底部始终显示时间按钮，造成持续视觉噪音。

```typescript
// 问题代码
import { useState } from 'react';
import { localDateKey, messageSendTime } from '@/lib/conversationTime';
import { useI18n } from '@/hooks/useI18n';

export function MessageTimeBoundary({
    message,
    previous,
}: {
    message: { createdAt?: string; timestamp?: string };
    previous?: { createdAt?: string; timestamp?: string };
}) {
    const [expanded, setExpanded] = useState(false);
    const { getCurrentLanguage } = useI18n();
    const locale = getCurrentLanguage();
    const date = messageSendTime(message);
    if (!date) return null;
    const previousDate = previous && messageSendTime(previous);
    const newDay = !previousDate || localDateKey(previousDate) !== localDateKey(date);
    const full = date.toLocaleString(locale, { dateStyle: 'full', timeStyle: 'long' });
    return (
        <div className="mb-2 text-center text-[10px] text-muted-foreground/70">
            {newDay && (
                <div className="my-3 flex items-center gap-3">
                    <span className="h-px flex-1 bg-border/50" />
                    <time dateTime={localDateKey(date)}>{date.toLocaleDateString(locale, { dateStyle: 'long' })}</time>
                    <span className="h-px flex-1 bg-border/50" />
                </div>
            )}
            <button
                type="button"
                className="rounded px-2 py-0.5 hover:bg-muted focus-visible:outline-ring"
                title={full}
                aria-expanded={expanded}
                onClick={() => setExpanded(value => !value)}
            >
                <time dateTime={date.toISOString()}>
                    {expanded ? full : date.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' })}
                </time>
            </button>
        </div>
    );
}
```

**修复**：

修复后，`MessageTimeBoundary` 只负责日期分隔这一单一职责。组件不再渲染任何逐条消息时间按钮，也不再维护 `expanded` 状态。只有同时满足以下条件时才渲染日期分隔线：

- 当前消息存在有效的发送时间；
- 存在上一条消息；
- 上一条消息与当前消息不在同一天。

这从根本上避免了对首条消息的误判，并消除了每条消息下方的常驻时间按钮。

```typescript
// 修复代码
import { localDateKey, messageSendTime } from '@/lib/conversationTime';
import { useI18n } from '@/hooks/useI18n';

/**
 * Calendar divider between two consecutive messages sent on different days.
 * The first message of a thread gets none — a divider above nothing is just
 * noise. Per-message send times live on the card's hover toolbar instead.
 */
export function MessageTimeBoundary({
    message,
    previous,
}: {
    message: { createdAt?: string; timestamp?: string };
    previous?: { createdAt?: string; timestamp?: string };
}) {
    const { getCurrentLanguage } = useI18n();
    const locale = getCurrentLanguage();
    const date = messageSendTime(message);
    const previousDate = previous && messageSendTime(previous);
    if (!date || !previousDate || localDateKey(previousDate) === localDateKey(date)) return null;
    return (
        <div className="my-3 flex items-center gap-3 text-[10px] text-muted-foreground/70">
            <span className="h-px flex-1 bg-border/50" />
            <time dateTime={localDateKey(date)}>
                {date.toLocaleDateString(locale, { dateStyle: 'long' })}
            </time>
            <span className="h-px flex-1 bg-border/50" />
        </div>
    );
}
```

### 问题 2: 发送时间被固定在每条消息上，未纳入消息卡片悬停工具栏

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：

在原实现中，逐条消息发送时间通过 `MessageTimeBoundary` 下的按钮始终展示。这使时间信息成为聊天流的固定“装饰性噪音”，而不是在需要时按需出现的上下文信息。用户滚动会话时，每条消息都会看到时间，干扰了真正有意义的对话内容读取。

**修复**：

修复后，发送时间被移动到消息卡片的悬停工具栏中。对于用户消息，时间显示在复制/重试/编辑/更多操作工具栏的左侧；对于 AI 消息，时间显示在工具栏的右侧。由于工具栏本身随悬停显示，发送时间也随之按需出现，不再常驻。

```typescript
// 修复代码（在 ad9685c7 中引入）
const sentAt = (() => {
    const date = messageSendTime(message);
    if (!date) return null;
    const locale = getCurrentLanguage();
    return {
        iso: date.toISOString(),
        short: date.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' }),
        full: date.toLocaleString(locale, { dateStyle: 'full', timeStyle: 'short' }),
    };
})();
const sentAtLabel = sentAt && (
    <time dateTime={sentAt.iso} title={sentAt.full} className="shrink-0 select-none px-1 text-[11px] tabular-nums">
        {sentAt.short}
    </time>
);
```

在渲染中：

```typescript
{isUser && sentAtLabel}
{hasMemories && (
    <Button ... />
)}
...
{!isUser && sentAtLabel}
```

这样，时间显示与消息操作在视觉上处于同一层级，不再干扰正常对话流。

### 问题 3: 发送时间完整提示依赖原生 `title`，响应慢且格式不完整

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：

`ad9685c7` 在将发送时间移到悬停工具栏后，完整时间通过 HTML 原生 `title` 属性呈现。原生 `title` 存在几个问题：

1. **响应慢**：浏览器通常需要悬停较长时间才弹出，移动端支持也不稳定；
2. **易被忽略**：样式由浏览器和操作系统决定，与应用 UI 不一致；
3. **格式不完整**：`full` 使用 `timeStyle: 'short'`，无法显示到秒，未满足“完整发送时间”的语义。

```typescript
// 问题代码（ad9685c7 之后、74897d68 之前）
const sentAt = (() => {
    ...
    return {
        iso: date.toISOString(),
        short: date.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' }),
        full: date.toLocaleString(locale, { dateStyle: 'full', timeStyle: 'short' }),
    };
})();
const sentAtLabel = sentAt && (
    <time dateTime={sentAt.iso} title={sentAt.full} className="shrink-0 select-none px-1 text-[11px] tabular-nums">
        {sentAt.short}
    </time>
);
```

**修复**：

`74897d68` 将原生 `title` 替换为应用内统一的 `Tooltip` 组件，并将 `timeStyle` 从 `'short'` 调整为 `'medium'`。`timeStyle: 'medium'` 通常包含秒级精度，配合 `dateStyle: 'full'` 可以显示完整星期、日期与精确到秒的时间。

```typescript
// 修复代码（74897d68）
const sentAt = (() => {
    ...
    return {
        iso: date.toISOString(),
        short: date.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' }),
        full: date.toLocaleString(locale, { dateStyle: 'full', timeStyle: 'medium' }),
    };
})();
const sentAtLabel = sentAt && (
    <Tooltip>
        <TooltipTrigger asChild>
            <time dateTime={sentAt.iso} className="shrink-0 cursor-default select-none px-1 text-[11px] tabular-nums">
                {sentAt.short}
            </time>
        </TooltipTrigger>
        <TooltipContent>{sentAt.full}</TooltipContent>
    </Tooltip>
);
```

## 复现步骤

1. 打开应用并进入任意聊天线程；
2. 观察线程第一条消息上方：原实现会错误显示日期分隔线；
3. 滚动消息列表：每条消息下方始终显示一个小号时间戳，形成视觉噪音；
4. 悬停时间戳：原生 `title` 提示出现缓慢，且只显示到分钟，无法查看秒级时间。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `ad9685c7` | fix(chat): send time moves onto the hover toolbar; day divider only when the day actually changes |
| `74897d68` | fix(chat): hovering the send time shows the full date and time in the app tooltip |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉噪音** | 低 | 每条消息始终显示发送时间，干扰核心对话内容阅读 |
| **误导性分隔** | 低 | 线程第一条消息上方错误出现日期分隔线，暗示此前还有历史消息 |
| **交互不一致** | 低 | 发送时间使用浏览器原生 `title` 提示，响应慢且样式与应用 `Tooltip` 不一致 |
| **信息不完整** | 低 | 完整时间格式未包含秒，用户无法查看精确发送时间 |
| **可发现性差** | 低 | 完整时间需点击按钮展开，而非悬停即可查看，操作路径不直观 |

## 经验教训

### 1. 组件应保持单一职责

`MessageTimeBoundary` 原本同时承担“日期分隔”和“逐条消息时间展示”两个职责，导致边界条件复杂化，并产生首条消息误判问题。组件职责越多，越容易出现语义混淆和 UI 噪音。

**行动项**: 将 `MessageTimeBoundary` 的职责收敛为“仅处理跨天分隔”，将发送时间展示移至消息卡片自身的悬停工具栏中。

### 2. 边界条件必须显式区分“无数据”与“条件不满足”

原逻辑使用 `!previousDate` 判断 `newDay`，但 `previous` 缺失可能表示首条消息，而不是日期发生变化。将“无上一条消息”与“跨天”混为一谈是导致首条消息出现分隔线的根本原因。

**行动项**: 在日期分隔组件中增加针对首条、同日、跨日三种场景的单元测试，已通过 `MessageTimeBoundary.test.tsx` 覆盖。

### 3. 交互提示应优先使用设计系统组件，而非原生 HTML 属性

原生 `title` 提示的延迟、样式和可访问性均不可控，且与应用内 `Tooltip` 体系脱节。统一使用 `Tooltip` 能提供一致的视觉和交互体验，并可以在完整时间中展示到秒级精度。

**行动项**: 全局排查原生 `title` 使用，逐步替换为统一的 `Tooltip` 组件。

## 预防措施

### 短期

- [ ] 补充并完善 `MessageTimeBoundary` 测试：首条消息、同日消息、跨日消息三种边界场景（已在 `ad9685c7` 加入）
- [ ] 全局搜索原生 `title` 属性，评估并替换为应用内 `Tooltip`
- [ ] 核对时间格式配置，确保完整时间包含秒级精度并符合本地化要求

### 长期

- [ ] 建立消息元信息展示规范：日期分隔符、悬停发送时间、时间本地化格式统一设计
- [ ] 将 UI 回归测试纳入 CI，覆盖消息列表中的首条、同日、跨日渲染场景
- [ ] 通过 ESLint 规则限制原生 `title` 使用，推动统一使用设计系统组件
- [ ] 在新组件评审中强化“单一职责”检查，避免一个组件承担过多展示与交互逻辑

## 相关文档

- `src/components/ChatMessageCard.tsx` - 消息卡片渲染、悬停工具栏与发送时间展示
- `src/components/MessageTimeBoundary.tsx` - 跨天日期分隔逻辑
- `src/components/MessageTimeBoundary.test.tsx` - 日期分隔边界条件测试
- `src/lib/conversationTime.ts` - 消息发送时间解析与本地化工具