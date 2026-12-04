# Postmortem: 计算机使用按键报告与元素索引修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-189 |
| **严重级别** | P2 - 高（功能核心路径不准确，可能导致 AI 智能体行为偏离期望） |
| **影响范围** | 所有使用计算机使用工具（computer-use）进行按键、文本输入及元素交互的 AI 智能体任务 |
| **发生时间** | 2026-08-06 ~ 2026-08-07 |
| **持续时间** | 约 4 小时（从第一处修复到最后一处修复的提交窗口） |
| **修复 Commits** | 3 个 |

## 事故描述

计算机使用工具在多个交互接口中存在“静默成功”的报告缺陷，导致 AI 智能体在操作后收到错误或不可靠的反馈，进而可能做出错误决策或遗漏必要恢复步骤。具体表现为三个方面：

1. **按键操作（press_key）虚假成功报告**：无论按键组合是否真正投递到目标应用，工具始终返回 `{"pressed": "<组合>"}`，让智能体认为按键已生效。实际上，当目标应用没有键盘焦点时，合成的按键事件会被窗口服务器静默丢弃。AI 智能体在一个无焦点的应用中“按下”快捷键后，可能因未看到预期变化而产生困惑或继续错误操作。

2. **文本输入（type_text）无差别报成功**：与按键类似，即使目标应用没有键窗口，按键事件被丢弃，工具依然返回 `{"typed": true, "length": ...}`，声称输入成功。这导致智能体以为已填写表单或输入命令，而实际上目标字段完全没有变化。

3. **元素索引在增量更新后漂移**：引入树结构差异（diff）传输后，每次读取只传输变化的元素，但元素索引（element_index）仍然按照本次返回列表的顺序从零开始重新编号。这导致同一元素在两次读取之间索引发生改变，智能体持有的索引（如 `element_index 3`）不再指向保存按钮，而指向了另一个元素。此外，diff 基线被所有调用者共享，可能导致智能体的首次读取意外收到增量更新而非完整树，进一步加剧索引错乱。

这些缺陷虽然在部分场景下不会立即导致致命错误，但它们侵蚀了 AI 智能体对操作结果的感知准确性，是自动化流程中“不可靠反馈”的根源。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-06 22:03 | 修复元素索引在 diff 下漂移的问题 | `8634fef8` |
| 2026-08-07 00:54 | 修复 type_text 在无键窗口时仍报告 typed:true | `d2c371e3` |
| 2026-08-07 01:55 | 修复 press_key 返回固定“pressed”而非投递状态 | `c33317ff` |

## 根因分析

### 问题 1：元素索引在 diff 增量传输后重新编号

**文件**: `electron/mcp-servers/computer-use.ts`, `electron/mcp-servers/sky-compat.ts`

**问题**：引入树差异传输后，仅变化的元素通过 diff 返回。在 `renderAppStateText` 中，每次调用都将传入的 `elements` 数组从头编号（`index = refByIndex.length`），导致第二次读取仅返回两个变化元素时，它们被重新编号为 0 和 1，而原来同样元素的索引可能是 3 和 7。智能体持有的索引立即失效。此外，diff 基线是全局共享的，如果其他调用者消费了基线，智能体的首次读取可能返回一个增量（无变化元素），造成空列表或只有少量变化元素的假象。

```typescript
// 问题代码（sky-compat.ts）
for (const el of elements) {
    const ref = typeof el.ref === 'string' ? el.ref : undefined;
    if (!ref) continue;
    const index = refByIndex.length;          // 每次从已有长度递增，对增量列表即重新编号
    refByIndex.push(ref);
    // ...
}
```

```typescript
// 修复代码（sky-compat.ts）
const refByIndex: string[] = [...(opts.carryOver ?? [])];
const indexOfRef = new Map<string, number>();
refByIndex.forEach((r, i) => indexOfRef.set(r, i));

for (const el of elements) {
    const ref = typeof el.ref === 'string' ? el.ref : undefined;
    if (!ref) continue;
    let index = indexOfRef.get(ref);
    if (index === undefined) {
        index = refByIndex.length;
        refByIndex.push(ref);
        indexOfRef.set(ref, index);
    }
    // ...
}
```

同时，在 `computer-use.ts` 中，首次请求且本地没有索引表时，强制请求完整树，防止智能体看到空的增量：

```typescript
// 修复代码（computer-use.ts）
const haveIndices = (skyIndexMap.get(args.app)?.length ?? 0) > 0;
const raw = await daemon.call('get_app_state', {
    bundle: args.app,
    disable_diff: args.disableDiff === true || !haveIndices,  // 无索引时强制全量
});
// 传递 carryOver 索引映射
const { text, refByIndex } = renderAppStateText(elements, {
    instructions,
    diffNote,
    carryOver: raw.elements_are_diff === true ? skyIndexMap.get(args.app) : undefined,
});
```

### 问题 2：type_text 将丢弃的按键事件当成功报告

**文件**: `computer-use/src/Daemon.swift`, `computer-use/src/TypeVerification.swift`（新增）

**问题**：`type_text` 通过向目标 PID 发送合成的键盘事件来模拟输入。如果目标应用没有键窗口（key window），这些事件会被窗口服务器静默丢弃，但发送过程没有异常抛出。原实现根据“未抛异常”就返回 `{"typed": true}`，导致智能体在接收到成功信号后认为文本已输入，但目标界面毫无变化。并且 AX 属性 `focused` 在此场景下不可靠——应用无焦点时，元素仍可能报告 `AXFocused = true`（表示其在应用内部是第一响应者，而非系统级键焦点），任何基于它的前置判断都会通过。

```swift
// 问题代码（Daemon.swift 片段）——无验证，直接返回成功
try EventDispatch.typePhysicalText(text, pid: pid)
settlePostlude(settleTok, budgetMs: settleMs)
return ["typed": true, "length": text.count, "method": "physical_key_events"]
```

**修复**：新增 `TypeVerification` 模块，在输入前对当前焦点元素的文本值进行快照，输入后重新读取同一元素的值进行比对，区分三种结果：

- `.landed`：文本已变化，确认成功。
- `.failed`：可读元素但值未变，说明按键被丢弃。
- `.unverifiable`：元素不可读取（如终端、画布），不能断言失败，返回 `verified: false` 并说明原因。

```swift
// 修复代码（Daemon.swift 中调用TypeVerification）
let verifyBaseline = TypeVerification.baseline(pid: pid)
// ... 执行输入 ...
switch TypeVerification.check(baseline: verifyBaseline, typed: text, pid: pid) {
case .landed:
    return ["typed": true, "length": text.count, "method": method, "verified": true]
case .failed:
    throw CUError.internalError("type_text delivered no text: the target app has no key window ...")
case .unverifiable(let reason):
    return ["typed": true, "length": text.count, "method": method, "verified": false, "verification_note": "..."]
}
```

新文件 `TypeVerification.swift` 实现了 `baseline()` 和 `check()`，并提供了 `hasKeyWindow(pid:)` 方法，通过 `kAXFocusedWindowAttribute` 和 `NSRunningApplication.isActive` 来真实判断键窗口存在性，绕开了 `AXFocused` 的陷阱。

### 问题 3：press_key 假设按键总能送达目标

**文件**: `computer-use/src/Daemon.swift`, `computer-use/src/EventDispatch.swift`

**问题**：`press_key` 在发送按键事件后无条件返回 `{"pressed": combo}`，与 `type_text` 类似，它相信只要合成事件创建并投递成功就代表按键生效。但当一个进程没有键窗口时，合成按键同样被丢弃。原实现曾尝试在 `pressKey` 中加入 `allowActivation()` 等焦点抢夺逻辑，但这样做会导致被覆盖的前台应用被意外夺走焦点，对于单纯按键不值得。最终决定只**观察**而不抢夺焦点，通过 `TypeVerification.hasKeyWindow(pid:)` 返回值给调用方，由 `Daemon` 构造含有 `delivered` 字段的响应，并附带说明。

```swift
// 问题代码（Daemon.swift 片段）
try EventDispatch.pressKey(combo, pid: pid)
settlePostlude(settleTok, budgetMs: settleMs)
return ["pressed": combo]
```

```swift
// 修复代码（EventDispatch.swift 中 pressKey 返回 Bool）
static func pressKey(_ combo: String, pid: pid_t) throws -> Bool {
    // ...
    keyFocusObtained = TypeVerification.hasKeyWindow(pid: pid)
    // ... posting events ...
    return keyFocusObtained
}

// Daemon.swift 中
let keyFocus = try EventDispatch.pressKey(combo, pid: pid)
if keyFocus || (NSRunningApplication(processIdentifier: pid)?.isActive ?? false) {
    return ["pressed": combo, "delivered": true]
}
return [
    "pressed": combo,
    "delivered": false,
    "delivery_note": "the target app does not currently own keyboard focus ..."
]
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `8634fef8` | 修复 diff 传输下元素索引重新编号问题，支持跨次读取的索引稳定性 |
| `d2c371e3` | 为 `type_text` 增加文本投递验证，消除静默假成功报告 |
| `c33317ff` | 为 `press_key` 返回投递状态，区分 `delivered: true/false` 并提供解释 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| 功能准确性 | 高 | 智能体依赖 false positive 的操作反馈，导致任务逻辑错误（如表单未填写、快捷键未执行） |
| 自动化可靠性 | 高 | 元素索引漂移导致智能体对界面元素进行操作时可能点击错误控件或无法定位目标 |
| 可观测性 | 中 | 操作反馈缺乏验证信息，调试困难，用户难以判断操作是否真正执行 |
| 体验干扰 | 低 | 初期尝试焦点抢夺会切换用户前台应用，干扰正常工作（已在最终修复中避免） |

## 经验教训

### 1. 合成事件操作必须添加可达性验证

向其他进程发送合成事件（键盘、鼠标）时，“发送成功”不等于“目标收到”。窗口服务器在多状态下的静默丢弃是不可假设的不变量。应当在可能的情况下对可观测的副作用进行事后确认（如文本值变化），或至少检测目标是否具备接收事件的前提条件（如键窗口），并向调用方传递明确的交付状态。

**行动项**: 对所有向外部进程发送合成事件的操作进行审计，确认是否可能发生静默丢弃，并添加相应的验证步骤或可达性报告。

### 2. 索引、引用等标识符在增量传输下必须保持稳定

引入增量同步（diff）优化传输时，绝不能改变客户端依赖的逻辑标识符（如元素索引）。应当以稳定标识（如元素 ref）为键维护映射，增量更新只修改变化部分而保持原有索引不变。同时，首屏或客户端状态丢失时，必须强制性获取完整数据集，防止客户端在缺失上下文的情况下应用增量。

**行动项**: 为所有具备客户端索引映射的 API 添加稳定性测试，验证增量更新后原有引用不失效，且新增元素追加到末尾。

### 3. 避免滥用系统焦点抢夺，保持用户前台应用稳定

在键盘投递失败时，不应为了“让它成功”而擅自抢夺系统焦点，这会窃取用户正在操作的应用。修复方案选择**观察并诚实报告**，而不是强制改变系统状态，是对用户工作环境的尊重。功能修复不应以牺牲用户体验为代价。

**行动项**: 制定明确的“焦点管理策略”，规定哪些操作允许激活目标应用、哪些仅做报告；并在代码中通过 `allowActivation` 等方式严格控制。

## 预防措施

### 短期
- [ ] 对所有基于事件投递的 computer-use 操作（鼠标点击等）进行可达性审计，添加类似投递状态报告。
- [ ] 为 `TypeVerification` 增加更多元素类型（如 Web 内容、自定义控件）的读取兼容性，减少不可验证场景。
- [ ] 编写集成测试，覆盖目标应用无焦点、后台、元素 diff 更新等场景，验证反馈准确性。

### 长期
- [ ] 建立统一的“操作结果验证框架”，将事后验证模式标准化到所有交互动作中。
- [ ] 将元素索引映射完全迁移到稳定 ref 字符串，不再使用顺序索引，或者由服务端维护虚拟索引层，隔离客户端与传输细节。
- [ ] 完善系统操作的安全边界文档，明确什么情况下可以改变用户环境（如焦点、窗口层次），什么情况必须保持被动观察。

## 相关文档

- `computer-use/src/Daemon.swift` – 按键和文本输入的处理入口，修复了结果报告和验证调用。
- `computer-use/src/EventDispatch.swift` – 底层事件发送，`pressKey` 改为返回投递可能性。
- `computer-use/src/TypeVerification.swift` – 新增模块，提供文本输入验证和键窗口检测。
- `computer-use/build.sh` – 将 TypeVerification.swift 加入编译源列表。
- `electron/mcp-servers/computer-use.ts` – 前端 sky 工具接口，强制无索引时全量拉取并传递 carryOver。
- `electron/mcp-servers/sky-compat.ts` – 元素渲染与索引分配逻辑，实现索引继承与映射。