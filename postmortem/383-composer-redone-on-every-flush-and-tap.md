# Postmortem: Android 对话页的输入框随回复每次刷新、随顶栏按钮整块重组

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-383（接 PM-382） |
| **严重级别** | P2：Android 对话页里，回复流式输出时每 33 ms 一次的刷新都让整个输入框（`ComposerView`，2000 多行的大函数）重跑一遍；点顶栏的 Workspace 打开、关上，输入框也各重跑一次。回复过程中滚动、点按钮表现为一顿一顿 |
| **影响范围** | Android 普通对话页的输入框（`ComposerView`）及其 ⋯（More）菜单、推理强度菜单 |
| **来源** | 用户反馈："手机端的各种页面切换特别卡顿，每次点个按钮都会卡一下"，2026-12-21 |

## 根因

输入框有两处订阅了它不需要每次都看的状态：

1. **More 菜单的条目从对话页按值传进来。** `ChatView` 调用 `ComposerView(model, chatMenu(showsModel = false))`，每次 `ChatView` 重组都新建一个 `List<MenuItem>`（里面是新的 lambda），参数永远不相等，输入框无法跳过。`ChatView` 本身每次回复刷新都要重组（它读 `model.messages` 给列表），打开 Workspace 等也会让它重组，于是输入框跟着全部重跑。
2. **输入框自己的 body 直接读了 `model.messages`。** `LaunchedEffect(..., model.messages.size)` 的 key、上下文圆环的 `model.messages.isNotEmpty()` 都在输入框自己的重组作用域里读。流式回复每次刷新都会替换整个消息列表，所以即便第 1 点修好，输入框仍被每次刷新失效。改成 `derivedStateOf { model.messages.size }` 也没用：用 `CompositionObserver` 看到失效来源确实是这个 DerivedState，Compose 的条件失效在父级同帧也在重组时并不能挡住它。

## 发现过程

新增 instrumented 测试 `ChatTapCostTest`：40 轮对话，分别测 Attach 菜单、Workspace 面板、标题菜单各开关 5 次，再测静止和 30 次流式刷新。用 `ChatStats` 统计对话页 body、消息行、输入框 body 的次数和主线程 CPU。

随后在测试里临时挂上 `CompositionObserver`，记录哪个状态对象让输入框的 `RecomposeScope` 失效（只用于调试，未提交），才定位到第 2 点。

mac1 上 Pixel 9 / API 35 模拟器，debug 包。mac1 负载很高（load 65+/18 核），CPU 数字噪声大，次数是确定的：

| | Workspace 开关 5 次：输入框重组 | 30 次流式刷新：输入框重组 |
|------|------|------|
| 修复前 | 10 | 30 |
| 只改 More 菜单传法 | 0 | 30 |
| 再把消息读取移出输入框 | 0 | 0 |

消息行只有正在写的那一行重组（30 次刷新 30 次），对话页 body 仍每次刷新重组一次（下一步处理）。

## 修复

- **More 菜单按需取条目**：`ComposerView(model, more: () -> List<MenuItem>)`。`ChatView` 用 `rememberUpdatedState` 保存最新的 `chatMenu`，传给输入框的是一个整页生命周期不变的 lambda。`ComposerMoreButton` 只在菜单打开时才调用它，菜单关着时不读任何对话状态。
- **消息读取移出输入框的作用域**：上下文用量的拉取改为 `LaunchedEffect(model, modelId)` 里 `snapshotFlow { (isGenerating, threadId, messages.size) }.distinctUntilChanged().collectLatest`，行为和原来按 key 重启相同；上下文圆环放进独立的小 composable `ComposerContextRingIfMessages`，刷新只重组它。
- **顺手修复**：More 菜单和推理强度菜单用 `focusable = false` 的 Popup（为了不收起键盘），但没有 `BackHandler`。按返回键时菜单不关，而是整页退回。两个菜单都补上了 `BackHandler(enabled = menu.open)`，和 Attach 菜单一致。

## 验证

- `ChatTapCostTest`：Attach、Workspace、标题菜单开关时对话页、消息行、输入框重组都是 0；30 次流式刷新输入框重组 0。返回键能关掉 More 菜单（测试在亮色、暗色两轮各开关一次）。
- 亮色、暗色截图：输入框、上下文圆环、More 菜单（Hand off、Lead mode、Schedule a Send、Remove Duplicate Replies、Rename、Skills）显示正常。
- `me.yetone.alma.chat.*` 单测 48 个测试类，只有 `ChatFlatListTest` 1 个失败：它按源码字符串检查 `items(messages.size, ...)`，origin/main 上的写法已改成 `items(messages.size - start, ...)`，修复前就失败，与本改动无关。

## 教训

- 传给大 composable 的参数里有每次新建的 List 或 lambda，它就永远无法跳过。菜单条目这类只在打开时才用的数据，应传"怎么取"，而不是"取好的值"。
- 大 composable 的 body 里只要读了高频变化的状态（流式消息列表），哪怕只是 `.size` 或 `isNotEmpty()`，整个函数都会跟着重跑。用 `derivedStateOf` 不一定挡得住，应移进 `snapshotFlow` 或独立的小作用域。
- 找"谁让这个作用域失效"，`CompositionObserver.onBeginComposition` 的 invalidationMap 能直接给出状态对象，比读代码快。
