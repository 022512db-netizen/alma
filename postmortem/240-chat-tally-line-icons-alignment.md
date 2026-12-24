# Postmortem: 聊天消息统计行图标与对齐修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-240 |
| **严重级别** | P3 - 一般（视觉/用户体验缺陷，无数据或功能损失） |
| **影响范围** | 所有查看聊天消息卡片中「记忆 / 工具 / 技能统计行」的用户 |
| **发生时间** | 2026-09-15 22:42:00 ~ 2026-09-15 22:59:42 |
| **持续时间** | 约 18 分钟 |
| **修复 Commits** | 6 个 |

## 事故描述

在聊天消息卡片中，每条 AI 回复上方会显示一行安静的元信息统计，例如：

```
5 memories · 3 tools · 3 skills
```

该行用于向用户说明本轮对话在发起请求前自动选中的记忆、工具与技能。它本应是活动头部「Thought for 1s」之下的辅助信息，但实际存在两类明显问题：

1. **对齐问题**：统计行未采用活动头部已有的排版网格。它原先是 `text-xs` 且带 `mb-2` 下边距的短行，既没有与上方 32px 高的活动头部共享垂直节奏，也没有独立的图标列。同时，每个文本段内部嵌入的图标把文字列推离了头部文字列的起点，导致「5 memories」与上方的「Thought」在水平方向上明显错位。

2. **图标语义问题**：统计行前导图标在短时间内经历了多次替换：从 `Brain / Wrench / Wand2` 条件切换，到 `Blocks`，再到 `SlidersHorizontal`，最终改为 `Import`。其中 `Brain` 与思考阶段头像使用的图标重复，容易让用户误以为统计行是“思考内容”的重复展示。自定义的 `ContextInjectIcon` 图标路径本身也被误读为“汉堡菜单”，而非“导入 / 注入上下文”。

该问题不涉及数据安全或功能故障，但影响信息层级的清晰度和视觉一致性，属于需要修复的体验缺陷。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-15 22:42:00 | 将统计行高度对齐到活动头部的 h-8 垂直节拍 | `60308193` |
| 2026-09-15 22:44:42 | 统计行共享活动头部的图标列与文本列 | `66668640` |
| 2026-09-15 22:46:00 | 将统计行前导图标从 Brain/Wrench/Wand2 换成 Blocks | `89072af5` |
| 2026-09-15 22:47:07 | 统计行改用 Composer 的 Capabilities 图标 SlidersHorizontal | `619aba9c` |
| 2026-09-15 22:48:03 | 统计行改用 Import 图标，表达“请求前拉入上下文” | `4d18ee63` |
| 2026-09-15 22:59:42 | 修正 ContextInjectIcon 为段落型线条与 Lucide 比例 | `1ef5d1b7` |

## 根因分析

### 问题 1：统计行未纳入活动头部的垂直节奏

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：统计行最初使用 `text-xs text-muted-foreground/70 mb-2`。上方活动头部是 32px 高的 `h-8` 行，而统计行文字只有约 13px 高，再加上 8px 的下边距，两条线之间没有形成统一的垂直节拍。

```typescript
// 问题代码（修复前）
className={cn(
    'flex items-center gap-2 text-xs text-muted-foreground/70 mb-2',
    isStreaming && 'result-settle-in'
)}
```

**修复**：移除 `mb-2`，并给统计行设置与活动头部相同的 `h-8` 行高，使两条线坐在同一垂直节奏上。

```typescript
// 修复代码（60308193 之后）
className={cn(
    'flex h-8 items-center text-xs text-muted-foreground/70',
    isStreaming && 'result-settle-in'
)}
```

**Commit**: `60308193`

---

### 问题 2：统计行未复用活动头部的图标列和文本列

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：即使行高统一为 `h-8`，统计行的文本左边缘仍然没有与活动头部的「Thought」文本列对齐。原因是统计行没有像活动头部那样提供独立的 `size-6` 图标列，而是把 `Brain`、`Wrench`、`Wand2` 等小图标塞进每个文本段内部，导致文字列被内联图标推离标准列起点。

```typescript
// 问题代码（66668640 之前）
<div className={cn('flex h-8 items-center text-xs text-muted-foreground/70', ...)}>
    <span className="flex min-w-0 items-center gap-2 truncate">
        {displayMemories && ... (
            <span className="inline-flex items-center gap-1 cursor-help transition-colors hover:text-muted-foreground">
                <Brain className="size-3" />
                {t('chat.memory.retrievedCount', { count: displayMemories.length })}
            </span>
        )}
        ...
    </span>
</div>
```

**修复**：引入活动头部使用的相同布局变量：`gap-2.5`、`text-sm`，并单独提供 `size-6` 图标列。每个文本段内部不再嵌入图标，从而保证「5 memories」与上方「Thought」从完全相同的 x 坐标开始。

```typescript
// 修复代码（66668640 之后）
<div className={cn('flex h-8 items-center gap-2.5 text-sm text-muted-foreground', ...)}>
    <span className="flex size-6 shrink-0 items-center justify-center">
        {/* 这里的图标在后续 commit 中继续调整 */}
        <Brain className="size-3" />
    </span>
    <span className="flex min-w-0 items-center gap-2 truncate">
        {displayMemories && ... (
            <span className="cursor-help transition-colors hover:text-foreground">
                {t('chat.memory.retrievedCount', { count: displayMemories.length })}
            </span>
        )}
        ...
    </span>
</div>
```

**Commit**: `66668640`

---

### 问题 3：统计行前导图标语义不明确，导致多次试错式替换

**文件**: `src/components/ChatMessageCard.tsx`

**问题**：统计行应该回答的问题是：“这一轮自动装备了什么？” 但最初使用 `Brain / Wrench / Wand2` 条件切换，其中 `Brain` 与思考阶段活动头像的图标相同，造成上下两条线看起来像同一件事说了两遍。后续先改为 `Blocks`，再改为 `SlidersHorizontal`，最后才确定为 `Import`。这说明在实现时没有先定义清楚图标的语义。

演变过程：

| 阶段 | 前导图标 | 含义判断 |
|------|---------|---------|
| `66668640` | `Brain / Wrench / Wand2` 条件切换 | 与思考头像重复，易误导 |
| `89072af5` | `Blocks` | 区分“装备”，但语义仍不准确 |
| `619aba9c` | `SlidersHorizontal` | 与 Composer Capabilities 动作一致，但更偏“设置” |
| `4d18ee63` | `Import` | 最终正确：表达“请求前拉入的上下文” |

```typescript
// 问题代码：Brain 与思考阶段头像重复
{displayMemories && displayMemories.length > 0 ? (
    <Brain className="size-3" />
) : autoSelectedTools && autoSelectedTools.length > 0 ? (
    <Wrench className="size-3" />
) : (
    <Wand2 className="size-3" />
)}
```

**修复**：去掉条件判断，改用固定 `Import` 图标。`Import` 的语义更准确：“这些内容是在请求发出之前就被拉入上下文的”，同时不会与思考阶段的 `Brain` 冲突。

```typescript
// 最终修复代码（4d18ee63 之后）
import { Import, ... } from '...';

<span className="flex size-6 shrink-0 items-center justify-center">
    <Import className="size-3" />
</span>
```

**Commits**: `89072af5`、`619aba9c`、`4d18ee63`

---

### 问题 4：ContextInjectIcon SVG 路径视觉上像汉堡菜单，箭头比例不协调

**文件**: `src/components/icons/ContextInjectIcon.tsx`

**问题**：`ContextInjectIcon` 的三条横线分别为 `M10 5h11`、`M10 12h11`、`M10 19h11`，三条线长度完全相同，视觉上像一个汉堡菜单，而不是“导入 / 注入上下文”的段落或文本行。此外箭头短线 `M2 12h5` 长度偏短，箭头与线的比例不像 Lucide 风格。

```typescript
// 问题代码：三条等长横线，像汉堡菜单
<path d="M10 5h11" />
<path d="M10 12h11" />
<path d="M10 19h11" />
<path d="M2 12h5" />
<path d="m4.5 9.5 2.5 2.5-2.5 2.5" />
```

**修复**：将三条线改为“段落式”右对齐不规则行：前两条线延伸到 x=21，第三条只到 x=17，营造真实文本段落参差不齐的右边缘；同时将箭头起始线从长度 5 增加到 6，箭头位置和比例更接近 Lucide 的线性图标风格。

```typescript
// 修复代码：第三行更短，形成段落式右边缘；箭头更灵动
{/* A paragraph, ragged-right like real text, not a hamburger. */}
<path d="M11 6h10" />
<path d="M11 12h10" />
<path d="M11 18h6" />
{/* The arrow lands on the middle line with a one-unit breath before it. */}
<path d="M2 12h6" />
<path d="m5 9 3 3-3 3" />
```

**Commit**: `1ef5d1b7`

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `60308193` | 将统计行高度对齐到活动头部的 h-8 垂直节拍 |
| `66668640` | 统计行共享活动头部图标列与文本列，移除内联图标 |
| `89072af5` | 将前导图标从 Brain/Wrench/Wand2 换成 Blocks |
| `619aba9c` | 将前导图标调整为 Composer 的 SlidersHorizontal |
| `4d18ee63` | 最终将前导图标改为 Import，表达上下文拉取 |
| `1ef5d1b7` | 修正 ContextInjectIcon 为段落型线条与 Lucide 比例 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉节奏不一致** | 中 | 统计行与上方活动头部行高、字号不匹配，视觉上脱节 |
| **水平对齐错位** | 中 | 内联图标使「5 memories」等文本列与上方「Thought」文字列起点不一致 |
| **图标语义误导** | 中 | Brain 与思考阶段头像重复，导致两行信息看起来像同一含义；后续多次替换影响认知稳定性 |
| **图标可读性问题** | 低 | ContextInjectIcon 被误认为汉堡菜单，影响图形识别 |
| **开发过程损耗** | 低 | 6 个连续补丁说明视觉设计缺乏前期评审，增加了提交与审查成本 |

## 经验教训

### 1. 图标语义应在编码前确定，而不是通过提交试错

统计行前导图标在 4 个 commit 中换了 4 次，从 `Brain/Wrench/Wand2` 到 `Blocks`、`SlidersHorizontal`，最后才稳定在 `Import`。这说明图标所表达的概念没有在设计阶段被明确。

**行动项**: 建立图标语义映射表，明确哪些图标用于哪些概念，避免重复使用同一个图标表达不同阶段或不同实体。

### 2. 同类 UI 片段必须复用统一的排版 tokens

统计行最初没有复用活动头部已有的 `h-8`、`gap-2.5`、`text-sm`、`size-6` 图标列等布局规范，导致水平和垂直对齐都不一致。视觉上的小差异，根源通常是没有遵循已有的设计系统。

**行动项**: 对与活动头部同级的元信息行进行抽象，复用相同的布局变量；新增组件时先查找是否已有类似排版规范。

### 3. 自定义 SVG 图标需要参考标准可视化比例

`ContextInjectIcon` 三条等长横线容易被理解为汉堡菜单，箭头比例也偏离了 Lucide 风格。自定义图标如果只求“有图标”，不考虑视觉惯例，会降低可读性。

**行动项**: 为自定义 SVG 图标增加视觉回归测试，并与 Lucide 线性图标进行同屏对比，确保线段长度、箭头比例和留白一致。

## 预防措施

### 短期

- [ ] 为聊天统计行与活动头部建立像素级对齐检查，确保图标列、文本列完全一致。
- [ ] 检查所有自定义 SVG 图标，优先替换为语义匹配的 Lucide 图标；无法替换时按 Lucide 风格调整路径。
- [ ] 在代码中移除对 `Brain` 等已有固定语义图标的临时复用，避免语义冲突。

### 长期

- [ ] 提取 `TallyLine` 或 `ActivityMetadataRow` 组件，封装 `h-8`、`gap-2.5`、`text-sm`、`size-6` 图标列等排版 tokens。
- [ ] 建立图标使用规范文档，禁止在不同语义场景下重复使用同一图标。
- [ ] 为关键 UI 行增加视觉回归测试，覆盖对齐、字体、图标列位置。

## 相关文档

- `src/components/ChatMessageCard.tsx` - 聊天消息卡片统计行与活动头部 UI
- `src/components/icons/ContextInjectIcon.tsx` - 上下文注入 / Import 图标 SVG 路径