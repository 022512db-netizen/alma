# Postmortem: iOS 每打开一个对话都新建一个远程屏幕模型，它的通知监听从不注销

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-386（接 PM-385） |
| **严重级别** | P3：每次打开对话，iOS 都会新建一个 `ScreenLiveModel`（远程屏幕），并注册 5 个系统通知监听（设置变更、键盘、前后台），而大多数对话从不打开屏幕。监听用的是 block 形式，没有任何地方注销。此后每次写设置（打开对话本身就会写一次已读记录）、每次键盘移动，所有还活着的屏幕模型都会跑一遍监听，各自去读一次设置 |
| **影响范围** | iOS 对话页的打开；打开过的对话越多，每次写设置、弹键盘时要跑的监听越多 |
| **来源** | 用户反馈："手机端的各种页面切换特别卡顿，每次点个按钮都会卡一下"，2026-12-21 |

## 根因

1. **`WorkspaceModel` 在初始化时就创建 `screen = ScreenLiveModel(app:)`。** `ThreadModel` 每次创建都会带一个 `WorkspaceModel`。页面关闭后模型会释放（`dropThreadModel`），再打开就重新创建，于是每次打开对话都新建一个屏幕模型。实际上只有屏幕画中画、全屏和 Workspace 的 Screen 页才会用到它。
2. **`ScreenLiveModel.lifeObservers` 只注册，不注销。** `addObserver(forName:object:queue:using:)` 返回的 token 必须手动 `removeObserver`，否则 block 会一直挂在 NotificationCenter 上。模型没有 deinit，也没有地方注销这些监听。
3. **设置变更监听里先读设置。** `syncPhoneDisplay()` 的 guard 先读 `Self.fitPhone`（`UserDefaults.object(forKey:)`），然后才判断有没有连接。刚写完设置时读设置并不便宜。打开对话时 `markReplySeen` 会写一次已读记录，每个活着的屏幕模型都要读一次。

## 发现过程

新增仅用于采样的测试 `ThreadNavigationCostTests.testSampleChatOpens`：2000 个对话的列表，先把 12 个对话各打开一次，然后在测试写出标记文件时开始 `sample`（避免采到启动和准备数据的阶段），连续打开 150 次，每次间隔 0.2 s。在 mac1 的 iOS 模拟器上运行，用的是 Debug 包。

打开对话时，主线程上 Alma 自己的代码里排在前面的是：
- `markReplySeen` 145 个样本，其中写 UserDefaults 后发出的设置变更通知占 54 个；
- 通知里几乎全部是 `ScreenLiveModel` 的设置变更监听 → `syncPhoneDisplay` → 读 `fitPhone`；
- `ThreadModel` 的创建里，`WorkspaceModel` 新建屏幕模型也占了一部分。

## 修复

- `WorkspaceModel.screen` 改为 `lazy`（`@ObservationIgnored`），第一次显示屏幕时才创建。所有用到它的地方（画中画、全屏、Workspace 的 Screen 页）本来就是在显示时才读。
- `ScreenLiveModel` 的监听 token 放进 `ObserverTokens`。它的 deinit 会注销所有 token，所以模型释放时，监听也一起移除。
- `syncPhoneDisplay()` 先判断 `connected`、`bound`，再读设置。没有连接的模型收到设置变更时，什么都不读。

## 验证

同一套采样，修复前后各一次（mac1 负载不同，主线程总样本数不可比，只比较各函数的样本数）：

| | 修复前 | 修复后 |
|------|------|------|
| `ScreenLiveModel`（任何帧） | 52 | 0 |
| 设置变更通知的派发（`_CFXRegistrationPost`） | 54 | 4 |
| `markReplySeen` | 145 | 114 |
| 采样期间新建 `ScreenLiveModel` | 有 | 无 |

`markReplySeen` 剩下的主要是写 UserDefaults 本身（每次不到 1 ms），这次没有改。

- 新增 `ScreenObserversTests`：`ObserverTokens` 释放后，监听不再被调用；`WorkspaceModel` 释放后，它的屏幕模型也随之释放。
- `ScreenPhoneFitTests`（15 个）、`ChatPageListUpdateTests`、`ThreadNavigationCostTests` 全部通过。
- 没有改动界面，画中画和全屏仍然在显示时读取 `workspace.screen`。

## 教训

- `NotificationCenter.addObserver(forName:...)` 的 block 监听不会自动注销。token 要和持有者同生命周期：放进一个会在 deinit 时注销的容器里。
- 每打开一次页面就创建一次的模型，里面不要急着创建重量级的子模型（有 socket、监听、计时器的那种）。只在显示时才用的子模型，用 `lazy` 创建。
- 监听设置变更的回调会因为任何一次设置写入被调用，所以回调里先做便宜的判断，再读设置。
