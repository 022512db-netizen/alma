# Postmortem: 线程数据完整性修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-194 |
| **严重级别** | P1 - 严重 (数据持久化损坏) |
| **影响范围** | 所有存在子代理并发执行历史的用户，特别是线程生成过程中出现异常中断的场景 |
| **发生时间** | 长期潜伏 → 2026-08-11 集中修复 |
| **持续时间** | 长期潜伏问题，修复耗时约 42 分钟 (14:26 ~ 15:08) |
| **修复 Commits** | 2 个 |

## 事故描述

当多个子代理（subagent）并发执行完成并返回结果后，用户的聊天线程可能进入一种**不可逆的永久损坏状态**：

1. **线程彻底停止响应**：用户发送的新消息会被写入数据库，但永远不会收到 AI 回复。`is_generating` 状态始终为 `false`，应用重启也无法恢复。
2. **数据完整但不可见**：消息实际上仍然存在于数据库表中，但由于 `activePath`（活动路径）中存在指向不存在的消息 ID 的引用，导致消息链断裂。修复前只能通过手动编辑 SQLite 数据库或彻底放弃线程历史来恢复。
3. **线程变成"树桩"**：在初步修复中，清理掉无效路径条目后，线程虽然能打开，但只显示极少量的消息（例如，8 条消息的线程只重建出 1 条），因为存在"悬挂引用"（dangling parent_id）的子消息无法被路径重建算法找到。

这是一个涉及**数据持久化完整性**的严重问题。损坏状态存储在磁盘上，重启无效，用户会永久丢失对线程的访问能力。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 08-11 14:26 | **第一次修复**：修复 activePath 中存在无效消息 ID 导致的线程永久损坏 | `4628b4b1` |
| 08-11 15:08 | **第二次修复**：修复破损的链接——重挂载孤立消息、清除路径重建标记、在写入时强制不变式约束 | `399ddadc` |

## 根因分析

### 核心问题：activePath 持久化不一致与链接断裂

系统中 `activePath` 是线程消息树的"主分支"路径，记录了从根到最新叶子的消息 ID 序列。当该路径中的消息 ID 指向不存在的消息时，线程将无法解析头部节点，导致整个线程不可用。此问题的根源在于两个层面：

1. **写入时序问题**：乐观更新（optimistic update）产生的 ID 先被写入 `activePath`，但对应的消息持久化可能尚未完成或永久丢失（例如子代理消息未能合并回主链）。
2. **自我修复机制的缺陷**：已有的路径修复逻辑是"仅扩展"的（extension-only），不允许缩短已有路径，导致无效 ID 一旦进入路径就无法被自动清理。

### 问题 1: activePath 中存在无效消息 ID 导致线程永久死亡

**文件**: `electron/database-sqlite.ts`

**问题**：当子代理并发执行时，某些消息的 ID 被写入 `activePath`，但消息本身从未成功持久化（写入丢失），或子代理消息未合并回主链。由于现有的路径修复逻辑是"仅扩展"（extension-only）的——理论上不应改变用户选择的分支——这些指向虚空的消息 ID 就一直留在 `activePath` 中。线程因此没有可解析的头部，生成静默失败，用户后续发送的所有消息都消失在这个黑洞中。

**修复**：对于指向不存在消息的 ID，删除它们总是安全的——这个 ID 不可能是任何人所选的分支。现在在 `getThreadWithMessages` 中增加了专门针对此类无效条目的清理逻辑：

```typescript
// 问题代码（修复前不存在此逻辑）
// activePath 中包含消息 ID，但从未验证这些 ID 对应的消息是否真实存在

// 修复代码
if (activePath.length > 0) {
    const existingIds = new Set(
        this.db
            .select({ id: chatMessages.id })
            .from(chatMessages)
            .where(eq(chatMessages.threadId, id))
            .all()
            .map(r => r.id)
    );
    const resolvable = activePath.filter(mid => existingIds.has(mid));
    if (resolvable.length !== activePath.length) {
        const dropped = activePath.filter(mid => !existingIds.has(mid));
        console.warn(
            `[getThreadWithMessages] Thread ${id}: dropped ${dropped.length} activePath entr${dropped.length === 1 ? 'y' : 'ies'} with no message row (${dropped
                .slice(0, 3)
                .join(', ')}${dropped.length > 3 ? ', …' : ''})`
        );
        activePath = resolvable;
        const healedMeta = { ...((this.getThreadById(id)?.metadata || {}) as object), activePath } as any;
        this.updateThread(id, { metadata: healedMeta }, { skipUpdatedAt: true });
    }
}
```

### 问题 2: 孤立消息（parent_id 悬挂）导致线程显示不完整

**文件**: `electron/database-sqlite.ts`

**问题**：清理掉无效路径条目只能"解死锁"线程，但无法恢复完整对话。因为某些消息的 `parent_id` 指向一个已被删除或从未存在的消息，这些孤立消息无法被路径重建算法找到，导致它们从视图中消失。实际测量结果显示：一个 8 条消息的线程修复后只剩 1 条，因为 2 条消息的链接断裂，切断了其后的所有消息。

**修复**：在路径重建前，检测并重新挂载那些 `parent_id` 指向不存在消息的孤立消息。重挂载的目标是时间上早于该孤立消息的最新有效消息——也就是对话实际延续的位置。子代理转录（subagent transcript）通过 `parent_tool_call_id` 挂载，不属于主链，因此被跳过。

```typescript
// 问题代码（修复前不存在此逻辑）
// 孤立消息的 parent_id 指向虚空，路径重建找不到它们，消息链就此断裂

// 修复代码
{
    const rows = this.db
        .select({
            id: chatMessages.id,
            parentId: chatMessages.parentId,
            createdAt: chatMessages.createdAt,
            parentToolCallId: chatMessages.parentToolCallId,
        })
        .from(chatMessages)
        .where(eq(chatMessages.threadId, id))
        .all();
    const present = new Set(rows.map(r => r.id));
    // Subagent transcripts hang off a tool call by design and are not
    // part of the main chain — leave them alone.
    const mainChain = rows.filter(r => !r.parentToolCallId).sort((a, b) => a.createdAt.localeCompare(b.createdAt));
    const broken = mainChain.filter(r => r.parentId && !present.has(r.parentId));
    if (broken.length > 0) {
        for (const orphan of broken) {
            const newParent = [...mainChain]
                .reverse()
                .find(cand => cand.id !== orphan.id && cand.createdAt < orphan.createdAt && (!cand.parentId || present.has(cand.parentId)));
            this.db
                .update(chatMessages)
                .set({ parentId: newParent ? newParent.id : null })
                .where(eq(chatMessages.id, orphan.id))
                .run();
            console.warn(
                `[getThreadWithMessages] Thread ${id}: re-parented ${orphan.id} (parent ${orphan.parentId} missing) → ${newParent?.id ?? 'root'}`
            );
        }
    }
}
```

### 问题 3: 修复后路径重建标记未清除导致恢复不完整

**文件**: `electron/database-sqlite.ts`

**问题**：清理无效路径条目后，虽然解开了死锁，但 `_activePathRebuilt` 标记仍然为 `true`，导致下一次读取时跳过完整的路径重建，线程只显示截断后的短路径——对话的大部分内容仍然不可见。

**修复**：在缩减路径后，将 `_activePathRebuilt` 显式设置为 `false`（而非删除键，因为 `updateThread` 会合并 metadata，删除键会保留已存储的 `true`），确保下次读取时执行完整的路径重建。

```typescript
// 修复代码
// Explicitly false, not deleted: updateThread MERGES metadata,
// so removing the key here would leave the stored `true` intact
// and the rebuild would never run.
const healedMeta = { ...currentMeta, activePath, _activePathRebuilt: false } as any;
this.updateThread(id, { metadata: healedMeta }, { skipUpdatedAt: true });
```

### 问题 4: 写入时缺少不变式约束，允许损坏状态再度生成

**文件**: `electron/database-sqlite.ts`

**问题**：修复只在**读取路径**上进行，但没有任何机制阻止调用者再次写入包含无效消息 ID 的 `activePath`。乐观更新的 ID 可能在写入未落地时被加入路径，或者子代理消息永远未能合并回来——无论调用者认为自己在做什么，都可能再次创建相同的损坏状态。

**修复**：在 `updateThread` 中（唯一写入 `activePath` 的地方）增加不变式校验——拒绝任何其消息 ID 没有对应数据行的 `activePath` 条目。这会从根本上阻止损坏状态的生成。

```typescript
// 修复代码
const nextPath = (updateData.metadata as { activePath?: unknown }).activePath;
if (Array.isArray(nextPath) && nextPath.length > 0) {
    const known = new Set(
        this.db
            .select({ id: chatMessages.id })
            .from(chatMessages)
            .where(eq(chatMessages.threadId, id))
            .all()
            .map(r => r.id)
    );
    const kept = (nextPath as string[]).filter(mid => known.has(mid));
    if (kept.length !== nextPath.length) {
        const dropped = (nextPath as string[]).filter(mid => !known.has(mid));
        console.warn(
            `[updateThread] Thread ${id}: refused ${dropped.length} activePath entr${dropped.length === 1 ? 'y' : 'ies'} with no message row (${dropped
                .slice(0, 3)
                .join(', ')}${dropped.length > 3 ? ', …' : ''})`
        );
        (updateData.metadata as { activePath?: unknown }).activePath = kept;
    }
}
```

### 问题 5: 流式输出期间重复重建全文索引导致性能问题

**文件**: `electron/database-sqlite.ts`, `electron/server.ts`

**问题**：在 AI 流式输出期间，消息大约每秒会写入数据库一次。每次写入都会删除 FTS（全文搜索）行，对整个消息文本重新进行分词（包括 CJK 分词），再重新插入——这些操作是同步的，发生在消费模型流的那个线程上。但没有任何用户会在消息仍在生成时去搜索它，索引只需要在消息生成结束时保持正确即可。

**修复**：为 `addMessage` 新增 `skipFtsIndex` 选项。在流式输出期间的数据库写入跳过全文索引重建，待消息稳定后再统一重建。

```typescript
// 问题代码（每个流式写入都会触发的同步 FTS 重建）
// Update FTS index
this.updateFtsForMessage(messageId, threadId, uiMesssage);

// 修复代码
// Update FTS index — unless the caller is mid-stream and will
// reindex when the message settles.
if (!options?.skipFtsIndex) this.updateFtsForMessage(messageId, threadId, uiMesssage);

// server.ts 中流式写入调用侧
databaseService.addMessage(threadId, this.persistUIMessageImages(truncateMessageForStorage(effectiveStoreMessage)), {
    ...insertOptions,
    skipFtsIndex: true,
});
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `4628b4b1` | **第一次修复**：修复 activePath 中存在无效消息 ID 导致的线程永久损坏；移除流式输出期间不必要的 FTS 索引重建 |
| `399ddadc` | **第二次修复**：修复破损的链接——重挂载孤立消息；清除路径重建标记；在 updateThread 写入路径上强制不变式约束 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **线程永久不可用** | 严重 | 线程无法打开或完全停止响应，重启无效，只能手动编辑 SQLite 或放弃线程历史 |
| **消息静默丢失** | 严重 | 用户在损坏线程中发送的新消息全部消失，从未收到回复 |
| **对话历史截断** | 高 | 初步修复后线程只显示少量消息，大部分对话内容不可见（如 8 条消息只显示 1 条） |
| **性能劣化** | 中 | 流式输出期间每秒一次的同步全文索引重建导致 UI 卡顿 |

## 经验教训

### 1. 持久化路径必须与数据行保持引用完整性

`activePath` 本质上是对消息 ID 的外键引用序列，但没有任何机制保证这些 ID 对应的消息真实存在。当引用完整性被破坏时，影响是灾难性的——整个线程不可用，且状态持久化在磁盘上。

**行动项**: 
- 在 `activePath` 写入路径上强制执行不变式约束（已在此次修复中实现）。
- 考虑在未来重构中使用数据库外键约束或触发器来防止此类问题。
- 编写集成测试验证乐观更新场景下 activePath 的一致性。

### 2. 自我修复机制需要处理所有退化情况

原始的路径修复逻辑是"仅扩展"的，这基于一个假设：已存在的路径条目永远有效。但现实中，乐观更新失败、子代理消息未合并等情况会导致路径中的 ID 指向虚空。"仅扩展"规则阻止了自动修复，使得损坏永久化。

**行动项**:
- 审查所有"自我修复"逻辑，识别并消除其隐性假设。
- 修复逻辑应该覆盖所有可能的退化状态，而非仅覆盖最可能的状态。
- 为退化状态增加明确的日志和监控指标。

### 3. 读取时修复不如写入时预防

第一次修复在读取路径上清理无效条目，这是"灭火"行为。第二次修复在写入路径上增加不变式校验，这是"防火"行为。两者结合才能既治愈现有损坏，又防止未来再次发生。

**行动项**:
- 对所有持久化数据结构，始终在写入路径上校验引用完整性。
- 开发规范：任何存储"对其他行引用"的字段，其写入时必须有对应的存在性检查。

### 4. 流式写入的性能考量

在流式输出期间对同一行数据进行频繁的全文索引重建是一种资源浪费。无人能在生成过程中搜索消息，索引只需保证最终一致性。

**行动项**:
- 审查其他流式写入路径（如文件索引、向量嵌入）是否存在类似的重复计算。
- 建立"延迟索引"模式：高频写入时累积变更，在写入完成后批量重建。

## 预防措施

### 短期

- [ ] 为 `activePath` 的引用完整性添加自动化集成测试，覆盖子代理并发执行、乐观更新回滚等场景
- [ ] 审查数据库中所有类似的"ID 引用序列"字段，确保写入时有存在性校验
- [ ] 添加 `activePath` 异常时的监控日志和遥测指标
- [ ] 验证流式输出期间其他数据操作是否存在不必要的同步计算

### 长期

- [ ] 考虑使用数据库外键约束或应用层 ORM 关系来保证引用完整性
- [ ] 实现线程状态快照和恢复机制，允许用户在损坏发生时回滚到上一个健康状态
- [ ] 建立数据完整性检查工具，在应用启动时扫描并报告潜在的引用断裂
- [ ] 为乐观更新实现写入确认机制，确保 ID 先落地再进入路径

## 架构建议

### 路径写入与消息生成的正确时序

```
消息生成流程
    │
    ├─ 1. 持久化消息行（获得确认的 ID）
    │       │
    │       └─ 2. 将确认的 ID 加入 activePath
    │               │
    │               └─ 3. updateThread 校验 activePath 中所有 ID 存在
    │                       │
    │                       ├─ 有效 → 写入
    │                       │
    │                       └─ 无效 → 拒绝写入 + 警告日志
    │
    └─ 乐观更新失败
            │
            └─ 已加入路径的 ID 被标记为废弃，下次读取时自动清理
```

### 推荐的引用完整性约束模式

```
数据库层（长期目标）
    ├─ chatMessages.parent_id → FK(chatMessages.id) ON DELETE SET NULL
    ├─ activePath 条目 → 应用层写入时校验 EXISTS(chatMessages.id)
    └─ chatMessages.parent_tool_call_id → FK(tool_calls.id) ON DELETE CASCADE

应用层（当前实现）
    ├─ updateThread 写入前校验 activePath 条目
    ├─ getThreadWithMessages 读取时修复无效条目
    └─ 孤立消息自动重挂载
```

## 相关文档

- `electron/database-sqlite.ts` - 数据库服务核心逻辑，包含 `getThreadWithMessages`（路径修复、孤立消息重挂载）、`updateThread`（activePath 写入校验）、`addMessage`（skipFtsIndex 选项）
- `electron/server.ts` - 服务端流式输出处理，流式写入时传递 `skipFtsIndex` 选项