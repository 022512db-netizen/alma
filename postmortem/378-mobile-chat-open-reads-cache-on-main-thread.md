# Postmortem: 手机端点开一个对话，点击那一帧在主线程上读文件、解析 JSON

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-378（接 PM-374、PM-377） |
| **严重级别** | P2：点开对话时先卡一下才开始滑入，对话越长卡得越久，冷启动后第一次点开最明显 |
| **影响范围** | iOS 与 Android 的对话页（`ThreadModel` 构造时读取离线副本） |
| **来源** | 用户反馈："手机端的各种页面切换特别卡顿，每次点个按钮都会卡一下"，2026-12-21 |

## 根因

打开对话会新建 `ThreadModel`，构造函数为了"先显示手机上存的副本"，同步调用 `ThreadCache.conversation(threadId)`：

- Android：`File.readBytes()` + `JsonValue.parse` + 逐条解码 `ChatMessage`，没有内存缓存，每次打开都读盘；
- iOS：已有一个 `NSCache`，但没命中时同样在主线程 `Data(contentsOf:)` + 解析 + 解码。

这些都发生在点击的那一帧里，在页面开始动之前。副本最多 60 条消息，长回复、工具调用多的对话文件有几百 KB。

Android 模拟器（mac2，Pixel 9 / API 35）上临时记录 `conversation()` 的耗时：同一批对话 3–45 ms，每次进程启动后第一次读取最慢（37–43 ms，类加载 + 冷文件）。真机的小核和 120 Hz（每帧 8.3 ms）下，这就是好几帧的停顿，正是"点一下卡一下"。

## 修复

- **只从内存同步取**：`ThreadCache.cached(id)` 只查内存，绝不碰磁盘。`ThreadModel` 构造时命中就立刻显示；没命中就用 `load(id)` 在缓存自己的 io 队列上读（和写入同一个队列，保证顺序），读完再通过 `takeCached` 放上去。`takeCached` 只在页面还没有 Mac 的答复、没有加载错误、也没有任何行时才生效，不会盖掉更新的内容（遵守 postmortem/011 的规则：缓存只能在空页面上补位）。
- **提前预热**：对话列表出现 800 ms 后，把置顶的前 4 个和最近的 8 个对话的副本在后台读进内存，所以常点开的对话都是同步命中。
- **Android 内存缓存**：新增按文件路径、按字节数限额的 LRU（总共 3 MB，单个超过 1 MB 不缓存）。`save` 写完后把规范化后的结果放回内存，`remove` / `clear` / `prune` 同步清掉，不会读到已删除的副本。
- **iOS**：沿用已有的 `NSCache`（内存告警时清空），新增 `cached` / `load` / `prewarm`；预热放在单独的小视图 `ThreadCacheWarmer` 里，列表页 body 不因此读取全部对话（PM-374）。

## 验证

- Android：`ThreadCacheTest` 新增 3 个用例（保存后内存命中、预热把磁盘副本读进内存、清空文件夹后内存也清空），mac2 上 `me.yetone.alma.chat.*` / `me.yetone.alma.threads.*` 单测和 `assembleDebug` 通过。`ChatFlatListTest` 的一条断言在 origin/main 上同样失败（`ChatView.kt` 已改成分段 `items`），与本次无关。
- iOS：`ThreadCacheTests.testACopyOnlyOnDiskIsReadOffTheMainThread`：副本只在磁盘上时，`ThreadModel` 构造后消息为空（没有在主线程读文件），随后从后台读入显示，Mac 答复后照常收敛；预热后 `cached` 命中。原有的"先显示副本，Mac 答复后收敛"、"Mac 上已删除则丢弃副本"等用例照常通过。

## 教训

- 点击到动画开始之间的那一帧里不能有 I/O 和解析。"先显示缓存"要么来自内存，要么异步补上；需要磁盘的就提前在空闲时预热。
- 第一次读取（冷进程、冷文件）的耗时是后续的好几倍，测量要包括它。
