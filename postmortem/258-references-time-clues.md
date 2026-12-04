# Postmortem: 时间线索引用处理

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-258 |
| **严重级别** | P2 - 中等 (功能正确性问题) |
| **影响范围** | 所有使用时间线索引用功能的用户，尤其是依赖自然语言日期/时间解析和包含 @date 芯片的对话 |
| **发生时间** | 2026-09-19 15:57 ~ 2026-09-19 16:24 |
| **持续时间** | 约 27 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

用户在使用时间线索引用功能时，系统原来的时间表达式解析基于固定正则语法，无法正确理解多样化的自然语言时间表达，导致以下问题：

1. **自然语言时间表达识别错误或缺失**：中文的“周一”被忽略、“大后天”被误读为“后天”，英文的“next Friday”完全不可见；
2. **日期芯片重复解析**：物化的 @date 芯片被当作普通文本扫描，一个 `@今天` 芯片产生多达 5 条时间线索行（标签、范围起止日期及 URI 中的日期），造成数据冗余和列表混乱；
3. **异步索引未统一处理 Promise**：`indexMessageTimeClues` 由同步改为异步后，部分调用点未正确处理返回的 Promise，可能产生未捕获的 rejection 或状态更新不可预期；
4. **时间线索对话框信息层级不清晰**：标签页与自定义范围按钮视觉割裂，日期范围标签不明确，线索表达式高亮样式不统一，页脚控件与标签栏形成视觉堆叠。

该问题影响所有使用时间线索功能的用户，尤其是使用中文、英文自然语言表达日期，以及包含内联 @date 芯片的对话或团队提及场景。修复通过引入工具模型读取时间表达、掩码内联引用 token、并重构对话框展示逻辑来解决。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-19 15:57 | fix(references): a date chip is one time clue, and the Time clues dialog reads as one voice | `40c823b3` |
| 2026-09-19 16:24 | feat(references): the tool model reads time expressions, the grammar is only the offline fallback | `0fc6068f` |

## 根因分析

### 问题 1: 固定正则语法无法解析复杂自然语言时间表达（核心问题）

**文件**: `electron/references/teamTimeClues.ts`、`src/lib/references/timeClues.ts`（旧版 `extractTimeClues`）

**问题**：旧的时间线索抽取完全依赖固定正则语法，无法覆盖自然语言中大量合理的时间表达。中文的“周一”这类星期表达被忽略；“大后天”被错误解析为“后天”；英文表达“next Friday”完全无法识别。这导致系统自动提取的日期线索缺失或错误，用户无法可靠地依赖该功能。

```typescript
// 旧实现（核心问题）：仅使用 extractTimeClues 以固定正则匹配日期表达
import { extractTimeClues } from '../../src/lib/references/timeClues';
// ...
const clues = extractTimeClues(text);
```

**修复**：引入工具模型读取时间表达，仅在无模型或调用失败时使用正则语法作为回退。模型在解析时携带发送锚点（本地日期、星期、时区），逐字输出每个表达及其指代日期；系统验证每个引用确实存在于原文中，并丢弃已知时区下无日期的剩余项（如时长、频率）。解析结果与使用的解析器一起存储。

```typescript
// 修复代码（electron/references/teamTimeClues.ts 中引入模型解析路径）
import { extractTimeClues, type TimeExpressionClue } from '../../src/lib/references/timeClues';
import { rememberTimeClueIndexState, timeClueIndexState, type TimeClueIndexResult, type TimeClueParser } from './timeClueState';
import { parseTimeCluesWithModel, timeClueModelAvailable } from './timeClueModel';

const stateKey = (postId: string) => `team:${postId}`;
const sourceHash = (post: TeamPostForClues, text: string, me: string | null, timeZone: string | null): string =>
    createHash('sha256')
        .update(JSON.stringify([text, post.timestamp, timeZone, post.role, me]))
        .digest('hex');

const inFlight = new Map<string, Promise<TimeClueIndexResult>>();
```

同时引入成本控制措施：每个消息版本只调用一次模型；小型进程内队列（2 个并行）；词法门控跳过“ok”和代码粘贴；成员重连追赶最多读取 20 条未读帖子，最新优先，已由模型读取过的帖子跳过。

### 问题 2: 索引函数异步化后调用点未统一处理 Promise

**文件**: `electron/database-sqlite.ts`、`electron/references/api.ts`

**问题**：`indexMessageTimeClues` 从同步函数改为异步函数后，多个调用点仍然按照同步方式调用，未添加 `await` 或错误处理。这会导致未捕获的 Promise rejection，或者索引操作在未完成时就被后续逻辑忽略，造成状态不一致。

```typescript
// 问题代码（database-sqlite.ts 中的旧调用方式）
if (isUserParticipation(result)) indexMessageTimeClues(this, result.id);
```

**修复**：在消息保存/更新等不需要等待索引完成的调用点，统一改为 `void ... .catch(() => {})` 以显式忽略异步结果并捕获错误；在 `api.ts` 中需要等待索引完成以广播变更的场景，改为 `await`。

```typescript
// 修复代码（database-sqlite.ts）
if (isUserParticipation(result)) void indexMessageTimeClues(this, result.id).catch(() => {});
```

```typescript
// 修复代码（electron/references/api.ts）
await indexMessageTimeClues(databaseService, result.messageId);
```

### 问题 3: 物化 @date 芯片被当作普通文本扫描，产生重复时间线索

**文件**: `electron/references/timeClues.ts`、`src/lib/references/timeCluePresentation.ts`、`src/components/references/TimeCluesEntry.tsx`

**问题**：当对话中存在物化的 @date 芯片（例如 `@[今天 · 2026-09-14 → 2026-09-15 exclusive](alma://date/2026-09-14..2026-09-15~Asia%2FShanghai)`）时，旧版扫描器将芯片的标签和 URI 都当作普通文本扫描。一个 `@今天` 芯片会扩展成多条时间线索行：标签本身、范围起止日期、以及 URI 中的日期被重复解析，最终产生 5 条重复行。

```typescript
// 问题行为（在测试中构造的旧数据示例）
// 一个 chip 可能产生：'今天 · 2026-09-14 → 2026-09-15 exclusive'，
// '2026-09-14'、'2026-09-15'，以及重复 URI 中的日期。
const stale = (expression: string, offset: number) =>
    JSON.stringify({ expression, date: '2026-09-14', endDate: null, time: null, offset, quote: `${chip} 2026-09-25 复盘` });
```

**修复**：`extractTimeClues` 现在在正则运行前屏蔽所有内联引用 token，将 date chip 视为一条范围线索；展示层从 chip 标签中剥离范围后缀。同时引入 `time_clue_repairs` 标记，首次调用 `readTimeClues` 时一次性重新读取旧数据，保留仍存在的已读回执。

```typescript
// 修复代码（electron/references/timeClues.ts 中新增 repairChipClues）
const chipCluesRepaired = new WeakSet<object>();
function repairChipClues(db: DatabaseService): void {
    const sqlite = db.getSqlite()!;
    if (chipCluesRepaired.has(sqlite)) return;
    chipCluesRepaired.add(sqlite);
    if (sqlite.prepare("SELECT 1 FROM time_clue_repairs WHERE name='chips'").get()) return;
    const rows = sqlite.prepare("SELECT DISTINCT message_id FROM message_time_clues WHERE clue LIKE '%](alma://%'").all() as Array<{ message_id: string }>;
    sqlite.transaction(() => {
        const remove = sqlite.prepare('DELETE FROM message_time_clues WHERE message_id=?');
        for (const { message_id } of rows) {
            remove.run(message_id);
            indexMessageTimeClues(db, message_id);
        }
        sqlite.prepare('DELETE FROM time_clue_seen WHERE clue_id NOT IN (SELECT id FROM message_time_clues)').run();
        sqlite.prepare("INSERT INTO time_clue_repairs(name) VALUES('chips')").run();
    })();
}
```

### 问题 4: 时间线索对话框的信息层级与交互不清晰

**文件**: `src/components/references/TimeCluesEntry.tsx`

**问题**：对话框顶部使用背景色块按钮组展示“今天/本周/下周”，自定义范围按钮与自然范围按钮视觉分离且语义不连贯；分组标题未包含星期；自定义范围激活时没有显示确切的日期范围；线索表达式使用背景高亮而非下划线；页脚堆叠了分页器、关于说明和标记已读，容易与标签栏形成双规则堆叠。

```tsx
// 问题代码（旧按钮组与高亮样式）
<div className="inline-flex rounded-lg bg-muted/60 p-1">
  {['today', 'this week', 'next week'].map(value => {
    const id = dateRangeId(naturalDateRange(value)!);
    return (
      <button
        key={value}
        type="button"
        aria-pressed={rangeId === id}
        onClick={() => {
          selectRange(id);
          setCustomOpen(false);
        }}
        className={cn(
          'rounded-md px-3 py-1.5 text-xs outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none',
          rangeId === id
            ? 'bg-background font-medium text-foreground shadow-sm'
            : 'text-muted-foreground hover:text-foreground'
        )}
      >
        {t(`timeClues.ranges.${value}`)}
      </button>
    );
  })}
</div>

// 表达式高亮
<mark className="rounded-[3px] bg-foreground/[0.08] px-1 py-px font-medium text-foreground">{excerpt.expression}</mark>
```

**修复**：改为下划线标签与自定义范围同行，自然范围与自定义范围统一为同一语音；自定义范围激活时显示日期文字；分组标题增加星期；线索表达式改为下划线样式；页脚改为纯文本，关于说明放在文字后，标记已读独立，避免与标签栏发生视觉规则堆叠。

```tsx
// 修复代码（自然范围与自定义范围同一行，下划线标签）
<div className="flex flex-wrap items-center gap-x-5 border-b border-border text-sm">
  {naturalRanges.map(({ value, id }) => (
    <button
      key={value}
      type="button"
      aria-pressed={rangeId === id}
      onClick={() => {
        selectRange(id);
        setCustomOpen(false);
      }}
      className={cn(
        '-mb-px border-b py-2 outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none',
        rangeId === id
          ? 'border-foreground font-medium text-foreground'
          : 'border-transparent text-muted-foreground hover:text-foreground'
      )}
    >
      {t(`timeClues.ranges.${value}`)}
    </button>
  ))}
  <button
    type="button"
    aria-expanded={customOpen}
    aria-pressed={customRange}
    onClick={() => {
      setDraftStart(range.startDate);
      setDraftEnd(shiftCalendarDate(range.endDate, -1));
    }}
    // ...
  >
    {rangeLabel}
  </button>
</div>

// 表达式下划线
<mark className="bg-transparent font-medium text-foreground underline decoration-foreground/30 decoration-1 underline-offset-4">
  {excerpt.expression}
</mark>
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `40c823b3` | fix(references): a date chip is one time clue, and the Time clues dialog reads as one voice |
| `0fc6068f` | feat(references): the tool model reads time expressions, the grammar is only the offline fallback |

（按实际时间戳排序：`40c823b3` 先于 `0fc6068f`，两者在同一天内完成。）

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **功能正确性** | 高 | 自然语言时间表达被忽略或误读（“周一”、“大后天”、“next Friday”等） |
| **数据冗余** | 中 | 日期芯片产生 5 条重复时间线索行，污染时间线索列表 |
| **用户体验** | 中 | 时间线索对话框的标签不清、自定义范围不明确、页脚堆叠 |
| **潜在稳定性** | 低 | 异步索引未统一错误处理，可能产生未捕获的 Promise rejection |
| **数据回执** | 中 | 旧数据修复需要保证已读回执不丢失，否则用户需重新标记已读 |

## 经验教训

### 1. 不要用固定规则解析自然语言，尤其是日期/时间表达式

自然语言表达极具多样性，固定正则无法覆盖所有用户输入。应当采用模型或语义解析，并保留正则规则作为降级回退。

**行动项**：对需要理解自然语言的功能，引入 LLM 或专用 NLU 模块，并设计明确的降级路径；建立日期/时间表达解析的基准数据集，持续监控准确率。

### 2. 异步化必须同步审查所有调用点

将同步函数改为异步时，所有调用方都需要适配，否则可能留下未处理的 Promise，导致不可预测的错误或静默失败。

**行动项**：建立 ESLint 规则或类型检查，防止未处理的 Promise；在变更同步 API 时使用依赖分析工具审计所有调用点。

### 3. 富文本/特殊 token 应避免被普通文本扫描

内联引用、芯片等结构化 token 不应被当作普通文本解析。解析前需先掩码或单独处理，避免产生重复或错误的时间线索。

**行动项**：在解析管线中增加预处理层，统一识别并掩码内联 token；为已有数据提供一次性修复迁移，并确保已读回执等用户状态不丢失。

### 4. UI 信息层级和“同一声音”原则

对话框内的筛选控件应保持一致的交互和视觉，避免不同控件堆叠出歧义。自定义范围应在激活时明确显示日期范围，所有相关控件应作为一个整体朗读和呈现。

**行动项**：组件评审时检查对话框的视觉层级和标签语义；遵循单一职责，确保页脚文字不会与标签栏产生视觉冲突。

## 预防措施

### 短期

- [ ] 添加覆盖自然语言时间表达回归测试，包括中英文混合、相对日期、日期芯片场景
- [ ] 审查所有 `indexMessageTimeClues` 调用点，确认异步处理正确
- [ ] 验证 `time_clue_repairs` 迁移不会丢失已读回执
- [ ] 更新时间线索对话框的视觉回归测试

### 长期

- [ ] 将时间线索解析完全迁移到工具模型，并建立模型输出验证机制
- [ ] 建立解析管线的预处理和 token 掩码规范，避免结构化 token 被误扫描
- [ ] 引入更严格的 TypeScript Promise 检查，防止未处理异步
- [ ] 建立日期/时间表达解析的评估数据集，持续监控准确率

## 相关文档

- `electron/database-sqlite.ts` - 消息保存/更新时的时间线索索引调用点异步适配
- `electron/references/api.ts` - 参考 API 路由中时间线索索引等待
- `electron/references/teamTimeClues.etest.ts` - 团队提及时间线索的异步测试与模型回退场景
- `electron/references/teamTimeClues.ts` - 团队消息时间线索索引实现，模型解析与去重
- `electron/references/timeClueModel.test.ts` - 时间线索模型解析测试
- `electron/references/timeClueModel.ts` - 时间线索工具模型封装
- `electron/references/timeClueState.ts` - 时间线索索引状态存储（源哈希、解析器）
- `electron/references/timeClues.etest.ts` - 时间线索真实 SQLite 及芯片修复测试
- `electron/references/timeClues.ts` - 时间线索存储与修复逻辑（chip 修复、已读回执）
- `electron/server.ts` - 服务端路由及时间线索相关处理
- `src/lib/references/timeClues.ts` - 前端共享的时间线索抽取逻辑
- `src/lib/references/timeCluePresentation.ts` - 时间线索展示（剥离范围后缀）
- `src/lib/references/timeCluePresentation.test.ts` - 展示逻辑测试
- `src/lib/references/timeClues.test.ts` - 前端时间线索单元测试
- `src/components/references/TimeCluesEntry.tsx` - 时间线索对话框 UI 组件
- `src/locales/en.json` - 英文文案
- `src/locales/ja.json` - 日文文案
- `src/locales/zh.json` - 中文文案