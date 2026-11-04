# Postmortem: herdr聊天会话状态修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-325 |
| **严重级别** | P1 - 高（会话状态与 UI 不一致） |
| **影响范围** | 使用 iOS 原生 Alma 聊天缓存启动、以及使用 herdr Electron 端 Claude/Codex 会话跟随功能的用户 |
| **发生时间** | 2026-11-04 17:21（修复提交时间，缺陷可能此前已存在） |
| **持续时间** | 两个修复提交间隔约 1 秒，属于同批次修复；缺陷实际影响时间更长 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故修复了 herdr 聊天会话状态在不同平台上出现的两类明显不一致问题。

第一个问题发生在 iOS 原生端。用户从缓存启动聊天时，如果第一次后端拉取失败（通常是隧道尚未就绪），原有逻辑会直接结束轮询循环。结果聊天页面虽然来自缓存，但后续 agent 仍在继续运行，UI 却永久停留在旧页面上，表现为“一直加载中”或“内容不再更新”。这与桌面端每 2 秒重试一次的行为不一致。

第二个问题发生在 Electron 端 herdr 的 Claude 和 Codex 会话发现逻辑中。对于 Claude 会话，当用户执行 `/clear` 或 `/resume` 后，pane 中的 Claude 已经移动到新会话，但聊天视图仍停留在旧 transcript 上。尤其是 Alma 在本次运行中没有命名过该会话时——例如 Alma 重启后，或该会话名来自 hook——只要旧会话存在 transcript，就会被长期信任为 hook 的结论，导致 pane 永远不会跟随 Claude 进入新会话。此外，Codex rollout 文件在写入过程中被读取时，可能只读到约 20KB 首行的一部分，该文件会被永久缓存为“不可读”，导致线程永远无法被命名。

整体表现为：用户看到聊天内容与会话实际状态脱节，无法正确跟踪 agent 的当前会话。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-04 17:21:50 | 修复 Claude/Codex 会话跟随与 rollout 半写读取问题 | `e0926018` |
| 2026-11-04 17:21:51 | 修复 iOS 首次拉取失败后聊天永久停留在缓存页的问题 | `60621a14` |

两个修复提交在同一批次内完成，提交时间间隔约 1 秒。

## 根因分析

### 问题 1: iOS 首次拉取失败后直接退出轮询循环

**文件**: `ios-native/Alma/Agents/AgentsModel.swift`

**问题**：聊天模型在异步循环中等待阶段变为 `.ready`。当首次加载失败（例如隧道仍在启动中）时，`phase != .ready`，旧的 `guard` 直接 `return`，结束了整个外层循环。此后再也不会重试，用户只能看到缓存页面，而 agent 仍在后台继续运行，造成 UI 冻结。

**修复**：将“未 ready 即退出”改为“未 ready 时等待 2 秒后继续循环”，与桌面端行为保持一致。

```swift
// 问题代码
guard phase == .ready else { return }
```

```swift
// 修复代码
// A first load that failed (the tunnel still coming up) left the
// page from the cache on screen: ending here froze the chat on
// that old page while the agent went on (Discord: jplay0647).
guard phase == .ready else {
    try? await Task.sleep(for: .seconds(2))
    continue
}
```

### 问题 2: Claude 会话发现器过度信任 transcript 存在性，未再核对实际进程

**文件**: `electron/herdr/claude-session.ts`、`electron/herdr/index.ts`

**问题**：`ClaudeSessionFinder.candidate()` 此前判断一个 pane 是否值得检查时，只要命名会话存在 transcript，就认为该结论可信，直接返回 `false`，不再继续查找。这在 Alma 重启后尤其危险：Alma 在重启前命名的会话与 hook 命名的会话无法区分，旧会话又有 transcript，因此 pane 永远留在旧 transcript 上，即使 Claude 已经通过 `/clear` 或 `/resume` 迁移到新会话。

**修复**：候选判断不再只看 transcript 是否存在，而是结合实时 Claude 进程（来自 pid 文件）和 transcript 最后写入时间。只有在“某会话中仍有 Claude 在运行”或“命名会话根本没有 transcript”时才继续检查。同时，在最终决定移动 pane 时，增加写入时间比较，避免把 pane 移回一个它已经离开的旧会话。

```typescript
// 问题代码
private candidate(p: UnnamedPane, dirs: string[] | null, now: number): boolean {
    const value = p.agent_session?.value;
    if (!value || this.named.get(p.pane_id) === value) return true;
    const at = this.checkedAt.get(p.pane_id) ?? 0;
    if (now - at < RECHECK_MS) return false;
    this.checkedAt.set(p.pane_id, now);
    return !!dirs && !this.deps.transcriptExists(value, p.foreground_cwd || p.cwd || undefined, dirs);
}
```

```typescript
// 修复代码
private candidate(p: UnnamedPane, dirs: string[], live: LiveClaude[], now: number): boolean {
    const value = p.agent_session?.value;
    if (!value || this.named.get(p.pane_id) === value) return true;
    const at = this.checkedAt.get(p.pane_id) ?? 0;
    if (now - at < RECHECK_MS) return false;
    this.checkedAt.set(p.pane_id, now);
    // A session some Claude is in, with its transcript, is herdr's word.
    return !live.some(s => s.id === value) || this.written(value, p, dirs) === null;
}
```

在最终给出新会话前，增加了针对历史命名会话的时间校验：

```typescript
// 问题代码
for (const p of candidates) {
    const id = byPid.get(p.pane_id);
    if (id && id !== p.agent_session?.value) give(p.pane_id, id);
}
```

```typescript
// 修复代码
for (const p of candidates) {
    const id = byPid.get(p.pane_id);
    const value = p.agent_session?.value;
    if (!id || id === value) continue;
    if (value && this.named.get(p.pane_id) !== value) {
        // Not Alma's own naming: moved on only to a session written
        // since, never back to one the pane's Claude left.
        const was = this.written(value, p, dirs);
        const is = this.written(id, p, dirs);
        if (was !== null && (is === null || is < was)) continue;
    }
    give(p.pane_id, id);
}
```

相应的依赖接口也由“是否存在 transcript”改为“返回 transcript 最后写入时间”：

```typescript
// 问题代码
transcriptExists(sessionId: string, cwd: string | undefined, configDirs: string[]): boolean;
```

```typescript
// 修复代码
transcriptWritten(sessionId: string, cwd: string | undefined, configDirs: string[]): number | null;
```

在 `electron/herdr/index.ts` 中，原先只返回布尔值的适配逻辑改为读取文件的 `mtimeMs`：

```typescript
// 问题代码
transcriptExists: (id, cwd, dirs) => findClaudeTranscript(id, cwd, os.homedir(), dirs) !== null,
```

```typescript
// 修复代码
transcriptWritten: (id, cwd, dirs) => {
    const file = findClaudeTranscript(id, cwd, os.homedir(), dirs);
    try {
        return file ? fs.statSync(file).mtimeMs : null;
    } catch {
        return null;
    }
},
```

### 问题 3: Codex rollout 文件半写入读取被永久缓存为不可读

**文件**: `electron/herdr/codex-session.ts`

**问题**：`CodexSessionFinder.meta()` 原先使用 `this.metas.has(file)` 判断是否已经读取过。一旦某次 `readMeta(file)` 因文件正写到一半而返回 `null`，该 `null` 会被永久缓存在 `metas` 中。此后即使文件已经写完整，也不会重新读取，导致该线程永远不会被命名。

Codex 的 rollout 首行约有 20KB，写入不是一个原子操作。因此在某一时刻读取时，可能只读到不完整内容，解析失败并返回 `null`。

**修复**：将缓存值类型从 `Rollout | null` 改为 `Rollout | number`。当读取失败时，缓存当时的文件大小；只有文件大小发生变化时才重新尝试读取。避免“一次读取失败导致永久不可读”。

```typescript
// 问题代码
private metas = new Map<string, Rollout | null>();

private meta(file: string): Rollout | null {
    if (!this.metas.has(file)) this.metas.set(file, readMeta(file));
    return this.metas.get(file) ?? null;
}
```

```typescript
// 修复代码
private metas = new Map<string, Rollout | number>();

private meta(file: string): Rollout | null {
    const known = this.metas.get(file);
    if (known !== undefined && typeof known !== 'number') return known;
    // Codex writes the ~20KB first line in pieces: one read mid-write must
    // not hide the thread for good, so an unreadable rollout is read again
    // once it grows.
    let size: number;
    try {
        size = fs.statSync(file).size;
    } catch {
        return null;
    }
    if (known === size) return null;
    const meta = readMeta(file);
    this.metas.set(file, meta ?? size);
    return meta;
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `60621a14` | fix(herdr): iOS chat keeps loading after a failed first fetch |
| `e0926018` | fix(herdr): the chat follows the pane's agent to its new session |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **UI 与 agent 状态脱节** | 高 | iOS 首次加载失败后聊天停留在缓存旧页面，agent 继续运行，用户无法看到最新内容 |
| **会话跟随失败** | 高 | Claude pane 执行 `/clear`、`/resume` 后，聊天视图仍停留在旧 transcript；Alma 重启后尤其明显 |
| **线程无法命名** | 中 | Codex rollout 半写入期间被读取后，线程可能永远无法命名 |
| **用户困惑与上下文丢失** | 中 | 会话名、transcript 和实际运行进程不一致，用户可能误判当前所在会话 |
| **平台行为不一致** | 低 | iOS 端不重试，而桌面端每 2 秒重试，表现不一致 |

## 经验教训

### 1. 临时性失败不能结束异步跟随循环

iOS 端聊天首次加载失败往往是临时性故障（如隧道尚未启动）。在异步循环中使用 `guard ... else { return }` 会把临时故障变成永久失败，导致 UI 冻结。

**行动项**: 审查所有异步 streaming/follow 循环中的 `return` 退出路径，确认临时性错误采用退避重试，只有不可恢复错误才终止循环。

### 2. 缓存“存在性”布尔值容易掩盖状态变化

Claude 会话发现原先依赖 `transcriptExists` 布尔值，Codex 则缓存 `null` 表示不可读。布尔值或一次性 null 缓存无法反映文件后续变化。更可靠的做法是缓存可观察的状态，如文件 mtime、文件大小，并在变化时重新计算。

**行动项**: 将依赖文件/外部状态存在性的缓存改为基于 mtime、size 等可变化指标的缓存；避免永久缓存 `null` 或 `false`。

### 3. 会话跟随必须以实时进程信息为准，而不能只凭历史命名

Claude pane 的会话发现逻辑曾信任历史命名会话，只要有 transcript 就不再核对。实际上 pane 可能已经离开该会话，历史命名不能作为最终事实。

**行动项**: 会话发现器应以 pid 文件、实时进程和最近写入时间作为决策依据；历史命名只作为提示，不能替代实时状态。

### 4. 非原子文件写入需要差异化读取

Codex rollout 文件不是一次性原子写入。读取到半写入内容是正常现象，不能将“暂时不可解析”当成“永久不可读”。

**行动项**: 对可能非原子写入的文件，增加基于文件大小变化的重新读取机制，或引入短暂 TTL。

## 预防措施

### 短期

- [ ] 为 iOS 首次加载失败场景增加回归测试，验证 2 秒退避重试行为
- [ ] 为 Claude 会话发现器增加 Alma 重启后仍能跟随 `/clear`、`/resume` 新会话的回归测试
- [ ] 为 Codex rollout 半写入读取增加“文件增长后重新读取”的回归测试
- [ ] 审查所有 `Map<string, null>` 或 `Map<string, boolean>` 缓存，评估是否可能永久缓存无效状态

### 长期

- [ ] 统一 iOS 与桌面端的聊天加载/重试状态机，消除平台行为差异
- [ ] 将会话发现逻辑中的布尔存在性判断改为基于 mtime、size 的状态变化判断
- [ ] 为 herdr 建立会话状态一致性 E2E 测试，覆盖 `/clear`、`/resume`、Alma 重启、rollout 半写入等场景
- [ ] 引入更明确的状态机或状态快照，便于可视化 pane 的当前会话与 transcript 之间的跟随关系

## 相关文档

- `ios-native/Alma/Agents/AgentsModel.swift` - iOS 端聊天加载与重试循环
- `electron/herdr/claude-session.ts` - Claude 会话发现器及候选/跟随逻辑
- `electron/herdr/claude-session.test.ts` - Claude 会话发现器回归测试
- `electron/herdr/codex-session.ts` - Codex rollout 元数据读取与缓存
- `electron/herdr/codex-session.test.ts` - Codex rollout 半写入重读测试
- `electron/herdr/index.ts` - `transcriptWritten` 依赖注入适配，提供文件 mtime 信息