# Postmortem: 推理级别设置未保持一致

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-276 |
| **严重级别** | P2 - 中等（功能缺陷，影响部分模型与自动化场景） |
| **影响范围** | 使用自定义 OpenAI 兼容网关（如 magpie、LiteLLM）且模型声明自有推理级别/上下文窗口的用户；使用 GLM 等对推理级别枚举严格校验的模型，并在后台任务恢复会话时受影响的用户 |
| **发生时间** | 2026-09-27 ~ 2026-09-28 |
| **持续时间** | 约 15 小时（2026-09-27 13:02 至 2026-09-28 03:42） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含两个相互独立但同属“推理级别设置未保持一致”的功能缺陷：

1. **自定义网关的模型能力被忽略**：对于自定义 OpenAI 兼容网关，系统在拉取 `/models` 列表后仅保留每个模型的 `id`，其余能力全部依赖 models.dev 查询。但 models.dev 并不了解网关自有模型名称（如 magpie 声明的 `deepseek-v4-pro`），因此网关在 `/models` 中声明的 `reasoning: true`、`supported_reasoning_levels`、`context_window`、`max_output_tokens` 等信息完全丢失。用户因此无法看到思考力度控制，或获得错误的上下文窗口与最大输出 token 限制。

2. **后台任务恢复会话时丢失线程级推理级别**：后台任务完成且线程空闲时，系统会以“自动回合”恢复会话。这类自动回合不携带任何推理力度参数，服务器在计算最终推理级别时直接回退到项目默认值或全局 `medium`，完全忽略了用户在会话中显式选择的推理级别。对于 GLM API 这类只接受 `low`、`high`、`max` 的模型，`medium` 会被直接拒绝，导致 `glm-5.3-flash` 每次恢复会话都返回 HTTP 400，尽管用户在界面上看到的是 High。

两个问题都造成了“用户看到/预期的推理级别”与“系统实际发送的推理级别”不一致，影响了模型能力展示与自动化任务的稳定性。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-27 13:02 | 修复：尊重网关自有推理级别与限制 | `8692b33f` |
| 2026-09-28 03:42 | 修复：后台任务恢复会话时保留线程推理级别 | `c2727153` |

## 根因分析

### 问题 1: 自定义网关模型能力仅提取 `id`，忽略网关声明的推理能力与限制

**文件**: `electron/server.ts`、`electron/gateway-model-hints.ts`

**问题**：在 `electron/server.ts` 中，拉取自定义网关 `/models` 列表后，仅提取 `id` 字段，并将所有能力查询交给 `getModelCapabilitiesForApi`。而 `getModelCapabilitiesForApi` 依赖 models.dev，对网关自有模型名称不具备任何认知。因此，网关于 `/models` 条目中直接提供的 `reasoning`、`supported_reasoning_levels`、`context_window`、`max_output_tokens` 等能力提示全部被忽略。

```typescript
// 问题代码
const modelIds = data.data?.map((model: { id: string }) => model.id) || [];
modelsWithCapabilities = await Promise.all(
    modelIds.map(async (id: string) => ({
        id,
        name: id,
        capabilities: await getModelCapabilitiesForApi(id, provider.apiFormat === 'anthropic' ? 'anthropic' : 'custom'),
    }))
);
```

**修复**：保留完整 `/models` 条目对象，并新增 `applyGatewayModelHints` 函数。该函数接收 models.dev 查询得到的 `base` 能力与网关条目原始对象，优先采用网关声明的能力。缺失或 `false` 的提示不会剥夺已有能力。

```typescript
// 修复代码
const items: Array<{ id?: unknown }> = Array.isArray(data.data) ? data.data : [];
modelsWithCapabilities = await Promise.all(
    items
        .filter((item): item is { id: string } => typeof item?.id === 'string' && item.id.length > 0)
        .map(async item => ({
            id: item.id,
            name: item.id,
            // The gateway's own hints (reasoning levels, context window) win over models.dev.
            capabilities: applyGatewayModelHints(
                await getModelCapabilitiesForApi(item.id, provider.apiFormat === 'anthropic' ? 'anthropic' : 'custom'),
                item
            ),
        }))
);
```

新增 `electron/gateway-model-hints.ts` 核心逻辑：

```typescript
export function applyGatewayModelHints(base: ModelCapabilities, item: unknown): ModelCapabilities {
    if (!item || typeof item !== 'object') return base;
    const m = item as Record<string, unknown>;
    const levels = levelsOf(m.supported_reasoning_levels ?? m.reasoning_levels);
    const reasoning = base.reasoning === true || m.reasoning === true || m.supports_reasoning === true || levels.length > 0;
    const contextWindow = positive(m.context_window, m.context_length, m.max_input_tokens, m.max_context_length);
    const maxOutputTokens = positive(m.max_output_tokens, m.max_completion_tokens);
    return {
        ...base,
        ...(reasoning ? { reasoning: true } : {}),
        ...(levels.length > 0 ? { reasoningLevels: levels } : {}),
        ...(contextWindow ? { contextWindow } : {}),
        ...(maxOutputTokens ? { maxOutputTokens } : {}),
    };
}
```

同时，`levelsOf` 会将网关返回的字符串数组或 Codex 风格 `{ effort: string }` 数组转换为系统已知的推理级别列表，过滤掉未知值。

### 问题 2: 后台任务恢复会话时回退链缺少线程级推理级别

**文件**: `electron/server.ts`、`electron/effective-reasoning-effort.ts`

**问题**：后台任务完成时，系统以自动回合恢复线程。该自动回合不携带 `opts.reasoningEffort`，旧逻辑直接回退到项目默认值或全局 `medium`，完全跳过线程上用户选择的 `reasoningEffort`。对于 GLM 这类仅支持 `low`、`high`、`max` 的模型，`medium` 是非法值，API 直接返回 HTTP 400，导致恢复失败。此外，旧逻辑也不会根据模型声明的 `reasoningLevels` 对最终值做吸附修正。

```typescript
// 问题代码
// Determine effective reasoning effort based on model capability and user preference
// Callers that carry no effort of their own (CLI, channels) fall
// back to the project's run default before the global `medium`.
const projectDefaultEffort = getProjectRunDefaults(databaseService.getThreadById(threadId)?.workspaceId)?.reasoningEffort as
    | ReasoningEffort
    | undefined;
const effectiveReasoningEffort = modelSupportsReasoning ? (opts?.reasoningEffort ?? projectDefaultEffort ?? 'medium') : 'off';
```

**修复**：新增 `resolveReasoningEffort` 函数，统一处理推理级别解析。回退链变为：显式请求 → 线程选择 → 项目默认 → 全局 `medium`。同时如果模型声明了 `levels`，而最终值不在列表中，则将其吸附到最近的已知级别；距离相同则取更高者，保证不少于用户预期。

```typescript
// 修复代码
let modelReasoningLevels: string[] | undefined;
// ... 从插件或模型能力中获取 modelReasoningLevels ...

const effectiveReasoningEffort = resolveReasoningEffort({
    supportsReasoning: modelSupportsReasoning,
    requested: opts?.reasoningEffort,
    threadEffort: databaseService.getThreadById(threadId)?.reasoningEffort as ReasoningEffort | undefined,
    projectDefault: projectDefaultEffort,
    levels: modelReasoningLevels,
});
```

新增 `electron/effective-reasoning-effort.ts` 核心逻辑：

```typescript
const ORDER = ['low', 'medium', 'high', 'xhigh', 'max', 'ultra'];

export function resolveReasoningEffort(input: {
    supportsReasoning: boolean;
    requested?: ReasoningEffort | null;
    threadEffort?: ReasoningEffort | null;
    projectDefault?: ReasoningEffort | null;
    levels?: string[] | null;
}): ReasoningEffort {
    if (!input.supportsReasoning) return 'off';
    const effort = (input.requested ?? input.threadEffort ?? input.projectDefault ?? 'medium') as ReasoningEffort;
    const levels = (input.levels ?? []).filter(l => ORDER.includes(l));
    if (effort === 'off' || levels.length === 0 || levels.includes(effort)) return effort;
    const want = ORDER.indexOf(effort);
    if (want < 0) return effort;
    // Nearest listed level; on a tie the higher one, so a resumed turn never thinks less than asked.
    let best = levels[0];
    for (const l of levels) {
        const d = Math.abs(ORDER.indexOf(l) - want);
        const bd = Math.abs(ORDER.indexOf(best) - want);
        if (d < bd || (d === bd && ORDER.indexOf(l) > ORDER.indexOf(best))) best = l;
    }
    return best as ReasoningEffort;
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `8692b33f` | fix(providers): honor a gateway's own reasoning levels and limits |
| `c2727153` | fix(chat): turns resumed after a background task keep the thread's thinking level |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能缺失** | 中 | 使用自定义网关（如 magpie、LiteLLM）的用户无法看到模型思考力度控制 |
| **功能错误** | 中 | 网关声明的上下文窗口与最大输出 token 被 models.dev 错误覆盖，可能影响长文本处理 |
| **任务失败** | 高 | 使用 GLM 等严格枚举模型的用户，后台任务恢复会话时 HTTP 400，自动化流程中断 |
| **用户困惑** | 中 | UI 显示 High 级别，但后端实际发送 medium，行为不一致 |
| **潜在 API 非法调用** | 中 | 模型不支持的推理级别可能被直接发送，触发第三方 API 拒绝 |

## 经验教训

### 1. 外部上游的显式声明应优先于本地缓存或第三方数据库

自定义网关 `/models` 返回的完整对象是模型能力的权威来源。此前仅提取 `id` 并依赖 models.dev，导致上游显式声明被忽略。系统应优先采用网关自身声明，缺失或未知时才使用 models.dev 作为兜底。

**行动项**: 审查所有外部模型列表解析逻辑，确保完整对象被传递并优先采用上游能力提示。

### 2. 后台/自动化操作的回退链必须包含用户线程级偏好

后台任务恢复会话属于自动操作，不能因为自动回合自身不携带参数就跳过用户在会话中的显式选择。线程级设置应被视为“当前会话的默认值”，其优先级应高于项目默认和全局默认。

**行动项**: 将 `resolveReasoningEffort` 推广到所有计算推理级别的路径，并补充覆盖后台恢复、CLI、频道等无参数调用方的单元测试。

### 3. 严格枚举的第三方 API 需要“就近吸附”而非硬编码默认值

GLM 等 API 对推理级别执行严格枚举校验，`medium` 可能是非法值。硬编码默认值或不做能力校验会导致请求直接失败。系统应在发送前将最终值吸附到模型声明的最接近支持级别，并尽量保持用户期望（平局取更高）。

**行动项**: 建立统一的枚举参数能力校验与吸附机制，并在发生吸附时记录日志。

## 预防措施

### 短期

- [ ] 为 `applyGatewayModelHints` 和 `resolveReasoningEffort` 补充更多边界测试（空对象、负数、未知级别、非数组输入）
- [ ] 添加 GLM 等严格校验模型的集成测试：线程级别为 `high` 时后台恢复必须发送 `high` 而非 `medium`
- [ ] 增加日志：当 `resolveReasoningEffort` 发生级别吸附时记录原始值与实际发送值
- [ ] 在自定义网关 `/models` 解析代码处添加调试日志，输出命中的能力提示

### 长期

- [ ] 消除散落的 `opts?.reasoningEffort ?? ...` 回退逻辑，统一通过 `resolveReasoningEffort` 计算
- [ ] 建立模型能力来源优先级规范：网关自有声明 > 插件上报 > models.dev 兜底
- [ ] 增加 E2E 测试覆盖自定义网关模型列表包含 `supported_reasoning_levels`、`context_window`、`max_output_tokens` 的场景
- [ ] 对所有面向第三方 API 的枚举类参数增加发送前能力校验，避免非法值直接导致 HTTP 400

## 相关文档

- `electron/gateway-model-hints.ts` - 新增，网关模型能力提示合并逻辑
- `electron/gateway-model-hints.test.ts` - 新增，网关模型能力提示单元测试
- `electron/server.ts` - 模型列表解析与推理级别计算的主要修改文件
- `electron/effective-reasoning-effort.ts` - 新增，最终推理级别解析与吸附逻辑
- `electron/effective-reasoning-effort.test.ts` - 新增，最终推理级别解析单元测试