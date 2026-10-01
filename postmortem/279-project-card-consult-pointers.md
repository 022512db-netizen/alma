# Postmortem: 项目卡片咨询与继续指引修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-279 |
| **严重级别** | P2 - 一般（功能缺陷/部分用户体验受损） |
| **影响范围** | 使用项目卡片咨询与草稿功能的用户，尤其是仅配置单一 GLM / 自定义 OpenAI 兼容提供商的用户；使用"继续指引"指针的项目卡片用户 |
| **发生时间** | 2026-10-01 |
| **持续时间** | 约 1 分钟（两个修复提交在同一批次先后合入） |
| **修复 Commits** | 2 个 |

## 事故描述

本次线上缺陷集中在项目卡片的两类核心体验上：

1. **项目卡片咨询与草稿在单一模型环境下失败**

   当用户只配置一个可用模型（例如 GLM 或某个第三方 OpenAI 兼容端点）时，"Draft card" 草稿生成流程只尝试使用工具模型 `toolModel`。但这类单模型环境下往往没有可被自动检测到的工具模型，导致草稿接口直接返回 `503 No tool model available`。

   同时，工具模型自动检测逻辑存在硬编码假设：只要发现 OpenAI 类型 provider，就优先选择 `gpt-4o-mini`，即使该 provider 的第三方 Base URL 根本没有列出这个模型。对 GLM、代理网关等第三方端点来说，这个模型 ID 通常不存在，导致请求失败。

   此外，草稿生成还存在超时和解析问题。客户端请求超时仅 30 秒，而推理模型生成较长 JSON 时可能需要更长时间；服务端对模型输出只做非常严格的 JSON 解析，无法处理模型在 JSON 外层包裹自然语言、围栏代码块或只输出思考内容的情况。错误信息也过于笼统，用户只能看到 "try again"。

2. **"继续指引"指针显示 `alma://` URI 而非线程名称**

   即使此前已经做过一次展示层修复，使用 Agent CLI 执行 `alma project card propose --resume alma://...` 或直接粘贴 URI 写入的 resume pointer，仍会把原始 URI 作为指针标签持久化。结果是项目卡片中继续指引区域显示 `alma://thread/...` 这样的原始 URI，而不是可读的线程名称。

   这是因为问题出在数据写入和读取阶段，而不是展示层。原始 URI 标签在 propose、save、accept 和 read 过程中没有被归一化为实际引用对象的标题，旧卡片中的脏数据也没有被愈合。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-01 07:13 | fix(projects): card consult and drafting work with a single GLM model | `08a0a140` |
| 2026-10-01 07:13 | fix(projects): "where to continue" pointers show the thread's name, not alma:// | `929d37e2` |

## 根因分析

### 问题 1: 草稿生成只依赖工具模型，未复用咨询模型选择链

**文件**: `electron/server.ts`

**问题**：`/api/workspaces/:workspaceId/project-card/draft` 接口在生成草稿时，只尝试通过 `getEffectiveToolModel()` 获取工具模型。对于只配置了一个默认模型（如 GLM）但没有独立工具模型的用户，`getEffectiveToolModel()` 结果为空，草稿接口直接返回 503。项目卡片咨询和草稿本应使用同一套模型选择策略，但草稿路径绕过了咨询侧已有的 `resolveConsultModel`。

```typescript
// 问题代码
const toolModelResult = await getEffectiveToolModel();
const parsed = toolModelResult.model ? parseModelString(toolModelResult.model) : null;
const aiModel = parsed ? await getAIModelByProviderId(parsed.providerId, parsed.modelId).catch(() => null) : null;
if (!aiModel) return res.status(503).json({ error: 'No tool model available to draft — configure one in Settings → General.' });
```

**修复**：草稿接口改为与咨询面板共用 `resolveConsultModel`，模型候选顺序变为：指定模型 → 项目默认模型 → 聊天默认模型 → 工具模型 → 任意已启用模型。单模型环境下也能正确选择可用模型。

```typescript
// 修复代码
// Same model chain as the consult pane: a single-model setup (e.g.
// only GLM) has no auto-detected tool model but still has a default.
const resolved = await resolveConsultModel(undefined, parseProjectConfig((ws as { projectConfig?: string | null }).projectConfig));
if (!resolved) return res.status(503).json({ error: 'No model available to draft — set a default chat model or a tool model in Settings.' });

// ...
const result = await generateText({
    model: resolved.model as never,
    abortSignal: AbortSignal.timeout(120_000),
    system: '...',
    prompt: '...',
});
```

### 问题 2: 咨询模型回退链缺少"任意已启用模型"兜底

**文件**: `electron/projectCardConsult.ts`

**问题**：`resolveConsultModel` 原本只尝试：调用方显式传入的模型、项目默认模型、聊天默认模型、工具模型。对于单模型部署且没有设置默认模型/工具模型的场景，候选列表可能为空，导致咨询和草稿均无法找到可用模型。

```typescript
// 问题代码 - 修复前候选顺序中缺少“任意已启用模型”
async function resolveConsultModel(requested: string | undefined, savedConfig: ProjectConfig | null): Promise<{ id: string; model: unknown } | null> {
    const candidates: string[] = [];
    if (requested) candidates.push(requested);
    if (savedConfig?.defaultModel) candidates.push(savedConfig.defaultModel);
    // ...
    const tool = await getEffectiveToolModel();
    if (tool.model) candidates.push(tool.model);
    for (const id of candidates) {
        // 尝试解析并获取模型实例
    }
    return null;
}
```

**修复**：在候选列表末尾追加所有已启用 provider 的第一个可用模型。这样即使默认模型、聊天默认模型和工具模型均未配置，只要系统中有至少一个启用且带模型列表的 provider，就能兜底选择该模型。

```typescript
// 修复代码
export async function resolveConsultModel(requested: string | undefined, savedConfig: ProjectConfig | null): Promise<{ id: string; model: unknown } | null> {
    const candidates: string[] = [];
    if (requested) candidates.push(requested);
    if (savedConfig?.defaultModel) candidates.push(savedConfig.defaultModel);
    // ...
    const tool = await getEffectiveToolModel();
    if (tool.model) candidates.push(tool.model);
    for (const p of databaseService.getAllProviders()) {
        if (!p.enabled || p.type === 'acp' || !Array.isArray(p.models) || !p.models[0]) continue;
        candidates.push(`${p.id}:${p.models[0]}`);
    }
    for (const id of candidates) {
        // 尝试解析并获取模型实例
    }
    return null;
}
```

同时新增 `emptyAnswerError()` 帮助函数，用于把模型空响应转化为包含模型 ID、结束原因和推理内容信息的可读错误信息。

```typescript
/** Why a one-shot call came back without text, in words the pane can show. */
export function emptyAnswerError(modelId: string, finishReason: string | undefined, reasoningText: string | undefined): string {
    const thought = reasoningText && reasoningText.trim() ? ' (it only produced thinking)' : '';
    return `${modelId} returned no answer${thought}, finish reason: ${finishReason ?? 'unknown'}. Try again or pick another model.`;
}
```

### 问题 3: 工具模型自动检测在第三方 OpenAI 兼容 Base URL 上错误选择 `gpt-4o-mini`

**文件**: `electron/tool-model.ts`

**问题**：`getAutoDetectedToolModel` 对 OpenAI 类型 provider 固定使用 `PREFERRED_TOOL_MODELS` 中的第一个模型，通常为 `gpt-4o-mini`。但很多第三方 OpenAI 兼容端点（如 GLM、自定义代理）并不提供 `gpt-4o-mini`。此前逻辑完全没有检查 provider 的实际模型列表，导致自动检测出的模型不可用。

```typescript
// 问题代码
interface ExtendedProviderInfo {
    id: string;
    type: Provider['type'] | 'plugin';
    enabled: boolean;
    hasCredentials: boolean;
    sdkType?: 'openai' | 'openai-compatible' | 'google' | 'anthropic';
}

// ...

// Use the first (most preferred) model for this provider type
// These are well-known model IDs that should always work with the provider
const toolModel = preferredModels[0];
return `${provider.id}:${toolModel}`;
```

**修复**：区分官方 Base URL 和第三方 Base URL。只有在官方 host 上才直接信任首选模型列表；在第三方 Base URL 上，会从 provider 的 `models` 和 `availableModels` 构建 `knownModels` 集合，然后只在首选模型中选取确实存在于该集合中的模型。如果没有首选模型可用，则跳过该 provider，不再硬编码 `gpt-4o-mini`。

```typescript
// 修复代码
const OFFICIAL_HOSTS = ['api.openai.com', 'api.anthropic.com', 'generativelanguage.googleapis.com'];

function isOfficialBaseURL(baseURL: string | null | undefined): boolean {
    if (!baseURL) return true;
    try {
        return OFFICIAL_HOSTS.includes(new URL(baseURL).hostname);
    } catch {
        // Unparseable base URL: treat as third-party so its model list decides.
        return false;
    }
}

interface ExtendedProviderInfo {
    id: string;
    type: Provider['type'] | 'plugin';
    enabled: boolean;
    hasCredentials: boolean;
    knownModels?: Set<string>; // enabled + listed model ids, only for a DB provider on a third-party base URL
    sdkType?: 'openai' | 'openai-compatible' | 'google' | 'anthropic';
}

// 构建 provider 信息时：
knownModels: isOfficialBaseURL(p.baseURL)
    ? undefined
    : new Set(
          [...(Array.isArray(p.models) ? p.models : []), ...(Array.isArray(p.availableModels) ? p.availableModels.map(m => m?.id) : [])].filter(
              (id): id is string => typeof id === 'string'
          )
      ),

// 模型选择逻辑：
const known = provider.knownModels;
const toolModel = known && known.size > 0 ? preferredModels.find(m => known.has(m)) : preferredModels[0];
if (!toolModel) continue;
return `${provider.id}:${toolModel}`;
```

### 问题 4: 草稿/咨询的超时、JSON 解析和空响应处理不够健壮

**文件**: `electron/server.ts`, `src/services/workspaceApiClient.ts`, `electron/projectCardConsult.ts`

**问题**：草稿生成面向的是可能长时间运行的推理模型，但客户端默认请求超时仅为 30 秒；服务端也没有显式设置生成超时。同时，JSON 解析使用非常严格的 `JSON.parse`，只处理了首尾围栏，无法处理输出中包裹着自然语言、推理模型常见的前后解释或只输出思考内容的情况。空响应错误信息也只是笼统的 "try again"。

```typescript
// 问题代码 - 客户端使用默认超时，约 30 秒
return this.request(`/api/workspaces/${workspaceId}/project-card/draft`, {
    method: 'POST',
    body: JSON.stringify({ hint, fromConsult: opts?.fromConsult === true }),
});

// 问题代码 - 服务端严格解析
let draft: { brief?: string; focus?: string } = {};
try {
    draft = JSON.parse(result.text.replace(/^```(?:json)?\n?|```$/g, '').trim());
} catch {
    return res.status(502).json({ error: 'Draft model returned unparseable output — try again.' });
}

// 问题代码 - 咨询侧空响应错误笼统
if (!text) return res.status(502).json({ error: 'The model returned an empty answer — try again.' });
```

**修复**：客户端超时增加到 150 秒，服务端设置 `AbortSignal.timeout(120_000)`。JSON 解析改为先提取文本中的第一个 JSON 对象，再交给 `JSON.parse`。空响应错误信息现在包含模型 ID、结束原因和推理内容长度，并在服务端日志中记录结构化信息。

```typescript
// 修复代码 - 客户端显式增加超时
return this.request(
    `/api/workspaces/${workspaceId}/project-card/draft`,
    {
        method: 'POST',
        body: JSON.stringify({ hint, fromConsult: opts?.fromConsult === true }),
    },
    150_000
);

// 修复代码 - 服务端设置超时并检查空响应
const result = await generateText({
    model: resolved.model as never,
    abortSignal: AbortSignal.timeout(120_000),
    system: '...',
    prompt: '...',
});

if (!result.text?.trim()) {
    return res.status(502).json({ error: emptyAnswerError(resolved.id, result.finishReason, result.reasoningText) });
}

// 修复代码 - JSON 解析
let draft: { brief?: string; focus?: string } = {};
try {
    // Reasoning models may wrap the object in prose or fences.
    const json = result.text.match(/\{[\s\S]*\}/)?.[0] ?? result.text;
    draft = JSON.parse(json);
} catch {
    return res.status(502).json({ error: `${resolved.id} returned unparseable output — try again.` });
}
```

咨询侧空响应处理也改为使用 `emptyAnswerError`：

```typescript
// 修复代码
if (!text) {
    console.warn('[ProjectCardConsult] empty answer', {
        model: resolved.id,
        finishReason: result.finishReason,
        reasoningChars: result.reasoningText?.length ?? 0,
    });
    return res.status(502).json({ error: emptyAnswerError(resolved.id, result.finishReason, result.reasoningText), transcript });
}
```

### 问题 5: 继续指引指针 label 在写入/读取链路中未归一化为线程名称

**文件**: `electron/projectCard.ts`

**问题**：`resume` 指针的 `label` 字段是项目卡片展示时使用的文本。Agent CLI 或旧数据写入指针时，如果没有显式提供标题，就会把原始 URI 作为 label 存储，例如 `alma://thread/<id>`。即使之前已经修复过展示层，由于数据本身没有被修正，卡片仍然显示 `alma://thread/...`。

```typescript
// 问题代码 - 读写路由直接使用原始 label
app.get('/api/workspaces/:id/project-card', (req: Request, res: Response) => {
    const ws = databaseService.getWorkspaceById(req.params.id);
    if (!ws) return res.status(404).json({ error: 'Workspace not found' });
    res.json({
        card: parseProjectCard((ws as { projectCard?: string | null }).projectCard),
        config: parseProjectConfig((ws as { projectConfig?: string | null }).projectConfig),
    });
});

// propose 路由直接保存 cleanResume 后的原始 label
resume: req.body?.resume !== undefined ? cleanResume(req.body?.resume) : undefined,
```

**修复**：新增 `isRawResumeLabel`、`nameResumePointers` 和 `nameCardPointers`，在读取、保存、提议和接受提案时统一将原始 URI label 解析为引用对象的标题；无法解析时保留原 URI label，保证链接仍然可用。同时，Agent 提示信息也更新为支持传入 `<title>`。

```typescript
// 修复代码 - 识别原始 label
function isRawResumeLabel(p: ProjectResumePointer): boolean {
    const label = p.label.trim();
    return !label || label === p.uri || label.startsWith('alma://') || label === p.uri.replace(/^alma:\/\//, '@');
}

// 修复代码 - 解析并命名
async function nameResumePointers(pointers: ProjectResumePointer[], workspaceId: string): Promise<ProjectResumePointer[]> {
    return Promise.all(
        pointers.map(async p => {
            if (!isRawResumeLabel(p)) return p;
            try {
                const resolved = await resolveReference(p.uri, {}, { workspaceId });
                const title = resolved?.exists ? cleanText(resolved.title, 200) : '';
                return title ? { ...p, label: title } : p;
            } catch {
                // Unresolvable pointer keeps its URI label; the card still links.
                return p;
            }
        })
    );
}

async function nameCardPointers(card: ProjectCard, workspaceId: string): Promise<ProjectCard> {
    const resume = await nameResumePointers(card.resume, workspaceId);
    const proposalResume = card.proposal?.resume ? await nameResumePointers(card.proposal.resume, workspaceId) : undefined;
    return { ...card, resume, ...(card.proposal ? { proposal: { ...card.proposal, resume: proposalResume } } : {}) };
}
```

相关路由同步改为异步处理：

```typescript
// 修复代码 - 读取时愈合
app.get('/api/workspaces/:id/project-card', async (req: Request, res: Response) => {
    const ws = databaseService.getWorkspaceById(req.params.id);
    if (!ws) return res.status(404).json({ error: 'Workspace not found' });
    const card = parseProjectCard((ws as { projectCard?: string | null }).projectCard);
    res.json({
        card: card ? await nameCardPointers(card, ws.id) : null,
        config: parseProjectConfig((ws as { projectConfig?: string | null }).projectConfig),
    });
});

// 修复代码 - 写入/提议/接受时归一化
resume: req.body?.resume !== undefined ? await nameResumePointers(cleanResume(req.body?.resume), ws.id) : undefined,
```

Agent 提示语法也更新为支持 `<title>`：

```typescript
// 修复代码
`alma project card propose ${ws.id} --focus "..." [--brief "..."] [--resume alma://kind/id "<title>" ...] --reason "..."`
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `08a0a140` | fix(projects): card consult and drafting work with a single GLM model |
| `929d37e2` | fix(projects): "where to continue" pointers show the thread's name, not alma:// |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **草稿功能不可用** | 高 | 仅配置单一 GLM / 自定义模型且没有独立工具模型时，点击 "Draft card" 会直接看到 "No tool model available" 错误 |
| **模型选择错误** | 中 | 第三方 OpenAI 兼容端点可能被自动检测为 `gpt-4o-mini`，导致实际请求失败或走错模型 |
| **草稿输出解析失败** | 中 | 推理模型输出 JSON 外层包含自然语言或围栏时，用户会看到 "unparseable output" 错误 |
| **超时中断** | 中 | 客户端 30 秒默认超时可能过早中断草稿生成 |
| **指针标签不可读** | 中 | "继续指引"显示 `alma://thread/...` 原始 URI，用户无法快速识别具体线程 |
| **空响应诊断困难** | 低 | 空响应错误信息笼统，没有模型名称和结束原因，用户难以自行处理 |

## 经验教训

### 1. 同一业务路径必须复用统一模型选择策略

草稿生成和项目卡片咨询本质上是同一业务链路，但草稿接口独立实现了模型选择逻辑，导致与咨询侧行为不一致。单模型环境下的合法配置被错误判断为不可用。

**行动项**: 将 `resolveConsultModel` 提升为项目卡片相关功能的唯一模型选择入口，并为其补充单模型、空配置、多 provider 混合配置的单元测试。

### 2. 第三方兼容端点不能假设官方模型 ID

工具模型自动检测此前假定 OpenAI 类型 provider 一定支持 `gpt-4o-mini`。对于第三方兼容端点或代理网关，这个假设不成立。模型选择必须结合 provider 实际暴露的模型列表。

**行动项**: 在自动检测逻辑中优先使用 provider 的有效模型列表，并将该策略推广到其他模型自动选择场景；为第三方 Base URL + 无 `gpt-4o-mini` 的场景增加回归测试。

### 3. AI 输出解析和超时需要适配推理模型真实行为

推理模型可能输出 JSON 外包裹的 prose、代码围栏、只输出 thinking 内容，或者需要更长生成时间。严格解析和默认 30 秒超时对这类模型过于脆弱。

**行动项**: 建立共享的 AI 结构化输出提取工具，统一从模型输出中提取 JSON 对象；为生成式接口定义更合理的超时策略，并在错误响应中包含模型、finishReason 和 reasoningText 等诊断信息。

### 4. 展示层修复不能替代数据归一化

指针 label 之前只在展示层做过处理，但写入和读取链路仍会持久化原始 URI。脏数据存在时，展示层修复只能缓解一部分显示问题，无法彻底解决。

**行动项**: 在数据写入和读取时统一进行 label 归一化，并为旧数据提供读取时愈合机制；对 propose、save、accept 和 read 各路径增加指针 label 回归测试。

## 预防措施

### 短期

- [ ] 增加单模型 / GLM provider 下的项目卡片咨询和草稿集成测试
- [ ] 为 `resolveConsultModel` 和 `getAutoDetectedToolModel` 增加第三方 Base URL、空模型列表等单元测试
- [ ] 在草稿和咨询空响应路径增加结构化日志与告警
- [ ] 增加 resume pointer 原始 URI label 治愈的回归测试

### 长期

- [ ] 抽取统一的项目卡片模型解析与草稿生成 service，避免各路由重复实现模型选择
- [ ] 建立 AI 结构化输出解析和验证的统一工具库
- [ ] 以 provider 实际模型列表为单一事实来源，移除所有硬编码官方模型 ID 的自动检测假设
- [ ] 增加第三方 OpenAI 兼容 provider 的 E2E 测试覆盖

## 相关文档

- `electron/projectCardConsult.ts` - 咨询模型解析链、空响应错误信息
- `electron/server.ts` - 草稿接口模型选择、超时与 JSON 解析
- `electron/tool-model.ts` - 工具模型自动检测与第三方 Base URL 模型校验
- `src/services/workspaceApiClient.ts` - 客户端草稿请求超时配置
- `electron/projectCard.ts` - 继续指引指针 label 归一化与旧数据愈合