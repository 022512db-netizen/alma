# Postmortem: 流式生成期间整页卡顿（主线程饱和）

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-210 |
| **严重级别** | P1 - 严重（核心体验：生成中整页掉帧，上下滚动卡顿） |
| **影响范围** | 所有用户；长线程（几十条消息）+ 快速输出的模型（DeepSeek/Codex 等 200+ delta/s）+ 高刷屏（120 Hz）下最明显 |
| **报告来源** | 用户反馈"thread 内容流式生成过程中整个页面无比卡顿，上下滚动都会卡顿" |
| **修复 Commits** | 1 个（本报告随修复一起提交） |

## 事故描述

一条回复在流式输出时，整个渲染进程主线程被占满（CPU profile 中 `(idle)` 为 0%），
表现为：打字机文字抖动、滚轮上下滚动掉帧、hover/点击迟钝；用户在生成中上滚阅读
历史消息时最严重（虚拟列表挂载卡片的开销叠加在已经饱和的主线程上）。

关键的一点：这**不是**单个热点，而是十几个"每帧 / 每个 delta 都在做的小事"叠加。
既往（PM-019/118/145 等）已经修掉的都是当时最大的一块，剩下的每一块单看都只有
几个百分点，但它们的总和把主线程吃满了。

## 测量方法（可复用）

- 隔离实例：`ALMA_USER_DATA_DIR=/tmp/<dir> npx electron-vite dev`（不带 `--watch`，
  免得别人改 `electron/` 时主进程重启把测试打断），DB 用 `VACUUM INTO` 从真实库
  拷一份（12.9 GB 的库压到 0.9 GB）。
- **确定性合成流**：不经过模型，直接在页面里 `import('/src/services/chatApiClient.ts')`
  拿到单例，调 `processThreadSyncRawMessage()` 注入 `message_added` +
  `thread_generating` + 固定语料的 `message_delta`（固定 cps / tick），让每次
  A/B 的输入完全一致。真实模型的速度与内容差异太大，单次对比没有意义。
- 指标：页面内 rAF 帧间隔（p50/p90/p99、>33 ms 比例）、`PerformanceObserver` longtask、
  CDP `Performance.getMetrics` 的 `ScriptDuration / RecalcStyleDuration / LayoutDuration`
  差值、`Profiler` CPU profile（按文件 / 函数 / 最近 `renderWithHooks` 子帧归因）。
- 定位 DOM 层面每帧在改什么：`MutationObserver` 直方图（`attr:style on div.xxx` 一眼就
  暴露了时间线标记的问题）；定位滚动时谁在发请求：包一层 `window.fetch` 计数。

## 根因分析（按测得的占比排序）

1. **样式重算风暴（约 28% 流式期间的 wall time）**：`ConversationTimeline` 的每个
   turn 标记宽度按 `contentLength` 比例计算，流式中长度每次 flush 都变 → 45 个标记
   每次都写新的行内 `width`，元素又带 `transition-all` → 每次写入重启 45 个 CSS
   transition，约 600 次样式变更/秒，样式引擎整轮都在忙。另外
   `.streaming-response > *:not(:has(.alma-fade-word))` 的 `:has()` 让每个新插入的
   逐词淡入 span 都使整条流式消息子树失效重算。
2. **React 提交次数过多**：`ChatLayout` 的 delta flush 只按 rAF 合并，120 Hz 屏上快模型
   能打到 120 commit/s，每次都替换 `currentThread` → 整个 Chat 树重渲染；
   `useSmoothStreamContent` 的打字机也每帧 `setDisplayed`（120/s）；调试快照
   `setDebugInfo` 再加 20/s 的 `<Response>` 重渲染，而它只是把数字送给一个通常关着的面板。
3. **每次 flush 的整树重渲染里塞着 O(线程) 的工作**：`aggregateThreadResources`、
   `extractTodosFromMessages`、时间线的 `getMessageText`（把 100 条消息的全文再拼一遍）
   都以 `messages` 为 memo 依赖，而 `messages` 每个 delta 都换新数组。
   `<Layout>` 不是 memo，`ChatLayout` 每次渲染都把它连同标题栏一起重建；
   i18next 的 `t()` 每次都完整解析 key，流式卡片一次渲染调 60 多次。
4. **强制同步布局**：`VirtualizedMessageList` 的"兜底钉底" rAF 循环每帧读
   `scrollHeight`（自身就是 profile 里应用侧最贵的函数），加上每个 delta 的
   `virtuosoRef.scrollToIndex('LAST')` 在 passive effect 里再强制一次完整布局。
5. **滚动时的额外负担**：`twemoji.parse` 在每张被虚拟列表挂载的卡片上做整棵
   DOM 遍历（几乎没有消息含 emoji）；`ImageContextMenuProvider` / `ReasoningContext`
   每次渲染都新建 value 对象，React 因此每次都遍历整棵 markdown fiber 子树找消费者。
6. **侧边栏的请求风暴**：`ProjectSidebar` 为**全部** 3.6k 个线程逐个请求
   `/api/threads/:id/diff-stats`（3 个并发，每 2 分钟重来一遍）— 滚动期间测到
   1038 次请求/30 s，既拖垮主进程，又通过 fetch instrumentation 吃掉渲染进程 ~5%。

## 修复方案

| 位置 | 修复 |
|------|------|
| `ConversationTimeline.tsx` | 标记宽度量化到 1/4 px；`getMessageText/Files` 按消息对象 WeakMap 记忆 |
| `index.css` | `:not(:has(.alma-fade-word))` → `:not(p):not(blockquote)`（fadeText 只覆盖 `p`） |
| `ChatLayout.tsx` | delta flush 加 40 ms 最小间隔（≈25 Hz）；Chat 的 props 走 `ChatSlotContext`，传给 `<Layout>` 的 children 恒为同一元素 |
| `Layout.tsx` | `React.memo` |
| `useSmoothStreamContent.ts` | 提交间隔 ≥ 24 ms；调试快照直接发到 `streamDebugStore`，不再走 React state |
| `VirtualizedMessageList.tsx` | 兜底钉底改为 250 ms 节流；删掉每个 delta 的 `scrollToIndex('LAST')`（内容增长由 ResizeObserver 在布局时钉底） |
| `aggregateThreadResources.ts` / `useThreadTodos.ts` | 按消息对象记忆，只重扫流式那一条 |
| `useI18n.ts` | 无 options 的 `t(key)` 结果按 (语言, key) 缓存；语言/资源变化时清空 |
| `ai-elements/message.tsx` | 只有文本里真有 emoji 才调用 twemoji；MutationObserver 只看新增文本 |
| `useImageContextMenu.tsx` / `reasoning.tsx` | context value `useMemo` |
| `ProjectSidebar.tsx` | diff-stats 改为每个**已挂载**行自己 `useSWR`（列表是虚拟化的） |

## 实测结果

同一台机器、同一合成语料（9.5k 字符，480 cps）、修复前后交替各跑 3 次（机器同时
负载很高，绝对值偏差大，看趋势）：

| 阶段 | 指标 | 修复前 | 修复后 |
|------|------|--------|--------|
| 仅流式 | >33 ms 帧占比 | 17% / 17% / 18% | 6% / 7% / 8% |
| 仅流式 | 帧间隔 p90 | 40 / 35 / 41 ms | 26 / 26 / 32 ms |
| 仅流式 | RecalcStyle 总时长 | 2.0 / 2.1 / 2.5 s | 1.1 / 1.2 / 1.6 s |
| 流式+滚动 | >33 ms 帧占比 | 22% / 23% / 28% | 16% / 19% / 18% |
| 流式+滚动 | ScriptDuration | 18.7 / 15.6 / 15.9 s | 15.0 / 12.1 / 10.5 s |
| 流式+滚动 | RecalcStyle 总时长 | 5.5 / 5.7 / 4.9 s | 3.5 / 2.9 / 2.6 s |
| 流式+滚动 | 长任务数 | 11 / 11 / 4 | 4 / 2 / 6 |

机器较空闲的一次修复后测量：仅流式 p50 9 ms、71 fps、>33 ms 帧 2%（修复前同条件
p50 17–25 ms、41 fps、15–29%）。滚动期间剩余的开销主要是虚拟列表挂载富卡片本身
（markdown 渲染 + 布局），属于下一阶段的工作。

## 经验教训

1. **"每帧做一点点"的东西要按总和看**。每一项单看 3–8%，十几项叠起来就是主线程饱和；
   profile 里没有"大头"不代表没问题，要把 `(idle)` 是不是 0 当作首要信号。
2. **`transition-all` + 每帧写行内样式 = 样式引擎自旋**。任何随内容长度/进度连续变化的
   视觉量都要量化后再写 DOM。
3. **`:has()` 不能放在会被高频插入子节点的子树上**；能用标签/类表达就不要用 `:has()`。
4. **以 `messages` 数组为 memo 依赖的东西在流式期间就是每个 delta 全量重算**，
   要按消息对象记忆（WeakMap），只重算变了的那一条。
5. **给 memo 组件传 children 要传同一个元素**：把变化的 props 放进 context，
   让 memo 真正生效（`ChatSlot` 模式）。
6. **passive effect 里读 `scrollHeight` 就是每次提交后一次完整强制布局**，钉底类逻辑
   应放在 ResizeObserver（布局后、绘制前）里。
7. **"为全部 N 个对象各发一个请求"的 hook 迟早会变成风暴**，请求要跟随可见性（虚拟化行），
   或者走批量接口。
8. 性能 A/B 一定要**确定性输入**（合成流）+ **交替多次**，真实模型一次对比说明不了任何事。

## 关联

- PM-019 deltaAccumulator 深克隆；PM-118/145/154 滚动状态机与钉底；PM-129 逐词淡入；
  PM-196 广播负载不对称。
