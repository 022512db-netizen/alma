# Postmortem: 生成重试与输出文件处理

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-224 |
| **严重级别** | P2 - 中等 (功能缺陷，导致任务失败) |
| **影响范围** | 所有在生成过程中发生可重试错误（流不活动超时、429、提供商 5xx）的用户；以及所有需要创建指定输出文件的任务的执行成功率 |
| **发生时间** | 2026-09-11 08:13:40 ~ 2026-09-11 08:31:40 |
| **持续时间** | 约 18 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故涉及两个相互独立但均会导致任务执行失败的问题：

1. **输出文件写入被“置信度”条件阻塞**：系统提示词中“LAND THE ANSWER EARLY”（尽早落地答案）的规则以智能体“有最佳答案”为触发条件。但实际运行中，智能体可能长时间不确定自己的答案是否正确，因而永远不会触发文件写入。结果是在任务时间耗尽后，指定的输出文件仍然不存在，得分为零。两个任务在同一批次中因此失败：一个反复重读棋盘，另一个暴力尝试解释伪代码，都在接近时间耗尽时持有候选答案，但从未将其写入磁盘。

2. **重试从裸提示词重新开始，丢弃已执行的部分回合**：生成重试逻辑的提示词数组在 `executeGeneration` 闭包定义之前只构建一次。当流不活动超时、429 或提供商 5xx 等可重试错误发生时，重试会重新发送回合开始时读取的原始提示词，而忽略已经持久化的进行中助手消息（包括所有工具调用结果）。在一次基准测试中，流不活动超时发生在回合开始 40 分钟后、执行了 260 次工具调用之后，重试却从 `ls` 重新开始，预算仅剩 11 分钟。

这两个缺陷分别导致任务在未知原因下失败，以及在可重试错误后丢失全部进度，严重影响生成的可靠性和任务成功率。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-11 08:13 | 修复提示词中输出文件写入条件，移除置信度门槛 | `dd5343e7` |
| 2026-09-11 08:31 | 修复重试逻辑，从部分回合续传而非裸提示词 | `f911d206` |

## 根因分析

### 问题 1: 输出文件写入规则依赖智能体主观“置信度”

**文件**: `electron/server.ts`、`electron/tools/agentExecutor.ts`

**问题**：提示词中“LAND THE ANSWER EARLY”的规则要求智能体在“有最佳答案”时写入文件。但“有最佳答案”是一个主观判断，智能体若对自己的猜测不信任，就会将“一旦有答案”解读为“尚未有答案”，从而无限推迟写入。该规则留下了逃避条款，导致智能体在时间耗尽前从未创建文件。

```typescript
// 问题代码（原始提示词片段）
LAND THE ANSWER EARLY — When a task names a file, a path, or an output that must exist at the end, write your current best answer there as soon as you have one, then keep improving it in place. A run can end without warning — a wall-clock limit, a killed process, a dropped connection — and an answer that only ever existed in your reasoning scores exactly the same as no work at all. So treat every expensive step (a long solver, a deep search, a full rebuild) as an improvement to an answer that is already on disk, never as the thing that produces the first one; before you start anything you expect to take minutes, ask what you would write down if it never finished, and write that down first. Match the tool to the shape of the question too: when the candidates are few enough to enumerate and check directly, do that instead of waiting on a heavyweight engine whose output you then have to parse — it is faster, and it is the answer rather than an estimate of it.
```

**修复**：将写入触发器从智能体的“置信度”改为“任务指定了路径”这一客观事实。规定文件必须在第一个昂贵步骤之前存在，且当前最佳猜测必须已写入磁盘。磁盘上的猜测可被更好的猜测覆盖，且它比什么都没有留下来要好。如果发现几分钟后仍在细化但文件不存在，这本身就是信号，应立即写入。

```typescript
// 修复代码（提示词补充部分）
"As soon as you have one" is not a confidence bar and you do not get to wait until you trust the answer: the named file must exist, holding your current best guess, before your first expensive step — a guess on disk can be overwritten by a better one, and it scores above the nothing you leave behind when the run ends mid-thought. If you find yourself several minutes in, still refining, and the file the task named does not exist yet, stop and write it now; that is the signal, not a reason to keep refining. The same goes for a near-miss you have already computed — write it down, then go looking for the exact one.
```

同时在 `electron/tools/agentExecutor.ts` 中的对应系统提示词也做了相同修改，将规则从依赖置信度改为强制文件存在。

### 问题 2: 重试逻辑从裸提示词重新开始，丢失部分回合进度

**文件**: `electron/server.ts`、`electron/retryResume.ts`（新增）、`electron/retryResume.test.ts`（新增）

**问题**：提示词数组 `messages` 在 `executeGeneration` 闭包定义之前只构建一次。重试循环重新调用该闭包，每次重试都重新发送回合开始时读取的原始提示词，而不会包含关闭前已经持久化的进行中助手消息（通过 `appendToActivePath` 以流式方式持久化）。可重试错误不会回滚这些消息，但没有任何代码重新读取它们，导致进度全部丢失。在基准测试中，流不活动超时发生在 260 次工具调用之后，重试却从头开始。

```typescript
// 问题代码（重试前读取消息的逻辑，只构建一次）
let dbMessages = threadWithMessages?.messages ?? [];
if (opts?.retryOfMessageId) {
    // Find the index of the message being retried and include only messages before it
    const retryIndex = dbMessages.findIndex(m => m.id === opts.retryOfMessageId);
    if (retryIndex > 0) {
        dbMessages = dbMessages.slice(0, retryIndex);
    }
}
// ... buildEffectiveMessages 后 messages 固定
```

**修复**：提取两个纯函数到新文件 `electron/retryResume.ts`：

- `sliceBeforeRetriedMessage`：返回被重试消息之前的所有行，避免重试消息及其之后的内容进入提示词。
- `messagesToFoldInOnRetry`：返回自上次构建提示词后新增的消息，并过滤掉空助手行，避免发送空内容块。

在 `server.ts` 中定义 `foldInMessagesPersistedSinceLastRead`，在每次重试延时后调用，将新增的消息追加到现有 `messages` 数组中（而非重建），以保留数组中的内存编辑（如剥离的频道上下文、前置到最后一个用户消息的屏幕截图等）。

```typescript
// 修复代码（新增 foldInMessagesPersistedSinceLastRead）
const foldInMessagesPersistedSinceLastRead = (): number => {
    const fresh = sliceBeforeRetriedMessage(databaseService.getThreadWithMessages(threadId)?.messages ?? [], opts?.retryOfMessageId);
    const added = messagesToFoldInOnRetry(new Set(messages.map(m => m.id)), buildEffectiveMessages(fresh));
    if (added.length === 0) return 0;
    messages = [...messages, ...added];
    return added.length;
};
```

在重试循环中调用：

```typescript
// 修复代码（重试循环中续传部分回合）
await new Promise(resolve => setTimeout(resolve, delay));
// Resume from the partial turn instead of replaying the prompt.
const resumedCount = foldInMessagesPersistedSinceLastRead();
if (resumedCount > 0) {
    console.log(`[RETRY] Resuming from ${resumedCount} message(s) persisted by the interrupted attempt`);
}
continue;
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `dd5343e7` | fix(prompt): the named output file is not gated on confidence |
| `f911d206` | fix(generation): resume a retry from the partial turn, not the bare prompt |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **任务失败** | 高 | 指定输出文件的任务因智能体从不写入文件而失败，即使已计算出候选答案 |
| **进度丢失** | 高 | 可重试错误后，重试从零开始，丢失所有工具调用和中间结果，导致预算浪费和任务失败 |
| **资源浪费** | 中 | 长时间运行的生成（260+ 工具调用）因重试从头执行而消耗额外计算资源 |
| **用户体验下降** | 中 | 流不活动超时等场景下，用户看到生成从最初状态重新开始，而非续传 |

## 经验教训

### 1. 提示词中的触发条件不能依赖智能体的主观判断

输出文件写入规则原本依赖“智能体认为有最佳答案”这一主观条件，但智能体可能永远不满足该条件。规则应当基于客观、可验证的事实（如“任务指定了路径”）来触发动作。

**行动项**: 审查所有提示词中依赖智能体主观判断的触发条件，将其替换为客观、可量化的条件。

### 2. 重试逻辑必须从持久化状态恢复，而非回退到初始状态

生成重试时，如果只重新构建提示词数组而忽略已持久化的中间消息，就等于丢弃了所有已完成的工作。正确的做法是增量合并新增消息，保留内存中不可重建的编辑。

**行动项**: 为所有重试路径添加集成测试，验证重试后续传而不是回退；审查其他类似“构建一次”的数组是否同样需要刷新。

### 3. 纯函数提取与单元测试有助于验证复杂逻辑

通过将 `sliceBeforeRetriedMessage` 和 `messagesToFoldInOnRetry` 提取为纯函数并编写单元测试，能够清晰验证边界行为（不会将线程切片为空、跳过空助手行、跨多次重试累积）。这种可测试性提高了修复的可靠性。

**行动项**: 在未来的重构中，将复杂的提示词构建/转换逻辑拆分为纯函数并覆盖单元测试。

## 预防措施

### 短期
- [ ] 在重试路径中添加集成测试，模拟流不活动超时和 429 错误，验证部分回合被正确续传
- [ ] 审查提示词中所有“一旦你……”的表述，确保没有依赖主观状态的逃避条件
- [ ] 在关键任务日志中添加输出文件创建时间点和重试消息数量的日志记录

### 长期
- [ ] 建立提示词回归测试集，验证关键规则（如 LAND THE ANSWER EARLY）在常见失败模式下的效果
- [ ] 重构生成流程，使 `messages` 数组在每次重试时都能从持久化存储刷新而不会丢失内存编辑
- [ ] 为所有重试场景建立 E2E 测试覆盖，包括不同错误类型和不同重试次数

## 相关文档

- `electron/server.ts` - 主后端逻辑，包含提示词与重试循环
- `electron/tools/agentExecutor.ts` - 代理执行器系统提示词
- `electron/retryResume.ts` - 重试续传的纯函数（新增）
- `electron/retryResume.test.ts` - 重试续传函数的单元测试（新增）