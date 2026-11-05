# Postmortem: 个人代理对话修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-336 |
| **严重级别** | P2 - 一般（功能正确性/工作流归属性问题） |
| **影响范围** | 使用个人代理（personal agent）主对话的用户；尤其是：在 AI 生成期间发送新消息的用户，以及让主对话执行构建、git 写入或发布操作的用户 |
| **发生时间** | 2026-11-05 21:39 ~ 21:42 (+0800) |
| **持续时间** | 约 3 分钟（两次修复提交的间隔） |
| **修复 Commits** | 2 个 |

## 事故描述

个人代理在对话正确性方面存在两个缺陷：

1. **回复引用错位**：当用户在一个 turn 执行期间发送新消息时，系统会将这条中途消息交给 side reply 和后台 run 单独处理。但当被打断的原 turn 结束后，`pickReplyTarget` 沿消息路径向前查找“最近的用户请求”时，没有跳过这些已经被单独处理的消息，导致原 turn 的回答引用了中途消息，而不是引用真正启动该 turn 的消息。用户看到的现象是：第一条消息看起来从未被回答，而第二条消息的上下文关系混乱。

2. **主对话编码工作未交给 herdr**：虽然主对话上下文提示中要求“编码工作总是交给 herdr”，但 `PersonalAgent.gate` 对主对话这类非后台 turn 直接放行，并且没有对 Bash 命令进行语义分类，导致个人代理可以在主对话及其 dispatched runs 中直接执行 `./gradlew assembleRelease`、`git commit/push/tag`、`gh release create` 等构建、git 写入和发布操作。这些工作没有进入 herdr，用户无法在 herdr 中查看、接管或审计这些编码/发布行为。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-05 21:39 | 修复主对话编码工作未交给 herdr 的问题，增加 Bash 运行时拦截 | `f1cda171` |
| 2026-11-05 21:42 | 修复被打断 turn 的回答引用中途消息的问题 | `e79da784` |

## 根因分析

### 问题 1: `pickReplyTarget` 回溯时未排除“已被旁路处理”的中途用户消息

**文件**: `electron/personal/replyTarget.ts`

**问题**：`pickReplyTarget` 在 `opts.before` 指定回答消息之前反向扫描消息路径，只要遇到 `isUserRequest(path[i])` 就将其作为回答目标。它没有考虑一个用户请求可能带有 `personalBusy` 或 `personalDispatch` 元数据，表示该消息已经在运行中的原 turn 之外被单独处理。因此，如果用户在 turn 运行中又发了一条被单独处理的消息，反向扫描会先碰到这条中途消息，导致原 turn 的回答误引用了它，而不是引用启动该 turn 的消息。

```typescript
// 问题代码（约第 92 行）
for (let i = at - 1; i >= 0; i--) {
    if (isUserRequest(path[i])) {
        target = i;
        break;
    }
}
```

**修复**：新增 `isHandledApart` 辅助函数，并在选择目标时跳过此类消息。这样被打断的原 turn 的回答仍指向启动它的消息；而中途消息的 side reply / background run 仍然通过显式 `to` / `always` 引用该消息。

```typescript
// 新增辅助函数
function isHandledApart(row: PathRow): boolean {
    const meta = (row.metadata ?? {}) as Record<string, unknown>;
    return typeof meta.personalDispatch === 'string' || meta.personalBusy === true;
}

// 修复后的目标选择
for (let i = at - 1; i >= 0; i--) {
    if (isUserRequest(path[i]) && !isHandledApart(path[i])) {
        target = i;
        break;
    }
}
```

新增测试覆盖了关键场景：

```typescript
it('the interrupted turn answers the message that started it, not one sent mid-turn and handled on its own', () => {
    const a = user('uA', '查一下磁盘和内存');
    const b = user('uB', '另外：Downloads 里最大的 3 个文件', { steering: true, personalBusy: true, personalDispatch: 'r1' });
    const path = [a, b, bot('s', '好，我另开一个任务'), bot('aA', '磁盘剩 71G')];
    expect(pickReplyTarget(path, 'main', { before: 'aA' })?.messageId).toBe('uA');
    // ...
});
```

### 问题 2: 主对话缺少编码工作运行时拦截，`gate` 对非后台 turn 直接放行

**文件**: `electron/personal/personalAgent.ts`、`electron/personal/policy.ts`

**问题**：原来的 `PersonalAgent.gate` 第一行包含 `!this.isBackgroundTurn(ctx.threadId, ctx.source)` 短路条件。对于主对话 thread，`isBackgroundTurn` 为 false，因此所有工具调用都会直接返回 `null`（放行），不会进入预算检查、权限门控或任何策略判断。同时，策略层也缺少针对编码类命令（构建、git 写、发布）的分类和阻断文案。因此，即便提示词要求“编码工作交给 herdr”，也没有运行时强制力。

```typescript
// 问题代码（约第 476 行）
async gate(toolName: string, input: unknown, ctx: { threadId?: string; source?: string }): Promise<string | null> {
    if (!this.host || !ctx.threadId || !this.isBackgroundTurn(ctx.threadId, ctx.source)) return null;
    this.noteStep(ctx.threadId, toolName, input);
    // ...
}
```

**修复**：拆分门控逻辑，先检查基础条件，再插入 `codingGate` 对主对话和其 dispatched runs 的 Bash 命令进行拦截；只有不涉及编码工作的问题，才继续走原有的后台 turn 门控。

```typescript
// 修复后
async gate(toolName: string, input: unknown, ctx: { threadId?: string; source?: string }): Promise<string | null> {
    if (!this.host || !ctx.threadId) return null;
    const coding = this.codingGate(toolName, input, ctx.threadId);
    if (coding) return coding;
    if (!this.isBackgroundTurn(ctx.threadId, ctx.source)) return null;
    this.noteStep(ctx.threadId, toolName, input);
    // ...
}

// 新增编码工作门控
private codingGate(toolName: string, input: unknown, threadId: string): string | null {
    if (toolName !== 'Bash') return null;
    const s = this.settings();
    const personal = (!!s.threadId && threadId === s.threadId) || !!this.host?.threadMetadata(threadId)?.personalRun;
    if (!personal) return null;
    const command = stringField(input, 'command') ?? '';
    if (command.includes(DIRECT_CODING_MARKER)) return null;
    const kind = codingCommandKind(command);
    return kind ? codingWorkBlockText(command, kind) : null;
}
```

在 `policy.ts` 中新增命令分类与阻断文案。分类器会先剥离引号文本和 heredoc 内容，避免误判“交给 herdr 的任务内容”；然后将命令拆分为 shell 段，识别 `gradlew`、`xcodebuild`、`electron-builder`、`npm/pnpm/yarn/bun run build`、`cargo/go/swift build`、`git commit/push/rebase/merge/tag/worktree add`、`gh release/pr create` 等写操作。读操作（`git log/diff/show`、`rg`、`ls`、`cat` 等）正常放行。

```typescript
// 关键新增函数（policy.ts）
export const DIRECT_CODING_MARKER = 'ALMA_USER_SAID_DIRECT=1';

function shellSegments(command: string): string[] {
    const s = command
        .replace(/<<-?\s*(['"]?)(\w+)\1[^\n]*\n[\s\S]*?\n\s*\2(?=\s|$)/g, ' ')
        .replace(/'[^']*'/g, "''")
        .replace(/"(?:[^"\\]|\\.)*"/g, '""');
    return s
        .split(/\|\||&&|\$\(|[;|&\n`()]/)
        .map(x => x.trim())
        .filter(Boolean);
}

export function codingCommandKind(command: string): 'build' | 'git' | 'release' | null {
    for (const seg of shellSegments(command)) {
        const kind = segmentKind(seg);
        if (kind) return kind;
    }
    return null;
}

export function codingWorkBlockText(command: string, kind: 'build' | 'git' | 'release'): string {
    // 返回阻断说明，指导 agent 使用 `alma herdr new ...` 交接任务
}
```

同时，`mainThreadContextText` 也增加了一条明确规则：“Coding work always goes to herdr”，用于强化主对话上下文中的行为预期。

## 修复方案

- 在回复目标回溯中跳过 `personalBusy` / `personalDispatch` 标记的中途消息，确保原 turn 回答正确归因。
- 在 `PersonalAgent.gate` 中增加 `codingGate`，只对 personal 主对话和 personalRun 的 Bash 命令生效；`ALMA_USER_SAID_DIRECT=1` 作为用户明确要求时的单个命令白名单标记。
- 在 `policy.ts` 中实现 shell 段解析和编码命令分类，阻断构建、git 写、发布操作，并通过阻断文案引导代理使用 `alma herdr new` 交接任务。
- 在主对话 prompt 中强化“编码工作交给 herdr”的规则。

## 引起事故的 Commits

| 问题 | 根因 |
|------|------|
| 初始回复目标逻辑 | `pickReplyTarget` 反向扫描时未排除已单独处理的中途用户消息 |
| 初始门控策略 | `gate` 对非后台 turn 短路放行，且缺少编码命令分类与运行时阻断 |

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `f1cda171` | fix(personal): hand coding work to herdr, block builds/git writes/releases in the main conversation |
| `e79da784` | fix(personal): the interrupted turn's answer quotes its own message, not one sent mid-turn |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **对话语义错乱** | 中 | 被打断 turn 的回答引用中途消息，原请求看似从未被回答 |
| **工作流不可见** | 高 | 构建、git 写入、发布未进入 herdr，用户无法查看或接管 |
| **安全与审计风险** | 中高 | 主对话可直接执行 `git commit/push/tag`、`gh release create` 等操作，绕过 herdr 的可见性和工作记录 |
| **用户困惑** | 低 | 消息回复关系错误，需要用户自行推测上下文 |

## 经验教训

### 1. 对话上下文推断必须显式建模“已被旁路处理”的消息

不能简单假设“最近的用户请求就是当前回答对应的问题”。当系统允许在 turn 运行期间插入并被 side reply / background run 单独处理的消息时，这类消息必须从“尚未回答的请求”回溯扫描中排除。

**行动项**: 审查所有基于消息路径扫描的回复目标或上下文推断逻辑，增加对 `personalBusy`、`personalDispatch` 等元数据的过滤和回归测试。

### 2. 提示词规则不能替代运行时强制

仅靠主对话上下文中的提示词无法保证模型遵守“编码工作交给 herdr”的规则。高风险操作必须在工具调用层进行拦截，而不是依赖模型自觉。

**行动项**: 对编码、发布、git 写等高风险工具调用增加 `gate` 级运行时分类与阻断；定期更新命令分类器测试，防止新的命令模式绕过。

### 3. 并发/打断场景需要专门测试

个人代理的打断、side reply、后台 run 是复杂的并发交互。本次修复增加了手测场景，但这类问题很容易在后续重构中回归。

**行动项**: 为 `pickReplyTarget` 和 `codingGate` 增加覆盖 mid-turn message、personalBusy、personalDispatch、dispatched run 的单元测试，并考虑 E2E 覆盖。

## 预防措施

### 短期

- [ ] 增加 `pickReplyTarget` 对 `personalBusy` / `personalDispatch` 消息的专测，覆盖 side reply 与 background run 组合
- [ ] 审计所有 `PersonalAgent.gate` 入口，确认 `codingGate` 覆盖主对话及 dispatched runs
- [ ] 为被阻断的编码命令增加日志/统计，观察误报与漏报
- [ ] 增加 E2E 场景：主对话中执行 `gradlew assembleRelease`、`git push`、`gh release create` 必须被阻断，并返回 herdr 交接提示

### 长期

- [ ] 将编码工作策略从命令字符串匹配升级为结构化工具策略/权限系统，支持工作区绑定
- [ ] 将回复目标选择从启发式扫描重构为显式的 message/run 关联 ID，避免依赖消息顺序和元数据猜测
- [ ] 建立个人代理对话正确性的集成测试矩阵，覆盖 mid-turn message、side reply、background run、dispatch run 等交叉场景

## 相关文档

- `electron/personal/replyTarget.ts` - 回复目标选择逻辑，跳过已被旁路处理的消息
- `electron/personal/replyTarget.test.ts` - 回复目标选择单元测试，增加打断场景
- `electron/personal/personalAgent.ts` - 个人代理门控逻辑，增加编码工作拦截
- `electron/personal/personalAgent.test.ts` - 个人代理门控与编码命令测试
- `electron/personal/policy.ts` - 编码命令分类、阻断文案、主线程上下文提示