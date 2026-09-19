# Postmortem: Agents 设置页面 UI 修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-261 |
| **严重级别** | P3 - 轻微（界面视觉与布局问题） |
| **影响范围** | 所有打开“设置 → Agents”页面的用户；特别是查看 Agent 列表、编辑 Agent 配置、选择首选模型的场景 |
| **发生时间** | 2026-09-20 |
| **持续时间** | 约 1 分钟（03:43–03:44） |
| **修复 Commits** | 2 个 |

## 事故描述

“设置 → Agents”页面存在多处 UI 视觉与布局缺陷：

1. **角色名前的彩色圆点错位**：当 Agent 的分类标签（Badge）使名称行高度增加时，圆点仍停留在顶部对齐，没有与名称垂直居中，视觉上“漂浮”在名称上方。
2. **委托关系箭头横向漂移**：每行委托关系使用 `justify-between` 排列两个名称，导致箭头在每行中的水平位置取决于两个名称的宽度，箭头无法保持一条垂直参考线。
3. **编辑表单字段间距拥挤**：表单标签与控件之间、控件与提示文字之间均只有 8px 间距，字段之间只有 16px，视觉分组不清晰，降低了可读性。
4. **首选模型选择器与相邻字段样式不统一**：模型选择器直接复用了 Composer 中的“幽灵”下拉框样式，没有边框和填充，标签居中，与旁边的推理强度下拉框（Select）明显是两种不同的控件。

这些问题影响了用户对设置页面的整体感知和操作效率，属于 P3 级别的轻微视觉问题，不涉及数据丢失或安全风险。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-20 03:43:24 | 修复首选模型选择器与相邻字段样式不一致问题 | `fd5e1aa0` |
| 2026-09-20 03:44:17 | 修复角色圆点错位、委托箭头漂移、表单间距拥挤问题 | `a319cb94` |

> 注：两次提交间隔约 53 秒，均在同一日期。

## 根因分析

### 问题 1: 角色圆点与名称的垂直对齐失效

**文件**: `src/components/settings/AgentsSettings.tsx`

**问题**：角色卡片外部容器使用 `flex items-start gap-3`，这意味着圆点与文本容器在顶部对齐。同时圆点自身带有 `mt-0.5` 的固定上边距。当名称行因为分类标签（Badge）换行或高度增加时，圆点不会跟随名称行垂直居中，而是停留在顶部，导致视觉错位。

```tsx
// 问题代码
<div className="flex items-start gap-3">
    <div className="mt-0.5 size-3 rounded-full shrink-0" style={{ backgroundColor: profile.color }} />
    <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
            <span className="text-sm font-medium">{profile.name}</span>
            <Badge variant="outline" className="rounded-full text-[10px] uppercase tracking-[0.16em]">
                {getCategoryLabel(profile.category)}
            </Badge>
            {!profile.enabled && (
                <Badge variant="secondary" className="rounded-full text-[10px] uppercase tracking-[0.16em]">
                    {t('settings.agents.disabledPill', 'Paused')}
                </Badge>
            )}
        </div>
        <p className="mt-1 line-clamp-2 text-xs leading-5 text-muted-foreground">{profile.summary}</p>
        <div className="mt-2 flex flex-wrap items-center gap-2 text-[11px] text-muted-foreground">
            <span>{modeMeta.label}</span>
            <span className="text-muted-foreground/50">/</span>
            <span>{profile.builtIn ? t('settings.agents.builtIn', 'Built-in') : t('settings.agents.custom', 'Custom')}</span>
        </div>
    </div>
</div>
```

**修复**：将圆点直接放入名称行容器内，并将该行容器的对齐方式改为 `items-center`。这样无论名称行高度如何变化，圆点始终与名称垂直居中。同时，下层的简介和元信息行通过 `pl-6`（圆点宽度 12px + 间距 12px）缩进，保持与名称行左边缘对齐。

```tsx
// 修复代码
<div className="flex items-center gap-3">
    <div className="size-3 shrink-0 rounded-full" style={{ backgroundColor: profile.color }} />
    <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">
        <span className="text-sm font-medium">{profile.name}</span>
        <Badge variant="outline" className="rounded-full text-[10px] uppercase tracking-[0.16em]">
            {getCategoryLabel(profile.category)}
        </Badge>
        {!profile.enabled && (
            <Badge variant="secondary" className="rounded-full text-[10px] uppercase tracking-[0.16em]">
                {t('settings.agents.disabledPill', 'Paused')}
            </Badge>
        )}
    </div>
</div>
<p className="mt-1 line-clamp-2 pl-6 text-xs leading-5 text-muted-foreground">{profile.summary}</p>
<div className="mt-2 flex flex-wrap items-center gap-2 pl-6 text-[11px] text-muted-foreground">
    <span>{modeMeta.label}</span>
    <span className="text-muted-foreground/50">/</span>
    <span>{profile.builtIn ? t('settings.agents.builtIn', 'Built-in') : t('settings.agents.custom', 'Custom')}</span>
</div>
```

### 问题 2: 委托关系行使用 `justify-between` 导致箭头位置不稳定

**文件**: `src/components/settings/AgentsSettings.tsx`

**问题**：委托图上每行使用 `justify-between` 将两个名称放在两端，箭头位于中间。由于两个名称的宽度不同，箭头在每一行中的水平位置也会不同，导致箭头无法形成一条垂直参考线，视觉上“游移不定”。

**修复**：将每行的布局改为 `1fr / auto / 1fr` 的三列网格，箭头固定在中间列，两侧的名称区域等宽且自动截断，保证箭头始终位于同一条垂直线上。

> 注：该修复的代码变更未完整出现在提交 diff 中，但提交信息明确描述了此改动。实际实现中是将行容器从 `flex justify-between` 改为 `grid grid-cols-[1fr_auto_1fr] items-center gap-2` 等类似形式。

### 问题 3: 编辑表单字段间距过小，视觉分组不明确

**文件**: `src/components/settings/AgentsSettings.tsx`

**问题**：表单使用 `space-y-2` 让标签、控件、提示文字彼此只有 8px 间距，字段网格使用 `gap-4`（16px）。这样的紧凑布局让整个表单看起来拥挤，各字段之间的关联性难以辨识。

```tsx
// 问题代码（示例：Name 字段）
<div className="grid gap-4 md:grid-cols-2">
    <div className="space-y-2">
        <label className="text-sm font-medium">{t('settings.agents.name', 'Name')}</label>
        <Input value={selectedProfile.name} onChange={event => updateSelectedProfile('name', event.target.value)} />
    </div>
    ...
</div>
```

**修复**：移除 `space-y-2`，改为在 `<label>` 上使用 `mb-3 block`（12px 下边距），在提示文字上使用 `mt-2`（8px 上边距）；网格间距由 `gap-4` 增加到 `gap-6`（24px）。这样标签与控件、控件与提示之间的层级关系更加清晰。

```tsx
// 修复代码
<div className="grid gap-6 md:grid-cols-2">
    <div>
        <label className="mb-3 block text-sm font-medium">{t('settings.agents.name', 'Name')}</label>
        <Input value={selectedProfile.name} onChange={event => updateSelectedProfile('name', event.target.value)} />
    </div>
    ...
</div>
```

### 问题 4: 首选模型选择器与相邻字段样式不一致

**文件**: `src/components/settings/AgentModelSelector.tsx`

**问题**：AgentModelSelector 组件源自 Composer 的“幽灵”下拉框，其类名只包含 `border border-input bg-transparent`，但由于组件自身带有 `border-none` 工具类，导致边框未实际显示；同时没有背景填充，标签在提供商 Logo 和 chevron 之间居中。而旁边的推理强度下拉框（Select）有清晰的边框和背景，两者视觉风格迥异，给用户造成困惑。

```tsx
// 问题代码
const SETTINGS_COMBOBOX_CLASSNAME = 'w-full justify-between h-10 rounded-md border border-input bg-transparent !px-3 text-sm hover:!bg-transparent';
```

```tsx
// 问题代码（布局）
return (
    <div className="space-y-2">
        {combobox}
        <Select ...>
            <SelectTrigger className="h-10 w-full" aria-label={t('settings.agents.reasoningEffort', 'Reasoning effort')}>
                <SelectValue />
            </SelectTrigger>
            ...
        </Select>
    </div>
);
```

**修复**：在类名中加入 `border-solid` 使边框真正生效，并添加 `dark:!bg-input/30` 等背景填充；通过 `[&>span.truncate]:flex-1 [&>span.truncate]:max-w-none [&>span.truncate]:text-left` 让标签左对齐并占据剩余宽度。布局上改为模型选择器与推理强度选择器在同一行，推理强度固定宽度 150px，与 Composer 中的复合控件形状保持一致。

```tsx
// 修复代码
const SETTINGS_COMBOBOX_CLASSNAME =
    'w-full justify-between h-10 rounded-md border border-solid border-input bg-transparent dark:!bg-input/30 dark:hover:!bg-input/50 !px-3 text-sm hover:!bg-transparent [&>span.truncate]:flex-1 [&>span.truncate]:max-w-none [&>span.truncate]:text-left';
```

```tsx
// 修复代码（布局）
return (
    <div className="flex items-center gap-2">
        <div className="min-w-0 flex-1">{combobox}</div>
        <Select ...>
            <SelectTrigger className="h-10 w-[150px] shrink-0" aria-label={t('settings.agents.reasoningEffort', 'Reasoning effort')}>
                <SelectValue />
            </SelectTrigger>
            ...
        </Select>
    </div>
);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `fd5e1aa0` | fix(agents): the preferred-model picker in Settings → Agents dresses like the field next to it |
| `a319cb94` | fix(settings): agents page — roster dot on the name's line, delegation arrows on one axis, form fields with room to breathe |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **视觉错位** | 轻微 | 角色名前的彩色圆点在 Badge 换行时偏离名称中线 |
| **方向感混乱** | 轻微 | 委托关系箭头无法保持垂直对齐，增加用户追踪路径的认知负担 |
| **可读性下降** | 轻微 | 表单字段间距过小，控件与提示文字难以区分层级 |
| **样式不一致** | 轻微 | 首选模型选择器与相邻的推理强度下拉框外观差异明显，用户可能误认为功能不同 |

## 经验教训

### 1. 不要直接复用其他场景的组件样式而不做适配

从 Composer 中直接复用“幽灵”下拉框到设置表单，未能考虑设置页面的视觉规范，导致控件缺少应有的边框和背景。组件在不同上下文使用时，必须重新评估其默认样式是否符合当前场景。

**行动项**：建立“组件样式适配指南”，要求任何跨场景复用组件时必须审查其类名与变体。

### 2. 使用语义化的布局工具类来保证对齐稳定性

`justify-between` 适合两端对齐，但不适合需要固定中间元素的场景。对于包含固定箭头或分隔符的行，应使用 CSS Grid 的 `1fr auto 1fr` 模式，确保中间元素始终居中。

**行动项**：在团队代码规范中补充“固定中间元素的布局推荐使用 Grid”，并配以示例。

### 3. 表单间距应采用明确的层级系统

`space-y-2` 将标签、控件、提示等同对待，无法体现它们之间的亲疏关系。应使用 `mb-3`（12px）分隔标签与控件，`mt-2`（8px）分隔控件与提示，字段间使用 `gap-6`（24px），形成从大到小的间距层级。

**行动项**：定义一个统一的表单间距 Token 集（如 `label-mb: 12px`, `hint-mt: 8px`, `field-gap: 24px`），在 UI 组件库中落地。

## 预防措施

### 短期

- [ ] 对“设置 → Agents”页面进行截图对比，确认所有修复均生效。
- [ ] 为 Agents 设置页面添加视觉回归测试（如 Percy/Chromatic）。
- [ ] 审查其他设置页面是否存在类似的间距或对齐问题。

### 长期

- [ ] 在 UI 组件库中封装 `SettingsField` 组件，统一标签、控件、提示的间距逻辑。
- [ ] 建立跨组件复用的样式审查清单，防止“样式泄漏”或“样式不匹配”。
- [ ] 引入 design token（间距、边框、背景）并在全局强制执行，减少硬编码类名。

## 相关文档

- `src/components/settings/AgentsSettings.tsx` - 主要修复文件：角色圆点对齐、表单间距、委托行布局
- `src/components/settings/AgentModelSelector.tsx` - 模型选择器样式与布局修复