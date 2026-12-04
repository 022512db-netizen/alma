# Postmortem: 聊天功能弹窗修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-169 |
| **严重级别** | P3 - 一般 (用户体验缺陷) |
| **影响范围** | 所有在聊天界面使用工具与技能合并弹窗的用户 |
| **发生时间** | 功能合并上线 ~ 2026-07-28 |
| **持续时间** | 约数个工作日 (问题随功能设计引入，直到当日集中修复) |
| **修复 Commits** | 2 个 |

## 事故描述

在聊天输入框上方的“能力选择”（Capabilities）弹窗中，用户遇到了三个严重的可用性问题：

1. **弹窗意外消失**：向上弹出的弹窗中，工具/技能切换标签栏位于内容顶部。当用户从“工具”切换至“技能”（内容更短）时，整个内容区高度收缩，标签栏随之向下移动，脱离鼠标热区，触发 `mouseleave` 关闭计时器，导致弹窗在用户未预期的情况下关闭。
2. **弹窗定位闪烁**：Radix Popover 在开口向上时，仅在内容尺寸变化**后**才重新定位。切换标签页导致内容高度突变，引发一个短暂的定位错误（“re-pop” 闪烁），弹窗会先跳到一个错误位置再修正，视觉体验极差。
3. **无搜索功能**：弹窗内陈列了大量内置工具、MCP 工具和技能，用户只能靠肉眼滚动查找，无法按名称或描述快速过滤目标项。

这些问题严重干扰了用户配置模型能力和选择工具的流畅性，属于典型的用户交互缺陷。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-28 02:32 | 将标签栏移至弹窗底部（稳定边），解决切换导致弹窗消失的问题 | `07b2d387` |
| 2026-07-28 02:38 | 固定弹窗高度以消除定位闪烁；添加搜索输入框与实时过滤逻辑 | `d1b940c8` |

## 根因分析

### 问题 1：标签栏位于弹窗顶部，切换时脱离光标导致意外关闭

**文件**: `src/components/CapabilitiesAction.tsx`

**问题**：弹窗从输入框向上打开（`PopoverContent` 开口方向向上），其**底部边缘锚定不动**，顶部边缘随内容高度伸缩。标签栏原本放置在弹窗最顶部（`border-b`），下方是可变内容。当用户从“工具”切换到内容更短的“技能”时，顶部下移，标签栏位置发生垂直变化，很容易移出鼠标悬停区域。由于组件实现了 `onMouseEnter`/`onMouseLeave` 关闭定时器，鼠标离开标签栏后即触发关闭，弹窗突兀消失。

```tsx
// 问题代码：标签栏在顶部，下方为动态内容
<div className="flex shrink-0 items-center gap-1 border-b px-2">
  {tabs.map(...)}  {/* 标签栏 */}
</div>
{tab === 'tools' ? <ToolSelectorPanel ... /> : <SkillSelectorPanel ... />}
```

**修复**：将标签栏移至弹窗底部（`border-t`），指示器从 `-bottom-px` 改为 `-top-px`。这样，无论内容高度如何变化，底部标签栏始终固定在鼠标下方，不会位移，从而避免关闭计时器误触发。

```tsx
// 修复代码：标签栏移至底部，使用 border-t
{tab === 'tools' ? <ToolSelectorPanel embedded ... /> : <SkillSelectorPanel embedded ... />}
<div className="flex shrink-0 items-center gap-1 border-t px-2">
  {tabs.map(({ key, label, count }) => (
    <button ...>
      {label}
      {tab === key && <span className="absolute inset-x-2.5 -top-px h-0.5 rounded-full bg-foreground" />}
    </button>
  ))}
</div>
```

### 问题 2：内容高度动态变化导致 Radix Popover 定位闪烁

**文件**: `src/components/CapabilitiesAction.tsx`

**问题**：Radix Popover 在开口向上时，定位计算依赖于内容尺寸。但它的重新定位机制是在内容尺寸变化**完成之后**才触发的。原代码使用 `max-h-[var(--radix-popover-content-available-height)]` 让内容自然伸展，切换标签时高度突变，导致弹窗先以错误位置渲染一帧，随后修正，产生明显的“跳闪”（re-pop flash）。

```tsx
// 问题代码：动态高度 max-h，切换标签页时高度突变，引发闪烁
className="flex w-80 max-h-[var(--radix-popover-content-available-height)] flex-col overflow-hidden p-0"
```

**修复**：将弹窗高度固定为 `min(560px, var(--radix-popover-content-available-height))`，即取 560px 和可用高度中的较小值，构建一个**恒定几何外形**。因为高度不再变化，Radix 无需重新定位，切换标签页时弹窗始终稳定在原位。同时，为确保内部工具列表仍可滚动，移除了列表区域人为的 `max-h-[260px]` 限制（仅在合并弹窗中，原独立弹窗的 260px 限制保留）。

```tsx
// 修复代码：固定高度，阻止重新定位与闪烁
className="flex h-[min(560px,var(--radix-popover-content-available-height))] w-80 flex-col overflow-hidden p-0"
```

### 问题 3：缺少搜索过滤，大量工具和技能难以定位

**文件**: `src/components/CapabilitiesAction.tsx`, `src/components/ToolSelectorAction.tsx`, `src/components/SkillSelectorAction.tsx`

**问题**：弹窗内列出了所有内置工具组、MCP 工具/服务器以及已启用的技能，条目繁多，用户必须在长列表中手动寻找目标，效率低下。

**修复**：在底部标签栏上方新增一个搜索输入框，并实现跨标签页的实时过滤：

- **状态管理**：在 `CapabilitiesAction` 中新增 `query` 状态，弹窗关闭时自动清空。
- **搜索输入框**：位于标签栏上方，使用 `SearchIcon` 和 `input`，以 `border-t` 与上方内容分割。
- **过滤逻辑**：
  - `ToolSelectorPanel` 新增 `filterQuery` 属性，对内置工具组按名称、描述、key 进行过滤，对 MCP 工具按名称、描述、服务器名进行过滤；同时，MCP 服务器列表也按名称过滤。
  - `SkillSelectorPanel` 同样新增 `filterQuery` 属性，只显示名称或描述包含关键词的技能。
  - **关键**：“全选” 操作始终针对**完整的、未过滤的列表**执行（如 `onChange(allEnabledSkills.map(s => s.id))`），保证用户在过滤视图中点击“全选”仍会选中所有实际启用的技能，避免逻辑混乱。

```tsx
// 搜索框与过滤传递 (CapabilitiesAction.tsx)
const [query, setQuery] = useState('');
// ...
<div className="relative shrink-0 border-t px-3 py-2">
  <SearchIcon className="pointer-events-none absolute left-5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
  <input
    type="text"
    value={query}
    onChange={e => setQuery(e.target.value)}
    placeholder={t('chat.capabilities.searchPlaceholder')}
    className="h-7 w-full rounded-md border border-input bg-transparent pl-7 pr-2 text-sm outline-none ..."
  />
</div>

// SkillSelectorPanel 过滤 (SkillSelectorAction.tsx)
const query = (filterQuery ?? '').trim().toLowerCase();
const enabledSkills = useMemo(
  () => (query ? allEnabledSkills.filter(s => `${s.name} ${s.description || ''}`.toLowerCase().includes(query)) : allEnabledSkills),
  [allEnabledSkills, query]
);
// 全选依然使用未过滤的 allEnabledSkills
const handleSelectAll = useCallback(() => {
  onChange(allEnabledSkills.map(s => s.id));
}, [onChange, allEnabledSkills]);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `07b2d387` | 将标签栏移至弹窗底部稳定边缘，防止切换标签时弹窗意外关闭 |
| `d1b940c8` | 固定弹窗高度消除定位闪烁，并添加搜索输入框与全量过滤功能 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **交互中断** | 中 | 切换工具/技能标签时弹窗无障碍消失，用户需重新打开 |
| **视觉闪烁** | 低 | 标签切换瞬间弹窗跳动，造成视觉不适 |
| **查找低效** | 中 | 无搜索功能，大量工具和技能中手动定位耗时 |

## 经验教训

### 1. 弹出层设计必须考虑开口方向与稳定边缘

当气泡或弹窗从某一方向打开时，锚定边缘（如向上开口的底部）是唯一不会随内容变化而移动的区域。应将交互热区（如标签栏）放置在该稳定边缘上，避免因内容尺寸变化导致热区移出鼠标范围。

**行动项**：建立弹窗组件开发规范，要求设计评审时明确开口方向、稳定边缘以及鼠标交互区域的布局策略。

### 2. 固定弹出内容尺寸以规避重定位闪烁

依赖于尺寸变化的 UI 布局（如 `max-height`）在 Radix 等定位库中可能引发“先渲染旧位置，再修正”的闪烁。对内容高度可能突变的弹出层，应采用固定高度（如 `min` 计算），牺牲些许弹性换取视觉稳定性。

**行动项**：在 UI 组件库中增加“固定高度弹出面板”的最佳实践文档，并在 Code Review 中排查类似动态高度引发的闪烁问题。

### 3. 搜索过滤必须保持“全选”语义正确

在过滤视图中，“全选”操作应始终操作**完整数据集**，而非当前显示的子集。否则用户在搜索关键字下点击“全选”只会选中部分项目，产生非预期的结果。

**行动项**：为搜索过滤列表制定语义规范，要求 `Select All` 操作明确指向原始未过滤集合；并在公共过滤 Hook 中封装此行为，防止同类错误。

## 预防措施

### 短期

- [ ] 审查所有使用 Radix Popover 的组件，确认动态高度场景是否可能出现定位闪烁
- [ ] 为所有带有悬停关闭逻辑的弹窗添加 MouseEnter/Leave 区域测试
- [ ] 编写搜索过滤列表的单元测试，覆盖过滤视图下全选、清空等操作

### 长期

- [ ] 封装一个通用的 `FilterableList` 组件，内建“完整数据集全选”语义和搜索框 UI
- [ ] 将 Radix Popover 的开口方向与稳定边布局规则纳入组件库文档，集成 ESLint/自定义规则检测不良模式
- [ ] 在 E2E 测试中添加标签切换和搜索过滤场景，确保弹窗行为符合预期

## 相关文档

- `src/components/CapabilitiesAction.tsx` - 能力选择弹窗主组件，含布局、搜索状态与标签栏逻辑
- `src/components/SkillSelectorAction.tsx` - 技能选择面板，增加过滤与全选修正
- `src/components/ToolSelectorAction.tsx` - 工具选择面板，增加过滤、MCP 过滤与服务器过滤
- `src/locales/en.json`, `zh.json`, `ja.json` - 搜索输入框占位符国际化文本