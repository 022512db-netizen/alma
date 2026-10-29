# Postmortem: iOS 代理标签页会话状态异常

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-293 |
| **严重级别** | P1 - 高（用户可见功能异常） |
| **影响范围** | iOS 原生 Alma 应用中使用 Claude / Codex / pi 代理标签页的用户，尤其是新建标签页、关闭屏幕 Sheet 后的会话交互 |
| **发生时间** | 2026-10-29 ~ 2026-10-30 |
| **持续时间** | 约 1 小时 9 分钟 |
| **修复 Commits** | 3 个 |

## 事故描述

iOS 原生 Alma 应用中的代理标签页在多个交互场景下出现会话状态异常，具体包括三类问题：

1. **新建 pi / Codex 标签页时代理无法启动**：`herdr` 在新 shell 仍在读取 rc 文件时拒绝 `agent.start`，返回“not an available shell”。旧实现只尝试一次并静默吞掉错误，导致用户在大型仓库中新建标签页后停留在裸终端提示符，代理并未启动。

2. **新 Codex 标签页错误打开到终端而非聊天视图**：Codex 只在收到首条消息后才命名 session，因此在新标签页尚未产生首条消息前，`herdr` 不报告 `agent_session`。旧逻辑根据 `hasChat` 回退到 `screen`，用户看到的是终端而不是可以发送首条消息的聊天输入界面。

3. **代理提问 Banner 在关闭 screen sheet 后行数收缩**：SwiftUI 的 sheet 出现/消失会临时压缩底部 inset，导致 `AgentPromptBanner` 中的 `Text` 重新布局后自动选择更少行数，用户看到提问内容视觉上丢失或被截断。

这三类问题相互独立，但都集中在“代理标签页会话状态”这一核心交互链路上。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-29 23:35 | 修复新 pi / Codex 标签页无法再次启动代理的问题 | `42e61c80` |
| 2026-10-30 00:35 | 修复代理提问在 screen sheet 关闭后行数收缩的问题 | `2f8f10f1` |
| 2026-10-30 00:44 | 修复新 Codex 标签页应打开聊天视图而非终端的问题 | `2c07aad7` |

## 根因分析

### 问题 1: `agent.start` 未处理 shell 未就绪竞态，且静默吞掉错误

**文件**: `ios-native/Alma/Agents/AgentsModel.swift`  
**测试文件**: `ios-native/AlmaTests/AgentScreenTests.swift`

**问题**：新建 pi / Codex 标签页时，pane 的 shell 仍在读取 rc 文件，`herdr` 尚未准备好接受 `agent.start`。此时 RPC 返回 `"not an available shell"` 错误。旧实现只进行一次 `agent.start` 调用，除 `lacksMethod` 外所有错误都被空的 `catch {}` 吞掉，没有重试、没有日志。结果是大型仓库中 shell 启动需要数秒时，`agent.start` 失败后不会再次尝试，标签页停留在裸提示符。

```swift
// 问题代码
private func start(_ agent: AgentKind, in paneID: String) {
    Task {
        do {
            let name = "\(agent.rawValue)-\(UUID().uuidString.prefix(8).lowercased())"
            try await rpc("agent.start", ["name": .string(name), "kind": .string(agent.rawValue), "pane_id": .string(paneID)])
        } catch let e as AgentError where Self.lacksMethod(e) {
            try? await rpc("pane.send_text", ["pane_id": .string(paneID), "text": .string(agent.rawValue)])
            try? await rpc("pane.send_keys", ["pane_id": .string(paneID), "keys": ["enter"]])
        } catch {}
    }
}
```

**修复**：引入最多 60 次、每 500ms 一次的重试逻辑。只要错误是 `shellNotReady` 且仍有重试次数，就等待后重新调用 `agent.start`。只有最终仍失败或遇到 `lacksMethod` 等不再重试的错误，才回退到手动输入命令。同时增加错误分类 `shellNotReady(_:)`。

```swift
// 修复代码
private func start(_ agent: AgentKind, in paneID: String) {
    Task {
        let name = "\(agent.rawValue)-\(UUID().uuidString.prefix(8).lowercased())"
        for attempt in 0..<60 {
            do {
                try await rpc("agent.start", ["name": .string(name), "kind": .string(agent.rawValue), "pane_id": .string(paneID)])
                return
            } catch let e as AgentError where Self.shellNotReady(e) && attempt < 59 {
                try? await Task.sleep(for: .milliseconds(500))
            } catch let e as AgentError where Self.lacksMethod(e) || Self.shellNotReady(e) {
                break
            } catch {
                return
            }
        }
        try? await rpc("pane.send_text", ["pane_id": .string(paneID), "text": .string(agent.rawValue)])
        try? await rpc("pane.send_keys", ["pane_id": .string(paneID), "keys": ["enter"]])
    }
}

/// herdr's answer to `agent.start` in a pane whose shell isn't at its
/// prompt yet.
nonisolated static func shellNotReady(_ e: AgentError) -> Bool {
    e.message.contains("not an available shell")
}
```

测试中也补充了 `shellNotReady` 的判定用例：

```swift
XCTAssertTrue(AgentsModel.shellNotReady(AgentError(message: "agent target pane w2:pK is not an available shell")))
XCTAssertFalse(AgentsModel.shellNotReady(AgentError(message: "agent did not become ready")))
```

### 问题 2: AgentPromptBanner 未固定垂直尺寸，Sheet 动画导致文本行数收缩

**文件**: `ios-native/Alma/Agents/AgentPaneView.swift`

**问题**：`AgentPromptBanner` 在 screen sheet 关闭时会临时受到底部 inset 变化影响。SwiftUI 的 `Text` 在被压缩后重新布局，导致原先显示为多行的提问文本被“压实”成更少行，用户看到内容发生跳变或视觉丢失。根因是视图没有声明自身的理想高度，布局系统在动画过程中使用了不稳定的约束。

```swift
// 问题代码：仅有 padding 等修饰，Text 可被临时压缩并改变行数
        }
    }
        .padding(14)
        .floatingChrome(RoundedRectangle(cornerRadius: 24, style: .continuous), interactive: false)
        .padding(.horizontal, Theme.Spacing.gutter)
```

**修复**：在 `.padding(14)` 前增加 `.fixedSize(horizontal: false, vertical: true)`，明确要求视图按自身理想高度固定，不随外界临时约束改变垂直布局。

```swift
// 修复代码
        }
    }
        // Its own height, always: a sheet coming and going squeezes the
        // bottom inset for a pass, and Text then settles on fewer lines.
        .fixedSize(horizontal: false, vertical: true)
        .padding(14)
        .floatingChrome(RoundedRectangle(cornerRadius: 24, style: .continuous), interactive: false)
        .padding(.horizontal, Theme.Spacing.gutter)
```

### 问题 3: Codex 新会话缺少 `agent_session`，错误回退到终端

**文件**: `ios-native/Alma/Agents/AgentModels.swift`  
**文件**: `ios-native/Alma/Agents/AgentPaneView.swift`

**问题**：Codex 只有在首条消息后才会命名会话，因此在全新 Codex 标签页中，`herdr` 不报告 `agent_session`。旧条件 `pane.hasChat` 为 `false`，导致 `AgentPaneView` 将默认模式选择为 `.screen`，用户看到的是终端而不是聊天空白输入界面。

```swift
// 问题代码
let current = mode ?? (pane.hasChat || agents.restarts[pane.id]?.running == true ? .chat : .screen)
...
if pane.hasChat || agents.restarts[pane.id]?.running == true {
    ToolbarItem(placement: .topBarTrailing) {
        ...
    }
}
```

**修复**：新增 `opensInChat` 计算属性。对于拥有会话的 pane，以及 Claude / Codex / pi 这类依赖聊天的代理，即使尚未产生会话，也默认打开聊天视图。随后将视图模式判断和工具栏判断都切换为 `pane.opensInChat`，并为 `no_agent_session` 错误增加引导用户发送首条消息的提示。

```swift
// 修复代码
var opensInChat: Bool {
    hasChat || agent == "claude" || agent == "codex" || agent == "pi"
}

// AgentPaneView 中
let current = mode ?? (pane.opensInChat || agents.restarts[pane.id]?.running == true ? .chat : .screen)
...
if pane.opensInChat || agents.restarts[pane.id]?.running == true {
    ToolbarItem(placement: .topBarTrailing) {
        ...
    }
}
```

同时对 `no_agent_session` 的错误提示做出区分：

```swift
case "no_agent_session" where pane.opensInChat: Text("Send \(pane.agentName) a message to start.")
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `42e61c80` | 修复新 pi / Codex 标签页无法再次启动代理的问题：对 `agent.start` 增加 shell 未就绪重试，并摆脱静默失败 |
| `2f8f10f1` | 修复代理提问 Banner 在 screen sheet 关闭后行数收缩的问题：固定其垂直尺寸 |
| `2c07aad7` | 修复新 Codex 标签页应打开聊天视图而非终端的问题：新增 `opensInChat` 并对无会话代理提供首条消息引导 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能不可用** | 高 | 新建 pi / Codex 标签页时代理启动失败，用户面对裸终端提示符，无法直接与代理交互 |
| **默认视图错误** | 高 | 新 Codex 标签页错误打开终端，用户需要手动切换或无法理解下一步如何开始聊天 |
| **内容跳变/丢失** | 中 | 代理提问 Banner 在 sheet 关闭后文本行数收缩，可能导致问题内容难以阅读或产生混淆 |
| **操作受阻** | 中 | 用户需重试、手动输入命令或切换视图才能恢复预期工作流 |

## 经验教训

### 1. 异步资源就绪竞态必须显式处理，不能吞掉未知错误

`agent.start` 依赖新 shell 已就绪，这是一个典型的异步资源竞态。旧代码不仅没有重试，还用 `catch {}` 吞掉所有非预期错误。任何与后端 RPC、shell、文件系统或外部进程交互的启动路径，都应区分“可重试的暂时性错误”和“不可恢复错误”，并保留错误日志。

**行动项**: 审查所有 `catch {}` 空异常处理，统一替换为错误分类、日志记录或显式重试。

### 2. 会话/视图模式不能只依赖后端已有的会话元数据

Codex 的首条消息后才产生 session 名称，意味着新会话阶段 `hasChat` 可能为 `false`。如果客户端只根据 `hasChat` 决定显示聊天还是终端，就会出现“应该能开始聊天，但 UI 给出错误入口”的问题。客户端需要对代理能力有独立建模，至少要有默认打开聊天视图的启发式规则。

**行动项**: 为代理类型增加能力元数据，明确其是否默认 chat-first，并在单元测试中覆盖“无 session 的新会话”场景。

### 3. SwiftUI 跨 Sheet 和安全区动画的视图必须声明稳定尺寸

Sheet 出现/消失会临时改变底部 inset，导致未固定尺寸的 `Text` 在动画中重新布局。这类布局抖动需要显式 `.fixedSize(horizontal: false, vertical: true)` 或更稳定的高度约束，否则会破坏用户正在阅读的内容。

**行动项**: 对关键提示、输入框和聊天内容区域做布局稳定性评审，并增加 sheet 收起场景的 UI 测试。

## 预防措施

### 短期

- [ ] 为 `agent.start` 添加集成测试，模拟 shell rc 慢、`shellNotReady` 重试成功以及最终 fallback。
- [ ] 添加 `opensInChat` 单元测试，覆盖 Codex / pi / Claude 新会话没有 `agent_session` 的情况。
- [ ] 为 `AgentPromptBanner` 添加 UI 测试，覆盖 sheet 关闭后文本高度不收缩。
- [ ] 全面搜索并消除 iOS 代理标签页中的空 `catch {}`，至少添加日志或错误分类。

### 长期

- [ ] 抽象统一的 RPC 客户端重试策略，支持可重试错误分类、退避和日志。
- [ ] 将代理是否默认打开聊天等能力从后端接口显式建模，减少客户端硬编码启发式。
- [ ] 建立 SwiftUI 布局稳定性规范，明确哪些视图在跨 sheet、安全区变化、键盘弹出时需要 `.fixedSize` 或等效稳定约束。

## 相关文档

- `ios-native/Alma/Agents/AgentsModel.swift` - 代理启动逻辑、`agent.start` 重试和错误分类
- `ios-native/Alma/Agents/AgentModels.swift` - `HerdrPane` 会话状态与新增 `opensInChat`
- `ios-native/Alma/Agents/AgentPaneView.swift` - Chat / screen 视图选择、无会话提示、`AgentPromptBanner` 布局
- `ios-native/AlmaTests/AgentScreenTests.swift` - `lacksMethod` 与 `shellNotReady` 错误分类测试