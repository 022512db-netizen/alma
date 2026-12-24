# Postmortem: 聊天加载卡死修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-175 |
| **严重级别** | P0 - 严重 (核心功能不可用) |
| **影响范围** | 所有在 API 瞬断或特定路由入口条件下创建/打开聊天线程的用户 |
| **发生时间** | 2026-07-30 02:45 ~ 02:51（修复耗时） |
| **持续时间** | 约 6 分钟（修复窗口）；根因自相关功能上线起已存在 |
| **修复 Commits** | 2 个 |

## 事故描述

用户报告新创建的聊天线程会永久停留在 “Loading...” 界面，消息数为 0，且无法通过刷新恢复；同时，部分新聊天在创建时本应自动发送的首条消息永远丢失，留下空的 “New Chat” 线程壳。

根本原因有两个关联问题：
1. **fetch 线程时错误被吞没**：`fetchThread` 使用了 `chatThreadManager.getThread`，该 manager 捕获所有异常并返回 `undefined`，导致 SWR fetcher 将网络故障视为成功（返回 `null`）。SWR 的错误重试机制从未启动，且 `revalidateIfStale:false` 配置阻止了该 key 的任何后续自动拉取。一次瞬时的 API 请求失败就使 `currentThread` 永久为 `null`，界面陷入无限 Loading。
2. **新聊天自动提交 handshake 非原子消费**：在 `Chat.tsx` 中，`window.__pendingNewChatSubmit` 标志在 `useEffect` 主体内被立即删除，而实际 `sendMessage` 调用被延迟到两个 `requestAnimationFrame` 之后。如果在这段间隙中组件因上游重挂载而卸载，标志已被消费但消息并未发送，导致新聊天线程永远是空的。

事故触发后，用户丧失对该线程的访问能力，必须手动删除或绕过浏览器缓存才能恢复，严重破坏关键使用流程。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-30 02:45 | 添加加载看门狗自愈机制，修复新聊天自动提交丢失问题 | `2fc71b2c` |
| 2026-07-30 02:51 | 根因修复：fetchThread 不再吞没错误，使 SWR 能正确重试 | `f10f134d` |

## 根因分析

### 问题 1: fetchThread 吞没网络错误，SWR 永不重试

**文件**: `src/components/ChatLayout.tsx`

**问题**：`fetchThread` 是 SWR 的 fetcher 函数，它通过 `chatThreadManager.getThread` 获取线程数据。`getThread` 内部对所有异常静默处理并返回 `undefined`，导致 fetcher 将网络错误解析为 `null`（有效值）而 resolve。SWR 将此视为一次成功的获取，不会触发内建错误重试和指数退避；加上配置了 `revalidateIfStale:false`，该数据 key 永远不会再次被拉取。一旦初始请求因网络抖动失败，`currentThread` 永久为 `null`，界面显示 无限 Loading，且新聊天的自动提交守卫（等待 `currentThread` 就绪）永远不会触发，留下 0 消息的空线程。

```typescript
// 问题代码
const fetchThread = async (id: string): Promise<FetchStampedThread | null> => {
    if (!id) return null;
    const requestedAt = nextThreadSnapshotStamp();
    const thread = (await chatThreadManager.getThread(id)) as FetchStampedThread | null;
    if (thread) {
        thread.__fetchRequestedAt = requestedAt;
    }
    return thread;
};
```

**修复**：直接调用底层 `chatApiClient.getThread`，仅将“线程不存在”视为合法空数据（返回 `null`），其他异常全部 `throw`，使 SWR 进入错误重试流程，利用其内置退避和重试机制恢复数据。

```typescript
// 修复代码
const fetchThread = async (id: string): Promise<FetchStampedThread | null> => {
    if (!id) return null;
    const requestedAt = nextThreadSnapshotStamp();
    let thread: FetchStampedThread | null;
    try {
        thread = (await chatApiClient.getThread(id)) as FetchStampedThread;
    } catch (error) {
        if (error instanceof Error && /thread not found/i.test(error.message)) return null;
        throw error;
    }
    if (thread) {
        thread.__fetchRequestedAt = requestedAt;
    }
    return thread;
};
```

### 问题 2: 新聊天自动提交标志非原子消费导致消息丢失

**文件**: `src/pages/Chat.tsx`

**问题**：新聊天路由通过 `window.__pendingNewChatSubmit` 全局标志跨组件传递首次自动提交指令。原逻辑在 `useEffect` 主体内检查标志并立即 `delete`，随后在两个 `requestAnimationFrame` 之后才执行 `sendMessageRef.current()`。如果组件在这段延迟时间内被卸载（例如因状态更新触发的 React 重挂载），标志已被删除但消息永远无法发送，造成线程永久为空。

```typescript
// 问题代码
useEffect(() => {
   // ...
   const pending = window.__pendingNewChatSubmit;
   if (!pending ... ) return;
   autoSubmittedForThreadRef.current = threadId;
   delete window.__pendingNewChatSubmit;   // 过早消费
   // ...
   requestAnimationFrame(() => {
      requestAnimationFrame(() => {
         sendMessageRef.current();        // 可能组件已死
      });
   });
});
```

**修复**：将标志的检查与删除移入最内层 `requestAnimationFrame`，并与发送调用放在同一个同步步骤中，实现原子消费。同时引入 `autoSubmitAliveRef` 检查当前实例是否仍存活，若已卸载则保留标志留给重挂载的实例。这样既避免了竞态消费，又防止了并发实例重复发送。

```typescript
// 修复代码
const autoSubmitAliveRef = useRef(true);
useEffect(() => {
    autoSubmitAliveRef.current = true;
    return () => { autoSubmitAliveRef.current = false; };
}, []);

useEffect(() => {
   // ...
   requestAnimationFrame(() => {
      requestAnimationFrame(() => {
          if (!autoSubmitAliveRef.current) return;
          const armed = window.__pendingNewChatSubmit;
          if (!armed || armed.threadId !== threadId) return;
          delete window.__pendingNewChatSubmit;      // 原子消费
          autoSubmittedForThreadRef.current = threadId;
          // ... 设置状态
          sendMessageRef.current();
      });
   });
});
```

### 问题 3: 缺失自愈机制使卡死无法自动恢复

**文件**: `src/components/ChatLayout.tsx`

**问题**：在没有看门狗之前，一旦因 gate miss 或 fetch 错误导致 `currentThread` 无法加载，用户将陷入永久 Loading，没有任何自动恢复手段，只能手动干预。

**修复**：引入 4 秒加载看门狗，当线程 ID 存在但尚无实时状态时，每隔 4 秒发起一次带有时间戳的强制 fetch，并通过 `mutateThreadCache` 更新 SWR 缓存。所有触发都会被记录到控制台和 analytics，确保底层根因不因自愈而隐形。

```typescript
// 修复代码（新增）
useEffect(() => {
    if (!threadId || currentThread?.id === threadId) return;
    let cancelled = false;
    let attempt = 0;
    const heal = async () => {
        if (cancelled || threadIdRef.current !== threadId || currentThreadRef.current?.id === threadId) return;
        attempt += 1;
        console.error('[ChatLayout] Thread stuck loading — watchdog forcing a stamped refetch', { threadId, attempt });
        posthog.capture(AnalyticsEvents.THREAD_LOADING_WATCHDOG_TRIGGERED, { threadId, attempt });
        try {
            const freshThread = await fetchThread(threadId);
            if (!cancelled && freshThread && threadIdRef.current === threadId) {
                mutateThreadCache(`thread-${threadId}`, freshThread, { revalidate: false });
            }
        } catch (error) {
            console.error('[ChatLayout] Loading watchdog refetch failed:', error);
        }
    };
    const interval = setInterval(heal, 4000);
    return () => { cancelled = true; clearInterval(interval); };
}, [threadId, currentThread?.id, mutateThreadCache]);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `2fc71b2c` | 添加加载看门狗自愈机制；修复新聊天自动提交标志的原子消费，并引入实例存活检查，防止消息丢失 |
| `f10f134d` | 根因修复：`fetchThread` 绕过 chatThreadManager 直接调用 API，区分业务异常与网络异常，恢复 SWR 错误重试 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能不可用** | 严重 | 线程永久卡在 Loading，无法查看或发送任何消息 |
| **数据丢失** | 高 | 新聊天首条消息未发送，线程成为空壳（0 条消息） |
| **用户困惑** | 中 | 刷新页面后问题依旧，用户认为自身操作或网络问题 |
| **资源浪费** | 低 | 浏览器持续渲染 Loading 状态，造成无意义资源消耗 |

## 经验教训

### 1. 数据获取层必须正确区分业务异常与系统异常

对于 react-query / SWR 这类自带重试机制的库，fetcher 函数必须在遇到网络/服务器错误时抛出异常，而不能将其静默转换为有效结果。吞没异常会阻止库级重试，将瞬时故障放大为永久性数据缺失。

**行动项**: 全面审查所有 fetcher 函数，确保仅将明确的“资源不存在”视为正常空值，其余错误必须抛出。

### 2. 全局状态消费必须原子化，避免竞态窗口

在涉及异步操作和组件生命周期的情况下，全局标志（如 `window.__pendingNewChatSubmit`）的检查和删除必须紧邻实际使用，确保不会因组件卸载或重渲染而“消费但不执行”。最佳实践是将标志的读取、删除和动作调用封装在一个不可分割的同步步骤中。

**行动项**: 审查所有使用 `window.__xxx` 或类似全局单次标志的模式，添加原子消费守卫和存活检查。

### 3. 关键路径必须具备自愈或兜底机制

即使根因被修复，也无法预见所有边缘情况。为关键用户旅程（如线程加载）添加看门狗是防御性编程的有效实践，它能将黑屏/Loading 死锁从“永久”降级为“最多延迟数秒”，同时通过遥测暴露隐藏的根因。

**行动项**: 在其他关键数据加载流程中引入类似的超时自愈逻辑，并强制绑定告警事件。

## 预防措施

### 短期
- [ ] 审查所有 SWR fetcher 的错误处理，添加 “no-throw-on-transient” lint 规则
- [ ] 为 `window.__pendingNewChatSubmit` 编写单元测试，覆盖组件卸载场景
- [ ] 配置加载看门狗触发次数的监控告警，一旦出现立即通知开发团队

### 长期
- [ ] 将全局 `window` 传值模式替换为鲁棒性更强的路由状态或 context，消除竞态根源
- [ ] 建立路由入口数据加载的通用守护组件，统一处理加载、错误、重试和自愈逻辑
- [ ] 引入 E2E 测试，模拟网络故障和组件强制卸载，验证线程加载和自动提交的可靠性

## 相关文档

- `src/components/ChatLayout.tsx` - 线程数据获取 (fetchThread) 与加载看门狗
- `src/pages/Chat.tsx` - 新聊天自动提交逻辑 (pendingNewChatSubmit)
- `src/hooks/useAnalytics.ts` - 加载看门狗触发事件定义