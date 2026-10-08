# Postmortem: Discord 消息发送异常修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-287 |
| **严重级别** | P2 - 中等（消息内容静默丢失与文件预览错误，未造成安全事故） |
| **影响范围** | 所有通过 Alma 发送 Discord 消息的用户（CLI、cron、agent 回复、DM、fallback 恢复）；在 Windows/macOS 上点击文件名含空格或括号的外部文件的用户 |
| **发生时间** | 2026-10-08 11:46 ~ 2026-10-08 12:23 |
| **持续时间** | 约 37 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故由两个独立但同批修复的问题组成，均来自 Discord 用户反馈。

第一个问题是 Discord 消息发送路径中的**静默截断**。`alma discord send` 命令和 `POST /api/discord/channels/:id/send` 接口在发送超过 Discord 2000 字符限制的消息时，直接调用 `substring(0, 2000)` 截断，并且仍然向调用方返回 `ok: true` 和消息 ID。这意味着 cron 定时任务和 agent 通过该接口发送长消息时，**消息尾部（通常是结论）被无提示地丢弃**。同样的问题也存在于 DM 发送、组件消息发送以及恢复/fallback 发送路径中。由于调用方无法感知失败，这类数据丢失非常隐蔽。

第二个问题与文件预览有关。在 Windows 上，用户点击一个拖入的文件（如 `Apple Human Interface Guidelines 1987.pdf`）时，系统会调用默认 PDF 阅读器打开，而不是在 Alma 侧边栏中预览。旁边一个文件名不含空格的中文 PDF（如 `陈寅恪的最后二十年.pdf`）却能在侧边栏中正常打开。根因是文件名中的空格导致文件引用解析失败，而非文件大小或页数问题。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-10-08 11:46 | 修复 Discord 长消息静默截断：拆分发送并显式报告失败（Discord: Lutra.x 反馈） | `c2d4e8dc` |
| 2026-10-08 12:23 | 修复文件名含空格/括号的外部文件无法在侧边栏预览的问题（Discord DM: Been 反馈） | `d04af4ec` |

> 注：两个 commit 按提交时间排序。虽然 `d04af4ec` 在 commit 列表中排在前面，但实际提交时间晚于 `c2d4e8dc`。

## 根因分析

### 问题 1: Discord 长消息被 `substring(0, 2000)` 静默截断

**文件**: `electron/channels/discord-bot.ts`、`electron/channels/discord-bridge.ts`、`bin/alma`

**问题**：Discord 对单条消息有 2000 字符的硬限制。Alma 在处理发送消息时，没有制定统一的分片策略，而是在多个发送路径中直接使用 `substring(0, 2000)` 截断。更严重的是，截断后 API 仍返回成功状态，调用方完全不知道消息被裁剪了。对于 cron 日志、agent 生成的长回复，尾部内容往往包含结论或关键信息，静默丢弃会造成严重的业务影响。

```typescript
// 问题代码 - discord-bot.ts sendMessage()
// Discord has 2000 char limit
const truncated = text.substring(0, 2000);
const options: Record<string, unknown> = { content: truncated };
if (replyToMessageId) {
    options.reply = { messageReference: replyToMessageId };
}
const sent = await (channel as TextChannel).send(options as any);
this.addToGroupHistory(/* ... */ sent.id);
return sent.id;  // 只返回第一条 ID，调用方认为发送成功
```

```typescript
// 问题代码 - discord-bot.ts sendMessageWithComponents()
const truncated = text.substring(0, 2000);
const sent = await (channel as TextChannel).send({ content: truncated, components } as any);
return sent.id;
```

```typescript
// 问题代码 - discord-bridge.ts handleGenerationCompleted()
// 按 2000 字符硬切分，不考虑代理对或 Markdown 围栏
for (let i = 0; i < cleanedText.length; i += 2000) {
    const chunk = cleanedText.substring(i, i + 2000);
    const replyTo = i === 0 && gen.isGroupChat ? gen.userMessageId : undefined;
    const sendResult = await this.sendMessageDedup(gen.channelId, chunk, replyTo);
}
```

```javascript
// 问题代码 - bin/alma CLI
const result = await api('POST', `/api/discord/channels/${channelId}/send`, { message, replyTo });
if (result?.ok || result?.messageId) {
    console.log(`✅ Message sent to Discord channel ${channelId}`);  // 截断后仍打印成功
} else {
    console.error('Failed:', result?.error || result?.description || 'unknown error');  // 无非零退出
}
```

**修复**：引入统一的 `splitDiscordMessage` 分片函数，并新增 `DiscordBot.sendMessageParts` / `DiscordBridge.sendMessagePartsDedup`，所有发送路径统一走分片逻辑。分片优先在换行符处切割，其次在空格处，最后才硬切（且保证 surrogate pair 安全）；如果切割发生在 ` ``` ` 代码块内部，会先关闭围栏，下一片再以原语言重新打开。API 端点和 CLI 现在会返回/打印分片数量，任何一片发送失败时返回失败状态。

```typescript
// 修复代码 - discord-bot.ts sendMessage()
async sendMessage(channelId: string, text: string, replyToMessageId?: string): Promise<string | null> {
    return (await this.sendMessageParts(channelId, text, replyToMessageId))?.[0] ?? null;
}

async sendMessageParts(channelId: string, text: string, replyToMessageId?: string): Promise<string[] | null> {
    try {
        const channel = await this.client.channels.fetch(channelId);
        if (!channel || !('send' in channel)) return null;

        const ids: string[] = [];
        for (const part of splitDiscordMessage(text)) {
            const options: Record<string, unknown> = { content: part };
            if (replyToMessageId && ids.length === 0) {
                options.reply = { messageReference: replyToMessageId };
            }
            const sent = await (channel as TextChannel).send(options as any);
            ids.push(sent.id);
        }
        this.addToGroupHistory(/* ... */ ids[0]);
        this.lastBotReplyTime.set(channelId, Date.now());
        this.saveState();
        return ids;  // 返回所有分片 ID，任何一片失败则返回 null
    } catch (err) {
        console.error('[DiscordBot] sendMessage error:', err);
        return null;
    }
}
```

```typescript
// 修复代码 - discord-bot.ts sendMessageWithComponents()
// Leading parts go out plain; the components ride on the last part.
const parts = splitDiscordMessage(text);
for (const part of parts.slice(0, -1)) await (channel as TextChannel).send(part);
const sent = await (channel as TextChannel).send({ content: parts[parts.length - 1], components } as any);
return sent.id;
```

```typescript
// 修复代码 - discord-bot.ts sendDM()
let sent: MessageType | undefined;
for (const part of splitDiscordMessage(text)) {
    const message = await dm.send(part);
    sent ??= message;
}
if (!sent) return null;
```

```typescript
// 修复代码 - discord-bridge.ts handleGenerationCompleted()
// Long replies are split into several messages by the bot (never truncated)
const replyTo = gen.isGroupChat ? gen.userMessageId : undefined;
const sendResult = await this.sendMessagePartsDedup(gen.channelId, cleanedText, replyTo);
debugLog(
    `[DiscordBridge] handleGenerationCompleted: sent ${sendResult?.length ?? 0} part(s), length=${cleanedText.length}, replyTo=${replyTo}`
);
```

```javascript
// 修复代码 - bin/alma CLI
const result = await api('POST', `/api/discord/channels/${channelId}/send`, { message, replyTo });
if (result?.ok || result?.messageId) {
    // Over 2000 chars Discord gets several messages, never a truncated one
    const parts = result.parts > 1 ? ` as ${result.parts} messages (Discord's 2000-char limit)` : '';
    console.log(`✅ Message sent to Discord channel ${channelId}${parts}`);
} else {
    console.error('Failed:', result?.error || result?.description || 'unknown error');
    process.exit(1);  // 失败时非零退出
}
```

---

### 问题 2: `looksLikeFilePath` 启发式规则误伤绝对路径

**文件**: `src/lib/fileReference.ts`

**问题**：`resolveFileReference` 在解析外部绝对路径时，复用了一个名为 `looksLikeFilePath` 的启发式函数。该函数原本用于判断用户在行内代码中提到的文本是否"像文件路径"，为了防止把普通散文误判为路径，它**故意拒绝包含空格和方括号的字符串**。然而，当这个函数被错误地应用到外部绝对路径（例如拖入文件的路径）上时，任何文件名带空格、方括号的合法文件都会被判定为 `null`（找不到），导致附件芯片和已发送文件卡片回退到系统查看器，而不是在侧边栏内预览。

```typescript
// 问题代码 - src/lib/fileReference.ts
// Only path-shaped strings get this far, and an unreadable one surfaces
// as a preview error — which still tells the reader more than a dead click.
return looksLikeFilePath(candidate) ? { relPath: candidate, line, external: true } : null;
```

**修复**：为绝对路径引入独立的校验函数 `looksLikeAbsoluteFilePath`。绝对路径本身已经足够明确，不再需要"防散文"启发式，因此允许空格、方括号和逗号等合法文件名字符。但该函数仍然要求最后一个路径段有扩展名，并拒绝 Windows 文件名不允许出现的字符（`<>"|?*`）以及反引号（代码围栏标记）。

```typescript
// 修复代码 - src/lib/fileReference.ts
return looksLikeAbsoluteFilePath(candidate) ? { relPath: candidate, line, external: true } : null;
```

```typescript
// 新增函数 - src/lib/fileReference.ts
// Characters no file name can carry on Windows, plus the backtick of a code span.
const NON_FILENAME_CHARS = /[<>"|?*`]/;

// An absolute path is already unmistakably a path, so real file names are allowed
// their spaces, brackets and commas here — `looksLikeFilePath` rejects those to keep
// prose out of inline code. Holding a dropped `…/Apple Human Interface Guidelines
// 1987.pdf` to that rule sent it to the system viewer while a space-free PDF next
// to it opened in the sidebar (Discord DM: Been).
function looksLikeAbsoluteFilePath(path: string): boolean {
    if (path.length > 512 || NON_FILENAME_CHARS.test(path)) return false;
    const base = path.split('/').pop()?.trim() ?? '';
    return /\.[A-Za-z][A-Za-z0-9]{0,7}$/.test(base);
}
```

新增测试用例覆盖了 Windows 路径和 Unix 路径下的空格、方括号场景：

```typescript
// 修复测试 - src/lib/fileReference.test.ts
it('opens an external file whose name has spaces or brackets', () => {
    const win = 'C:\\Users\\user\\Documents\\书籍\\Apple Human Interface Guidelines 1987.pdf';
    expect(resolveFileReference(win, tree, WS)).toEqual({
        relPath: 'C:/Users/user/Documents/书籍/Apple Human Interface Guidelines 1987.pdf',
        line: undefined,
        external: true,
    });
    expect(resolveFileReference('/Users/user/Desktop/Q3 report (final), v2.pdf', tree, WS)?.external).toBe(true);
    expect(resolveFileReference('/Users/user/Desktop/a|b.pdf', tree, WS)).toBeNull();
});
```

---

### 问题 3: 测试代码 TypeScript 类型告警

**文件**: `electron/channels/discord-bot.send.test.ts`

**问题**：在 `c2d4e8dc` 中新增的 `discord-bot.send.test.ts` 测试里，mock 的 `send` 函数参数没有显式类型标注，测试内通过类型断言 `call[0] as { content: string; reply?: unknown }` 来读取参数，导致 `tsc` 出现基线之外的告警。

```typescript
// 问题代码 - discord-bot.send.test.ts
const send = vi.fn(async () => ({ id: `m${++n}` }));
// ...
const sent = send.mock.calls.map(call => call[0] as { content: string; reply?: unknown });
```

**修复**：在 `vi.fn` 的回调签名上直接标注参数类型，后续读取时不再需要类型断言，使 `tsc` 回到基线。

```typescript
// 修复代码 - discord-bot.send.test.ts
const send = vi.fn(async (_payload: { content: string; reply?: unknown }) => ({ id: `m${++n}` }));
// ...
const sent = send.mock.calls.map(call => call[0]);
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `c2d4e8dc` | fix(discord): split long sends instead of silently truncating at 2000 chars (Discord: Lutra.x) — 引入 `splitDiscordMessage` 与 `sendMessageParts`，CLI/API 显式报告分片数量并正确处理失败 |
| `d04af4ec` | fix(preview): an external file whose name has spaces opens in the sidebar, not the system viewer (Discord DM: Been) — 为绝对路径新增独立的 `looksLikeAbsoluteFilePath` 校验，并清理测试 mock 类型 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **数据丢失** | 高 | 超过 2000 字符的 Discord 消息被 `substring(0, 2000)` 静默截断，尾部（通常是结论）丢失 |
| **假成功信号** | 高 | CLI 和 API 在截断后仍返回 `ok: true` / `messageId`，cron 和 agent 无法感知失败 |
| **DM 消息截断** | 中 | 直接 DM 发送同样存在 2000 字符截断问题 |
| **组件/恢复路径截断** | 中 | 带 Discord 组件的消息以及 fallback/恢复发送路径存在同样问题 |
| **文件预览错误回退** | 低 | 文件名含空格或方括号的外部文件被误判为不存在，回退到系统查看器 |
| **类型系统告警** | 低 | `tsc` 因测试 mock 类型断言产生基线外告警 |

## 经验教训

### 1. 外部系统硬限制必须由统一模块处理，而非散落各处

2000 字符是 Discord 的硬限制，但 Alma 在 `discord-bot.ts`、`discord-bridge.ts`、`bin/alma` 等多个发送路径中各自实现截断，导致行为不一致且无法统一修复。截断逻辑应当集中到一个经过充分测试的模块（如 `splitDiscordMessage`），所有入口都必须经过该模块。

**行动项**: 审查所有对外部 API 的长度/格式限制处理，识别散落的 `substring` 截断，统一接入分片模块。

### 2. 数据被裁剪时绝不能静默成功

本次最严重的不是消息被截断，而是截断后 API 仍返回成功。对于 cron 任务和 agent，这等于系统对它们撒谎。任何导致数据不完整的行为，要么显式失败（非零退出码、异常返回），要么在响应中如实报告处理细节（如分片数量）。

**行动项**: 对 `POST /api/discord/channels/:id/send` 的返回结构进行审计，确保所有部分成功/部分失败场景都有明确信号。

### 3. 启发式规则要区分上下文

`looksLikeFilePath` 的"防散文"规则（拒绝空格和方括号）在判断行内代码文本时是合理的，因为普通英文句子可能包含形如 `foo bar.txt` 的短语。但绝对路径是无歧义的 —— 它已经是路径，不需要再接受这层启发式筛选。将模糊上下文中的启发式直接用于无歧义上下文，会导致合法输入被误伤。

**行动项**: 审查 `resolveFileReference` 的其它入口，确认相对路径、绝对路径与行内代码路径的校验函数各司其职，避免跨上下文复用。

### 4. 测试 mock 的类型标注应与生产签名对齐

`vi.fn` 的参数类型应当从生产代码的签名直接推导或显式标注，而不是在测试断言处反复使用类型断言。这能避免 `tsc` 告警累积，也让测试代码更易维护。

**行动项**: 在新增测试时启用类型感知的 mock 写法，将 `tsc` 基线告警纳入 CI 阈值。

## 预防措施

### 短期

- [ ] 为 `splitDiscordMessage` 补充边界测试：2000 字符边界、连续无空格长字符串、surrogate pair（emoji）边界、Markdown 代码块围栏重开
- [ ] 审查所有 `substring(0, 2000)` 遗留调用，确认没有遗漏的截断入口
- [ ] 为 `resolveFileReference` 添加带空格/方括号/Windows 非法字符/超长路径的完整测试矩阵
- [ ] 将 `tsc` 告警阈值纳入 CI，防止类型告警积累

### 长期

- [ ] 建立外部 API 限制的统一抽象层（如 `OutboundMessageSplitter`），所有 Discord 发送入口强制通过该层
- [ ] 对文件引用解析做一次架构梳理，明确"文本中提到的路径"与"用户直接提供的路径"两条解析管道的边界
- [ ] 增加端到端测试，覆盖 CLI → API → DiscordBot → splitDiscordMessage 的完整链路
- [ ] 考虑在 Discord 发送接口中引入持久化队列，确保部分分片失败时可以重试或告警，而非仅返回失败

## 相关文档

- `bin/alma` - CLI 命令 `alma discord send` 与 DM 发送的日志输出和退出码修复
- `electron/channels/discord-bot.ts` - `sendMessage` / `sendMessageParts` / `sendMessageWithComponents` / `sendDM` 的分片逻辑
- `electron/channels/discord-bridge.ts` - `sendMessageDedup` / `sendMessagePartsDedup` 及 generation 完成、恢复、fallback 路径
- `electron/channels/discord-chunks.ts` - 新增的 `splitDiscordMessage` 分片函数（换行 > 空格 > 硬切，surrogate-safe，代码围栏重开）
- `electron/channels/discord-chunks.test.ts` - 分片逻辑测试
- `electron/channels/discord-bot.send.test.ts` - `sendMessageParts` 发送与失败场景测试，mock 类型修复
- `electron/server.ts` - `/api/discord/channels/:id/send` 端点返回结构（`messageIds` + `parts`）
- `src/lib/fileReference.ts` - 新增 `looksLikeAbsoluteFilePath`，修复带空格/方括号的外部文件解析
- `src/lib/fileReference.test.ts` - 带空格/方括号/非法字符的绝对路径测试用例