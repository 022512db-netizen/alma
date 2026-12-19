# Postmortem: 远程桌面画面卡住、点击没反应，退出重进才好（检测盲区）

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-370（接 PM-351） |
| **严重级别** | P1：远程桌面看起来"死了"，每次只能手动退出 Screen 页再进来 |
| **影响范围** | iOS / Android 的 Screen 页走 RTC 视频时 |
| **报告** | yetone，2026-12-20："远程桌面中点击没有反应、实际是画面卡住……退出远程桌面之后再进去就好了。能否自动恢复？" |

## 现象

画面停住，点哪里都"没反应"：其实点击已经送到 Mac 上了，只是手机上的画面没有跟着变。退出 Screen 页再进来，画面马上恢复。PM-351 加的"画面已冻结"提示没有出现，自动重建也没有触发。

## 证据

HQ 的 `native.log` 里，04:38 那次会话手机每 5 秒上报一次 `viewer_stats`，`freezes` 一直是 0，Mac 端也在正常地编码、发送视频。也就是说，用户看到的画面是卡住的，手机自己的冻结检测却认为画面在动。

## 根因：数的是"收到的帧"，不是"显示出来的帧"

PM-351 的 `ScreenFreezeWatch` 判断视频画面在动，靠的是 `ScreenVideoCounter`。它作为一个 renderer（iOS）或 sink（Android）直接挂在 **video track** 上，只要 WebRTC 解出一帧，计数就加一。

问题在于，"track 收到了帧"和"屏幕上显示了这帧"之间，还隔着整整一层：

- iOS：`RTCVideoSurface` → `VideoHost`（AVSampleBufferDisplayLayer）。Stage 在 `drewTrack` 等于当前 track 之前，会把最后一张静帧盖在上面，视频层的透明度是 0。只要表面的首帧回调没有走到（例如 coordinator 里还拿着旧的 `onFirstFrame` 闭包，或者表面被换掉了），视频就一直藏在静帧下面。还有一种情况是显示层本身停了。
- Android：`VideoTextureView` 的 SurfaceTexture 没了，或者被 alpha 0 藏在静帧下面。

这几种情况下，track 上照样一直有帧进来，计数照样在涨，冻结检测于是认为"画面在动"，不报冻结，也不重建。退出再进，就会重新建一个表面、一份 `drewTrack` 状态，所以手动退出重进能修好。

## 修复

1. **只数真正显示出来的帧**（iOS `ScreenFreezeWatch.swift` / `LiveSurfaces.swift`，Android 同名文件）：
   - `ScreenVideoCounter` 不再挂在 track 上。改为由显示表面自己汇报：iOS 在 `FrameLayerRenderer.renderFrame` 把帧交给显示层、且显示层没有 failed 之后才计数；Android 在 `VideoTextureView.onFrame` 里、有 SurfaceTexture 时才计数。
   - 表面在窗口里、但还藏在静帧下面时（`shown == false`），不计数。
   - 计数器同时记下"现在有几个表面在屏幕上"（`surfacesUp`）。一个都没有时（Screen 页被别的页面或 sheet 盖住了），就不算冻结。
2. **首帧回调不再用旧闭包**：`updateUIView` 每次都把最新的 `onFirstFrame` 交给 coordinator。
3. **重建逐级升级，而且把表面也重建了**（`ScreenLiveModel.rebuild`）：
   - 同一次冻结第一次重建时，videoLost 重启 RTC，其他原因重连 socket。重建一次没解决，就直接整条链路重连。
   - 每次重建都会把 `surfaceEpoch` 加一。Stage 用 `.id(surfaceEpoch)` / `key(surfaceEpoch)` 重新创建视频表面，`drewTrack` 改成按 `videoKey`（track 序号加表面 epoch）来比较。这样自动做了一遍"退出再进来"。
   - 顺带解决了一个隐患：原来 `drewTrack` 用 `ObjectIdentifier`，新 track 恰好分配在旧 track 已释放的地址上时，会被误认成"已经画过"。
4. **手机上的冻结和恢复过程写进电脑日志**：新增 `{type:"viewer_log", line}` 消息。Go（`server-go/internal/screenlive/input.go`）和 Node（`electron/screen-live.ts`）都会把它记成 `[screen-live] phone: …`，每分钟最多 20 行，每行最多 240 字，控制字符一律替换掉。手机在断线期间产生的日志先排队，重连后补发。以后再出这种问题，在 Mac 的 `native.log` 里就能直接看到手机是怎么判断、怎么重建的。iOS 的 Logger 在 syslog 里是 `<private>`，没有这条通道就只能靠猜。

## 测试

- iOS `ScreenStageStillPictureTests.testOnlyFramesShownOnScreenAreCounted`：只有交给显示层的帧才计数；不在窗口里的表面不算"在屏幕上"；表面换了计数器以后，旧计数器会放手；表面藏在静帧下面时，它的帧不计数。
- Android `ScreenFreezeWatchTest.counterCountsSurfacesAndShownFrames`。
- Go `TestViewerLogReachesTheComputersLog`，Node `the phone's own lines about its picture reach this log`：覆盖记录、截断、限流、下一分钟恢复，并确认这条消息不会被当成输入去 ack。

## 教训

- **健康检查要量真正的结果，而不是中间信号。** "解码器收到了帧"不等于"用户看到了帧"。PM-351 的检测只量到了中间那一步，于是最常见的一种卡住它根本看不见。
- **用户手动做的恢复动作就是最好的线索。** "退出再进就好"说明坏的是视图层的状态，而不是链路。自动恢复要把这一层也一起重建。
- **手机端的诊断要能带回电脑上。** 线上问题只能看 Mac 的日志，手机端的判断过程必须送回来。
