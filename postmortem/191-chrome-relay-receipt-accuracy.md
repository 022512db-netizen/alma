# Postmortem: Chrome Relay 收据准确性修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-191 |
| **严重级别** | P2 - 一般 (工具行为不透明，可能导致 AI 代理决策错误) |
| **影响范围** | 所有使用 Chrome Relay 进行网页点击、输入、DOM 读取的 AI 代理 |
| **发生时间** | Chrome Relay 功能上线 ~ 2026-08-08 |
| **持续时间** | 长期存在，于 2026-08-08 集中修复 |
| **修复 Commits** | 2 个 |

## 事故描述

Chrome Relay 工具的返回值（收据/receipt）过于简略，多数工具仅在成功时返回 `{ success: true }`，而没有任何关于“到底发生了什么”的描述。这导致 AI 代理无法验证操作的实际结果，例如：

- 点击了一个与多个元素匹配的选择器时，无法知道实际点击了哪一个；
- 成功点击了页面不可见元素（如 `display:none` 的链接）而毫无反馈；
- 打开了一个 `target=_blank` 的新标签页却完全未被报告；
- 对只读或禁用的输入框键入内容仍回答成功，但实际值未改变；
- ReadDom 返回的引用（如 `e2`）无法直接用于 Click 或 Type，模型被迫用 Eval 转写 CSS 选择器，容易出现偏差；
- Eval 执行时不等待 Promise，导致异步代码返回空结果；
- Navigate 后返回空的 URL 和标题；
- Read 在可读性提取前未剪除隐藏节点，产生了 ReadDom 中不会有却被 Read 暴露的内容。

这些缺陷叠加，使模型在完全不知情的情况下持续给出与真实网页状态不符的报告和行动，属于工具契约失信问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-08-08 02:10 | **主要修复**：全面重构收据，使 Click、Type、ReadDom、Eval、Navigate 返回真实、可验证的结果 | `54ff6f17` |
| 2026-08-08 02:14 | 锁定诚实收据合约：添加 fixture 页面和 9 个集成测试，用页面自身点击日志验证工具返回值 | `af1a017c` |

## 根因分析

### 问题 1: Click 收据缺乏执行细节，隐藏元素可被不经声明地点击

**文件**: `electron/tools/chromeRelay.ts`、`electron/tools/chromeRelayManager.ts`

**问题**  
Click 工具仅返回 `{ success: true }`，当选择器匹配多个元素时，模型不知道实际点击了哪个；点击不可见元素（`display:none`、`visibility:hidden`、零尺寸）未被阻止，也不会在收据中标注；点击 `target=_blank` 链接打开的新标签页完全不被报告；点击被页面替换的过期引用时返回的却是 `opacity:0` 这类附带信息，而非“元素已脱离文档”的明确说明。

```typescript
// 问题代码（旧 chromeRelayClickOutput 定义）
const chromeRelayClickOutput = z.object({
    success: z.boolean(),
    error: z.string().optional(),
});
```

对应的执行逻辑：
```typescript
// 旧 execute 片段
async click(tabId: number, selector: string) {
    // 直接执行 click，无任何细节反馈
    await evaluate(tabId, `document.querySelector('${selector}').click()`);
    return { success: true };
}
```

**修复**  
重新定义了输出 schema，必须报告点击了什么、匹配数量、所在位置、元素标签/ID/文本/href，以及导航变化和新打开的标签页。同时，默认拒绝点击不可见元素（允许通过 `allowHidden` 显式覆盖），并准确报告元素隐藏原因和脱离文档状态。

```typescript
// 修复后的输出 schema
const chromeRelayClickOutput = z.object({
    success: z.boolean(),
    error: z.string().optional(),
    selector: z.string().optional(),
    element: chromeRelayElementFacts.optional().describe('What was actually clicked'),
    matchCount: z.number().optional().describe('How many elements the selector matched'),
    matchedIndex: z.number().optional().describe('Which of those was clicked'),
    navigated: z.object({ from: z.string(), to: z.string() }).optional().describe('Set when the click changed the page URL'),
    openedTabs: z
        .array(z.object({ id: z.number(), url: z.string(), title: z.string() }))
        .optional()
        .describe('Tabs the click opened. They are NOT attached to Alma.'),
    note: z.string().optional(),
});
```

同时引入 `ElementFacts` 函数在页内注入描述逻辑：
```typescript
const ELEMENT_FACTS_FN = `function (el) {
    const cs = getComputedStyle(el);
    const rect = el.getBoundingClientRect();
    let hiddenReason;
    if (el.isConnected === false) hiddenReason = 'detached: the page replaced or removed this element after it was read';
    else if (cs.display === 'none') hiddenReason = 'display:none';
    else if (cs.visibility === 'hidden' || cs.visibility === 'collapse') hiddenReason = 'visibility:' + cs.visibility;
    else if (Number(cs.opacity) === 0) hiddenReason = 'opacity:0';
    else if (rect.width === 0 || rect.height === 0) hiddenReason = 'zero-size';
    else if (el.hidden) hiddenReason = 'hidden attribute';
    // ...
    const facts = { tag: tag, visible: !hiddenReason, editable: editable };
    if (hiddenReason) facts.hiddenReason = hiddenReason;
    // ...
    return facts;
}`;
```

### 问题 2: ReadDom 引用不可被 Click/Type 直接消费

**文件**: `electron/tools/chromeRelay.ts`、`electron/tools/chromeRelayManager.ts`

**问题**  
ReadDom 的输出行形如 `e2 link "日常"`，但 Click 只接受 CSS 选择器，导致模型需要自行构造选择器或通过 Eval 查询 `id`，极易因同名文本而选中错误元素。

```typescript
// 旧 ReadDom 输出格式（示意）
elements: 'e2 link "日常"\ne12 button "提交"'
// Click 要求 selector 为字符串，但传入 "e2" 会按标签选择 <e2>，必然失败
```

**修复**  
引入 `RefEntry` 存储，ReadDom 每行包含 `ref`、`tag`、`id`、`href`、`sel=…`，同时 Click 和 Type 接受 ref（如 `e4`）直接解析。模型无需再猜测选择器。

```typescript
// 修复后输出 schema 描述
elements: z.string().describe('One visible interactive element per line: ref role "name" <tag#id> href=… sel=… [flags]'),
usage: z.string().optional().describe('How to use the refs in this snapshot'),
```

内部实现通过 `RefSnapshot` 维护 ref → `backendNodeId` 映射，确保点击时能精确命中当初读取的元素。

### 问题 3: Type 失败原因统一且不验证实际写入值

**文件**: `electron/tools/chromeRelay.ts`

**问题**  
Type 失败时一律返回 `"No result"`，无法区分是元素未找到、不可编辑、被禁用、只读、不可见还是写操作本身失败。同时成功时不读取字段实际值，导致向只读字段“输入成功”的假象。

```typescript
// 旧代码
if (!result) return { success: false, error: "No result" };
return { success: true };
```

**修复**  
使用细化错误码 `reason`（`not_found | not_editable | disabled | readonly | not_visible | write_failed | ref_unresolved`），成功后立即读取字段值并返回，同时输出 `target` 元素事实。

```typescript
const chromeRelayTypeOutput = z.object({
    success: z.boolean(),
    error: z.string().optional(),
    reason: z.string().optional().describe('Why it failed: not_found | not_editable | disabled | readonly | not_visible | write_failed | ref_unresolved'),
    target: chromeRelayElementFacts.optional(),
    value: z.string().optional().describe('What the field actually contains afterwards'),
    note: z.string().optional(),
});
```

### 问题 4: Eval 不等待 Promise，异步代码被序列化为空对象

**文件**: `electron/tools/chromeRelay.ts`

**问题**  
Eval 执行 `new Promise(...)` 时将其序列化为 `{}`，`await fetch(...)` 返回空结果，导致模型使用 Eval 获取动态内容时拿到无意义数据。

**修复**  
Eval 现在显式等待 promise 完成，并报告结果的 JS 类型。

```typescript
const chromeRelayEvalOutput = z.object({
    result: z.string(),
    type: z.string().optional().describe('JS type/subtype of the result'),
    error: z.string().optional(),
});
```

### 问题 5: Read 与 ReadDom 对隐藏内容处理不一致

**文件**: `electron/tools/chromeRelayManager.ts`

**问题**  
ReadDom 在可访问树构建时会跳过隐藏元素，但 Read 在提取可读内容前没有剪除这些节点，导致 Read 返回了用户（和模型）不应看到的文本。

**修复**  
Read 在交给可读性提取器之前先移除所有不可见节点，保证与 ReadDom 的输出视图一致。

### 问题 6: Navigate 不返回真实 URL 和标题，Click 不传递 userGesture

**文件**: `electron/tools/chromeRelayManager.ts`

**问题**  
`chrome.tabs.create` 在导航提交前就返回，导致 Navigate 输出空字符串；Click 未携带 `userGesture` 标志，浏览器会阻止程序化点击打开 `target=_blank` 弹窗，而模型毫无察觉。

**修复**  
Navigate 等待导航完成并读取真实 URL 和标题；Click 底层操作传入 `userGesture`，确保新标签页行为可执行并报告。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `54ff6f17` | fix(chrome-relay): 使收据报告真实发生的事件，全面增强 Click/Type/ReadDom/Eval/Navigate 的返回信息，修复隐藏元素点击、只读输入假成功、Promise 不等待等问题 |
| `af1a017c` | test(chrome-relay): 锁定诚实收据契约，通过 fixture 页面记录每次点击，9 个测试用例对照页面日志验证工具返回值，确保收据可证伪 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **误操作** | 中 | AI 可能认为点击了正确链接，实际点击了隐藏元素或错误匹配项，导致自动化任务执行错误 |
| **数据泄露/输入欺骗** | 中 | 向只读框输入被报告为成功，模型可能据此认为表单已修改而继续操作；隐藏链接点击可能触发非预期请求 |
| **信息缺失** | 低 | 新打开的标签页不被感知，导致模型遗漏多标签页上下文 |
| **工具失效** | 中 | Eval 无法处理异步数据，迫使模型采用更脆弱的方案，影响信息提取准确性 |
| **开发体验** | 低 | ReadDom 引用不可用，迫使开发者编写额外 Eval 代码，增加不稳定因素 |

## 经验教训

### 1. “成功”收据必须描述成功了什么
返回 `{success: true}` 而不附带任何操作细节，相当于说“我做了某事”却不说明做了什么。对于不可直接观察的远程操作，收据必须能够与外部基准（如页面日志）对照验证。

**行动项**: 对所有远程工具（浏览器、数据库、API 代理）的返回 schema 进行审查，确保输出包含具体的影响描述（如匹配数量、实际目标、副作用），并编写像本事故中 fixture 一样的合约测试。

### 2. 用户不可见的内容不应作为默认操作目标
隐藏元素可被脚本点击，但不符合用户预期。工具层的默认策略应拒绝操作不可见元素，除非调用方明确声明知晓并请求覆盖。

**行动项**: 将可见性检查作为所有交互工具（点击、输入、悬停）的默认前置条件，并提供 `allowHidden` 或等效参数作为例外出口。

### 3. 引用必须可以穿越“读取-操作”边界
ReadDom 给出的标识符若不能在后续步骤中直接使用，整个工具链的可靠性就会崩塌，模型将被迫使用 fragile 的 Eval 方法寻找元素。

**行动项**: 对于所有返回引用或 ID 的工具，强制执行“返回的 ref 可在 30 秒内直接用于同一会话的其他工具”的契约，并通过自动化测试验证。

## 预防措施

### 短期
- [ ] 为所有 Chrome Relay 工具添加基于 fixture 的集成测试，锁定返回 schema 的具体字段
- [ ] 审查剩余工具（如 Screenshot、Scroll 等）的输出是否足够描述实际发生的情况
- [ ] 在文档中明确收据各字段的含义及如何用于验证操作结果

### 长期
- [ ] 建立工具输出契约规范：每个工具的输出必须能回答“发生了什么？”、“如何验证？”的问题
- [ ] 实现工具返回的 schema 版本管理，使模型能够感知 schema 变更
- [ ] 增加 E2E 测试覆盖多标签页、元素替换、可见性变化等动态场景

## 相关文档

- `electron/tools/chromeRelay.ts` - 工具定义和输出 schema 的主要修改
- `electron/tools/chromeRelayManager.ts` - 底层执行逻辑：ref 解析、元素事实收集、隐藏检查、Promise 等待等
- `electron/tools/chromeRelayReceipts.test.ts` - 诚实收据集成测试，直接调用 `/api/tools/invoke`
- `electron/tools/chromeRelayReceipts.fixture.html` - 测试用 fixture 页面，包含重复链接、隐藏元素、动态替换等所有问题结构
- `website/docs-src/features/chrome-relay.md` - 工具文档更新，反映新的返回值
- `website/docs-src/features/tools.md` - 通用工具文档更新
- `website/docs-src/zh/features/chrome-relay.md` / `tools.md` - 中文文档同步