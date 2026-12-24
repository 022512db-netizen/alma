# Postmortem: 项目模型与思考级别配置

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-251 |
| **严重级别** | P2 - 一般（功能性问题，影响项目默认模型/思考级别配置与 DeepSeek 提供者的推理等级） |
| **影响范围** | 所有使用项目卡片“运行配置 → 优先使用”的用户；所有配置 DeepSeek 提供者的用户；从侧边栏“+”或首页默认项目新建线程的用户 |
| **发生时间** | 2026-09-17 15:30（修复提交时间；问题此前已存在并由用户 2113ic 报告） |
| **持续时间** | 约 29 秒（同一批次两次修复提交间隔） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含两个相互独立但同属“模型 / 思考级别配置”范畴的功能缺陷。

第一个缺陷与项目卡片的“运行配置”默认值有关。项目卡片中配置的“优先使用”默认模型和思考级别，本应在所有新建线程入口生效。但实际只有首页作曲者在手动选择项目后才会应用这些默认值；侧边栏的“+”按钮先创建线程、再以 `updateThread` 附加工作区，导致服务端在创建线程时从未读取项目配置；预设的默认项目路径也完全跳过了默认值应用逻辑。更隐蔽的是，首页首次发送消息时，作曲者界面虽然显示了项目级别的思考级别（例如 `max`），但创建线程的负载中并没有持久化该值，导致数据库中保存的仍是列的默认值 `medium`。用户重开线程时会看到与实际运行级别不一致的显示。

第二个缺陷与 DeepSeek 提供者的推理努力级别（reasoning effort）有关。DeepSeek 提供者从未接收到用户选择的思考级别：OpenAI 的 effort 路径被 `isOpenAIProvider` 门控，天然排除 `type === 'deepseek'`，而代码中又没有任何地方填充 `providerOptions.deepseek`。结果是每个 DeepSeek 请求都以 DeepSeek 默认的 `high` 级别运行，即使用户显式选择了 `Off`。同时作曲者展示的是通用的 Low/Medium/High/X High 等级列表，DeepSeek 支持的 `Max` 级别不可达；默认 `medium` 被错误地 clamp 到模型顶层级别而不是最近的级别。更严重的是，自动 clamp 结果被当作用户的显式选择写入了持久化槽，导致一个保存为 `max` 的线程重开后被降级为 `high` 并覆盖数据库中的原始值。

两个缺陷均来自用户在 `#chit-chat-cn` 频道的报告（2113ic），属于影响用户体验与配置正确性的功能性问题，无数据安全风险。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-17 15:30:12 | 修复 DeepSeek 思考级别未传递到 API、作曲者缺少 Low/High/Max 选项 | `d1ae367f` |
| 2026-09-17 15:30:41 | 修复项目卡片默认模型与思考级别未应用到新线程 | `ee0235eb` |

## 根因分析

### 问题 1：侧边栏创建线程后附加工作区，绕过项目默认配置

**文件**: `src/components/ProjectSidebar.tsx`

**问题**：侧边栏“+”按钮创建线程时没有携带 `workspaceId`，而是在创建成功后通过单独的 `updateThread` 调用附加工作区。服务端创建线程时因为缺少工作区信息，完全无法读取并应用项目的运行默认配置。

```typescript
// 问题代码
const thread = await chatThreadManager.createThread();
if (workspaceId) {
    await chatThreadManager.updateThread(thread.id, { workspaceId });
    thread.workspaceId = workspaceId;
}
```

**修复**：在创建线程时直接传入 `workspaceId`，让服务端创建流程获得完整上下文，从而能够播种项目的默认模型与思考级别。

```typescript
// 修复代码
// Create the thread inside the project directly so the server can
// seed it with the project's run defaults (model / thinking effort).
const thread = await chatThreadManager.createThread(undefined, undefined, undefined, workspaceId ?? undefined);
```

### 问题 2：服务端线程创建 API 不读取项目运行配置

**文件**: `electron/server.ts`（`POST /api/threads`）

**问题**：服务端处理线程创建时，传入的工作区 ID 已经被解析为 `finalWorkspaceId`，但创建线程时直接使用请求中的 `model` 参数，完全没有查询项目卡片配置，导致项目默认模型/思考级别在服务端入口处丢失。

```typescript
// 问题代码
const thread = databaseService.createThread(title, model, finalWorkspaceId, enableArtifacts);
```

**修复**：新增 `getProjectRunDefaults()` 工具函数读取项目运行配置；创建线程时，若调用方未显式指定模型，则回退到项目默认模型；若项目配置了默认思考级别，则在创建线程后再更新该字段。

```typescript
// 修复代码
const projectDefaults = getProjectRunDefaults(finalWorkspaceId);
let thread = databaseService.createThread(title, model || projectDefaults?.model, finalWorkspaceId, enableArtifacts);
if (projectDefaults?.reasoningEffort) {
    thread = databaseService.updateThread(thread.id, { reasoningEffort: projectDefaults.reasoningEffort as ReasoningEffort }) ?? thread;
}
```

同时在 `electron/projectCard.ts` 中新增了默认值读取函数：

```typescript
export function getProjectRunDefaults(workspaceId: string | null | undefined): ProjectRunDefaults | null {
    if (!workspaceId) return null;
    try {
        const ws = databaseService.getWorkspaceById(workspaceId);
        if (!ws || ws.isTemporary) return null;
        const cfg = parseProjectConfig((ws as { projectConfig?: string | null }).projectConfig ?? null);
        if (!cfg) return null;
        const out: ProjectRunDefaults = {};
        if (cfg.defaultModel) out.model = cfg.defaultModel;
        if (cfg.defaultReasoningEffort) out.reasoningEffort = cfg.defaultReasoningEffort;
        return out.model || out.reasoningEffort ? out : null;
    } catch {
        return null;
    }
}
```

### 问题 3：生成路径没有回退到项目默认思考级别

**文件**: `electron/server.ts`（生成路径）

**问题**：当调用方没有携带自己的 `reasoningEffort`（例如 CLI、channels 等入口）时，系统直接回退到全局默认值 `medium`，完全忽略了线程所属项目的运行配置。

```typescript
// 问题代码
const effectiveReasoningEffort = modelSupportsReasoning ? (opts?.reasoningEffort ?? 'medium') : 'off';
```

**修复**：在回退链中插入项目默认思考级别，使其位于显式调用方参数与全局默认 `medium` 之间：

```typescript
// 修复代码
const projectDefaultEffort = getProjectRunDefaults(databaseService.getThreadById(threadId)?.workspaceId)?.reasoningEffort as
    | ReasoningEffort
    | undefined;
const effectiveReasoningEffort = modelSupportsReasoning ? (opts?.reasoningEffort ?? projectDefaultEffort ?? 'medium') : 'off';
```

### 问题 4：首页作曲者仅在手动切换工作区时应用项目默认值

**文件**: `src/pages/Main.tsx`

**问题**：应用项目默认模型/思考级别的逻辑只存在于 `handleWorkspaceChange` 回调中。当工作区通过“预设默认项目”设置自动进入作曲者时，该回调不会触发，导致默认值从未被读取和应用。

```typescript
// 问题代码
setWorkspaceId(id);
setUseWorktree(null);
if (id) {
    void workspaceApiClient
        .getProjectCard(id)
        .then(({ config }) => {
            if (config?.defaultModel) setSelectedModel(config.defaultModel);
            if (config?.defaultReasoningEffort) setReasoningEffort(config.defaultReasoningEffort as ReasoningEffort);
        })
        .catch(() => {});
}
```

**修复**：将默认值应用逻辑迁移到以 `workspaceId` 为依赖的 `useEffect` 中，使任何导致工作区变化的路径——手动选择或预设默认项目——都能正确应用项目默认值，并处理异步竞态。

```typescript
// 修复代码
useEffect(() => {
    if (!workspaceId) return;
    let cancelled = false;
    void workspaceApiClient
        .getProjectCard(workspaceId)
        .then(({ config }) => {
            if (cancelled) return;
            if (config?.defaultModel) setSelectedModel(config.defaultModel);
            if (config?.defaultReasoningEffort) setReasoningEffort(config.defaultReasoningEffort as ReasoningEffort);
        })
        .catch(() => {});
    return () => {
        cancelled = true;
    };
}, [workspaceId]);
```

### 问题 5：首页创建线程时未持久化作曲者显示的思考级别

**文件**: `src/pages/Main.tsx`（`networkWork`）

**问题**：首页作曲者显示了项目级思考级别并以此执行首轮，但创建线程后的 `updatePayload` 中没有包含 `reasoningEffort` 字段。因此数据库中保存的是列的默认值 `medium`，重开线程后显示与实际运行级别不一致。

```typescript
// 问题代码
const newThread = await chatThreadManager.createThread(undefined, selectedModel || undefined, enableArtifacts);
// ...
const updatePayload = {
    // ...
    skillIds: selectedSkillIds,
    tools: selectedTools,
    toolsCompactView,
};
```

**修复**：线程创建时携带工作区 ID，并在更新负载中持久化作曲者当前显示的思考级别。

```typescript
// 修复代码
const newThread = await chatThreadManager.createThread(undefined, selectedModel || undefined, enableArtifacts, workspaceId || undefined);
// ...
const updatePayload = {
    // ...
    skillIds: selectedSkillIds,
    tools: selectedTools,
    toolsCompactView,
    // The level shown in this composer is what the first turn runs
    // with; store it so reopening the thread shows the same thing
    // instead of the column default.
    reasoningEffort,
};
```

### 问题 6：DeepSeek 未接收到任何推理努力级别

**文件**: `electron/deepseek-language-model.ts`、`electron/server.ts`

**问题**：OpenAI 的 reasoning effort 路径被 `isOpenAIProvider` 门控，天然排除了 `type === 'deepseek'`；而没有任何代码填充 `providerOptions.deepseek`。因此所有 DeepSeek 请求都静默运行在 DeepSeek 默认的 `high` 级别，即使用户选择了 `Off`。Responses 传输层旧的 `withDeepSeekStatelessOptions` 只合并 `openai` options，完全忽略了 DeepSeek 自身配置。

```typescript
// 问题代码（语义提取）
// 1. OpenAI effort 路径被 isOpenAIProvider 门控，deepseek 类型被排除
// 2. providerOptions.deepseek 从未被填充
// 3. withDeepSeekStatelessOptions 只合并 openai options
function withDeepSeekStatelessOptions(options: LanguageModelV4CallOptions): LanguageModelV4CallOptions {
    const openaiOptions = options.providerOptions?.openai;
    return {
        ...options,
        providerOptions: {
            ...options.providerOptions,
            openai: {
                ...(openaiOptions && typeof openaiOptions === 'object' && !Array.isArray(openaiOptions) ? openaiOptions : {}),
```

**修复**：新增 DeepSeek 专用映射 `mapDeepSeekReasoningEffort()` 将作曲者等级折叠到 DeepSeek 的真实等级（off/none、low、medium/high/xhigh→high、max/ultra→max），并通过 `buildDeepSeekProviderOptions()` 生成两种传输格式都能读取的 provider options；生成路径中显式为 DeepSeek 填充 `providerOptions.deepseek`。

```typescript
// 修复代码 - 映射逻辑
export function mapDeepSeekReasoningEffort(effort: string | undefined): DeepSeekReasoningEffort | undefined {
    switch (effort) {
        case 'off':
        case 'none':
            return 'none';
        case 'minimal':
        case 'low':
            return 'low';
        case 'medium':
        case 'high':
        case 'xhigh':
            return 'high';
        case 'max':
        case 'ultra':
            return 'max';
        default:
            return undefined;
    }
}

// 修复代码 - 两种传输格式共用的 provider options
export function buildDeepSeekProviderOptions(
    effort: string | undefined
): { thinking: { type: 'enabled' | 'disabled' }; reasoningEffort?: 'low' | 'high' | 'max' } | undefined {
    const mapped = mapDeepSeekReasoningEffort(effort);
    if (!mapped) return undefined;
    if (mapped === 'none') return { thinking: { type: 'disabled' } };
    return { thinking: { type: 'enabled' }, reasoningEffort: mapped };
}

// 修复代码 - 生成路径填充 DeepSeek providerOptions
if (provider?.type === 'deepseek' && modelSupportsReasoning) {
    const deepseekOptions = buildDeepSeekProviderOptions(effectiveReasoningEffort);
    if (deepseekOptions) {
        providerOptions.deepseek = { ...(providerOptions.deepseek || {}), ...deepseekOptions };
    }
}
```

### 问题 7：DeepSeek 模型未公告其真实支持的思考级别

**文件**: `electron/server.ts`（`GET /api/models`）

**问题**：模型能力接口返回的 `capabilities` 直接使用合并结果，没有针对 DeepSeek 提供者覆盖 `reasoningLevels`。作曲者因而只能展示通用等级列表，DeepSeek 支持的 `Max` 级别不可达，而 `medium` 等对 DeepSeek 无区分度的等级却占用了菜单项。

```typescript
// 问题代码
capabilities: mergedCapabilities,
```

**修复**：当提供者类型为 `deepseek` 且模型支持推理时，覆盖 `reasoningLevels` 为 `['low', 'high', 'max']`，使作曲者正确展示 DeepSeek 真实支持的三档等级。

```typescript
// 修复代码
capabilities: {
    ...mergedCapabilities,
    ...(provider.type === 'deepseek' && mergedCapabilities.reasoning ? { reasoningLevels: [...DEEPSEEK_REASONING_LEVELS] } : {}),
},
```

### 问题 8：层级夹紧逻辑取顶层并覆盖用户持久化值

**文件**: `src/components/ChatComposer.tsx`、`src/pages/Chat.tsx`

**问题**：当所选思考级别不在模型支持的级别列表中时，旧逻辑将其 clamp 到模型的顶层级别，而不是最近的相对级别；更严重的是，父组件将 clamp 结果当作用户显式选择，在线程已存储的级别异步到达之前就占用了“持久化 effort 槽”，随后又把该值写回数据库。结果是保存为 `max` 的线程重开后被降级为 `high` 并覆盖了数据库中的真实值。

> 注：该部分 diff 在提供的资料中被截断，ChatComposer.tsx 与 Chat.tsx 的具体行级变更未完整展示。以下代码为基于提交说明的逻辑示意。

```typescript
// 问题代码（逻辑示意）
// 1. 作曲者列出通用等级 Low/Medium/High/X High，Max 不可达
// 2. 默认 medium 被 clamp 到模型顶层级别
const clamped = modelReasoningLevels.includes(effort)
    ? effort
    : modelReasoningLevels[modelReasoningLevels.length - 1];
// 3. 父组件将 clamped 当作用户选择写入持久化槽，覆盖线程真实存储值
```

**修复**：将 clamp 行为改为“取不低于选中值的最近支持级别”（DeepSeek 上 medium → high），并将该 clamp 标记为自动修正，避免声称是用户的选择，从而不再在异步到达的存储级别之前抢占持久化槽。

```typescript
// 修复代码（逻辑示意）
// 1. DeepSeek 模型公告 reasoningLevels ['low','high','max']
// 2. clamp 到最近的不低于选中值的级别：medium → high
// 3. clamp 结果标记为 automatic，不写入用户持久化槽
const clamped = clampToNearestAtOrAbove(effort, modelReasoningLevels, { automatic: true });
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `ee0235eb` | fix(project): apply the project card's default model and thinking effort to new threads |
| `d1ae367f` | fix(deepseek): wire the thinking level to the API and offer Low/High/Max in the composer |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **配置不生效** | 高 | 项目卡片“优先使用”默认模型/思考级别在侧边栏“+”、预设默认项目等入口未应用 |
| **显示与实际不一致** | 中 | 首页首轮以项目级别运行，但重开线程显示列默认 `medium` |
| **用户选择被忽略** | 高 | DeepSeek 用户选择 `Off` / `Low` / `Max` 均无效，始终运行在默认 `high` |
| **功能不可用** | 中 | DeepSeek 支持的 `Max` 级别在作曲者菜单中不可达 |
| **用户设置被覆盖** | 高 | 自动 clamp 结果覆盖线程持久化的思考级别（`max` 线程重开变为 `high`） |
| **数据一致性** | 中 | 作曲者显示的级别与数据库持久化值不一致，影响后续会话默认行为 |

## 经验教训

### 1. 所有线程创建入口必须收敛到同一个服务端播种路径

项目默认配置本应是服务端创建线程时统一处理。旧实现将默认值应用逻辑分散在首页作曲者的回调中，导致侧边栏、预设默认项目等入口各自为政。正确的做法是：客户端只负责传递 `workspaceId`，服务端在创建线程时统一查询并应用项目运行配置。

**行动项**: 审计所有线程创建入口，确认均携带 `workspaceId` 且服务端统一应用项目默认值；禁止客户端在创建成功后“二次修正”工作区/默认配置。

### 2. 供应商差异化必须在所有传输层完整实现

`isOpenAIProvider` 这类门控判断容易在新供应商加入时形成隐性排除。DeepSeek 提供了与 OpenAI 不同的 reasoning effort 能力，但两条传输路径（Chat Completions 与 Responses）都没有读取 DeepSeek 专用配置。供应商差异应当通过统一的 provider options 构造函数分发到所有传输层，并配以单元测试覆盖。

**行动项**: 为每个新增供应商建立“能力矩阵 + 传输映射 + 测试”三件套；禁止仅依赖 `isOpenAIProvider` 等排他判断分发推理级别。

### 3. 自动修正值不得覆盖用户显式持久化状态

clamp 本应是显示层的自动修正，但旧实现将其当作用户显式选择，抢占了异步恢复的持久化槽，最终覆盖数据库中用户保存的 `max` 值。自动派生的状态必须显式标记为 `automatic`，且不得写回用户持久化字段。异步恢复用户状态时，应当以持久化值为最高优先级。

**行动项**: 引入“值来源”标记（`user` / `automatic` / `persisted`），并建立状态优先级规则；编写测试覆盖“重开线程不应覆盖数据库值”的场景。

## 预防措施

### 短期

- [ ] 增加侧边栏“+”、首页作曲者、预设默认项目三个入口的集成测试，验证项目默认模型/思考级别被正确应用
- [ ] 增加 DeepSeek reasoning effort 的传输层测试，覆盖 Chat Completions 与 Responses 两种格式
- [ ] 增加重开 `max` 线程的回归测试，确保数据库值不被 clamp 逻辑覆盖

### 长期

- [ ] 将项目默认配置的播种逻辑收敛到服务端单一函数（如 `applyProjectRunDefaults()`），并在所有线程创建路径复用
- [ ] 重构供应商推理级别映射为统一配置驱动模型，避免后续新增供应商重复踩坑
- [ ] 在作曲家层引入状态来源标记，区分用户选择、持久化值与自动 clamp 结果，防止异步竞态覆盖用户数据
- [ ] 增加 E2E 测试覆盖跨项目线程创建时的模型与思考级别展示一致性

## 相关文档

- `electron/projectCard.ts` - 新增 `getProjectRunDefaults()`，读取项目卡片“优先使用”运行默认配置
- `electron/server.ts` - 线程创建与生成路径应用项目默认值；DeepSeek `reasoningLevels` 公告与 `providerOptions.deepseek` 填充
- `src/components/ProjectSidebar.tsx` - 侧边栏线程创建直接携带 `workspaceId`
- `src/lib/newChatThreads.ts` - `createThread()` 增加 `workspaceId` 参数
- `src/pages/Main.tsx` - 首页工作区默认配置迁移至 `useEffect`；线程创建持久化 `reasoningEffort`
- `src/services/chatApiClient.ts` - `createThread()` API 客户端传递 `workspaceId`
- `electron/deepseek-language-model.ts` - DeepSeek 推理努力映射 `mapDeepSeekReasoningEffort()` 与两种传输格式的 `buildDeepSeekProviderOptions()`
- `electron/deepseek-language-model.test.ts` - 新增 17 个单元测试覆盖映射与两种 wire format
- `src/components/ChatComposer.tsx` - 作曲者推理等级菜单与 clamp 逻辑修复
- `src/pages/Chat.tsx` - 聊天页 clamp 结果不再覆盖用户持久化思考级别