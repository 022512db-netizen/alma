# Postmortem: 时间线索对话框对齐与紧凑布局修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-235 |
| **严重级别** | P2 - 中等（UI/UX 缺陷，无数据安全问题） |
| **影响范围** | 使用时间线索入口的所有用户，尤其是长历史、跨线程、跨设备导航场景 |
| **发生时间** | 2026-09-15 01:03 ~ 2026-09-15 01:45 |
| **持续时间** | 约 42 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

时间线索功能在上一轮视觉评审中被用户拒绝。初版截图暴露出两类问题：

1. **视觉对齐与布局缺陷**：结果列表采用左侧固定时间列的两列布局，日期标题、原文摘录与来源摘要没有共享同一条左边缘；未解析的时间线索显示无意义的破折号占位；未读红点通过负绝对定位悬挂在行外，结构脆弱；对话框强制使用 `h-[min(640px,82vh)]` 固定高度，不随内容收缩；脚注日期与说明文字处于不同基线。

2. **源消息定位不可靠**：点击时间线索打开源消息时，路由导航正确，但引用效果在延迟滚动执行前就把目标标记为已消费；加载/揭示重渲染会取消定时器，导致定位失败且无法重试。同时，命令式 `scrollToMessage` 只关闭了 Chat 的 follow 标志，没有禁用虚拟列表内部的 pin 门，导致跳转后又被拉回最新消息。跨线程导航时，初始位置依赖 URL 而非实际数据线程，容易与虚拟列表的初始底部挂载发生竞争。

本次修复严格限制在时间线索对话框布局与源消息滚动定位，不涉及后端、数据抓取、权限或数据安全。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-15 01:03:22 | 提交 `8476c184`，重构时间线索呈现与可靠源定位 | `8476c184` |
| 2026-09-15 01:45:53 | 提交 `f7d65c3f`，统一对话框对齐并紧凑布局 | `f7d65c3f` |

## 根因分析

### 问题 1：固定时间列导致多轴线内容不对齐

**文件**: `src/components/references/TimeCluesEntry.tsx`

**问题**：每条线索行使用固定宽度 `w-12` 的左侧时间列，日期标题、原文摘录和来源行分别从不同的水平位置开始。无时间线索的条目在左侧显示“仅日期”占位文本，造成视觉噪音。未读红点使用负绝对定位 `-left-3 top-[19px]` 悬挂在行容器外部，与行结构紧密耦合，任何布局调整都容易使其错位。

```tsx
// 问题代码：固定时间列 + 占位文本 + 负绝对定位未读点
<div className="group flex gap-3 rounded-lg py-3">
    <span className="w-12 shrink-0 pt-0.5 text-xs tabular-nums text-muted-foreground">
        {clue.time || t('timeClues.dateOnly')}
    </span>
    <div className="min-w-0 flex-1 text-left">
        ...
    </div>
</div>

<div key={clue.id} className="relative">
    {!clue.seen && clue.date === today.startDate && (
        <span
            className="absolute -left-3 top-[19px] size-1.5 rounded-full bg-red-500"
            aria-label={t('timeClues.unreadOne')}
        />
    )}
    <TimeClueRow ... />
</div>
```

**修复**：移除固定时间列，将时间移到元数据行右侧，并仅在 `clue.time` 存在时渲染 `<time>`，避免空占位。未读红点改为通过 `unread` prop 传入 `TimeClueRow`，在行首行内部渲染；否则渲染 `ArrowUpRight` 图标。这样日期标题、原文摘录、来源行和未读状态共享同一条内容轴线。

```tsx
// 修复代码：单轴内容 + 条件渲染时间 + 行内未读点
<button
    type="button"
    onClick={onOpen}
    className="flex w-full items-start gap-3 rounded-sm text-left outline-none focus-visible:ring-2 focus-visible:ring-ring"
>
    <span className="min-w-0 flex-1 break-words text-left text-sm leading-6">
        {timeClueExcerpt(clue)}
    </span>
    <span className="flex h-6 w-4 shrink-0 items-center justify-center">
        {unread ? (
            <span className="size-1.5 rounded-full bg-red-500" aria-label={t('timeClues.unreadOne')} />
        ) : (
            <ArrowUpRight
                size={14}
                className="text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100 motion-reduce:transition-none"
            />
        )}
    </span>
</button>
<div className="mt-1 flex items-start justify-between gap-4 text-xs leading-5 text-muted-foreground">
    <details className="min-w-0 flex-1">
        ...
    </details>
    {clue.time && <time className="shrink-0 tabular-nums">{clue.time}</time>}
</div>
```

### 问题 2：固定高度对话框迫使布局过度膨胀

**文件**: `src/components/references/TimeCluesEntry.tsx`

**问题**：`DialogContent` 使用 `h-[min(640px,82vh)]` 强制对话框保持固定高度，即使内容很少也会占用大量纵向空间。头部和说明区域使用了双重内边距，结果区域使用 `flex-1` 占满剩余高度，整体显得涣散且不紧凑。

```tsx
// 问题代码：强制固定高度 + 双重内边距
<DialogContent className="flex h-[min(640px,82vh)] max-w-[600px] flex-col overflow-hidden">
    <div className="flex shrink-0 items-start justify-between gap-4 px-6 pb-4 pt-6">
        ...
    </div>
    ...
    <div className="min-h-0 flex-1 overflow-y-auto px-6 py-4" aria-live="polite">
```

**修复**：将 `h-[min(640px,82vh)]` 改为 `max-h-[82vh]`，允许对话框按内容收缩，只限制最大高度。头部内边距从 `pt-6 pb-4` 收紧为 `pt-5 pb-3`，结果区域改为 `min-h-32 overflow-y-auto`，保证最小可读高度，但不再强制占满固定外壳。

```tsx
// 修复代码：自适应内容高度 + 紧凑内边距
<DialogContent className="flex max-h-[82vh] max-w-[600px] flex-col overflow-hidden">
    <div className="flex shrink-0 items-start justify-between gap-4 px-6 pb-3 pt-5">
        ...
    </div>
    ...
    <div className="min-h-32 overflow-y-auto px-6 py-4" aria-live="polite">
```

### 问题 3：源消息定位竞态与虚拟列表 pin 未完全解除

**文件**: `src/components/VirtualizedMessageList.tsx`、`src/lib/references/messageNavigation.ts`、`src/pages/Chat.tsx`

**问题**：命令式 `scrollToMessage` 在触发滚动时只设置了 `isAtBottomRef.current = false`，但没有设置虚拟列表内部的 `pinDisengagedRef.current = true`。Virtuoso 的内部自动 pin 仍然会在后续数据/测量更新时把视图拉回底部，导致用户点击时间线索后虽然发生了跳转，但很快又被拉回最新消息。

```tsx
// 问题代码：未禁用内部 pin
scrollToMessage: (messageId: string) => {
    const index = messageIndexMap.get(messageId);
    if (index === undefined) return;
    virtuosoRef.current?.scrollToIndex({ index, align: 'start', behavior: 'smooth' });
    isAtBottomRef.current = false;
    onVisibleMessageChange?.(messageId);
}
```

**修复**：在 `scrollToMessage` 中显式设置 `pinDisengagedRef.current = true`，将源/时间线跳转视为与主动向上滚动相同的阅读意图，彻底禁用内部 pin。

```tsx
// 修复代码：命令式跳转同时解除内部 pin
scrollToMessage: (messageId: string) => {
    const index = messageIndexMap.get(messageId);
    if (index === undefined) return;
    // 源/时间线跳转与向上滚动同样是主动阅读意图，必须同时禁用内部 pin
    pinDisengagedRef.current = true;
    virtuosoRef.current?.scrollToIndex({ index, align: 'start', behavior: 'smooth' });
    isAtBottomRef.current = false;
    onVisibleMessageChange?.(messageId);
}
```

此外，虚拟列表初始位置此前始终硬编码为最后一条消息：

```tsx
// 问题代码：初始位置始终为最后一条消息
initialTopMostItemIndex={messages.length === 1 ? undefined : { index: messages.length - 1, align: 'end' }}
```

**修复**：新增 `initialMessageId` prop，并通过 `referenceInitialLocation` 计算初始位置。当存在源消息锚点时，列表直接以该消息作为初始顶部项，避免先挂载在底部再延迟跳转的竞争。

```tsx
// 修复代码：根据源消息锚点计算初始位置
initialTopMostItemIndex={
    messages.length === 1
        ? undefined
        : referenceInitialLocation(
              messages.map(message => message.id),
              initialMessageId
          )
}
```

同时，`Chat.tsx` 中源导航效果要求目标线程的 `ready/revealed` 列表与实际消息均已就绪后才消费目标；跨线程挂载列表时以实际数据线程作为 key，而不是可能尚未就绪的 URL 线程 ID。

### 问题 4：信息层级不合理，默认暴露原始时间戳与技术覆盖文本

**文件**: `src/components/references/TimeCluesEntry.tsx`

**问题**：重构前每条线索重复显示完整的多日期引用，默认暴露原始 ISO 时间戳和技术性覆盖范围文本；日期输入与禁用分页控件同等显眼，视觉权重分配不当。用户初次截图评审即因此拒绝。

**修复**：引入 `groupTimeClues` 按天分组，`timeClueExcerpt` 生成摘要，完整原文引用和时区信息折叠到 `<details>` 中逐步披露；`sourceTime` 通过 `Intl.DateTimeFormat` 按用户语言与时区格式化，而不是直接显示 `originalSentAt`。

```tsx
// 修复后：按天分组 + 摘要 + 折叠详情 + 本地化来源时间
const dateGroups = groupTimeClues(data?.clues || []);
const groups = ownCluesIncluded
    ? [...dateGroups.filter(group => group.date === today.startDate), ...dateGroups.filter(group => group.date !== today.startDate)]
    : dateGroups;

function TimeClueRow(...) {
    ...
    const sourceTime =
        zone && Number.isFinite(sentAt.getTime())
            ? new Intl.DateTimeFormat(getCurrentLanguage(), { dateStyle: 'medium', timeStyle: 'short', timeZone: zone }).format(sentAt)
            : clue.originalSentAt;
    ...
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `8476c184` | fix: refine time clues timeline and reliable source positioning |
| `f7d65c3f` | fix(time-clues): unify dialog alignment and compact layout |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉对齐混乱** | 中 | 日期标题、原文摘录、来源行左边缘不一致，用户扫读困难 |
| **对话框布局不佳** | 中 | 强制固定高度导致小内容大框，浪费屏幕空间；内边距过大 |
| **未读提示误置/缺失** | 低 | 未读红点位置脆弱，无时间线索条目出现占位破折号 |
| **源消息定位错误** | 中 | 点击时间线索后可能被拉回最新消息；长历史跨线程导航初始位置不准确 |
| **信息暴露过载** | 低 | 默认显示原始 ISO 时间戳和技术覆盖文本，增加认知负担 |

## 经验教训

### 1. 视觉布局应遵循单一内容轴线

固定宽度时间列会破坏日期标题、正文和来源行的对齐关系。应移除左侧时间槽，将时间放在元数据行右侧并条件渲染。无值的 UI 元素不应保留占位符，未读状态应放在行内而不是依赖负绝对定位。

**行动项**: 在组件设计评审中检查多列布局是否导致内容轴线分裂；优先使用 flexbox 的对齐语义，避免绝对定位用于行内状态。

### 2. 自适应尺寸优于固定尺寸外壳

对话框使用 `h-[min(640px,82vh)]` 强制固定高度，导致内容与外壳不匹配。应使用 `max-h-[82vh]` 让对话框按内容收缩，仅限制最大高度。结果区域设置最小高度 `min-h-32` 并允许滚动即可。

**行动项**: 制定 UI 尺寸规范：弹窗/抽屉默认自适应内容高度，只设置最大高度；禁止无意义的固定高度外壳。

### 3. 虚拟列表跳转必须解除所有“跟随底部”状态

`scrollToMessage` 只关闭了 Chat 的 follow 标志，但没有解除虚拟列表内部的 pin，导致跳转被后续更新拉回。主动滚动/跳转必须被视为明确的阅读意图，所有自动跟随逻辑（包括内部 pin）都应同步解除。

**行动项**: 抽象虚拟列表的“跟随底部”逻辑为单一状态管理器，所有跳转、向上滚动、分段导航都通过同一入口解除 pin，避免遗漏。

### 4. 跨线程导航应基于实际数据线程而非 URL

跨线程导航时，URL 可能已更新但目标线程数据尚未加载。若组件以 URL 作为 key 或初始位置依据，会与数据到达后重新挂载/滚动竞争。应使用实际数据线程 ID 作为 key，并将解析后的源消息行作为初始位置传入。

**行动项**: 对依赖 URL 参数的组件进行审查，确保异步数据就绪前不会使用 URL 作为渲染关键依据；必要时增加“数据就绪后消费目标”的护栏。

### 5. 默认信息应简洁，细节渐进披露

默认暴露完整引用、原始 ISO 时间戳和技术覆盖文本会增加认知负担。应默认显示摘要和本地化时间，将完整引用、时区等细节折叠到可展开区域。

**行动项**: 在 UI 评审中增加“信息层级”检查项；默认视图只展示用户最关心的信息，细节使用 `<details>` 或 Modal 渐进披露。

## 预防措施

### 短期

- [ ] 为时间线索对话框添加视觉回归测试，覆盖单轴对齐、紧凑布局、无时间线索条目和未读红点位置
- [ ] 为 `scrollToMessage` 添加用户跳转/正常滚动场景测试，确保不会重新回到最新消息
- [ ] 为 `referenceInitialLocation` 添加确定性初始位置回归测试，覆盖正常导航、未知锚点、单条消息等场景
- [ ] 在代码评审中检查所有 `DialogContent` 是否使用 `max-h-*` 而非 `h-*` 固定高度

### 长期

- [ ] 建立组件级视觉回归测试套件，覆盖对话框、列表和虚拟滚动等高频组件
- [ ] 将虚拟列表定位逻辑抽离为可复用 store/hook，统一管理 follow-bottom 与 pin 状态
- [ ] 编写 UI 设计指南：弹窗/抽屉默认自适应尺寸、最大高度限制、信息层级与渐进披露规范
- [ ] 增加跨线程/源导航 E2E 测试，覆盖长历史、延迟数据、热导航和冷加载场景

## 相关文档

- `src/components/references/TimeCluesEntry.tsx` - 时间线索对话框布局与信息呈现
- `src/components/VirtualizedMessageList.tsx` - 虚拟列表滚动、内部 pin 与初始定位
- `src/lib/references/messageNavigation.ts` - 源消息初始位置计算与消费逻辑
- `src/lib/references/messageNavigation.test.ts` - 消息导航定位回归测试
- `src/lib/references/timeCluePresentation.ts` - 时间线索分组、摘要与日历呈现
- `src/lib/references/timeCluePresentation.test.ts` - 时间线索呈现测试
- `src/pages/Chat.tsx` - 线程路由、源打开效果与跨线程数据就绪护栏
- `src/locales/en.json`、`src/locales/ja.json`、`src/locales/zh.json` - 时间线索相关文案本地化
- `postmortem/234-time-clues-and-read-only-boundaries.md` - 前序事故及本轮视觉评审记录