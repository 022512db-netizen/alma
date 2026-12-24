# Postmortem: 预览区点击折叠交互修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-206 |
| **严重级别** | P2 - 中等 (UI 交互缺陷 / 用户体验问题) |
| **影响范围** | 所有使用焦点模式（focus mode）预览区的用户，涉及 composer 折叠/展开交互 |
| **发生时间** | 2026-08-27 16:15 ~ 2026-08-27 17:34 |
| **持续时间** | 约 1 小时 19 分钟 |
| **修复 Commits** | 4 个 |

## 事故描述

焦点模式（focus mode）下的 composer（输入区）具备自动折叠交互：当用户离开时，展开的 composer 应收缩为 pill 形态。这一交互在实现中暴露出多重缺陷：

1. **点击模型选择器导致 composer 意外折叠**：用户点击模型选择器（model picker）打开菜单时，blur 守卫误判为"用户离开"，在菜单刚刚打开的瞬间将 composer 折叠，菜单被其宿主容器从下方抽走。
2. **展开后首次点击被穿透**：防闪烁守卫在展开后设置 `pointer-events: none`，且等待指针移动 24px 才能解除——用户展开后立即点击工具栏时，点击穿透 composer，textarea 失焦，blur 规则折叠了 composer。
3. **点击外部空白处无法折叠（回归）**：修复上述问题的过程中，守卫将"焦点落在 `<body>`"视为"用户仍在交互"，但点击惰性空白背景同样会让焦点落在 `<body>`——用户点击外部空白处后 composer 毫无反应。
4. **折叠卡片圆角不协调**：外层卡片的圆角曲率与内层 composer 不匹配，外圈比内圈更"紧"，视觉上呈现"捏紧"的观感。该问题源于使用固定像素字面量，未考虑根字体尺寸（rem）的用户设置。
5. **手动拖拽面板可能遮挡聊天列**（同批次修复）：渲染与拖拽使用两套不同的宽度计算公式，侧边栏折叠后可能出现面板覆盖顶部工具栏区域、聊天列被完全遮盖的情况。

这是一个涉及**焦点模式核心交互**的问题：composer 的折叠/展开状态机在多次修复中反复出现回归，暴露出交互规则设计层面的根本缺陷。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-27 16:15 | fix(preview): 同心圆角修正，且点击模型选择器不再折叠 composer | `23da014d` |
| 2026-08-27 17:20 | fix(preview): 停止追问焦点去了哪里，改为询问是否有菜单打开 | `a6f7ae45` |
| 2026-08-27 17:30 | fix(preview): 展开后的第一次点击被自己的守卫吞掉 | `fa01e423` |
| 2026-08-27 17:34 | fix(preview): 点击 composer 外部空白处恢复折叠行为 | `ca33304d` |

## 根因分析

### 核心问题：以"焦点去向"推断用户意图

composer 折叠规则最初的实现遍布在 blur 回调中，试图通过回答"焦点去了哪里"来判断"用户是否离开"。问题在于：焦点在弹层打开期间，不同实现下可能落在触发器、portalled 内容、或短暂停留在 `<body>` 上——每次针对某一个具体去向的"补丁"只能覆盖一个场景，并在另一个场景下失效。该规则前后四次出错，每一次都源于使用了一个**不能区分当前场景的信号**。

### 问题 1: Blur 守卫将弹层打开时的焦点状态误判为"用户离开"

**文件**: `src/pages/Chat.tsx`

**问题**：点击模型选择器后，Radix 弹层在打开过程中会把焦点短暂留在 `<body>`。原始的 blur 守卫将 `document.activeElement === body` 解读为"用户走了"，于是折叠了 composer——而实际上这是弹层打开过程中的临时状态，菜单刚刚被打开就被从下面抽走了。

```typescript
// 问题代码
window.setTimeout(() => {
    const host = inputContainerRef.current;
    const active = document.activeElement as HTMLElement | null;
    if (host && active && host.contains(active)) return;
    if (active?.closest?.('[data-radix-popper-content-wrapper],[role="dialog"],[role="menu"],[role="listbox"]')) return;
    if (draftRef.current.trim().length > 0) return;
    setFocusComposerCollapsed(true);
}, 120);
```

**修复**：首次修复中增加了对"焦点在 `<body>`"（即焦点无处可去）的保护，以及"指针悬停在 composer 上"的保护。但后续修复证明这只是权宜之计。

```typescript
// 修复代码（第一次迭代）
const active = document.activeElement as HTMLElement | null;
if (host && active && host.contains(active)) return;
if (active?.closest?.('[data-radix-popper-content-wrapper],[role="dialog"],[role="menu"],[role="listbox"]')) return;
// Focus on <body> means focus went NOWHERE — the state a popover
// leaves behind for a moment while it opens.
if (!active || active === document.body) return;
if (host?.matches(':hover')) return;
if (draftRef.current.trim().length > 0) return;
setFocusComposerCollapsed(true);
```

### 问题 2: 折叠卡片圆角使用固定像素字面量

**文件**: `src/pages/Chat.tsx`

**问题**：外层卡片使用 `rounded-2xl`（16px），而内层 composer 的圆角是 `calc(1.375rem + 1px)`（在 16px 根字体下为 23px）。外层曲线比内层更"紧"，视觉上不协调。且内层圆角随根字体尺寸缩放——用户的根字体是 13px 时，内层实际为 18.875px——任何固定的像素字面量只能在恰好一个字体尺寸下保持同心。

```typescript
// 问题代码
'rounded-2xl border border-border/60 bg-background/90 p-2 shadow-2xl backdrop-blur-xl supports-[backdrop-filter]:bg-background/75'
```

**修复**：同心圆的数学关系是：外半径 = 内半径 + 内外间距。间距为 `p-2`（8px）+ 卡片自身 1px border。最终采用基于 rem 的 `calc(1.875rem + 2px)`，使外层随内层同步缩放。注意不能写成三项 `calc()`，因为 Tailwind 会静默丢弃三项 calc 而不生成任何 CSS 规则。

```typescript
// 修复代码（最终版）
'rounded-[calc(1.875rem+2px)] border border-border/60 bg-background/90 p-2 shadow-2xl backdrop-blur-xl supports-[backdrop-filter]:bg-background/75'
```

### 问题 3: 防闪烁守卫无限期等待指针移动

**文件**: `src/components/artifacts/dockGeometry.ts`, `src/lib/composerCollapse.ts`, `src/pages/Chat.tsx`

**问题**：展开 composer 时，防闪烁守卫（anti-flicker guard）将 composer 设为 `pointer-events: none`，直到指针移动 24px 才解除。这导致展开后第一次点击直接穿透 composer：菜单没有打开，textarea 失焦，blur 规则根据所有可用信号判断"没人在用"，折叠了 composer。移动指针再回来就"修好"了——因为那正好走了 24px。更隐蔽的是，`pointer-events: none` 同时抑制了 `:hover`，所以 `hostHovered` 信号也无法覆盖这种情况。

```typescript
// 问题代码
useEffect(() => {
    if (composerPointerArmed) return;
    // ...pointermove 需要移动 24px 才能 arm
    window.addEventListener('pointermove', onMove, { capture: true });
    window.addEventListener('pointerdown', arm, { once: true, capture: true });
    return () => {
        window.removeEventListener('pointermove', onMove, { capture: true });
        window.removeEventListener('pointerdown', arm, { capture: true });
    };
}, [composerPointerArmed]);
```

**修复**：守卫应该在短暂时间后自动过期，而不是无限期等待某个特定交互（指针移动或按下）。使用 150ms 的超时，无论移动、按下或超时三者中哪个先发生，都解除守卫。同时，`shouldCollapseComposer` 新增 `pointerGuardActive` 信号：一个无法接收指针的 composer，不可能被指针抛弃。

```typescript
// 修复代码
export const COMPOSER_REARM_TIMEOUT_MS = 150;

// composerCollapse.ts 新增信号
/**
 * The brief window after expanding where the composer refuses pointers...
 * Note this window also suppresses :hover, so hostHovered cannot cover it.
 */
pointerGuardActive: boolean;

// 修复后的 shouldCollapseComposer
if (activeIsInside) return false;
// A composer that cannot receive pointers cannot have been abandoned by one.
if (pointerGuardActive) return false;
if (hasOpenOverlay) return false;
if (hostHovered) return false;
if (hasDraft) return false;
return true;

// setTimeout 自动解除
const expiry = window.setTimeout(arm, COMPOSER_REARM_TIMEOUT_MS);
return () => {
    window.removeEventListener('pointermove', onMove, { capture: true });
    window.removeEventListener('pointerdown', arm, { capture: true });
    window.clearTimeout(expiry);
};
```

### 问题 4: "焦点在 body"信号无法区分弹层打开与点击空白背景

**文件**: `src/lib/composerCollapse.ts`, `src/lib/composerCollapse.test.ts`, `src/pages/Chat.tsx`

**问题**：第一次修复引入的 `activeIsNowhere`（焦点在 `<body>` 或 null）保护块原本是为了保护弹层打开中的 composer——但点击惰性空白背景同样会让焦点留在 `<body>`，而这是最直接的"离开"方式。守卫无法区分这两种场景，于是同时屏蔽了两者：点击 composer 外部空白处后 composer 毫无反应。这是一个二修复引入的回归。

```typescript
// 问题代码
export interface CollapseInput {
    /** Focus went nowhere: <body>, or nothing at all. */
    activeIsNowhere: boolean;
    // ...
}

export function shouldCollapseComposer({ hasOpenOverlay, activeIsInside, activeIsNowhere, hostHovered, hasDraft }: CollapseInput): boolean {
    if (activeIsInside) return false;
    if (hasOpenOverlay) return false;
    if (activeIsNowhere) return false;  // ← 回归根源
    if (hostHovered) return false;
    if (hasDraft) return false;
    return true;
}
```

**修复**：移除 `activeIsNowhere` 信号，而不是继续细化。弹层打开的场景已经由 `hasOpenOverlay`（直接询问"是否有打开的菜单"）正确回答；一个在两个场景中完全相同信号，只会不可避免地破坏其中一个。最终规则只保留能真正区分场景的信号。

```typescript
// 修复代码（最终版）
export interface CollapseInput {
    /** Any portalled overlay is open — a menu, popover or dialog. */
    hasOpenOverlay: boolean;
    /** Focus landed inside the composer itself. */
    activeIsInside: boolean;
    /** The pointer is resting on the composer. */
    hostHovered: boolean;
    /** There is unsent text the pill would hide. */
    hasDraft: boolean;
    /** The brief window after expanding where the composer refuses pointers. */
    pointerGuardActive: boolean;
}

export function shouldCollapseComposer({ hasOpenOverlay, activeIsInside, hostHovered, hasDraft, pointerGuardActive }: CollapseInput): boolean {
    if (activeIsInside) return false;
    // A composer that cannot receive pointers cannot have been abandoned by one.
    if (pointerGuardActive) return false;
    // Anything the composer opened is still the composer being used.
    if (hasOpenOverlay) return false;
    if (hostHovered) return false;
    if (hasDraft) return false;
    return true;
}
```

### 同批次修复：手动拖拽面板宽度钳制公式不一致

**文件**: `src/components/artifacts/dockGeometry.ts`

**问题**：手动（拖拽）调整 dock 大小时，渲染与拖拽使用两套不同公式——拖拽路径预留了折叠侧边栏时的浮动 chrome 空间（190px），渲染路径没有。因此当侧边栏展开时存储的宽度，在侧边栏折叠后渲染时会覆盖在 chrome 之上。

**修复**：新增纯函数 `dockManualMaxWidth`，统一渲染与拖拽的钳制逻辑，始终为聊天列保留至少 360px 可用宽度，确保手动拖拽不会将 composer 完全埋入 dock 下方。

```typescript
// 修复代码
export const MIN_CHAT_COLUMN_WIDTH = 360;
export const COLLAPSED_CHROME_RESERVE = 190;

export function dockManualMaxWidth({ windowWidth, sidebarCollapsed, mainSidebarWidth, panelWidth }: DockMaxWidthInput): number {
    const leftReserve = (sidebarCollapsed ? COLLAPSED_CHROME_RESERVE : mainSidebarWidth) + MIN_CHAT_COLUMN_WIDTH;
    const max = windowWidth - leftReserve - panelWidth;
    return Math.max(Math.min(300, Math.max(0, windowWidth - panelWidth)), max);
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `23da014d` | 初步修复：同心圆角（临时采用 32px 字面量）；点击模型选择器时通过保护 `focus on body` 与 `:hover` 防止折叠 |
| `a6f7ae45` | 将折叠规则抽取为纯函数 `shouldCollapseComposer` 并附带 7 个单元测试；将圆角修正为基于 rem 的 `calc(1.875rem+2px)` |
| `fa01e423` | 防闪烁守卫增加 150ms 自动过期；`shouldCollapseComposer` 新增 `pointerGuardActive` 信号；同批次修复手动拖拽面板宽度钳制公式 |
| `ca33304d` | 移除 `activeIsNowhere` 信号，消除"点击外部空白处无法折叠"的回归 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能失效** | 高 | 点击模型选择器时 composer 意外折叠，菜单刚打开即被关闭 |
| **交互阻断** | 高 | 展开后第一次点击工具栏被穿透，用户必须移动指针后才能正常操作 |
| **功能回归** | 中 | 点击 composer 外部空白处无法折叠（第二次修复引入，第四次修复移除） |
| **视觉缺陷** | 低 | 折叠卡片圆角不协调，外圈与内圈曲率不匹配，呈现"捏紧"感 |
| **布局遮挡** | 中 | 手动拖拽面板在侧边栏折叠后可能遮挡聊天列和 composer |

## 经验教训

### 1. 不要用"焦点去向"推断用户意图

焦点在弹层打开期间的具体位置因实现而异——有时留在触发器上，有时移到 portalled 内容中，有时短暂停留在 `<body>`。每次针对某一个焦点去向写规则，都只能覆盖一个场景并错过另一个。

**行动项**: 评审所有基于 `document.activeElement` 位置判断用户意图的守卫逻辑，替换为直接观察可观测状态（是否打开了菜单、指针是否悬停、是否有草稿）。

### 2. 防闪烁守卫必须有自动过期机制

守卫的唯一职责是吞掉打开 composer 的那一次点击的尾巴——这个交互在一两帧内结束。一个等待指针移动的守卫会持续存在，吞掉用户接下来做的任何事。

**行动项**: 为所有"临时禁用的交互守卫"增加超时自动解除机制，并设置合理的默认超时（如 150ms）。

### 3. 纯函数 + 单元测试是状态机逻辑的基本保障

折叠规则被抽取为纯函数 `shouldCollapseComposer` 并附带 7 个测试（包括精确复现被报告场景的测试用例），是后续两次快速修复回归的基础。每次修改规则时，测试迫使开发者明确陈述相信什么，而不是重新发现它。

**行动项**: 所有复杂的 UI 交互状态判断（展开/折叠、显示/隐藏、启用/禁用）必须抽取为纯函数并配套单元测试。

### 4. 信号必须能够区分场景，否则就该移除

`activeIsNowhere` 在"弹层打开"和"点击空白背景"两个场景中完全相同，因此它无法区分二者。一个无差别发信号的变量只能破坏其中一个场景。移除它，而不是继续细化它。

**行动项**: 在守卫逻辑设计中，对每个新增信号追问："这个信号能否区分我需要区分的两个场景？如果不能，就移除它。"

## 预防措施

### 短期

- [ ] 审查所有在 blur/focus 回调中使用 `document.activeElement` 判断用户意图的代码路径
- [ ] 为 `shouldCollapseComposer` 补充覆盖所有已知场景的测试，并纳入 CI
- [ ] 添加 "展开 composer → 立即点击工具栏" 的组件级集成测试
- [ ] 检查是否有其他防闪烁守卫缺少超时自动解除机制

### 长期

- [ ] 将 composer 的交互状态（collapsed / expanded / armed / disarmed）建模为显式状态机，而非多个布尔信号组合
- [ ] 为焦点模式预览区建立完整的 E2E 交互测试矩阵（展开 → 点击菜单 → 打开弹层 → 关闭弹层 → 点击外部 → 折叠）
- [ ] 建立前端交互规则设计评审流程，任何基于焦点/指针/时序的守卫逻辑变更必须有测试和设计说明

## 相关文档

- `src/pages/Chat.tsx` - 主聊天页面，包含 blur 守卫、折叠状态管理、圆角样式
- `src/lib/composerCollapse.ts` - composer 折叠规则纯函数（新增）
- `src/lib/composerCollapse.test.ts` - composer 折叠规则的 7 个单元测试（新增）
- `src/components/artifacts/dockGeometry.ts` - 面板几何计算，含手动宽度钳制公式与守卫超时常量