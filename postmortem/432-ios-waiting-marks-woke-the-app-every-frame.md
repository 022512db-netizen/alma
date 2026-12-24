# 432: iOS 上等待时的小动画，每一帧都叫醒 App

日期：2026-12-24 · 平台：iOS / iPadOS · 版本：TestFlight 1.69

## 现象

等机器人回复时那三个跳动的点、机器人头像旁的圆点、语音加载圈、网页加载线、代理小队里的圆点，只要在屏幕上，App 就一直醒着算每一帧。六个代理圆点占 3.1% CPU，新建工作树的进度线占 5.3%，其余每个约 1.5%。

## 根因

1. **SwiftUI 的 `repeatForever` 是 App 自己逐帧算的。** 只变透明度或角度的，SwiftUI 放在自己的渲染线程上算，主线程基本空闲，但 App 进程照样每帧醒一次。位置在变的（网页加载线）还要用到主线程。331 和 371 把聊天里的呼吸圆点、扫光、思考动画搬到了 Core Animation，但这几处是后来加的，或者当时漏了。
2. `SwarmDot`、`LeadDot` 每个圆点各带一个 30 帧的 `TimelineView`，新建工作树时的进度线用的是不限速的 `TimelineView(.animation)`，屏幕多快就画多快。这两种每一步都在主线程上重新求值，是最贵的。
3. 已经搬到 Core Animation 的几个（呼吸圆点、等待圆环、滚动标题）没有写帧率，系统按屏幕的最高刷新率播放，屏幕降不下来。

## 修复

新增 `Design/Ambient.swift`：

- `AmbientView`：在窗口里才播放的一段循环动画，由系统的渲染进程播放，App 全程睡着。
- 四种样子：`breathing()`（遮罩呼吸，下面的内容不重画）、`RingSpinner`、`SweepLine`、`HaloPulse`。
- `CAAnimation.endless(_:)`：循环、切到后台不丢、并且**必须给出帧率**。只变深浅的 30 帧，会移动的 60 帧，与 Android 的 431 相同。
- 九处改用它们，外观、周期和“减弱动态效果”下的表现不变。

顺手修了一处：`BotIMStream` 在 `onAppear` 里读 `GeometryProxy`，和 Discord 上报过的闪退是同一类，`GeometryProxyInActionTests` 在 main 上一直是红的。

## 验证

每样单独放进一个窗口，稳定 1 秒后量 3 秒里 App 进程用掉的 CPU 时间，三轮取中位数（iPhone 17 Pro 模拟器，60 Hz，调试包）：

| 屏幕上有什么 | 进程 CPU 之前 → 之后 | 其中主线程 |
|---|---|---|
| 新建工作树的进度线 | 160.2 → 0.1 ms | 110.7 → 0.1 ms |
| 六个代理圆点 | 93.2 → 0.1 ms | 78.3 → 0.1 ms |
| 网页加载线 | 58.2 → 0.1 ms | 19.5 → 0.1 ms |
| 正在输入的三个点 | 48.3 → 0.2 ms | 3.0 → 0.1 ms |
| 机器人正在说话的圆点 | 42.4 → 0.1 ms | 1.1 → 0.1 ms |
| 语音加载圈 | 40.7 → 0.1 ms | 0.1 → 0.1 ms |
| 正在启动的一行 | 40.7 → 0.1 ms | 1.0 → 0.1 ms |
| 空窗口 | 0.1 ms | 0.1 ms |

另一个测试在 0.66 秒里取六次屏幕上的状态，确认新动画都在动。iOS 全部单元测试里剩下 9 项失败，在没改过的 main 上单独跑也是同样 9 项。没有量的：真机、系统渲染进程省了多少、写上帧率之后屏幕能降到多少。

第一次测量显示新旧没有差别，是测法错了：上一个窗口只是藏起来，里面的动画还在跑，全算进了后面每一项（空窗口从 0.4 ms 涨到 161 ms）。把窗口彻底拆掉之后才看得出来。

## 教训

- 新加的“正在忙”标记不要写 `repeatForever` 或 `TimelineView(.animation)`，用 `BreathingDot`、`HaloPulse`、`RingSpinner`、`SweepLine` 或 `.breathing()`。
- Core Animation 的循环动画也要写帧率，不写就是屏幕的最高刷新率。

- 量单个动画的开销，要先量空窗口。空窗口不接近 0，后面的数字都不能用。

## 相关

- 331、371（同一类问题的前两次）、431（Android）
- 代码：`Design/Ambient.swift`、`Design/BreathingDot.swift`
- 测试：`BreathingDotTests`
