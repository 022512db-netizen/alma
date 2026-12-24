# Postmortem: AI SDK v7 迁移问题

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-157 |
| **严重级别** | P1 - 高 (多个核心辅助功能静默失效) |
| **影响范围** | 所有依赖 AI SDK 的后台辅助功能：线程标题自动生成、记忆提取与清理、Git 分支/提交消息生成、工作区命名、冲突解决、工具组摘要等 |
| **发生时间** | 2026-07-17 18:29 ~ 2026-07-18 15:48 |
| **持续时间** | 约 21 小时 19 分钟 |
| **修复 Commits** | 4 个 |

## 事故描述

在将项目 AI SDK 从 v6 升级至 v7 的过程中，虽然主要对话流（`streamText`）经过验证工作正常，但大量散布在 `server.ts`、Telegram/Discord 桥接、记忆服务、上下文压缩等模块中的辅助 LLM 调用点被遗漏或错误迁移，导致这些功能在用户无感知的情况下静默失败。

具体表现为：

1. **线程标题卡死**：用户新建对话后，标题始终停留在“New Chat”，无法自动生成。
2. **记忆系统瘫痪**：记忆检索查询重写、对话记忆提取、临时记忆清理全部失败，错误被 `try/catch` 吞没，用户长期记忆无法积累和更新。
3. **Git 集成异常**：自动生成的 Git 分支名和提交信息（conventional commits）不再工作，用户操作回退到手动命名。
4. **会话工作区命名失败**：基于对话内容自动创建的文件夹名（slug）生成失败，导致工作区组织混乱。
5. **DeepSeek 模型 CI 崩溃**：遗留的旧版补丁文件与新版本号不匹配，导致 `patch-package` 硬失败，阻塞所有 CI 构建流水线。

以上功能均无前端错误提示，用户仅在功能缺失时才会察觉，问题持续了约一天。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-07-17 18:29 | 执行 AI SDK v6 → v7 主升级，适配大部分 breaking changes，但未覆盖所有非核心流程的调用点和运行时限制 | `a24836e7` |
| 2026-07-17 19:15 | 清理 deprecated v6 别名（`system`→`instructions` 等），修复 steer 重试丢失问题，但未审计到那些仍通过 `messages` 数组传递系统消息的隐藏调用 | `5f3ede69` |
| 2026-07-17 23:15 | 修复因 v7 拒绝 `messages` 中包含 `role: 'system'` 条目而导致的工具助手静默失败，覆盖标题生成、记忆、Git 等 10+ 个场景 | `b13b8b0b` |
| 2026-07-18 15:48 | 删除与升级后的 `@ai-sdk/deepseek 3.0.11` 版本不匹配的旧补丁文件，恢复 CI 构建 | `564114b2` |

## 根因分析

### 核心问题：V7 主升级（`a24836e7`）仅适配了主要聊天管线，未审计所有辅助 LLM 调用点

第一个 commit 正确修改了 `streamText`/`generateText` 中的 `maxTokens`→`maxOutputTokens`、`tool()` 泛型签名、token 使用统计结构、provider tool factory 名称等，并验证了主工具循环流式传输正常。然而，将 `system` 属性迁移为 `instructions` 的重构工作直到第二个 commit 才开始，且从未彻底扫描那些直接在 `messages` 参数中插入 `{ role: 'system', content: ... }` 的遗留代码。这导致两类连锁故障：

#### 1. API 别名迁移不彻底，遗留弃用属性

**影响文件**：`discord-bridge.ts`、`message-bridge.ts`、`telegram-bot.ts`、`tts-utils.ts`、`context-compactor.ts`、`server.ts` 等多处

在 v7 中，`system` 参数已正式更名为 `instructions`，`experimental_repairToolCall` 改为 `repairToolCall`，`onFinish` 改为 `onEnd` 等。第一次 commit 虽然改了部分，但仍有大量调用仍使用旧名称，这些弃用别名在 v7 中仍兼容，但并非长期方案，且容易掩盖真正的问题——那些根本不能再使用别名的地方（如下文的 system-in-messages 限制）。

#### 2. AI SDK v7 运行时禁止在 messages 中包含 system 角色

**文件**：`conflictResolver.ts`、`memory-sleep-service.ts`、`server.ts`、`tool-group-summary.ts` 等

V7 引入了一条运行时校验：**如果 `messages` 数组中出现 `role: 'system'` 条目，`generateText`/`streamText` 会直接抛出 `InvalidPromptError`，要求必须改用 `instructions` 选项传递系统提示。** 由于 TypeScript 类型系统无法追踪数组内对象的 `role` 字面量，此限制无法在编译期发现。项目中存在大量如下模式：

```typescript
// 问题代码 — 多处存在
const result = await generateText({
    model: aiModel,
    messages: [
        { role: 'system', content: SYSTEM_PROMPT },  // ← v7 运行时直接抛出！
        { role: 'user', content: userPrompt },
    ],
});
```

因为几乎所有辅助功能都包裹在 `try/catch` 块中以避免阻塞主流程，这个错误被静默吞没，功能在用户无感知的情况下失效。

**修复**：将所有此类调用迁移为 `instructions` 参数，并从 `messages` 中移除 system 条目。同时，为向后兼容的外部 API 客户端（OpenAI-compatible 端点）和可能包含历史 system 消息的遗留线程，在 `generateText` 和 `streamText` 中添加了 `allowSystemInMessages: true`。

```typescript
// 修复代码 — 例如冲突解决器
const result = await generateText({
    model: aiModel,
    instructions: SYSTEM_PROMPT,          // 系统提示移入正式参数
    messages: [{ role: 'user', content: userPrompt }],
    maxOutputTokens: 8000,
});
```

```typescript
// 修复代码 — 对外兼容端点
const result = streamText({
    model: aiModel,
    messages: convertedMessages,
    allowSystemInMessages: true,   // 外部客户端可能合法携带 system 消息
    tools: selectedTools,
    repairToolCall,
});
```

#### 3. Token 使用量结构变更处理不完整

**文件**：`server.ts`

V7 将 `LanguageModelUsage` 中的拍平字段迁移为嵌套结构：
- `cachedInputTokens` → `inputTokenDetails.cacheReadTokens`
- `reasoningTokens` → `outputTokenDetails.reasoningTokens`

主升级 commit 在部分位置做了适配，但仍有几处遗留了旧的访问路径，导致这些位置的 usage 统计数值为 `undefined`。这在运行时虽不抛错，但会造成用量监控数据缺失。

```typescript
// 问题代码（遗留）
reasoningTokens: totalUsage?.reasoningTokens,
cachedInputTokens: totalUsage?.cachedInputTokens,

// 修复代码
reasoningTokens: totalUsage?.outputTokenDetails.reasoningTokens,
cachedInputTokens: totalUsage?.inputTokenDetails.cacheReadTokens,
```

#### 4. 动态上下文注入使用了被禁止的 system 消息

**文件**：`server.ts`

此前针对 Qwen 模型“System message must be at the beginning”的约束，存在一段特殊分支：将动态上下文作为 `role: 'system'` 的独立消息插入 `modelMessages` 开头。在 V7 中，此操作直接触发 `InvalidPromptError`。此次修复彻底移除了该分支，统一将动态上下文合并到最后一条 user 消息的内容中，对所有模型一视同仁。

#### 5. Steer 功能在重试时丢失

**文件**：`server.ts`（`5f3ede69` 修复）

V7 重构 `onStepFinish` → `onStepEnd` 时，发现 steal 提示词快照（`messages`）是在重试逻辑外捕获的，导致 AI 在可恢复错误后重试时，先前已注入的 steering 消息没有被写入模型上下文（它们仍在 UI 中可见，但对模型无效）。此次将 steer 消息的排出逻辑扩展到基础快照中，确保重试时 steering 指令不丢失。

#### 6. 补丁残留导致 CI 硬失败

**文件**：`patches/@ai-sdk+deepseek+2.0.29.patch`

升级 `@ai-sdk/deepseek` 到 3.0.11 后，未同步删除针对 2.0.29 版本的自定义补丁。`patch-package` 在安装阶段检测到版本号不匹配，直接终止安装进程，导致所有 `v0.0.877` 发布构建和后验生成器等 CI 流水线全部失败。实际上，补丁所修复的 DeepSeek V4 reasoning 保留逻辑在上游 3.0.11 中已有原生支持，因此补丁直接作废。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `a24836e7` | feat(deps): 执行 AI SDK v6 → v7 主升级，适配核心 API 的 breaking changes |
| `5f3ede69` | refactor(ai): 迁移弃用别名（`system`→`instructions` 等），修复 steer 重试丢失，保留 steering 跨重试 |
| `b13b8b0b` | **关键修复**：将所有通过 `messages` 传递 system 消息的辅助调用点迁移至 `instructions`，添加 `allowSystemInMessages` 兼容开关，移除 Qwen 特殊分支 |
| `564114b2` | fix(ci): 移除与新版 `@ai-sdk/deepseek` 不兼容的旧补丁，恢复 CI |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **线程标题生成失败** | 高 | 所有新对话标题停留在 "New Chat"，用户难以组织和回溯对话 |
| **记忆系统静默失效** | 高 | 记忆检索查询不复写、新记忆不再提取、临时记忆不清洗，用户长期记忆库冻结 |
| **Git 分支/提交生成失败** | 中 | 无法自动生成规范的分支名和 Conventional Commits 消息，开发者需手动撰写 |
| **工作区文件夹命名失败** | 中 | 基于任务内容自动创建的工作区 slug 中断，影响文件系统组织 |
| **工具组摘要缺失** | 低 | 批量工具调用结果不再生成人性化摘要，降低可读性 |
| **CI 构建阻塞** | 严重 | 所有发布及自动化任务因补丁冲突而中止，持续约一天 |

## 经验教训

### 1. 大规模 SDK 升级必须审计所有调用点，而非仅验证热路径

AI SDK v7 引入了编译期无法捕获的运行时限制（`InvalidPromptError`），仅在主聊天管线做回归测试不足以确保全系统健康。升级后应对所有 `generateText`/`streamText` 调用点进行全量 grep 并逐个验证。

**行动项**：建立 AI SDK 调用清单文档，每次升级依清单逐项验证。

### 2. 弃用别名的迁移应与主升级同步彻底完成，避免“技术债务”延长

第一个 commit 保留了部分 `system` 别名，直到第二个 commit 才清理，期间遮蔽了真正的 `messages` 内含 system 条目的问题。别名迁移应作为升级包的一部分，一次性、无遗漏地完成。

**行动项**：引入 lint 规则（如 `no-restricted-syntax`）禁止使用弃用 API 别名，在升级当天即强制迁移。

### 3. 运行时限制需要额外的防御性 lint 或测试

V7 禁止 `messages` 中包含 `role: 'system'` 的规则是纯运行时检查，类型系统无法协助。需要编写自定义 ESLint 规则或单元测试，验证所有 `generateText`/`streamText` 的 `messages` 中不存在 `{ role: 'system' }` 字面量。

**行动项**：开发专属 ESLint 插件，检测传递至 AI SDK 的消息数组中是否包含 role: 'system'，并建议使用 `instructions`。

### 4. 补丁文件必须与依赖版本严格耦合，升级时自动清理

本次补丁残留导致全 CI 瘫痪，表明补丁管理未与依赖升级流程集成。应在自动化升级过程中扫描 `patches/` 目录，若存在与目标版本不一致的补丁，立即报警或自动移除。

**行动项**：在 CI 的依赖安装步骤前添加补丁版本校验，不匹配时给出清晰错误而非静默失败。

## 预防措施

### 短期
- [ ] 对项目中所有 `generateText`/`streamText` 调用点进行全量审计，确保无遗漏的 system-in-messages 模式
- [ ] 添加 ESLint 规则，禁止使用 AI SDK 已弃用的别名（`system`、`experimental_repairToolCall` 等）
- [ ] 编写集成测试，覆盖线程标题生成、记忆提取、Git 分支名生成等辅助 LLM 调用，要求其在 SDK 升级后给出预期输出
- [ ] 审查 `patches/` 目录，清除所有不匹配当前版本的补丁文件

### 长期
- [ ] 建立 AI SDK 调用清单和冒烟测试套件，每次版本升级后自动运行，验证所有辅助 LLM 功能仍能正常响应
- [ ] 引入 patch-package 的 preinstall 钩子，版本不匹配时发出警告并询问是否删除过时补丁，而非硬失败
- [ ] 将动态上下文注入逻辑从特定模型分支彻底抽象为通用管道，避免未来不同 SDK 版本间的兼容性问题
- [ ] 增加对辅助 LLM 调用的监控告警（如连续三次标题生成为 "New Chat" 触发警告），让静默失败可观测

## 架构建议

### 标准的系统提示注入模式（V7+）

```
┌── 外部 API 客户端（OpenAI-compatible）
│   允许 `allowSystemInMessages: true`
│   直接透传 messages（可能含 system）
└──┐

┌── 内部功能调用
│   系统提示 → `instructions` 参数
│   用户提示 → `messages: [{ role: 'user', content }]`
│   绝对禁止在 messages 中插入 `role: 'system'`
└──┘
```

### 上下文集成的统一流程

动态上下文（时间、用户设置、检索知识等）不再以独立 system 消息注入，而是：

```
最后一条 user 消息
  ├─ 原始内容 (string | content parts array)
  └─ 动态上下文（作为前置文本块附加）
```

该流程对所有模型一视同仁，消除特定厂商的分支逻辑，降低维护成本和升级风险。

## 相关文档

- `electron/server.ts` - 主要聊天管线、标题生成、Git 分支名/提交信息、记忆提取与清理、OpenAI-compatible 端点
- `electron/channels/message-bridge.ts` - 钉钉/企业微信等消息桥接中的 emoji 反应生成
- `electron/channels/telegram-bot.ts` - Telegram 机器人情感分析、反应决策、多模态回复
- `electron/channels/discord-bridge.ts` - Discord 桥接回复决策
- `electron/channels/tts-utils.ts` - TTS 语音/文字选择决策
- `electron/context-compactor.ts` - 上下文压缩总结生成
- `electron/conflictResolver.ts` - 文件冲突自动解决
- `electron/memory-sleep-service.ts` - Layer-3 记忆合并
- `electron/tool-group-summary.ts` - 工具组调用批处理摘要
- `electron/end-resource-extractor.ts` - 对话结束资源提取
- `electron/skill-analysis.ts`, `electron/skill-extraction.ts` - 技能分析与提取
- `electron/suggestion-generator.ts` - 建议生成
- `electron/tool-analysis.ts` - 工具分析
- `electron/tools/toolCallRepair.ts` - 工具调用修复
- `electron/tools/bash-analyzer.ts` - Bash 执行分析
- `electron/tools/toolSearch.ts` - 工具检索
- `electron/vision-model.ts` - 视觉模型调用
- `electron/services/activityAnalyzer.ts`, `electron/services/activityReport.ts` - 活动分析报告
- `patches/@ai-sdk+deepseek+2.0.29.patch` - 已移除的过时 DeepSeek 补丁