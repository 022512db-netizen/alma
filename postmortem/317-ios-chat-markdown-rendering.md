# Postmortem: iOS 聊天 Markdown 渲染崩溃与滚动卡顿

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-317 |
| **严重级别** | P1 - 严重（核心聊天渲染崩溃与长会话滚动卡顿） |
| **影响范围** | 所有在 iOS 原生客户端查看包含代码块或长会话聊天的用户；涉及 SwiftUI 渲染、消息比较、Markdown 解析与 JavaScriptCore 代码高亮 |
| **发生时间** | 2026-11-04（修复窗口 00:57 ~ 01:07） |
| **持续时间** | 约 10 分钟（修复阶段；缺陷实际存在时长未在提交中明确） |
| **修复 Commits** | 2 个 |

## 事故描述

iOS 原生客户端在渲染聊天 Markdown 消息时存在两类严重问题，均由渲染路径将昂贵工作堆积到主线程或触发 JavaScriptCore 高风险负载导致。

第一类问题为无标签代码块崩溃。用户消息中如果出现不带语言的 Markdown 围栏代码块，例如：

````markdown
```bash? no, unlabeled:
```
ls -la
```
````

聊天渲染层会把空语言标签转换为 `nil`，并调用 highlight.js 的自动检测（`highlight(code, as: nil)`）。自动检测会加载并运行 highlight.js 内置的全部语法 grammars，执行大量正则表达式。提交记录显示，单行 `ls -la` 围栏即可在模拟器上稳定触发 JavaScriptCore 崩溃：首先在主线程 `regExpCreate` 的 rope resolution 中崩溃；在将高亮移到后台队列后，崩溃又出现在 DFG JIT 线程。带 `bash` 或 `text` 标签的代码块则不会崩溃。

第二类问题为长聊天滚动与流式更新严重卡顿。在 480 条消息的线程上分析发现，主线程大部分时间消耗在消息列表比较上。`JSONSerialization` 返回的字典中字符串被桥接为 `NSString`，在 Swift 中比较时走慢速路径（normalization、`characterAtIndex`）。每次 `messages` 更新和每次 SwiftUI `ForEach` diff 都会对每条消息执行深比较。除此之外，`MessageRow` 未实现 `Equatable`，行视图无法跳过未变化的消息；Markdown 分块/解析和 `MessageText.parse` 没有缓存；highlight.js 代码高亮此前在主线程的 JSContext 中执行；拖拽/滚动回调会无条件写入已相同的 `@State` 值，触发整屏重渲染。

修复后，同一 480 条消息线程在 Release、iPhone 17 Pro 模拟器、40pt/frame 条件下，hitch ratio 从约 390 ms/s 降至约 37 ms/s，最差帧从约 650ms 降至约 57ms。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-04 00:57 | 修复长聊天滚动卡顿（alma-releases#148）：`MessageRow` 实现 `Equatable`、Markdown 解析缓存、代码高亮后台化、`@State` 同值写入保护、JSONValue 改为 native UTF-8 字符串和键 | `8747e9e2` |
| 2026-11-04 01:07 | 修复无标签代码块崩溃：无标签代码块跳过 highlight.js 自动检测，渲染为纯文本，避免 JavaScriptCore 崩溃 | `8ec01498` |

## 根因分析

### 核心问题：渲染路径将昂贵工作堆积到主线程，并对每条消息执行昂贵比较

iOS 聊天渲染路径的核心问题是：任何微小变化都会触发整条消息列表的深比较、行 body 重建、Markdown 解析和 JavaScript 代码高亮。与此同时，无标签代码块会触发 highlight.js 全语法自动检测，这是 JavaScriptCore 上最重的负载之一，成为崩溃的直接诱因。

### 具体问题分解

#### 问题 1：无标签代码块触发 highlight.js 自动检测，导致 JavaScriptCore 崩溃

**文件**: `ios-native/Alma/Markdown/MarkdownBlocks.swift`

**问题**：

`Highlighter.run` 在处理无语言标签的代码块时，把空字符串 `language` 转换为 `nil`，随后调用 `hl.highlight(code, as: nil)`。这会让 highlight.js 进入自动检测模式：加载全部内置 grammar，执行大量正则表达式。提交记录显示，单行 `ls -la` 围栏即可在模拟器上稳定触发 JavaScriptCore 崩溃，崩溃点先在主线程 `regExpCreate` 的 rope resolution，后在高亮移到后台队列后出现在 DFG JIT 线程。

```swift
// 问题代码
guard let hl = engine(dark: isDark) else { return AttributedString(code) }
let lang = language.isEmpty ? nil : language
var ns = hl.highlight(code, as: lang) ?? NSAttributedString(string: code)
```

**修复**：

无标签代码块现在先裁剪空白，如果语言为空则直接构造等宽字体纯文本并写入缓存，完全跳过 highlighter，从根本上避免自动检测。

```swift
// 修复代码
let lang = language.trimmingCharacters(in: .whitespaces)
guard !lang.isEmpty, let hl = engine(dark: isDark) else {
    var plain = AttributedString(code)
    plain.font = .code
    cache.setObject(Entry(plain), forKey: NSNumber(value: key))
    return plain
}
var ns = hl.highlight(code, as: lang) ?? NSAttributedString(string: code)
```

#### 问题 2：JSONValue 字符串比较走 NSString 慢速路径

**文件**: `ios-native/Alma/Support/JSONValue.swift`、`ios-native/Alma/Chat/ChatView.swift`

**问题**：

聊天消息模型通过 `JSONSerialization` 反序列化时，字典中的字符串和键被桥接为 `NSString`。Swift 中这些值在相等性比较时走 `NSString` 慢速路径，包括 normalization 和 `characterAtIndex`。在 `ForEach` diff 和 `messages` 更新时，每条消息都会执行深比较。提交记录明确指出：

> JSONSerialization hands back bridged NSStrings, and they compare through the slow path (normalization, characterAtIndex). Every update of `messages` and every ForEach diff ran a deep compare of every message.

`8747e9e2` 将 `JSONValue` 改为存储 native UTF-8 字符串和键，避免在聊天列表 diff 中反复触发桥接字符串慢速比较。

#### 问题 3：ChatView 每次渲染重复计算消息切片，MessageRow 非 Equatable

**文件**: `ios-native/Alma/Chat/ChatView.swift`、`ios-native/Alma/Chat/MessageRow.swift`

**问题**：

`ChatView.body` 每次渲染都会多次调用 `tailStart`；而 `tailStart` 每次都会遍历整个消息数组以查找最后一条用户消息。此外，`head` 和 `tail` 计算属性会重复生成 `ArraySlice`。`MessageRow` 也没有实现 `Equatable`，SwiftUI 无法跳过未变化行，任何流式增量或滚动状态变化都会重建每行 body。

```swift
// 问题代码
private var tailStart: Int { model.messages.lastIndex(where: { $0.role == .user }) ?? 0 }
private var head: ArraySlice<ChatMessage> { model.messages.prefix(tailStart) }
private var tail: ArraySlice<ChatMessage> { model.messages.suffix(from: min(tailStart, model.messages.count)) }
```

```swift
// 问题代码
struct MessageRow: View {
```

**修复**：

在 `body` 中只计算一次 `split`，并直接使用 `prefix`/`suffix` 构造 `ForEach`；同时给 `MessageRow` 增加 `Equatable` 并在 `ForEach` 上使用 `.equatable()`，使未变化的消息行直接跳过 body。

```swift
// 修复代码
let split = tailStart
...
ForEach(model.messages.prefix(split)) { m in
    MessageRow(message: m, isLast: false, generating: model.isGenerating)
        .equatable()
        .id(m.id)
}
...
ForEach(model.messages.suffix(from: min(split, model.messages.count))) { m in
    MessageRow(message: m, isLast: m.id == model.messages.last?.id, generating: model.isGenerating)
        .equatable()
        .id(m.id)
}
```

```swift
// 修复代码
struct MessageRow: View, Equatable {
```

#### 问题 4：Markdown 解析和代码高亮未缓存且大量运行在主线程

**文件**: `ios-native/Alma/Chat/MessageText.swift`、`ios-native/Alma/Markdown/MarkdownBlocks.swift`

**问题**：

`MessageText.parse` 每次渲染都会重新编译多个正则表达式。这个函数在用户行每次渲染时都会执行；在长会话滚动回看时，每次重新进入屏幕都会触发。`MarkdownText.body` 也会在每次渲染时重新执行 `MarkdownSplitter.split`、CJK 强调修复、链接 favicon 装饰和 cmark 解析。这些操作全部在主线程完成，并且每次产生的值都不同，导致 MarkdownUI 子树无法相等短路。

代码高亮以前也直接在主线程调用 `Highlighter.shared.attributed(...)`。highlight.js 运行在 JavaScriptCore 中，每个代码块需要数十毫秒；创建 JSContext 并加载 1 MB 的 highlight.js 脚本还会让首次显示代码的帧卡住。提交记录还提到，主线程上 JavaScriptCore 在该脚本加载过程中可能触发 collector 崩溃，如 `EXC_BAD_ACCESS in JSString::visitChildren`。

```swift
// 问题代码
static func parse(_ raw: String) -> Parsed {
    var out = Parsed()
    var text = raw
    if let (q, rest) = takeQuote(text) { out.quote = q; text = rest }
    ...
}
```

```swift
// 问题代码
struct MarkdownText: View {
    ...
    var body: some View {
        let blocks = MarkdownSplitter.split(text)
        VStack(alignment: .leading, spacing: 10) {
            ForEach(blocks) { block in
                if block.isCode {
                    CodeBlockView(source: block.text, streaming: streaming && block.id == blocks.count - 1)
                } else {
                    Markdown(WebLinks.decorate(CJKStrong.rescue(block.text)))
                    ...
                }
            }
        }
    }
}
```

```swift
// 问题代码
if streaming || code.count > 20_000 {
    Text(code).font(.code)
} else {
    Text(Highlighter.shared.attributed(code, language: language, dark: scheme == .dark))
        .font(.code)
}
```

**修复**：

`MessageText.parse` 使用 `NSCache` 按原始文本缓存解析结果；`MarkdownCache` 按文本缓存顶层 blocks 和 prose block 的 MarkdownContent；`MarkdownText` 实现 `Equatable`；流式区块保持不缓存，确保流式内容仍能逐帧更新。代码高亮改为在后台串行队列执行，主线程先显示纯文本，颜色返回后通过 `.task(id:)` 回填。

```swift
// 修复代码：MessageText.parse 缓存
private final class Box { let parsed: Parsed; init(_ p: Parsed) { parsed = p } }
nonisolated(unsafe) private static let cache: NSCache<NSString, Box> = {
    let c = NSCache<NSString, Box>(); c.countLimit = 1000; return c
}()

static func parse(_ raw: String) -> Parsed {
    let key = raw as NSString
    if let hit = cache.object(forKey: key) { return hit.parsed }
    let parsed = parseUncached(raw)
    cache.setObject(Box(parsed), forKey: key)
    return parsed
}
```

```swift
// 修复代码：MarkdownCache + Equatable MarkdownText
@MainActor
enum MarkdownCache {
    private final class Blocks { let value: [MarkdownBlock]; init(_ v: [MarkdownBlock]) { value = v } }
    private final class Content { let value: MarkdownContent; init(_ v: MarkdownContent) { value = v } }
    private static let blocks: NSCache<NSString, Blocks> = { let c = NSCache<NSString, Blocks>(); c.countLimit = 400; return c }()
    private static let contents: NSCache<NSString, Content> = { let c = NSCache<NSString, Content>(); c.countLimit = 3000; return c }()

    static func blocks(_ text: String, streaming: Bool) -> [MarkdownBlock] { ... }
    static func content(_ block: String, store: Bool = true) -> MarkdownContent { ... }
}

struct MarkdownText: View, Equatable {
    ...
    var body: some View {
        let blocks = MarkdownCache.blocks(text, streaming: streaming)
        VStack(alignment: .leading, spacing: 10) {
            ForEach(blocks) { block in
                if block.isCode {
                    CodeBlockView(source: block.text, streaming: streaming && block.id == blocks.count - 1)
                } else {
                    Markdown(MarkdownCache.content(block.text, store: !(streaming && block.id == blocks.count - 1)))
                    ...
                }
            }
        }
    }
}
```

```swift
// 修复代码：后台队列高亮，主线程先显示纯文本
if streaming || code.utf8.count > 20_000 {
    Text(code).font(.code)
} else {
    let dark = scheme == .dark
    let key = Highlighter.key(code, language: language, dark: dark)
    let ready = done?.key == key ? done?.text : Highlighter.shared.cached(key)
    Text(ready ?? AttributedString(code))
        .font(.code)
        .task(id: ready == nil ? key : 0) {
            guard ready == nil else { return }
            let text = await Highlighter.shared.highlight(code, language: language, dark: dark)
            if !Task.isCancelled { done = (key, text) }
        }
}
```

#### 问题 5：拖拽/滚动回调无条件写入相同 @State，触发整屏重渲染

**文件**: `ios-native/Alma/Chat/ChatView.swift`

**问题**：

拖拽手势和滚动 drag 回调在每次 touch-move 或 scroll-drag 到访时都会执行 `dragging = true` 和 `pinToBubble = false`。即使这些值已经相同，SwiftUI 的状态写入仍会触发重渲染，导致整个聊天视图和 `ForEach` diff 重复执行，进一步放大滚动卡顿。在“用户上拉离开跟随”分支中也存在类似问题，无论 `pinToBubble` 是否已经为 `false` 都直接写入。

```swift
// 问题代码
dragging = true
pinToBubble = false
...
pinToBubble = false
```

**修复**：

仅在值确实发生变化时才写入 `@State`，避免无意义整屏重渲染。

```swift
// 修复代码
if !dragging { dragging = true }
if pinToBubble { pinToBubble = false }
...
if pinToBubble { pinToBubble = false }
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `8747e9e2` | fix(ios): long chats scroll smoothly instead of stalling：`MessageRow` 实现 `Equatable`；`ChatView` 只计算一次 `tailStart` 并保护 `@State` 写入；`MessageText.parse` 增加 `NSCache`；`MarkdownCache` 缓存 blocks/content；代码高亮移至后台串行队列；`JSONValue` 存储 native UTF-8 字符串和键；新增 DEBUG 滚动压力测试 |
| `8ec01498` | fix(ios): an unlabeled code block renders plain instead of crashing JavaScriptCore：无标签代码块跳过 highlight.js 自动检测，渲染为纯文本并写入缓存 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **应用崩溃** | 高 | 查看无标签代码块（如单行 `ls -la` 围栏）可触发 JavaScriptCore 崩溃，模拟器上可稳定复现 |
| **长聊天滚动卡顿** | 高 | 480 条消息线程中滚动明显卡顿；最差帧约 650ms，hitch ratio 约 390 ms/s |
| **流式更新卡顿** | 高 | 每个流式 token 都会触发整条消息列表深比较、行 body 重建，导致 UI 跟不上 |
| **主线程阻塞/UI 冻结** | 高 | Markdown 解析、正则编译、cmark 解析和 highlight.js 高亮之前在主线程执行，回看长消息时每行可消耗数十毫秒 |
| **代码块首次显示降级** | 低 | 后台高亮生效前可能短暂显示纯文本；虽然视觉上为同字体，但颜色延迟一帧返回 |
| **无标签代码块高亮降级** | 低 | 为规避崩溃，无语言标签代码块现在始终显示为纯文本而非语法高亮 |

## 经验教训

### 1. 第三方 JavaScript 语法自动检测在 JavaScriptCore 中是高风险负载

highlight.js 的自动检测会加载并运行全部 grammar，产生极其密集的正则表达式负载。将其直接放在主线程或在 DFG JIT 线程运行，都可能触发 JavaScriptCore 崩溃。对用户提供的任何无标签代码块，不应隐式进入自动检测。

**行动项**：全面审计 iOS 中所有 `JSContext` / JavaScriptCore 调用；对 highlight.js 自动检测、脚本加载和正则执行建立禁止规则与回归测试。

### 2. SwiftUI 聊天列表必须避免重复昂贵比较和非 Equatable 行视图

长聊天的性能瓶颈通常不在“渲染多少行”，而在于每次重渲染“重复比较了多少数据”。桥接 `NSString`、重复计算 `tailStart`、未实现 `Equatable` 的行视图，会把任何小状态变化放大为整段会话的深比较和 body 重建。

**行动项**：聊天消息等高频比较数据应使用 native Swift `String`；行级视图实现 `Equatable` 并配合 `.equatable()`；缓存解析结果，避免每次滚动回看都重新编译正则与解析 Markdown。

### 3. 后台化与缓存不是优化，而是聊天渲染的基本架构要求

代码高亮、Markdown 解析和正则处理都属于高 CPU 工作。对于聊天场景，这些工作必须离开主线程，且必须有边界缓存；否则用户滚动时会在每次屏幕重新进入时重复承担这些成本。

**行动项**：为 Markdown 解析、代码高亮和消息文本解析建立统一的缓存规范与后台执行模型；在 DEBUG 构建中保留 `ALMA_DEV_SCROLL_STRESS`，持续测量 hitch ratio 和最差帧。

### 4. 高频回调必须保护同值 @State 写入

拖拽、滚动等高频回调中，即使写入相同值，SwiftUI 也可能触发重渲染。该问题与深比较和非 Equatable 行视图叠加后，会显著放大滚动卡顿。

**行动项**：审查所有 `DragGesture`、`onScrollDrag`、滚动变化回调，确保所有 `@State` 写入都有同值短路保护。

## 预防措施

### 短期

- [ ] 添加 iOS 渲染回归测试：无标签代码块、单行 `ls -la` 围栏、带 `bash`/`text` 标签代码块，验证无崩溃且显示正常
- [ ] 在 DEBUG 构建中启用 `ALMA_DEV_SCROLL_STRESS`，对 480 条消息基准线程持续观测 hitch ratio、最差帧
- [ ] 审查所有 `JSONSerialization` 解析为聊天消息模型的路径，确保高频比较数据使用 native UTF-8 字符串
- [ ] 审查所有 SwiftUI 列表行视图，确认实现 `Equatable` 并合理使用 `.equatable()`
- [ ] 审查所有高频 `@State` 写入路径，增加同值短路保护

### 长期

- [ ] 在 CI 中建立 iOS 聊天性能基准，跟踪滚动 hitch ratio、最差帧和内存占用
- [ ] 评估替换或隔离 highlight.js/JavaScriptCore 高亮方案，例如使用 native syntax highlighter 或独立进程，降低 JavaScriptCore 崩溃风险
- [ ] 统一 Markdown/文本解析缓存层，增加缓存命中率、大小和淘汰策略监控
- [ ] 建立主线程 watchdog 与 JavaScriptCore crash 遥测，自动捕获并归因类似崩溃
- [ ] 将长聊天列表渲染性能作为核心功能门禁，纳入发布检查清单

## 相关文档

- `ios-native/Alma/Markdown/MarkdownBlocks.swift` - Markdown blocks、`MarkdownCache`、`HighlightedCode` 与 `Highlighter` 后台队列实现
- `ios-native/Alma/Chat/ChatView.swift` - 长列表渲染、`tailStart` 计算、`ForEach` diff、拖拽/滚动状态保护
- `ios-native/Alma/Chat/MessageRow.swift` - `MessageRow` 实现 `Equatable`，使未变化行跳过 body
- `ios-native/Alma/Chat/MessageText.swift` - `MessageText.parse` 解析缓存，避免重复正则编译
- `ios-native/Alma/Support/JSONValue.swift` - 消息模型字符串与键改为 native UTF-8，避免慢速 `NSString` 比较
- `ios-native/Alma/Support/ScrollStress.swift` - DEBUG-only 滚动压力测试，用于回归观测滚动性能