# Postmortem: 「适配手机屏幕」半折叠时画面缩成一小块、点击点不到看到的位置

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-360 |
| **严重级别** | P1（远程桌面主路径，PM-359 修完当天再报） |
| **影响范围** | 桌面端开「适配手机屏幕」时换形状（折叠、键盘条、旋转）；iOS / Android 远程桌面的布局、触控和指针 |
| **发现** | 2026-11-30 17:09，用户发来 Duo 半折叠、全屏、键盘条开的照片：状态 `1200 × 1268`，Mac 画面很小、贴在顶部，下面大片空白；点哪都点偏 |

## 现象

1. 状态写着 Mac 建了 `1200×1268` 的屏（这是平放时房间的形状），手机实际在半折叠的盖子里（669×336 左右），
   而画面是 16:9 的 Mac 主屏，被当成 1200×1268 的比例放进房间，所以缩成一小块贴在顶上。
2. 指针模式下点一下，Mac 点的是另一个位置：指针按显示器尺寸统一缩放来画，点击却按画面每个方向各自的比例算，
   两者在画面和显示器形状不一致时差出半屏。

## 根因

链路：手机报 `phone_display` → `electron/screen-live.ts` → `PhoneDisplays`（`screen-phone-display.ts`）
→ `iabRtcBridge.virtualDisplay` → 桌面 `slVDMgr`（CGVirtualDisplay helper，换形状时 1.5 s 后交接，经 AX 搬窗口）。

1. **桌面端崩溃（0.4.1325）。** 换形状交接时，`slVDMoveWindows` 在后台 goroutine 里对 Alma *自己的*窗口调 AX。
   AppKit 要求自己进程的窗口只能在主线程动，于是 SIGQUIT「Must only be used from the main thread」，Alma 桌面端退出。
2. **服务端留着死掉的屏。** 桌面端一退，CGVirtualDisplay 跟着消失，但 `PhoneDisplays` 还记着 display 214
   （1200×1268），状态和输入映射继续用它；画面却已经回落到 Mac 主屏 16:9。手机拿到「显示器 1200×1268 + 画面 16:9」。
3. **手机端按显示器尺寸排版和画指针。** 画面区的比例取自 `displaySize`，而不是真正画出来的帧；
   指针、点击标记按 `displaySize` 统一缩放，触控按画面每轴各自映射。两者一旦不一致，排版错、指针和点击对不上。

## 修复

1. `desktop-native/internal/herdr/sl_vdisplay_darwin.go`：搬窗口时，自己 pid 的窗口经 `SlVDOnMain`（app 层设成
   `mygo.RunOnMain`）在主线程做，最多等 2 s；别的 app 的窗口仍在后台做。新测试 `sl_vdisplay_main_darwin_test.go`。
2. `electron/iab-rtc-bridge.ts` / `screen-phone-display.ts` / `screen-live.ts`：桌面报「虚拟屏没了」
   （`onVirtualDisplays(gone, back)`）时，持有者标 `lost`，状态和输入不再用那块屏（回到 Mac 主屏）；
   桌面回来（`regain`）时按手机最后要的形状（`phoneWant`）重新要一块；手机断开 / 退出一律销毁。
3. iOS / Android：
   - 画面比例 = 真正画出来的帧的比例（`pictureAspect(display:drawn:)`），与显示器不一致时以帧为准；
   - 触控按每个方向各自的比例映射（`perAxis`），点 → 画面中的 0..1 → 显示器像素，缩放、平移都算进去；
   - 指针（`ScreenCursor.spot` / `screenCursorSpot`）和点击标记也按每轴画，画出来的指针就是 Mac 会点的地方；
   - DEBUG：`screen fit:` 日志打出 容器 → 报给 Mac 的 canvas → Mac 建的屏 → 画面 rect → 触控 rect；
     `screen.debugLastClick` 给 UI 测试读最后一次点击的比例。

## 验证

- Go：`sl_vdisplay_main_darwin_test.go`（mac1）；`TestSlVDLiveAlone` 5 轮不同形状建屏 / 交接 / 关闭，
  每轮后 `system_profiler SPDisplaysDataType` 只剩 Mac 自己的屏。
- vitest：`screen-phone-display.test.ts`、`screen-live-phone-display.test.ts`（桌面崩了 → 不再用死屏 → 回来后重建）。
- iOS：`ScreenTouchAlignTests`（各形态整条链路纸面推算，四角 + 中心 ≤ 2 Mac px，含缩放平移、指针位置）；
  `ScreenTouchAlignUITests`（模拟器上真点：触控模式点四角 + 中心，鼠标模式把指针推到四角后点，读回比例对比，≤ 2 Mac px）。
- Android：`ScreenTouchAlignTest`（同上，纸面）。

## 教训

- **对自己进程的窗口用 AX 也是 AppKit 调用**，必须在主线程；在后台 goroutine 里「顺手」搬所有 app 的窗口会把自己搬崩。
- **一端死了，另一端的缓存要知道**：服务端记着的虚拟屏必须跟着桌面端的上下线走，不能把死屏的尺寸继续发给手机。
- **画面、指针、触控只认一个真相：画出来的那张图。** 显示器尺寸是元数据，可能过期；排版、指针、点击都按画出来的 rect 每轴映射。
- 键盘（系统软键盘）仍按 PM-359 的设计只盖住画面、不重建 Mac 屏；键盘条 / 折叠 / 旋转 / 安全区变化会重报 canvas。
