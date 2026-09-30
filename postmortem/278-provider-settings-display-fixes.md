# Postmortem: 提供程序设置页显示与选项名称修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-278 |
| **严重级别** | P2 - 中等 (用户可感知的显示与可用性缺陷，无数据丢失、无安全风险) |
| **影响范围** | 使用设置页配置网关/自定义提供程序的用户；查看模型选项思考档位的用户；web/iOS shim 环境下打开 About 页的用户；使用 `alma version` 的 CLI 用户 |
| **发生时间** | 2026-09-30 11:16 ~ 2026-09-30 16:19 (+0800) |
| **持续时间** | 约 5 小时 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故由两个相互独立的显示与可用性问题群组成，均围绕“提供程序设置页显示与选项名称”展开。

第一组问题集中在 Settings → Providers（提供程序设置）。通过网关接入的提供程序记录——例如在网关 base URL 上声明类型为 `openai` 的记录，或某个内置类型的第二条记录——实际上存在并能正常提供模型服务，却没有在设置页中渲染为任何一行。由于该记录不可见，用户无法触达“Fetch models”按钮，而该按钮的后端逻辑本已能正确读取网关的推理档位与限额。同时，`PUT /api/providers/:id/models` 端点会将 `availableModels` 中缺少 `id` 的条目写入为空白行，进一步污染设置页数据展示。此外，About 页在 web/iOS shim 无 updater snapshot 时崩溃，`alma version` 在 alma-server 部署布局下无法读取版本号。

第二组问题集中在 Model Options 中的思考档位（thinking-level）选项。思考档位 chips 被翻译成本地化名称（如“低/中/高”），掩盖了它们本身就是需要发往 API 的字面枚举值（`low/medium/high/xhigh/max`），用户在配置时无法识别真实的 wire value。同时，当用户取消勾选某个档位时，界面完全没有说明该未勾选档位在后端会被映射发送为哪个档位。更严重的是，档位吸附（snapping）规则在 Electron 后端和前端设置页各维护了一份，存在前后端不一致的潜在风险。

上述问题均属于配置管理和展示层缺陷，不涉及消息数据、对话内容或权限处理，因此定为 P2。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-30 11:16 | 修复思考档位选项显示：chips 展示 API 原始名称，并补充未勾选档位映射去向；抽取共享吸附规则 | `e7ca01ed` |
| 2026-09-30 16:19 | 修复网关提供程序在设置页不可见；关于 About 页空值崩溃；`alma version` 支持 VERSION 文件回退 | `ef596adf` |

## 根因分析

### 核心问题 1：提供程序分类逻辑遗漏了网关型与重复内置记录

提供程序设置页的数据来源构建逻辑，只考虑了“内置卡片能认领的记录”。对于以下两类合法却无法被任何内置卡片认领的记录，设置页不展示任何行：

1. **网关型记录**：记录类型为 `openai` 等内置类型，但 base URL 指向网关地址，不属于内置 `openai` 卡片；
2. **重复内置类型记录**：同一内置类型（如 `openai`）的第二条记录，用于不同的网关入口或自定义配置。

这些记录仍然存在且能正常提供模型服务，后端也能读取其 reasoning levels 与 limits，但由于 UI 层没有行，用户无法进入该提供程序触发“Fetch models”。形成“后端能干活、前端无入口”的断裂。

**文件**: `electron/server.ts`, `src/components/settings/NewProvidersSettings.tsx`

**修复**：将无内置卡片认领的提供程序记录与自定义提供程序一起列出，使用户可以触达这些记录及其能力配置。

### 核心问题 2：`availableModels` 写入了无 id 的空白条目

`PUT /api/providers/:id/models` 端点接收到 `availableModels` 数组后直接持久化，没有过滤其中缺少 `id` 的条目。这些无 id 对象最终被渲染为空白行。

**文件**: `electron/server.ts`

**修复**：在写入前丢弃 `availableModels` 中缺少 `id` 的条目，避免空白行被存储与展示。

### 核心问题 3：About 页访问 undefined 的 `checkedAt`

web/iOS shim 返回的 updater 对象可能没有 snapshot 属性，About 页代码直接读取 `snapshot.checkedAt`。在无 snapshot 的环境中触发 `TypeError: Cannot read properties of undefined (reading 'checkedAt')`，导致 About 页整个崩溃。

**文件**: `src/components/settings/AboutSettings.tsx`

**修复**：在渲染前对 updater snapshot 做空值判断，只有在 snapshot 存在时才读取 `checkedAt`。

### 核心问题 4：`alma version` 只适配源码 checkout 布局

**文件**: `bin/alma`

CLI 使用 `import.meta.url` 推导自身路径，然后读取上层 `package.json` 获取版本号。这个假设在源码 checkout 中成立，但在 alma-server 部署布局（CLI 位于 `<root>/resources/cli/alma`）中不成立：其上层没有 `package.json`，版本读取失败时统一退化为 `Alma (version unknown)`。

```javascript
// 问题代码
const fs = await import('fs');
const { fileURLToPath } = await import('url');
const dir = path.dirname(fileURLToPath(import.meta.url));
const pkgPath = path.resolve(dir, '..', 'package.json');
try {
    const pkg = JSON.parse(fs.readFileSync(pkgPath, 'utf-8'));
    console.log(`Alma v${pkg.version}`);
} catch {
    console.log('Alma (version unknown)');
}
```

**修复**：先尝试源码布局下的 `package.json`；如果失败，再尝试 alma-server 布局下的 `<root>/VERSION` 文件。两处都失败才退回 unknown。

```javascript
// 修复代码
try {
    const pkg = JSON.parse(fs.readFileSync(path.resolve(dir, '..', 'package.json'), 'utf-8'));
    console.log(`Alma v${pkg.version}`);
    return;
} catch {
    // Not a source checkout — try the alma-server layout next.
}
try {
    // alma-server: <root>/resources/cli/alma, with <root>/VERSION.
    const version = fs.readFileSync(path.resolve(dir, '..', '..', 'VERSION'), 'utf-8').trim();
    if (version) {
        console.log(`Alma v${version}`);
        return;
    }
} catch {
    // No VERSION file either — fall through to unknown.
}
console.log('Alma (version unknown)');
```

### 核心问题 5：思考档位名称被本地化，掩盖了 API 原始值

**文件**: `src/components/settings/NewProvidersSettings.tsx`, `src/locales/{en,ja,zh}.json`

思考档位 chips 使用 `i18n.t()` 翻译渲染，在中文/日文界面显示为“低/中/高/超高/最大”等本地化文案。但这些档位本质上是 API 的字面枚举值：`low`、`medium`、`high`、`xhigh`、`max`。本地化后，用户在模型选项中看到的是“中”，而不容易意识到实际发送给端点的是 `medium`，在排查 API 错误、阅读第三方文档或调试请求时会产生认知偏差。

```tsx
// 问题代码
{i18n.t(`settings.providersUi.reasoningLevel.${level}`)}
```

```json
// zh.json 问题代码：本地化档位名
"reasoningLevel": {
    "low": "低",
    "medium": "中",
    "high": "高",
    "xhigh": "超高",
    "max": "最大"
}
```

**修复**：在所有 locale 下固定展示 API 原始名称，并删除相应的本地化档位名对象。文案说明也相应调整，删除“其他档位会按最接近的一档发送”的笼统描述，改为由映射表具体展示。

```tsx
// 修复代码
{REASONING_LEVEL_LABELS[level]}
```

```typescript
const REASONING_LEVEL_LABELS: Record<string, string> = {
    low: 'Low',
    medium: 'Medium',
    high: 'High',
    xhigh: 'XHigh',
    max: 'Max',
};
```

### 核心问题 6：未勾选档位的映射去向完全不可见

**文件**: `src/components/settings/NewProvidersSettings.tsx`

当用户在配置中取消勾选某个档位时，旧界面只给出抽象的 hint：未列出的档位会按“最接近”的档位发送。至于具体 `low` 未勾选时实际会发送为 `medium` 还是别的，用户无从得知。这使“勾选档位”成为一个神秘操作，尤其当用户关闭一个常用档位时，实际发送行为可能与预期不符。

**修复**：新增一个小型映射表，逐条列出每个未勾选档位会被发送成的实际档位。映射表使用与后端完全一致的 `snapReasoningLevel`，因此展示永远与 wire value 一致。

```tsx
// 修复代码：展示未勾选档位映射去向
{editingReasoningLevels.length < CONFIGURABLE_REASONING_LEVELS.length && (
    <div className="space-y-1 pt-0.5">
        <p className="text-xs text-muted-foreground/80">{i18n.t('settings.providersUi.reasoningLevelsMapping')}</p>
        <div className="divide-y divide-border/50 rounded-md border border-border/60">
            {CONFIGURABLE_REASONING_LEVELS.filter(level => !editingReasoningLevels.includes(level)).map(level => (
                <div key={level} className="flex items-center gap-2 px-2.5 py-1 text-xs">
                    <span className="w-14 text-left text-muted-foreground">{REASONING_LEVEL_LABELS[level]}</span>
                    <ArrowRight className="size-3 text-muted-foreground/60" />
                    <span className="text-foreground">
                        {REASONING_LEVEL_LABELS[snapReasoningLevel(level, editingReasoningLevels)]}
                    </span>
                </div>
            ))}
        </div>
    </div>
)}
```

### 核心问题 7：档位吸附规则在前端与后端重复实现

**文件**: `electron/effective-reasoning-effort.ts`, `src/lib/reasoningLevelSnap.ts`

后端在决定实际发送哪个档位时，维护了一份 `ORDER` 常量与吸附算法；前端设置页需要通过映射表展示未勾选档位的去向时，也需要同样的算法。如果继续各自实现，一旦算法调整（例如序列表排序、平局规则修改），前端的展示和后端实际发送就会分裂。

```typescript
// electron/effective-reasoning-effort.ts 问题代码：后端私有的档位吸附逻辑
import type { ReasoningEffort } from './database-schema';

const ORDER = ['low', 'medium', 'high', 'xhigh', 'max', 'ultra'];

export function resolveReasoningEffort(input: {
    supportsReasoning: boolean;
    // ...
}): ReasoningEffort {
    if (!input.supportsReasoning) return 'off';
    const effort = (input.requested ?? input.threadEffort ?? input.projectDefault ?? 'medium') as ReasoningEffort;
    const levels = (input.levels ?? []).filter(l => ORDER.includes(l));
    if (effort === 'off' || levels.length === 0 || levels.includes(effort)) return effort;
    const want = ORDER.indexOf(effort);
    if (want < 0) return effort;
    let best = levels[0];
    for (const l of levels) {
        const d = Math.abs(ORDER.indexOf(l) - want);
        const bd = Math.abs(ORDER.indexOf(best) - want);
        if (d < bd || (d === bd && ORDER.indexOf(l) > ORDER.indexOf(best))) best = l;
    }
    return best as ReasoningEffort;
}
```

**修复**：将档位序列表与吸附算法抽取到共享模块 `src/lib/reasoningLevelSnap.ts`。后端和前端 UI 都引用同一份规则，从结构上杜绝前后端行为不一致的可能。

```typescript
// electron/effective-reasoning-effort.ts 修复代码
import { snapReasoningLevel } from '../src/lib/reasoningLevelSnap';

export function resolveReasoningEffort(input: {
    supportsReasoning: boolean;
    // ...
}): ReasoningEffort {
    if (!input.supportsReasoning) return 'off';
    const effort = (input.requested ?? input.threadEffort ?? input.projectDefault ?? 'medium') as ReasoningEffort;
    if (effort === 'off' || !input.levels?.length) return effort;
    return snapReasoningLevel(effort, input.levels) as ReasoningEffort;
}
```

```typescript
// src/lib/reasoningLevelSnap.ts 修复代码：前后端共享的吸附规则
export const REASONING_LEVEL_ORDER = ['low', 'medium', 'high', 'xhigh', 'max', 'ultra'];

export function snapReasoningLevel(requested: string, levels: string[]): string {
    const listed = levels.filter(l => REASONING_LEVEL_ORDER.includes(l));
    const want = REASONING_LEVEL_ORDER.indexOf(requested);
    if (listed.length === 0 || listed.includes(requested) || want < 0) return requested;
    let best = listed[0];
    for (const l of listed) {
        const d = Math.abs(REASONING_LEVEL_ORDER.indexOf(l) - want);
        const bd = Math.abs(REASONING_LEVEL_ORDER.indexOf(best) - want);
        if (d < bd || (d === bd && REASONING_LEVEL_ORDER.indexOf(l) > REASONING_LEVEL_ORDER.indexOf(best))) best = l;
    }
    return best;
}
```

## 复现步骤

**提供程序设置页缺失网关/重复内置记录**

1. 打开 Settings → Providers；
2. 添加一个网关型提供程序（类型为 `openai`，base URL 指向网关地址），或添加某个内置类型的第二条记录；
3. 观察：该提供程序虽然可提供模型服务，却不出现在设置页的任何行中，无法触发 “Fetch models”；
4. 若该模型的 `availableModels` 存在无 `id` 条目，设置页会出现空白行。

**About 页崩溃**

1. 在 web/iOS sh