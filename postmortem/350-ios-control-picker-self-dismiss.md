# Postmortem: iOS 远程桌面"控制"选择窗弹出后自己关掉（反复复发）

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-350 |
| **严重级别** | P1：远程桌面无法切换屏幕或窗口 |
| **影响范围** | iOS 远程桌面：Computer 页（聊天列表 / Agent pane 弹出）和全屏页的"控制"按钮，以 iPhone Duo 和真机为主 |
| **复发次数** | 2026-11-13 至 2026-11-25 之间至少 6 次修复，每次都在真机上复发 |

## 事故描述

点"控制"后，选择窗（显示器 + 窗口网格）从底部升起，大约 0.8 秒后**瞬间消失**，没有下滑动画。再点一次，又是同样的情况。模拟器里的 UI 测试每次都通过，真机上却一直复现（Discord: jym，2026-11-25 的录屏）。

## 根因

选择窗是 SwiftUI 的 `.sheet`，挂在一条很长的 UIKit 呈现链末端：

```
ThreadsView / AgentPaneView
  └─ .pageSheet(item:)   → .sheet 或 .fullScreenCover（随宽度变化）
       └─ ComputerSheet → ScreenLiveView
            ├─ .fullScreenCover → ScreenFullView → .sheet(选择窗)
            └─ .sheet(选择窗)
```

链上任何一环出下面这些情况，都会把末端的 sheet 直接拆掉。拆掉时不走 dismiss 动画，所以看起来是"瞬间消失"：

- 这一环被重建，或者它的身份变了；
- 它的 size class 闪动一下（iPhone Duo 上，被盖住的列表列在 UIKit 布局时会短暂读成 compact）；
- 它的 appear / disappear 触发了方向锁之类的副作用；
- 上层视图高频重绘（Agent pane 每秒刷新约 10 次）。

历次修复每次只堵住其中一个触发源：

- 7645c8661：Duo 上的选择窗；
- PageSheet 的 `heldWide`；
- f5c5340a7：方向；
- 266f48539：玻璃按钮吞点击；
- 1f701b784：加日志。

触发源不只一个，而且真机和模拟器的布局时序不同，所以它总会以新的形式复发。

## 修复（根修）

不再用系统呈现，消除整个问题类别：

1. 新增 `ScreenTargetPanel`：选择窗画在页面自己的视图树里，是一个 overlay（变暗背景 + 底部面板，支持下拉关闭和 Done）。它上面没有任何呈现层可以拆掉它。
2. 开关状态从视图的 `@State` 挪到 `ScreenLiveModel.targetPickerOn`。即使页面视图被重建，面板也照样显示。它按页面区分（`.page` / `.fullScreen`），因为 Screen 页和盖在它上面的全屏页共用同一个 model。
3. 页面的 `onDisappear` 不会关闭面板（重渲染也会触发 disappear）。只有明确的操作才关闭它：Done、点背景、下拉、选中目标、全屏页关闭。
4. 面板打开时收起手机键盘，Mac 焦点变化也不会把键盘自动弹出来盖住面板。
5. UI 测试 `ScreenControlFingerUITests` 现在会断言：面板打开后 3 秒仍然存在，Done 能关闭它。

## 教训

- 一个 bug 修了 3 次以上还在复发，说明修的是触发源，不是结构。应该改结构，让这类触发源根本无法生效。
- 不要把一个需要稳定存在的 UI 挂在多层嵌套的 SwiftUI presentation 末端。需要叠加在页面上的面板，优先用页面内的 overlay，状态放在寿命更长的 model 上。
- 模拟器通过不等于真机正常。改呈现时序的代码，判断依据是结构上的保证，不是模拟器的绿灯。
