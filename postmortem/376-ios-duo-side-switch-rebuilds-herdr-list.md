# Postmortem: iPhone Duo 上 Alma ↔ herdr 切换，每次都先把 herdr 整个列表重建好几遍才开始滑

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-376（接 PM-331、PM-371、PM-374） |
| **严重级别** | P1：Duo 用户在两边之间来回切，每次点完都要先卡半秒才开始滑，滑动过程也只有几帧 |
| **影响范围** | iOS iPhone Duo（右侧导轨上的 Alma / herdr 切换）；手机的同一个 SidePager 也有部分同类问题 |
| **来源** | 用户录屏反馈："切换起来太卡太卡太卡了"，2026-12-21 |

## 根因

Duo 上 `pickSide` 改的是 `ThreadsView` 的 `path`（`inAgents = path.first == AgentRoute.home`），所以每次切换 `ThreadsView.body` 都要跑好几遍：path 变化、右侧详情栏换栈、动画开始、`DuoHome` 重新设置 `rootView`。每跑一遍，herdr 那一栏也跟着从头算一遍。在 mac1 上把 600 条对话和 480 个 herdr tab 放进窗口，用 `_printChanges()` 加 `sample` 定位到下面几处，每处都会让 `AgentsHomeView` 把所有行重建一遍：

1. **选中状态的 Binding 每次都是新的**：`agentsColumn` 用 `.environment(\.agentSidebarSelection, agentSelection)` 传选中项，而 `agentSelection` 是计算属性，每次都新建一个 `Binding`，SwiftUI 无法判断它是否相等，于是 `ThreadsView.body` 跑一次，herdr 列表的 body 就跟着跑一次，每次切换要跑 6 到 7 遍。手机上 `SidePager` 的 herdr 页在 environment 里塞了四个新闭包，问题相同。
2. **`isActive` 在点击那一刻翻转**：herdr 列表隐藏时会冻结快照（`AgentsFrozenState`），翻成 active 时要重新索引、重建所有行和工具栏菜单。这些都发生在点击之后、滑动开始之前。
3. **取消的计时任务又改了一次 `clock`**：`.task(id: isActive)` 里写的是 `try? await Task.sleep(30s); clock = .now`。任务被取消时 sleep 立刻抛错并被 `try?` 吞掉，接着还是执行了 `clock = .now`，所以每次切走都会多重建一次。
4. **值没变也写 `lastAgentPage`**：`onChange(of: path)` 每次都给这个 `@AppStorage` 赋值，即使值相同也会写一次 UserDefaults，通知 App 里所有的 `@AppStorage`。herdr 列表里有十几个 `@AppStorage`，于是又多重建一次。
5. **每一行都提前搭好菜单**：`tabRow` 的 `swipeActions` 和 `contextMenu` 在建行时就把菜单内容全部构建出来，`snoozedPanes` / `waiting` 每行都要遍历整个快照。工具栏菜单里 `Image(agent.menuImage)` 每次重建都要查一次 asset catalog（`resolveNamedImage`）。
6. **Duo 的 herdr 栏没有保持常驻**：`pickSide(.herdr)` 在 Duo 上不设 `herdrWarmed`，只有当 herdr 设置为显示时，`.task` 预热才会设。如果没预热，切回 Alma 时 herdr 栏被拆掉，下次切过去再整个建一遍。

## 修复

- **`Stable`**（`ThreadsView.swift`）：一个 Equatable 的包装 View，只在 key 变化时才重跑内容。Duo 的 herdr 栏 key 是 `[active, 选中 id]`，手机的 key 是 `[active, showToolbar, headerInPage]`，加 `.equatable()`。闭包和 Binding 不再参与比较。
- **`duoHerdrLive`**：Duo 上 herdr 栏的 active 等滑动落定后（350ms，`Motion.snappy` 已经在 1px 以内）再翻转，点击那一刻只移动 pager。第一次切过去之后把 `herdrWarmed` 置为 true，herdr 栏保持常驻。
- **计时任务**：改成 `while (try? await Task.sleep(...)) != nil { clock = .now }`，取消后不再赋值。
- **`lastAgentPage`**：值有变化才写。
- **`Deferred`**：行的 `swipeActions` / `contextMenu` 内容放进一个自定义 View，显示时才构建。
- **`AgentsFrozenState.index`**：snoozed / waiting 每次渲染只算一次，结果存成字典，每行直接查；隐藏时 waiting 保持冻结。
- **`AgentKind.menuIcon`**：菜单里的 agent 图标缓存成 `UIImage`。

## 验证

`DuoSideSwitchCostTests.testSwitchingSidesIsQuick`（mac1，iPhone Duo / iOS 27.2 模拟器，Debug，600 条对话 + 480 个 tab，`phone.use = both`）：通过 DEBUG 钩子 `app.devSideRequest` 调用真实的 `pickSide`，来回切 5 次，测量点击到提交完成的耗时：

| 方向 | 修复前（中位） | 修复后（中位） |
|------|------|------|
| → herdr | 587 ms（最长一帧约 377 ms） | 10.5 ms |
| → Alma | 172 ms | 11.5 ms |

现在每次切换，herdr 列表只在滑动落定后重建一次。测试断言两个方向的中位耗时都低于 150 ms。

`HerdrRowMenusUITests`：在 herdr 夹具上验证长按菜单（Pin / Rename / …）、左滑（Archive / Pin / Close）、右滑（Handled / Later）和 New Tab 菜单里的 agent 图标都还在，截图核对过。

相关单测（Duo*、Agents*、Agent*、Herdr*、Side*、Bots*、ThreadNavigation*、Phone*，共 314 个）全部通过，只有 `HerdrSleepSettingTests.testChoices` 失败；它测的是睡眠设置的选项文案，本次没有改动相关代码。

## 教训

- 传给子视图的 `Binding` 或闭包如果每次 body 都新建，SwiftUI 就无法跳过子视图，父视图跑几遍，子视图就跟着全量跑几遍。重的子视图要包进 Equatable，key 里只放它真正显示的值。
- 把一个重视图从冻结切到活跃这类代价高的状态翻转，不要放在动画的第一帧：先让动画走，落定后再翻。
- `try? await Task.sleep` 吞掉了取消，后面的代码照常执行。循环里要用 sleep 的结果来决定是否继续。
- `@AppStorage` 赋相同的值也会写 UserDefaults，并通知所有观察者。高频路径上要先比较再写。
- 用 `_printChanges()` 数清楚每次交互到底让重视图跑了几遍，比只看采样里的热点更快找到根因。
