# Postmortem: computer-use 动作执行后的截图与上下文传递问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-115 |
| **严重级别** | P1 - 高优先级（核心功能错误，导致动作执行结果误判与部分工具调用失败） |
| **影响范围** | 所有使用 `computer-use` 进行点击、键盘输入、拖拽、右键等动作，并依赖动作后截图/状态回传的用户；以及通过 `bundle`（未显式传 `pid`）调用像素坐标/键盘类工具的用户 |
| **发生时间** | 2026-04-24 03:33 ~ 2026-04-24 03:51 |
| **持续时间** | 约 18 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故涉及 `computer-use` 工具链中的两个相关问题，均发生在“动作执行后立即获取应用状态”的关键路径上。

第一个问题是**动作后的截图时序错误**。在 `AXUIElementPerformAction` 与 `CGEventPostToPid` 返回时，目标应用通常只是“已接收事件”，但其 UI 的可见效果（如按钮按下、菜单弹出、文本回显、滚动完成）往往会在一个或多个 vsync 之后才真正渲染出来，尤其在 Electron/CEF 应用上常见 200~500ms 延迟。由于 MCP 包装层会在动作返回后立即调用 `get_app_state`，导致大量“动作后截图”实际上截到的是**动作前画面**。用户层面表现为：工具报告“click ok / typed ok / pressed ok”，但紧随其后的截图和上下文却仍显示旧界面，造成模型误判“点击未生效”或“输入未成功”，进一步诱发重复点击、重复输入、错误推理和后续链式操作偏差。

第二个问题是**上下文传递不完整**。在 TypeScript MCP 包装层中，若调用方以 `bundle` 作为目标应用标识（这是常见用法，因为 `bundle` 足以定位应用），部分像素坐标类和键盘类工具在转发到 daemon 时只传了 `pid`，没有同时转发 `bundle`。当调用方未提供 `pid` 时，daemon 实际接收到的是包含 `{x, y}` 或键盘参数但**没有 `pid`、也没有 `bundle`** 的请求，导致其无法解析目标进程并直接报错，例如 `click by pixel requires either pid or bundle`。这使得一部分本应合法的工具调用在 MCP → daemon 边界被错误拒绝。

这两个问题叠加后，会同时影响**动作执行的可观测性**与**动作调用的可达性**：前者造成“执行成功但截图像没执行”，后者造成“明明提供了 bundle 却报参数缺失”。虽然不涉及数据泄漏或安全越权，但会显著破坏自动化操作的可靠性，因此定级为 P1。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-04-24 03:33 | 修复动作后截图抓到动作前画面的问题，为 9 个变更类命令引入 settle 机制 | `7c1a7a12` |
| 2026-04-24 03:51 | 修复 MCP 包装层未将 `bundle` 转发给 daemon，导致像素/键盘工具错误报参问题 | `30fefe29` |

## 根因分析

### 问题 1: 动作执行完成的判定基于“事件已接收”，而非“界面已渲染”

**文件**: `computer-use/src/Daemon.swift`

**问题**：  
daemon 在处理点击、输入、按键、拖拽、右键、滚动等变更型命令时，调用底层 Accessibility 或事件注入 API 后立即返回。系统 API 的返回语义是：目标进程的 runloop 已接受该事件，而不是该事件的视觉结果已经呈现到窗口缓冲区。上层 MCP 包装器随后立刻调用 `get_app_state` 获取“动作后截图”，由此形成典型竞态条件：  
- 动作执行：已经投递成功  
- 屏幕更新：尚未完成  
- 截图采集：过早发生  

在 Electron/CEF 等 UI 管线较重的应用中，这个延迟足以让大量“动作后截图”仍然显示动作前状态。根据 commit 注释，约 **60%** 的 post-action screenshots 呈现 pre-click frame。

**问题代码**：

```swift
// 问题代码
try AXBridge.clickAtPoint(
    at: p, pid: pid,
    button: button, clickCount: clickCount, showCursor: show
)
return [
    "clicked_at": ["x": p.x, "y": p.y],
    "button": button.rawValue,
    "clicks": clickCount,
]
```

```swift
// 问题代码
try AXBridge.click(
    ref: ref, store: store, strategy: strategy,
    button: button, clickCount: clickCount, showCursor: show
)
return ["clicked": ref, "strategy": strategy.rawValue,
        "button": button.rawValue, "clicks": clickCount]
```

```swift
// 问题代码
try AXBridge.type(ref: ref, text: text, replace: replace, store: store, showCursor: show)
return ["typed": ref, "length": text.count]
```

```swift
// 问题代码
try EventDispatch.typeText(text, pid: pid)
return ["typed": true, "length": text.count]
```

```swift
// 问题代码
try EventDispatch.pressKey(combo, pid: pid)
return ["pressed": combo]
```

```swift
// 问题代码
try AXBridge.performSecondaryAction(ref: ref, store: store, showCursor: show)
return ["opened_menu": ref]
```

```swift
// 问题代码
try AXBridge.drag(
    from: fromP, to: toP,
    pid: pid, button: button, showCursor: show
)
return ["dragged": [
    "from": ["x": fromP.x, "y": fromP.y],
    "to": ["x": toP.x, "y": toP.y],
]]
```

```swift
// 问题代码
try AXBridge.setValue(ref: ref, value: value, store: store)
return ["set": ref]
```

```swift
// 问题代码
try AXBridge.scroll(ref: ref, direction: dir, pages: pages, store: store, showCursor: show)
return ["scrolled": dir, "pages": pages]
```

**修复**：  
为 9 个有副作用的命令统一引入 `settlePrelude / settlePostlude` 机制：

1. **动作前**：对目标窗口计算一个廉价像素哈希 `cheapWindowPixelHash` 作为 baseline  
2. **动作后**：每 40ms 轮询同一窗口的像素哈希  
3. 若哈希变化，则认为界面已发生可见更新，立即返回  
4. 若在 `settle_ms`（默认 600ms）内始终未变化，则超时返回  
5. 若无法解析窗口 ID，则以 best-effort 方式跳过等待，不阻塞流程  

这将“动作后截图”的时机从“事件被接收后立刻截图”修正为“窗口发生可见变化后再截图（或预算超时）”，显著降低 pre-action frame 被误认为 post-action state 的概率。

**修复代码**：

```swift
// 修复代码
let settleMs = req.args.int("settle_ms") ?? 600
let settleTok = settlePrelude(pid: pid)
try AXBridge.clickAtPoint(
    at: p, pid: pid,
    button: button, clickCount: clickCount, showCursor: show
)
settlePostlude(settleTok, budgetMs: settleMs)
return [
    "clicked_at": ["x": p.x, "y": p.y],
    "button": button.rawValue,
    "clicks": clickCount,
]
```

```swift
// 修复代码
let settleMs = req.args.int("settle_ms") ?? 600
let settleTok = settlePrelude(pid: resolveSettlePid(req, ref: ref))
try AXBridge.click(
    ref: ref, store: store, strategy: strategy,
    button: button, clickCount: clickCount, showCursor: show
)
settlePostlude(settleTok, budgetMs: settleMs)
return ["clicked": ref, "strategy": strategy.rawValue,
        "button": button.rawValue, "clicks": clickCount]
```

```swift
// 修复代码
let settleMs = req.args.int("settle_ms") ?? 600
let settleTok = settlePrelude(pid: resolveSettlePid(req, ref: ref))
try AXBridge.type(ref: ref, text: text, replace: replace, store: store, showCursor: show)
settlePostlude(settleTok, budgetMs: settleMs)
return ["typed": ref, "length": text.count]
```

```swift
// 修复代码
let settleMs = req.args.int("settle_ms") ?? 600
let settleTok = settlePrelude(pid: pid)
try EventDispatch.typeText(text, pid: pid)
settlePostlude(settleTok, budgetMs: settleMs)
return ["typed": true, "length": text.count]
```

```swift
// 修复代码
let settleMs = req.args.int("settle_ms") ?? 600
let settleTok = settlePrelude(pid: pid)
try EventDispatch.pressKey(combo, pid: pid)
settlePostlude(settleTok, budgetMs: settleMs)
return ["pressed": combo]
```

```swift
// 修复代码
let settleTok = settlePrelude(pid: resolveSettlePid(req, ref: ref))
try AXBridge.performSecondaryAction(ref: ref, store: store, showCursor: show)
settlePostlude(settleTok, budgetMs: settleMs)
return ["opened_menu": ref]
```

```swift
// 修复代码
let settleMs = req.args.int("settle_ms") ?? 600
let settleTok = settlePrelude(pid: pid)
try AXBridge.drag(
    from: fromP, to: toP,
    pid: pid, button: button, showCursor: show
)
settlePostlude(settleTok, budgetMs: settleMs)
return ["dragged": [
    "from": ["x": fromP.x, "y": fromP.y],
    "to": ["x": toP.x, "y": toP.y],
]]
```

```swift
// 修复代码
let settleMs = req.args.int("settle_ms") ?? 600
let settleTok = settlePrelude(pid: resolveSettlePid(req, ref: ref))
try AXBridge.setValue(ref: ref, value: value, store: store)
settlePostlude(settleTok, budgetMs: settleMs)
return ["set": ref]
```

```swift
// 修复代码
let settleMs = req.args.int("settle_ms") ?? 600
let settleTok = settlePrelude(pid: resolveSettlePid(req, ref: ref))
try AXBridge.scroll(ref: ref, direction: dir, pages: pages, store: store, showCursor: show)
settlePostlude(settleTok, budgetMs: settleMs)
return ["scrolled": dir, "pages": pages]
```

同时新增了专门的 settle 辅助实现：

```swift
// 修复代码
fileprivate struct SettleToken {
    let windowId: CGWindowID?
    let baselineHash: UInt32
}

fileprivate func settlePrelude(pid: pid_t?) -> SettleToken {
    guard let p = pid else { return SettleToken(windowId: nil, baselineHash: 0) }
    let wid: CGWindowID? = {
        mappingLock.lock(); defer { mappingLock.unlock() }
        return lastMapping[p]?.windowId ?? WindowList.topWindow(for: p)?.id
    }()
    guard let w = wid else { return SettleToken(windowId: nil, baselineHash: 0) }
    return SettleToken(windowId: w, baselineHash: cheapWindowPixelHash(windowId: w))
}

fileprivate func settlePostlude(_ token: SettleToken, budgetMs: Int = 600) {
    guard let w = token.windowId, token.baselineHash != 0, budgetMs > 0 else { return }
    let deadline = Date().addingTimeInterval(Double(budgetMs) / 1000.0)
    while Date() < deadline {
        let cur = cheapWindowPixelHash(windowId: w)
        if cur != 0 && cur != token.baselineHash { return }
        Thread.sleep(forTimeInterval: 0.04)
    }
}

fileprivate func resolveSettlePid(_ req: Request, ref: String? = nil) -> pid_t? {
    if let p = resolveActionPid(req) { return p }
    guard let r = ref else { return nil }
    return store.resolve(r)?.pid
}
```

---

### 问题 2: MCP 包装层未完整透传目标上下文，导致 daemon 无法解析目标应用

**文件**: `electron/mcp-servers/computer-use.ts`

**问题**：  
MCP 层对部分工具请求做了目标标准化（`normalizeTarget(args)`），允许调用方以 `pid` 或 `bundle` 指定目标应用。但在实际转发到 daemon 时，像素坐标路径与键盘类路径只发送了 `pid`，漏掉了 `bundle`。这造成一个典型的“接口契约在中间层被截断”的问题：

- 工具调用层：用户传入了合法的 `bundle`
- MCP 包装层：识别到了 `bundle`
- daemon 调用层：只收到 `pid`，但 `pid` 为空
- daemon 校验：认为既无 `pid` 也无 `bundle`，直接报错

这类问题尤其容易出现在“多表示形式的目标标识”场景中：上游支持 `pid | bundle`，下游也支持 `pid | bundle`，但中间层错误地假设“只传 pid 就够了”。

**问题代码**：

```typescript
// 问题代码
if (target.pid !== undefined) payload.pid = target.pid;
```

```typescript
// 问题代码
await daemon.call('type_text', { text: args.text, pid: target.pid });
```

```typescript
// 问题代码
await daemon.call('press_key', { key: args.key, pid: target.pid });
```

```typescript
// 问题代码
await daemon.call('drag', {
    start_x: args.start_x,
    start_y: args.start_y,
    end_x: args.end_x,
    end_y: args.end_y,
    coord_space: args.coord_space ?? 'screenshot',
    button: args.button ?? 'left',
    pid: target.pid,
    show_cursor: true,
});
```

**修复**：  
在五个受影响工具中，同时转发 `target.bundle` 给 daemon：`click`、`perform_secondary_action`、`drag`、`type_text`、`press_key`。由于 daemon 侧的 `resolveActionPid` 已实现“若 pid 和 bundle 同时存在则优先 pid”的逻辑，因此增加 `bundle` 不会引入冲突，反而使“仅 bundle”调用恢复正常。

**修复代码**：

```typescript
// 修复代码
if (target.pid !== undefined) payload.pid = target.pid;
if (target.bundle !== undefined) payload.bundle = target.bundle;
```

```typescript
// 修复代码
await daemon.call('type_text', { text: args.text, pid: target.pid, bundle: target.bundle });
```

```typescript
// 修复代码
await daemon.call('press_key', { key: args.key, pid: target.pid, bundle: target.bundle });
```

```typescript
// 修复代码
await daemon.call('drag', {
    start_x: args.start_x,
    start_y: args.start_y,
    end_x: args.end_x,
    end_y: args.end_y,
    coord_space: args.coord_space ?? 'screenshot',
    button: args.button ?? 'left',
    pid: target.pid,
    bundle: target.bundle,
    show_cursor: true,
});
```

---

### 问题 3: “状态采集”与“动作执行”之间缺少统一的一致性协议

**文件**: `computer-use/src/Daemon.swift`, `electron/mcp-servers/computer-use.ts`

**问题**：  
从系统设计上看，本次事故并不只是单点 bug，而是暴露了一个更深层的问题：**动作执行完成**、**目标应用可见状态稳定**、**状态采集可供后续推理使用**，这三个阶段在架构上没有形成统一协议。

现有链路近似如下：

```
MCP tool call
   -> daemon 执行动作
   -> 动作 API 返回
   -> MCP respond()
   -> get_app_state
   -> 返回截图与上下文
```

该流程隐含地把“动作 API 返回”视作“状态可采集”的时刻，这是错误抽象。实际上，正确抽象应当是：

```
动作已投递
   ≠ 动作已生效
   ≠ 视觉状态已稳定
   ≠ 截图适合作为后续推理输入
```

本次修复通过 `settlePrelude / settlePostlude` 在 daemon 侧补上了这一协议缺口，但这也说明此前系统边界没有明确约定“何时允许上层取 post-action state”。

**问题代码**：

```swift
// 问题代码
// 动作完成后直接返回，上层随即获取 get_app_state
try EventDispatch.pressKey(combo, pid: pid)
return ["pressed": combo]
```

```typescript
// 问题代码
// 上层依赖 daemon 返回后立即 respond(...)，进而获取 target 状态
return respond(`pressed ${args.key}`, target);
```

**修复**：  
修复在 daemon 一侧引入“可见变化等待”语义，让所有变更型命令在返回前尽量等待目标窗口进入新的视觉状态；并在 TS 包装层保证目标标识完整透传，避免状态采集时连目标进程都无法确定。

这属于典型的**协议补全**：不是单纯加 sleep，而是基于目标窗口内容哈希进行 best-effort 的条件等待，并允许通过 `settle_ms` 显式扩展预算，兼顾准确性与性能。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `7c1a7a12` | fix(computer-use): post-action screenshots capture effect, not pre-action frame |
| `30fefe29` | fix(computer-use-mcp): forward bundle alongside pid for pixel/keyboard tools |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **动作后截图错误** | 高 | 点击、输入、右键、滚动、拖拽后，截图和上下文常显示动作前画面 |
| **模型推理偏差** | 高 | 上层 agent 可能误判“点击未生效/输入失败”，进而重复执行动作或走错分支 |
| **像素类操作失败** | 高 | 用户仅传 `bundle` 调用 `click`、`perform_secondary_action`、`drag` 时，daemon 侧会报缺少目标参数 |
| **键盘类操作失败** | 高 | 用户仅传 `bundle` 调用 `type_text`、`press_key` 时，调用会被错误拒绝 |
| **自动化稳定性下降** | 中 | 同一脚本在不同应用、不同渲染延迟条件下表现不一致，降低可重复性 |
| **额外等待成本** | 低 | 某些“无可见变化”的动作会消耗默认 600ms settle 预算，但属于可接受权衡 |

## 经验教训

### 1. 动作 API 返回不等于 UI 已稳定

底层自动化 API 通常只保证“事件已送达/已被接受”，不保证目标应用已完成布局、渲染和视觉反馈。任何依赖“动作后截图”或“动作后状态”的系统，都必须显式建立“状态稳定”的判定机制。

**行动项**: 为所有会触发后续截图/状态采集的变更型工具建立统一的 settle 协议，并在接口文档中明确“返回语义”。

### 2. 中间层必须完整保持接口契约

当上下游都支持 `pid | bundle` 这样的多种目标描述时，中间层不应做隐式收缩，更不能只转发其中一种表示。否则会形成“上游合法、下游失败”的灰色兼容问题，排查成本高且用户难以理解。

**行动项**: 对 MCP → daemon 的所有工具参数建立契约测试，确保可选字段在转发链路中不被丢弃。

### 3. 状态采集链路需要围绕“用户可见结果”设计，而不是围绕“代码执行完成”设计

本次问题的本质是系统以实现视角定义“完成”，而不是以用户视角定义“完成”。对于 computer-use 这类以截图和界面状态为核心反馈信号的系统，后者才是正确的抽象。

**行动项**: 将“动作后可观测一致性”纳入工具设计准则，新增对渲染延迟较大的应用（如 Electron/CEF）的专项回归测试。

## 预防措施

### 短期
- [ ] 为 `click`、`drag`、`type_text`、`press_key`、`perform_secondary_action` 等工具添加仅 `bundle` 场景的集成测试
- [ ] 为所有变更型命令添加“动作后截图应不同于动作前截图”的回归测试
- [ ] 为 `settle_ms` 增加日志埋点，记录实际等待时长、是否命中哈希变化、是否走 no-op 分支
- [ ] 审查所有 MCP 包装器，确认目标参数 `pid` / `bundle` / `ref` 在各路径下传递完整一致

### 长期
- [ ] 建立统一的 post-action consistency 框架，将“动作执行 + 稳定等待 + 状态采集”封装为标准模式
- [ ] 引入端到端测试矩阵，覆盖原生 App、Electron、CEF 等不同渲染模型
- [ ] 评估将“窗口内容变化检测”扩展为更可靠的稳定判据，例如结合 AX 属性变化、窗口结构变化或事件确认机制
- [ ] 建立工具调用契约自动校验，防止中间层在重构中再次丢失可选上下文字段

## 相关文档

- `computer-use/src/Daemon.swift` - daemon 侧动作执行与 post-action settle 逻辑
- `electron/mcp-servers/computer-use.ts` - MCP 包装层目标参数透传与工具注册逻辑