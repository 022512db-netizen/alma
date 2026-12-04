# Postmortem: 聊天自动滚动和底部固定问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-154 |
| **严重级别** | P1 - 高 (核心用户体验严重受损) |
| **影响范围** | 所有在对话中接收流式/状态消息的用户，尤其是在 AI 推理、生成期间或新建对话时 |
| **发生时间** | 2026-07-17 ~ 2026-07-18 |
| **持续时间** | 约 27 小时 (从首个修复到最终版本) |
| **修复 Commits** | 8 个 |

## 事故描述

本次事故是一系列关联的滚动行为异常，严重干扰了用户在聊天界面中的阅读和交互体验。具体表现为：

1. **输入指示器被遮住**：用户提交消息后，状态指示器（技能分析、记忆检索、思考过程）渲染在可视区域下方，被底部的输入栏遮挡，用户看不到正在进行的进程。
2. **新消息底部不固定**：流式回复的首个 token 到达时，视图没有平滑跟随到底部，指示器出现一个“闪现后跳入”的视觉抖动。
3. **滚动被强制拖回底部**：用户在 AI 生成/推理期间向上滚动以回看历史消息时，界面总是自行滚回底部，导致无法查阅。
4. **新建对话消息闪烁**：从首页提交新对话时，用户消息在滑入线程后短暂消失（约 50-190ms），然后重新出现，造成肉眼可见的闪烁。

这些问题的本质是：在虚拟列表（Virtuoso）和自实现的滚动控制逻辑中，**自动跟随底部的时机、条件与用户意图的识别存在系统性缺陷**。问题涉及滚动容器的 Footer 区域、异步状态同步、ResizeObserver 监听目标、用户滚轮意图捕获等多个层面。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 07-17 11:01 | 修复新聊天用户消息闪烁 | `95e6423f` |
| 07-17 22:53 | 修复 Footer 增长时打字指示器不可见 | `ea7e3eb1` |
| 07-17 23:07 | 修复预绘制阶段的底部固定，消除跳动 | `2e0a4cf6` |
| 07-18 00:52 | 修复同步阈值判断，解决浅窗口下指示器超出阈值后不固定 | `86cfa25d` |
| 07-18 01:10 | 修复视口收缩导致的底部漏出，并增加逐帧纠正器 | `0a59af86` |
| 07-18 01:16 | 引入用户意图门控，防止向上滚动时被拽回 | `f9405e6e` |
| 07-18 01:48 | 修复滚动/滚轮监听器丢失（拖回根因） | `997900bb` |
| 07-18 14:36 | 防止 Virtuoso 重复触发 ref 导致的渲染循环 | `46031b1f` |

## 根因分析

### 问题 1：Footer 增长未触发滚动跟随

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：Virtuoso 的 `followOutput` 仅响应数据（items）的变化，而 Footer 区域（包含打字指示器、状态卡片等）的高度变化并不改变数据数组。当用户提交后，Footer 挂载或增高时，视图不会自动滚到底部，导致指示器渲染在视口下方，被输入框遮挡。

```typescript
// 问题代码 (修复前)
const Footer = useCallback(
    () => (footerContent ? <div className="pb-2 pr-[15px]">{footerContent}</div> : null),
    [footerContent]
);
// Footer 高度变化无任何滚动响应
```

**修复**：通过 ResizeObserver 监听 Footer 元素的挂载和增长，当检测到高度增加时，主动将滚动容器滚到底部。为避免使用 `scrollToIndex(LAST)` 忽略 Footer 区域，直接设置 `scrollTop = scrollHeight`。

```typescript
// 修复代码 (ea7e3eb1)
const footerHeightRef = useRef(0);
const footerObserverRef = useRef<ResizeObserver | null>(null);
// ...
const handleFooterRef = useCallback((node) => {
    if (!node) { footerHeightRef.current = 0; return; }
    footerHeightRef.current = node.offsetHeight;
    if (footerHeightRef.current > 0) pinIfFollowing(); // 首次挂载立即固定
    const observer = new ResizeObserver(() => {
        const height = node.offsetHeight;
        const grew = height > footerHeightRef.current;
        footerHeightRef.current = height;
        if (grew && isFollowingRef.current && isAtBottomRef.current) {
            pinScrollerToBottom();
        }
    });
    observer.observe(node);
    footerObserverRef.current = observer;
}, [pinScrollerToBottom]);
```

### 问题 2：Footer observer 对象在 Virtuoso 异步布局后才生效，导致首帧跳动

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：Commit `ea7e3eb1` 直接观察 Footer 本身的 DOM 节点，但 Virtuoso 将 Footer 折叠到可滚动高度中是异步的，其内部测量循环会导致 ResizeObserver 在真正撑开 scrollHeight 前就停止触发，于是指示器仍然先绘制在视口下方，然后“跳”入。

**修复**：改为观察真正构成可滚动高度的 DOM 节点——`virtuoso-item-list` 及其兄弟节点（footer-container），在它们的高度总和增长时触发固定。ResizeObserver 的回调在布局之后、绘制之前执行，因此固定在同一帧内完成，用户不会看到任何跳动。

```typescript
// 修复代码 (2e0a4cf6)
const attach = () => {
    const itemList = scroller.querySelector('[data-testid="virtuoso-item-list"]');
    if (!itemList) return false;
    const targets: Element[] = [itemList];
    // 同时观察 item-list 的同级节点（footer容器）
    for (const sibling of itemList.parentElement?.children ?? []) {
        if (sibling !== itemList) targets.push(sibling);
    }
    const totalHeight = () => targets.reduce((sum, el) => sum + (el as HTMLElement).offsetHeight, 0);
    contentHeightRef.current = totalHeight();
    const observer = new ResizeObserver(() => {
        const height = totalHeight();
        const growth = height - contentHeightRef.current;
        contentHeightRef.current = height;
        if (growth > 0 && isFollowingRef.current && isAtBottomRef.current) {
            pinScrollerToBottom();
        }
    });
    for (const el of targets) observer.observe(el);
    // ...
};
```

### 问题 3：使用 Virtuoso 异步的 isAtBottom 信号做决策，导致超出阈值时固定失效

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：之前的固定逻辑依赖 Virtuoso 的 `isAtBottomRef`，该信号是异步/防抖的，在挂载初期为 false；更关键的是，当 Footer 栈（记忆、技能、思考）累计高度超过 120px 的阈值后，`isAtBottom` 会翻转为 false，此时恰恰需要固定底部，但代码却因此拒绝固定，导致指示器被遮挡，直到首段流式 token 强行拉回为止。

**修复**：不依赖异步的 `isAtBottom`，而是在 ResizeObserver 中**同步计算增长前的视口间隙**。若间隙 ≤ 阈值（120px），即认为用户在底部附近，执行固定。这样既能保证无论增长多大都能固定，又不会劫持已向上滚动的用户。

```typescript
// 修复代码 (86cfa25d)
const observer = new ResizeObserver(() => {
    const height = totalHeight();
    const contentGrowth = height - contentHeightRef.current;
    contentHeightRef.current = height;
    if (contentGrowth <= 0) return;
    // 同步计算增长前距底部的距离
    const gapBefore = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight - contentGrowth;
    if (gapBefore <= AT_BOTTOM_THRESHOLD_PX) {
        pinScrollerToBottom();
    }
});
```

### 问题 4：视口缩小（输入框增高/窗口变矮）产生的“底部漏出”未处理

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：当输入框增高或窗口高度变小时，可滚动视口缩小，底部内容被推到视口下方，效果等同于内容增长，但 ResizeObserver 只观察内容节点，未捕获此变化，导致底部再次出现遮住情况。

**修复**：同样观察滚动容器本身 (`scroller`) 的尺寸变化，将 `clientHeight` 的缩小量（`clientShrink`）计入有效增长，一并决定是否固定。

```typescript
// 修复代码 (0a59af86)
let prevClientHeight = scroller.clientHeight;
const observer = new ResizeObserver(() => {
    const height = totalHeight();
    const contentGrowth = height - contentHeightRef.current;
    contentHeightRef.current = height;
    const clientShrink = prevClientHeight - scroller.clientHeight;
    prevClientHeight = scroller.clientHeight;
    const effectiveGrowth = Math.max(0, contentGrowth) + Math.max(0, clientShrink);
    if (effectiveGrowth <= 0) return;
    const gapBefore = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight - effectiveGrowth;
    if (gapBefore <= AT_BOTTOM_THRESHOLD_PX) {
        pinScrollerToBottom();
    }
});
observer.observe(scroller);  // 同时观察滚动容器
```

同时，增加了一个**逐帧纠正器**：在加载/流式阶段，如果底部间隙小于阈值但又大于 4px（避免抖动），在下一帧自动推回到底部。

### 问题 5：用户向上滚动被强制拖回——缺乏用户意图识别

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：以上所有固定机制仅根据位置（间隙是否在阈值内）决定。用户滚动滚轮一次通常移动 20-60px，而阈值高达 120px，因此在生成期间向上滚动时，每一次滚动都会被固定逻辑拖回底部，表现为“一直在被拽回底部”，用户无法阅读历史消息。

**修复**：引入 **`pinDisengagedRef`** 标志。任何向上的滚轮手势、滚动条拖拽均立即使能该标志，暂停所有自动固定逻辑。只有当用户**主动滚回底部**（滚轮向下滚动到达底部，或点击“滚到底部”按钮）时，才重新启用固定。

```typescript
// 修复代码 (f9405e6e)
const pinDisengagedRef = useRef(false);

const onWheelIntent = (e: WheelEvent) => {
    if (e.deltaY < 0) pinDisengagedRef.current = true; // 向上滚轮：脱离固定
    else if (e.deltaY > 0) lastDownwardIntentAtRef.current = performance.now();
};
el.addEventListener('wheel', onWheelIntent, { passive: true });

// pinScrollerToBottom 开头检查
if (pinDisengagedRef.current) return;
```

### 问题 6：滚轮/滚动监听器未正确挂载——拖回根因的真正所在

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：尽管问题 5 引入了意图门控，但仍有部分用户报告始终被拖回。根因在于原生滚动与滚轮事件监听器仅在 scroller 节点存在时挂载，而组件可能在空消息分支渲染时 ref 为 null，导致监听器从未成功绑定。随后依赖项不变，effect 不会重试，导致用户的滚轮意图无法被检测，而固定逻辑（每帧读取 ref）仍正常工作，从而持续拖回底部。

**修复**：在 `handleScrollerRef` 中触发 `scrollerEpoch` 状态更新，使监听 effect 的依赖项变化后重新执行。同时增加 `lastDownwardIntentAtRef` 时间戳，确保只有最近由用户主动向下的滚动才能重新启用固定，防止程序化的拉回行为被误认为用户意图。

```typescript
// 修复代码 (997900bb)
const handleScrollerRef = useCallback((el: HTMLElement | Window | null) => {
    scrollerElRef.current = el;
    observeScrollerContent(el instanceof Window ? null : el);
    setScrollerEpoch(e => e + 1); // 触发监听器重新挂载
}, [observeScrollerContent]);

const [scrollerEpoch, setScrollerEpoch] = useState(0);
useEffect(() => {
    // ... 挂载 onNativeScroll, onWheelIntent
}, [onScroll, scrollKey, updateScrollbarGeometry, showScrollbar, scrollerEpoch]);
```

### 问题 7：Virtuoso 重复调用 scrollerRef 导致渲染循环

**文件**: `src/components/VirtualizedMessageList.tsx`

**问题**：Commit `997900bb` 引入的 `scrollerEpoch` 状态在每次 ref 回调时都递增，但 Virtuoso 可能以**同一个元素**多次调用 scrollerRef。这导致 `setState→render→scrollerRef→setState` 的无限循环，使列表渲染饥饿，新线程显示空白行，用户消息重新生成时出现空白闪烁。

**修复**：在 `handleScrollerRef` 中添加守卫，仅在 ref 值确实改变时才触发 epoch 更新。

```typescript
// 修复代码 (46031b1f)
const handleScrollerRef = useCallback((el) => {
    if (scrollerElRef.current === el) return; // 相同节点忽略
    scrollerElRef.current = el;
    observeScrollerContent(el instanceof Window ? null : el);
    setScrollerEpoch(e => e + 1);
}, [observeScrollerContent]);
```

### 问题 8：新对话用户消息闪烁消失

**文件**: `src/components/ChatLayout.tsx`, `src/components/VirtualizedMessageList.tsx`

**问题**：从首页提交新对话时，用户消息通过动画滑入线程后，短暂消失然后重新出现。原因有二：
1. **缓存竞争**：`ChatLayout` 的 `on-enter` 数据库刷新逻辑与握手竞态。检测新对话的 `__pendingNewChatSubmit` 标志在子组件（`Chat.tsx`）的 effect 中先消费并删除，导致父组件的守卫失效，刷新请求用尚未持久化的数据库快照（无消息）覆盖了预热的缓存，导致消息暂时丢失。
2. **虚拟列表重挂载**：Virtuoso 在单条消息挂载时的内部测量流程会导致行元素被卸载后重新挂载，在保持内容可见的新对话动画阶段，造成肉眼可见的闪烁。

**修复**：
1. 改用缓存中是否存在乐观的 `fromNewChatPreview` 消息来识别新对话握手，从而跳过刷新。
2. 单条消息时采用 `initialItemCount={1}` 及跳过初始位置滚动，使行同步渲染。

```typescript
// ChatLayout.tsx 修复
const cachedThread = (cache.get(`thread-${threadId}`) as { data?: ChatThreadWithMessages } | undefined)?.data;
if (cachedThread?.messages?.some(m => String(m.id).startsWith('optimistic-') && m.metadata?.fromNewChatPreview)) return;
// 跳过刷新

// VirtualizedMessageList.tsx 修复
initialTopMostItemIndex={messages.length === 1 ? undefined : { index: messages.length - 1, align: 'end' }}
initialItemCount={messages.length === 1 ? 1 : undefined}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `ea7e3eb1` | 首次让 Footer 增长时触发滚动固定，解决打字指示器不可见 |
| `2e0a4cf6` | 将观察目标从 Footer 自身改为可滚动内容节点，消除首帧跳变 |
| `86cfa25d` | 去除异步阈值信号，改用同步间隙计算，解决深 Footer 栈固定失效 |
| `0a59af86` | 增加视口收缩的补偿，并加入逐帧底部纠正器 |
| `f9405e6e` | 实现用户滚轮意图检测，防止向上滚动时被拽回 |
| `997900bb` | 修复滚动/滚轮监听器因 ref 为 null 而丢失，彻底解决拖回问题 |
| `46031b1f` | 避免 Virtuoso 重复调用 ref 导致的渲染循环，修复列表空白与闪烁 |
| `95e6423f` | 修复新对话用户消息因缓存覆盖和虚拟列表重挂载导致的闪烁 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **状态可见性** | 高 | 打字/思考指示器完全隐藏，用户无法得知 AI 工作进展 |
| **阅读中断** | 高 | 用户向上滚动查阅历史时被强制拖回底部，无法自主阅读 |
| **视觉干扰** | 中 | 新消息到达时伴随白屏闪烁或跳动，分散注意力 |
| **信任感下降** | 中 | 界面不可靠的行为使用户对产品的稳定性产生怀疑 |
| **无障碍性** | 低 | 视口剧烈跳动可能对有前庭障碍的用户造成不适 |

## 经验教训

### 1. 复杂虚拟列表库的布局时机不可依赖

Virtuoso 异步地将 Footer 高度合并进 scrollHeight，且其 `isAtBottom` 信号是防抖的。任何依赖此信号的显式滚动逻辑必须使用同步度量（直接读取 `scrollHeight`、`clientHeight`、`scrollTop`）在布局后的微任务中自行决策，并考虑异步布局导致的中间状态。

**行动项**: 检查所有基于 `isAtBottom` 或 `followOutput` 的附加逻辑，用同步测量替代决策。

### 2. 自动滚动必须以明确的用户意图为最高优先级

基于位置阈值的自动固定无法区分“内容增长”与“用户主动滚动”，尤其是在流式场景下两者同时发生。应通过设备事件（滚轮方向、滚动条拖拽）明确识别用户操作意图，一旦识别应立即关闭自动行为，除非用户主动回到末尾。

**行动项**: 为所有自动滚动模块制定统一的“脱离-恢复”协议，确保用户滚动自由度。

### 3. 副作用依赖闭包中的 ref 容易因挂载时机而丢失

多个 effect 依赖 `scrollerElRef`，但在 ref 为空时绑定监听器失败后，没有建立重试机制，导致整个用户意图检测永久失效。对关键资源的生命周期应使用 epoch 状态或事件驱动的方式保证副作用在资源可用时必然执行。

**行动项**: 对全项目中类似“在 ref 就绪后执行”的 pattern 采用 `useState` epoch 或 `useRef` + `useEffect` 轮询策略，确保健壮性。

## 预防措施

### 短期

- [ ] 审查所有基于 `isAtBottom` 或 `followOutput` 的交互，移除对异步信号的硬依赖。
- [ ] 增加集成测试，覆盖流式生成过程中用户向上滚动的场景，验证不会被程序化滚动干扰。
- [ ] 增加虚拟列表的新建对话/单条消息场景的视觉回归测试，检测闪烁问题。

### 长期

- [ ] 设计统一的“滚动意图管理器”，集中处理自动跟随与用户意图的冲突，避免分散在 ResizeObserver、requestAnimationFrame 和事件监听器中。
- [ ] 对虚拟列表库进行评估，是否可简化为更可控的滚动实现，减少与第三方内部逻辑的耦合。
- [ ] 建立前端性能/用户行为录制的监控，以便在发布后主动发现类似闪烁或滚动异常。

## 相关文档

- `src/components/VirtualizedMessageList.tsx` - 核心滚动行为实现，包含 Footer 跟随、ResizeObserver、用户意图及纠正器
- `src/components/ChatLayout.tsx` - 线程缓存刷新逻辑，涉及新对话闪烁修复
- `src/pages/Chat.tsx` - （间接涉及）子组件 effect 顺序导致标志位提前消失