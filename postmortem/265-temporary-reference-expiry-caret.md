# Postmortem: 临时引用过期与编辑器焦点修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-265 |
| **严重级别** | P2 - 中等（数据完整性与用户交互缺陷） |
| **影响范围** | 使用临时引用（scratch reference）并在已发送消息中 @ 引用的用户；使用 toast「加入当前提问」或「升级为 @」操作的用户 |
| **发生时间** | 2026-09-20 |
| **持续时间** | 约 1 分钟（两个修复提交的窗口；缺陷本身可能已存在更久） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故包含两个相互独立、但在同一天修复的问题，均围绕临时引用（scratch reference）功能的用户体验与数据完整性。

第一个问题涉及临时引用的过期策略。临时引用是用户“放在桌子上”的临时材料，设计上在捕获 30 分钟后过期。然而，旧实现会在过期扫描（`sweepScratchReferences`）中对所有临时引用一律清空 `payload` 并标记为过期，**没有区分该引用是否已经被用户发送到消息中**。如果用户创建了临时引用，并在消息中 @ 了该引用（例如 `@[label](alma://scratch/<id>)`），30 分钟后这条已发送消息里的引用 chip 会变成 “expired”，模型也无法再看到用户当初引用的原文。也就是说，用户已经发出的、作为会话记录一部分的内容，被一个“临时工作台”的过期时钟悄悄抹掉了。

第二个问题是 toast 操作按钮的焦点归还问题。用户通过鼠标选择后，消息滚动容器会持有焦点。Sonner 在 toast 操作按钮获得焦点时会记住焦点来源，并在 toast 关闭、焦点离开按钮时把焦点还给原来的元素。由于旧的 `onClick` 处理器没有先释放按钮焦点，当用户点击「加入当前提问」时，@ 引用确实被插入到了草稿中，但焦点却被 sonner 还回到了消息列表，而不是留在编辑器。用户必须再手动点击一次输入框才能继续输入。同样的焦点问题也出现在「即将过期」toast 的「升级为 @」按钮上。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-20 23:38:33 | 修复 toast 操作后焦点未留在编辑器的问题 | `70d50769` |
| 2026-09-20 23:38:52 | 修复临时引用被已发送消息 @ 后仍然在 30 分钟后内容被清空的问题 | `ae8f9cfe` |

## 根因分析

### 问题 1：临时引用生命周期模型没有区分“工作台可见性”和“会话记录持久性”

**文件**: `electron/database-sqlite.ts`、`electron/references/scratch.ts`

临时引用在过期时，系统只执行一种策略：清空内容、标记过期。这个策略没有考虑该引用是否已经被用户引用到已发送消息中。对于已经进入会话记录的引用，过期应该只让引用离开“工作台/tray”，但内容必须保留，因为它已经成为用户消息的一部分。

#### 1.1 数据库缺少 `cited_at` 状态字段

**问题**：`scratch_references` 表没有记录引用是否已被发送消息 @ 过。

```typescript
// 问题代码 - ScratchReferenceRow 缺少 cited_at 字段
export interface ScratchReferenceRow {
    id: string;
    kind: string;
    label: string;
    payload: string;
    thread_id: string;
    workspace_id: string | null;
    created_at: string;
    expires_at: string | null;
    expired_at: string | null;
    reminded_at: string | null;
    promoted_uri: string | null;
}
```

**修复**：增加 `cited_at` 字段，用于标记该临时引用已经作为会话记录的一部分被引用过。

```typescript
// 修复代码 - 新增 cited_at 字段
export interface ScratchReferenceRow {
    id: string;
    kind: string;
    label: string;
    payload: string;
    thread_id: string;
    workspace_id: string | null;
    created_at: string;
    expires_at: string | null;
    expired_at: string | null;
    reminded_at: string | null;
    promoted_uri: string | null;
    cited_at: string | null;
}
```

同时加入迁移：

```typescript
// Migration: a scratch reference cited by a sent message keeps its content past expiry.
try {
    this.sqlite.exec('ALTER TABLE scratch_references ADD COLUMN cited_at TEXT');
} catch {}
```

`updateScratchReference` 的补丁类型也相应扩展：

```typescript
// 修复代码 - patch 允许更新 cited_at
patch: Partial<Pick<ScratchReferenceRow, 'label' | 'payload' | 'expires_at' | 'expired_at' | 'reminded_at' | 'promoted_uri' | 'cited_at'>>
```

#### 1.2 过期/删除逻辑没有分支判断引用是否已被引用

**文件**: `electron/references/scratch.ts`

**问题**：删除临时引用时，无论该引用是否已被消息 @，都会删除存储副本并直接删除数据库行。

```typescript
// 问题代码 - deleteScratchReference 无差别删除
export async function deleteScratchReference(id: string): Promise<boolean> {
    const row = databaseService.getScratchReference(id);
    if (!row) return false;
    await removeCopy(row);
    databaseService.deleteScratchReference(id);
    invalidateResolveCache(formatReferenceUri('scratch', id));
    return true;
}
```

**修复**：抽出 `retireScratchReference`，根据 `isCited(row)` 判断走不同分支。被引用过的引用只离开 tray，保留 payload 和存储副本；未被引用过的引用才按原逻辑清空或删除。

```typescript
// 修复代码 - 增加 isCited 与 retireScratchReference
/** Sent in a message: the content outlives the tray. */
function isCited(row: ScratchReferenceRow): boolean {
    return !!row.cited_at || databaseService.isScratchReferenceCited(formatReferenceUri('scratch', row.id));
}

async function retireScratchReference(row: ScratchReferenceRow, now: number, options: { hard?: boolean } = {}): Promise<ScratchReferenceRow | undefined> {
    const at = new Date(now).toISOString();
    if (isCited(row)) {
        return databaseService.updateScratchReference(row.id, { expired_at: at, cited_at: row.cited_at ?? at });
    }
    await removeCopy(row);
    if (options.hard) {
        databaseService.deleteScratchReference(row.id);
        return undefined;
    }
    return databaseService.updateScratchReference(row.id, { expired_at: at, payload: '{}' });
}

export async function deleteScratchReference(id: string): Promise<boolean> {
    const row = databaseService.getScratchReference(id);
    if (!row) return false;
    await retireScratchReference(row, Date.now(), { hard: true });
    invalidateResolveCache(formatReferenceUri('scratch', id));
    return true;
}
```

#### 1.3 系统无法判断某个临时引用是否被消息引用过

**文件**: `electron/database-sqlite.ts`

**问题**：即使想判断引用是否被消息引用，数据库层也没有相应能力。

**修复**：新增 `isScratchReferenceCited` 方法，通过 `chat_messages.message LIKE '%alma://scratch/<id>%'` 进行精确匹配：

```typescript
/**
 * Does any stored message @-mention this scratch reference? Inline tokens
 * are `@[label](alma://scratch/<id>)` in the message text; ids are
 * fixed-length, so a substring match on the stored JSON is exact enough.
 * Any branch counts — an edited-away turn is still part of the record.
 */
isScratchReferenceCited(uri: string): boolean {
    if (!this.sqlite) {
        throw new Error('Database not initialized');
    }
    const like = `%${uri.replace(/[%_\\]/g, ch => `\\${ch}`)}%`;
    return !!this.sqlite.prepare("SELECT 1 FROM chat_messages WHERE message LIKE ? ESCAPE '\\' LIMIT 1").get(like);
}
```

#### 1.4 已过期但被引用的引用无法执行“升级为 @”

**文件**: `electron/references/scratch.ts`

**问题**：`promoteScratchReference` 对任何带 `expired_at` 的引用直接抛错，导致已过期但已被消息引用的临时引用无法升级。

```typescript
// 问题代码
if (row.expired_at) throw new Error('This reference has expired');
```

**修复**：只有“过期且未被引用”的引用才拒绝升级。

```typescript
// 修复代码
if (row.expired_at && !row.cited_at) throw new Error('This reference has expired');
```

### 问题 2：toast 操作按钮的焦点归还机制与目标输入框不匹配

**文件**: `src/components/references/scratchReferences.ts`、`src/components/references/ScratchReferencesEntry.tsx`

**问题**：Sonner 在 toast 操作按钮获得焦点时会记录焦点来源，并在按钮失去焦点、toast 关闭时把焦点还给原来的元素。用户通过鼠标选择消息后，消息滚动容器持有焦点。当用户点击「加入当前提问」时，`setPendingInsert` 会把引用插入编辑器草稿，但先前的处理器没有释放按钮焦点。于是 sonner 把焦点还回消息列表，编辑器没有获得焦点，用户必须再手动点击一次输入框。

```typescript
// 问题代码 - 未释放按钮焦点
action: {
    label: t('references.scratch.insert'),
    onClick: () => setPendingInsert(makeReferenceInsert({ label: created.label, uri: created.uri, kind: 'scratch' })),
},
```

```typescript
// 问题代码 - 即将过期 toast 的“升级为 @”同样未释放焦点
onClick: () => {
    void referencesApiClient
        .promoteScratch(data.id, threadId)
        .then(result => {
            // ...
        });
},
```

**修复**：在执行插入或升级之前，显式调用 `event.currentTarget.blur()`，先释放 toast 按钮焦点。这样焦点会在插入引用之前回到原来的滚动容器，随后编辑器自身的焦点逻辑才能正常接管并停留在输入框。

```typescript
// 修复代码 - 插入前释放按钮焦点
onClick: event => {
    // Sonner remembers where focus came from when its
    // button takes it, and hands focus BACK there the
    // moment it leaves the toast. After a mouse
    // selection that is the message scroller — so the
    // @ landed in the draft while the caret went back
    // to the list, and the person had to click the
    // composer to type (Been). Let go of the button
    // first: focus returns to the scroller now, and the
    // composer's own focus then sticks.
    event.currentTarget.blur();
    setPendingInsert(makeReferenceInsert({ label: created.label, uri: created.uri, kind: 'scratch' }));
},
```

```typescript
// 修复代码 - 升级前释放按钮焦点
onClick: event => {
    // Let go of the toast's button before the @ lands, or
    // sonner hands focus back to where it came from (the
    // message list) instead of leaving it in the composer
    // — see useAddScratchReference.
    event.currentTarget.blur();
    void referencesApiClient
        .promoteScratch(data.id, threadId)
        .then(result => {
            // ...
        });
},
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `ae8f9cfe` | fix(references): a temporary reference quoted in a sent message keeps its content past expiry |
| `70d50769` | fix(references): 「加入当前提问」 from the toast leaves the caret in the composer |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **会话内容失真** | 严重 | 用户已发送消息中 @ 的临时引用在 30 分钟后变为 “expired”，原文内容丢失，消息 chip 显示异常 |
| **模型上下文缺失** | 严重 | 模型无法再读取用户消息中引用的临时材料内容，影响后续回答质量 |
| **数据删除风险** | 高 | 用户手动从 tray 移除一个已被消息引用的临时引用时，旧逻辑会直接删除数据行和存储副本，导致已发送消息中的引用内容彻底消失 |
| **引用升级受阻** | 中 | 已过期但属于会话记录的临时引用无法被升级为长期 @ 引用 |
| **编辑器焦点丢失** | 中 | 点击「加入当前提问」后，引用进入草稿，但光标回到消息列表；用户必须手动点击输入框才能继续输入 |
| **交互挫败** | 低 | 「升级为 @」操作同样受到焦点归还问题影响，降低操作流畅度 |

## 经验教训

### 1. 临时资源的生命周期必须区分“工作台可见性”和“会话记录持久性”

临时引用既可能只是工作台上的临时材料，也可能已经被用户发送到消息中、成为会话记录的一部分。过期策略不能对所有引用一视同仁地清空内容。对于已被消息引用的数据，过期应该只意味着“从 tray 消失”，而不是“从会话中消失”。

**行动项**：梳理所有带过期行为的数据类型，审查是否存在同样“被引用后仍被清空”的问题；建立统一的生命周期状态机。

### 2. 第三方 UI 组件的焦点行为需要显式管理

Sonner 等 toast 库会自动记录并归还焦点。当 toast 操作的结果是把焦点转移到另一个输入区域时，必须先释放按钮焦点，或在操作完成后显式地把焦点设置到目标输入框。依赖框架默认行为容易导致焦点落入错误位置。

**行动项**：为 toast 操作封装统一的焦点处理工具，避免每个调用点重复处理；在涉及焦点的交互中加入 E2E 测试。

### 3. 数据状态变更需要数据库和领域层同步支持

本次修复涉及数据库新增 `cited_at` 字段、领域层增加 `isCited` / `retireScratchReference` 分支、类型定义扩展、模型提示词更新、测试补充。缺少任何一层都会导致同样的缺陷再次出现。

**行动项**：在涉及生命周期的 schema 变更中，要求同时提供领域逻辑、迁移脚本、回归测试和面向模型的上下文说明。

### 4. 过期内容被发送后不能当作“已丢失”处理

原模型上下文提示词中写有 “a card marked (MISSING) with 'expired' means the content is gone — say so, never reconstruct it”。这一定义对未被引用的临时引用是合理的，但对已被用户发送的引用则是错误的。系统不能把“已进入会话记录”的内容重新解释为“已丢失”。

**行动项**：在给模型的系统提示中明确区分“工作台引用已离开”和“会话记录中的引用仍可读”；在 chip UI 中为被引用的过期引用提供不同文案。

## 预防措施

### 短期

- [ ] 保留并扩展 `electron/references/scratch.test.ts` 中新增的回归测试，覆盖“被引用引用过期、删除、升级”等路径
- [ ] 为 toast 操作按钮的焦点行为添加组件测试或 E2E 测试，验证点击后光标留在编辑器
- [ ] 审查所有 sonner toast 操作按钮，确认是否存在同类焦点归还问题
- [ ] 为已过期但被引用的临时引用提供明确 UI 文案，避免用户误以为内容已丢失

### 长期

- [ ] 将 scratch reference 的生命周期建模为显式状态：`active` → `cited` / `expired` / `removed`，并在数据库层使用约束或状态字段表达
- [ ] 引入统一的 toast 焦点管理包装组件或 hook，使“执行插入后焦点留在 composer”成为默认行为
- [ ] 对长时间存在的临时数据建立审计或监控，避免因生命周期错误导致会话记录内容变化
- [ ] 在 CI 中增加针对数据库迁移和过期扫描的集成测试

## 相关文档

- `electron/database-sqlite.ts` - 数据库表结构、`cited_at` 迁移、`isScratchReferenceCited` 引用检测方法
- `electron/references/scratch.ts` - 临时引用生命周期、`retireScratchReference`、删除/升级分支逻辑
- `electron/references/context.ts` - 面向模型的使用规则更新
- `electron/references/scratch.test.ts` - 新增回归测试，覆盖引用过期、删除与保留行为
- `src/lib/references/core.ts` - 引用类型定义同步扩展
- `src/components/references/scratchReferences.ts` - `useAddScratchReference` toast 插入操作焦点修复
- `src/components/references/ScratchReferencesEntry.tsx` - 即将过期 toast「升级为 @」操作焦点修复