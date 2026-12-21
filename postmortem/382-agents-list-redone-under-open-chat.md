# Postmortem: 打开 agent 对话后，压在下面的 agents 列表仍随 herdr 每次变化整页重算

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-382（接 PM-381） |
| **严重级别** | P2：Mac 上有 agent 在干活时，herdr 状态大约每秒变一次。打开一个 agent 对话后，压在下面、看不见的 agents 列表每次都要整页重算，480 个 tab 时每次约多 200 ms 主线程（模拟器，mac1 高负载下）。对话页滚动、输入、返回时表现为一顿一顿 |
| **影响范围** | iOS 和 Android 的 herdr agents 列表（`AgentsHomeView`）：手机上从列表推入 agent 对话时，以及 SidePager 的 herdr 一侧 |
| **来源** | 用户反馈："手机端的各种页面切换特别卡顿，每次点个按钮都会卡一下"，2026-12-21 |

## 根因

PM-381 解决了打开的对话页自己的重算，但列表还压在导航栈下面，SwiftUI 不会因为它看不见就停止更新它。列表有三层读到了实时的 herdr 快照：

1. **列表 body**：读 `fleet.snapshot` 做分组、排序、计数。任何一个 pane 变了，整页重算。
2. **每一行**：`tabRow` 里调 `fleet.pr(for:)`、`landed(for:)`、`isReadDone(_:)`、`rowOngoing(for:)`。这些方法内部用 `AgentsModel.snapshot.panes(in: tab)` 找 tab 的 pane，于是每一行（`ForEach` 的子节点）都单独订阅了整个快照。即使列表 body 不重算，快照一变，几百行也会各自重算。一次测量中，10 次更新共计约 3600 × 4 次行级读取。
3. **弹窗修饰器** `TabDialogs`：两个 `.onChange(of: snapshot.tabs.map(\.id))` 用来在 tab 被关掉时收起重命名、关闭弹窗。即使没有弹窗，它们也每次都读快照，并把 480 个 id 拼成数组比较。

## 发现过程

在 `AgentPageSnapshotUpdateTests` 中新增 `testOtherAgentsChangingDoesNotRedoTheListUnderTheChat`。测试场景：Mac 上 480 个 tab，从 `ThreadsView` 推入其中一个 agent 对话，然后让其他 pane 变 10 次。测试统计列表 body 的次数和主线程 CPU。

列表 body 冻结后仍有大量开销。用 `sample` 抓栈，再临时给 `AgentsModel.snapshot` 的 getter 记调用栈（只用于调试，未提交），才找到第 2、3 层。

mac1 上 iPhone 17 Pro / iOS 27.2 模拟器的测量结果如下。mac1 负载很高（load 75–230 / 18 核），CPU 数字有噪声，body 次数是确定的。

| | 列表 body / 10 次 | 主线程 CPU（10 次合计） | 同样时长静止 |
|------|------|------|------|
| 修复前 | 10 | 2210 ms | 107 ms |
| 只冻结列表 body | 0 | ~570 ms | ~165 ms |
| 再去掉行级、修饰器的快照读取 | 0 | 97–146 ms | 170–195 ms |

修复后，更新带来的开销已落在静止时的噪声范围内。

## 修复

- **列表被盖住时冻结**：新增环境值 `agentsListCovered`。`ThreadsView` 根据导航路径算出列表上面是否压着页面，不依赖 `onAppear`/`onDisappear`，因为一次性设置 `[home, p3]` 时，中间那页根本不会触发这两个回调。列表被盖住时，`AgentsHomeView` 直接返回上一次构建的 `AnyView`，body 不读任何实时状态。回到列表后，先显示冻结内容，0.45 秒后再追上最新状态，避免返回动画期间整页重算。
- **行级查找改用列表正在显示的快照**：`AgentFleet.pr/landed/isReadDone/rowOngoing(for:in:)` 和 `swarmUnder(in:)` 从传入的快照取 tab 的 pane，再到各自电脑的 PR、landed、ongoing、readDone 字典里查找。这些字典本身仍然实时观察，所以 PR 或 goal 变化照常更新到行上。多台电脑合并时，`swarmUnder` 仍使用各自的实时快照，这种情况较少。
- **`TabDialogs`**：只有在对应弹窗打开时才读取快照的 tab 或 workspace id。

## 验证

- `AgentPageSnapshotUpdateTests`：对话页下的列表在 10 次更新中 body 为 0 次；回到列表后，下一次更新会重算列表。只剩对话页自己的 `ObservedSelector`（PM-381）在读快照。
- `AgentsPathTests`、`HerdrFleetTests`、`HerdrLandedTests`、`HerdrGoalTests`、`AgentAttentionTests`、`AgentStepsHeldTests`、`ThreadNavigationCostTests`、`ChatPageListUpdateTests`、`DuoSideSwitchCostTests` 共 55 个测试，0 失败（3 个按条件跳过）。
- 回到列表后的亮色、暗色截图正常：分组、需要输入标记、工作中的变暗行、筛选胶囊都显示正确。

## Android

Android 的情况相同。`NavStack` 会让所有层一直保持组合，只是被盖住的层不画出来。列表 body 通过 `app.agentFleet()` 读各台电脑的 `AgentsModel.snapshot`，行上的 `agents.pr/landed/isReadDone/goalLoop` 也各自读快照。所以对话页打开时，herdr 每变一次，下面的列表就整页重组一次。

已有的 `isActive=false` 冻结（双栏宿主在屏幕外时用）会把 `agents` 置空，丢掉置顶排序和行上的标记，所以不能直接套用到这里。

修复：
- `AgentFleet` 新增 `held` 参数，按电脑保存快照。所有基于快照的读取都通过 `snapshotOf(m)`，包括 `snapshot`、`mirrored`、`needsYou`、`doneUnread`、`swarmUnder`，以及行级的 `pr/landed/isReadDone/goalLoop`。行级读取改用 `AgentsModel` 新增的 `among:` 变体，只从这份快照取 tab 的 pane。
- `AgentsHomeView` 新增 `ListHold`。`LocalLayerActive` 在一个独立的小 composable（`ListHoldProbe`）里读，所以盖上和揭开本身不会让列表重组。被盖住时，列表用上一次显示时的快照；PR、已读、置顶、目标、静音这些字典仍然实时读。回到最上层后，先等 0.45 秒（返回动画结束），再切回实时快照。

验证（`AgentsListHeldTest`，mac1 上的 Pixel 9 / API 35 模拟器，480 个 tab，10 次 herdr 变化）：

| | 列表 body / 10 次 | 主线程 CPU（10 次合计） |
|------|------|------|
| 列表在最上层（实时） | 10 | 805 ms |
| 被对话页盖住 | 0 | 185 ms |

被盖住期间改的 tab 名字，回到列表后能显示出来。亮色、暗色截图中，分组、需要输入标记和工作中的变暗行都正常。`me.yetone.alma.agents.*` 单测全部通过，只有 `AgentLaunchTest` 1 个失败：`android.util.Log` 没有 mock，修复前就存在，与本改动无关。

## 教训

- 导航栈下面的页面不会自动停止更新。被盖住的大页面要显式冻结，而且要从路径判断是否被盖住，不能靠 `onDisappear`。
- 冻结 body 还不够。`ForEach` 的每个子节点、`ScrollViewReader` 的内容、修饰器的 body 都是独立的观察节点。辅助方法里只要顺手读了 `model.snapshot`，每一行都会订阅整个快照。行级的计算应当接收父视图传下来的数据，而不是自己去读全局状态。
- 找不到谁在读的时候，给被观察属性的 getter 临时记调用栈，比读代码或看 `sample` 快得多。
