# Postmortem: 「适配手机屏幕」顶栏压住 Mac 菜单栏、画面上下不满

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-359 |
| **严重级别** | P1（远程桌面主路径，同一问题第三次被报） |
| **影响范围** | iOS / Android 全屏远程桌面开「适配手机屏幕」；桌面端没接显示器的 Mac（无头 Mac mini 等） |
| **发现** | 2026-11-30 用户发来 Duo 半折叠照片：顶部控制条压在 Mac 菜单栏 / Chrome 标签栏上，画面上下留黑 |

## 现象

Duo 半折叠、全屏远程桌面，状态显示 `1920×1080`：Mac 没有按手机的形状建虚拟屏，手机把 16:9 的画面缩进盖子里，
顶栏又浮在画面上，正好盖住 Mac 的菜单栏。前两轮修的是手机端的布局（顶部黑带、触控板细条），都没看这条链路的两端是否一致。

## 根因

链路：`ScreenStage` 量出房间 → `notePhoneCanvas` → `ScreenPhoneFit`（取整、防抖）→ `{type:'phone_display', size}`
→ `electron/screen-live.ts` `setPhoneDisplay` → 桌面 `slVDMgr` → `herdr.slNewVDisplay` → 状态回传 `displaySize`。

1. **桌面端：无头 Mac 直接拒绝建虚拟屏。** 没接显示器时 WindowServer 只有一个占位显示器（vendor `slVDPlaceholderVendor`）。
   `slNewVDisplay` 把这种情况当错误返回，于是画面一直是 Mac 自己的 1920×1080，手机只能 letterbox。用户的 Mac 正是这样。
2. **手机端：报给 Mac 的「房间」不是露出来的那块。** 适配手机时，画面区从屏幕顶边算起，顶栏浮在上面。
   就算 Mac 按这个比例建了屏，Mac 菜单栏也在顶栏底下；横屏时左右安全区（刘海）也算进去了。
3. **键盘把 fitted 区域裁短（iOS）。** `ScreenPictureArea.fitted` 用 `min(steadyFloor, page.height)`。
   软键盘升起时页面本身变矮，结果画面从 336pt 缩到 201pt，Mac 被要求重建一块更扁的屏。这和「键盘不改 Mac 屏」的设计相反。

## 修复

1. `desktop-native/internal/herdr/sl_vdisplay_darwin.go`：无头时（在线显示器全是占位或我们自己的）以 `alone` 模式建屏：
   它成为唯一的主显示器，只设 2× 模式，不摆位置（`place` 不调 `origin`），`settle`/`keepPlaced` 跳过，关闭时不搬窗口。
   占位显示器在它走后自己回来，`slVDWaitGone` 等到 `SlVDAnyOnline()` 后再恢复窗口。
2. iOS `ScreenFullView.swift` / Android `ScreenFullView.kt` + `ScreenMouse.kt`：适配手机时画面区 =
   屏幕 − 顶栏（从顶栏底边开始）− 两侧安全区 − 底部键盘条 / 触控板。竖屏鼠标模式的 `fitted` 从 `top` 起；
   其余情况用 `underBar`（半折叠的盖子）或 `clear`（平放、横屏、iPad）。Mac 按这块的形状建屏，没有任何栏盖住它。
3. iOS `fitted` 不再按页面高度裁：键盘只盖住触控板，不改画面、不重建 Mac 屏。

## 验证

- `TestSlVDLiveAlone`（mac1，无头）：466×382 → 932×764 @2×，主屏，占位消失；换形状 466×322 → 1042×720 接管；
  全部关掉后 117ms 内占位回来，没有残留。
- `ScreenCanvasFitUITests`：DEBUG 探针 `screen.fitProbe` 给出「报给 Mac 的 canvas」「Mac 建的屏」「容器」，
  画面取报 canvas 的那个 `screen.stage`（DEBUG value 带 `tells canvas`；Screen 页签留在全屏页下面的那个不算）。
  断言 told = 容器（±1pt）、Mac 比例 = told 比例（±0.5%）、画面一边等于容器且两侧留白对称、顶栏按钮底边在容器之上。
  覆盖 Duo 半折叠 / Duo 平放 / iPhone 横屏 / iPad 横屏，键盘条开关各一组。

## 教训

- **一条「A 报给 B、B 回给 A」的链路，要把两端的实际值打出来对比**，不能只看一端的布局截图。前两轮都只验了手机端。
- **UI 测试取元素要取对那个**：Screen 页签的 stage 留在全屏页下面，同 identifier；按位置猜（最上面 / 可点）会取错，
  要给真正在用的那个打标记。
- **「稳定」的尺寸不能再被当前尺寸裁一刀**：`min(steady, current)` 等于没有 steady。
- **颜色背景会伸进安全区**：`.background(Color.black)` 是 ShapeStyle 背景，默认 `ignoresSafeAreaEdges: .all`。
  iPhone 横屏开键盘条时画面 749.9pt 宽、正好贴住左右安全区边缘，背景和画面的无障碍元素一起被撑到整屏 874pt，
  UI 测试读到的 picture frame 比容器宽 124pt（画面像素本身没出界）。舞台的背景改用 `.background { Color.black }`。
