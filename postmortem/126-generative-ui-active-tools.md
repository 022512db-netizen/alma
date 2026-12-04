# Postmortem: Generative UI Widgets 在主聊天路径上失效

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-126 |
| **严重级别** | P2 - 中（功能完全失效但无崩溃，长期未被发现） |
| **影响范围** | 所有依赖 AI 主动调用 widgetRenderer / pieChart / barChart / widgetReadme 的对话 |
| **引入时间** | 2026-03-20 06:05 (`ac4064f3`) |
| **发现时间** | 2026-05-09（约 50 天后） |
| **修复 Commit** | (首次) `electron/server.ts:13513-13521`；(补丁) `66152976` `electron/server.ts:14361-14373` |

## 事故描述

`feat: add generative UI system for interactive visualizations in chat` (`ab00be05`, 3/15) 引入的 widget 系统在初次提交时工作正常，作者本人测试通过。**5 天后** `feat: add managed agent crew orchestration` (`ac4064f3`, 3/20) 在重构 skill 工具注入逻辑时，**附带**让 widget 工具在主聊天路径上不再被 LLM 看见。

直到 5/9 用户尝试使用相关功能才发现失效。期间近 50 天 generative UI 在主聊天路径上**完全没工作过**，但因为是「AI 主动选用」的工具而非用户显式触发，没有报错、没有日志、没有用户投诉。

## 时间线

| 日期 | 事件 | Commit |
|------|------|--------|
| 2026-01-08 | 主聊天路径迁移到 `resolveAllAvailableTools` + `activeTools` 过滤（让 ToolSearch 能动态激活工具） | `c2cd2452` |
| 2026-02-28 | always-inject skills 机制上线（`skill-search` 等始终注入） | `1bfe7ebe` |
| 2026-03-15 00:32 | **加 generative UI**。widget 工具自动注入只写在 legacy `resolveToolSelection` 里；主聊天路径靠「skill 一选就灌全部 built-in 工具」隐式带出 widget。**测试通过**。 | `ab00be05` |
| 2026-03-20 06:05 | **管理代理 crew 重构**。把「灌全部 built-in」砍成「Bash + Skill + skill.allowedTools」。widget 不属于任何 skill 的 allowedTools，从此对 LLM 不可见。 | `ac4064f3` |
| 2026-05-09 | 用户发现 generative UI 长期不工作 | — |

## 根因分析

### 1. 隐式依赖：widget 工具 ↔ 「灌全部 built-in」

3/15 的 `ab00be05` 让 widget 工作的机制非常隐蔽：

```ts
// ab00be05:server.ts:12214
if (effectiveSkillIds.length > 0) {
    if (!opts?.noTools && (!provider || provider.type !== 'acp')) {
        for (const tool of Object.keys(builtInTools)) {  // ← 全部 built-in，包括 widget 4 件套
            if (!effectiveToolKeys.includes(tool)) effectiveToolKeys.push(tool);
        }
    }
}
```

加上 `1bfe7ebe` 的 always-inject skills 让 `effectiveSkillIds.length > 0` 在每次会话都成立，这个分支稳定触发，widget 4 件套（`widgetReadme / widgetRenderer / pieChart / barChart`）随着「全部 built-in」被一并灌进 `effectiveToolKeys` → 进入 `activeToolsSet` → LLM 可见。

**这条依赖链没有任何代码或注释标记。** widget 工具自身的注册地（`builtInTools.ts:99-102`）和 `resolveToolSelection` 里的 auto-inject（`server.ts:7837`）都没说「主聊天路径靠 skill 自动灌 built-in 来带出我」。

### 2. 重构时砍掉了"看似冗余"的代码

`ac4064f3` 的改动：

```ts
// 旧
for (const tool of Object.keys(builtInTools)) {
    if (!effectiveToolKeys.includes(tool)) effectiveToolKeys.push(tool);
}
console.log('[Skills] Auto-injected all built-in tools because skills are selected');

// 新
const skillRequiredTools = new Set(['Bash', 'Skill']);
for (const skillId of effectiveSkillIds) {
    const skill = skillsManager.getSkillById(skillId);
    if (skill?.allowedTools) for (const tool of skill.allowedTools) skillRequiredTools.add(tool);
}
for (const tool of skillRequiredTools) {
    if (!effectiveToolKeys.includes(tool)) effectiveToolKeys.push(tool);
}
console.log('[Skills] Auto-injected skill-required tools:', Array.from(skillRequiredTools));
```

**意图正当**：sub-agent 的 tool 集合应该收窄到 skill 真正声明需要的，不该把 100+ 个 built-in 全灌给它（token 浪费 + 幻觉风险 + agent crew 上下文炸）。

**问题**：这段代码同时被主聊天和 sub-agent crew 共用，收窄是「全局」的。重构时没意识到「全部 built-in」不是冗余冗余，而是承担了 widget 系统的隐式依赖。

### 3. commit message 没有体现语义改动

`ac4064f3` 的标题：`feat: add managed agent crew orchestration`。看标题完全猜不到这是个 tool-resolution 的语义改动。code review 时按「agent crew 新功能」的角度看，不会去审 `effectiveToolKeys` 注入策略。

### 4. 端到端测试缺失

`ab00be05` 提交了 89 个测试，覆盖：
- registry（注册 / 查找 / 清空）
- document assembly（HTML 拼接、morphdom diff）
- charts（PieChart / BarChart 渲染）
- integration（component-level 集成）

**没有**任何测试断言「LLM 在真实会话里能调到 widgetRenderer 工具」。所有测试都是组件层、不经过 `resolveAllAvailableTools` / `activeTools` / `streamText`。

## 修复

显式把 widget 4 件套加进 `activeToolsSet`，跟 `ToolSearch` 同样模式：

```ts
// electron/server.ts:13513
if (effectiveToolKeys.length > 0) {
    const activeToolsSet = new Set(effectiveToolKeys);
    activeToolsSet.add('ToolSearch');
    // Generative UI tools are always available — the AI decides when to use them
    activeToolsSet.add('widgetReadme');
    activeToolsSet.add('widgetRenderer');
    activeToolsSet.add('pieChart');
    activeToolsSet.add('barChart');
    initialActiveTools = Array.from(activeToolsSet);
}
```

修复的本质是把**隐式依赖显式化** —— 跟 `ToolSearch` 用同样的「无条件加进 active 列表」模式，而不是寄希望于其他机制顺便带出来。

## 补丁修复（2026-05-09 当天）

第一次修复推上去后用户回报「还是不行」。重新追代码发现 **`initialActiveTools` 在主聊天路径上有两处构造点**，第一次只修了第一处：

| 位置 | 触发条件 | 行为 |
|------|---------|------|
| `server.ts:13513-13521` | 进入 `resolveAllAvailableTools` 分支（非 ACP / 非 noTools） | 用 `effectiveToolKeys + ToolSearch + widget×4` 初始化 `initialActiveTools`（**首次修复点**） |
| `server.ts:14361-14365` | `effectiveSkillIds.length > 0` 之后的 skill auto-inject 收尾 | 用 `effectiveToolKeys + ToolSearch` **完全重建** `initialActiveTools`（**漏修点**） |

由于 always-inject skills（`1bfe7ebe`）让 `effectiveSkillIds.length > 0` 在每次会话都成立，第二处必跑、且**晚于**第一处执行 —— 它把第一处刚加的 4 个 widget 工具又抹掉了。结果是首次修复对用户**完全没生效**。

补丁（`66152976`）：在第二处也加上同样 4 行，并在注释里明确点名 PM-126：

```ts
// electron/server.ts:14361-14373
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

### 这次漏修的元教训

这恰好印证了下文「经验教训 §1（隐式依赖显式化）」和「预防措施（长期）§2（always-active 工具列表单一来源）」的必要性：

- **同一个 invariant 被散落在多处用 `activeToolsSet.add(...)` 维护，加新成员时极易漏掉某一处。** 4 个 widget 工具加了第一处没加第二处，且没有任何机制能在 CI 阶段告警。
- **重写型赋值（`initialActiveTools = Array.from(...)`）比增量型（`.push(...)` / `.add(...)`）危险得多。** 第二处是 reset 而不是 amend —— 它不是漏加，而是主动抹掉。code review 时如果只看「加了什么」会完全错过这种"减法"。
- **首次修复时没穷举 `initialActiveTools` 的所有写入点。** 只 grep 修改点周围、只看「widget 在不在 active 列表」，没问"这个变量后面还会不会被改"。

### 立即行动项（由本次漏修触发）

- [x] 补丁修第二处（`66152976`）
- [ ] **建立 `ALWAYS_ACTIVE_TOOLS` 常量**作为 single source of truth，所有 `activeToolsSet` 构造点都从同一个数组展开（替代散落 4 处的 `add('widgetReadme'/...)`）。这是预防措施长期项目 §2 的具体落地形式，现在已经从「nice to have」升级为「必须做」。
- [ ] 在 `initialActiveTools` 写入处加 grep 注释 `// SOURCE-OF-TRUTH: see ALWAYS_ACTIVE_TOOLS` 或类似标记，未来加新 always-active 工具时能被搜到。
- [ ] e2e 测试断言「主聊天路径上 widget 工具在 LLM 看到的 toolset 里」必须覆盖 **always-inject skills 启用的真实场景**（不能只测 `effectiveSkillIds.length === 0` 的退化路径）。

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能完全失效** | 高 | 主聊天路径上 LLM 看不到 widget 工具，无法调用 |
| **静默失败** | 高 | 没有错误、没有日志、AI 自己也不知道这些工具存在 |
| **长期未发现** | 高 | 50 天，跨多个 release |
| **REST 端点不受影响** | — | `/api/chat/completions` 走 `resolveToolSelection`，那里 auto-inject 仍然有效 |

## 经验教训

### 1. 隐式依赖必须显式化

「A feature 能工作，是因为 B feature 顺便把它的依赖灌进来了」—— 这种关系必须在代码里有显式标记（或独立注入机制），否则 B feature 重构时一定会把 A feature 一起砍掉。

**行动项**：审查 `electron/server.ts` 里所有「自动注入工具/skill」的逻辑，找出隐式依赖并显式化。

### 2. 重构时区分「全局共享代码」和「特定路径代码」

`ac4064f3` 的收窄意图是给 sub-agent 用的，但代码段被主聊天复用。重构时应该先问「这段代码是给谁用的？砍了之后所有调用方都还能正常吗？」。

**行动项**：tool-resolution 相关代码应该按调用方拆分（主聊天 vs sub-agent crew vs ACP vs REST），不要靠一个大 if 链共用。

### 3. commit message 要体现语义改动，哪怕是"附带"的

`ac4064f3` 的标题是 `feat: add managed agent crew orchestration`，但实际改了主聊天的工具注入语义。这种「附带改动」必须在 commit body 里明说，否则 review 不到位、回溯定位也困难。

**行动项**：commit message 规范里加一条「附带语义改动必须列在 body 里」。

### 4. AI-driven feature 需要端到端测试

「AI 主动调用某工具」类的 feature，光测渲染层不够 —— 必须有「真实 prompt → 真实 LLM → 真实工具调用」的端到端测试，否则 LLM 看不到工具这种 bug 永远测不出来。

**行动项**：为 generative UI 加 e2e 测试：用一个会触发 visualize 的 prompt，断言 `tool-call` 包含 `widgetRenderer`。

### 5. 静默失败比报错更危险

widget 工具失效后没有任何报错或日志 —— LLM 不知道它们存在，也就不会试着调用，从而没有「工具不存在」的错误。这种失败模式只有用户主动验证才能发现。

**行动项**：在「应该但没注入」的关键工具旁边加 invariant 检查，例如启动时断言 `widgetRenderer in initialActiveTools` for 有 skills 的会话。

## 预防措施

### 短期

- [x] 把 widget 4 件套显式加进 `activeToolsSet`（已修）
- [ ] 给 generative UI 加端到端测试，断言工具能被 LLM 看见
- [ ] 审查所有依赖「灌全部 built-in」的隐式工具，显式列出

### 长期

- [ ] tool-resolution 代码按调用方拆分，主聊天 / sub-agent / ACP / REST 各自有独立的工具集合策略
- [ ] 建立「always-active 工具列表」单一来源，所有自动注入的工具在一个地方声明（替代散落在多处的 `activeToolsSet.add(...)`）
- [ ] code review 规则：tool-resolution / skill-injection 改动必须 reviewer 显式确认所有调用方都还能正常工作

## 相关文件

- `electron/server.ts:13507-13522` - 主聊天路径 activeTools 设置（修复点）
- `electron/server.ts:14338-14370` - skill 自动注入工具逻辑（regression 引入点）
- `electron/server.ts:7837-7843` - legacy `resolveToolSelection` 里的 auto-inject（仍然有效，REST 端点用）
- `electron/tools/builtInTools.ts:99-102` - widget 工具注册
- `electron/tools/generativeUI.ts` - widget 工具定义
- `src/components/generative-ui/` - 前端渲染（不受此 bug 影响）

## 引入此 bug 的 commit

```
ac4064f3cf6acbb32fe997a7fed3d33e8ec5025c
Author: yetone <me@example.com>
Date:   Fri Mar 20 06:05:09 2026 +0800

    feat: add managed agent crew orchestration
```

修改的核心 hunk：

```diff
-                        for (const tool of Object.keys(builtInTools)) {
+                        const skillRequiredTools = new Set(['Bash', 'Skill']);
+                        for (const skillId of effectiveSkillIds) {
+                            const skill = skillsManager.getSkillById(skillId);
+                            if (skill?.allowedTools) {
+                                for (const tool of skill.allowedTools) {
+                                    skillRequiredTools.add(tool);
+                                }
+                            }
+                        }
+                        for (const tool of skillRequiredTools) {
                             if (!effectiveToolKeys.includes(tool)) {
                                 effectiveToolKeys.push(tool);
                             }
                         }
-                        console.log('[Skills] Auto-injected all built-in tools because skills are selected');
+                        console.log('[Skills] Auto-injected skill-required tools:', Array.from(skillRequiredTools));
```
