# Postmortem: 时间线索日历弹出与日期选择修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-260 |
| **严重级别** | P3 - 一般 (界面/交互缺陷) |
| **影响范围** | 使用「时间线索」参考面板中「日期范围」自定义日期选择功能的用户 |
| **发生时间** | 2026-09-20 02:27 – 2026-09-20 02:48 |
| **持续时间** | 约 21 分钟（两次修复提交间隔；缺陷本身可能存在更久） |
| **修复 Commits** | 2 个 |

## 事故描述

时间线索（Time Clues）参考面板中的「日期范围」自定义日期选择功能存在两类交互缺陷。

第一类缺陷：自定义日期范围最初使用两个原生 `<input type="date">` 字段。用户点击输入框时，Chromium 会弹出浏览器内置日期选择器。该选择器为灰色、尺寸过大，且完全忽略应用内的明暗主题；用户还必须点击「Apply」按钮提交，并可能看到「结束日期早于开始日期」的错误提示。整个流程与应用自身的视觉风格和交互模式不一致。

第二类缺陷：在修复原生日期输入后，自定义日历最初被内联渲染在标签页下方的内容区域中。每次打开「日期范围」标签时，日历网格会把下方的线索列表整体向下推挤，造成明显的布局位移；同时日历与触发它的标签页在视觉上脱节。

修复方案分为两步：先引入应用自有的 `RangeCalendar` 组件替换 Chromium 原生日期输入，再将日历从内联布局迁移到锚定在「Date range」标签上的 `Popover` 浮层中。修复后，列表保持原位，日历浮层覆盖列表上方，并在完成范围选择、点击外部或按下 Escape 时自动关闭。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-20 02:27 | fix(references): the time-clues date range is picked on the dialog's own calendar, not Chromium's date input | `66f6f0a6` |
| 2026-09-20 02:48 | fix(references): the time-clues calendar opens as a popover off the tab, not inline above the list | `d2aca048` |

## 根因分析

### 问题 1: 使用 Chromium 原生日期输入导致主题不一致和交互冗余

**文件**: `src/components/references/TimeCluesEntry.tsx`

**问题**：  
「日期范围」面板最初使用两个原生 `<input type="date">` 字段来采集开始和结束日期。这种方式直接调用浏览器内置日期选择器，导致：

1. 选择器样式为 Chromium 内置样式，与应用主题不一致。
2. 用户必须额外点击「Apply」按钮提交合法范围。
3. 需要维护 `draftStart`、`draftEnd`、`dateError` 三个额外状态，并处理“结束日期早于开始日期”的手动错误提示。
4. 选择流程不连贯，用户需要先选择两个日期，再点击 Apply，然后才生效。

```typescript
// 问题代码
const [dateError, setDateError] = useState(false);
const [draftStart, setDraftStart] = useState('');
const [draftEnd, setDraftEnd] = useState('');

{customOpen && (
  <form
    className="flex flex-wrap items-center gap-x-2 gap-y-2 border-b border-border py-3 text-xs text-muted-foreground"
    onSubmit={event => {
      event.preventDefault();
      const next =
        draftStart && draftEnd
          ? parseDateRangeId(`${draftStart}..${shiftCalendarDate(draftEnd, 1)}~${range.timeZone}`)
          : null;
      setDateError(!next);
      if (next) {
        selectRange(dateRangeId(next));
        setCustomOpen(false);
      }
    }}
  >
    <label className="inline-flex items-center gap-2">
      {t('timeClues.start')}
      <input
        type="date"
        required
        value={draftStart}
        onChange={event => setDraftStart(event.target.value)}
        className="h-7 min-w-0 rounded-md border border-border bg-background px-2 text-foreground [color-scheme:light] dark:[color-scheme:dark]"
      />
    </label>
    <label className="inline-flex items-center gap-2">
      {t('timeClues.end')}
      <input
        type="date"
        required
        value={draftEnd}
        onChange={event => setDraftEnd(event.target.value)}
        className="h-7 min-w-0 rounded-md border border-border bg-background px-2 text-foreground [color-scheme:light] dark:[color-scheme:dark]"
      />
    </label>
    <button
      type="submit"
      className="h-7 rounded-md border border-border bg-background px-3 font-medium text-foreground outline-none transition-colors hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none"
    >
      {t('timeClues.apply')}
    </button>
    {dateError && <p className="w-full text-destructive">{t('timeClues.invalidRange')}</p>}
  </form>
)}
```

**修复**：  
引入应用自有的 `RangeCalendar` 组件。该组件完全在应用内绘制月份网格，支持本地化周起始日、固定六行网格、首尾点击自动排序。父组件不再维护 `draftStart/draftEnd/dateError`，而是维护 `month` 和 `anchor`：

- 第一次点击设置 `anchor`（范围起点）。
- 第二次点击自动排序起点和终点，立即应用范围。
- 不再需要 Apply 按钮，也天然避免了“结束日期早于开始日期”的非法状态。

```typescript
// 修复代码
const [month, setMonth] = useState(() => todayRange().startDate.slice(0, 7));
const [anchor, setAnchor] = useState<string | null>(null);

{customOpen && (
  <div className="border-b border-border py-3">
    <RangeCalendar
      locale={locale}
      today={today.startDate}
      month={month}
      start={range.startDate}
      end={shiftCalendarDate(range.endDate, -1)}
      anchor={anchor}
      onMonth={setMonth}
      onPick={date => {
        if (!anchor) {
          setAnchor(date);
          return;
        }
        const [start, end] = date < anchor ? [date, anchor] : [anchor, date];
        setAnchor(null);
        selectRange(
          dateRangeId(parseDateRangeId(`${start}..${shiftCalendarDate(end, 1)}~${range.timeZone}`)!)
        );
      }}
      labels={{
        previousMonth: t('timeClues.previousMonth'),
        nextMonth: t('timeClues.nextMonth'),
      }}
    />
    <p className="mt-2 pl-1 text-xs text-muted-foreground">
      {anchor
        ? `${t('timeClues.start')} ${formatDate(anchor)} · ${t('timeClues.end')} …`
        : rangeLabel}
    </p>
  </div>
)}
```

同时新增 `src/components/references/RangeCalendar.tsx`，封装月份网格计算和范围渲染：

```typescript
// 新增 RangeCalendar 核心计算
const first = `${month}-01`;
const lead = (new Date(`${first}T00:00:00Z`).getUTCDay() - firstWeekday(locale) + 7) % 7;
const gridStart = shiftCalendarDate(first, -lead);
const cells = Array.from({ length: 42 }, (_, index) => shiftCalendarDate(gridStart, index));
```

`RangeCalendar` 使用 42 个单元格固定六行高度，避免翻月时对话框高度变化。日期单元格通过 `aria-pressed` 表示起点、终点和中间范围；今天使用下划线标注。

本地化文件也同步调整：移除 `apply` 和 `invalidRange`，新增 `previousMonth` 和 `nextMonth`。

---

### 问题 2: 自定义日历内联渲染导致布局位移

**文件**: `src/components/references/TimeCluesEntry.tsx`

**问题**：  
第一次修复后，`RangeCalendar` 被直接放在标签页下方的内容区域中：

```typescript
// 问题代码 — 内联展开
<button
  type="button"
  aria-expanded={customOpen}
  aria-pressed={customRange}
  onClick={() => {
    setMonth(range.startDate.slice(0, 7));
    setAnchor(null);
    setCustomOpen(!customOpen);
  }}
  className={cn(
    '-mb-px inline-flex items-center gap-1 border-b py-2 outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none',
    customRange
      ? 'border-foreground font-medium text-foreground'
      : 'border-transparent text-muted-foreground hover:text-foreground'
  )}
>
  {customRange ? rangeLabel : t('timeClues.custom')}
  <ChevronDown
    size={12}
    className={cn('shrink-0 transition-transform motion-reduce:transition-none', customOpen && 'rotate-180')}
  />
</button>

...

{customOpen && (
  <div className="border-b border-border py-3">
    <RangeCalendar ... />
    <p className="mt-2 pl-1 text-xs text-muted-foreground">...</p>
  </div>
)}
```

这种方式将整个日历网格插入正常文档流。每当自定义日期范围标签打开时，下方的线索列表都会被完整日历高度向下推挤。这会造成：

1. 明显的布局跳动，用户难以追踪当前关注的内容。
2. 日历与触发它的标签页视觉上脱节，用户可能误以为日历是独立区域。
3. 半选状态（已点击起点但未点击终点）缺少外部关闭/Escape 的取消语义。

**修复**：  
将 `RangeCalendar` 迁移到 `Popover` 中，锚定在「Date range」标签上：

```typescript
// 修复代码 — Popover 浮层
<Popover
  open={customOpen}
  onOpenChange={next => {
    if (next) setMonth(range.startDate.slice(0, 7));
    setAnchor(null);
    setCustomOpen(next);
  }}
>
  <PopoverTrigger asChild>
    <button
      type="button"
      aria-pressed={customRange}
      className={cn(
        '-mb-px inline-flex items-center gap-1 border-b py-2 outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none',
        customRange
          ? 'border-foreground font-medium text-foreground'
          : 'border-transparent text-muted-foreground hover:text-foreground'
      )}
    >
      {customRange ? rangeLabel : t('timeClues.custom')}
      <ChevronDown
        size={12}
        className={cn('shrink-0 transition-transform motion-reduce:transition-none', customOpen && 'rotate-180')}
      />
    </button>
  </PopoverTrigger>
  <PopoverContent align="start" sideOffset={6} className="w-auto p-3">
    <RangeCalendar
      locale={locale}
      today={today.startDate}
      month={month}
      start={range.startDate}
      end={shiftCalendarDate(range.endDate, -1)}
      anchor={anchor}
      onMonth={setMonth}
      onPick={date => {
        if (!anchor) {
          setAnchor(date);
          return;
        }
        const [start, end] = date < anchor ? [date, anchor] : [anchor, date];
        setAnchor(null);
        selectRange(
          dateRangeId(parseDateRangeId(`${start}..${shiftCalendarDate(end, 1)}~${range.timeZone}`)!)
        );
        setCustomOpen(false);
      }}
      labels={{
        previousMonth: t('timeClues.previousMonth'),
        nextMonth: t('timeClues.nextMonth'),
      }}
    />
    <p className="mt-2 pl-1 text-xs text-muted-foreground">
      {anchor
        ? `${t('timeClues.start')} ${formatDate(anchor)} · ${t('timeClues.end')} …`
        : rangeLabel}
    </p>
  </PopoverContent>
</Popover>
```

现在日历浮层覆盖在列表上方，不会改变文档流高度。`Popover` 的 `onOpenChange` 会在外部点击或 Escape 关闭时清空 `anchor`，从而丢弃半选状态，避免残留起点。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `66f6f0a6` | fix(references): the time-clues date range is picked on the dialog's own calendar, not Chromium's date input |
| `d2aca048` | fix(references): the time-clues calendar opens as a popover off the tab, not inline above the list |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉一致性** | 中 | Chromium 内置日期选择器为灰色、尺寸过大，忽略应用明暗主题 |
| **操作效率** | 低 | 用户必须点击 Apply 按钮才能应用日期范围，增加操作步骤 |
| **错误提示冗余** | 低 | 可能看到「结束日期早于开始日期」错误，尽管用户并未主动选择非法范围 |
| **布局抖动** | 中 | 自定义日历内联展开时，将线索列表整体向下推挤 |
| **半选状态管理** | 低 | 初始内联版本缺少外部关闭/Escape 取消语义，可能留下半选起点 |

## 经验教训

### 1. 优先使用应用自有的主题化日期选择组件

原生 `<input type="date">` 虽然实现简单，但在主题化、紧凑的对话框 UI 中会带来视觉不一致和不可控的交互行为。对于日期范围选择这类复杂交互，应使用应用内自绘组件或统一封装的设计系统组件。

**行动项**: 建立日期/时间选择组件选型规范；涉及时间范围、日历选择的场景统一使用主题化组件，避免直接使用原生日期输入。

### 2. 临时选择 UI 应使用浮层，而不是内联展开

内联展开会让下方内容发生布局位移，破坏用户的视觉连续性和位置记忆。对于锚定在某个按钮或标签上的临时选择面板，应优先使用 `Popover`、`Menu` 或类似浮层组件。

**行动项**: 对 Dialog 内二级编辑/选择面板进行设计评审，默认采用浮层模式，避免将临时 UI 插入正常文档流。

### 3. 两步选择交互需要明确“半选状态”的取消语义

范围选择包含“第一次点击设置起点，第二次点击设置终点”的两步操作。在设计时必须考虑如果用户在两步之间关闭面板、点击外部或按下 Escape，半选状态是否保留、放弃或回滚。

最终实现中，`Popover` 的 `onOpenChange` 在关闭时清空 `anchor`，确保不会残留半选起点。

**行动项**: 对范围选择、多次点击式交互定义明确的关闭/取消状态行为，并补充对应测试。

## 预防措施

### 短期

- [ ] 检查 `RangeCalendar` 在明暗主题、窄屏、键盘导航下的显示和可访问性。
- [ ] 为 `RangeCalendar` 增加单元测试，覆盖跨月选择、周起始日、自动排序等逻辑。
- [ ] 复查参考面板内其他临时表单是否存在内联展开导致布局位移的类似问题。

### 长期

- [ ] 抽象可复用的 `DateRangePicker` 组件，将 `Popover` + `RangeCalendar` 组合纳入设计系统。
- [ ] 增加 E2E 测试，覆盖时间线索面板的打开、选择起点、选择终点、Escape 关闭、外部点击关闭等交互。
- [ ] 建立 UI 交互模式检查清单：临时选择器优先使用浮层，禁止将高度变化明显的内容直接插入列表上方。

## 相关文档

- `src/components/references/TimeCluesEntry.tsx` - 时间线索入口，自定义日期范围交互的主修改文件
- `src/components/references/RangeCalendar.tsx` - 新增的应用内日历选择组件
- `src/locales/en.json` - 英文文案，移除 `apply`/`invalidRange`，新增月份切换标签
- `src/locales/ja.json` - 日文文案，同步本地化调整
- `src/locales/zh.json` - 中文文案，同步本地化调整