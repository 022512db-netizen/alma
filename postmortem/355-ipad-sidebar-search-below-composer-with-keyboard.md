# Postmortem: 键盘弹起时 iPad 侧栏搜索框比右侧 composer 低 20pt

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-355 |
| **严重级别** | P3 - 一般（视觉 / 可用性） |
| **影响范围** | iPad、横屏带侧栏的大屏 iPhone：键盘弹起时侧栏底部搜索框（ListSearch）与右侧聊天 / herdr composer 不在一条线上 |
| **发现** | 2026-11-27 用户截图（第三方中文输入法，herdr 对话） |

## 现象

键盘弹起后，左侧搜索框沉进键盘上沿约 4pt，右侧 composer 浮在键盘上方约 16pt，两边相差约 20pt。不带键盘时两边齐平（BottomLine，182b07223 起）。

## 根因

两层，叠在一起才出错：

1. **每个视图各自判断"键盘在不在"。** `KeyboardDocked` 用 `keyboardWillChangeFrame` 的 end frame 和 `UIScreen.main.bounds` 底边比较，ChatView 又用另一套（量出来的 safe area，27.0 上改看 show/hide 通知）。通知判断一旦和 SwiftUI 的键盘 safe area 不一致（第三方键盘、通知坐标系），或视图是在键盘已经弹起时新建的（`@State` 从 false 开始，等不到下一条通知），就会有视图以为"没键盘"。
2. **沉进 home 条的方式两边不一样。** 搜索框用负 padding（`.padding(.bottom, -4)`）相对 safe area 下沿；两个 composer 用 `ignoresSafeArea(.container)` + `safeAreaPadding(home - 4)`。没键盘时两者结果相同；键盘弹起而判断成"没键盘"时，键盘区域不属于 `.container`，前者落在键盘上沿 +4pt 以下，后者落在键盘上沿上方 16pt，于是差出 20.5pt。

复现：模拟器 iPad Pro 13 横屏，强制"判成没键盘"（`ALMA_DEV_KB_UNDOCKED=1`），search 538 / composer 517.5。

## 修复

1. `KeyboardDocked` 改读根视图的 `keyboardLayoutGuide`（`KeyboardGuideTracker`：每窗口一条 1pt 宽的视图，从 guide 顶到根视图底），高于根视图底部 safe area 即为停靠键盘。这正是 SwiftUI 键盘 safe area 的依据；新建视图挂上窗口即可读到当前值；它与页面内边距无关，不会像量 safe area 那样形成反馈环（27.0 冻结，Discord: Ian）。
   - 注意：`UIWindow` 自己的 `keyboardLayoutGuide` 不跟键盘走（实测恒为 0 高，贴在窗口底），必须用 `rootViewController.view` 的。
2. ChatView 的 `composerBottomGap` 改用同一个 `KeyboardDocked`，删掉 `outerBottomInset` / `keyboardShown` / `gapFromKeyboardNotices`。
3. `ListSearch` 改用和 composer 相同的下沉方式（`safeAreaPadding` + `ignoresSafeArea(.container)`，padding 不再为负）。这样即便键盘判断出错，三处也从同一条边抬起、仍在一条线上；搜索框最下沿 4pt 也回到 safe area 内（iOS 26.1+ 只把 safe area 内的触摸交给 bar）。

## 验证

`AlmaUITests/KeyboardLineUITests`：herdr 分栏（`ALMA_DEV_HERDR_SPLIT=1`）与聊天两种右栏，键盘弹起后断言 |搜索框底 − composer 底| < 1pt（composer 聚焦、搜索框聚焦各一次），另有侧栏收起再展开、强制误判两种场景。iPad Pro 13 / iPhone 17 Pro Max 横屏 / iPad mini，深浅色，系统键盘与模拟器内的第三方键盘扩展各跑一遍。

## 教训

- 同一条视觉线上的几个 bar，必须读**同一个**状态来源，并用**同一种**方式落位；否则任何一处状态误判都会被放大成错位。
- 键盘状态优先读 `keyboardLayoutGuide`（根视图的），不要拿通知 frame 和屏幕比，也不要量会被自己 padding 影响的 safe area。
