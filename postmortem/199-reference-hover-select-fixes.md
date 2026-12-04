# Postmortem: 引用时间线悬停选择问题修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-199 |
| **严重级别** | P2 - 中等 (用户体验问题) |
| **影响范围** | 所有使用引用时间线悬停选择功能的用户 |
| **发生时间** | 2026-08-21 22:47 ~ 2026-08-21 23:30 |
| **持续时间** | 约 43 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

在引用时间线（ConversationTimeline）中，当用户鼠标悬停在某个标记上时，会显示一张对应对话轮次的 Codex 风格预览卡片。用户随后需要将指针移动到卡片右上角的 "+" 选择按钮以执行选择操作。

问题表现为：**指针从标记移向卡片按钮的过程中，卡片会发生轮次切换（跳到上一个/下一个轮次）**。用户报告“每次想移动到加号，它就向上移动了一格”、“鼠标已经在 card 上，往上去加号还是换卡”。在某些情况下，卡片还会在指针经过卡片与轨道交界处时被静默关闭，并在之后以错误的轮次重新出现。

该问题直接影响引用选择操作的可用性：用户需要多次尝试或刻意绕开路径才能成功点击选择按钮，严重降低操作效率。本次事故没有造成数据丢失或安全问题，但属于影响核心交互体验的 P2 级问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-21 22:47 | 修复悬停选择：v4 —— 到达选择按钮不再导致卡片上跳一个位置 | `471f5b7b` |
| 2026-08-21 22:55 | 修复悬停选择：v5 —— 最终解决从卡片上方前往选择按钮的问题 | `88b18f0f` |
| 2026-08-21 23:30 | 修复时间线悬停：v6 —— 用基于静止的驻留检测取代启发式规则栈 | `04dbc495` |

## 根因分析

### 问题 1: 运动启发式规则无法覆盖“陡峭左上”移动路径

**文件**: `src/components/ConversationTimeline.tsx`

**问题**：选择按钮位于卡片右上角，而卡片以悬停标记为中心。用户从标记移动到按钮的路径是**陡峭的左上方向移动**，垂直分量远大于水平分量。此前的 v2 支配性判断（要求 `|mx| ≥ |my|` 且 `mx < 0`）在这种移动中无法续期锁定；v3 的死区（约 9px）也无法拦截 30-60px 的垂直位移。结果指针刚进入轨道，卡片就向上切换了一个轮次。

```typescript
// 问题代码（v4 之前）
if (isHovered && hoveredIndex !== null && idx !== hoveredIndex) {
    const mx = e.nativeEvent.movementX;
    const my = e.nativeEvent.movementY;
    if (mx < 0 && Math.abs(mx) >= Math.abs(my)) {
        retargetLockUntilRef.current = performance.now() + 300;
    }
    if (performance.now() < retargetLockUntilRef.current) return;
    const currentY = hoveredIndex * markerSpacing + 4;
    if (Math.abs(e.clientY - top - 4 - currentY) < markerSpacing * 1.25 + 4) return;
}
```

**修复**：v4 将锁定条件放宽为“任何具有左向分量的移动都续期锁定”，并引入 16px 的垂直预算。对角线移动由于每个事件都带有左向分量，会持续续期，从而使卡片在到达按钮前保持稳定。

```typescript
// 修复代码（v4）
if (isHovered && hoveredIndex !== null && idx !== hoveredIndex) {
    const mx = e.nativeEvent.movementX;
    const my = e.nativeEvent.movementY;
    if (mx < 0) {
        retargetLockUntilRef.current = performance.now() + 350;
        lockVerticalBudgetRef.current = 16;
    }
    if (performance.now() < retargetLockUntilRef.current) {
        lockVerticalBudgetRef.current -= Math.abs(my);
        if (lockVerticalBudgetRef.current > 0) return;
    }
    const currentY = hoveredIndex * markerSpacing + 4;
    if (Math.abs(e.clientY - top - 4 - currentY) < markerSpacing * 1.25 + 4) return;
}
```

### 问题 2: 卡片右缘与轨道左缘物理相邻，溢出事件导致卡片误切换或被静默关闭

**文件**: `src/components/ConversationTimeline.tsx`

**问题**：卡片的右边缘紧贴轨道的左边缘。当指针已经在卡片上，并沿卡片右侧向上移动以到达右上角按钮时，指针会以 1-2px 的右向漂移溢出回轨道。这些溢出事件的移动方向为**向上且轻微向右**，此前的所有左向意图锁定都无法捕获。此外，卡片→轨道的一次跳跃会触发 wrapper 的 DOM `mouseleave` 事件，从而调度一个 140ms 的关闭定时器，而轨道上的移动从未取消该定时器，导致卡片在指针下方被静默关闭。

```typescript
// 问题代码（v5 之前的部分逻辑）
const top = e.currentTarget.getBoundingClientRect().top;
const idx = nearestIndexAt(e.clientY, top);
if (isHovered && hoveredIndex !== null && idx !== hoveredIndex) {
    const mx = e.nativeEvent.movementX;
    const my = e.nativeEvent.movementY;
    if (mx < 0) {
        retargetLockUntilRef.current = performance.now() + 350;
        lockVerticalBudgetRef.current = 16;
    }
    if (performance.now() < retargetLockUntilRef.current) {
        lockVerticalBudgetRef.current -= Math.abs(my);
        if (lockVerticalBudgetRef.current > 0) return;
    }
    const currentY = hoveredIndex * markerSpacing + 4;
    if (Math.abs(e.clientY - top - 4 - currentY) < markerSpacing * 1.25 + 4) return;
}
```

```typescript
// 问题代码：卡片 mouseleave 直接关卡片
onMouseEnter={open}
onMouseLeave={close}
```

**修复**：v5 在卡片打开期间将轨道左侧 14px 区域设为“离开/返回通道”，该区域永远不触发重定位；同时轨道移动事件现在会调用 `open()`，持续取消由卡片→轨道跳跃产生的关闭定时器。卡片离开时还会授予 600ms/40px 的溢出宽限。

```typescript
// 修复代码（v5）
open();
const rect = e.currentTarget.getBoundingClientRect();
const top = rect.top;
const idx = nearestIndexAt(e.clientY, top);
if (isHovered && hoveredIndex !== null && idx !== hoveredIndex) {
    // 离开通道：卡片打开时，轨道左侧 14px 永不重定位
    if (e.clientX - rect.left < 14) return;
    const mx = e.nativeEvent.movementX;
    const my = e.nativeEvent.movementY;
    if (mx < 0) {
        retargetLockUntilRef.current = performance.now() + 350;
        lockVerticalBudgetRef.current = 16;
    }
    if (performance.now() < retargetLockUntilRef.current) {
        lockVerticalBudgetRef.current -= Math.abs(my);
        if (lockVerticalBudgetRef.current > 0) return;
    }
    const currentY = hoveredIndex * markerSpacing + 4;
    if (Math.abs(e.clientY - top - 4 - currentY) < markerSpacing * 1.25 + 4) return;
}
```

```typescript
// 修复代码（v5）：卡片离开时给予溢出宽限
onMouseEnter={open}
onMouseLeave={() => {
    retargetLockUntilRef.current = performance.now() + 600;
    lockVerticalBudgetRef.current = 40;
    close();
}}
```

### 问题 3: 堆叠的运动启发式规则使行为不可预测，需要彻底回归基于时间维度的驻留模型

**文件**: `src/components/ConversationTimeline.tsx`

**问题**：v2–v5 的补丁逐步累积了左向意图锁定、死区、垂直预算、离开通道、溢出宽限等一系列运动启发式规则。每一条规则都是为了修复上一轮报告的特定手势，但整体上使组件行为变得无法预测：轨道的一半区域感觉“死了”，切换卡片的延迟可达数百毫秒。根本原因是：**用瞬态运动矢量（movementX/movementY）来猜测用户意图本身过于脆弱**。用户的操作路径具有几何多样性（陡峭对角线、边界溢出、手部抖动等），任何基于运动特征的规则组合都无法稳定覆盖所有情况。

```typescript
// 问题代码（v6 之前的复杂规则栈）
const top = rect.top;
const idx = nearestIndexAt(e.clientY, top);
if (isHovered && hoveredIndex !== null && idx !== hoveredIndex) {
    if (e.clientX - rect.left < 14) return;
    const mx = e.nativeEvent.movementX;
    const my = e.nativeEvent.movementY;
    if (mx < 0) {
        retargetLockUntilRef.current = performance.now() + 350;
        lockVerticalBudgetRef.current = 16;
    }
    if (performance.now() < retargetLockUntilRef.current) {
        lockVerticalBudgetRef.current -= Math.abs(my);
        if (lockVerticalBudgetRef.current > 0) return;
    }
    const currentY = hoveredIndex * markerSpacing + 4;
    if (Math.abs(e.clientY - top - 4 - currentY) < markerSpacing * 1.25 + 4) return;
}
setHoveredIndex(idx);
```

**修复**：v6 用一个统一的驻留检测机制替换所有启发式规则：**只有当指针在某个标记上静止约 90ms 后，才切换轮次**。每个 `mousemove` 事件都会重置倒计时。移动中的指针永远不会触发重定位，因此所有到达/溢出路径都天然安全；而“停留在标记上”这一自然的“给我看这个”手势只产生几乎不可感知的延迟。同时保留了轨道移动保持卡片打开、14px 离开通道、进入卡片时取消待处理驻留等少量必要逻辑，并删除了所有 v2–v5 的 lock/budget/grace 状态。

```typescript
// 修复代码（v6）：驻留检测
const pendingRetargetRef = useRef<{ idx: number; timer: ReturnType<typeof setTimeout> } | null>(null);
const cancelPendingRetarget = useCallback(() => {
    if (pendingRetargetRef.current) {
        clearTimeout(pendingRetargetRef.current.timer);
        pendingRetargetRef.current = null;
    }
}, []);

const handleTrackMove = useCallback(
    (e: React.MouseEvent<HTMLDivElement>) => {
        open();
        const rect = e.currentTarget.getBoundingClientRect();
        const idx = nearestIndexAt(e.clientY, rect.top);
        if (!isHovered || hoveredIndex === null) {
            cancelPendingRetarget();
            setHoveredIndex(idx);
            return;
        }
        if (idx === hoveredIndex) {
            cancelPendingRetarget();
            return;
        }
        // 轨道左侧 14px 为离开通道：不重定位也不驻留
        if (e.clientX - rect.left < 14) {
            cancelPendingRetarget();
            return;
        }
        // 真正驻留 = 指针静止：每个 move 事件都会重启倒计时
        cancelPendingRetarget();
        pendingRetargetRef.current = {
            idx,
            timer: setTimeout(() => {
                pendingRetargetRef.current = null;
                setHoveredIndex(idx);
            }, 90),
        };
    },
    [nearestIndexAt, isHovered, hoveredIndex, open, cancelPendingRetarget]
);
```

```typescript
// 修复代码（v6）：卡片事件
onMouseEnter={() => {
    cancelPendingRetarget();
    open();
}}
onMouseLeave={close}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `471f5b7b` | fix(references): hover-select travel lock v4 —— 到达选择按钮不再导致卡片上跳一个位置 |
| `88b18f0f` | fix(references): hover-select v5 —— 最终解决从卡片上方前往选择按钮的问题 |
| `04dbc495` | fix(references): timeline hover v6 —— 用基于静止的驻留检测取代启发式规则栈 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **操作效率下降** | 高 | 卡片频繁切换，用户需多次尝试或绕开路径才能点击选择按钮 |
| **视觉困惑** | 中 | 卡片在指针移动过程中跳到其它对话轮次，内容与用户预期不一致 |
| **功能可用性受阻** | 中 | 部分用户可能无法顺利完成引用选择操作 |
| **交互可预测性差** | 中 | v2–v5 期间轨道半区“失灵”，卡片跟随延迟明显 |

## 经验教训

### 1. 避免用瞬态运动矢量猜测指针意图

选择按钮与卡片/标记的位置关系决定了到达路径必然多样：陡峭对角线、卡片边缘溢出、手部微小抖动等。基于 `movementX/movementY` 方向的启发式规则（如 `mx < 0`、`|mx| ≥ |my|`）在几何上无法穷举所有情况，且很难调试。应优先采用**基于时间维度或目标区域的模型**，例如驻留检测或实际命中测试。

**行动项**: 在涉及悬停切换的交互设计中，默认使用“停留 X 毫秒”或目标区域判定，避免使用瞬态运动特征作为主要判断依据。

### 2. 逻辑悬停面与 DOM 事件边界必须显式一致

卡片与轨道是同一个交互表面，但 DOM 的 `mouseleave` 是元素边界驱动的。指针从卡片跳回轨道时会触发 leave 并调度关闭，而轨道端未取消该关闭，导致逻辑悬停被意外中断。对此类相邻组件，必须显式处理跨界事件，或使用 pointer capture / 统一的 hover 状态。

**行动项**: 审查所有相邻悬停组件的事件边界，确保在跨界移动时不会出现“静默关闭”或状态丢失。

### 3. 迭代启发式补丁会快速放大复杂度

v2–v5 的多个补丁各自修复了一个报告案例，但整体规则栈越来越复杂，导致行为不可预测（半条轨道无响应、跟随时延）。当同类交互补丁超过 2-3 个时，应当停下来审视根模型，而不是继续堆叠条件分支。

**行动项**: 为交互逻辑设置复杂度预算；在出现第三个同类修补补丁时，启动根因重构评审。

## 预防措施

### 短期

- [ ] 为 `ConversationTimeline` 添加基于 Playwright 或等价工具的 E2E 测试，模拟真实鼠标路径（斜上方到达、边缘溢出、快速扫描）验证卡片切换行为。
- [ ] 审查代码库中其他基于 `movementX/movementY` 的 UI 意图判断逻辑，评估是否需要改为驻留模型。
- [ ] 在 `ConversationTimeline` 中添加事件日志或指标，跟踪卡片切换延迟与误切换率。

### 长期

- [ ] 建立统一的前端交互模式库，规定悬停选择类场景使用驻留/目标区域模型，并沉淀可复用组件。
- [ ] 引入真实的设备/浏览器鼠标轨迹回放测试，覆盖更多手部路径多样性和屏幕尺寸。
- [ ] 在代码评审中增加“启发式复杂度”检查项，阻止临时补丁无限叠加。

## 相关文档

- `src/components/ConversationTimeline.tsx` - 引用时间线悬停选择组件，所有 3 个修复 commit 均修改此文件。