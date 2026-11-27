# Postmortem: iOS 外观选「跟随系统」后，设置页停在上一次选的浅色/深色

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-354 |
| **严重级别** | P2：外观显示错乱，设置页和背后页面一亮一暗 |
| **影响范围** | iOS 设置页（sheet）的「外观」选项：System / Light / Dark |
| **来源** | X: hiQianFan，2026-11-27（"alma 的颜色模式 bug 辛苦修一下"） |

## 事故描述

设置页开着的时候，先选 Light 或 Dark，再选 System：背后的页面跟着手机变了，**设置页本身却停在刚才选的那一个**。这时如果手机切换浅色/深色，设置页也不跟着变。关掉设置页再打开就正常了，所以只有"正在操作外观的那一刻"会出错。

## 根因

外观有两条通道同时在设：

1. `Appearance.apply()` 设置 window 的 `overrideUserInterfaceStyle`；
2. 根视图和 `SettingsView` 上都有 `.preferredColorScheme(Appearance.scheme(appearance))`，System 时传 `nil`。

SwiftUI 的 `.preferredColorScheme` 到了 sheet 上，会写进 sheet 的呈现控制器：`_UIFormSheetPresentationController.overrideTraitCollection`。传 `nil` 时 SwiftUI **不会清掉这个值**。UI 测试里的探针读到（修复前，手机为深色）：

```
pick-Light : sheet=light  pins pc._UIFormSheetPresentationController:light pcOverride:light
pick-System: sheet=light  window=dark  pins pc._UIFormSheetPresentationController:light pcOverride:light
```

window 已经回到 `.unspecified` 并跟随系统，开着的 sheet 却被呈现控制器上残留的 override 钉住。`Appearance.apply()` 只清 window 和 VC 的 override，碰不到这条通道。新开的 sheet 有新的呈现控制器，所以重新打开就好了。

## 修复

只留一个来源：window 的 `overrideUserInterfaceStyle`（`.unspecified` 就是跟随系统）。

1. 去掉根视图和 `SettingsView` 上的 `.preferredColorScheme`。window 的 override 本来就会传到 sheet 和键盘。
2. `Appearance.apply(raw)` 只设各个 window 的 `overrideUserInterfaceStyle`（light / dark / unspecified）。
3. 新增 `WindowAppearanceAnchor`：挂在根视图背景里，进入 window 时就套用已保存的值。冷启动时第一帧就是对的，不用等 `onAppear`。

## 测试

`AlmaUITests/AppearanceUITests`，DEBUG 页面 `ALMA_DEV_SCREEN=appearance`（`DevAppearanceSurface`，带探针，读 sheet、背后页面、window、键盘最终解析出的外观）：

- 手机深色、浅色各跑一遍：设置页开着时 System→Light→System→Dark→System 来回切两轮；在 System 下切换手机外观再切回；固定 Light/Dark 时切换手机外观；关掉再打开设置页；键盘。
- 每个保存值（light / dark / system）在两种手机外观下冷启动；在 app 内选 System 后重启。
- 手机外观用 `xcrun simctl ui <udid> appearance` 切换（iOS 27 模拟器上 `XCUIDevice.appearance` 不起作用）。

修复前 3 个测试 8 处失败，全部是"开着的 sheet 选 System 后不跟随"；修复后 0 失败。

## 教训

- 外观只设一个地方。SwiftUI 的 `.preferredColorScheme` 和 UIKit 的 `overrideUserInterfaceStyle` 混用时，`nil` 不等于"清除"。
- 弹出层（sheet / popover）有自己的呈现控制器，外观可能被钉在那里，view 和 VC 链上都看不到。排查时要把 `presentationController.overrideTraitCollection` 也打出来。
