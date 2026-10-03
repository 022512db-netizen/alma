# Postmortem: iOS 听写权限崩溃

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-280 |
| **严重级别** | P1 - 高（iOS 核心功能闪退） |
| **影响范围** | 所有在 1.47 版本中首次触发或重新授权 iOS 听写权限的用户 |
| **发生时间** | 2026-10-03 16:00:10 ~ 2026-10-03 16:00:12（+0800） |
| **持续时间** | 修复提交窗口约 2 秒；用户实际影响窗口覆盖 1.47 版本生命周期 |
| **修复 Commits** | 2 个 |

## 事故描述

iOS 1.47 版本中，用户首次使用听写功能时，应用会调用 `SFSpeechRecognizer.requestAuthorization` 申请语音识别权限。当系统 TCC 权限弹窗完成后，授权结果会在后台队列异步回调。由于 `ScreenDictation.swift` 中的 `authorize()` 方法处于主 actor 隔离上下文中，闭包被 Swift 并发推断为主 actor 隔离闭包，且未标记 `@Sendable`。当系统在后台队列调用该闭包时，触发 Swift 并发运行时执行器检查，导致应用以 `SIGTRAP` 崩溃。

对用户而言，表现为：

1. 首次点击听写/麦克风按钮后，应用在系统权限弹窗阶段直接闪退；
2. 拒绝授权后重新授权同样可能触发崩溃；
3. 已经完成语音权限授权的用户影响较小；
4. 听写功能在受影响版本中完全不可用。

该问题在 1.48 版本中通过提交 `a77a185b` 修复，并通过提交 `d22f5850` 将 `MARKETING_VERSION` 从 1.47 提升至 1.48 发布。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-03 16:00:10 | 提交听写权限崩溃修复：`authorize()` 改为 `nonisolated`，权限回调标记 `@Sendable` | `a77a185b` |
| 2026-10-03 16:00:12 | 将 `MARKETING_VERSION` 从 1.47 提升至 1.48，发布听写崩溃修复与 Mac 共享剪贴板功能 | `d22f5850` |

## 根因分析

### 问题 1: 主 actor 隔离方法内创建非 `@Sendable` 闭包，导致系统后台权限回调触发运行时崩溃

**文件**: `ios-native/Alma/Artifacts/ScreenDictation.swift`

**问题**：

`Dictation` 类型在 Swift 并发模型中处于主 actor 隔离上下文，`authorize()` 作为该上下文中的静态方法，其内部创建的授权回调闭包被隐式推断为主 actor 隔离闭包。但 `SFSpeechRecognizer.requestAuthorization` 的授权回调并不保证在主 actor 上执行，系统 TCC 权限回调会从后台队列返回。主 actor 隔离闭包在后台队列被调用时，Swift 运行时执行器检查失败，最终以 `SIGTRAP` 崩溃。崩溃点在 `withCheckedContinuation` 恢复之前，导致应用直接闪退。

此外，该闭包未标记 `@Sendable`，不满足 Swift 并发安全中对跨并发域传递闭包的要求。

**问题代码**：

```swift
private static func authorize() async -> Bool {
    let speech: Bool = await withCheckedContinuation { c in
        SFSpeechRecognizer.requestAuthorization { c.resume(returning: $0 == .authorized) }
    }
    guard speech else { return false }
    return await AVAudioApplication.requestRecordPermission()
}
```

**修复**：

1. 将 `authorize()` 标记为 `nonisolated`，移除该方法的主 actor 隔离假设。
2. 将回调闭包参数标记为 `@Sendable status`，显式声明该闭包可以安全地跨并发域传递。
3. 通过注释说明设计意图：TCC 授权回调会从后台队列到达，不能再依赖主 actor 隔离推断。

**修复代码**：

```swift
/// Nonisolated on purpose: the TCC reply arrives on a background
/// queue, and a closure created inside a main-actor method would be
/// inferred main-actor and trip the executor check (crashed in 1.47).
nonisolated private static func authorize() async -> Bool {
    let speech: Bool = await withCheckedContinuation { c in
        SFSpeechRecognizer.requestAuthorization { @Sendable status in
            c.resume(returning: status == .authorized)
        }
    }
    guard speech else { return false }
    return await AVAudioApplication.requestRecordPermission()
}
```

提交 `d22f5850` 本身未引入新的根因，它属于修复交付链路的一部分：将 `MARKETING_VERSION` 提升至 1.48，确保崩溃修复随正式版本发布并具备可追溯性。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `a77a185b` | fix(ios): 修复听写权限弹窗引起的崩溃；将 `authorize()` 改为 `nonisolated`，权限回调标记 `@Sendable` |
| `d22f5850` | chore(ios): 将 `MARKETING_VERSION` 从 1.47 提升至 1.48，发布听写崩溃修复和 Mac 共享剪贴板功能 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **应用崩溃** | 严重 | 用户在首次或重新授权听写权限时直接闪退，授权流程被中断 |
| **核心功能不可用** | 高 | 听写功能在受影响版本中完全不可用，依赖语音输入的用户无法正常使用 |
| **用户信任受损** | 中 | 在系统权限弹窗阶段崩溃可能被用户误认为系统安全性或应用稳定性问题 |
| **版本修复延迟** | 低 | 1.47 版本用户需要升级至 1.48 才能恢复听写功能 |

## 经验教训

### 1. 系统异步回调必须显式匹配并发契约

`SFSpeechRecognizer.requestAuthorization` 的 completion handler 不保证在主 actor 上执行。不能依赖闭包在主 actor 隔离方法内的隐式 actor 推断来保证安全。所有系统异步回调都应明确标记 `@Sendable`，并在必要时将相关方法标记为 `nonisolated`。

**行动项**: 审查 `ios-native` 目录下所有系统异步 API 回调，确认 `@Sendable` 与 `nonisolated` 标注正确。

### 2. Swift 并发隔离推断可能带来运行时崩溃，不能只依赖编译期检查

本问题中，即使项目已启用 `SWIFT_STRICT_CONCURRENCY: complete`，运行时仍可能因 actor executor 假设错误触发 `SIGTRAP`。并发正确性需要结合真实系统回调行为进行验证。

**行动项**: 对权限弹窗、系统服务和后台队列回调路径增加真机测试，覆盖首次授权、拒绝后重新授权等场景。

### 3. 关键崩溃修复应与版本发布紧密绑定

提交 `d22f5850` 在修复提交后立即提升 `MARKETING_VERSION`，确保修复可以随明确版本号发布。关键缺陷修复不应只停留在代码提交，还需要及时进入可分发版本。

**行动项**: 将 `MARKETING_VERSION` 提升纳入关键崩溃修复和 hot-fix 发布流程模板。

## 预防措施

### 短期

- [ ] 在真机上覆盖首次安装、拒绝后重新授权、重置权限等听写授权场景测试
- [ ] 审查 `ios-native/` 下所有系统回调，确认 `@Sendable` 和 `nonisolated` 使用正确
- [ ] 确认 CI 中 `SWIFT_STRICT_CONCURRENCY: complete` 开启，并确保相关并发警告不会被忽略

### 长期

- [ ] 建立针对 iOS 权限弹窗路径的 UI 自动化测试，模拟后台回调及慢回调场景
- [ ] 引入静态分析规则，检测主 actor 隔离上下文中创建非 `@Sendable` 异步闭包的模式
- [ ] 将 `MARKETING_VERSION` 更新纳入 crash fix / hot-fix release checklist，确保修复与发布版本一一对应

## 相关文档

- `ios-native/Alma/Artifacts/ScreenDictation.swift` - 听写权限申请逻辑，修复主 actor 隔离与非 `@Sendable` 闭包问题
- `ios-native/project.yml` - 项目版本配置，1.47 提升至 1.48，发布听写崩溃修复