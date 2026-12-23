# Postmortem: iOS 手机上切换 Alma / herdr 标签、打开 agent 对话时，两边的整张列表都要重建

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-393（接 PM-392） |
| **严重级别** | P2：手机上每次点底部标签栏切到 herdr 或切回 Alma，herdr 的 agent 列表都会整张重建（480 个 tab 时每次都要构建全部行），Alma 的对话列表也跟着重建。打开或关闭 agent 对话时也一样。点一下就卡一下 |
| **影响范围** | iOS 手机（Alma 和 herdr 两个标签都开着时）：标签切换、从 herdr 列表打开 agent 对话及返回。Duo 的左右切换也会因为第 3 条受益 |
| **来源** | 用户反馈："iOS 的页面切换也测一下"，2026-12-23 |

## 根因

1. **当前标签和 herdr 的导航栈是 `ThreadsView` 的 `@State`。** `phoneSide` 和 `herdrPath` 一变，`ThreadsView` 的 body 就会重跑。这个 body 构建 Alma 的整张对话列表，所以切一次标签、推一个 agent 页面，Alma 列表都要重建一遍。
2. **打开 agent 对话时会立刻写 `@AppStorage("launch.lastAgentPage")`。** 写 UserDefaults 会通知所有 `@AppStorage` 视图（PM-376），又让 `ThreadsView` 多跑一次。
3. **herdr 列表在 `isActive` 每次变化时都整张重建。** PM-382 的"保留上次构建的列表"只在被对话页盖住时生效。切到别的标签时，列表会按 `active: false` 重建一次；标签栏动画结束后还会再重建一次；切回来时又按 `active: true` 重建。这张列表的每个 `ForEach` 元素会产出数量不定的行（tab 行加上它下面的 agent 行），所以 List 每次都得把所有元素算一遍，不能只算屏幕上的那几行。
4. **`sidebarSettings` / `sidebarAddMac` 这两个环境值是闭包。** 闭包没法比较，SwiftUI 每次传递环境都认为它们变了。一次标签切换里环境会传递三四次，herdr 列表的 body 也就跟着重跑三四次。
5. **`swarmNest` 每构建一次列表会被调用 9 次。** 每次都要遍历所有 tab。
6. **把"body 又跑了一遍"当成"列表过期"。** 列表保留期间，只要 body 重跑且标签没切换，就把保留的列表标为过期。但推入或关掉一个页面、切一次标签，SwiftUI 都会让 body 跑两三遍（trace 里只有 `@self changed`），列表用到的东西其实一样没变。结果每次返回都要整张重建一次：打开/返回 16 次重建了 29 遍，数据只变了 6 次。反过来，body 直接交回保留的列表时不读那些 `@AppStorage`，在 Alma 标签下改了排序，SwiftUI 不会重跑它，切回来列表还是旧的顺序。
7. **列表在屏幕上时，body 每跑一遍就整张重建一次。** 保留的列表原来只在屏幕外、被盖住或刚切回来的 0.45 秒内使用。SwiftUI 多出来的那一遍如果晚于 0.45 秒才到，或者 App 里任何地方写了一次 UserDefaults（会通知所有 `@AppStorage` 视图），正在看的列表就会白白重建。

## 发现过程

新增 `PhoneSwitchSampleTests`：600 个对话，480 个 herdr tab，iPhone 17 Pro 模拟器（iOS 27.2，mac2）。测试来回切换标签 16 次、打开和返回 agent 对话 16 次，同时用 `sample` 采集主线程。

- 标签切换：`AgentsHomeView` 的行闭包、`tabRow`、`leadPane`、`swarmUnder` 和 `ForEachChild.updateValue` 合计约占主线程忙碌时间的一半。
- 打开 agent 对话：`ThreadsView.rows` 和 `groupedRow`（Alma 的对话列表）排在最前面。

## 修复

- 新增 `PhoneTabsNav`（`@Observable`），保存手机当前的标签和 herdr 的导航栈。`ThreadsView` 只负责写入，不在 body 里读取。读取它的只有 `SideTabs` 和新的 `PhoneHerdrStack`，所以切标签、推页面都不会再让 `ThreadsView` 和 Alma 列表重跑。
  - **更正（PM-394）**：这一条当时只对推页面成立。`ThreadsView` 的 body 里写了 `$phoneTabs.side`，创建绑定时就会读一次当前标签，所以切标签时它仍会重跑。PM-394 才修好。
- `SideTabs` 在 init 时就把两个标签页构建好并保存下来，在自己的 body 里读 `side`，标签变化时只重跑它自己。
- herdr 的导航栈、`agentsListCovered` 和标签栏的显隐都移进 `PhoneHerdrStack`。`lastAgentPage` 先记在内存里，App 进入后台时才写入 UserDefaults，启动时恢复上次页面的功能不变。
- `AgentsHomeView`：
  - 不在屏幕上时直接交回上次构建的列表，不再重建。
  - 切回来时先显示保留的列表，0.45 秒后再补上变化。如果这段时间里列表读取的内容都没变（由 `withObservationTracking` 判断），就不重建。
  - 保留的列表显示期间如果有数据变化，会立刻重建一次。
- `sidebarSettings` / `sidebarAddMac` 改用 `SidebarAction`：它包装闭包，并且任意两个实例都相等。这两个动作只修改生命周期更长的 `@State`，所以旧闭包依然可用。修改后，一次切换只重跑一次 body。
- `swarmNest` 每次构建只计算一次。
- 新增 `drawnFrom`：列出列表绘制时用到的全部设置、状态和传入值。body 每次都读它（所以 SwiftUI 会一直跟踪这些依赖），保留的列表只有在它与构建时不同，或 `withObservationTracking` 报告数据变化时，才算过期。试过把 `onBack` 换成 `SidebarAction`、给 `AgentsHomeView` 加 `.equatable()`，都没能拦住多出来的那一遍，已撤回。
- `pin` 是元组，写入相同的值（手机上永远是 nil）也算变化，列表首次显示时会多建一遍。现在只在不同时才写。
- 列表在屏幕上时也用同一套判断：`drawnFrom` 没变、`withObservationTracking` 也没报告变化，就直接交回现有的列表。
  - 变化通知改为在主线程上同步处理，不再放到下一轮 `Task`。放到下一轮就脱离了 `withAnimation` 的事务，折叠分组会没有动画。
  - 每次构建有编号，旧的那次构建留下的监听不会再把新列表标为过期。

## 验证

同一套采样（debug 构建，`sample` 运行 20 秒，mac2），修复后一栏是最终版本。采样时 mac2 上还有别的测试在跑（12 核，负载 19–23），耗时只能看量级，重建次数不受负载影响：

| | 修复前 | 修复后 |
|------|------|------|
| 标签切换时主线程的忙碌样本 | 5027 | 3773（−25%） |
| 打开/返回 agent 对话时主线程的忙碌样本 | 7632 | 2256（−70%） |
| 切到 herdr，提交耗时 / 最长一帧（中位数） | 586 / 24 ms | 148 / 27 ms |
| 切回 Alma，提交耗时 / 最长一帧（中位数） | 479 / 536 ms | 182 / 265 ms |
| 打开 agent 对话，提交耗时 / 最长一帧（中位数） | 423 / 415 ms | 177 / 268 ms |
| 返回，提交耗时 / 最长一帧（中位数） | 181 / 119 ms | 91 / 41 ms |
| 切换标签 16 次，herdr 列表的整张重建 | 每次 1–2 遍 | 屏幕外 0 遍，屏幕上 2 遍（数据变化 1 次） |
| 打开/返回 agent 对话 16 次，herdr 列表的整张重建 | 29 遍（只修 1–5 条时；数据变化 6 次） | 屏幕外 0 遍，屏幕上 2 遍（数据变化 1 次） |

离每帧 8.3 ms 还有距离。标签切换剩下的样本里，约 21% 是按名字查找图标，见 PM-394。

**更正（PM-394）**：这里原先写的是"反复查找标签栏的 herdr 图标"，不对，查的是"新建标签页"菜单里每个工作区一个的文件夹图标。

剩下的耗时主要是 UIKit 自己的标签切换（`UITabBarController` 把视图移进或移出 window，约占 300 个样本）和 Core Animation 提交。

- 新增 `PhoneTabSwitchTests`：来回切 4 次，herdr 列表不在屏幕上时一次都不重建；切回来时只在有数据变化时才重建；在 Alma 标签时 herdr 数据或列表的排序设置有变化，切回 herdr 后列表会补上；打开/返回 agent 对话 4 次，数据没变就不重建，变了返回后会补上；在屏幕上时，写无关的设置不重建，改分组方式或 herdr 数据变化会立刻显示。
- 这个测试在合并最新 main 后失败过一次（重建 2 遍，上限 1 遍）。最可能的原因是第 7 条，加上前一个测试的窗口只隐藏、没有释放，它里面的列表也在计数。两处都改了，之后重跑通过；失败的那一次没有单独追踪确认。
- `AgentPageSnapshotUpdateTests.testOtherAgentsChangingDoesNotRedoTheListUnderTheChat` 在清空过的模拟器上失败。在全新模拟器上，main 加折叠修复（不含本次修改）同样失败：测试没有设置"这台手机用 herdr"，一直靠模拟器里残留的设置才有 herdr 标签。现在由测试自己设置并还原。
- `AgentPageSnapshotUpdateTests`、`ThreadNavigationCostTests`、`EffectsPrefsTests`、`PhoneUseShownTests` 都通过。
- `DuoSideSwitchCostTests` 在非 Duo 模拟器上强制使用 Duo 布局时，修复前（593/225 ms）和修复后（688/265 ms）都超过 150 ms 的阈值，这是原来就有的问题，与本次修改无关。

## 教训

- 页面切换用的状态（当前标签、导航路径）不要放在构建大列表的视图里。应放进一个可观察对象，只让真正需要的子视图读取。
- 容器视图（如 `SideTabs`）接收内容时应保存已构建好的视图，不要保存闭包再在 body 里调用。否则容器自己的状态一变，内容就会跟着重建。
- 不要把裸闭包放进环境值，它每次都会被当成新值，读取它的视图会跟着环境的每次传递重跑。需要传动作时，用一个 Equatable 的包装类型。可以用 `Self._printChanges()` 查是哪个依赖导致重跑。
- "离开屏幕时重建一次"看起来不贵，但 List 的 `ForEach` 元素如果产出数量不定的行，每次都要把所有元素算一遍。
- body 重跑不等于内容变了。缓存要不要作废，应比较它实际用到的输入，不能看"又被调用了一次"。同时，直接交回缓存的那条路径也必须读一遍这些输入，否则 SwiftUI 不再跟踪它们，真变了也不会通知。
- 非 Equatable 的 `@State`（元组、闭包）每次赋值都算变化，赋值前先自己比较。
- 用 `withObservationTracking` 自己触发重绘时，通知要在 `onChange` 里同步处理，否则会丢掉这次变化自带的动画。
- 用全局计数器做断言的测试，结束时要释放窗口（`rootViewController = nil`），只隐藏的话里面的视图还会继续计数。
- 测试依赖的设置要由测试自己写入并还原。靠模拟器残留的设置通过的测试，换一台新模拟器就会失败，还会被误认为是新改动引入的问题。
