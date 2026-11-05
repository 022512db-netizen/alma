# Postmortem: 附件图片处理修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-335 |
| **严重级别** | P1 - 高（影响多模型与多智能体链路，功能严重缺失） |
| **影响范围** | 发送图片给非视觉模型的用户、通过 herdr 或 personal dispatch 交接任务且带图片的用户、使用远程工作区的用户 |
| **发生时间** | 2026-11-05 21:08 ~ 2026-11-05 21:15（+0800） |
| **持续时间** | 约 7 分钟（本次连续修复窗口；缺陷本身在修复前已持续存在） |
| **修复 Commits** | 2 个 |

## 事故描述

用户发送图片后，系统在多个执行链路中丢失或不可用这些图片文件：

1. **非视觉模型无法获得图片路径**：图片只存在于 `gallery_cache` 的 localhost URL 后，非视觉模型只能收到“[无法查看图片…]”提示，却不知道图片实际保存路径，无法读取或处理。
2. **herdr 任务缺少图片信息**：当 personal agent 把带图片的任务转交给 herdr（`alma herdr new|send`）时，任务文本中没有任何附件路径，herdr 侧 agent 完全不知道图片存在。
3. **background run 同样丢失图片**：通过 `alma personal dispatch` 派发的后台运行任务也不会携带用户在该回合发送的图片路径。
4. **远程工作区副本污染仓库**：远程工作区中的 `.alma-attachments/` 目录会出现在 `git status` 中，导致仓库出现未跟踪文件；如果没有本次修复，副本可能误被提交。
5. **潜在运行时错误**：`withAttachmentPathNotes` 没有处理纯字符串 `content`，可能导致某些用户消息进入附件路径处理流程时发生类型错误。

该缺陷导致图片在多模型、多 agent 和远程执行场景下“不可见”，严重削弱了依赖图片的多智能体协作能力。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-05 21:08 | fix(attachments): save the user's images and hand their paths to herdr and dispatched runs | `9f7f0754` |
| 2026-11-05 21:15 | fix(attachments): keep remote-workspace copies out of the repo | `5a5028d0` |

## 根因分析

### 核心问题：图片附件缺少“保存 → 记录 → 传递”的统一生命周期

用户发送的图片只停留在前端 `gallery_cache` 和 localhost URL 中。后端生成模型上下文、herdr 任务、personal dispatch 任务时，都没有统一的附件文件路径和元数据可用，导致图片无法被非视觉模型、远程 agent 或后台 run 感知。

---

### 问题 1：模型上下文中没有追加附件保存路径

**文件**: `electron/server.ts`

**问题**：消息处理后直接推入 `processedMessages`，没有为图片附件追加类似 `[Attachment saved: …]` 的路径说明。非视觉模型看不到图片，也无法获知图片保存位置。

```typescript
// 问题代码
processedMessages.push({ ...mm, content: newContent });
```

**修复**：在推入模型消息前，调用 `withAttachmentPathNotes()`，为内容中的图片附件追加路径信息。

```typescript
// 修复代码
processedMessages.push({ ...mm, content: await this.withAttachmentPathNotes(newContent) });
```

同时新增了 `withAttachmentPathNotes`：

```typescript
private withAttachmentPathNotes(content: UserContent): Promise<UserContent> {
    return addAttachmentPathNotes(content, this.attachmentsDir, (saved, bytes) => this.withRemoteCopy(saved, bytes));
}
```

---

### 问题 2：herdr 与 personal dispatch 任务没有携带附件路径

**文件**: `electron/herdr/index.ts`, `electron/personal/routes.ts`, `bin/alma`

**问题**：

- `bin/alma` 在创建 herdr 任务时没有传递 `ALMA_MESSAGE_ID`，服务端无法知道该任务来自哪条消息、包含哪些附件。
- herdr 和 personal dispatch 在接收任务时直接使用原始文本，不会追加附件路径，导致交接过程中图片信息完全丢失。

```typescript
// 问题代码 - bin/alma
thread_id: process.env.ALMA_THREAD_ID || undefined,
```

```typescript
// 问题代码 - herdr/index.ts
text: typeof b.text === 'string' ? b.text : '',
```

```typescript
// 问题代码 - personal/routes.ts
task: typeof b.task === 'string' ? b.task : '',
```

**修复**：

`bin/alma` 现在会传递 `ALMA_MESSAGE_ID`：

```typescript
thread_id: process.env.ALMA_THREAD_ID || undefined,
// The turn handing it over: the files the user sent with it go into the task.
message_id: process.env.ALMA_MESSAGE_ID || undefined,
```

herdr 路由现在会查询并追加该回合的附件路径：

```typescript
let text = typeof b.text === 'string' ? b.text : '';
const fromThread = str(b.thread_id);
if (text.trim() && fromThread && options.turnAttachments) {
    try {
        text = appendAttachmentPaths(
            text,
            await options.turnAttachments(fromThread, str(b.message_id))
        );
    } catch (err) {
        console.warn('[herdr] task attachments:', err instanceof Error ? err.message : err);
    }
}
```

personal dispatch 同样追加附件路径：

```typescript
let task = typeof b.task === 'string' ? b.task : '';
if (task.trim() && typeof b.sourceThreadId === 'string' && turnAttachments) {
    try {
        task = appendAttachmentPaths(
            task,
            await turnAttachments(
                b.sourceThreadId,
                typeof b.sourceMessageId === 'string' ? b.sourceMessageId : undefined
            )
        );
    } catch (err) {
        console.warn('[Personal] dispatch attachments:', err instanceof Error ? err.message : err);
    }
}
const run = await need().dispatch({
    title: typeof b.title === 'string' ? b.title : undefined,
    task,
    ...
});
```

---

### 问题 3：远程工作区附件副本污染 Git 仓库

**文件**: `electron/services/turnAttachments.ts`, `electron/server.ts`

**问题**：远程工作区中的 `.alma-attachments/` 目录拷贝了用户文件，但没有任何忽略规则，导致这些拷贝显示在 `git status` 中。

```typescript
// 问题代码 - server.ts
const there = await wfsStat(remotePath, hostId).catch(() => null);
if (!there || there.size !== bytes.length) {
    await wfsWriteFile(remotePath, bytes, { mkdirp: true }, hostId);
}
```

**修复**：抽取 `copyToRemoteWorkspace()` 函数，在写入远程副本前确保 `.alma-attachments/.gitignore` 存在并写入 `*`，且不修改仓库自身的 `.gitignore`。

```typescript
// 修复代码 - server.ts
await copyToRemoteWorkspace(
    {
        stat: p => wfsStat(p, hostId).catch(() => null),
        writeFile: (p, content) => wfsWriteFile(p, content, { mkdirp: true }, hostId),
    },
    getWorkspaceRoot(),
    saved,
    bytes
);
```

```typescript
// 修复代码 - turnAttachments.ts
export async function copyToRemoteWorkspace(
    io: RemoteFsLike,
    workspaceRoot: string,
    saved: SavedAttachment,
    bytes: Buffer
): Promise<SavedAttachment> {
    const remotePath = remoteAttachmentPath(workspaceRoot, saved.path);
    const ignore = path.posix.join(
        workspaceRoot.replace(/\\/g, '/'),
        '.alma-attachments',
        '.gitignore'
    );
    if (!(await io.stat(ignore))) {
        await io.writeFile(
            ignore,
            '# Files the user sent to Alma, copied here for the agent. Not part of the repo.\n*\n'
        );
    }
    const there = await io.stat(remotePath);
    if (!there || there.size !== bytes.length) {
        await io.writeFile(remotePath, bytes);
    }
    return { ...saved, remotePath };
}
```

---

### 问题 4：数据库消息元数据缺少附件字段

**文件**: `electron/database-schema.ts`

**问题**：`ChatMessageMetadata` 没有存储用户在该条消息中发送的文件信息。即使后续想要查询某条消息的附件，也没有持久化的数据来源。

**修复**：在 `ChatMessageMetadata` 中新增 `attachments` 可选字段。

```typescript
// 修复代码
export interface ChatMessageMetadata {
    /**
     * Files the user sent with this message, saved under
     * `<userData>/attachments/<hash>/<filename>` whatever the model can read
     * (electron/services/turnAttachments.ts).
     */
    attachments?: {
        filename?: string;
        path: string;
        mediaType: string;
        size: number;
        width?: number;
        height?: number;
    }[];
    // ...其他已有字段
}
```

---

### 问题 5：`withAttachmentPathNotes` 未处理字符串内容

**文件**: `electron/server.ts`

**问题**：`addAttachmentPathNotes` 预期接收的是消息内容块数组，而不是纯字符串。如果 `content` 为字符串，直接传入会导致处理异常或类型不匹配。

```typescript
// 问题代码
private withAttachmentPathNotes(content: UserContent): Promise<UserContent> {
    return addAttachmentPathNotes(content, this.attachmentsDir, (saved, bytes) => this.withRemoteCopy(saved, bytes));
}
```

**修复**：在入口处增加字符串保护，纯字符串内容直接返回。

```typescript
// 修复代码
private withAttachmentPathNotes(content: UserContent): Promise<UserContent> {
    if (typeof content === 'string') return Promise.resolve(content);
    return addAttachmentPathNotes(content, this.attachmentsDir, (saved, bytes) => this.withRemoteCopy(saved, bytes));
}
```

---

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `9f7f0754` | fix(attachments): save the user's images and hand their paths to herdr and dispatched runs |
| `5a5028d0` | fix(attachments): keep remote-workspace copies out of the repo |

`9f7f0754` 是主要修复，建立附件保存、路径说明、herdr/personal dispatch 传递链路；  
`5a5028d0` 是后续修复，解决远程工作区副本污染 Git 仓库的问题，并修复了 `withAttachmentPathNotes` 对字符串内容的处理。

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能缺失** | 高 | 非视觉模型无法获知图片保存路径，无法基于图片继续处理 |
| **多智能体链路断裂** | 高 | herdr 与 personal dispatch 无法接收用户图片路径，agent 对图片完全不可见 |
| **远程工作区污染** | 中 | `.alma-attachments/` 中的用户文件副本会显示在 `git status`，可能被误提交 |
| **数据元数据缺失** | 中 | 历史消息中没有附件元数据，后续无法查询、追溯或重放附件 |
| **潜在运行时错误** | 低 | 字符串类型的 `content` 可能触发附件路径处理异常 |

## 经验教训

### 1. 用户上传文件必须形成完整的生命周期，而不是停留在前端缓存中

图片只放在 `gallery_cache` 和 localhost URL 中，后端、模型、agent 都无法消费。任何用户文件都应该有统一的“保存到磁盘 → 写入消息元数据 → 在上下文中暴露路径 → 跨服务传递”的完整链路。

**行动项**：审查所有用户上传文件的处理路径，确保每个入口都经过统一的 `recordTurnAttachments` 或等价机制。

### 2. 跨服务任务交接必须显式传递消息 ID 与附件信息

herdr 和 personal dispatch 之前只接收文本任务，服务端无法知道该任务属于哪个会话、哪条消息。仅靠隐式上下文无法可靠地恢复用户附件。

**行动项**：所有 CLI、HTTP API 和 WebSocket 任务交接接口必须显式传递 `threadId` 和 `messageId`，并基于它们查询附件。

### 3. 远程写入要同时考虑“可用性”和“仓库清洁度”

远程 agent 需要用户文件的真实路径，但不能因为这些拷贝文件污染用户的 Git 仓库。写入远程工作区时应该封装成统一函数，确保 `.gitignore` 规则随目录一起创建。

**行动项**：所有远程附件写入都应通过 `copyToRemoteWorkspace`，禁止直接调用 `wfsWriteFile` 写入 `.alma-attachments/`。

### 4. 公共函数要防御不合法输入

`withAttachmentPathNotes` 第一次实现时没有考虑 `UserContent` 可能为字符串。对于接收联合类型的公共函数，第一版就应明确边界。

**行动项**：对联合类型入口增加显式类型保护单测，避免回归。

## 预防措施

### 短期

- [ ] 为 `withAttachmentPathNotes`、`copyToRemoteWorkspace`、herdr 和个人 dispatch 附件路径追加逻辑添加单元测试
- [ ] 添加集成测试：发送图片 → 非视觉模型上下文包含 `[Attachment saved: …]`
- [ ] 添加远程工作区测试：验证 `.alma-attachments/.gitignore` 创建且仓库 `.gitignore` 不被修改
- [ ] 检查所有 `UserContent` 相关函数是否都正确处理字符串与数组两种分支

### 长期

- [ ] 建立统一附件服务，集中管理本地保存、远程副本、路径映射和消息元数据写入
- [ ] 为跨模型、跨 agent、远程工作区场景增加 E2E 测试，覆盖图片从发送到下游消费的完整链路
- [ ] 将远程附件写入抽象为强约束 API，禁止在工作区中裸写入目录
- [ ] 考虑数据库迁移与旧消息附件信息回填方案，提升历史数据可追溯性

## 相关文档

- `electron/server.ts` - 模型上下文附件路径追加、远程附件副本逻辑
- `electron/services/turnAttachments.ts` - 回合附件保存、路径追加与远程复制函数
- `electron/services/turnAttachments.test.ts` - 附件处理单元测试
- `electron/services/attachmentFiles.ts` - 附件文件路径与提示语工具
- `electron/database-schema.ts` - `ChatMessageMetadata.attachments` 元数据定义
- `electron/herdr/index.ts` - herdr 任务创建与附件路径传递
- `electron/personal/routes.ts` - personal dispatch 附件路径传递
- `bin/alma` - CLI 中传递 `ALMA_MESSAGE_ID`
- `electron/vision-model.test.ts` - 视觉模型相关测试
- `electron/visionImagePolicy.ts` - 图像策略相关实现