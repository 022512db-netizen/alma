# Postmortem: iPhone Duo 展开横握时，远程桌面全屏页打开后自己关掉

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-361 |
| **严重级别** | P1：Duo 上无法进入远程桌面全屏 |
| **影响范围** | iOS 远程桌面：在聊天列表或 Agent pane 打开的 Computer 页上点"全屏"；在 iPhone Duo 展开横握、"适配手机屏幕"打开（2048×916）时必现 |
| **与 PM-350 的关系** | 同一类问题，换了一个位置复发 |

## 事故描述

点"全屏"后，全屏页从底部升起（顶部条、鼠标板布局都已出现），约半秒后**瞬间消失**：没有下滑动画，又回到 Computer 页。每次都这样（用户录屏，2026-12-01 04:35）。

## 根因

PM-350 只把"控制"选择窗挪进了页面自己的视图树，全屏页仍然是系统呈现，挂在同一条链的末端：

```
ThreadsView（Duo 上在 DuoHome 的列表列里）/ AgentPaneView
  └─ .pageSheet(item:)  → Duo 展开时是 .fullScreenCover
       └─ ComputerSheet → ScreenLiveView
            └─ .fullScreenCover(isPresented: $fullScreen)  ← @State
                 └─ ScreenFullView
```

全屏页一盖上来，Duo 的列表列就被盖住了，它的 size class 会短暂读成 compact。同时，适配手机屏幕会让 Mac 端重设虚拟显示器的分辨率，链上的视图因此重建。`ScreenLiveView` 被重建后，`@State fullScreen` 回到 `false`，系统就把 cover 直接拆掉，不走 dismiss 动画。ad5b35fb1 里 jym 的日志已经显示过"全屏页消失 18ms 后又出现"，说明重挂载早就在发生。这次状态也一起丢了，所以全屏页不再回来。

## 修复（结构性）

沿用 PM-350 的做法，全屏页也不再挂在呈现链末端：

1. 全屏页的状态（是否显示、是否由折叠打开、手部进度、铰链状态、画面位置、底下画面是否隐藏）从 `ScreenLiveView` 的 `@State` 挪到 `ScreenLiveModel.fullPage`。视图重建不会再把它清掉。只有当没有任何页面持有这个 model 超过 1.5 秒（页面真的关了）时才重置。
2. `PageSheet` 以 cover 形式呈现时，注入 `pageSheetFillsScreen`。此时 `ComputerSheet` 已经占满整个屏幕，所以它在自己的视图树里用 overlay 画出全屏页（`ScreenFullPageCover`），不再呈现新的 cover。打开时用 ease-out 从底部升起，关闭更快；由折叠打开时没有动画。
3. 以 sheet 形式呈现时（普通 iPhone、工作区），仍然用系统 `.fullScreenCover`，但绑定的是 model 上的状态。
4. 全屏页以 overlay 形式画出时：底下页面的 `HardwareKeyCatcher` 先拿掉，由全屏页的 catcher 接管键盘；全屏页关闭后再放回，重新成为 first responder。配色用 `.environment(\.colorScheme, .dark)`，不用 `preferredColorScheme`，以免影响底下的页面。
5. UI 测试 `ScreenFullStaysUITests`：在横握、适配手机屏幕的条件下打开全屏，断言 4 秒内一直存在。其中一个用例让列表反复在 compact 和原值之间切换，并以每秒 10 次的频率重绘。DEBUG 包里，就地画出的全屏页带一个看不见的标记 `screen.fullInPlace`，测试会打印走的是哪条路径。

### 验证的局限

模拟器没能复现这个 bug：旧代码在 iPhone Duo、iPhone 17 Pro、iPad 模拟器上都能通过同样的测试（与 PM-350 一样，真机上才会出现）。另外，iPhone Duo 模拟器没有铰链，内屏 466×678pt 也转不成横屏，所以"Duo 展开横握"这一条在模拟器上走不到。实际跑过的：

- iPad 模拟器横屏：Computer 页以 cover 形式呈现，全屏页就地画出（`in place = true`），4 个用例全部通过，截图与旧代码一致；
- iPhone Duo 竖握、iPhone 17 Pro 横竖屏：仍然是系统 cover，全部通过；
- 其余 Screen UI 测试在新旧代码上结果相同。

最终要以真机 Duo 为准。

## 教训

- PM-350 的教训适用于这条链上的所有呈现，不只适用于当时出问题的那一个。修一类问题时，要把同一条链上的同类呈现一起改掉。
- 需要稳定存在的页面状态，放在比视图寿命长的 model 上。
