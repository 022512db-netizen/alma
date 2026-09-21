# Postmortem: 手机端「不渲染 message」三轮修复后仍报问题依旧

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-270 |
| **严重级别** | P1 - 高（用户实机报「thread 不显示消息 / 新 thread 发送后看不到消息」，三个 TestFlight 版本后仍报问题依旧） |
| **影响范围** | iOS 原生端（`ios-native/`）通过 relay 连接桌面端的用户；以及本次排障本身——约 8 小时在模拟器上无法复现 |
| **发生时间** | 2026-09-21 04:19 ~ 13:20 (+0800) |
| **修复 Commits** | `ef6d6512`（1.11） |

## 事故描述

用户先后报告：「有些 thread 还是不显示消息」「在新 thread 里发送后也看不到消息，需要退出来再进去才能看到」。1.8（`6be51086`，隧道假活）和 1.9（`4739036b`，发送 ack 追踪）针对这两条症状修复并发版后，用户两次回复「实机测试，仍然不渲染 message」「问题依旧」。

在 iOS 26.5 模拟器上，用 Debug 探针版本经用户真实 relay/后端逐项排除了：隧道 teardown 是否挂住 body 流（不会，`teardown` 同时 fail head 与 body）；软键盘弹起时的视口几何（ScrollView 高度随键盘 672→371pt 正确收缩，气泡与回复正常）；5 MB 大线程（2.2 s 渲染）；浅色外观（正常）；relay 配对抢占（只有 23002 一台在线）。模拟器上每条路径都渲染正确。

最后从 App Store Connect 取到的 ground truth 改变了判断：

| Build | 上传时间 (+0800) | installCount | sessionCount |
|-------|------|-----|-----|
| 1.7 (`691a05af`) | 09-21 04:19 | 1 | 10 |
| 1.8 (`112b7edc`) | 09-21 05:01 | 0 | 0 |
| 1.9 (`a9d80dc6`) | 09-21 05:45 | 0 | 0 |
| 1.10 (`b0cc667a`) | 09-21 11:46 | 0 | 0 |

`GET /v1/builds/{id}/metrics/betaBuildUsages` 显示 1.7 在数小时内就记到了安装与会话，而 1.8 之后三个版本安装数为零。用户「仍然不渲染」的两次实机反馈，最可能是在 1.7 上做的——1.8/1.9 的修复从未在手机上跑过。此指标有延迟，不能当铁证，但它是本轮唯一一条来自手机侧的证据。

## 根因分析

### 问题 1：把「用户说问题依旧」当成「修复无效」

修复无效与修复未送达是两个完全不同的假设，而前 8 小时只在验证第一个：继续在模拟器上找新的失败路径。TestFlight 更新不是自动的（需打开 TestFlight 点 Update 或等待后台自动更新，且 1.10 当时还在 `WAITING_FOR_BETA_REVIEW`）。

### 问题 2：thread 页面没有跨重连的自愈能力（1.11 顺手补上）

即便修复已送达，仍有几条页面会一直空着的路径：

- `pair(with:)` / `disconnect()` 清空 `threadModels` 注册表，正在屏幕上的 ChatView 只在 `onAppear` 时 `attach`，之后事件路由到 nowhere，直到退出再进入。
- `fetch()` 失败只显示「Couldn't load」，没有重试按钮；`resume()` 只 `bootstrap()` 列表，不重载已打开、未加载成功的线程。
- 隧道拨号期间是一个裸 `ProgressView`，用户无法区分「在连 Mac」和「卡死」。

**修复**（`ef6d6512`）：

```swift
// AppModel: 每次立起 backend 时 bump；ChatView 观察它
private(set) var connectionGeneration = 0
// resume(): bootstrap 后重载未加载成功的已打开线程
for m in openThreadModels() where m.needsLoad { m.load() }
// ThreadModel
var needsLoad: Bool { draftId == nil && (!loaded || loadError != nil) }
// ChatView
.onChange(of: app.connectionGeneration) { _, _ in
    app.attach(model)
    if model.needsLoad { model.load() }
}
```

空态改为 `LoadingHint(status:)`（拨号中显示「Connecting to your Mac…」/离线原因）和带「Try Again」的 `ContentUnavailableView`。

## 经验教训

1. **用户报「问题依旧」时，第一步核实用户跑的是哪个 build**：`betaBuildUsages` 的 installCount/sessionCount、Settings → About 的版本号，任取其一。没有这一步，后续所有模拟器排查都在验证一个可能不存在的失败。
2. **手机侧证据源清单**（本轮全部试过）：ASC build usage 指标（有延迟）、TestFlight crash/feedback（本轮为 0）、app 内 Connection log（1.9+ 才有）、用户截图。没有任何一条能替代用户直接给出的 build 号。
3. 模拟器排除法要有边界：同一 iOS 大版本、真实 relay、真实后端、软键盘、浅色/深色、大线程都过了之后，继续在模拟器上找是低产出的，应转向拿手机侧证据。
4. `asc.mjs` 输出默认截断 3000 字符，多 build 列表要 `FULL=1` 或缩小 `fields`，否则 JSON 解析在字符串中间断掉。

## 验证

- iOS 26.5 模拟器 Release 构建（`CONFIGURATION_BUILD_DIR=$S/outrel5`）：打开历史线程渲染正常；新 chat 软键盘弹起时发送「Hi」，气泡置顶、thinking 点、回复落地（截图 r2/r4/r5）。
- 1.11 build 202609211317 已上传 ASC。
