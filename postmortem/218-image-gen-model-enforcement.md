# Postmortem: 图像生成模型配置强制执行

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-218 |
| **严重级别** | P1 - 高 (用户配置被静默忽略，实际生效模型与设置不一致) |
| **影响范围** | 所有在 Settings → Image Generation 中配置了非默认图像生成模型，并通过 Agent / `alma image generate` / `alma image edit` 生成图像的用户；使用插件图像模型或未启用 Google provider 的用户受影响更大 |
| **发生时间** | 2026-09-10 17:32 ~ 2026-09-10 19:24 |
| **持续时间** | 约 1 小时 52 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

用户在人机交互中明确设置了图像生成模型，例如：

```
Settings → Image Generation → openrouter:microsoft/mai-image-2.6
```

但 Agent 在执行图像生成任务时，仍然主动传入了一个与之冲突的 `--model`，例如：

```bash
alma image generate --model 'openrouter:google/gemini-3.1-flash-image' "a cat"
```

这导致用户配置的模型被静默覆盖，实际生成图像使用了用户没有选择的模型。问题的本质不是 CLI 读取配置失败：当 `--model` 缺省时，CLI 本应正确读取 `imageGen.model`。真正的根因在于，围绕 CLI 的多个组件——技能文档、模型列表输出、CLI 参数优先级和回退逻辑——共同向 Agent 传递了错误信号：

1. **技能文档把 `--model` 写成推荐用法**，Agent 被诱导认为“显式传入模型总比默认行为更好”。
2. **`alma image models` 的 `*` 标记指向了自动选择结果，而不是用户实际配置的默认模型**，且提示语还在鼓励“force a model”。
3. **显式 `--model` 无条件覆盖配置的默认模型**，且覆盖行为是静默的，用户无法从工具卡片中察觉。
4. **插件图像模型在 provider 设置中被禁用后仍出现在选模型列表**。
5. **Auto / recommended 逻辑过时且严重偏向 Gemini**：没有 Google provider 时可能直接失败，配置不可用时也可能静默回退到自动选择。

其中第 1、2、3 点共同导致了本事故的核心表现：**用户设置的有效性完全依赖 Agent 是否能“自觉”不传 `--model`，而不是由代码强制执行**。第一个修复提交 `e4379b44` 通过改写文档、修正列表输出和增加 stderr 警告解决了“信任/提示”层面的问题；第二个修复提交 `8dd2bea9` 则加入了真正的代码级约束：当 Agent 传入的 `--model` 与用户配置冲突时，CLI 会读取当前线程中用户最近一条消息，判断用户是否真的点名要求某个模型；如果没有，则直接丢弃该 `--model`，强制执行已配置模型。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-10 17:32 | 修复技能文档、`alma image models` 输出、显式 `--model` 告警、插件模型过滤与 auto 回退 | `e4379b44` |
| 2026-09-10 19:24 | 加入真正的强制逻辑：当 `--model` 与配置冲突且用户消息未点名模型时，丢弃 `--model` 并使用配置模型；同时明确静默回退 | `8dd2bea9` |

## 根因分析

### 问题 1: 技能文档将 `--model` 呈现为可自由覆盖配置的选项

**文件**: `electron/skills/bundled/image-gen/SKILL.md`

**问题**：SKILL.md 是 Agent 执行图像生成任务时的直接依据。旧版文档描述命令会“auto-selects the best available **Gemini** image model, but you can override it”，并把 `--model` 作为并列示例展示。这种表述让 Agent 形成了“显式传入模型更可靠”的策略，从而主动传入 `--model`。这是 `alma-releases#65` 中用户配置被覆盖的直接诱导因素。

**修复**：`e4379b44` 重写了 SKILL.md，明确配置模型是权威默认值；`--model` 仅在用户明确点名某个模型、或要求比较多个模型时才应传入。文档还明确列出了不应作为传参依据的坏理由，例如“list showed a better one”“the first entry is Google”。`8dd2bea9` 进一步在文档中说明：如果 Agent 自愿传入 `--model`，CLI 会直接丢弃，而不是服从。

```markdown
// 旧表述（概念摘录，来自 commit message 与 diff 上下文）
// "auto-selects the best available **Gemini** image model,
//  but you can override it"
// 同时将 --model 作为并列示例展示，诱导 Agent 认为显式传入更好

// 新表述（e4379b44 重写，8dd2bea9 补充）
// The configured model is authoritative.
// --model belongs only to a request that names a model (or asks to compare several).
// Bad reasons — "the list showed a better one", "the first entry is Google" — are non-reasons.
```

### 问题 2: `alma image models` 的 `*` 标记指向错误的默认模型

**文件**: `bin/alma`

**问题**：模型列表命令 `alma image models` 中，`*` 被用来标记 `result.best`，即自动选择结果。即使用户已在设置中配置了 `imageGen.model`，该列表仍然突出显示自动选择项，而不是用户实际生效的配置默认值。同时，结束提示语是“use `alma image generate --model <model-id> "prompt"` to force a model”，再次鼓励 Agent 主动传 `--model`。

```javascript
// 问题代码（e4379b44 之前）
for (const model of models) {
    const mark = model.value === result.best ? '*' : ' ';
    console.log(`${mark} ${model.label || model.value}`);
    if (model.label && model.label !== model.value) console.log(`    ${model.value}`);
}
console.error('\nTip: use `alma image generate --model <model-id> "prompt"` to force a model');
```

**修复**：先读取 `/api/settings` 中的 `imageGen.model`，将其作为 `effectiveDefault`；`*` 现在标记的是“省略 `--model` 时真正会运行的模型”。提示语也改为相反方向：不要传 `--model`，除非用户点名了模型或要求比较多个模型。

```javascript
// 修复代码（e4379b44）
let configuredDefault = '';
try {
    const settings = await api('GET', '/api/settings');
    configuredDefault = ((settings && settings.imageGen && settings.imageGen.model) || '').replace(/^models\//, '');
} catch {
    /* settings unavailable — fall back to showing the auto pick */
}
const effectiveDefault = configuredDefault || result.best || '';
console.log('Available image generation models:');
for (const model of models) {
    const mark = model.value === effectiveDefault ? '*' : ' ';
    console.log(`${mark} ${model.label || model.value}`);
    if (model.label && model.label !== model.value) console.log(`    ${model.value}`);
}
if (effectiveDefault) {
    const origin = configuredDefault ? "the user's configured default" : 'auto-selected — no default configured';
    console.log(`\n* ${effectiveDefault} — used when you omit --model (${origin})`);
}
console.error('\nDo NOT pass --model unless the user named a model or asked to compare several: omitting it uses the default above.');
```

### 问题 3: 显式 `--model` 与配置冲突时，CLI 没有强制执行配置

**文件**: `bin/alma`

**问题**：这是本事故最核心的代码缺陷。在 `e4379b44` 之前，CLI 只有在用户没有显式传 `--model` 时才会采用 `imageGen.model`。一旦 Agent 或用户传入 `--model`，该参数就会无条件胜出，并且覆盖完全是静默的。提交 `e4379b44` 第一次修复时增加了 stderr 警告，使覆盖在工具卡片中可见，但这仍然只是“建议”，Agent 仍然可以传 `--model`，用户配置仍然会被覆盖。

```javascript
// 问题代码（e4379b44 之前）
if (!modelOverride) {
    const configured = ((settings && settings.imageGen && settings.imageGen.model) || '').replace(/^models\//, '');
    if (configured) {
        modelOverride = configured;
        modelFromConfig = true;
    }
}
// 显式 --model 永远直接覆盖配置，无任何提示
```

**修复（第一提交，仅警告）**：

```javascript
// e4379b44 增加可见性，但仍未强制执行
if (!modelFromConfig && modelOverride && configuredModel && modelOverride !== configuredModel) {
    console.error(`⚠️ --model ${modelOverride} overrides the configured image model (${configuredModel}).`);
    console.error('   Only pass --model when the user named a model; otherwise omit it and the configured default is used.');
}
```

**修复（第二提交，真正强制执行）**：

`8dd2bea9` 引入了关键约束。由于 skill 运行本质上是 Bash 调用，能够证明用户要求使用特定模型的证据只存在于对话中，而不是 `argv` 中。CLI 通过已经注入 tool Bash 的 `ALMA_THREAD_ID` 读取当前线程中用户最后一次消息，判断用户是否真的点名了某个模型，或者表达了讨论/比较模型的意图。如果用户消息没有提到模型，Agent 主动传入的 `--model` 会被丢弃，改为使用配置模型。

```javascript
// 8dd2bea9 加入的强制执行逻辑
const MODEL_TOKEN_STOPWORDS = new Set([
    'image', 'images', 'img', 'model', 'models', 'preview',
    'latest', 'stable', 'beta', 'exp', 'gen', 'generate',
    'generation', 'free', 'plugin', 'auto',
]);

const MODEL_INTENT_PATTERNS = [/\bmodels?\b/, /模型/, /\bcompare\b/, /对比/, /比较/];

function modelMatchTokens(modelId) {
    return modelId
        .toLowerCase()
        .split(/[^a-z0-9.]+/)
        .filter(token => token.length >= 3 && !MODEL_TOKEN_STOPWORDS.has(token) && !/^[0-9.]+$/.test(token));
}

function textNamesModel(text, modelId) {
    const haystack = (text || '').toLowerCase();
    if (!haystack) return false;
    if (MODEL_INTENT_PATTERNS.some(re => re.test(haystack))) return true;
    const tokens = modelMatchTokens(modelId);
    const modelPart = modelId.includes(':') ? modelId.slice(modelId.indexOf(':') + 1) : modelId;
    const modelTokens = modelMatchTokens(modelPart);
    const candidates = modelTokens.length > 0 ? modelTokens : tokens;
    return candidates.some(token => haystack.includes(token));
}

async function latestUserMessageText() {
    const threadId = process.env.ALMA_THREAD_ID;
    if (!threadId) return null;
    try {
        const resp = await fetch(`${BASE_URL}/api/threads/${encodeURIComponent(threadId)}/messages?limit=10`);
        if (!resp.ok) return null;
        const rows = await resp.json();
        if (!Array.isArray(rows)) return null;
        for (let i = rows.length - 1; i >= 0; i--) {
            const row = rows[i];
            let msg = row;
            try {
                msg = typeof row.message === 'string' ? JSON.parse(row.message) : row.message || row;
            } catch {
                msg = row;
            }
            const role = (msg && msg.role) || row.role;
            if (role !== 'user') continue;
            let text = '';
            if (msg && Array.isArray(msg.parts)) {
                text = msg.parts
                    .filter(part => part && part.type === 'text' && typeof part.text === 'string')
                    .map(part => part.text)
                    .join(' ');
            } else if (msg && typeof msg.content === 'string') {
                text = msg.content;
            }
            if (text.trim()) return text;
        }
        return null;
    } catch {
        return null;
    }
}
```

实际执行点：

```javascript
if (!modelFromConfig && modelOverride && configuredModel && modelOverride !== configuredModel) {
    const userText = await latestUserMessageText();
    if (userText !== null && !textNamesModel(userText, modelOverride)) {
        console.error(`⚠️ Ignoring --model ${modelOverride}: this request never named a model, so the configured image model is used.`);
        console.error(
            `   Using ${configuredModel} (Settings → Image Generation). Pass --model only when the user names a model or asks to compare several.`
        );
        modelOverride = configuredModel;
        modelFromConfig = true;
    } else {
        console.error(`⚠️ --model ${modelOverride} overrides the configured image model (${configuredModel}).`);
        console.error('   Only pass --model when the user named a model; otherwise omit it and the configured default is used.');
    }
}
```

该逻辑设计为 **fail open**：如果没有 `ALMA_THREAD_ID`、读不到线程、或没有用户消息，则保留旧的警告行为，并继续尊重 `--model`。这样不会对人工在 CLI 中直接运行的场景进行错误推断。

### 问题 4: 已禁用的插件图像模型仍然显示在模型选择器中

**文件**: `electron/server.ts`

**问题**：`getImageModels` 的插件 provider 部分原先仅检查 `info.isAuthenticated`，然后列出插件暴露的所有 `imageOutput` 模型。这导致用户在 provider 设置中禁用某些插件模型后，这些模型仍出现在 Image Generation 的模型选择器中。这与 `/api/models` 的授权过滤逻辑不一致，也造成用户可能选择已经禁用的模型。

```typescript
// 问题代码（e4379b44 之前）
const pluginProviders = await providerRegistry.getAllProvidersInfo();
for (const info of pluginProviders) {
    if (!info.isAuthenticated) continue;
    try {
        const pluginModels = await providerRegistry.getModels(info.id);
        for (const m of pluginModels) {
            // 所有 imageOutput 模型都会被展示
```

**修复**：与 `getPluginProviderEnabledModels` 取交集，并补齐 `authType !== 'none'` 的检查，使插件模型过滤逻辑与 `/api/models` 的授权门槛保持一致。

```typescript
// 修复代码（e4379b44）
const pluginProviders = await providerRegistry.getAllProvidersInfo();
for (const info of pluginProviders) {
    if (!info.isAuthenticated && info.authType !== 'none') continue;
    const enabledPluginModels = new Set(this.getPluginProviderEnabledModels(info.id));
    if (enabledPluginModels.size === 0) continue;
    try {
        const pluginModels = await providerRegistry.getModels(info.id);
        for (const m of pluginModels) {
            // 后续只展示 enabledPluginModels 中允许的模型
```

### 问题 5: Auto / recommended 逻辑是“Gemini-or-bust”

**文件**: `bin/alma`

**问题**：当用户没有配置模型、且 CLI 未收到 `--model` 时，旧的 auto 路径几乎完全围绕 Google Gemini 设计。对于没有启用 Google provider 的用户，auto 无法工作，甚至可能直接硬失败。设置界面中“Auto (recommended)”和“picks the best available”的文案也断言了一个已经不再成立的“vendor-specific best”。

**修复**：`e4379b44` 将 auto 路径重新接到 `/api/image/models` 返回的模型列表上，使用同一份 settings picker 展示的列表。当 `result.best` 不可用时，回退到列表中的第一个可用模型。`pickBestImageModel` 也改为返回第一个可用模型，而不是某个硬编码的 vendor 偏好。

```javascript
// 修复代码（e4379b44 新增）
if (!modelOverride) {
    try {
        const listed = await api('GET', '/api/image/models');
        const listedModels = Array.isArray(listed && listed.models) ? listed.models : [];
        const auto = ((listed && listed.best) || (listedModels[0] && listedModels[0].value) || '').replace(/^models\//, '');
        if (auto) {
            modelOverride = auto;
            modelFromConfig = true; // soft: an unusable auto pick falls back to the Gemini path
            modelFromAutoList = true;
        }
    } catch {
        /* list unavailable — fall through to the Gemini auto path below */
    }
}
```

### 问题 6: 配置模型不可用时的静默回退

**文件**: `bin/alma`

**问题**：当配置的插件模型格式错误、或配置的 provider 已不存在/被禁用时，旧代码会静默将 `modelOverride` 清空并回退到自动 Google 路径。用户不知道自己的配置没有生效，也不知道发生了回退。这本质上与“静默覆盖用户配置”是同一类问题。

```javascript
// 问题代码（8dd2bea9 之前）
} else if (modelFromConfig) {
    modelOverride = ''; // malformed configured value — fall back to auto Google
}
// ...
} else if (modelFromConfig) {
    modelOverride = ''; // configured provider gone — fall back to auto Google
}
```

**修复**：在发生回退时，输出明确的 stderr 警告，指出哪个模型没有存活、为什么回退，以及回退到了自动选择。

```javascript
// 修复代码（8dd2bea9）
} else if (modelFromConfig) {
    console.error(
        `⚠️ Configured image model ${modelOverride} is malformed (expected plugin:<pluginId>:<providerId>:<modelId>) — falling back to an automatic pick.`
    );
    modelOverride = '';
}
// ...
} else if (modelFromConfig) {
    console.error(
        `⚠️ ${modelFromAutoList ? 'Auto-selected' : 'Configured'} image model ${modelOverride} is unavailable (provider "${ovProviderId}" is missing or disabled) — falling back to an automatic pick.`
    );
    modelOverride = '';
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `e4379b44` | fix(image-gen): stop the skill talking the agent out of the user's model — 重写 SKILL.md，修正 `alma image models` 的 `*` 标记和提示语，增加显式 `--model` 冲突告警，修复插件模型过滤和 auto 回退 |
| `8dd2bea9` | fix(image-gen): enforce the configured image model, don't just ask nicely — 读取 `ALMA_THREAD_ID` 对应的用户最近消息，判断 `--model` 是否由用户真实点名；若未点名则在冲突时丢弃 `--model` 并强制执行配置模型；同时让静默回退可见 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **用户配置被静默忽略** | 高 | 用户在 Settings 中配置的图像模型被 Agent 主动传入的 `--model` 覆盖，实际生成模型与用户预期不一致 |
| **模型选择误导** | 中 | `alma image models` 的 `*` 标记指向自动选择而非用户配置默认值，误导 Agent 和用户 |
| **无 Google provider 时 Auto 不可用** | 高 | 未配置默认模型或配置不可用时，Auto 只能走 Gemini 路径；没有 Google provider 的用户可能遇到硬失败 |
| **已禁用插件模型仍显示** | 中 | 用户在 provider 设置中禁用插件图像模型后，该模型仍出现在 Image Generation 选择器中 |
| **回退不可见** | 中 | 配置模型格式错误或 provider 消失时，系统静默回退到自动选择，用户无法察觉 |
| **Agent 行为诱导** | 中 | SKILL.md 和命令输出共同诱导 Agent 认为传入 `--model` 是更可靠的策略 |

## 经验教训

### 1. 用户配置的执行不能依赖自然语言建议，必须在代码层强制执行

文档和警告只能影响 Agent 的概率性行为，不能保证用户配置一定生效。本次事故的最终修复不是“把 SKILL.md 写得更强硬”，而是在 CLI 中增加了实际丢弃 `--model` 的分支。任何面向 Agent 的接口，如果存在“用户配置 vs Agent 参数”的优先级问题，都必须有明确的代码级裁决规则。

**行动项**: 审查所有 CLI / skill 路径，找出“用户配置只能靠 Agent 自觉遵守”的类似场景，并制定强制性规则。

### 2. 工具的输出契约必须反映真实执行语义

`alma image models` 中的 `*` 标记和 tip 提示，是 Agent 生成工具调用计划的重要依据。如果 `*` 表示自动选择，而实际执行时优先使用用户配置，那么输出契约就是错误的。工具输出应始终准确描述“如果不传某参数，实际会发生什么”。

**行动项**: 对所有列表命令、帮助文本和执行摘要进行契约测试，验证提示信息与实际执行优先级一致。

### 3. 静默覆盖或静默回退属于缺陷，必须显式可见

用户选择的模型被 `--model` 覆盖、配置模型不可用时自动回退，这两个行为都曾完全静默。用户和 Agent 都无法察觉替换发生。任何自动改变用户意图的系统行为，都应写入 stderr、日志或事件流，且最好生成审计记录。

**行动项**: 建立“配置替换/回退审计日志”规范，所有自动替换必须输出明确告警。

### 4. 通过对话上下文判断用户意图时，必须设计 fail-open 保护

`8dd2bea9` 通过 `ALMA_THREAD_ID` 读取用户最近消息，判断 `--model` 是否真的来自用户请求。这种推断必须 fail-open：当没有线程上下文、读取失败、或没有用户消息时，不能贸然丢弃用户的显式参数。否则可能把合法的人工 CLI 操作误判为 Agent 的自愿覆盖。

**行动项**: 为所有基于 AI 意图推断的强制逻辑定义 fail-open/fail-closed 策略，并补齐对应测试。

## 预防措施

### 短期

- [ ] 增加 `/api/image/models` 输出中的默认模型契约测试，确保 `*` 始终标记实际生效模型
- [ ] 对 `alma image generate/edit` 增加覆盖场景测试：用户配置模型 + Agent 传入冲突 `--model` 时，配置模型必须胜出
- [ ] 审查 `SKILL.md` 中其他可能诱导 Agent 覆盖用户设置的话术
- [ ] 检查所有 CLI 命令是否存在静默覆盖或静默回退用户配置的路径

### 长期

- [ ] 建立统一策略框架：当工具通过 `ALMA_THREAD_ID` 被 Agent 调用时，启用用户意图校验；当人工直接运行 CLI 时，fail-open 不进行推断
- [ ] 在设置层和工具层之间建立一致的模型优先级模型，避免 CLI、SKILL、Server 三处各有一份规则
- [ ] 引入配置版本/快照审计，每次自动回退或替换模型都记录事件
- [ ] 增加 E2E 测试，覆盖“用户在 UI 中配置图像模型 → Agent 执行生成任务 → 实际使用该模型”的完整链路

## 相关文档

- `bin/alma` - CLI 主程序：图像模型列表、生成/编辑命令、用户消息读取、覆盖执行与回退告警
- `electron/alma-cli-image.test.ts` - CLI 图像模型行为测试，包含“用户未点名模型时丢弃 `--model`”和“用户点名模型时尊重 `--model`”的正反测试
- `electron/server.ts` - 后端 `getImageModels` 实现，插件图像模型与启用的 provider 模型交集过滤
- `electron/skills/bundled/image-gen/SKILL.md` - Agent 图像生成技能文档，定义配置模型权威性与 `--model` 使用边界
- `src/locales/en.json` - 设置界面英文文案，修正 Auto/recommended 相关表述
- `src/locales/ja.json` - 设置界面日文文案，修正 Auto/recommended 相关表述
- `src/locales/zh.json` - 设置界面中文文案，修正 Auto/recommended 相关表述