# Postmortem: 预览底部编辑器停靠与接近行为修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-203 |
| **严重级别** | P2 - 中等 (交互体验缺陷，非数据安全问题) |
| **影响范围** | 所有在 Artifact 专注模式 (Focus Mode) 下使用浮动编辑器和预览页面的用户 |
| **发生时间** | 2026-08-26 00:15 ~ 2026-08-26 15:50 |
| **持续时间** | 约 15 小时 35 分钟 |
| **修复 Commits** | 7 个 |

## 事故描述

在 Artifact 专注模式下，浮动编辑器（Focus Composer）及其底部停靠手柄（Dock Handle）的停靠与接近行为存在多处系统性问题：

1. **接近行为极性反转**：整个编辑器组（而非仅手柄）响应指针接近——当指针离开底部区域时编辑器完全消失，用户必须"召唤"编辑器才能输入，违背了"编辑器始终存在"的设计意图。
2. **几何空间不足**：浮动编辑器底部仅距窗口边缘 16px，而手柄需要 24px 的向下行程，导致手柄展开时滑出窗口而非从编辑器后方滑出。
3. **收起状态不彻底**：收起后仍是全宽条形，仅露出细条，视觉上像"半关上的条"而非可拉起的标签页；且收起会被指针接近意外撤销。
4. **模型选择器闪烁**：每次点击展开编辑器时，模型选择器会在静止光标下方瞬间打开又关闭，用户看到菜单闪烁。
5. **接近探测区过宽**：探测带横贯整个窗口宽度，指针停留在远离编辑器的角落也会触发编辑器回到视野。
6. **指针守卫失效**：前两轮修复中的指针守卫（Pointer Guard）因 CSS 特异性被完全击败，在用户视角下毫无效果。

这些问题集中导致专注模式下的编辑器交互既不自然也不可靠，用户无法信任收起和展开的预期行为。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 08-26 00:15 | **修复**：编辑器保持常驻，仅手柄响应接近 | `e839999b` |
| 08-26 00:26 | **修复**：为手柄留出空间，收起后的编辑器变为标签页形态 | `9646c55c` |
| 08-26 00:36 | **修复**：收起行程抵达窗口边缘，收起状态不被接近撤销 | `fc6b44f4` |
| 08-26 13:04 | **修复**：完全收起后彻底离开页面；展开不再触发模型选择器 | `0fe284e6` |
| 08-26 13:15 | **修复**：接近探测区收窄为编辑器自身邻域，而非整条底边 | `c49ed61e` |
| 08-26 15:37 | **修复**：重武装需要 24px 实际位移，鼠标抖动不再触发 | `460a1a70` |
| 08-26 15:50 | **修复**：指针守卫改用内联样式，不再被 CSS 特异性击败 | `ccc1be9d` |

## 根因分析

### 问题 1: 接近行为极性反转——整个编辑器被当作接近揭示的控件

**文件**: `src/components/artifacts/dockGeometry.ts`, `src/pages/Chat.tsx`

**问题**：参考行为中编辑器在静止状态下就应当存在，仅手柄需要响应接近——静止时手柄藏在编辑器后，接近时滑出，点击后编辑器下沉。但实际实现让整个编辑器基于接近（`pointerNearBottom`）进行揭示，指针游离时编辑器完全消失。

```typescript
// 问题代码
export function focusComposerRevealed({ pointerNearBottom, composerFocused, turnLive, userHidden }: FocusRevealInput): boolean {
    if (composerFocused) return true;
    if (userHidden) return pointerNearBottom;
    return pointerNearBottom || turnLive;
}
```

**修复**：将单一函数拆分为两个独立的决策点——`focusComposerRevealed` 只回答"编辑器是否被收起"；`focusHandleRevealed` 单独负责手柄的接近问题。手柄滑动而非淡入。

```typescript
// 修复代码
export function focusComposerRevealed({ pointerNearBottom, composerFocused, userHidden }: FocusRevealInput): boolean {
    if (!userHidden) return true;
    return pointerNearBottom || composerFocused;
}

export function focusHandleRevealed({ pointerNearBottom, composerFocused }: Pick<FocusRevealInput, 'pointerNearBottom' | 'composerFocused'>): boolean {
    return pointerNearBottom || composerFocused;
}
```

---

### 问题 2: 底部间距不足以容纳手柄行程

**文件**: `src/components/artifacts/dockGeometry.ts`, `src/pages/Chat.tsx`

**问题**：浮动编辑器硬编码为距窗口底部 `bottom-4`（16px），而手柄展开需要向下移动 24px，手柄滑出了窗口而非从编辑器后方滑出。底部间距并非装饰——它是手柄需要的空间。间距值被写在两处，彼此漂移。

```typescript
// 问题代码
// Chat.tsx 中: 'pointer-events-none fixed bottom-4 z-[45] ...'
// dockGeometry.ts 中没有任何底部间距常量
```

**修复**：引入 `FOCUS_HANDLE_DROP_PX = 24` 与 `FOCUS_COMPOSER_BOTTOM_PX = FOCUS_HANDLE_DROP_PX + 12`，通过行程推导底部间距，并辅以测试断言。

```typescript
// 修复代码
export const FOCUS_HANDLE_DROP_PX = 24;

export const FOCUS_COMPOSER_BOTTOM_PX = FOCUS_HANDLE_DROP_PX + 12;
```

---

### 问题 3: 收起形态不完整，且收起状态被接近意外撤销

**文件**: `src/components/artifacts/dockGeometry.ts`, `src/pages/Chat.tsx`

**问题**：收起后编辑器变窄却未变窄——全宽条下沉并留下全宽细条，视觉上像"有人半关上的条"而非可以拉起的东西。此外，收起状态通过接近即可解除。但参考行为是：收起后的标签页停靠在窗口底边，接近即解除会使用户刚做的收起操作迅速失效——因为标签页就在底边上，任何经过底边的指针都会撤销它。

```typescript
// 问题代码
// 收起后宽度不变
width: `${focusComposerUp ? focusBox.width : focusBox.width}px`,
// 收起行程只走了编辑器自身高度
transform: `translateX(-50%) translateY(${focusComposerUp ? 0 : focusComposerHiddenOffset(focusComposerHeight)}px)`,
// 接近即可解除收起
if (!userHidden) return true;
return pointerNearBottom || composerFocused;
```

**修复**：收起行程走完编辑器高度**加**浮动间距（`focusComposerTuckTranslate`），使标签页被窗口边缘裁切；收起后宽度收窄至 88px 的标签页形态；收起状态只被真实聚焦（`composerFocused`）解除，不再被接近解除。

```typescript
// 修复代码
export const FOCUS_COMPOSER_TUCKED_WIDTH = 88;

export function focusComposerTuckTranslate(height: number, bottomInset = FOCUS_COMPOSER_BOTTOM_PX, peek = FOCUS_COMPOSER_PEEK_PX): number {
    return bottomInset + focusComposerHiddenOffset(height, peek);
}

export function focusComposerRevealed({ composerFocused, userHidden }: FocusRevealInput): boolean {
    return !userHidden || composerFocused;
}
```

---

### 问题 4: 展开时模型选择器闪烁

**文件**: `src/pages/Chat.tsx`

**问题**：每次点击展开编辑器的同时，模型选择器也会短暂打开。展开操作将 48px 的药丸按钮替换为同一位置上完整工具栏，选择器在静止指针下"到达"并从同一交互的尾部打开，随后 textarea 应得的 `focus()` 又将其关闭。用户每次点击都会看到菜单闪现。核心问题在于：**在静止光标下到达的几何体不是交互**。

**修复**：编辑器在展开后忽略指针，直到指针做出自己的动作——移动或再次点击。通过 `composerPointerArmed` 状态实现指针守卫。

```typescript
// 修复代码
const [composerPointerArmed, setComposerPointerArmed] = useState(true);

onClick={e => {
    // ...
    setFocusComposerCollapsed(false);
    setComposerPointerArmed(false);
    // ...
}}
```

---

### 问题 5: 指针守卫被 CSS 特异性击败——前两轮修复从未生效

**文件**: `src/pages/Chat.tsx`

**问题**：前两轮指针守卫在用户视角下毫无效果。浮动包装器带了 `[&>*]:pointer-events-auto`，编译为子组合器选择器，特异性为 (0,1,1)；而编辑器体（正是该直接子元素）上的 `.pointer-events-none` 特异性仅为 (0,1,0)。守卫每次都输掉。

```typescript
// 问题代码
className={cn(
    artifactFocusMode && (focusComposerCollapsed || focusComposerHidden) && 'hidden',
    artifactFocusMode && !composerPointerArmed && 'pointer-events-none',
    // ...
)}
```

**修复**：改用内联样式——它超越所有类规则，且不会被以后添加到父元素的工具类悄悄击败。

```typescript
// 修复代码
style={artifactFocusMode && !composerPointerArmed ? { pointerEvents: 'none' } : undefined}
className={cn(
    artifactFocusMode && (focusComposerCollapsed || focusComposerHidden) && 'hidden',
    // ...
)}
```

---

### 问题 6: 接近探测区过宽——整个底边都是触发区

**文件**: `electron/main.ts`, `electron/preload.ts`, `electron/tools/iabManager.ts`, `src/hooks/useBottomProximity.ts`, `src/components/artifacts/dockGeometry.ts`

**问题**：探测带横贯整个窗口宽度，指针停留在远离编辑器的远端角落也会把编辑器拉回视野。同时探测区内嵌在 Electron 进程边界的页面脚本中，渲染器无法直接感知页面内指针移动。

```typescript
// 问题代码
const onMove = e => report(window.innerHeight - e.clientY <= state.band);
```

**修复**：探测区改为编辑器自身足迹加两侧各 64px（`FOCUS_REVEAL_SIDE_PAD_PX`），在进程边界两侧同时实现：渲染器检查编辑器的窗口坐标，页面内追踪器检查"居中、这么宽"的自适应视口。关键点是探测区以编辑器**静止宽度**测量——绝不使用药丸宽度，否则探测区会随编辑器上一次行为的变化而伸缩。

```typescript
// 修复代码
export const FOCUS_REVEAL_SIDE_PAD_PX = 64;

export function pointerInRevealZone({
    x, y, viewportHeight, centerX, width,
    band = FOCUS_REVEAL_BAND_PX,
    sidePad = FOCUS_REVEAL_SIDE_PAD_PX,
}: RevealZoneInput): boolean {
    if (viewportHeight - y > band) return false;
    return Math.abs(x - centerX) <= width / 2 + sidePad;
}

// 页面内脚本
const onMove = e => report(
    window.innerHeight - e.clientY <= state.band &&
    Math.abs(e.clientX - window.innerWidth / 2) <= state.zone / 2
);
```

---

### 问题 7: 重武装条件过于敏感——鼠标抖动即可触发

**文件**: `src/pages/artifacts/dockGeometry.ts`, `src/pages/Chat.tsx`

**问题**：第一版重武装逻辑在任何 `pointermove` 上重新武装。但手放在鼠标上在点击完成的瞬间就会产生一两像素的抖动——因此在工具栏尚未到达时编辑器就已被重新武装，闪烁问题原封不动地存活了下来。超时重武装也存在——它是一条在光标仍停在按钮上时复活闪烁的路径。

```typescript
// 问题代码
window.addEventListener('pointermove', arm, { once: true, capture: true });
const timer = window.setTimeout(arm, 400);
```

**修复**：重武装需要 24px 的实际移动距离，或一次明确按下。移除了超时重武装——一个从不移动的指针不需要其控件回来。记录解除武装时的指针坐标，通过欧几里得距离判断是否达到 `COMPOSER_REARM_DISTANCE_PX`。

```typescript
// 修复代码
export const COMPOSER_REARM_DISTANCE_PX = 24;

const disarmOriginRef = useRef<{ x: number; y: number } | null>(null);

const onMove = (e: PointerEvent) => {
    const origin = disarmOriginRef.current;
    if (!origin) return arm();
    if (Math.hypot(e.clientX - origin.x, e.clientY - origin.y) >= COMPOSER_REARM_DISTANCE_PX) arm();
};
window.addEventListener('pointermove', onMove, { capture: true });
window.addEventListener('pointerdown', arm, { once: true, capture: true });
// 无超时重武装
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `e839999b` | 编辑器保持常驻；仅手柄响应接近（极性反转修复） |
| `9646c55c` | 为手柄留下 24px 行程空间；收起后收窄为 88px 标签页 |
| `fc6b44f4` | 收起行程涵盖浮动间距；收起状态不被靠近撤销 |
| `0fe284e6` | 完全收起后彻底离开页面（三级状态）；展开不再误触模型选择器 |
| `c49ed61e` | 探测区从整条底边收窄为编辑器邻域（两侧各 64px） |
| `460a1a70` | 重武装需要 24px 实际位移，杜绝鼠标抖动误触 |
| `ccc1be9d` | 指针守卫改用内联样式，解决 CSS 特异性冲突 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **交互误导** | 中 | 整条底边触发编辑器回归，远处指针无意中拖动编辑器 |
| **视觉闪烁** | 中 | 每次展开都会闪烁模型选择器或工具栏子按钮的 tooltip |
| **控件溢出** | 中 | 手柄展开时滑出窗口边界 |
| **视觉困惑** | 低 | 收起后全宽细条仍像半开的板条 |
| **状态不可信** | 中 | 收起状态被指针靠近意外解除，用户操作被撤销 |
| **无效修复** | 低 | 前两轮指针守卫因 CSS 特异性完全失效，浪费两轮迭代 |

## 经验教训

### 1. 交互决策要分开问不同的问题

编辑器是否常驻与手柄是否响应接近是两个独立的决策，不应使用一个函数回答两个问题。设计交互状态机时，每个状态变量的职责必须单一清晰。

**行动项**：审查交互状态管理中的布尔函数，确保每个函数只回答一个语义问题。

### 2. 几何常量要由行程推导，而非硬编码

底部间距不是装饰性的值——它是手柄行程的空间。当常量写死在两处时，它们注定会漂移。派生值+测试断言是防止几何失控的唯一方式。

**行动项**：审查所有停靠组合器的几何常量，识别"写死两次"的模式，改为派生+测试。

### 3. 当 className 没有效果时，先怀疑权赢规则再怀疑逻辑

前两轮指针守卫的失效并非逻辑错误——逻辑完全正确——而是被自己写的 `[&>*]:pointer-events-auto` 特异性击败。在调试样式问题时，先用开发者工具检查计算结果，再怀疑代码逻辑。

**行动项**：在使用 Tailwind 任意变体（如 `[&>*]`）时注意其特异性，涉及强制覆盖时优先使用内联样式。

### 4. 探测区必须匹配目标控件的位置

接近探测带运行在整条窗口底边的宽度上，但目标是桌面上的一个控件。当探测器比目标大得多时，任何接近都变成了触发。探测器应与目标的实际几何体（静止宽度）绑定。

**行动项**：审查所有接近/悬浮触发机制，确保探测区域与目标控件几何一致。

## 预防措施

### 短期

- [ ] 为 `focusComposerRevealed` 与 `focusHandleRevealed` 添加详尽的单元测试（已部分完成于 `dockGeometry.test.ts`）
- [ ] 手动回归测试：Artifact 专注模式下展开、收起、接近、远离四个场景
- [ ] 审查 Tailwind 任意变体选择器的 CSS 特异性影响

### 长期

- [ ] 在 Electron 主进程与渲染进程之间为停靠行为建立自动化的 E2E 测试
- [ ] 建立 CSS 特异性检查的 ESLint 规则，识别子组合器变体覆盖
- [ ] 为接近探测系统建立统一的几何预测器，单点输出"指针是否在邻域内"

## 相关文档

- `src/components/artifacts/dockGeometry.ts` - 停靠几何常量与函数的唯一来源
- `src/components/artifacts/dockGeometry.test.ts` - 几何行为的单元测试
- `src/pages/Chat.tsx` - 浮动编辑器与手柄的 UI 实现
- `src/hooks/useBottomProximity.ts` - 浏览器侧的接近探测钩子
- `electron/main.ts` - IPC 添加 `zoneWidthPx` 参数
- `electron/preload.ts` - 将 `zoneWidthPx` 参数暴露到渲染进程桥
- `electron/tools/iabManager.ts` - 页面内部接近探测脚本的注入与更新逻辑