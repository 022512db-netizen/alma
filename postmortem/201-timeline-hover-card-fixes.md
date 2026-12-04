# Postmortem: 时间线悬停卡片修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-201 |
| **严重级别** | P3 - 一般（用户体验与交互性能缺陷） |
| **影响范围** | 所有使用 `ConversationTimeline` 悬停预览卡片功能的用户 |
| **发生时间** | 2026-08-22 18:23 ~ 2026-08-22 18:57 |
| **持续时间** | 约 34 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

用户在会话时间线（ConversationTimeline）中扫描消息标记时，悬停预览卡片出现多种体验问题：

1. **卡片跟不上指针**：扫描时间线轨道时，卡片只有在指针完全静止约 90ms 后才切换，垂直或向右移动时不会即时更新，整体感觉明显滞后。
2. **首次打开错位跳变**：鼠标首次进入轨道时，卡片先打开在滚动位置对应的消息上，随后在第一次 `mousemove` 时才跳到指针实际悬停的消息，造成“先出现、再跳一下”的卡顿感。
3. **打开瞬间内容闪烁**：卡片每次打开时都会通过 `twemoji.parse` 将原生 emoji 文本替换为远程 CDN 加载的 `<img>` 标签，异步图片加载和二次布局让刚打开的卡片发生可见的“换字”和抖动，离线环境下表现更差。
4. **`+` 按钮越出卡片边缘**：移除 `backdrop-blur-md` 后，绝对定位的 `+` 按钮定位参考系发生改变，按钮突出卡片边缘约 8px。
5. **底部卡片悬空后跳变**：卡片高度未知时使用 0 作为钳制基准，导致靠近轨道底部时卡片先悬在轨道下方，一帧后真实高度到达时突然上跳。

该问题属于交互体验缺陷，未造成数据损失或安全事故，但显著降低了时间线的流畅度和操作可信度。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-22 18:23 | perf(timeline): 卡片打开时正确定位并移除 blur 合成开销 | `41f72ed8` |
| 2026-08-22 18:49 | fix(timeline): `+` 按钮回到卡片内部；移除 CDN twemoji 加载抖动 | `913c0cfb` |
| 2026-08-22 18:57 | fix(timeline): 卡片跟随指针，驻留逻辑仅保护横向抓取动作 | `430bc40d` |

## 根因分析

### 问题 1：`onMouseEnter` 未同步指针位置，导致首帧渲染在错误的标记上

**文件**: `src/components/ConversationTimeline.tsx`

**问题**：悬停轨道上的 `onMouseEnter` 仅调用 `open`，只将卡片打开，但没有根据指针当前坐标计算最近标记。卡片首次渲染时使用滚动位置对应的消息，直到第一次 `mousemove` 才跳转到正确的悬停消息。

```typescript
// 问题代码
<div
    className="relative w-8 cursor-pointer"
    style={{ height: `${totalMarkersHeight + 8}px` }}
    onMouseEnter={open}
    onMouseLeave={close}
    onMouseMove={handleTrackMove}
    onClick={handleTrackClick}
>
```

**修复**：将进入事件复用移动事件处理函数 `handleTrackMove`，确保首次事件就根据指针位置正确定位卡片。

```typescript
// 修复代码
<div
    className="relative w-8 cursor-pointer"
    style={{ height: `${totalMarkersHeight + 8}px` }}
    onMouseEnter={handleTrackMove}
    onMouseLeave={close}
    onMouseMove={handleTrackMove}
    onClick={handleTrackClick}
>
```

### 问题 2：不透明卡片上使用 `backdrop-blur-md` 产生无收益的首帧合成成本

**文件**: `src/components/ConversationTimeline.tsx`

**问题**：卡片背景 `bg-popover` 本身不透明，背后内容完全不可见，但 `backdrop-blur-md` 仍强制第一帧对 320px 卡片后方的所有内容进行模糊合成，导致卡片打开时出现可见延迟，而视觉效果没有提升。

```typescript
// 问题代码
className="w-80 cursor-pointer overflow-hidden rounded-2xl border border-border/70 bg-popover/95 p-3.5 text-left shadow-xl backdrop-blur-md"
```

**修复**：移除 `backdrop-blur-md`，并将半透明 `bg-popover/95` 改为不透明 `bg-popover`，卡片在一个干净帧内完成渲染。

```typescript
// 修复代码
className="w-80 cursor-pointer overflow-hidden rounded-2xl border border-border/70 bg-popover p-3.5 text-left shadow-xl"
```

### 问题 3：移除 `backdrop-filter` 破坏了 `+` 按钮的绝对定位参考系

**文件**: `src/components/ConversationTimeline.tsx`

**问题**：`backdrop-filter` 属性会创建一个包含块（containing block），此前它隐式地将绝对定位的 `+` 按钮锚定在卡片内部。移除 blur 后，`+` 按钮重新相对于带 padding 的外层容器定位，导致按钮突出卡片边缘约 8px。

```typescript
// 问题代码
className="w-80 cursor-pointer overflow-hidden rounded-2xl border border-border/70 bg-popover p-3.5 text-left shadow-xl"
```

**修复**：在卡片上显式添加 `relative`，为绝对定位的 `+` 按钮恢复正确的定位参考系。

```typescript
// 修复代码
className="relative w-80 cursor-pointer overflow-hidden rounded-2xl border border-border/70 bg-popover p-3.5 text-left shadow-xl"
```

### 问题 4：每次打开都通过 twemoji CDN 替换 emoji，导致二次布局与网络抖动

**文件**: `src/components/ConversationTimeline.tsx`

**问题**：卡片每次打开或其内容变化时，`twemoji.parse` 都会将卡内的原生 emoji 文本替换为远程 `twemoji` CDN 的 `<img>` 标签。异步图片加载和第二次布局让刚打开的卡片出现明显的“先显示、再翻腾”的视觉抖动；离线时降级表现更差。

```typescript
// 问题代码
import twemoji from 'twemoji';

const TWEMOJI_OPTIONS = {
    className: 'twemoji',
    folder: 'svg' as const,
    ext: '.svg',
};

useEffect(() => {
    if (isHovered && cardRef.current) {
        twemoji.parse(cardRef.current, TWEMOJI_OPTIONS);
        const h = cardRef.current.getBoundingClientRect().height;
        if (h > 0) setCardHeight(h);
    }
}, [isHovered, ...]);
```

**修复**：移除 `twemoji.parse` 调用，卡片直接渲染原生 emoji，实现一个干净帧的渲染，并且零网络请求。

```typescript
// 修复代码
useEffect(() => {
    if (isHovered && cardRef.current) {
        const h = cardRef.current.getBoundingClientRect().height;
        if (h > 0) setCardHeight(h);
    }
}, [isHovered, ...]);
```

### 问题 5：方向无关的驻留计时导致卡片追踪明显延迟

**文件**: `src/components/ConversationTimeline.tsx`

**问题**：旧的驻留逻辑要求每次目标切换都必须静止约 90ms，即使是指针沿轨道垂直或向右扫描时也是如此。这样卡片在连续扫描时只有停顿时才追上指针，交互感觉严重滞后。同时，底部卡片首次打开时使用 `cardHeight = 0` 进行钳制，导致卡片先悬在轨道下方，待真实高度测量返回后再跳上去。

```typescript
// 问题代码
// 每次 move 都取消并重建 90ms 计时器，移动中的指针永远无法即时切换
cancelPendingRetarget();
pendingRetargetRef.current = {
    idx,
    timer: setTimeout(() => {
        pendingRetargetRef.current = null;
        setHoveredIndex(idx);
    }, 90),
};

// 高度未知时使用原始值，不进行钳制
const activeY = cardHeight > 0 ? Math.min(rawActiveY, trackHeight - cardHeight / 2) : rawActiveY;
```

**修复**：将驻留改为方向感知：只有向左的明显移动（`movementX <= -2`）才启用 90ms 静止驻留，以保护用户“伸手去点卡片上的 `+` 按钮”的动作；垂直或向右移动则即时切换卡片。同时在首次测量前使用保守高度估算值 96px 进行底部钳制，避免卡片悬空后跳变。

```typescript
// 修复代码
cancelPendingRetarget();
if (e.movementX <= -2) {
    pendingRetargetRef.current = {
        idx,
        timer: setTimeout(() => {
            pendingRetargetRef.current = null;
            setHoveredIndex(idx);
        }, 90),
    };
} else {
    setHoveredIndex(idx);
}

// 高度未知时使用保守估算值进行钳制
const clampHeight = cardHeight > 0 ? cardHeight : 96;
const activeY = Math.min(rawActiveY, trackHeight - clampHeight / 2);
```

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 初始时间线悬停卡片实现 | 交互逻辑未区分扫描手势与抓取手势；首帧定位状态未与指针同步；使用高成本模糊和远程图片 |
| `41f72ed8`（短暂回归源） | 移除 `backdrop-blur-md` 时未识别其作为绝对定位包含块的作用，导致 `+` 按钮短暂越界，随后由 `913c0cfb` 修复 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `41f72ed8` | perf(timeline): 卡片打开时正确定位并移除 blur 合成开销 |
| `913c0cfb` | fix(timeline): `+` 按钮回到卡片内部；移除 CDN twemoji 加载抖动 |
| `430bc40d` | fix(timeline): 卡片跟随指针，驻留逻辑仅保护横向抓取动作 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **交互延迟** | 中 | 扫描时间线时卡片需要指针静止约 90ms 才切换 |
| **首帧错位/跳变** | 中 | 首次悬停时卡片先出现在错误位置，随后跳到准确位置 |
| **视觉闪烁/内容抖动** | 中 | 每次打开通过 CDN 加载 twemoji 图片，引发异步布局和“换字” |
| **布局错位** | 中 | `+` 按钮突出卡片边缘约 8px，可点击区域异常 |
| **性能开销** | 低 | 不透明卡片上使用 `backdrop-blur` 造成无收益的合成成本 |

## 经验教训

### 1. 悬停交互需要区分不同手势意图

统一的 90ms 驻留逻辑虽然保护了“伸手点击 `+` 按钮”的动作，但也让普通的垂直扫描变得滞后。手势设计应考虑方向、速度和目标区域。

**行动项**：将时间线悬停交互抽象为可测的状态机，覆盖进入、移动、离开、方向判定、驻留计时等状态，并编写单元测试。

### 2. CSS 属性可能产生隐含的布局副作用

`backdrop-filter` 会创建包含块，移除它会重新锚定内部的绝对定位元素。视觉优化可能意外破坏布局。

**行动项**：在移除 `backdrop-filter`、`transform`、`filter`、`perspective`、`contain` 等会创建包含块的属性时，检查所有绝对/固定定位子元素的定位参考系，并增加回归测试。

### 3. 瞬态 UI 中的远程资源加载是首帧杀手

`twemoji.parse` 在卡片每次打开时发起远程图片加载，造成二次布局和视觉抖动，离线时表现更差。瞬态预览应优先使用原生渲染，保持零网络请求。

**行动项**：审查所有瞬态 UI（hover card、tooltip、popover）中的远程资源加载，确保首帧不依赖网络。

### 4. 首帧状态必须与触发事件的输入位置同步

`onMouseEnter` 只打开卡片而不更新悬停索引，导致首帧使用过期状态渲染。进入事件应复用移动事件处理逻辑，避免首帧错位。

**行动项**：对所有基于指针位置的 UI 组件建立检查清单，确保 `mouseenter`、`focus`、`touchstart` 等入口事件与内部位置状态同步初始化。

## 预防措施

### 短期

- [ ] 为 `ConversationTimeline` 添加基于 CDP 或 Playwright 的鼠标轨迹回归测试，覆盖垂直扫描、向左抓取、边缘悬停等场景
- [ ] 审查并删除瞬态 UI 中不必要的远程资源加载（如 twemoji CDN）
- [ ] 在移除 CSS 属性（`backdrop-filter`、`transform`、`filter`、`contain`）时，运行绝对定位子元素布局检查
- [ ] 为卡片首帧定位增加视觉快照测试，防止“先跳变后定位”类回归

### 长期

- [ ] 将时间线悬停交互抽象为可复用的 hook/状态机，并建立完整的单元测试与视觉回归测试
- [ ] 建立 CSS 副作用清单和组件样式变更检查表，在代码审查阶段识别高风险样式变更
- [ ] 在 CI 中集成瞬态 UI 性能预算与视觉回归，防止 `backdrop-blur` 等无收益合成成本回归
- [ ] 评估并移除 app 全局的 twemoji CDN 依赖，尽量使用原生 emoji 渲染

## 相关文档

- `src/components/ConversationTimeline.tsx` - 时间线悬停卡片组件，本次所有修复的主要文件