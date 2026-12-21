# Postmortem: Android 每次打开、返回对话，聊天列表所有可见行都重建一遍

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-384（接 PM-383） |
| **严重级别** | P2：手机上从聊天列表点开一个对话、再返回，压在下面的列表每次都要把所有可见行（约 12 行）重新组合两遍，列表的大函数 `ThreadsView` 也整个重跑一遍。这些工作和推入、返回动画的第一帧挤在一起 |
| **影响范围** | Android 聊天列表（`ThreadsView`）在手机上的每一次推入、返回 |
| **来源** | 用户反馈："手机端的各种页面切换特别卡顿，每次点个按钮都会卡一下"，2026-12-21 |

## 根因

列表要让"当前打开的对话"留在视野里：Lead 折叠时不把它折进去，项目筛选时不把它筛掉，"最近五条"之外的也保留着它。为此列表在两处读了导航路径 `path.ids.firstOrNull()`：

1. **`LazyColumn` 的 content lambda 里**（GTD 分组、项目筛选、项目分组各一处）。Compose 在一个 `derivedStateOf` 里运行这个 lambda 来生成 item provider，所以它读到的状态都会成为 item provider 的依赖。每次推入或返回，路径一变，就生成新的 item provider，所有可见行都重新组合。
2. **列表 body 里的 `openIdNow`**：它是三个 `foldLeads` remember 的 key。路径一变，三份折叠结果全部重算，得到的是新对象，`LazyColumn` 的 lambda 也跟着变；读它的 `ThreadsView` 大作用域也被失效。

在手机上，对话打开时列表被整个盖住，这几处保留打开对话的逻辑看不出任何效果，只在列表和对话并排显示（wide）时才有意义。PM-374 已把 `nested()` 移到只随列表变化的 remember 里，但没有发现 content lambda 里的路径读取。

## 发现过程

新增 instrumented 测试 `ListTapCostTest`：600 个对话的列表，依次打开对话、返回、打开设置、返回，各 3 轮。测试在组合上挂 `CompositionObserver`，每次操作统计：

- 有多少个重组作用域被失效、由哪个状态引起；
- 作用域、derived state 各自 lambda 的类名（反射 `RecomposeScopeImpl.block`、`DerivedSnapshotState.calculation`），能直接看出是哪个函数、哪个 `derivedStateOf`。

日志显示，每次打开、返回都有 12 个不同的行作用域被 `LazyListItemProvider` 的 derived state 失效（各两次），列表自己的 `ThreadsView` 大作用域在打开时也会重组。

注意：observer 报出的失效里包括"条件失效"。比如 NavStack 的 `transitioning` derivedState 在动画每帧都会被检查一次，但值没变就会跳过，并不代表真的重组。判断时应看去重后的作用域数，以及失效来源是否真的换了值。

## 修复

- `openIdNow` 只在 wide（列表和对话并排）时取打开对话的 id，手机上为 `null`。
- `LazyColumn` content 里的三处 `path.ids.firstOrNull()` 都改用 `openIdNow`，content lambda 不再直接读路径。

wide 时行为不变；手机上打开的对话本来就盖住列表，返回后路径已为空，与原来一致。

## 验证

mac1 上 Pixel 9 / API 35 模拟器，debug 包，热身后的 2 轮：

| | 修复前 | 修复后 |
|------|------|------|
| 打开对话：被 item provider 失效的行作用域 | 12 | 0 |
| 返回：被 item provider 失效的行作用域 | 12 | 0 |
| 打开对话：`ThreadsView` 大作用域 | 重组 | 不重组 |
| 返回：去重后被失效的作用域 | 19 | 7 |

剩下的是对话页自身的首次组合，以及 NavStack 的动画状态检查。mac1 负载高，CPU 数字噪声大，所以只比次数。

- `ListTapCostTest` 断言打开、返回时行作用域失效为 0；列表的亮色、暗色截图正常。
- `me.yetone.alma.threads.*` 单测 10 个测试类全部通过。

## 教训

- `LazyColumn { ... }` 的 content lambda 不是普通回调，而是在 derivedState 里运行的。里面读的任何状态一变，所有可见 item 都会重建。content 里只应使用 body 里已经算好的值。
- 只为某种布局服务的状态（这里是 wide 时保留打开的对话），在其他布局下应当取常量，不要让它进入依赖。
- `CompositionObserver` 加上反射 lambda 的类名，可以直接回答"这次点击到底重组了谁、因为什么"。
