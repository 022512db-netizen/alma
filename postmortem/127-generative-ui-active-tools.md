# Postmortem: 生成式界面 activeTools 回归修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-127 |
| **严重级别** | P1 - 高优先级功能回归 |
| **影响范围** | 所有依赖 AI 主动调用 `widgetReadme`、`widgetRenderer`、`pieChart`、`barChart` 的生成式界面对话，尤其是启用了 skill auto-inject / always-inject skills 的主聊天路径 |
| **发生时间** | 2026-05-09 |
| **持续时间** | 约 2 分钟（从修复提交到补充文档确认） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故是 PM-126 修复后的**修复不完整回归**。系统原本需要保证生成式界面的 4 个 widget 工具（`widgetReadme`、`widgetRenderer`、`pieChart`、`barChart`）始终出现在模型可见的 `initialActiveTools` 中，以便 AI 能主动选择这些工具渲染图表和界面组件。

PM-126 的首次修复只覆盖了 `resolveAllAvailableTools` 分支中的一个 `initialActiveTools` 构造点，但主聊天路径在其后还会进入 skill auto-inject 分支。该分支会基于 `effectiveToolKeys + ToolSearch` **重新构造** `initialActiveTools`，从而把先前加入的 4 个 widget 工具静默抹掉。由于 always-inject skills 已使该分支在绝大多数、实际上接近所有正常聊天路径中都会触发，因此首次修复虽然已提交，但对真实用户流量**几乎完全未生效**。

用户侧表现为：AI 在本应可以使用生成式界面能力的场景下，无法主动调用 widget 工具，导致图表、结构化组件或说明型 widget 不出现，退化为纯文本回答，或错误地表现为“模型不会使用该类工具”。事故影响的是核心交互能力而非数据安全，因此定级为 P1，但其影响面较广，且具有明显的“修了但没真正修好”的工程质量问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-05-09 16:17:46 +0800 | 修复 skill auto-inject 分支在重建 `initialActiveTools` 时丢失 widget 工具的问题 | `66152976` |
| 2026-05-09 16:19:39 +0800 | 补充 PM-126 文档，记录第二个漏修点与后续预防方向 | `78af3496` |

## 根因分析

### 核心问题：`initialActiveTools` 存在多个构造点，且“始终可用工具”没有单一事实来源

系统中关于 `initialActiveTools` 的构造逻辑分散在多处。某些工具（如 `ToolSearch`）通过显式注入的方式保证始终存在，而生成式界面相关的 4 个 widget 工具虽然在一处修复中被加入，但并没有被抽象为统一的 `ALWAYS_ACTIVE_TOOLS` 常量，也没有在所有重建 `initialActiveTools` 的代码路径中同步维护。

结果是：

1. 第一处构造点添加了 widget 工具；
2. 第二处构造点在后续执行时重新创建集合；
3. 新集合仅保留 `effectiveToolKeys + ToolSearch`；
4. 4 个 widget 工具被无提示丢弃；
5. 用户最终拿到的仍是错误的工具集。

这不是“工具没注册”，而是**注册后又被后续逻辑覆盖**。因此问题的本质是**多写入点 + 重建式赋值 + 缺少单一事实来源**。

### 问题 1: skill auto-inject 分支重建 `initialActiveTools` 时丢失 widget 工具

**文件**: `electron/server.ts`

**问题**：  
在 skill auto-inject 的收尾逻辑中，当 `initialActiveTools` 已存在时，代码会重新创建一个 `Set(effectiveToolKeys)`，并仅补回 `ToolSearch`。这段逻辑执行时序晚于 PM-126 首次修复所在的 `resolveAllAvailableTools` 分支，因此会把前面已经加入的生成式界面工具重新覆盖掉。由于 always-inject skills 使该分支高频甚至默认触发，这一漏修使首次修复在真实流量中失效。

```typescript
// 问题代码
if (initialActiveTools) {
    const activeToolsSet = new Set(effectiveToolKeys);
    activeToolsSet.add('ToolSearch');
    initialActiveTools = Array.from(activeToolsSet);
    console.log('[Skills] Updated initialActiveTools:', initialActiveTools.length, 'tools');
} else {
```

**修复**：  
在该重建分支中显式补回 4 个生成式界面工具，使其与前一个构造点保持一致，确保即使 `initialActiveTools` 被后续重建，widget 工具也不会丢失。

```typescript
// 修复代码
if (initialActiveTools) {
    const activeToolsSet = new Set(effectiveToolKeys);
    activeToolsSet.add('ToolSearch');
    // Generative UI tools are always available — keep parity with the
    // initial activeTools build at the resolveAllAvailableTools site.
    // PM-126: this branch ran AFTER that site and silently dropped them.
    activeToolsSet.add('widgetReadme');
    activeToolsSet.add('widgetRenderer');
    activeToolsSet.add('pieChart');
    activeToolsSet.add('barChart');
    initialActiveTools = Array.from(activeToolsSet);
    console.log('[Skills] Updated initialActiveTools:', initialActiveTools.length, 'tools');
} else {
```

### 问题 2: “始终可用工具”依赖散落的手工 `add(...)`，缺少统一约束

**文件**: `electron/server.ts`、`postmortem/126-generative-ui-active-tools.md`

**问题**：  
从补充文档可见，团队在首次修复后重新审查代码时，才发现 `initialActiveTools` 有两处构造点。这说明系统缺少以下工程保障：

- 没有 `ALWAYS_ACTIVE_TOOLS` 这样的单一事实来源；
- 没有对 `initialActiveTools` 所有写入点进行穷举审查；
- 没有测试覆盖“always-inject skills 启用”的真实主路径；
- 没有代码标记提示后续维护者“此处涉及全局 invariant”。

文档中明确记录了第二个漏修点：

```typescript
// 文档中记录的漏修点描述（修复前实际行为）
if (initialActiveTools) {
    const activeToolsSet = new Set(effectiveToolKeys);
    activeToolsSet.add('ToolSearch');
    initialActiveTools = Array.from(activeToolsSet);
    ...
}
```

**修复**：  
除了代码层面的补丁，团队通过补充 postmortem 文档，把第二处回归点、触发条件、执行顺序以及后续行动项正式记录下来，推动从“局部补丁”转向“架构约束 + 测试覆盖 + 可搜索标记”的系统性治理。

```typescript
// 文档中记录的修复后代码
if (initialActiveTools) {
    const activeToolsSet = new Set(effectiveToolKeys);
    activeToolsSet.add('ToolSearch');
    // Generative UI tools are always available — keep parity with the
    // initial activeTools build at the resolveAllAvailableTools site.
    // PM-126: this branch ran AFTER that site and silently dropped them.
    activeToolsSet.add('widgetReadme');
    activeToolsSet.add('widgetRenderer');
    activeToolsSet.add('pieChart');
    activeToolsSet.add('barChart');
    initialActiveTools = Array.from(activeToolsSet);
    ...
}
```

### 问题 3: 修复验证只覆盖局部代码路径，没有覆盖真实运行顺序

**文件**: `postmortem/126-generative-ui-active-tools.md`

**问题**：  
本次事故暴露出一个典型的验证盲区：首次修复只确认“某个构造点已经添加了 widget 工具”，但没有继续追踪该变量在函数后续是否还会被改写。换言之，验证停留在“局部状态正确”，没有验证“最终输出状态正确”。

从文档补充中可以看出，第一次修复后用户反馈“还是不行”，说明测试与人工验证并未覆盖真实主路径。尤其是：

- 未验证 `effectiveSkillIds.length > 0` 的场景；
- 未模拟 always-inject skills 默认开启后的执行顺序；
- 未断言“最终传给 LLM 的 toolset”包含 widget 工具。

**修复**：  
文档明确将此类问题提升为后续强制改进项，包括建立单一来源、增加 grep 标记、补充覆盖真实路径的 e2e 测试。

```typescript
// 文档中给出的后续方向（摘要为工程约束）
// - 建立 ALWAYS_ACTIVE_TOOLS 常量
// - 在 initialActiveTools 写入处增加 SOURCE-OF-TRUTH 标记
// - e2e 覆盖 always-inject skills 启用的真实场景
```

## 修复方案

### 1. 在所有 `initialActiveTools` 重建点保持一致性

只修“第一次构建”是不够的，凡是存在 `initialActiveTools = Array.from(...)` 的地方，都必须显式纳入同样的 always-active 工具集合。否则任何后续重建都可能抵消之前的修复。

### 2. 将 always-active 工具抽象为单一常量

推荐模式：

```typescript
const ALWAYS_ACTIVE_TOOLS = [
    'ToolSearch',
    'widgetReadme',
    'widgetRenderer',
    'pieChart',
    'barChart',
];

function buildInitialActiveTools(effectiveToolKeys: string[]): string[] {
    return Array.from(new Set([
        ...effectiveToolKeys,
        ...ALWAYS_ACTIVE_TOOLS,
    ]));
}
```

这样可以避免多处散落的 `activeToolsSet.add(...)` 在未来新增工具时出现漏改。

### 3. 测试应断言“最终 toolset”，而非中间变量

对于多阶段构建逻辑，测试应覆盖完整主流程，并校验最终传给模型的工具列表，而不是只检查某个中间分支是否“曾经加过”。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `66152976` | fix(generative-ui): re-add widget tools after skill activeTools rebuild |
| `78af3496` | docs(postmortem): PM-126 add second regression site (server.ts:14361) |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **生成式界面失效** | 高 | AI 无法主动调用 `widgetRenderer`、`pieChart`、`barChart`、`widgetReadme` |
| **回答能力退化** | 高 | 本应输出图表或结构化 widget 的场景退化为纯文本或不完整响应 |
| **功能认知混淆** | 中 | 用户会误认为模型不支持图表/组件工具，或认为功能不稳定 |
| **修复失效风险** | 高 | 首次修复虽已上线，但因后续代码路径覆盖，真实用户侧无明显改善 |
| **工程信任受损** | 中 | 体现出修复验证未覆盖真实路径，增加后续类似回归的风险 |

## 经验教训

### 1. 单一 invariant 不能散落在多个手工构造点中维护

“这些工具始终可用”是一个全局 invariant，不应依赖多个 `activeToolsSet.add(...)` 在不同分支中分别维护。只要新增工具时漏掉一个写入点，就会出现局部正确、全局错误的问题。

**行动项**: 将 `ToolSearch` 与 4 个 widget 工具收敛到统一的 `ALWAYS_ACTIVE_TOOLS` 常量或构建函数中，禁止手工散落注入。

### 2. 重建式赋值比增量修改更危险，代码审查必须关注“覆盖”语义

本次问题不是简单的“忘记添加”，而是后续代码对 `initialActiveTools` 做了**重建**。这类 `x = Array.from(...)` 的重写型赋值会清空之前的所有上下文假设，风险远高于单纯 `.add(...)`。

**行动项**: 对 `initialActiveTools`、`availableTools`、`effectiveToolKeys` 等关键集合建立代码审查规则，凡出现“重建集合”必须检查是否会抹掉已有 invariant。

### 3. 修复验证必须覆盖真实执行路径，而不是局部逻辑片段

首次修复之所以未能被及时发现无效，是因为验证只停留在“修过的那一段代码看起来对了”，而没有验证主聊天路径最终交给 LLM 的 toolset。真实系统中，后续分支、技能注入、条件开关都会改变最终输出。

**行动项**: 增加 e2e / 集成测试，覆盖 always-inject skills 启用时的完整主路径，并直接断言模型最终可见工具集。

## 预防措施

### 短期
- [ ] 在 `electron/server.ts` 中 grep 并审查所有 `initialActiveTools` 写入点，确认不存在其他覆盖式重建路径
- [ ] 为主聊天路径增加集成测试，断言最终 `initialActiveTools` 必含 `ToolSearch` 与 4 个 widget 工具
- [ ] 在相关写入点加入注释标记，如 `// SOURCE-OF-TRUTH: ALWAYS_ACTIVE_TOOLS`
- [ ] 补充日志，在构建完成后打印关键工具是否存在，便于线上快速确认

### 长期
- [ ] 建立 `ALWAYS_ACTIVE_TOOLS` 常量或统一构建函数，作为 always-active 工具的 single source of truth
- [ ] 重构工具集构建流程，避免多个分支分别“先构建、后覆盖”
- [ ] 增加针对技能自动注入、默认技能开启场景的端到端测试
- [ ] 为关键 capability invariant 建立静态检查或测试模板，防止类似“修复被后续重建抹掉”的问题再次发生

## 相关文档

- `electron/server.ts` - 主修复文件；补齐 skill auto-inject 分支中 `initialActiveTools` 对 widget 工具的保留逻辑
- `postmortem/126-generative-ui-active-tools.md` - 记录 PM-126 的补充分析，说明第二个漏修点、触发条件及预防措施

