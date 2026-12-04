# Postmortem: Crew面板跳转与导航修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-190 |
| **严重级别** | P2 - 一般 (用户体验与交互效率) |
| **影响范围** | 所有使用 Crew 面板查看任务运行情况的用户 |
| **发生时间** | 2026-08-07 18:14 ~ 2026-08-07 18:29 （修复前持续约数小时，自面板上线起存在） |
| **持续时间** | 约 15 分钟（两次修复间隔） |
| **修复 Commits** | 2 个 |

## 事故描述

Crew 面板在 2026 年 8 月随任务编排功能上线。上线后用户反馈及内部使用观察发现，该面板在跳转行为和内容展示上存在多项严重影响使用效率的问题：

1. **面板被迫自动关闭**：点击面板中的某条运行记录时，面板会立即关闭。用户查看一次运行结果后需重新打开面板，在链路中查找位置，流程被打断。
2. **内容过度复制导致空间浪费**：面板中每条运行的摘要直接渲染了完整的调研笔记（与聊天线程中内容完全相同），造成同一屏幕上出现两份长文，几乎无法在一屏内看到下一张卡片。
3. **计数器占用大量空间**：Mission 的三个统计数字（运行中、已完成、移交）分别用三个盒状组件展示，挤占了宝贵的时间线空间。
4. **主题适配缺陷**：复古主题（retro themes）下触发按钮的运行计数数字因颜色解析为白色而白底白字完全不可见；移交操作的 `writeBack` 标签同样因 `--secondary` 变量解析为白色而显示为白色色块。
5. **跳转定位不精准**：点击面板中的某条运行卡片试图跳转到对应聊天位置时，页面仅滚动到包含该运行的助手消息顶部，而不会定位到该运行的独立卡片上。由于一次任务可能派生出多个子代理，所有子代理的卡片都在同一消息内，导致无论点击哪个研究人员都滚到同一位置，用户感知为“跳转完全失效”。

这是一个用户体验层面的连续性问题，虽未导致数据丢失或泄露，但显著降低了 Crew 面板的核心价值，造成用户操作困惑和效率下降。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-07 18:14 | 修复跳转定位精度：点击运行卡片时精准落地到子代理卡片 | `ca57968f` |
| 2026-08-07 18:29 | 面板保持打开、内容索引化、计数器精简、主题白色块修正 | `9eedaa46` |

## 根因分析

### 问题 1：跳转后面板自动关闭，浏览连续性被破坏

**文件**: `src/components/AgentCrewPanel.tsx`

**问题**：Crew 面板的跳转处理逻辑中包含了关闭面板（或 Popover）的行为，设计初衷可能是跳转完成后不再需要面板。但实际使用中，用户经常需要连续查看多条运行记录，每次关闭面板都会丢失上下文，需要反复打开并滚动找回位置。

**修复**：移除跳转时关闭面板的逻辑，保持面板 `data-state` 为 `open`。

**关键描述**：commit 消息中说明 “Verified in the running win98 app: clicking run 3 leaves the panel data-state open and still lands b16cf390 at the top of the scroller (scrollTop 1501).” 修复后面板在跳转后保持打开，用户可连续操作。

```typescript
// 原逻辑：跳转执行中可能包含关闭面板的状态设置（未在 diff 中直接展示，从修复结果可推断面板过早关闭）
// 修复后：面板 data-state 保持 “open”，不再因跳转重置
```

### 问题 2：面板重复渲染完整抄本，信息密度极低

**文件**: `src/components/AgentCrewPanel.tsx`

**问题**：`CrewRichText` 组件无条件渲染完整的 `Response` 组件（即 Markdown 渲染），而一条运行的摘要常常是整篇调研笔记，与线程中内容一字不差。这导致一条卡片自身就占满一屏，面板沦为聊天的“镜像”，失去作为索引的价值。

```typescript
// 问题代码 — 直接渲染完整 Markdown
function CrewRichText({ children, className }: { children?: string | null; className?: string }) {
    if (!children) return null;

    return (
        <Response
            className={cn(
                '[&_h1]:text-base ...'
            )}
        >
            {children}
        </Response>
    );
}
```

**修复**：引入 `clampLines` 参数，当需要截断时先将 Markdown 转为纯文本，再利用 CSS `line-clamp` 截取固定行数（2-3 行）。纯文本转换移除了标题、引用、代码块等标记格式，使得行高一致，截断边界整洁。

```typescript
// 修复代码 — 截断预览
const CLAMP_CLASS: Record<number, string> = { 1: 'line-clamp-1', 2: 'line-clamp-2', ... };

function toPreviewText(markdown: string): string {
    return markdown
        .replace(/```[\s\S]*?```/g, ' ')
        .replace(/`([^`]*)`/g, '$1')
        .replace(/!\[[^\]]*\]\([^)]*\)/g, ' ')
        .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
        .replace(/^\s{0,3}#{1,6}\s+/gm, '')
        .replace(/^\s{0,3}>\s?/gm, '')
        .replace(/^\s{0,3}[-*+]\s+/gm, '')
        .replace(/^\s{0,3}\d+\.\s+/gm, '')
        .replace(/\*\*|__|~~|\*|_/g, '')
        .replace(/\s+/g, ' ')
        .trim();
}

function CrewRichText({ children, className, clampLines }: { children?: string | null; className?: string; clampLines?: number }) {
    if (!children) return null;
    if (clampLines) {
        const preview = toPreviewText(children);
        if (!preview) return null;
        return <p className={cn(CLAMP_CLASS[clampLines] ?? 'line-clamp-2', className)}>{preview}</p>;
    }
    // ... 完整 Markdown 渲染
}
```

在 Mission 卡片和运行卡片中为各种摘要字段添加了 `clampLines={2}`，将卡片高度压缩到原来的三分之一左右。

### 问题 3：计数器使用三个盒状组件，视觉权重过高

**文件**: `src/components/AgentCrewPanel.tsx`

**问题**：Mission 的运行统计（运行中、已完成、移交）使用了三个包含背景色的盒状布局，占据大量垂直空间，并因颗粒感过强干扰了对时间线的阅读。

```typescript
// 问题代码 — 三列盒子
<div className="mt-3 grid grid-cols-3 gap-2 text-left">
    <div className="rounded-2xl bg-black/[0.03] px-3 py-2 dark:bg-white/[0.04]">
        <div className="text-[10px] uppercase tracking-[0.18em] text-muted-foreground/70">{t('chat.crew.running', 'Running')}</div>
        <div className="mt-1 text-lg font-semibold text-foreground">{mission.summary.activeRuns}</div>
    </div>
    // ... 两个类似的盒子
</div>
```

**修复**：将三个计数器合并为一行文本，使用 `flex-wrap` 确保在窄屏下自动换行，同时数字采用 `tabular-nums` 对齐，并移除 “Mission” 标题节省额外一行。

```typescript
// 修复代码 — 单行语义化
<div className="mt-2 flex flex-wrap items-baseline gap-x-4 gap-y-1 text-xs text-muted-foreground">
    <span>
        <span className="font-semibold text-foreground tabular-nums">{mission.summary.activeRuns}</span> {t('chat.crew.running', 'Running')}
    </span>
    // ...
</div>
```

### 问题 4：复古主题下白色块与不可见文本

**文件**: `src/components/AgentCrewPanel.tsx`

**问题**：复古主题的颜色变量 `--secondary` 解析为白色，导致：
- 触发按钮上的运行计数数字白底白字，完全不可见，表现为一个空白方块。
- 移交操作的 `writeBack` 标签使用 `variant="secondary"` 填充，同样显示为白色块。

```typescript
// 问题代码 — 白色主题变量导致不可见
// 计数数字被包裹在样式可能应用了主题色背景的元素中（未直接在 diff 片段中给出完整上下文，但从修复描述可确认）
// writeBack 标签
<Badge variant="secondary" className="rounded-full bg-secondary/70 px-2 py-0.5 text-[11px] font-medium">
    {item.payload.packet.writeBack}
</Badge>
```

**修复**：
- 计数数字移除特殊背景样式，使用纯文本继承前景色。
- `writeBack` 标签改为 `variant="outline"`，确保在白色背景上显示边框。

```typescript
// 修复代码 — outline 变体
<Badge variant="outline" className="rounded-full px-2 py-0 text-[11px] font-medium">
    {item.payload.packet.writeBack}
</Badge>
```

### 问题 5：跳转定位仅到消息级，未下钻到子代理卡片

**文件**: `src/components/ai-elements/task-tool.tsx`, `src/pages/Chat.tsx`

**问题**：Crew 面板的跳转逻辑只调用 `scrollToMessage(targetMessageId)`，将视口移动到包含所有子代理的父消息顶部。由于一个助手消息可能承载一次任务派生的所有研究人员卡片（三个不同的人），点击不同的运行记录都会滚动到完全相同的垂直位置，用户看不到区别，误以为跳转功能未生效。

```typescript
// 问题代码 — 仅滚动到消息
// 在 Chat.tsx 中：
const runTaskId = crewJump.taskId;
requestAnimationFrame(() => {
    scrollToMessage(target);
    // 缺少进一步定位到具体卡片的逻辑
});
```

**修复**：

1. **在卡片上植入锚点**：为 `TaskToolBlock` 容器添加 `data-subagent-task-id` 属性，其值为 `resumeTaskId`，作为 DOM 查询的标识。

```typescript
// task-tool.tsx 修复代码
<div className="my-3 w-full max-w-xl rounded-md border" data-subagent-task-id={resumeTaskId || undefined}>
```

2. **实现延迟精确定位**：编写 `scrollSubagentCardIntoView` 函数，在消息级滚动完成后使用 `requestAnimationFrame` 轮询查找对应卡片的 DOM 元素，找到后调用 `scrollIntoView({ block: 'start' })` 将其置于视口顶部。轮询设置了 1500ms 超时，避免因卡片未挂载而无限循环。

```typescript
// Chat.tsx 修复代码
function scrollSubagentCardIntoView(taskId: string, deadlineMs = 1500): void {
    const startedAt = performance.now();
    const tick = () => {
        const card = document.querySelector(`[data-subagent-task-id="${CSS.escape(taskId)}"]`);
        if (card) {
            card.scrollIntoView({ block: 'start' });
            return;
        }
        if (performance.now() - startedAt < deadlineMs) {
            requestAnimationFrame(tick);
        }
    };
    requestAnimationFrame(tick);
}

// 在跳转逻辑中使用
requestAnimationFrame(() => {
    scrollToMessage(target);
    if (runTaskId) scrollSubagentCardIntoView(runTaskId);
});
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `ca57968f` | 修复 Crew 面板跳转只能到达消息级的问题，实现子代理卡片精确定位 |
| `9eedaa46` | 面板跳转不关闭、内容索引化（截断预览）、计数器精简、主题白色块修复 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **操作效率降低** | 高 | 面板频繁关闭，用户需反复打开查找，打断工作流 |
| **信息过载** | 高 | 面板重复显示完整长文，难以快速扫读，一屏仅见一条记录 |
| **功能可用性障蔽** | 中 | 跳转后点位相同，用户误认为跳转完全失效 |
| **视觉误解** | 低 | 计数器盒状设计分散注意力，白色主题下部分信息不可见 |
| **用户困惑** | 中 | 白色块和不一致的视觉暗示降低了面板的可信度 |

## 经验教训

### 1. 索引视图与原文视图需明确分离

Crew 面板应作为“目录”或“时间线索引”，而非聊天内容的完整拷贝。将运行摘要全量渲染在面板中导致信息冗余、滚动成本剧增。通过文本截断和纯文本预览，面板回归了其“快速浏览与定位”的核心职责。

**行动项**: 建立 UI 设计指南，明确辅助面板中内容预览的最大行数与格式规则，避免直接复用内容渲染组件。

### 2. 跳转功能必须支持嵌套锚点

当单个容器（如消息）内包含多个需独立定位的子元素（如子代理卡片）时，跳转系统必须提供二级定位机制。仅滚动到父容器级会导致用户无法感知差异，造成“跳转无效”的错觉。

**行动项**: 审查所有跳转交互场景，识别嵌套锚点需求；引入或规范父级滚动 + 子元素精确定位的组合模式（如 polling 或 Intersection Observer）。

### 3. 主题适配审查必须覆盖所有状态和变体

`--secondary` 语义色在复古主题下解析为白色，导致填充式徽章完全不可见，同时计数数字也因背景色问题不可见。这是主题定制时未充分测试辅助组件状态的典型结果。

**行动项**: 在 CI 中增加主题回归截图对比测试，覆盖 Badge 的所有 variant 及自定义背景组合；将复古类高对比度主题纳入常规审查清单。

### 4. 面板生命周期应由用户行为控制

跳转后强制关闭面板是一种假设性设计，未考虑连续查阅场景。弹窗类辅助视图的非模态特性意味着它可以一直停留，用户主动关闭才是合理预期。

**行动项**: 制定“非模态面板行为规范”：默认不因内部操作自动关闭，除非用户执行明确的关闭动作或导航至完全不相关上下文。

## 预防措施

### 短期

- [ ] 对项目内所有非模态面板进行走查，确保跳转/筛选操作不会意外关闭面板。
- [ ] 排查所有主题下 `secondary`、`muted` 等语义色在 Badge、计数器等组件上的表现，修复硬编码假设。
- [ ] 为 `scrollToMessage` 相关函数增加文档注释，明确其定位精度限制及何时需跟随子元素定位。

### 长期

- [ ] 抽离“二级锚点轮询定位”工具为通用 hook，供所有涉及虚拟列表内子元素跳转的场景复用。
- [ ] 实现 Crew 面板状态持久化（展开/折叠、滚动位置），使用户在关闭重开后恢复之前上下文。
- [ ] 增加 E2E 测试用例：覆盖 Crew 面板跳转后精确聚焦到子代理卡片、面板保持打开状态、长文本摘要截断显示正确。

## 相关文档

- `src/components/AgentCrewPanel.tsx` - Crew 面板主组件，包含内容截断、计数器样式、主题修复
- `src/components/ai-elements/task-tool.tsx` - 子代理卡片组件，添加 `data-subagent-task-id` 锚点
- `src/pages/Chat.tsx` - 聊天主页面，实现 `scrollSubagentCardIntoView` 精确定位逻辑与跳转调度