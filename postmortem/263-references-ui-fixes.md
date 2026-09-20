# Postmortem: 引用功能界面修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-263 |
| **严重级别** | P2 - 中等（界面与功能缺陷） |
| **影响范围** | 使用引用功能的用户，尤其是使用中文/日文界面、通过 `@片段:`/`@主机：` 等本地化前缀进行类型筛选的用户，以及需要删除误创建片段（snippet）的用户 |
| **发生时间** | 2026-09-20 |
| **持续时间** | 约 15 秒（两个修复提交的时间差） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故集中在「引用」（references）功能的前端体验上，主要表现为三类问题：

1. **「加入参考」Toast 布局错误**：用户在将片段加入「暂存参考」后，系统弹出的成功 Toast 中，片段内容摘要（`created.label`）与「插入」操作按钮被并排放在同一行。由于默认 Toast 布局没有为长摘要预留足够宽度，导致用户实际看到的内容摘要被挤压成很窄的一列，可读性极差。该摘要本应是 Toast 的主要内容，却被当作提示文案处理。

2. **本地化 `@` 类型前缀无法生效**：引用选择器（`ReferencePicker`）在解析用户输入的 `@` 前缀时，只支持半角英文 ID 和半角冒号，例如 `@snippet:`。当用户输入中文/日文别名（如 `@片段:`、`@主机：`、`@工具:`、`@MCP 服务:`）或使用全角冒号时，选择器无法将其识别为类型过滤前缀，导致过滤失效、输入被当作普通搜索词，或错误地提示“无效前缀”，给非英文用户带来明显困扰。

3. **片段无法删除**：用户在「暂存参考」中误触「升级为 @」后会产生大量无用片段，但引用选择器和 @ 检查器（`MentionInspector`）此前都没有删除入口，用户无法清理这些片段，导致片段列表不断堆积，影响选择效率和界面整洁度。

两个修复提交在 2026-09-20 晚间快速连续合入，分别解决了 Toast 布局和前缀解析/片段删除问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-20 20:58:21 | fix(references): localized @ kind prefixes and snippet deletion | `134931c0` |
| 2026-09-20 20:58:36 | fix(references): stack the「加入参考」toast vertically | `6f3fe370` |

## 根因分析

### 问题 1: 引用选择器前缀解析只支持英文半角形式，未使用本地化元数据

**文件**: `src/components/references/ReferencePicker.tsx`，`src/lib/references/core.ts`

**问题**：`analyze()` 函数负责把用户输入解析为「类型过滤前缀 + 查询文本」。修复前，它使用硬编码的正则 `/^([a-zA-Z_-]+):(.*)$/` 来提取冒号前的前缀。这带来两个缺陷：

- 正则只允许 `[a-zA-Z_-]` 字符，无法匹配中文/日文别名，例如 `@片段:`、`@主机：`。
- 冒号固定为半角 `:`，全角冒号 `：` 无法被解析。
- `byPrefix` 映射表只包含 `k.kind` 和 `k.prefixes`，没有包含 `k.label`（即当前界面语言下的类型标签），即使正则放宽，中文标签也无法命中。
- 随后的 `toLowerCase()` 也只处理英文大小写，无法实现真正的 case/space-insensitive 归一化。

```typescript
// 问题代码（修复前）
function analyze(raw: string, kinds: ReferenceKindInfo[]): Analysis {
    const available = kinds.filter(k => k.available);
    const byPrefix = new Map<string, ReferenceKindInfo>();
    for (const k of available) {
        byPrefix.set(k.kind, k);
        for (const p of k.prefixes) byPrefix.set(p, k);
    }
    const colon = /^([a-zA-Z_-]+):(.*)$/.exec(raw);
    if (colon) {
        const prefix = colon[1].toLowerCase();
        const hit = byPrefix.get(prefix);
        if (hit) return { kindFilter: hit.kind, query: colon[2], typeMatches: [], invalidPrefix: null };
        // ...
    }
    const typed = raw.trim().toLowerCase();
    const typeMatches = typed
        ? available.filter(k => k.kind.startsWith(typed) || k.label.toLowerCase().startsWith(typed) || k.prefixes.some(p => p.startsWith(typed)))
        : [];
    return { kindFilter: null, query: raw, typeMatches, invalidPrefix: null };
}
```

**修复**：引入 `normalizeKindAlias()` 和 `splitPickerPrefix()`，将前缀提取和归一化从正则中解耦。新的 `analyze()` 会把每个类型的 ID、当前 UI 标签、本地化标签、客户端别名以及注册表别名全部纳入匹配范围，并统一归一化，从而支持中文/日文前缀、全角冒号、大小写和空格不敏感匹配。

```typescript
// 修复代码（修复后）
function analyze(raw: string, kinds: ReferenceKindInfo[], labelOf: (kind: ReferenceKind) => string): Analysis {
    const available = kinds.filter(k => k.available);
    // 收集每种类型的所有可输入写法：ID、当前 UI 标签、本地化标签、客户端前缀、注册表别名
    const names = (k: ReferenceKindInfo) =>
        [k.kind, k.label, labelOf(k.kind), ...k.prefixes, ...(REFERENCE_KIND_META[k.kind]?.prefixes ?? [])].map(normalizeKindAlias).filter(Boolean);
    const byPrefix = new Map<string, ReferenceKindInfo>();
    for (const k of available) {
        for (const n of names(k)) if (!byPrefix.has(n)) byPrefix.set(n, k);
    }
    const colon = splitPickerPrefix(raw);
    if (colon) {
        const prefix = normalizeKindAlias(colon.prefix);
        const hit = byPrefix.get(prefix);
        if (hit) return { kindFilter: hit.kind, query: colon.rest, typeMatches: [], invalidPrefix: null };
        // 带空格的未知前缀是普通文本，而不是拼错的类型
        if (/\s/.test(colon.prefix)) return { kindFilter: null, query: raw, typeMatches: [], invalidPrefix: null };
        const matches = available.filter(k => names(k).some(x => x.startsWith(prefix) || prefix.startsWith(x)));
        return { kindFilter: null, query: '', typeMatches: matches, invalidPrefix: colon.prefix };
    }
    const typed = normalizeKindAlias(raw.trim());
    const typeMatches = typed ? available.filter(k => names(k).some(x => x.startsWith(typed))) : [];
    return { kindFilter: null, query: raw, typeMatches, invalidPrefix: null };
}
```

组件中也相应增加了 `kindLabel` 回调，使解析逻辑能拿到当前语言下的标签：

```typescript
const kindLabel = useCallback((k: ReferenceKind) => t(`references.kinds.${k}`, { defaultValue: REFERENCE_KIND_META[k].label }), [t]);
const { kindFilter, query, typeMatches, invalidPrefix } = useMemo(() => analyze(searchValue, kindList, kindLabel), [searchValue, kindList, kindLabel]);
```

### 问题 2: 片段只有创建入口，没有删除入口

**文件**: `src/components/references/ReferencePicker.tsx`，`src/components/artifacts/MentionInspector.tsx`

**问题**：片段（snippet）是用户可以通过「暂存参考」手动创建的对象，但在引用选择器列表和 @ 检查器中都没有提供删除功能。用户如果误触「升级为 @」，就只能看着无用片段一直留在列表中，无法清理。这是一个典型的前端生命周期管理缺失：后端 API 已经具备删除能力，但 UI 未暴露该能力。

修复前，`MentionInspector` 只支持重命名等操作，没有删除按钮和确认对话框：

```typescript
// 修复前：@ 检查器中仅有重命名等入口，没有删除
<button
    type="button"
    className="shrink-0 rounded p-1 text-muted-foreground transition-colors hover:bg-muted hover:text-destructive"
    aria-label={i18n.t('references.rename')}
    title={i18n.t('references.rename')}
    onClick={() => setRenameOpen(true)}
>
    <Pencil className="size-3.5" />
</button>
```

**修复**：在 `MentionInspector` 中增加删除按钮、确认对话框和 `handleDelete()` 逻辑；在 `ReferencePicker` 中增加行内删除按钮和 `deleteSnippet()` 回调。删除后会立即触发 SWR 缓存失效，确保选择器和解析缓存不再继续展示已删除片段。

MentionInspector 中的删除入口：

```typescript
// 修复后：为 snippet 类型显示删除按钮
{resolved.kind === 'snippet' ? (
    <button
        type="button"
        className="shrink-0 rounded p-1 text-muted-foreground transition-colors hover:bg-muted hover:text-destructive"
        aria-label={i18n.t('references.deleteSnippet.action')}
        title={i18n.t('references.deleteSnippet.action')}
        onClick={() => setDeleteOpen(true)}
    >
        <Trash2 className="size-3.5" />
    </button>
) : null}
```

MentionInspector 中的删除处理：

```typescript
const handleDelete = async () => {
    if (!activeUri || resolved?.kind !== 'snippet' || deleting) return;
    setDeleting(true);
    try {
        await referencesApiClient.deleteSnippet(resolved.id);
        const uri = activeUri;
        if (ephemeral?.uri === uri) setEphemeral(null);
        setTabs(prev => prev.filter(tab => tab.token.uri !== uri));
        void mutate(key => Array.isArray(key) && (key[0] === 'reference-picker' || (key[0] === 'reference-resolve' && key[1] === uri)), undefined, {
            revalidate: true,
        });
        setDeleteOpen(false);
        toast.success(i18n.t('references.deleteSnippet.deleted'), { description: resolved.title });
    } catch (e) {
        const message = e instanceof Error ? e.message : String(e);
        setError(message);
        toast.error(message);
    } finally {
        setDeleting(false);
    }
};
```

ReferencePicker 中的删除处理：

```typescript
const { mutate } = useSWRConfig();
const deleteSnippet = useCallback(
    async (cand: ReferenceCandidate) => {
        try {
            await referencesApiClient.deleteSnippet(cand.id);
            void mutate(
                key => Array.isArray(key) && (key[0] === 'reference-picker' || (key[0] === 'reference-resolve' && key[1] === cand.uri)),
                undefined,
                {
                    revalidate: true,
                }
            );
            toast.success(t('references.deleteSnippet.deleted'), { description: cand.title });
        } catch (err) {
            toast.error(err instanceof Error ? err.message : String(err));
        }
    },
    [mutate, t]
);
```

列表行也增加了删除回调传参：

```typescript
<PickerRow
    ...
    onDelete={c.kind === 'snippet' ? () => void deleteSnippet(c) : undefined}
    deleteLabel={t('references.deleteSnippet.action')}
/>
```

### 问题 3: 「加入参考」Toast 将长摘要当提示文案，布局被压缩

**文件**: `src/components/references/scratchReferences.ts`，`src/index.css`

**问题**：默认的 Sonner Toast 布局中，`description` 与 `action` 按钮处于同一行。对于「加入参考」这个场景，`description` 实际是片段摘要，通常会包含较长文本。将长摘要和按钮并排显示，会导致摘要可用宽度严重不足，文字被截断或换行困难，按钮也容易被误触。该摘要不是普通提示信息，不应使用默认的并排布局。

修复前：

```typescript
toast.success(t('references.scratch.added'), {
    description: created.label,
    action: {
        label: t('references.scratch.insert'),
        // ...
    },
});
```

**修复**：为这类内容型 Toast 增加 `alma-toast-stacked` 样式类，并通过 CSS 将摘要和按钮改为纵向堆叠布局。摘要占据整行，按钮移到下方并右对齐。

修复后：

```typescript
toast.success(t('references.scratch.added'), {
    className: 'alma-toast-stacked',
    description: created.label,
    action: {
        label: t('references.scratch.insert'),
        // ...
    },
});
```

新增 CSS：

```css
[data-sonner-toast][data-styled='true'].alma-toast-stacked [data-description] {
    grid-column: 1 / -1;
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    overflow: hidden;
    overflow-wrap: anywhere;
}
[data-sonner-toast][data-styled='true'].alma-toast-stacked [data-button] {
    grid-column: 1 / -1;
    grid-row: 3;
    justify-self: end;
    margin-top: 2px;
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `134931c0` | fix(references): localized @ kind prefixes and snippet deletion |
| `6f3fe370` | fix(references): stack the「加入参考」toast vertically |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **本地化前缀解析失败** | 高 | 中文/日文用户使用 `@片段:`、`@主机：`、`@工具:`、`@MCP 服务:` 等前缀时无法正确触发类型过滤，输入体验与界面标签不一致 |
| **片段无法删除** | 中 | 用户无法清理误创建的片段，列表持续堆积，干扰后续引用选择 |
| **Toast 摘要可读性差** | 中 | 添加参考成功的摘要内容被挤压，用户难以确认刚刚添加的内容；操作按钮与摘要并排，存在误触风险 |
| **无效前缀误报** | 低 | 修复前，带空格但实际是普通文本的输入可能被错误识别为无效前缀，给用户造成困惑 |

## 经验教训

### 1. 输入解析必须与展示层共享同一套本地化元数据

展示层已经将类型标签显示为「片段」「主机」等本地化文案，但前缀解析器仍然依赖英文 ID 和半角正则，造成“界面显示什么，用户就输入什么，但解析器却不认识什么”的割裂。凡是允许用户通过输入触发功能的场景，都应以当前 UI 语言、别名、大小写/全角/空格容错一致性为前提。

**行动项**: 审查并统一所有命令/搜索前缀解析逻辑，确保其与本地化标签、注册表别名共享同一来源，不允许在解析器中硬编码单一语言规则。

### 2. 内容型 Toast 应与提示型 Toast 使用不同的布局模式

当 Toast 的 description 承载的是用户刚刚产生的内容摘要，而不是一句简短提示时，默认并排布局会破坏可读性和操作准确性。应为内容型 Toast 提供独立的堆叠布局变体。

**行动项**: 在组件库中沉淀 `toast-stacked` 或等效变体，并明确内容型 Toast 使用该变体的规范。

### 3. 用户可创建的对象必须提供完整的生命周期管理

本次片段删除功能缺失，本质上是“能创建、不能删除”的生命周期管理缺口。任何用户手动生成的实体都不应只提供创建入口，至少还要具备编辑/删除或等价的管理能力。

**行动项**: 在 PR 评审和功能设计清单中增加“生命周期完整性检查”，凡新增用户可创建对象，必须同步设计删除/编辑入口。

## 预防措施

### 短期
- [ ] 为 `ReferencePicker` 前缀解析补充测试用例，覆盖中文/日文别名、全角冒号、大小写、前后空格和未知前缀场景
- [ ] 为片段删除流程补充 E2E 测试，覆盖从选择器和 @ 检查器删除后的缓存失效
- [ ] 为 `alma-toast-stacked` 增加视觉回归测试或 Storybook 用例，防止默认 Toast 布局回退

### 长期
- [ ] 将前缀解析、归一化、类型标签元数据统一抽象为引用功能的核心库，并建立跨语言测试矩阵
- [ ] 在 UI 组件规范中定义 Content Toast 和 Hint Toast 两种布局模式，避免类似布局错误重复出现
- [ ] 对项目中所有用户可创建对象进行生命周期审计，补全缺失的删除/编辑入口

## 相关文档

- `src/components/references/scratchReferences.ts` - 「加入参考」Toast 调用逻辑
- `src/index.css` - `alma-toast-stacked` 堆叠布局样式
- `src/components/references/ReferencePicker.tsx` - 引用选择器前缀解析与片段删除
- `src/components/artifacts/MentionInspector.tsx` - @ 检查器片段删除确认流程
- `src/lib/references/core.ts` - 前缀解析、别名归一化和核心引用类型元数据
- `src/lib/references/core.test.ts` - 前缀解析与别名归一化测试
- `src/locales/en.json` - 英文删除文案与类型标签
- `src/locales/ja.json` - 日文删除文案与类型标签
- `src/locales/zh.json` - 中文删除文案与类型标签