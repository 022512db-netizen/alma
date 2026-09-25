# Postmortem: iOS线程生成期间UI状态修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-274 |
| **严重级别** | P2 - 中等 (UI 状态显示问题) |
| **影响范围** | 所有在 iOS 原生应用中使用线程生成期间相关功能的用户 |
| **发生时间** | 2026-09-25 |
| **持续时间** | 约 1 小时 33 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

在 iOS 原生应用（Alma）中，线程生成期间存在两个独立的 UI 状态缺陷，导致用户看到的界面信息不完整或不及时。

第一个问题与工作区按钮相关：当一个全新线程的第一轮对话触发会话工作区分配时，桌面端会广播 `thread_workspace_set` 事件，但 iOS 端完全忽略了该事件。结果，缓存的线程数据中 `workspaceId` 始终为 `nil`，导致工作区按钮（文件夹图标）只有在用户离开并重新进入线程后才会出现。对于正在生成第一轮回复的线程，用户无法及时访问工作区。

第二个问题与工具行显示相关：在工具执行过程中，终端的 `tool_output_set` 增量仅携带最终的非字符串参数（字符串参数已通过 `tool_input_append` 完整到达）。而 iOS 端的 DeltaAccumulator 错误地用这些非字符串参数**替换**了部件原有的 `input`，导致 Bash 工具行在生成期间只显示 “Ran”，而丢失了命令和描述信息，直到回合结束的快照重新填充后才恢复。此外，`part_update` 处理逻辑从原始快照 (`raw`) 重建部件，丢失了增量累积的 `input/output/state` 等字段。

这两个缺陷都属于 UI 状态同步问题，虽未造成数据丢失或安全风险，但显著降低了用户在生成期间的体验和可读性。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-25 16:10 | 修复工具行在生成期间丢失命令/描述的问题 | `b9fdb3cc` |
| 2026-09-25 17:43 | 修复文件夹按钮在线程中途获得工作区时未能即时显示的问题 | `513f7b1a` |

## 根因分析

### 核心问题：iOS 端未完整处理线程生成期间的增量事件，且状态合并逻辑不完整

两个缺陷均源于对增量事件的处理不一致：一是完全忽略了一个重要的状态变更事件，二是在合并增量时采用了替换而非累积策略，导致已有状态丢失。

### 具体问题分解

#### 问题 1: 未处理 `thread_workspace_set` 事件导致工作区按钮不显示

**文件**: `ios-native/Alma/App/AppModel.swift`, `ios-native/Alma/Chat/ThreadModel.swift`

**问题**：当新线程的第一轮对话触发会话工作区分配时，桌面端会广播 `thread_workspace_set` 事件，但 iOS 端的事件分发器没有处理该事件。因此，`AppModel` 中的线程列表和当前打开的 `ThreadModel` 中的 `workspaceId` 均未更新，文件夹按钮（工作区入口）在生成期间不可见，只有离开并重新进入线程后从服务端重新拉取数据才会显示。

```swift
// 修复前 - AppModel.swift
// 事件 switch 未处理 thread_workspace_set，直接落到默认分支被忽略
// 线程列表中的 workspaceId 保持为 nil

// 修复前 - ThreadModel.swift
case "generation_completed", "generation_error", "message_deleted", "message_rollback", "thread_updated", "title_generated":
    Log.chat.info("\(e.type) messages=\(messages.count)\(e.type == "generation_error" ? " error=\(lastError ?? "")" : "")")
```

**修复**：在 `AppModel` 和 `ThreadModel` 的事件处理中新增对 `thread_workspace_set` 的 case，从事件数据中提取线程 ID 和 workspaceId，并更新对应缓存。这样无论是线程列表中的线程，还是当前打开的线程模型，都能立即获得工作区信息，无需重新进入线程。

```swift
// 修复后 - AppModel.swift
case "thread_workspace_set":
    if let id = e.data["id"]?.string, let ws = e.data["workspaceId"]?.string, !ws.isEmpty,
       let i = threads.firstIndex(where: { $0.id == id }) { threads[i].workspaceId = ws }
```

```swift
// 修复后 - ThreadModel.swift
case "generation_completed", "generation_error", "message_deleted", "message_rollback", "thread_updated", "thread_workspace_set", "title_generated":
    Log.chat.info("\(e.type) messages=\(messages.count)\(e.type == "generation_error" ? " error=\(lastError ?? "")" : "")")
// ...
case "thread_workspace_set":
    // A workspace assigned mid-turn (a fresh thread's first turn
    // provisions one). The desktop patches its cached thread from
    // this event too; without it the folder button only appears
    // on the next fetch, i.e. after leaving and re-entering.
    if e.data["id"]?.string == threadId, let ws = e.data["workspaceId"]?.string, !ws.isEmpty {
        thread?.workspaceId = ws
    }
```

#### 问题 2: DeltaAccumulator 错误地替换和重建部件导致工具行信息不完整

**文件**: `ios-native/Alma/Chat/DeltaAccumulator.swift`

**问题**：DeltaAccumulator 在处理增量事件时存在两个逻辑缺陷：

1. **`part_update` 从原始快照重建部件**：在处理 `part_update` 时，代码从消息的原始 `raw` 数据合并 `updates` 后创建新的 `Part` 实例。但 `raw` 仅代表部件最初添加时的状态，并不包含后续通过 `tool_input_append` 和 `tool_output_set` 累积的 `input`、`output` 等字段。因此重建后这些累积字段全部丢失。

2. **`tool_output_set` 替换而非合并输入**：终端工具输出设置事件只包含最终的非字符串参数（字符串参数已通过 `tool_input_append` 到达）。原代码用这些非字符串参数直接替换 `message.parts[idx].input`，导致原先累积的命令和描述被覆盖，只留下非字符串参数（例如只有 “Ran”），直到回合结束的快照重新填充。

```swift
// 修复前 - DeltaAccumulator.swift
case "part_update":
    guard let idx = resolveIndex(d), let updates = d.json["updates"] else { return false }
    let merged = message.parts[idx].raw.merging(updates)
    var p = Part(merged, index: idx)
    p.streamingOutput = message.parts[idx].streamingOutput
    message.parts[idx] = p
    return true

case "tool_output_set":
    // ...
    if let input = d.json["input"], !input.isNull { message.parts[idx].input = input }
```

**修复**：

- 在 `part_update` 中，先保存 `old` 部件，然后仅当 `updates` 中不包含某个字段时才保留 `old` 中累积的值，确保增量更新不会覆盖已累积的字段。
- 在 `tool_output_set` 中，仅当 `input` 为对象时（即非字符串参数的 terminal transition）才**合并**到现有 `input`，而不是替换。

```swift
// 修复后 - DeltaAccumulator.swift
case "part_update":
    guard let idx = resolveIndex(d), let updates = d.json["updates"] else { return false }
    // Desktop rule: updates land on the live part (Object.assign).
    // `raw` is the part as it was added, so a rebuild from it would
    // drop everything the appends and output sets accumulated since;
    // carry those fields over unless this update replaces them.
    let old = message.parts[idx]
    let merged = old.raw.merging(updates)
    var p = Part(merged, index: idx)
    if updates["input"] == nil { p.input = old.input }
    if updates["output"] == nil { p.output = old.output }
    if updates["state"] == nil { p.state = old.state }
    if updates["errorText"] == nil { p.errorText = old.errorText }
    p.streamingOutput = old.streamingOutput
    message.parts[idx] = p
    return true

case "tool_output_set":
    // ...
    // The terminal transition carries only the final NON-STRING args
    // (server.ts: strings already arrived in full through the append
    // path). Merge them in, as the desktop does; replacing the input
    // with them threw the command/description away until the turn's
    // final snapshot refilled it ("Ran" with nothing after it while
    // the thread was generating).
    if let input = d.json["input"], input.object != nil {
        message.parts[idx].input = message.parts[idx].input.merging(input)
    }
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `b9fdb3cc` | fix(ios): a tool row keeps its command/description while the thread is generating |
| `513f7b1a` | fix(ios): the folder button appears as soon as a thread gets its workspace mid-turn |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能访问延迟** | 中 | 新线程第一轮生成期间工作区按钮不可见，用户无法及时访问工作区 |
| **信息可读性下降** | 中 | 工具行在生成期间仅显示 “Ran” 或缺少命令/描述，用户难以判断工具执行详情 |
| **体验不一致** | 低 | iOS 端与桌面端行为不一致，桌面端已正确处理但移动端延迟修复 |
| **操作混淆** | 低 | 用户可能认为工具执行未正确开始，或工作区未生成 |

## 经验教训

### 1. 事件处理必须覆盖所有关键状态变更，不能假设某些事件可忽略

`thread_workspace_set` 事件在桌面端已被处理，但 iOS 端完全忽略了它，导致依赖该事件的状态不同步。此类遗漏源于对事件重要性的判断失误，而非技术难点。

**行动项**: 审查所有事件类型，建立事件处理对照表，确保每个端（桌面/移动）都对齐处理每个关键事件。对于新增事件，同步更新所有客户端的处理逻辑。

### 2. 增量更新必须保留已累积状态，不能从原始快照重建

在处理增量事件时，使用原始快照 (`raw`) 重建部件会丢失所有后续增量累积的字段。正确的做法是在现有状态上合并更新，仅对更新中显式提供的字段进行覆盖。

**行动项**: 对 DeltaAccumulator 所有处理逻辑进行审计，统一“合并优先”原则，并为增量更新编写单元测试覆盖累积字段保留场景。

### 3. 跨端逻辑应保持一致，避免行为漂移

本事故中的两个问题在桌面端都已经有了正确实现（`part_update` 的保留累积字段和 `thread_workspace_set` 的处理），但 iOS 端未同步这些逻辑，导致行为不一致。

**行动项**: 建立跨端代码对齐机制，定期检查桌面端与 iOS 端在处理相同事件时的逻辑差异，尤其是增量更新和事件分发部分。

## 预防措施

### 短期

- [ ] 为 DeltaAccumulator 增加单元测试，覆盖 `part_update`、`tool_output_set`、`tool_input_append` 的连续增量合并场景
- [ ] 在 iOS 端事件分发器中增加未处理事件的告警日志，便于发现被忽略的事件类型
- [ ] 手动回归测试：新线程第一轮生成时验证工作区按钮立即出现；工具行在生成期间完整显示命令和描述

### 长期

- [ ] 将增量合并逻辑抽象为共享的跨端组件或规范，避免各端重复实现导致的不一致
- [ ] 建立事件协议统一文档，所有客户端基于同一份事件处理规范进行开发
- [ ] 引入 E2E 测试覆盖线程生成期间的 UI 状态变化，包括工作区按钮和工具行显示

## 相关文档

- `ios-native/Alma/App/AppModel.swift` - 应用级线程列表事件处理，新增 `thread_workspace_set` 处理
- `ios-native/Alma/Chat/ThreadModel.swift` - 当前线程模型事件处理，新增 `thread_workspace_set` 处理
- `ios-native/Alma/Chat/DeltaAccumulator.swift` - 增量事件累积器，修复 `part_update` 和 `tool_output_set` 的合并逻辑