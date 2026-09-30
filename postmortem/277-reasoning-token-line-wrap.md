# Postmortem: 推理按 Token 拆分导致每词换行的问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-277 |
| **严重级别** | P2 - 一般（用户体验 / 推理内容显示问题） |
| **影响范围** | 使用部分 OpenAI 兼容代理（例如 DeepSeek 网关）且该代理按 token 拆分 reasoning 流的用户；Web/桌面端与 iOS 原生端均受影响 |
| **发生时间** | 2026-09-30 10:01 ~ 2026-09-30 23:33 |
| **持续时间** | 约 13 小时 33 分钟（从桌面端修复到 iOS 端修复） |
| **修复 Commits** | 2 个 |

## 事故描述

当用户通过部分 OpenAI 兼容代理（例如接入免费 DeepSeek 服务的网关）进行对话时，代理会在流式输出推理阶段时，针对每一个 token 开启一个独立的 reasoning block。应用此前将所有 reasoning parts 使用空行 `\n\n` 拼接，默认每个 part 都是完整段落，结果导致推理内容被渲染成每个词/每个 token 单独一行。

例如，中文推理内容 “用户想要修复这个bug。” 会被渲染为：

```
用户

想要

修复

这个

bug。
```

英文 token 流也会出现类似问题，例如 “The”、 “ user”、 “ wants” 会被逐 token 换行。该问题发生在 Web/桌面端 `ActivitySegment` 的 thinking 渲染路径，以及 iOS 原生端 `MessageRow` 的 reasoning 展开渲染路径。该问题不涉及数据丢失、权限污染或状态串线，但会严重降低推理内容可读性，并使思维链区域异常拉长，干扰用户理解 AI 的推理过程。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-30 10:01 | 桌面端/Web 端修复：新增 `joinReasoningParts`，按 token 片段与段落启发式拼接 reasoning | `7c827bb0` |
| 2026-09-30 23:33 | iOS 原生端修复：移植相同拼接规则到 `ReasoningRow.joined` | `1c687a59` |

## 根因分析

### 问题 1: Web/桌面端无条件使用 `\n\n` 拼接 reasoning parts

**文件**: `src/components/ai-elements/activity-segment.tsx`

**问题**：

thinking 阶段的渲染逻辑直接使用 `.join('\n\n')` 将所有 reasoning part 的文本连接起来。该实现默认每个 reasoning part 都表示一个完整段落，没有考虑部分 OpenAI 兼容代理会按流式 token 拆分 reasoning block 的情况。当每个 part 只包含一个 token 时，空行分隔会让每个词单独成段，导致每词换行。

```tsx
// 问题代码
<div className="text-muted-foreground [&_p]:my-1 text-sm" {...hoverProps}>
    <Response>{phase.items.map(({ part }) => (isReasoning(part) ? (part as ReasoningUIPart).text : '')).join('\n\n')}</Response>
</div>
```

**修复**：

引入新的 `joinReasoningParts` 工具函数，统一处理 reasoning parts 的拼接逻辑。短小的单行 token 片段会被直接粘回，保留完整段落和标题摘要之间的空行。

```tsx
// 修复代码
import { joinReasoningParts } from '@/lib/joinReasoningParts';

// ...
<div className="text-muted-foreground [&_p]:my-1 text-sm" {...hoverProps}>
    <Response>{joinReasoningParts(phase.items.map(({ part }) => (isReasoning(part) ? (part as ReasoningUIPart).text : '')))}</Response>
</div>
```

---

### 问题 2: iOS 原生端复制了相同的无条件段落拼接逻辑

**文件**: `ios-native/Alma/Chat/MessageRow.swift`

**问题**：

iOS 端在 `ReasoningRow` 展开时同样使用 `parts.map(\.text).joined(separator: "\n\n")`。这导致 iOS 端与 Web/桌面端存在相同的渲染缺陷。由于该拼接策略分散在两个客户端实现中，桌面端修复后 iOS 端仍保持错误行为，直到第二个 commit 才完成跨端修复。

```swift
// 问题代码
Text(parts.map(\.text).joined(separator: "\n\n"))
    .font(.subheadline)
    .foregroundStyle(.secondary)
    .padding(.leading, 12)
```

**修复**：

在 Swift 中新增 `ReasoningRow.joined(_:)` 静态方法，移植与 Web 端相同的拼接启发式：短单行片段在接缝任一侧时直接粘合；完整段落和带 Markdown 标题的内容保留空行。

```swift
// 修复代码
static func joined(_ texts: [String]) -> String {
    let fragmentMax = 32
    func isFragment(_ t: String) -> Bool { t.count <= fragmentMax && !t.contains("\n") }
    func opensParagraph(_ t: String) -> Bool { t.drop(while: \.isWhitespace).hasPrefix("**") || t.drop(while: \.isWhitespace).hasPrefix("#") }
    var out = ""
    var prev: String?
    for text in texts where !text.isEmpty {
        if let p = prev {
            if out.hasSuffix("\n") || text.hasPrefix("\n") || (!opensParagraph(text) && (isFragment(p) || isFragment(text))) {
                out += text
            } else {
                out += "\n\n" + text
            }
        } else {
            out = text
        }
        prev = text
    }
    return out
}

// ...
Text(Self.joined(parts.map(\.text)))
    .font(.subheadline)
    .foregroundStyle(.secondary)
    .padding(.leading, 12)
```

---

### 问题 3: 缺少可复用、可测试的 reasoning parts 拼接策略

**文件**: `src/lib/joinReasoningParts.ts`、`src/lib/joinReasoningParts.test.ts`

**问题**：

Web 端原先的拼接逻辑是内联在组件中的，无法单独测试，也无法被其他位置复用。更重要的是，它没有区分以下三种情况：

1. 由代理按 token 拆出的短单行片段；
2. OpenAI 原生 summary parts 的完整段落；
3. 以 Markdown 标题或粗体开头的摘要部分。

当外部代理行为与预期不一致时，这种内联逻辑无法防御，也无法通过单元测试捕获。

**修复**：

新增 `joinReasoningParts` 工具函数，逻辑如下：

```typescript
// 修复代码：src/lib/joinReasoningParts.ts
const FRAGMENT_MAX_CHARS = 32;

const isFragment = (text: string) => text.length <= FRAGMENT_MAX_CHARS && !text.includes('\n');
const opensParagraph = (text: string) => /^\s*(\*\*|#)/.test(text);

export function joinReasoningParts(texts: readonly string[]): string {
    let out = '';
    let prev: string | undefined;
    for (const text of texts) {
        if (!text) continue;
        if (prev === undefined) {
            out = text;
        } else if (out.endsWith('\n') || text.startsWith('\n')) {
            out += text;
        } else if (!opensParagraph(text) && (isFragment(prev) || isFragment(text))) {
            out += text;
        } else {
            out += `\n\n${text}`;
        }
        prev = text;
    }
    return out;
}
```

同时新增单元测试覆盖 token 拆分、完整段落和标题摘要三类场景：

```typescript
// 修复代码：src/lib/joinReasoningParts.test.ts（节选）
it('glues a reasoning stream that a proxy split into one part per token', () => {
    expect(joinReasoningParts(['用户', '想要', '修复', '这个', 'bug。'])).toBe('用户想要修复这个bug。');
    expect(joinReasoningParts(['The', ' user', ' wants', ' a', ' fix.'])).toBe('The user wants a fix.');
});

it('keeps whole summary paragraphs apart', () => {
    const a = '**Inspecting the layout**\n\nI need to look at how the header cluster is positioned.';
    const b = '**Checking fonts**\n\nThe root font size is user-configurable, so rem sizes scale.';
    expect(joinReasoningParts([a, b])).toBe(`${a}\n\n${b}`);
});
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `7c827bb0` | 桌面端/Web 端：新增 `joinReasoningParts`，识别短单行 token 片段和完整段落，修复 reasoning 每词换行问题 |
| `1c687a59` | iOS 原生端：在 `ReasoningRow` 中移植相同拼接规则，替换 `joined(separator: "\n\n")` |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **推理内容可读性** | 高 | 推理阶段每 token/每词一行，阅读体验严重下降 |
| **屏幕空间占用** | 中 | 思维链区域异常拉长，用户需要大量滚动才能读完推理过程 |
| **iOS 端体验** | 中 | iOS 展开 reasoning 时同样出现每词换行，跨端表现不佳 |
| **兼容性** | 中 | 仅在使用逐 token 拆分 reasoning 的 OpenAI 兼容代理/网关时触发 |
| **数据安全** | 无 | 不涉及数据泄漏、数据丢失、权限或线程状态污染 |

## 经验教训

### 1. 流式 API 的 part 边界不等于语义段落边界

OpenAI 兼容协议中的 reasoning part 并不总是代表一个完整段落。代理可能按 token 拆分成独立 part，也可能按照摘要段落拆分。渲染层不应假设所有 part 都是语义完整的段落，而应在拼接前识别片段性质。

**行动项**: 对 reasoning 流的摄入层进行统一规范化，识别连续短片段并将其合并为完整文本，或将 fragment/paragraph 类型传递给渲染层。

### 2. 跨端渲染规则需要统一实现和测试对齐

本次问题在 Web 端和 iOS 端各修复一次，根因之一是相同拼接策略分散在两个客户端实现中，缺乏统一规范。修复后两边虽然规则一致，但仍存在重复维护成本。

**行动项**: 为跨端文本处理规则建立共享测试夹具或 golden fixtures，两端分别用同组用例验证行为一致性。

### 3. 兼容异常场景必须配备回归测试

这类问题只有在特定代理行为下才能触发，普通的本地开发或官方 API 测试不易覆盖。修复时新增了 `joinReasoningParts.test.ts`，覆盖 token 拆分、完整段落和标题摘要，说明回归测试对兼容性问题至关重要。

**行动项**: 将本次的测试用例纳入 CI，并增加模拟逐 token reasoning 代理的集成测试。

## 预防措施

### 短期

- [ ] 为 Swift 端 `ReasoningRow.joined(_:)` 增加单元测试，使用与 TypeScript 端相同的测试夹具
- [ ] 对使用逐 token 拆分 reasoning 的 OpenAI 兼容代理进行桌面端和 iOS 端手动回归验证
- [ ] 审查其他客户端是否还有直接使用 `\n\n` 或 `joined(separator:)` 拼接推理文本的地方

### 长期

- [ ] 在流式数据摄入层增加 reasoning part 标准化/合并策略，避免 UI 层处理协议兼容细节
- [ ] 建立跨端文本处理规范，统一 Web/TS 与 iOS/Swift 的 reasoning 拼接规则
- [ ] 添加模拟逐 token OpenAI 兼容代理的端到端测试，覆盖桌面端与 iOS 端
- [ ] 将文本拼接逻辑抽成更通用的跨端工具库，减少重复实现和后续漂移

## 相关文档

- `src/components/ai-elements/activity-segment.tsx` - Web/桌面端 thinking 阶段渲染逻辑
- `src/lib/joinReasoningParts.ts` - 新增的 reasoning parts 拼接策略
- `src/lib/joinReasoningParts.test.ts` - 新增的 reasoning 拼接单元测试
- `ios-native/Alma/Chat/MessageRow.swift` - iOS 原生端 reasoning 展开渲染逻辑