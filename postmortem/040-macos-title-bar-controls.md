# Postmortem: macOS窗口标题栏控件显示问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-040 |
| **严重级别** | P2 - 中等 (UI 显示问题) |
| **影响范围** | 所有 macOS 平台上的 LiveCoding 窗口用户 |
| **发生时间** | 2026-01-18 |
| **持续时间** | 约 7 分钟 |
| **修复 Commits** | 4 个 |

## 事故描述

macOS 平台上的 LiveCoding 窗口在标题栏控件显示方面存在严重的 UI 问题。具体表现为：

1. **窗口控件重复显示**：系统原生的红绿灯按钮与自定义的窗口控件同时显示
2. **标题栏布局混乱**：标题文本没有正确居中，左侧缺少适当的间距补偿
3. **平台差异处理不当**：没有正确区分 macOS 和其他平台的窗口控件显示逻辑
4. **原生控件位置干扰**：系统原生的交通灯按钮影响了自定义 UI 的布局对齐

这个问题严重影响了用户体验，使得 LiveCoding 窗口在 macOS 上显得不专业且难以使用。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 01-18 20:45 | 隐藏 macOS 上的自定义窗口控件 | `a7a03d9` |
| 01-18 20:46 | 使用不可见占位符保持标题栏对齐 | `ae6c2ea` |
| 01-18 20:49 | **主要修复**：实现假的交通灯按钮和居中布局 | `22259e5` |
| 01-18 20:51 | 彻底隐藏原生交通灯按钮 | `8b87a5f` |

## 根因分析

### 问题 1: 窗口控件重复显示

**文件**: `src/pages/LiveCodingWindow.tsx`

**问题**：在 macOS 上同时显示了系统原生的交通灯按钮和自定义的 WindowControls 组件，导致控件重复。

```typescript
// 问题代码
<div style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
    <WindowControls />
</div>
```

**修复**：添加平台检测，仅在非 macOS 平台显示自定义控件。

```typescript
// 修复代码
{!isMac && (
    <div style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
        <WindowControls />
    </div>
)}
```

### 问题 2: 标题栏布局不对称

**文件**: `src/pages/LiveCodingWindow.tsx`

**问题**：在 macOS 上，标题左侧有原生交通灯按钮占用空间，但右侧没有对应的占位符，导致标题不居中。

```typescript
// 问题代码 - 缺少右侧占位符
<div className={cn('flex items-center gap-2', isMac ? 'ml-20' : '')}>
    <div className={cn('w-2 h-2 rounded-full', isPlaying ? 'bg-accent animate-pulse' : error ? 'bg-destructive' : 'bg-muted-foreground/50')} />
    <span className="text-sm font-medium">{t('liveCoding.title', 'Live Coding')}</span>
</div>
```

**修复**：使用 `justify-between` 布局，左右两侧都添加占位符以实现真正的居中。

```typescript
// 修复代码
<div className="flex items-center justify-between px-4 py-2 border-b bg-card/50 backdrop-blur-sm">
    {/* 左侧假交通灯或占位符 */}
    <div>
        {isMac ? (
            <div className="flex items-center gap-2">
                <div className="w-3 h-3 rounded-full bg-[#ff5f57]" />
                <div className="w-3 h-3 rounded-full bg-[#febc2e]" />
                <div className="w-3 h-3 rounded-full bg-[#28c840]" />
            </div>
        ) : (
            <div className="w-20" />
        )}
    </div>
    {/* 居中标题 */}
    <div className="flex items-center gap-2">
        <div className={cn('w-2 h-2 rounded-full', isPlaying ? 'bg-accent animate-pulse' : error ? 'bg-destructive' : 'bg-muted-foreground/50')} />
        <span className="text-sm font-medium">{t('liveCoding.title', 'Live Coding')}</span>
    </div>
    {/* 右侧窗口控件或占位符 */}
</div>
```

### 问题 3: 原生交通灯按钮干扰

**文件**: `electron/main.ts`

**问题**：使用 `titleBarStyle: 'hiddenInset'` 时，原生交通灯按钮仍然可见，与自定义 UI 产生冲突。

```typescript
// 问题代码
titleBarStyle: isMacLiveCoding ? 'hiddenInset' : 'hidden',
trafficLightPosition: isMacLiveCoding ? { x: 20, y: 20 } : undefined,
```

**修复**：统一使用 `titleBarStyle: 'hidden'` 并通过 `trafficLightPosition` 将原生按钮移出可视区域。

```typescript
// 修复代码
titleBarStyle: 'hidden',
trafficLightPosition: isMacLiveCoding ? { x: -100, y: -100 } : undefined,
```

### 问题 4: 不可见占位符实现不当

**文件**: `src/pages/LiveCodingWindow.tsx`

**问题**：初期使用完全透明的占位符 (`opacity-0 pointer-events-none`) 来平衡布局，但这种方式不够直观。

```typescript
// 问题代码 - 不可见占位符
<div className="flex items-center gap-2 opacity-0 pointer-events-none">
    <div className="w-3 h-3 rounded-full" />
    <div className="w-3 h-3 rounded-full" />
    <div className="w-3 h-3 rounded-full" />
</div>
```

**修复**：使用可见的假交通灯按钮，提供更好的视觉一致性。

```typescript
// 修复代码 - 可见的假交通灯
<div className="flex items-center gap-2">
    <div className="w-3 h-3 rounded-full bg-[#ff5f57]" />
    <div className="w-3 h-3 rounded-full bg-[#febc2e]" />
    <div className="w-3 h-3 rounded-full bg-[#28c840]" />
</div>
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `a7a03d9` | 隐藏 macOS 上的自定义窗口控件，避免重复显示 |
| `ae6c2ea` | 添加不可见占位符实现标题栏对称布局 |
| `22259e5` | **主要修复**：实现假交通灯和完整的居中布局方案 |
| `8b87a5f` | 彻底隐藏原生交通灯按钮，消除视觉干扰 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **UI 混乱** | 高 | 窗口控件重复显示，界面看起来破损 |
| **布局错乱** | 中 | 标题文本没有正确居中对齐 |
| **平台体验不一致** | 中 | macOS 和其他平台显示效果差异过大 |
| **用户困惑** | 低 | 多套控件可能导致用户不知道点击哪个 |

## 经验教训

### 1. 跨平台 UI 设计需要深入理解平台差异

不同操作系统对窗口装饰和标题栏的处理方式存在本质差异。macOS 有独特的交通灯按钮设计，而 Windows/Linux 使用不同的控件布局。开发时必须为每个平台制定专门的 UI 策略。

**行动项**: 建立跨平台 UI 组件设计规范，明确每个平台的特殊处理需求。

### 2. 布局对称性对用户体验至关重要

标题栏作为应用的重要视觉元素，其布局的对称性和居中效果直接影响用户对应用专业性的感知。单侧占位符的方式无法实现真正的视觉平衡。

**行动项**: 在 UI 评审中加入布局对称性检查项，确保在所有平台上都有良好的视觉效果。

### 3. Electron 窗口配置的复杂性

Electron 的 `titleBarStyle` 和 `trafficLightPosition` 配置选项之间存在复杂的交互关系。错误的配置组合会导致原生控件与自定义 UI 的冲突。

**行动项**: 创建 Electron 窗口配置最佳实践文档，记录各种配置选项的效果和适用场景。

### 4. 渐进式修复策略的重要性

本次修复采用了渐进式策略，从隐藏重复控件开始，逐步完善布局和视觉效果。这种方式避免了一次性大改动可能带来的新问题。

**行动项**: 在处理复杂 UI 问题时，优先采用小步快跑的修复策略。

## 预防措施

### 短期

- [ ] 为所有自定义窗口添加跨平台 UI 测试用例
- [ ] 建立 macOS 特定的 UI 组件库，处理交通灯按钮相关的布局问题
- [ ] 添加 Electron 窗口配置的自动化测试

### 长期

- [ ] 开发跨平台窗口装饰组件，统一处理不同平台的标题栏差异
- [ ] 实现设计系统中的窗口布局规范，确保所有窗口的一致性
- [ ] 建立 UI 回归测试流程，覆盖所有支持的操作系统

## 相关文档

- `electron/main.ts` - Electron 主进程窗口配置
- `src/pages/LiveCodingWindow.tsx` - LiveCoding 窗口 UI 组件
- `src/components/WindowControls.tsx` - 自定义窗口控件组件