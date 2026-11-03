# Postmortem: Android 静默流修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-320 |
| **严重级别** | P2 - 中等 (功能回归/可靠性问题) |
| **影响范围** | Android 客户端中使用 Herdr Chat 实时流式会话的用户；尤其是 Mac 端已读到超过当前流位置，并通过 `tick` 消息上报 `end` 的场景 |
| **发生时间** | 2026-11-04 02:13 ~ 2026-11-04 02:14 (+0800) |
| **持续时间** | 约 1 分钟 12 秒（`99e683c8` 进入代码库到 `edfac5bb` 回滚完成） |
| **修复 Commits** | 2 个（1 个引入修复，1 个回滚） |

## 事故描述

该事故发生在 Android 客户端 Herdr Chat 的实时消息流处理模块中。`AgentChatModel.follow()` 负责通过 `/ws/herdr/chat` 接收实时消息，并在出现静默流、会话漂移、Mac 端已经读到更远位置等情况时触发重载，以保证用户看到最新的消息。

在 2026-11-04 02:13，提交 `99e683c8` 试图将 iOS 端的静默流修复 `8e645a79` 移植到 Android。但 Android 端此前已经通过 `1382eb1d` 实现了基于 `withTimeoutOrNull(CHAT_SILENCE_LIMIT_MS)` 的静默超时逻辑。新提交没有在原有逻辑上叠加，而是完整替换成了基于看门狗协程的实现，并且在重构消息读取逻辑时，丢失了原有 `tick` 分支中对 `end` 字段的追赶检查。

这导致一个严重功能回归：当 Mac 端通过 `tick` 消息告知 Android 端“我已经读到了比当前流更远的位置”时，Android 端不再立即返回 `false` 触发历史重载。如果流仍然每 10 秒正常 `tick`，看门狗会一直更新“最近听到消息的时间”，因此不会触发静默超时。结果是用户可能长时间停留在旧会话内容上，无法看到已经产生的新消息。

提交 `edfac5bb` 在同一分钟内识别并回滚了该修复，使 `AgentsModel.kt` 恢复到 `1382eb1d` 的版本（即 1.84 发布版本）。最终代码没有携带该回归，但暴露了移植流程和代码审查中的问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-04 02:13 | 提交 Android 静默流修复，移植 iOS `8e645a79`，但覆盖了已有 `1382eb1d` 实现，并丢失 `tick` 的 `end` 追赶检查 | `99e683c8` |
| 2026-11-04 02:14 | 识别到重复移植和功能回归，执行回滚，恢复到 1.84 版本 | `edfac5bb` |

## 根因分析

### 核心问题：重复移植已有修复并丢失关键业务分支

该事故由两个相互关联的问题组成：一是开发者在移植 iOS 修复时没有确认 Android 端已经存在同类修复；二是在重构消息读取逻辑时，没有保留原有 `tick` 分支的 `end` 追赶检查。

### 问题 1: 未检查 Android 当前代码已存在 `1382eb1d` 的静默流修复

**文件**: `android-native/app/src/main/java/me/yetone/alma/agents/AgentsModel.kt`

**问题**：  
`99e683c8` 的提交信息为 `Port of 8e645a79`，意图将 iOS 端的静默流修复移植到 Android。但是 Android 端 `follow()` 函数已经通过 `withTimeoutOrNull(CHAT_SILENCE_LIMIT_MS)` 实现了静默超时逻辑。新提交没有复用该实现，而是引入了一套基于 `System.nanoTime()` 和看门狗协程的新实现，导致同一份静默流处理逻辑出现两个版本。

```kotlin
// 问题代码（99e683c8 之前，Android 已有实现）
import kotlinx.coroutines.withTimeoutOrNull
...
    private companion object {
        const val CHAT_SILENCE_LIMIT_MS = 30_000L
    }
...
        var ticks = false
        try {
            while (true) {
                val next = if (ticks) {
                    withTimeoutOrNull(CHAT_SILENCE_LIMIT_MS) { s.messages.receiveCatching() } ?: return false
                } else {
                    s.messages.receiveCatching()
                }
```

```kotlin
// 99e683c8 引入的新实现
import kotlinx.coroutines.delay
...
private const val SILENCE_LIMIT_NS = 30_000_000_000L
...
        var heard = System.nanoTime()
        var ticks = false
        var changed = false
```

**修复**：  
`edfac5bb` 回滚了 `99e683c8`，恢复 `withTimeoutOrNull` 和 `CHAT_SILENCE_LIMIT_MS` 的原有实现。

### 问题 2: 丢失 `tick` 分支的 `end` 追赶检查

**文件**: `android-native/app/src/main/java/me/yetone/alma/agents/AgentsModel.kt`

**问题**：  
原有实现中，收到 `"tick"` 消息后会执行两个动作：

1. 设置 `ticks = true`，表示 Mac 端已经开始发送心跳 `tick`；
2. 解析 `end` 字段；如果 `end` 大于当前流已经处理到的位置，立即返回 `false`，触发上层重载历史，以便追赶上 Mac 已经读到的位置。

`99e683c8` 将消息读取抽到新的 `read()` 函数，但只通过 `heard(type == "tick")` 标记 `ticks`，没有保留 `end` 的比较逻辑。

```kotlin
// 问题代码：原有的 tick 分支（回滚后恢复）
when (j["type"]?.string) {
    "tick" -> {
        ticks = true
        // The Mac has read further than this stream delivered.
        val e = j["end"]?.double?.toLong()
        if (e != null && e > end) return false
    }
    "items" -> { ... }
}
```

```kotlin
// 99e683c8 引入的新读取逻辑：tick 分支丢失 end 检查
val type = j["type"]?.string
heard(type == "tick")
when (type) {
    "items" -> { ... }
}
```

**影响**：  
如果 Mac 端已经读到更远位置，并且 `tick` 仍然正常发送，新逻辑会持续更新 `heard`，看门狗永远不会触发静默超时，同时 `end > current end` 的立即重载也不会发生。用户可能长时间停留在旧会话内容上。

**修复**：  
`edfac5bb` 回滚 `99e683c8`，恢复 `tick` 分支对 `end` 字段的完整检查。

```kotlin
// 修复代码（edfac5bb 回滚后恢复）
import kotlinx.coroutines.withTimeoutOrNull
...
    private companion object {
        const val CHAT_SILENCE_LIMIT_MS = 30_000L
    }
...
                    "tick" -> {
                        ticks = true
                        // The Mac has read further than this stream delivered.
                        val e = j["end"]?.double?.toLong()
                        if (e != null && e > end) return false
                    }
```

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| `99e683c8` | 错误地重复移植 iOS 修复，覆盖了 Android 已有的 `1382eb1d` 实现 |
| 消息处理重构 | 读取逻辑抽取到 `read()` 时，丢失 `tick` 分支及其 `end` 追赶检查 |
| 缺乏审查 | 未识别出 port 目标分支已经存在同类修复，也未发现删除关键 `when` 分支 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `99e683c8` | fix(android): herdr chat drops a silent stream and catches up — 引入对 iOS `8e645a79` 的移植，但由于重复实现和丢失 `tick-end` 检查，引入回归 |
| `edfac5bb` | revert(android): keep 1382eb1d's silent-stream fix, not a second copy — 回滚 `99e683c8`，恢复 1.84 版本中 `1382eb1d` 的正确实现 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能回归** | 高 | 当 Mac 端已经读到比当前流更远位置时，客户端不再立即重载，用户可能停留在旧会话 |
| **消息延迟/缺失** | 中 | 用户无法看到 `tick` 后本应快速追平的新消息 |
| **重复实现风险** | 中 | Android 端短暂存在两套静默流处理逻辑，增加维护复杂度和未来合并冲突风险 |
| **开发流程噪音** | 低 | 引入后 1 分钟内回滚，但产生了无效提交和潜在 CI 资源浪费 |

## 经验教训

### 1. 跨平台移植提交前必须检查目标分支已有实现

该事故的直接原因是未确认 Android 端已经通过 `1382eb1d` 实现了同一静默流修复。在移植平台特定修复时，应先在目标平台代码历史中搜索相关关键词。

**行动项**：建立跨平台 fix 映射表，在提交 `Port of ...` 前通过 `git log -S` 搜索目标代码库是否已经包含相似修复。

### 2. 重构消息处理逻辑时不得丢失业务分支

`99e683c8` 在把消息读取从 `follow()` 抽到 `read()` 时，只保留了 `items` 分支，但丢失了 `tick` 分支中 `end` 字段的追赶检查。这种“重构中遗忘业务分支”的情况，在事件驱动消息处理中极其危险。

**行动项**：在 Code Review 检查清单中加入“消息类型分支完整性”项，要求对删除或省略的 `when` 分支提供明确说明。

### 3. 快速回滚是控制影响的关键

本次事故从引入到回滚仅约 1 分钟，避免了回归被更广泛测试或发布。应继续保持对可疑提交的快速回滚机制。

**行动项**：为关键路径流处理模块增加快速回滚触发条件，并在回滚后运行原始回归用例，确认净变更为零。

## 预防措施

### 短期

- [ ] 核对 `AgentsModel.kt` 当前 `follow()` 与 `1382eb1d` 版本一致，补充 `tick-end` 场景回归测试
- [ ] 在 CI 或 Code Review 中对包含 `Port of` 的提交增加确认步骤，检查目标分支是否已有相关修复
- [ ] 为消息读取逻辑中的每个 `when` 分支添加单元测试，覆盖 `tick`、`items` 和异常路径

### 长期

- [ ] 抽象 Herdr Chat 流处理逻辑，减少 Android 与 iOS 之间的重复实现
- [ ] 建立跨平台修复 commit 映射文档，记录同一问题在不同平台的提交 hash 和差异点
- [ ] 增加集成测试，模拟 `tick` 间隔、`end > current end`、静默超时以及流对端消失等场景

## 相关文档

- `android-native/app/src/main/java/me/yetone/alma/agents/AgentsModel.kt` - Android Herdr Chat 会话模型，静默流与 `tick-end` 逻辑
- `8e645a79` - iOS 端对应修复，作为本次 `99e683c8` 的 Port 源
- `1382eb1d` - Android 端已有的静默流修复，`edfac5bb` 回滚后恢复的目标版本