# Postmortem: 聊天预生成状态闪烁问题修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-183 |
| **严重级别** | P2 - 一般 (用户体验降级) |
| **影响范围** | 所有在 AI 生成、重试、工具/技能分析阶段切换或等待消息的用户 |
| **发生时间** | 2026-08-01 00:39:07 ~ 2026-08-01 00:53:28 (+0800) |
| **持续时间** | 约 14 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

在聊天消息生成的生命周期中，多个视觉元素（输入指示器、工具/技能统计行、推理过程标记、orb 动画）在不同的异步事件之间出现了错误的共存或瞬时闪现，导致用户看到明显的 **UI 闪烁** 和 **布局跳动**。具体表现为：

1. **重试时两行重叠**：重试生成时，旧的打字指示器与新落地的助手消息行短暂同时存在，出现“两行闪烁”。
2. **统计行悬空闪烁**：助手消息刚出现时只有元数据而尚无实际内容，工具/记忆/技能的统计行渲染在空内容上方，紧接着打字指示器还在下方，形成双层闪光。
3. **“Selected N skills” 瞬间闪过**：生成开始前，分析阶段短暂输出的“已选择 N 个技能/记忆”等信息在打字指示器中瞬间出现又消失，只停留一帧，造成视觉噪点。
4. **工具/记忆行重复出现**：同一信息在推理头部与指示行重复展示，导致内容抖动。
5. **Liveness orb 过早显现**：微小的延迟间隔就会让 orb 动画闪现，破坏视觉流畅度。

所有这些问题都发生在 **预生成阶段**（工具分析、技能分析、记忆检索）到 **实际内容开始流式输出** 的过渡临界区，用户感受到的是毫无意义的瞬间闪烁，严重影响对话的连贯感和专业度。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-01 00:39 | 修复所有预生成状态闪烁：清除旧状态、移除计数芯片、增加 orb 延迟、移除重复指示行 | `bb533610` |
| 2026-08-01 00:44 | 修复统计行在空消息上显示的问题，等待真实内容出现后再展示 | `b93a55db` |
| 2026-08-01 00:53 | 修复重试时打字指示器与新助手行短暂共存的问题 | `352c10b6` |

> 注：三个提交均在半小时内完成，属于针对性热修复。

## 根因分析

### 问题 1: 打字指示器与新助手行短暂共存（重试场景）

**文件**: `src/pages/Chat.tsx`

**问题**：当用户重试一条消息时，`retryingMessageId` 被置位，使得打字指示器渲染条件中短路了“最后一条可见消息是否为 user”的检查。当重试的替换消息落地后，`retryingMessageId` 在一个 effect tick 之后才被清除。在这一 tick 内，新的助手消息行已经渲染（包含统计行和 live thinking 标签），同时旧的打字指示器仍挂载，导致两行同时可见，形成闪烁。

```typescript
// 问题代码（简化）
{(localIsLoading || retryingMessageId) &&
    visibleMessages.length > 0 &&
    (retryingMessageId || visibleMessages[visibleMessages.length - 1].message.role === 'user')
) && (
    <TypingIndicator ... />
)}
```

**修复**：取消 `retryingMessageId` 的短路效应，直接依赖最后一条可见消息的角色判断。在重试切片激活期间，可见的最后一条消息就是用户 Prompt，因此角色检查完全覆盖了重试场景。当新助手行出现时，最后一条消息角色变为 `assistant`，指示器立即卸载，与新行出现在同一渲染帧内，彻底消除重叠。

```typescript
// 修复代码
{((localIsLoading || retryingMessageId) &&
    visibleMessages.length > 0 &&
    visibleMessages[visibleMessages.length - 1].message.role === 'user') ||
isCompacting ||
compactionInfo ? (
    <TypingIndicator ... />
)}
```

### 问题 2: 统计指示行在空消息上方显示（空壳消息）

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：在重试或新生成时，助手消息行会立即插入到消息列表中，但其 `parts` 字段尚未到达。此时消息是一个“空壳”。之前的逻辑允许 `showToolsMemoriesIndicator` 在这种情况下直接渲染，导致工具/技能统计行悬浮在空白内容上方。同时下方的打字指示器还在运行，形成上下两层闪烁（统计行 + 打字指示器）。

```typescript
// 问题代码：没有检查消息内容是否为空
{showToolsMemoriesIndicator && (
    <div className="flex items-center gap-2 ...">
        {/* 记忆、工具、技能计数 */}
    </div>
)}
```

**修复**：引入 `messageContentEmpty` 变量，准确判断消息是否没有任何实际可渲染内容。将该变量同时用于：
- `showSketchingOrb`：只有空壳且流式传输中才显示 orb。
- `showToolsMemoriesIndicator`：显式屏蔽空壳消息，统计行必须与第一条真实内容一同出现，并从该消息的整个生命周期持续存在，不再消失。

```typescript
// 新增空内容判定
const messageContentEmpty =
    !groupedParts ||
    groupedParts.groups.length === 0 ||
    (groupedParts.groups.length === 1 &&
        groupedParts.groups[0].type === 'single' &&
        isTextPart(groupedParts.groups[0].part) &&
        !groupedParts.groups[0].part.text.trim());

// 修复后：空内容时不显示统计行
{showToolsMemoriesIndicator && !messageContentEmpty && (
    <div className="flex items-center gap-2 ...">
        {/* 记忆、工具、技能计数 */}
    </div>
)}
```

### 问题 3: 打字指示器中的瞬时统计信息闪烁

**文件**: `src/components/TypingIndicator.tsx`

**问题**：打字指示器中曾包含工具、技能、记忆的计数芯片（count chips），并尝试显示分析完成的结论性消息（如“已选择 3 个技能”）。这些分析阶段通常只持续几百毫秒，马上进入实际生成，因此这些统计信息在指示器中仅存在极短时间，必然表现为视觉闪烁。同时，结论性消息还有一个 2 秒的定时器来隐藏，进一步复杂化了状态，且仍无法避免闪烁。

```typescript
// 问题代码：显示计数芯片和结论性消息
{showMemoriesCount && (
    <Tooltip>
        <TooltipTrigger asChild>
            <span className="...">
                <Brain className="size-3" />
                {t('chat.memory.retrievedCount', { count: retrievedMemories!.length })}
            </span>
        </TooltipTrigger>
        ...
    </Tooltip>
)}
// ... 还有 showToolsCount、showSkillsCount 类似结构
```

**修复**：彻底移除打字指示器中的所有计数芯片和结论性消息的显示逻辑。指示器回归纯粹进度文本（“正在分析工具…”“思考中…”等），不再承担任何统计数据展示职责。这些信息的持久记录完全交由消息卡内部的统计指示行负责（见问题 4）。这样任何分析阶段的短暂产物都不会在预生成行中留下痕迹，从根本上杜绝闪烁。

```typescript
// 修复代码：无任何计数芯片，只显示进度文本
// 确定展示消息 — 仅显示进行中的状态，跳过结论性消息
let displayMessage: string;
if (isCompacting) {
    displayMessage = t('chat.autoCompact.compacting');
} else if (compactionInfo) {
    displayMessage = t('chat.autoCompact.compactedTitle');
} else if (memoryRetrievalStage === 'retrieving' && memoryRetrievalMessage) {
    displayMessage = t('chat.memory.retrieving');
} else if (skillAnalysisStage && skillAnalysisMessage && !isConclusiveSkillMessage) {
    displayMessage = skillAnalysisMessage;
} else if (toolAnalysisStage && toolAnalysisMessage && !isConclusiveToolMessage) {
    displayMessage = toolAnalysisMessage;
} else {
    displayMessage = t('chat.aiThinking');
}
```

### 问题 4: 工具/记忆指示行因推理出现而消失造成的闪烁

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：原先的 `showToolsMemoriesIndicator` 条件中包含 `!hasReasoningPart`，即一旦消息中出现了推理内容，统计行就会隐藏，改由推理头部（Reasoning header）来展示工具/记忆信息。这导致在推理开始流式传入的瞬间，统计行消失、推理头部出现，视觉上出现一次跳动和闪烁。

```typescript
// 问题代码：根据是否有推理部分来决定显示
const hasReasoningPart = useMemo(() => {
    const parts = message.message.parts;
    if (!parts) return false;
    return parts.some(isReasoningPart);
}, [message.message.parts]);

const showToolsMemoriesIndicator =
    message.message.role === 'assistant' &&
    !hasReasoningPart &&
    ((autoSelectedTools && autoSelectedTools.length > 0) ||
        (autoSelectedSkills && autoSelectedSkills.length > 0) ||
        (displayMemories && displayMemories.length > 0));
```

**修复**：移除 `hasReasoningPart` 条件判断，使统计行在整个消息生命周期内稳定存在。同时，在推理组渲染时，显式禁用其中的工具/记忆显示（`showToolsMemories = false`），避免信息重复出现。这样统计行一直留在消息顶部，推理内容在其下方展示，界面稳定无跳动。

```typescript
// 修复代码：统计行持久显示，不受推理内容影响
const showToolsMemoriesIndicator =
    message.message.role === 'assistant' &&
    ((autoSelectedTools && autoSelectedTools.length > 0) ||
        (autoSelectedSkills && autoSelectedSkills.length > 0) ||
        (displayMemories && displayMemories.length > 0));

// 推理组中不再重复显示统计信息
const showToolsMemories = false && isFirstReasoningGroup && isOriginalFirstPartReasoning;
```

### 问题 5: Liveness marker 过早出现

**文件**: `src/components/ai-elements/activity-segment.tsx`

**问题**：`ActivityOrb`（bite-loader 动画）被用作生成开始前的视觉锚点。然而在极短的异步间隙中（如几百毫秒），它也会被显示出来，造成瞬间闪过，破坏平滑的等待体验。

**修复**：为 `ActivityOrb` 的容器添加 CSS 类 `activity-orb-appear`，该规则实现一个 0.8 秒的透明度渐现门控，使得任何亚秒级的间隙都不会让 orb 显现，只有真正需要等待时才以平滑动画入场。

```typescript
// 修复代码：添加渐现类
export const ActivityOrb = ({ label }: { label: string }) => (
    <div className="activity-orb-appear flex h-8 items-center gap-2.5 text-muted-foreground">
        <spa ... />
    </div>
);
```

对应的 CSS 规则（未在 diff 中体现，commit 提到 0.8s opacity gate）确保了视觉稳定性。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `bb533610` | Kill every pre-generation status flash：核心修复，包含清除旧状态、移除计数芯片、持久化统计行、orb 渐现 |
| `b93a55db` | Stats indicator waits for real content：修补统计行在空壳消息上显示的问题 |
| `352c10b6` | Typing indicator yields the moment the replacement lands：消除重试时指示器与新消息重叠的最后一帧闪烁 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉闪烁** | 中 | 预生成阶段多个 UI 元素出现短暂的闪现和重叠 |
| **布局跳动** | 中 | 统计行消失/出现导致消息卡片高度变化，文本上下抖动 |
| **信息困惑** | 低 | 短暂出现“已选择 N 个技能”等字样但立即消失，让用户不确定发生了什么 |
| **体验降级** | 中 | 对话过程显得不够流畅和专业，尤其在频繁重试时 |

## 经验教训

### 1. 异步状态转换的临界区需要原子化设计

在生成生命周期的不同阶段（分析中 → 流式传输 → 完成），多个视觉组件共用异步传递的数据。如果这些组件的显隐条件基于互不协调的状态变量，就容易在临界区产生竞争，导致短暂共存或消失。应该采用单一的阶段状态机，并确保 UI 元素仅在明确的稳定状态下才改变可见性，避免“一帧闪现”。

**行动项**: 审查所有涉及 `isStreaming`, `retryingMessageId`, `toolAnalysisStage` 等状态的相交逻辑，构建清晰的阶段定义，并在组件树顶层协调显示条件。

### 2. 永远不要用短暂显示的 UI 来承载重要信息

分析结论（如选中的工具数量）如果在仅存在几百毫秒的 UI 元素中显示，必然沦为闪烁。重要信息应当只在持久存在的元素中呈现（如消息卡内部的统计行）。瞬时元素只应显示进度性质的文本。

**行动项**: 建立 UI 显示时长阈值规范：任何预计存在时间小于 1 秒的信息，必须合并到更持久的位置展示，或完全省略。

### 3. 空壳状态需明确防御

助手消息可能在还没有内容时就插入列表，其渲染必须考虑“空壳”情况。统计行、动画、占位符等不应在无内容时渲染，否则会造成悬空 UI 和二次闪烁。

**行动项**: 对消息流中可能出现的空内容状态创建类型定义，并在视觉组件中统一使用 `messageContentEmpty` 等检查进行防御。

### 4. 视觉回归测试需覆盖异步临界场景

这类闪烁问题在正常开发流程中不易察觉，因为它们依赖精确的时序。应当为消息生成的关键路径建立 E2E 或视觉回归测试，专门模拟快速的状态转换和重试操作。

**行动项**: 添加 Playwright/Cypress 测试用例，覆盖：发送消息后立即重试、快速连续重试、在分析阶段中断连接等场景，并用 `percy` 或截图对比检查 UI 稳定性。

## 预防措施

### 短期

- [ ] 审查所有 `TypingIndicator`, `ChatMessageCard` 相关的显示条件，确保无其他潜在的一帧闪烁
- [ ] 为 `ActivityOrb` 的渐现动画添加 e2e 测试，验证亚秒间隙不出现
- [ ] 添加 ESLint 规则，禁止在生命周期短暂的组件中使用基于异步状态的“已选择N个”计数展示

### 长期

- [ ] 将聊天生成生命周期建模为显式状态机（IDLE → ANALYZING → STREAMING → COMPLETED），基于单一状态驱动所有 UI 变化
- [ ] 实施视觉回归测试套件，尤其是针对消息流中的加载、重试、错误恢复路径
- [ ] 设计统一的“首次内容绘制”回调，使统计行、骨架屏等精确跟随实际内容出现，而非依赖启发式 `parts` 检查

## 相关文档

- `src/pages/Chat.tsx` — 聊天主页面，打字指示器显示条件修复
- `src/components/ChatMessageCard.tsx` — 消息卡片，统计行持久化与空内容防御
- `src/components/TypingIndicator.tsx` — 打字指示器，移除计数芯片与瞬时信息
- `src/components/ai-elements/activity-segment.tsx` — Orb 动画组件，渐现门控
- `src/index.css` — 新增 `activity-orb-appear` 样式规则（commit `bb533610` 涉及）