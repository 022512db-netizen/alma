# Postmortem: 聊天消息列表滚动抖动修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-145 |
| **严重级别** | P1 - 严重 (核心交互体验问题) |
| **影响范围** | 所有使用聊天消息列表的用户，尤其在长线程滚动或 AI 流式生成时 |
| **发生时间** | 2026-07-09 |
| **持续时间** | 约 1 小时（两阶段修复在 1 小时内完成） |
| **修复 Commits** | 2 个 |

## 事故描述

在聊天消息列表（`VirtualizedMessageList`）中，用户滚动浏览长线程时遇到两种严重的视觉/交互缺陷：

1. **滚动抖动**：向上滚动时列表出现周期性小幅跳回或停滞，视觉上表现为“一卡一卡”的不平滑滚动。同时在 AI 流式生成期间，自动跟随底部的行为也伴随抖动，用户难以稳定阅读正在生成的内容。

2. **“滚动到底部”按钮闪烁/卡死**：该按钮频繁地在显示与隐藏之间快速切换（闪烁），有时完全无响应。用户无法可靠地一键返回底部，严重破坏了操作确定性。

这两个问题根源于同一个架构缺陷：**手写的 1270 行虚拟化底部跟随状态机依赖于一个高噪声信号**（虚拟列表的 `scrollSize`），当虚拟列表逐步挂载并修正卡片高度时，该信号剧烈波动，导致所有基于它的 UI 输出随之抖颤。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-09 19:41 | **重构虚拟化列表**：移除手写状态机，接入 `react-virtuoso`，消除抖动和按钮闪烁的根源 | `ad05f994` |
| 2026-07-09 20:27 | **平滑覆盖滚动条**：对自定义滚动条滑块应用低通滤波，吸收虚拟列表高度测量带来的残余位置跳变 | `fd7a4caa` |

## 根因分析

### 问题 1: 手写底部跟随状态机依赖不可靠信号，导致自动跟随抖动与按钮闪烁

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：
原有的虚拟化滚动基于 `virtua` 库，并围绕“是否在底部”这一核心状态实现了复杂的弹簧阻尼自动跟随逻辑。该状态由一系列经验阈值、时间窗口守卫构成，总代码量约 1270 行。然而，**判断“是否在底部”的输入信号**（虚拟列表的 `scrollSize`）在组件挂载、卡片高度修正过程中会发生剧烈波动（实测可达 3 倍初始估算值），导致 `isAtBottom` 在 `true` / `false` 之间高频振荡。这个振荡直接驱动了：

- **自动跟随循环**：频繁触发 `scrollToBottom`，即使在用户手动滚动离开底部时也可能被错误拉回，产生抖动。
- **“滚动到底部”按钮**：由于以同一波动信号作为显示/隐藏判断依据，按钮反复切换可见状态（闪烁），并在某些时刻因状态机陷入卡死状态而无法响应点击。

**问题代码模式**：

```typescript
// 原有实现中大量使用魔术阈值，极易受 scrollSize 变化影响
const AT_BOTTOM_ENTER_THRESHOLD = 100;
const AT_BOTTOM_LEAVE_THRESHOLD = 200;
const AUTO_FOLLOW_SCROLL_GUARD_MS = 250;
const USER_SCROLL_INPUT_GUARD_MS = 500;
const USER_SCROLL_PAUSE_MS = 1200;
// ... 数十个常量

// AutoScroll 组件依赖多个抖动信号触发效果
<AutoScroll
    atBottom={atBottom}
    isAtBottomRef={isAtBottomRef}
    isScrolling={isScrolling}
    isGenerating={isGenerating}
    scrollToBottom={scrollToBottom}
    messagesLength={messagesLength}
    lastMessageContentLength={lastMessageContentLength}
/>
```

更具体地，状态机通过 `scrollSize`、`scrollTop` 等计算 `isAtBottom`，而虚拟化列表由于动态测量高度，这些值会在渲染帧之间出现不符合用户操作规律的突变，导致连锁反应。

**修复**：
完全移除手写的虚拟化与底部跟随逻辑，引入成熟稳定的 `react-virtuoso` 库。该库内置：

- `followOutput` — 在流式生成期间立即跟随底部（`'auto'` 模式），避免动画迟滞导致脱离底部。
- `atBottomStateChange` — 通过内部去抖和 resize 驱动重新测量，提供可靠的“在底部”信号，直接喂给业务层（如 `Chat.tsx`）控制按钮显示，消除噪声引发的闪烁。
- 原生虚拟化与尺寸测量机制，彻底解决由高度修正引起的 `scrollSize` 抖动。

**修复代码结构**：

```typescript
// 使用 Virtuoso 替代手写列表
import { Virtuoso, type VirtuosoHandle } from 'react-virtuoso';

const virtuosoRef = useRef<VirtuosoHandle>(null);

// 纯容器组件，所有滚动行为由 Virtuoso 托管
<Virtuoso
    ref={virtuosoRef}
    followOutput={'auto'}       // 流式生成时即时跟随
    atBottomStateChange={(atBottom) => {
        // 微任务通知外部，避免 setState-during-render
        queueMicrotask(() => setIsAtBottom(atBottom));
    }}
    // ... 其他标准化配置
/>
```

原有的 `AutoScroll` 子组件、弹簧阻尼循环、数十个时间窗口守卫全部被删除，共计移除约 1270 行脆弱代码。

---

### 问题 2: 覆盖滚动条滑块在向上滚动时抖动，甚至反向移动

**文件**: `src/components/VirtualizedMessageList.tsx`, `src/index.css`

**问题**：
自定义覆盖滚动条直接在 `scroll` 事件中读取 `scrollTop`、`scrollSize` 等原始值来计算滑块位置（`transform: translateY`）和高度。当虚拟列表重新测量卡片高度时，`scrollHeight` 会在极短时间内膨胀（实测约 3 倍初始值），导致浏览器异步调整 `scrollTop` 以保持当前视觉位置。这一瞬间的变化使得滑块的**目标位置出现突变**，进而产生滑块“跳动”乃至在持续向上滚动手势中**偶尔反向移动**的现象。

**问题代码**：

```typescript
const updateScrollbarGeometry = useCallback(() => {
    const scroller = scrollerElRef.current;
    const track = scrollbarTrackRef.current;
    const thumb = scrollbarThumbRef.current;
    // ...
    const thumbHeight = Math.min(trackHeight, Math.max(MIN_THUMB_PX,
        (viewportSize / scrollSize) * trackHeight));
    const maxTop = trackHeight - thumbHeight;
    const progress = Math.min(1, Math.max(0,
        scroller.scrollTop / (scrollSize - viewportSize)));
    // 原始值直接作用到 DOM，每个 scroll 事件触发一次，无任何平滑处理
    thumb.style.height = `${thumbHeight}px`;
    thumb.style.transform = `translateY(${progress * maxTop}px)`;
}, []);
```

**修复**：
为滑块的 `top` 和 `height` 引入**指数平滑低通滤波器**（系数 0.28），使其逐步趋向目标值，从而吸收虚拟列表带来的高频噪声。并增加特殊捕捉逻辑：
- 用户**拖拽滑块**或**滚动停止 90ms 后**，直接将平滑值捕捉到最终位置，避免在静态时留下残余偏移。
- 首个帧初始化为目标值，防止冷启动时的动画延迟。

**修复代码**：

```typescript
// 低通平滑状态
const scrollbarSmoothTopRef = useRef(0);
const scrollbarSmoothHeightRef = useRef(0);
const scrollbarSmoothInitRef = useRef(false);
const scrollbarSettleTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

const updateScrollbarGeometry = useCallback((snap = false) => {
    // ... 原有尺寸计算
    const targetHeight = Math.min(trackHeight, Math.max(MIN_THUMB_PX,
        (viewportSize / scrollSize) * trackHeight));
    const maxTop = trackHeight - targetHeight;
    const progress = Math.min(1, Math.max(0,
        scroller.scrollTop / (scrollSize - viewportSize)));
    const targetTop = progress * maxTop;

    // 拖拽、首个帧、或要求捕捉时，直接设为目标值
    const immediate = snap || !!scrollbarDragRef.current || !scrollbarSmoothInitRef.current;
    if (immediate) {
        scrollbarSmoothTopRef.current = targetTop;
        scrollbarSmoothHeightRef.current = targetHeight;
        scrollbarSmoothInitRef.current = true;
    } else {
        const A = 0.28;
        scrollbarSmoothTopRef.current += (targetTop - scrollbarSmoothTopRef.current) * A;
        scrollbarSmoothHeightRef.current += (targetHeight - scrollbarSmoothHeightRef.current) * A;
    }

    thumb.style.height = `${scrollbarSmoothHeightRef.current}px`;
    thumb.style.transform = `translateY(${scrollbarSmoothTopRef.current}px)`;
}, []);

// 在 scroll 事件结束 90ms 后捕捉到精确位置
const onNativeScroll = () => {
    updateScrollbarGeometry();
    showScrollbar();
    if (scrollbarSettleTimerRef.current) clearTimeout(scrollbarSettleTimerRef.current);
    scrollbarSettleTimerRef.current = setTimeout(() => updateScrollbarGeometry(true), 90);
    // ...
};
```

实测效果：在快速向上滚动（60fps）测量中，异常反向帧从高频降低至 39 帧中仅 1 帧（最大偏差 9.5px），滑块现在单调平滑向上滑动。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `ad05f994` | 重构虚拟化列表，用 `react-virtuoso` 替代手写状态机以解决滚动抖动与按钮闪烁 |
| `fd7a4caa` | 对覆盖滚动条滑块应用低通滤波，消除因虚拟列表高度修正导致的滑块跳变 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **核心交互劣化** | 严重 | 滚动过程不平滑，抖动导致用户无法精确定位消息，阅读体验严重下降 |
| **功能可用性下降** | 严重 | “滚动到底部”按钮闪烁或卡死，用户无法可靠一键返回最新内容 |
| **视觉干扰** | 中 | 覆盖滚动条滑块跳动，与用户手势预期冲突，造成困惑 |
| **自动化行为错误** | 中 | 流式生成时自动跟随底部不稳定性，偶尔被错误拉回或脱离 |

## 经验教训

### 1. 不应从高噪声虚拟化信号中直接派生 UI 决策状态

虚拟列表的 `scrollSize`、`scrollTop` 等值在组件生命周期中会经历巨大的非用户驱动变化（如卡片高度测量修正）。直接将其作为“是否在底部”的连续判断源，等同于在动荡的地基上建造房屋。应使用成熟库内置的去抖、校准和 resize-driven 测量机制，或者将原始信号经过足够宽容的低通/去抖处理后再用于 UI 决策。

**行动项**: 审查项目中所有依赖虚拟化内部指标的业务逻辑，确认其对抗测量噪声的能力。

### 2. 避免手写复杂状态机，优先采用社区维护完善的解决方案

原有的 1270 行代码在试图解决一个已经被 `react-virtuoso` 等成熟库优雅处理的问题。这种重复造轮子不仅消耗开发资源，更埋下了难以调试的细微缺陷（阈值敏感、竞态条件）。对于虚拟化、动画等基础能力，应优先考虑经过大规模实战检验的库。

**行动项**: 建立前端技术选型规范，将虚拟化列表、平滑滚动等列入“必须使用推荐库”的清单，禁止非必要的手工实现。

### 3. 对直接操纵 DOM 的动画属性引入平滑滤波，屏蔽底层硬件级跳变

覆盖滚动条的位置和尺寸直接读取自原始滚动参数，当这些参数因布局重算而突变时，没有滤波会忠实地还原突变，导致用户感知到抖动。指数平滑是一种低成本、高收益的防御手段，尤其适用于动画和指示器类组件。

**行动项**: 为所有与滚动、布局相关的自定义指示器（如进度条、scrollbar）引入可配置的平滑层，并增加“滚动停止后捕捉到位”的逻辑以避免残余偏移。

## 预防措施

### 短期

- [ ] 为长线程滚动场景增加 E2E 测试与视觉回归测试，覆盖快速滚动、流式生成时自动跟随、按钮显示/隐藏等核心路径。
- [ ] 审查 `VirtualizedMessageList` 剩余的低通滤波逻辑，确认其恢复行为（90ms 捕捉）不会在极端情况下引入累积误差。
- [ ] 在文档中记录 `react-virtuoso` 的关键配置（`followOutput='auto'`、`atBottomStateChange` 用法），作为团队知识沉淀。

### 长期

- [ ] 将 `react-virtuoso` 的升级与项目构建流程结合，跟踪其未来版本的 bug 修复与性能改进。
- [ ] 对其他仍使用 `virtua` 等旧虚拟化方案的部分（如果存在）进行迁移评估，统一技术栈。
- [ ] 建立前端性能/交互质量监控面板，采集滚动帧率、按钮响应延迟等指标，提前发现劣化趋势。

## 相关文档

- `src/components/VirtualizedMessageList.tsx` — 虚拟化消息列表核心组件，本次重构的主战场
- `src/index.css` — 覆盖滚动条样式，增加了关于平滑处理的注释
- `package.json` — 依赖变更，引入 `react-virtuoso` v4.18.10
- `pnpm-lock.yaml` — 锁文件同步更新