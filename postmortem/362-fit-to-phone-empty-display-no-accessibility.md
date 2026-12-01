# Postmortem：「适配手机屏幕」新屏上一个窗口都没有，手机只看到壁纸

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-362 |
| **严重级别** | P1（远程桌面主路径；PM-360 后续） |
| **影响范围** | 桌面端 0.4.1368–0.4.1396，macOS，手机开「适配手机屏幕」 |
| **发现** | 2026-12-01 15:50，X: @Orz_C 录屏（Android 5.60，桌面当天最新）：Mac 画面切到 `1234 × 1200 · 实时` 后只剩壁纸和指针 |

## 现象

手机远程桌面开「适配手机屏幕」后，Mac 新建了手机形状的虚拟屏，画面切过去，但上面没有窗口，
只有壁纸。用户的说法是「桌面切换尺寸后窗口都会消失」。

## 根因

1. **辅助功能权限是两个 app 各自的。** 手机的点按、滚动走 `Alma Computer Use.app`（computer-use
   helper），它有自己的 TCC 授权；而「把前台窗口挪到新屏」（`SlVDBringFront`，0.4.1368 加入）
   在 Alma 主进程里用 AX 做，看的是 **Alma 自己** 的授权。能从手机操控 Mac，不等于 Alma 本身可信。
   `slVDBringFront` 在 `!axTrusted()` 时直接 `return`，**不提示、不打日志**，新屏就一直是空的。
2. **新屏位置可能读旧值。** helper 把屏摆到主屏左边后才回报 `info`；Alma 进程立刻用
   `CGDisplayBounds` 读位置，可能还是 macOS 最初放的位置，窗口会被挪到错误坐标再被系统拉回主屏。
3. 换形状交接（`finishOld` → `SlVDHandOver`）只搬旧屏上的窗口；旧屏本来就空，新屏也空。

## 修复（0.4.1397）

- `desktop-native/internal/herdr/sl_vdisplay_darwin.go`：`SlVDBringFront(info)` 用 helper 回报的
  矩形作目标，等本进程看到的位置追上（最多 `slVDSettle`），否则以 helper 为准；
  没有辅助功能权限时弹一次系统授权（`SlVDAskAccessibility`，app 层接 `permAXPrompt`），
  在屏还在的期间最多等 3 分钟，授权后立即挪窗口；每种结果都写进 native.log。
- `desktop-native/internal/app/sl_vdisplay.go`：交接后对新屏再做一次 bring-front（已有窗口时不动）。
- 测试：`TestSlVDBringFrontAsksForAccessibilityAndUsesTheHelpersPlace`、
  `TestSlVDBringFrontGivesUpWhenTheDisplayGoes`、`TestSlVDNewDisplayGetsTheFrontWindow`（mac2）。

## 验证的局限

mac1 / mac2 经 ssh 跑的进程都没有辅助功能权限（`AXIsProcessTrusted` = 0），HQ 上不建虚拟屏，
所以真实挪窗口这一步没有在真机上跑过；逻辑由注入依赖的单测覆盖。

## 教训

- **权限归属要按进程算。** 一个功能链里有多个可执行文件（主程序、helper、computer-use），每一步要用谁的
  权限必须写清楚；「操控能用」不能推出「主程序有权限」。
- **需要权限的步骤不能静默失败。** 没权限时至少要打日志，最好当场请求。
- **跨进程的状态以生产者回报为准。** helper 已经告诉了位置，就别再从自己可能过期的缓存里读。
