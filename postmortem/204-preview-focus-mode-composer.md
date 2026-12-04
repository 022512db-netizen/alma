# Postmortem: 预览专注模式编辑器生命周期与胶囊样式修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-204 |
| **严重级别** | P2 - 中等 (UI 组件生命周期与渲染缺陷) |
| **影响范围** | 所有使用 Artifact 预览专注模式（Focus Mode）的用户 |
| **发生时间** | 2026-08-25 (功能引入后持续存在，于当日集中修复) |
| **持续时间** | 功能引入至 2026-08-25 22:50，修复间隔约 31 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

预览专注模式（Focus Mode）存在两类相互关联的缺陷，均源于将专注模式状态视为"自由浮动标志"而非"Dock 的固有属性"：

1. **状态生命周期缺陷**：`isFocusMode` 标志被放置在与 Dock 状态（`isOpen`、`width`）不同的 Context 中。当启动 Dev Server 等工作区状态变更时，Dock 会从"不知道专注模式存在"的宽度重新渲染，导致预览静默退出全屏。更严重的是，关闭 Dock 时从未清除专注模式标志，导致布局仍然描述一个"屏幕上不存在的预览"——在既没有浏览器打开也没有全屏的情况下，编辑器（Composer）依旧悬浮在对话上方。

2. **渲染层叠缺陷**：专注模式下的编辑器曾是一条接近全宽的工具栏，且由于 Chat 列与 Artifact Dock 是处于同一 z-index 的兄弟级堆叠上下文（stacking context），Dock 因在 DOM 中靠后而始终覆盖编辑器，无论编辑器的 z-index 提升到多高都无法解决——编辑器实际上从未正确显示过。

这个问题的直接后果是用户在专注模式下试图使用编辑器时无法进行交互，同时在 Dock 关闭后看到不应存在的悬浮 UI 元素。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-25 22:19 | 将专注模式状态迁移至 ArtifactWorkspaceContext，修复 Dock 关闭时状态未清除问题 | `e1603b9e` |
| 2026-08-25 22:50 | 重构专注模式编辑器为 Portal 挂载的胶囊样式，修复 stacking context 覆盖问题 | `91e77e47` |

## 根因分析

### 问题 1: 专注模式状态与 Dock 状态分离

**文件**: `src/contexts/ArtifactPanelContext.tsx`, `src/contexts/ArtifactWorkspaceContext.tsx`, `src/contexts/artifactPanelContextDef.ts`, `src/contexts/artifactWorkspaceContextDef.ts`

**问题**：`isFocusMode` 被存储在 `ArtifactPanelContext` 中，而它实际修改和影响的 Dock 状态（`isOpen` 和 `width`）却存储在 `ArtifactWorkspaceContext` 中。这种状态分离导致了两类故障：

- **外部变更击落专注模式**：当工作区状态发生变化（如 Dev Server 启动）时，Dock 会从 `ArtifactWorkspaceContext` 中重新读取其宽度等信息，但由于 `isFocusMode` 在另一个 Context 中，Dock 的重新渲染逻辑完全不知道专注模式的存在，导致预览从全屏状态中被"击落"。

- **状态残留**：当 Dock 关闭时，`setIsOpenState(false)` 被调用，但 `isFocusMode` 标志未同步清除。这个过期的 `true` 值使得布局系统继续描述一个"存在于屏幕上"的预览，导致 Composer 悬浮在没有预览的对话上方。

```typescript
// 问题代码 — ArtifactPanelContext.tsx
// isFocusMode 与 Dock 的 isOpen/width 处于不同 Context
const [isFocusMode, setFocusModeState] = useState(false);
const setFocusMode = useCallback((focus: boolean) => {
    setFocusModeState(focus);
    if (focus) setIsOpenState(true);  // 尝试影响另一个 Context 的 Dock 状态
}, []);
```

**修复**：将 `isFocusMode` 状态迁移至 `ArtifactWorkspaceContext`，使其与 `isOpen` 和 `width` 同处一个 Context。同时添加了两道防线：

1. **主动清除**：在 `handleSetIsOpen` 中，当 Dock 关闭时主动调用 `setFocusModeState(false)`。
2. **被动防护**：在 Context 对外提供的 `value` 中，将 `isFocusMode` 报告为 `isFocusMode && isOpen`，确保即使 `isFocusMode` 状态意外残留，消费者也无法读取到过期的 `true` 值。

```typescript
// 修复代码 — ArtifactWorkspaceContext.tsx
// isFocusMode 与 Dock 的 isOpen/width 处于同一 Context
const [isFocusMode, setFocusModeState] = useState(false);
const setFocusMode = useCallback((focus: boolean) => {
    setFocusModeState(focus);
    if (focus) setIsOpenState(true);
}, []);

// 关闭 Dock 时清除专注模式
const handleSetIsOpen = useCallback((open: boolean) => {
    setIsOpenState(open);
    if (!open) {
        setUserDismissedSidebar(true);
        setFocusModeState(false);
    }
}, []);

// 对外报告时，Dock 关闭则专注模式必定为 OFF
isFocusMode: isFocusMode && isOpen,
```

### 问题 2: Composer 被困在 Stacking Context 中

**文件**: `src/pages/Chat.tsx`, `src/components/artifacts/dockGeometry.ts`

**问题**：专注模式下的 Composer 原本渲染在 Chat 列的内部，而 Chat 列与 Artifact Dock 是同一层级的 sibling stacking context。Dock 在 DOM 中位置靠后，因此无论如何提高 Composer 自身的 z-index，都无法覆盖 Dock。这是一个 CSS 层叠上下文的根本性限制：z-index 只在同一 stacking context 内有效，无法跨越 sibling context。

同时，Composer 的样式（`max-w-[760px]`、`left/right` 定位）使其几乎全宽展示，视觉上更像页面的 footer 而非浮层，这产生了语义混淆：

```typescript
// 问题代码 — Chat.tsx (Composer 在 Chat 列内部)
<div
    ref={inputContainerRef}
    className={cn(
        'relative w-full transition-opacity ease-out pr-2.5',
        artifactFocusMode && 'pointer-events-none fixed bottom-4 z-50 mx-auto max-w-[760px] px-0 pr-0 [&>*]:pointer-events-auto'
    )}
    style={{
        ...(artifactFocusMode
            ? {
                  left: `${focusComposerLeft}px`,
                  right: '16px',
                  width: 'auto',
              }
            : null),
    }}
>
```

**修复**：通过 `createPortal` 将专注模式的 Composer 挂载到 `<body>`，这是唯一能脱离 Chat 列 stacking context 的方式。同时，Composer 不再使用全宽设计，而是采用"胶囊"（pill）模式——空闲时是紧凑的居中胶囊，聚焦时展开为完整的编辑器。

```typescript
// 修复代码 — Chat.tsx (Portal 挂载 + 胶囊模式)
function withFocusPortal(active: boolean, node: React.ReactNode): React.ReactNode {
    if (!active || typeof document === 'undefined') return node;
    return createPortal(node, document.body);
}

// focusComposerBox: 计算 Composer 的居中位置和宽度
export function focusComposerBox(
    windowWidth: number,
    mainSidebarCollapsed: boolean,
    mainSidebarWidth: number,
    collapsed: boolean
): FocusComposerBox {
    const left = mainSidebarCollapsed ? 0 : mainSidebarWidth;
    const areaWidth = Math.max(0, windowWidth - left);
    const width = collapsed
        ? Math.min(360, Math.max(220, areaWidth * 0.26))
        : Math.min(FOCUS_COMPOSER_MAX_WIDTH, Math.max(320, areaWidth * 0.72));
    return { centerX: left + areaWidth / 2, width };
}
```

### 问题 3: Composer 失焦逻辑缺失

**文件**: `src/pages/Chat.tsx`

**问题**：在引入胶囊模式之前，Composer 只有一种状态（始终展开），因此不存在"失焦后怎样"的问题。但引入胶囊模式后，需要精确定义"何时收缩回胶囊"。如果使用过于简单的 `onBlur` 处理，用户在打开模型选择器等 Portal 弹层时，Composer 会因为失焦而被收缩——这会破坏用户正在进行的操作。

```typescript
// 问题代码（伪代码，描述设计缺陷）
// 无失焦处理 — Composer 只有展开状态，无收缩逻辑
// 也无 Portal 挂载 — 无法脱离 stacking context
```

**修复**：引入了带延迟的失焦处理逻辑，通过三类检查确保 Composer 只在确实应该收缩时才收缩：

1. 焦点是否仍然在 Composer 容器内
2. 焦点是否在 Portal 弹层中（Radix Popper、Dialog、Menu、Listbox）
3. 是否有未提交的草稿内容

```typescript
// 修复代码 — Chat.tsx (延迟失焦 + 多重检查)
const handleFocusComposerBlur = useCallback(() => {
    window.setTimeout(() => {
        const host = inputContainerRef.current;
        const active = document.activeElement as HTMLElement | null;
        if (host && active && host.contains(active)) return;
        if (active?.closest?.('[data-radix-popper-content-wrapper],[role="dialog"],[role="menu"],[role="listbox"]')) return;
        if (draftRef.current.trim().length > 0) return;
        setFocusComposerCollapsed(true);
    }, 120);
}, []);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `e1603b9e` | 将 `isFocusMode` 状态从 ArtifactPanelContext 迁移至 ArtifactWorkspaceContext；Dock 关闭时自动清除专注模式标志；对外报告 `isFocusMode = isFocusMode && isOpen` |
| `91e77e47` | Composer 通过 Portal 挂载至 `<body>` 以脱离 stacking context；引入空闲胶囊/聚焦展开双态设计；添加延迟失焦处理；新增 `focusComposerBox` 几何计算函数及单元测试 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能缺失** | 高 | 专注模式下的 Composer 因 stacking context 问题从未正确显示，用户无法在专注模式下与 AI 进行交互 |
| **视觉中断** | 中 | 启动 Dev Server 等工作区状态变更时，预览从全屏状态静默退出，打断用户的工作流 |
| **布局错误** | 中 | Dock 关闭后，无预览支撑的 Composer 悬浮在对话上方，看起来像是一个"幽灵 UI 元素" |
| **状态残留** | 中 | `isFocusMode` 标志在 Dock 关闭后未清理，影响所有依赖此状态的消费者组件 |

## 经验教训

### 1. 状态必须与其所描述的对象同生共死

`isFocusMode` 本质上是 Dock 的一个属性——它描述的是"Dock 是否以全屏模式展示其预览"。但该状态却被存储在与 Dock 状态完全分离的 Context 中，导致状态生命周期与对象生命周期脱节。

**核心原则**：一个状态标志如果只在特定对象存在时有意义，那么它就应该存放在该对象所属的状态容器中。如果状态被散落在不同的 Context 中，任何一方的更新都可能导致状态不同步。

**行动项**: 审查所有跨 Context 的状态依赖，建立"状态归属"检查清单——每个状态标志必须有明确的"宿主对象"，且状态生命周期与宿主对象生命周期绑定。

### 2. CSS Stacking Context 是硬边界，z-index 无法穿透

Chat 列和 Artifact Dock 是同级 stacking context，Composer 在 Chat 列内部无论设置多高的 z-index 都无法覆盖 Dock。这不是 CSS 技巧可以解决的问题，而是必须通过 Portal 改变 DOM 挂载位置来从根本上脱离嵌套的 stacking context。

**核心原则**：当需要 UI 元素浮动在其他同级容器之上时，Portal 是唯一可靠的解决方案。在组件设计阶段就应该识别此类跨容器浮层需求。

**行动项**: 建立浮层组件设计规范，对于任何需要跨容器显示的浮层组件，默认使用 Portal 挂载至 `<body>`。

### 3. 浮层 UI 的视觉语义应当与功能语义一致

接近全宽的 Composer 在视觉上被用户读作"页面的 footer"而不是"浮在页面上的工具"，这种视觉语义的混淆会降低用户对浮动 UI 的理解能力。胶囊形态在空闲时提供了一种明确的"浮层"暗示，而展开时通过卡片边框和阴影强化了这一语义。

**核心原则**：浮动 UI 的设计应刻意制造"浮"的视觉暗示——紧凑的初始形态、卡片边框、醒目的阴影——而非与页面布局元素混合成一体。

**行动项**: 在设计系统中定义"浮动元素"的视觉规范，包括初始形态、展开形态以及过渡行为。

### 4. 失焦处理需要考虑 Portal 弹层的焦点逃逸

在引入失焦收缩逻辑时，一个容易被忽视的问题是：用户点击 Composer 内的模型选择器按钮时，Portal 打开的菜单会导致 Composer 失去焦点。如果不特殊处理，Composer 会在用户操作进行到一半时收缩。

**核心原则**：处理 UI 组件的失焦事件时，必须考虑焦点是否转移到了该组件逻辑上所属的 Portal 弹层中。使用带延迟的检查配合 DOM 选择器是有效的防护手段。

**行动项**: 为失焦相关逻辑添加单元测试，覆盖"焦点转移到 Portal 弹层"的场景。

## 预防措施

### 短期

- [ ] 审查所有 Context 中的状态标志，确认每个标志的"宿主对象"是否正确
- [ ] 对所有跨容器浮层组件进行一次 stacking context 审计
- [ ] 为专注模式的进入/退出添加 E2E 测试，覆盖 Dock 关闭、工作区状态变更等边界场景

### 长期

- [ ] 建立"状态归属"代码审查规则——状态标志必须与其宿主对象存储在同一状态容器中
- [ ] 建立浮层组件设计规范——跨容器浮层默认使用 Portal，空闲态采用胶囊形态
- [ ] 添加布局回归测试套件，覆盖专注模式下的 Composer 定位与尺寸
- [ ] 在开发工具中集成 stacking context 检查工具，辅助排查 CSS 层叠问题

## 相关文档

- `src/contexts/ArtifactPanelContext.tsx` - 移除了 `isFocusMode` 状态，职责收窄为面板内容管理
- `src/contexts/ArtifactWorkspaceContext.tsx` - 新增 `isFocusMode` 状态，与 Dock 状态同处一室
- `src/contexts/artifactPanelContextDef.ts` - 移除了 `isFocusMode` 和 `setFocusMode` 的类型定义
- `src/contexts/artifactWorkspaceContextDef.ts` - 新增了 `isFocusMode` 和 `setFocusMode` 的类型定义及描述注释
- `src/components/artifacts/ArtifactSidebar.tsx` - 从 ArtifactWorkspaceContext 获取 `isFocusMode`
- `src/components/artifacts/preview/PreviewContainer.tsx` - 专注模式状态从 ArtifactPanelContext 切换为 ArtifactWorkspaceContext
- `src/components/artifacts/dockGeometry.ts` - 新增 `focusComposerBox` 函数和 `FOCUS_COMPOSER_MAX_WIDTH` 常量
- `src/components/artifacts/dockGeometry.test.ts` - 新增 `focusComposerBox` 的单元测试
- `src/pages/Chat.tsx` - Portal 挂载、胶囊模式、失焦处理逻辑