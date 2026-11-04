# Postmortem: 个人代理回复处理修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-327 |
| **严重级别** | P1 - 高（个人代理核心交互功能受损，用户可感知） |
| **影响范围** | 所有使用 `alma personal dispatch`、忙时派发、定时例行任务并依赖个人代理回复的用户 |
| **发生时间** | 2026-11-04 |
| **持续时间** | 约 20 分钟（修复提交跨度） |
| **修复 Commits** | 3 个 |

## 事故描述

本次事故集中在个人代理处理后台派发任务和回复时出现的三类正确性问题：

1. **派发任务上下文污染**：个人代理在把用户任务派发到后台工作线程时，会把完整的源会话历史直接粘贴进任务提示词。长会话会被截断，其他工作或话题会污染任务的上下文，并且源会话中的敏感信息有被写入派发任务提示词/快照文件的风险。用户在一次派发中可能同时携带无关话题，导致后台任务回答偏离或任务说明被无关节选撑爆。

2. **回复语言判断失效**：服务端 `recentUserText` 从数据库返回的行结构中读取用户最近一次发言时，错误地按“扁平消息对象”读取 `role` / `parts`，而真实结构是嵌套在 `message` 字段中的行对象。这导致读取函数几乎总是返回 `null`，个人代理无法得知用户最近使用的语言，从而可能在中文用户面前返回非中文回复。

3. **回复无法追溯到触发消息**：派发任务、忙碌中收到的新消息、定时例行任务在产生结论、进度、审批等通知时，没有记录并传递 `replyTo` 或 `sourceMessageId`。当用户同时在主对话中提出多个请求，或后台有多个任务并发时，回复看起来是“凭空出现”，用户无法快速判断回复对应哪个请求。

这些缺陷没有直接导致进程崩溃，但破坏了个人代理在真实会话中的上下文隔离、回复关联和多语言一致性，因此判定为 P1 高风险功能缺陷。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-04 18:37 | 修复回复关联：让每次 agent 回复引用触发消息 | `f3d16436` |
| 2026-11-04 18:42 | 修复语言判断：以 `latestUserText` 替换服务器内联读取 | `10872bb5` |
| 2026-11-04 18:55 | 修复派发上下文：会话快照文件替代粘贴历史 | `08b6af90` |

## 根因分析

### 问题 1: 派发任务把整段会话历史粘贴进提示词，导致上下文污染与敏感信息风险

**文件**: `electron/personal/personalAgent.ts`、`electron/conversationFile.ts`、`electron/personal/policy.ts`

**问题**：

`dispatchWhileBusy` 在 `contextFile` 缺失时，会直接拼接 `context` 参数作为“主对话历史”塞进任务 prompt。这个 `context` 来自源会话的原始文本，没有经过截断外的隔离处理。与此同时，显式 `dispatch` 路径不会主动导出源会话文件，任务 prompt 只包含任务文字，但这并不足以安全保留“用户派发时所处的上下文”；而旧的 `conversationTranscript` 也没有对凭据/密钥进行脱敏。

这带来四个具体后果：

- 长会话在进入派发任务 prompt 时可能被截断，最新的相关上下文未必真正被任务读到；
- 其他工作线程/话题被混入本次任务，污染模型判断；
- 敏感凭据可能被写入派发任务上下文或会话快照；
- 用户忙时发送的一句话被包裹在整段主会话历史中，后台任务无法得到干净的任务说明。

```typescript
// 问题代码 — electron/personal/personalAgent.ts
...(contextFile
    ? ['', conversationFileNote(contextFile, 'The main conversation so far')]
    : context
      ? ['', 'The main conversation so far (latest last), for context only:', context]
      : []),
```

```typescript
// 问题代码 — electron/conversationFile.ts
const text = textOf(m.message.parts);

const file = path.join(dir, `${threadId.replace(/[^\w.-]/g, '_')}-${now}.md`);
```

**修复**：

`dispatchWhileBusy` 不再接收 `context` 参数，不再回退到粘贴会话原始文本。显式 `dispatch` 会调用宿主的 `conversationFile` 导出源会话快照文件，并将文件路径写入 `run.contextFile`。会话快照写入时通过 `safeTextOf` 使用 `redactSecrets` 脱敏，文件名支持稳定命名，如 `<thread>-<run>.md`。

```typescript
// 修复代码 — electron/personal/personalAgent.ts
async dispatchWhileBusy(threadId: string, text: string, contextFile?: string | null, userMessageId?: string): Promise<BackgroundRun | null> {
    ...
    ...(contextFile ? ['', conversationFileNote(contextFile, 'The main conversation so far')] : []),
}

// 显式派发导出源会话文件
const sourceThreadId = input.sourceThreadId ?? s.threadId;
if (!input.busy && !input.followUp && sourceThreadId && host.conversationFile) {
    try {
        run.contextFile = host.conversationFile(sourceThreadId, `${sourceThreadId}-${run.id}`) ?? undefined;
    } catch {
        /* context is a courtesy */
    }
}
this.save();
const contextNote = run.contextFile ? ['', conversationFileNote(run.contextFile, 'The conversation this was dispatched from')] : [];
const text = input.followUp
    ? task
    : [
          task,
          ...contextNote,
          '',
          "[Dispatched from the user's main conversation. Work on your own until it is done; nobody is watching this thread.",
          ...
      ];
```

```typescript
// 修复代码 — electron/conversationFile.ts
function safeTextOf(parts: unknown): string {
    return redactSecrets(textOf(parts));
}

const file = path.join(dir, `${(name || `${threadId}-${now}`).replace(/[^\w.-]/g, '_')}.md`);
```

同时，`conversationFileNote` 明确告知后台任务：文件中其他工作和话题不属于本次任务，只能按需读取。

---

### 问题 2: 服务端 `recentUserText` 读取数据库行结构错误，导致语言判断静默失效

**文件**: `electron/server.ts`、`electron/personal/replyTarget.ts`

**问题**：

`recentUserText` 作为个人代理判断“用户最近使用什么语言”的关键函数，存在数据访问模型错误。旧实现试图从 `messages[i]` 顶层直接读取 `role`、`parts`、`metadata`，但 `databaseService.getActivePathMessages(threadId)` 返回的是路径行结构，真实字段在 `message` 属性下。这使 `m.role` 永远为 `undefined`，条件 `m?.role !== 'user'` 永远为真，函数几乎总是返回 `null`。结果就是个人代理无法识别用户最近文本，回复语言判断失效。

```typescript
// 问题代码 — electron/server.ts
recentUserText: threadId => {
    const messages = databaseService.getActivePathMessages(threadId);
    for (let i = messages.length - 1; i >= 0; i--) {
        const m = messages[i] as { role?: string; parts?: unknown; metadata?: Record<string, unknown> };
        if (m?.role !== 'user' || m.metadata?.personalNudge) continue;
        const parts = Array.isArray(m.parts) ? (m.parts as { type?: string; text?: string }[]) : [];
        const text = parts
            .filter(p => p?.type === 'text' && typeof p.text === 'string')
            .map(p => p.text)
            .join('\n')
            .trim();
        if (text) return text;
    }
    return null;
},
```

**修复**：

将 `recentUserText` 的逻辑集中到 `replyTarget.ts` 的 `latestUserText` 工具函数中，该函数基于正确的 `PathRow` 模型读取，并跳过系统代用户写入的轮次（如 `personalNudge`、`personalApprovalId`）以及纯图片等无文本消息。

```typescript
// 修复代码 — electron/personal/replyTarget.ts
export function latestUserText(path: readonly PathRow[]): string | null {
    for (let i = path.length - 1; i >= 0; i--) {
        if (!isUserRequest(path[i])) continue;
        const text = rowText(path[i]);
        if (text) return text;
    }
    return null;
}
```

```typescript
// 修复代码 — electron/server.ts
recentUserText: threadId => latestUserText(databaseService.getActivePathMessages(threadId)),
```

---

### 问题 3: 后台运行与通知缺少触发消息引用，回复无法定位到用户请求

**文件**: `electron/personal/personalAgent.ts`、`bin/alma`、`electron/personal/replyTarget.ts`、`electron/server.ts`、`electron/personal/routes.ts`、`electron/services/cronService.ts`

**问题**：

后台运行的模型对象 `BackgroundRun` 和通知对象 `PendingNotice` 没有 `replyTo` 字段；`postNotice` 的接口也不接收 `replyTo`。同时，CLI 在创建 `alma personal dispatch` 和 cron 任务时没有传递源消息 ID `ALMA_MESSAGE_ID`。因此，无论任务执行结果、进度通知还是审批，都无法引用最初触发该任务的那条用户消息。

在单线程简单对话中，用户可能不会察觉；但在多请求并发、忙时派发或例行任务场景中，回复与请求之间失去关联，用户很难判断“这个回复在回答什么”。

```typescript
// 问题代码 — bin/alma
const run = await api('POST', '/api/personal/dispatch', {
    title,
    task,
    model,
    sourceThreadId: process.env.ALMA_THREAD_ID || undefined,
});
```

```typescript
// 问题代码 — electron/personal/personalAgent.ts
postNotice(threadId: string, text: string, meta: PersonalNoticeMeta): string | null;
```

**修复**：

在 `BackgroundRun` 和 `PendingNotice` 中增加 `replyTo` 字段，并让 `postNotice` 接收 `replyTo`。CLI 在派发和创建定时任务时显式携带 `sourceMessageId`。这样每个后台运行都能在启动时保存触发消息快照，后续进度、结果和审批通知都指向同一条用户消息。

```typescript
// 修复代码 — bin/alma
const run = await api('POST', '/api/personal/dispatch', {
    title,
    task,
    model,
    sourceThreadId: process.env.ALMA_THREAD_ID || undefined,
    sourceMessageId: process.env.ALMA_MESSAGE_ID || undefined,
});

if (process.env.ALMA_THREAD_ID && process.env.ALMA_MESSAGE_ID) body.payload.sourceMessageId = process.env.ALMA_MESSAGE_ID;
```

```typescript
// 修复代码 — electron/personal/personalAgent.ts
/** The user message that asked for this run ... */
replyTo?: ChatMessageReplyTo;

postNotice(threadId: string, text: string, meta: PersonalNoticeMeta, replyTo?: ChatMessageReplyTo): string | null;
```

测试同时覆盖了成功派发、失败派发、忙时派发、例行任务结果、check-in、无关通知、跨线程引用等场景，确保只有真正由用户请求触发的回复才带引用。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `08b6af90` | fix(personal): dispatched work reads the conversation from a file, not pasted history |
| `10872bb5` | fix(personal): answer in the user's language again |
| `f3d16436` | fix(personal): reply to the user message that triggered each agent reply |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **上下文污染** | 高 | 派发任务携带完整源会话历史，无关工作或话题被注入后台任务，导致回答偏离或任务说明被截断 |
| **秘密暴露风险** | 高 | `conversationTranscript` 未脱敏凭据/密钥，可能写入派发任务提示词或会话快照 |
| **语言识别失败** | 中 | `recentUserText` 读取错误导致服务端返回 `null`，个人代理无法按用户最近语言回复 |
| **回复归属不清** | 高 | 后台任务结论、进度、审批没有 `replyTo`，多请求/并发场景下用户无法判断回复对应哪个请求 |
| **忙时派发任务说明污染** | 高 | 用户忙时发送的一句话被包在整段主会话上下文中，后台任务无法获得干净、独立的请求说明 |

## 经验教训

### 1. 后台/异步任务上下文应使用文件引用，而不是粘贴原始历史

将整段会话历史直接粘贴进任务 prompt 看似方便，但会引入截断、无关话题污染和敏感信息泄露。更安全的做法是将会话导出为已脱敏的文件，并让后台任务按需读取。

**行动项**: 所有派发任务统一走 `conversationFile` 快照文件，禁止在 `dispatchWhileBusy` 或 `dispatch` 中回退到粘贴原始会话文本；同时为脱敏逻辑增加回归测试。

### 2. 访问数据库行结构必须遵循真实数据模型，避免内联假设

`recentUserText` 的内联实现错误地假设返回对象是扁平消息结构，导致语言判断静默失效。此类数据访问问题难以通过普通 UI 操作发现，必须依赖正确的领域工具函数和类型约束。

**行动项**: 集中消息行读取逻辑，统一使用 `latestUserText` / `rowText` / `isUserRequest` 等 helper；禁止在 server 层手工遍历 `getActivePathMessages` 并假设字段结构。

### 3. 长生命周期运行和通知必须携带触发源标识

后台运行保存 `replyTo` 快照、CLI 传递 `sourceMessageId`，才能保证任务完成后的回复与用户请求一一对应。缺少触发源标识会使回复变成“孤儿”，尤其在多请求并发时。

**行动项**: 为所有派发、例行任务和通知机制统一增加 `sourceThreadId` / `sourceMessageId` / `replyTo` 数据流；在接口层和测试层验证每个用户触发的回复都带有正确的引用。

## 预防措施

### 短期

- [ ] 为 `dispatchWhileBusy` 添加“没有 `contextFile` 时不得粘贴上下文”的单元测试
- [ ] 为 `conversationTranscript` 增加密钥/凭据脱敏回归测试
- [ ] 为 `latestUserText` 覆盖扁平结构、系统代写轮次、图片/无文本消息等场景
- [ ] 验证 `postNotice` 的所有调用路径都正确处理 `replyTo`
- [ ] 在 `alma personal dispatch` 和 cron 创建路径中加入 `sourceMessageId` 传递测试

### 长期

- [ ] 统一后台任务上下文传递模式为“脱敏快照文件 + 按需读取”，彻底移除原始会话文本粘贴路径
- [ ] 建立消息行结构访问规范，禁止在业务层假设扁平结构，集中提供领域查询函数
- [ ] 建立跨模块的 `sourceThreadId` / `sourceMessageId` / `replyTo` 传播标准
- [ ] 增加多请求并发、忙时派发、例行任务回复的端到端测试，覆盖个人代理完整交互链

## 相关文档

- `electron/conversationFile.ts` — 会话快照写入、凭据脱敏、稳定文件命名
- `electron/conversationFile.test.ts` — 会话快照脱敏与命名测试
- `electron/personal/personalAgent.ts` — 个人代理派发逻辑、`contextFile`、`replyTo`
- `electron/personal/personalAgent.test.ts` — 个人代理派发、回复关联测试
- `electron/personal/replyTarget.ts` — 回复目标解析、最新用户文本提取
- `electron/personal/replyTarget.test.ts` — `latestUserText` / 回复目标测试
- `electron/server.ts` — 服务端 `recentUserText` 委托、`postNotice` 接口
- `electron/personal/routes.ts` — 个人代理 API 路由
- `bin/alma` — CLI 派发与 cron 创建时传递 `sourceMessageId`
- `electron/services/cronService.ts` — 例行任务回复引用处理
- `electron/services/cronService.test.ts` — 例行任务回复引用测试
- `electron/personal/policy.ts` — 主对话策略提示调整
- `electron/skills/bundled/personal-agent/SKILL.md` — 个人代理技能说明