# Postmortem: 别的 agent 状态每变一次，打开的 agent 对话页就整页重算一次

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-381（接 PM-380） |
| **严重级别** | P2：Mac 上有 agent 在干活时，herdr 状态大约每秒变一次，每次都让打开的 agent 对话页和对话内容整页重算，主线程多花约 10 ms（模拟器上），超过 120 Hz 一帧的 8.3 ms，滚动或输入时表现为每秒一顿 |
| **影响范围** | iOS 和 Android 的 herdr agent 对话页（`AgentPaneView`），以及它里面的对话（`AgentChatView`） |
| **来源** | 用户反馈："手机端的各种页面切换特别卡顿，每次点个按钮都会卡一下"，2026-12-21 |

## 根因

`AgentPaneView` 在页面主体里直接读整个 herdr 状态快照：

```swift
.onChange(of: agentsHere?.snapshot.pane(paneID), initial: true) { … }
if let agents = agentsHere, let pane = agents.snapshot.pane(paneID) ?? held(agents) { … }
.navigationTitle(agents.snapshot.name(of: pane))
TitleCapsule(title: agents.snapshot.name(of: pane), …)
if let ws = agents.snapshot.workspace(pane.workspaceID)?.title { … }
```

在 Observation 下，body 读了 `snapshot`，`snapshot` 一变 body 就重算。快照里装着 Mac 上所有 workspace、tab、pane 的状态，任何一个 agent 的回合标题、最后活动时间、状态变了，快照就是新的。在 HQ 上实测 `/ws/herdr` 60 秒内推来 59 个快照，每个都有变化。

页面重算后又把一个新闭包传给 `AgentChatView`，闭包无法比较，于是对话内容（整段 transcript 的分组、引用、标记计算）也跟着重算。

Android 同理：`AgentPaneView` 顶层读 `agents?.snapshot?.pane(paneID)`，每个新快照都让整个页面的作用域重组，新的 `HerdrPane` 实例传给 `AgentChatView`，后者也跟着重组。

## 发现过程

新增 `AgentPageSnapshotUpdateTests`：Mac 上 480 个 tab，打开其中一个 agent 对话，让其他 pane 的状态变 10 次，统计页面和对话的 body 次数，以及之后主线程的 CPU 时间（快照解析在生产环境不在主线程，不计入）。mac1，iPhone 17 Pro / iOS 27.2 模拟器：

| | 页面 body / 10 次 | 对话 body / 10 次 | 主线程 CPU（10 次合计） |
|------|------|------|------|
| 修复前 | 10 | 10 | 176.0 ms |
| 修复后 | 0 | 0 | 86–97 ms |
| 同样时长，什么都不变 | — | — | 77–91 ms |

修复后，每次变化比静止时只多约 1 ms；修复前约多 10 ms。

## 修复

- iOS：页面用的那一部分（本 pane、它的名字、它的 workspace 标题）通过 `ObservedSelector`（PM-380 引入）从快照里挑出来，组成 `PaneHere`。只有这一部分变了才通知页面。断线时仍显示最后一次的 pane 和名字（`lastPane` / `lastHere`）。
- Android：同样的 `PaneHere`，用 `derivedStateOf` 派生。结果相等时不通知读取方，页面和对话都不再重组。
- 本 pane 自己的变化（状态、回合标题）照常到达页面，测试覆盖了这一点。

## 验证

- `AgentPageSnapshotUpdateTests`：其他 pane 变 10 次，页面和对话 body 都是 0 次；本 pane 的回合标题变了，页面会重算。亮色和暗色截图中，标题胶囊（名字、工作中、workspace、agent 图标）显示正常。
- iOS：`HerdrChatGoneTests`、`HerdrChatDesignTests`、`AgentChatBusyTests`、`HerdrFleetTests`、`HerdrGoalTests`、`AgentDockTests`、`HerdrSnapshotDeltaTests`、`ChatPageListUpdateTests` 共 49 个测试全部通过。
- Android：`me.yetone.alma.agents.*` 单测通过，代码编译通过；`AgentLaunchTest` 有 1 个失败，原因是 `android.util.Log` 没有 mock（L10n 加载），与本改动无关。

## 教训

- 和 PM-380 一样：大页面的 body 里只要读了"全局大状态"，就订阅了它的全部变化。herdr 快照这类每秒都变的状态尤其要注意，页面只该订阅自己那一小部分。
- 测试夹具里的 `Date.now` 会让"没变的东西"每次都变，第一次测量时修复看起来无效，其实是夹具的问题。性能测试的夹具要固定时间。
