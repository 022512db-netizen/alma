# Postmortem: 聊天流式渲染与滚动状态同步问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-116 |
| **严重级别** | P1 - 高优先级（核心聊天体验严重受损） |
| **影响范围** | 所有使用聊天流式输出、自动滚动、工具卡片展示的用户；尤其是使用 reasoning 模型、长文本流式响应、移动端触控交互、键盘导航交互的用户 |
| **发生时间** | 2026-04-25 03:49 ~ 2026-04-25 04:08 |
| **持续时间** | 约 19 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故源于**流式文本平滑渲染（smooth streaming）状态**与**消息列表自动滚动（auto-scroll）状态**之间的同步设计不一致。系统原本为了提升流式输出观感，引入了基于字符速率（CPS）的平滑输出机制，使文本在接收后以受控速度逐步显示。然而，当上游模型实际上已经结束本轮输出、并立即产生工具卡片（tool card）或其他后续 UI 元素时，前端仍继续以较慢速度“补刷”剩余文本字符，导致自动滚动逻辑仍然跟随旧的平滑文本进度而不是实际内容终态。

用户侧表现为：

1. **工具卡片出现延迟**：模型已完成文本并开始调用工具，但工具卡片长时间停留在可视区域下方，用户无法及时看到。
2. **视口被错误“锁定”在文本补刷尾部**：AutoScroll 仍以 smoother 的 `displayedPoint` / `phase=flushing` 为依据，持续滚动已结束的文本尾部，而不是让视图自然暴露新的工具区域。
3. **移动端点击误触发取消自动跟随**：用户只是点击消息中的按钮/链接，`touchstart` 就被当成“用户接管滚动”的意图，导致自动滚动提前失效。
4. **键盘交互误伤自动滚动**：当焦点在消息内子元素（如 Copy 按钮、输入框）上时，`ArrowUp/PageUp/Home` 等键盘事件冒泡到滚动容器，被错误解释为滚动意图，自动跟随被关闭。
5. **无效的刷新链路持续存在**：在第一轮修复后，AutoScroll 仍订阅 `streamDebugStore` 里的 flushing 状态，产生额外的 10Hz 重渲染和冗余的 `scrollToBottom` 调用，放大了系统复杂度并增加维护成本。

这是一个**用户体验和交互正确性问题**，虽然不涉及数据安全，但直接影响聊天流式阅读、工具调用感知、滚动控制稳定性，属于高优先级前端交互事故。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-04-25 03:49 | 修复流式结束后仍缓慢补刷，导致工具卡片不能及时进入视口的问题 | `8d666359` |
| 2026-04-25 04:08 | 修复触控/键盘滚动意图误判，并清理失效的 flush 依赖链路 | `52a09603` |

## 根因分析

### 核心问题：流式渲染“结束态”与滚动系统“感知态”不一致

系统采用 `useSmoothStreamContent` 对流式文本进行节流显示，其本意是只在**上游仍在 streaming 时**平滑释放字符，避免 UI 卡顿。然而原有实现把这种“平滑输出”延续到了**streaming 已结束之后**，形成一个长尾 flush 阶段。与此同时，`VirtualizedMessageList` 的 AutoScroll 将这个 flush 视为仍需持续跟随的活动状态，导致视口继续贴着文本尾部移动，而不是释放到最终内容布局。

换言之，**内容生产已经结束，但展示层和滚动层还认为系统处于“未完成状态”**。这类状态机错位是事故的根本原因。

---

### 问题 1：流式结束后仍进入慢速 flush，导致工具卡片渲染可见性延迟

**文件**: `src/hooks/useSmoothStreamContent.ts`

**问题**：  
原逻辑在 `streaming=false` 后，如果目标文本长度大于当前已显示长度，不会立即同步完整文本，而是继续调用 `startLoop()` 进入补刷过程：

```typescript
// 问题代码
useEffect(() => {
    if (!streaming && targetCountRef.current > displayedCountRef.current) {
        startLoop();
    }
}, [streaming, startLoop]);
```

这意味着：
- 上游模型已经完成本轮响应；
- 文本后续字符却仍按 20~50 CPS 的速度缓慢显示；
- 如果文本之后紧跟工具卡片，用户会先看到“慢慢补字”，而工具卡片被压在 fold below；
- AutoScroll 继续以这个“尾部补刷”作为滚动目标，阻止视口及时到达工具区域。

对于 reasoning 模型，这个问题尤其明显：模型可能在思考阶段长时间无输出，随后短时间 burst 一段文本。原来的“按到达速率补刷”会把这段尾部文本拖得很长，造成十秒以上的感知延迟。

**修复**：  
在 `streaming` 结束时，不再调用 `startLoop()`，而是立即通过 `syncImmediate()` 同步最终文本状态，并同时发布一个 `phase='idle'` 的调试快照，确保外部订阅者不再误以为系统仍在 flushing：

```typescript
// 修复代码
setDebugInfo(prev => ({
    ...prev,
    targetText: text,
    displayedText: text,
    displayedPoint: chars.length,
    totalChars: chars.length,
    bufferChars: 0,
    currentCps: 0,
    phase: 'idle',
}));
```

```typescript
// 修复代码
useEffect(() => {
    if (!streaming && targetCountRef.current > displayedCountRef.current) {
        syncImmediate(targetRef.current);
    }
}, [streaming, syncImmediate]);
```

该修复将“平滑输出”的职责严格限制在**streaming 期间**，在 turn 结束后立即显示最终文本，使后续工具卡片可以及时进入可视区域。

---

### 问题 2：调试状态未在循环停止时回到 idle，导致 AutoScroll 错误保持 flushing 认知

**文件**: `src/hooks/useSmoothStreamContent.ts`

**问题**：  
在循环停止前，如果最后一次 `streamDebugStore` 发布的状态仍为 `flushing`，而停止后没有新的 tick 继续发布状态，那么外部订阅者会永久停留在最后一帧的旧值，误判当前仍在“刷尾巴”。

从提交说明可以看出，AutoScroll 依赖 `streamDebugStore.phase` 读取 `isFlushing`。因此只要 smoother 没有明确把状态置回 `idle`，滚动逻辑就可能卡在错误分支中。

**修复**：  
在 `syncImmediate()` 中显式发布“终态快照”，包括：
- `displayedText = targetText`
- `displayedPoint = totalChars`
- `bufferChars = 0`
- `currentCps = 0`
- `phase = 'idle'`

```typescript
// 修复代码
setDebugInfo(prev => ({
    ...prev,
    targetText: text,
    displayedText: text,
    displayedPoint: chars.length,
    totalChars: chars.length,
    bufferChars: 0,
    currentCps: 0,
    phase: 'idle',
}));
```

这样即使 RAF 循环停止，外部订阅也能拿到正确的静止状态，避免滚动系统停留在一个不存在的 flushing 世界观中。

---

### 问题 3：AutoScroll 订阅平滑渲染调试状态，形成过度耦合和无效重渲染

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：  
AutoScroll 组件原本订阅 `useStreamDebugInfo()`，从中派生 `isFlushing` 与 `smoothDisplayedPoint`，并将其纳入内容变化和恢复滚动的判定条件：

```typescript
// 问题代码
import { useStreamDebugInfo } from '@/lib/streamDebugStore';
```

```typescript
// 问题代码
const streamDebug = useStreamDebugInfo();
const isFlushing = streamDebug.phase === 'flushing';
const smoothDisplayedPoint = streamDebug.displayedPoint;
```

```typescript
// 问题代码
useEffect(() => {
    if (isAtBottomRef.current && (isGenerating || isFlushing) && !isScrolling) {
        logScrollEvent(
            `Content changed (msgs=${messagesLength}, contentLen=${lastMessageContentLength}, smooth=${smoothDisplayedPoint})`,
            'auto-content'
        );
        scrollToBottom();
    }
}, [scrollToBottom, messagesLength, lastMessageContentLength, smoothDisplayedPoint, isGenerating, isFlushing, isScrolling, isAtBottomRef]);
```

```typescript
// 问题代码
useEffect(() => {
    const wasAtBottom = prevAtBottomRef.current;
    prevAtBottomRef.current = atBottom;

    if (atBottom && !wasAtBottom && (isGenerating || isFlushing)) {
        logScrollEvent('User scrolled back to bottom during generation — resuming auto-scroll', 'auto-resume');
        scrollToBottom();
    }
}, [atBottom, isGenerating, isFlushing, scrollToBottom]);
```

这段设计的问题在于：
1. **AutoScroll 与 smoother 调试状态耦合过深**；
2. flushing 是为旧问题引入的过渡状态，在 `8d666359` 后已经不再是必要概念；
3. 订阅调试状态意味着 AutoScroll 会被 10Hz 调试更新频繁驱动重渲染；
4. 即使 60Hz RAF 已能处理 scroll size 增长，这条链路仍在发起额外的 `scrollToBottom`，属于冗余逻辑。

**修复**：  
删除 `useStreamDebugInfo` 订阅，去掉 `isFlushing` / `smoothDisplayedPoint`，AutoScroll 只在真正的 `isGenerating` 阶段工作：

```typescript
// 修复代码
useEffect(() => {
    if (isAtBottomRef.current && isGenerating && !isScrolling) {
        logScrollEvent(`Content changed (msgs=${messagesLength}, contentLen=${lastMessageContentLength})`, 'auto-content');
        scrollToBottom();
    }
}, [scrollToBottom, messagesLength, lastMessageContentLength, isGenerating, isScrolling, isAtBottomRef]);
```

```typescript
// 修复代码
useEffect(() => {
    const wasAtBottom = prevAtBottomRef.current;
    prevAtBottomRef.current = atBottom;

    if (atBottom && !wasAtBottom && isGenerating) {
        logScrollEvent('User scrolled back to bottom during generation — resuming auto-scroll', 'auto-resume');
        scrollToBottom();
    }
}, [atBottom, isGenerating, scrollToBottom]);
```

这一修改将滚动系统重新收敛为：**只依赖真实生成态，不依赖调试态和历史兼容态**。

---

### 问题 4：触摸开始即判定为用户接管滚动，导致点击按钮/链接也会关闭自动跟随

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：  
原实现中，只要在滚动区域触发 `touchstart`，就立即执行 `disengageAutoScroll()`：

```typescript
// 问题代码
const handleTouchStart = useCallback(() => {
    disengageAutoScroll();
}, [disengageAutoScroll]);
```

这在移动端会产生明显误伤：
- 用户只是点击消息中的链接、按钮、复制操作；
- 并没有向上阅读历史内容的意图；
- 但系统却立刻关闭 follow-bottom；
- 之后新的流式内容不会继续自动跟随到底部。

**修复**：  
将触控意图识别从“touchstart 即判定”改为“记录起点，在 touchmove 中根据方向和阈值判定”。只有当手指**向下移动超过 8px** 时，才认为用户想把内容向上拉、阅读更早消息，从而取消自动跟随：

```typescript
// 修复代码
const TOUCH_DRAG_THRESHOLD_PX = 8;
const handleTouchStart = useCallback((e: React.TouchEvent) => {
    touchStartYRef.current = e.touches[0]?.clientY ?? null;
}, []);
const handleTouchMove = useCallback(
    (e: React.TouchEvent) => {
        const startY = touchStartYRef.current;
        if (startY == null) return;
        const currentY = e.touches[0]?.clientY;
        if (currentY == null) return;
        if (currentY - startY > TOUCH_DRAG_THRESHOLD_PX) {
            disengageAutoScroll();
            touchStartYRef.current = null;
        }
    },
    [disengageAutoScroll]
);
const handleTouchEnd = useCallback(() => {
    touchStartYRef.current = null;
}, []);
```

并补充事件绑定：

```typescript
// 修复代码
onTouchStart={handleTouchStart}
onTouchMove={handleTouchMove}
onTouchEnd={handleTouchEnd}
onTouchCancel={handleTouchEnd}
```

这使得“点击交互”和“滚动意图”在移动端被正确区分。

---

### 问题 5：键盘事件冒泡被误判为滚动意图，子元素交互会中断自动滚动

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：  
原有 `handleKeyDown` 只要捕获到 `ArrowUp`、`PageUp`、`Home`，就认为是用户要向上滚动：

```typescript
// 问题代码
const handleKeyDown = useCallback(
    (e: React.KeyboardEvent) => {
        if (e.key === 'ArrowUp' || e.key === 'PageUp' || e.key === 'Home') {
            disengageAutoScroll();
        }
    },
    [disengageAutoScroll]
);
```

但在实际 UI 中，这些按键可能来自：
- 某个获得焦点的 Copy 按钮；
- 文本输入组件；
- 消息卡片内的可聚焦控件；
- 辅助功能导航焦点。

事件冒泡到滚动容器后，被错误解释为“用户要接管滚动”，从而关闭自动跟随。

**修复**：  
只在**滚动容器本身拥有焦点**时，才把这些按键视为滚动意图；如果事件来自子元素，则直接忽略：

```typescript
// 修复代码
const handleKeyDown = useCallback(
    (e: React.KeyboardEvent) => {
        if (e.target !== e.currentTarget) return;
        if (e.key === 'ArrowUp' || e.key === 'PageUp' || e.key === 'Home') {
            disengageAutoScroll();
        }
    },
    [disengageAutoScroll]
);
```

该修复避免了“键盘交互误伤自动滚动”的问题，提高了可访问性和复杂消息内容中的交互稳定性。

---

### 问题 6：存在已失效的 flush 管线与冗余状态，增加维护复杂度并掩盖真实执行路径

**文件**: `src/hooks/useSmoothStreamContent.ts`

**问题**：  
在第一轮修复后，`streaming=false` 时已经通过 `syncImmediate()` 立即同步文本，因此原先用于“流式结束后按某个 flush CPS 继续补刷”的逻辑已不可达或无业务价值。但代码中仍保留了：
- `MAX_FLUSH_CPS`
- `flushCpsRef`
- 对 `!isStreaming` 分支的补刷计算
- 对 flush phase 的残余心智模型

例如：

```typescript
// 问题代码
const MAX_FLUSH_CPS = 300;
```

```typescript
// 问题代码
const flushCpsRef = useRef(0);
```

```typescript
// 问题代码
flushCpsRef.current = 0;
```

以及在 tick 中保留了对 `!isStreaming` 的历史分支。

这种“死逻辑”会带来两个问题：
1. 误导维护者，以为仍存在合法的 post-stream flush 行为；
2. 在未来修改中可能再次被错误启用，重新引入状态同步问题。

**修复**：  
删除失效的 flush 状态与常量，并将 `!isStreaming` 情况收敛为一个简单、明确的“立即停止循环”路径：

```typescript
// 修复代码
if (!isStreaming) {
    phaseRef.current = 'idle';
    currentCpsRef.current = 0;
    wasRenderingRef.current = false;
    bufferEmptySinceRef.current = 0;
    stopLoop();
    return;
}
```

同时移除：
- `MAX_FLUSH_CPS`
- `flushCpsRef`
- 不再需要的 flush 分支逻辑

这一步属于典型的**第二阶段修复**：在功能问题解决后，清理已失效的实现路径，避免未来再次产生概念漂移。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `8d666359` | fix(chat): sync text immediately on streaming end so tools render in time |
| `52a09603` | fix(chat): touch/key scroll-intent gates + drop dead flush pipeline |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **工具可见性延迟** | 高 | 工具卡片虽然已渲染到 DOM，但因文本补刷和自动滚动状态错误，长时间停留在视口下方 |
| **流式阅读体验异常** | 高 | 上游流式结束后，文本仍以低速“拖尾”显示，造成响应已完成但界面仍像在生成的错觉 |
| **自动滚动错误保持** | 高 | AutoScroll 把过期的 flushing 状态当作有效生成态，导致视口行为与实际内容状态不一致 |
| **移动端交互误判** | 中 | 用户点击消息内按钮/链接时，仅因触发 touchstart 就丢失 follow-bottom |
| **键盘交互误判** | 中 | 子元素上的 ArrowUp/PageUp/Home 等按键冒泡到容器后，错误关闭自动滚动 |
| **性能与复杂度负担** | 中 | 无效的 streamDebug 订阅导致额外重渲染和冗余滚动调用，增加维护难度 |

## 经验教训

### 1. 平滑渲染只应服务于“进行中的流”，不应延伸到“流已结束的结果态”

平滑显示是视觉优化，而不是状态真相。系统一旦进入 `streaming=false`，UI 应立即切换到最终一致状态，而不是继续播放一个“历史上合理、当前却错误”的尾部动画。

如果视觉优化覆盖了真实完成态，就会让依赖最终布局的功能（如工具卡片、自动滚动、可点击区域）全部受到影响。

**行动项**: 建立统一规则：所有“平滑/动画/补间”逻辑必须明确区分 `in-progress state` 与 `final committed state`，结束态优先于动画态。

### 2. 滚动控制必须依赖“真实用户意图”，不能用粗粒度事件近似替代

`touchstart` 不等于“用户想滚动”，`keydown` 也不等于“用户要读历史消息”。本次事故说明，只基于低层事件触发就改变滚动模式，会误伤正常交互。

应将“点击”“子元素操作”“容器滚动”“触摸拖动方向”严格区分，尤其在移动端和富交互消息列表中。

**行动项**: 为滚动意图识别建立标准：区分事件来源、方向、阈值、焦点归属，避免“任何输入都等于接管滚动”的简化设计。

### 3. 调试状态不应成为核心业务判定的长期依赖

`streamDebugStore` 的设计初衷是帮助观察 smoother 行为，但最终却被 AutoScroll 用作关键逻辑输入。调试信号天然不稳定、演进快、语义偏内部，不适合作为核心交互条件。

一旦调试状态和业务状态发生漂移，就会出现“逻辑看似合理，实际上全链路错位”的问题。

**行动项**: 明确区分“业务状态源”和“调试观测源”；禁止核心用户路径直接依赖 debug store。

## 预防措施

### 短期
- [ ] 为 `useSmoothStreamContent` 添加单元测试：覆盖 `streaming=true -> false` 时必须立即同步全文，不允许进入尾部 flush
- [ ] 为 `VirtualizedMessageList` 添加交互测试：覆盖 touch tap、touch drag、child keydown、container keydown 的自动滚动行为
- [ ] 增加工具卡片可见性回归测试：模拟“长文本后立刻触发工具”的场景，验证工具在 turn 结束后及时进入视口
- [ ] 为 AutoScroll 添加性能观测，确认不再因 debug 订阅产生高频无效重渲染

### 长期
- [ ] 重构聊天渲染状态机，明确区分：`upstream streaming`、`visual smoothing`、`turn committed`、`tool rendering` 等阶段，避免跨模块自行推断
- [ ] 建立统一的“滚动意图识别层”，封装 wheel/touch/key/pointer 的意图判断逻辑，避免散落在组件内部重复实现
- [ ] 将 debug store 限制为纯观测用途，禁止作为 AutoScroll、布局控制等核心逻辑的状态来源
- [ ] 建立端到端回归测试矩阵，覆盖桌面端、移动端、键盘导航、工具调用、多段消息流式输出等复合场景

## 相关文档

- `src/hooks/useSmoothStreamContent.ts` - 流式文本平滑渲染逻辑、streaming 结束后的同步策略、debug 状态发布
- `src/components/VirtualizedMessageList.tsx` - 虚拟列表自动滚动、键盘/触控滚动意图识别、AutoScroll 逻辑
- `src/lib/streamDebugStore` - 流式调试状态订阅来源（本次修复中移除业务依赖）
- `src/lib/scrollDebugLog` - 滚动行为调试日志与事件记录工具