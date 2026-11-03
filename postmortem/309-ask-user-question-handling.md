# Postmortem: AskUserQuestion 未答复处理与显示修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-309 |
| **严重级别** | P2 - 中等（功能受损，无数据安全风险） |
| **影响范围** | 使用 iOS Alma 并通过 herdr 管理 Claude Code 会话的用户，在 Claude Code 发起 `AskUserQuestion` 时受影响 |
| **发生时间** | 2026-11-03 15:00 ~ 2026-11-03 15:16 |
| **持续时间** | 约 16 分钟（缺陷从引入到修复的实际持续时间可能更长） |
| **修复 Commits** | 2 个 |

## 事故描述

当 Claude Code 通过 `AskUserQuestion` 工具向用户提出问题时，herdr 仍将该 turn 报告为 `working` 或 `done`，而没有将其识别为需要用户介入的阻塞状态。其结果是 iOS 移动端不会展示问题横幅，也不会产生相关推送，用户无法及时看到并回答问题，任务在等待用户输入时静默停滞。

与此同时，即使部分场景下 iOS 端尝试通过解析终端屏幕来展示等待中的问题，也因 `AskUserQuestion` 界面通常带有预览面板、多问题标签等复杂布局，终端文本在横向和纵向上发生串扰：预览内容被读入选项标签，选项片段被截断或错位，问题横幅展示出乱码文本、错误标签甚至把预览内容当成了命令。

该问题属于功能缺陷，不涉及数据泄漏或安全问题，但会严重干扰用户与 Agent 的交互，可能导致用户在错误理解问题的情况下做出选择。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-03 15:00 | 修复 iOS 端展示：使用 transcript 中的结构化问题内容代替终端屏幕解析结果 | `6205a781` |
| 2026-11-03 15:16 | 修复 herdr 状态推断：未答复的 `AskUserQuestion` 应被识别为 `blocked` | `4c9b6c6c` |

## 根因分析

### 根因总结

| 问题 | 根因 | 影响 |
|------|------|------|
| 状态推断错误 | `claudeTurn` 只判断 `tool_use` 类型，不区分具体工具名 | `AskUserQuestion` 被当作普通工具调用，导致状态被报告为 `working` 或 `done` |
| 已有状态被无条件信任 | `HerdrCoreSource` 对已有 `t.status?.state` 直接跳过 transcript 校验 | herdr 上报的“假完成/假工作中”状态无法被纠正 |
| iOS 端依赖屏幕解析 | `AgentPromptBanner` 只从终端 ANSI 文本解析问题 | 复杂终端布局导致问题内容乱码、选项标签错误 |

---

### 问题 1: `claudeTurn` 不识别 `AskUserQuestion`

**文件**: `electron/herdr/core-status.ts`

**问题**：

`claudeTurn` 在解析 Claude Code transcript 时，只关心 assistant 消息中是否存在 `tool_use` 类型 block，只要存在任何工具调用，就统一返回 `{ state: 'working', toolPending: true }`。它没有读取 `tool_use` 的 `name`，因此无法区分普通工具调用和会暂停 turn、等待用户回答的 `AskUserQuestion`。

```typescript
// 问题代码
type Block = { type?: string; text?: string };

// ...

if (j.type === 'assistant') {
    const kinds = blocks(message.content).map(b => b.type);
    if (kinds.includes('tool_use')) return { state: 'working', toolPending: true };
    // ...
}
```

**修复**：

增加 `name` 字段读取，并在发现 `AskUserQuestion` 时返回 `asks: true`。新增的 `asks` 字段专门表示“当前待处理调用是向用户提出的问题，Agent 正在等待用户答复”。

```typescript
// 修复代码
type Block = { type?: string; text?: string; name?: string };

export interface Turn {
    state: TurnState;
    /** A tool call has been made and its result hasn't come: it runs, or waits to be allowed. */
    toolPending: boolean;
    /**
     * The pending call is a question for the person (Claude Code's
     * AskUserQuestion): the agent waits on them whatever else reports it done.
     */
    asks?: boolean;
}

if (j.type === 'assistant') {
    const kinds = blocks(message.content).map(b => b.type);
    if (kinds.includes('tool_use')) {
        const asks = blocks(message.content).some(b => b.type === 'tool_use' && b.name === 'AskUserQuestion');
        return { state: 'working', toolPending: true, ...(asks ? { asks } : {}) };
    }
    // ...
}
```

同时新增了单元测试，明确验证“未答复的问题会等待用户，直到答案到达”：

```typescript
it('knows a question waits on the person until its answer comes', () => {
    const ask = assistant('tool_use', { type: 'text', text: 'One question.' }, { type: 'tool_use', name: 'AskUserQuestion', id: 'q1' });
    expect(claudeTurn(j(user('design it'), ask))).toEqual({ state: 'working', toolPending: true, asks: true });
    expect(claudeTurn(j(user('design it'), ask, user([{ type: 'tool_result', tool_use_id: 'q1', content: 'Dark' }])))?.asks).toBeUndefined();
});
```

---

### 问题 2: `HerdrCoreSource` 无条件信任已有状态，无法纠正“假完成”

**文件**: `electron/herdr/core-source.ts`

**问题**：

`HerdrCoreSource` 在遍历 terminal 时，原逻辑只要 `t.status?.state` 存在就直接跳过该 terminal，不再读取 transcript 做任何推断。也就是说，一旦 herdr 上报了一个状态，即使是错误的 `done` 或 `working`，也不会被检查和纠正。

```typescript
// 问题代码
for (const t of terminals) {
    if (t.status?.state || !(t.state === 'live' || t.state === undefined)) continue;

    const agent = this.agentOf(t);
    const read = agent ? TURN_READERS[agent] : undefined;
    const session = agent && read ? this.sessionOf(t, agent) : null;
    // ...
    let state: string = entry.turn.state;
    if (state === 'done' && mtime < this.startedAt) state = 'idle';
    // A tool that hasn't answered for a moment may be waiting to be allowed.
    if (state === 'working' && entry.turn.toolPending && now - mtime > 1_500) {
        this.readScreen(t.address);
        if (this.asking.get(t.address)) state = 'blocked';
    } else this.asking.delete(t.address);
    // ...
}
```

**修复**：

新逻辑不再无条件跳过。对于 Claude Code，即使已有上报状态，也会在 transcript 中发现未答复的 `AskUserQuestion` 时将状态纠正为 `blocked`，并更新 `t.status`，使该状态变化能够向下游推送。

```typescript
// 修复代码
for (const t of terminals) {
    if (!(t.state === 'live' || t.state === undefined)) continue;

    // A status hc reports stands, except that a Claude Code question
    // still unanswered in the transcript waits on the person: hc
    // has called such a turn done, and the phone never asked.
    const reported = t.status?.state;
    if (reported && (reported === 'blocked' || this.agentOf(t) !== 'claude')) continue;

    // ...
    let state: string = entry.turn.state;
    if (state === 'done' && mtime < this.startedAt) state = 'idle';
    if (entry.turn.asks) state = 'blocked';
    else if (state === 'working' && entry.turn.toolPending && now - mtime > 1_500) {
        this.readScreen(t.address);
        if (this.asking.get(t.address)) state = 'blocked';
    } else this.asking.delete(t.address);

    // ...
    if (reported) {
        if (!entry.turn.asks) {
            entry.state = null;
            continue;
        }
        if (entry.state !== 'blocked') {
            entry.state = 'blocked';
            entry.since = now;
        }
        t.status = { ...t.status, state: 'blocked' };
        t.status_ms = entry.since;
        continue;
    }
}
```

---

### 问题 3: hub 的 `paneExtras` 缺少 pane 上下文，无法为普通 herdr pane 补充状态

**文件**: `electron/herdr/hub.ts`, `electron/herdr/index.ts`

**问题**：

`HerdrHub` 的 `paneExtras` 只提供 `paneId`，无法访问 pane 自身的 session、cwd、agent 等信息。因此即使想要根据 transcript 纠正某个 pane 的状态，也找不到对应 session 文件。

```typescript
// 问题代码
private paneExtras: ((paneId: string) => Record<string, unknown> | undefined) | null = null;

// ...
const more = extras(p.pane_id);
```

**修复**：

`paneExtras` 现在接收完整的 pane 对象，从而可以在生成 extras 时读取 `agent_session`、`foreground_cwd` 等字段，并通过 `asksPerson` 检查 transcript 中是否还有未答复的 `AskUserQuestion`。

```typescript
// 修复代码
private paneExtras: ((paneId: string, pane: Record<string, unknown>) => Record<string, unknown> | undefined) | null = null;

// ...
const panes = (raw.panes as SnapPane[]).map(p => {
    const more = extras(p.pane_id, p as unknown as Record<string, unknown>);
    return more ? { ...p, ...more } : p;
});
```

在 `HerdrService` 中，`setPaneExtras` 现在同时注入 `turn_title` 和 `agent_status`：

```typescript
// 问题代码
this.hub.setPaneExtras(id => {
    const title = this.paneTurns.get(id);
    return title ? { turn_title: title } : undefined;
});

// 修复代码
this.hub.setPaneExtras((id, pane) => {
    const title = this.paneTurns.get(id);
    const asks = this.asksPerson(pane as unknown as PaneSession & { agent_status?: string | null });
    if (!title && !asks) return undefined;
    return { ...(title ? { turn_title: title } : {}), ...(asks ? { agent_status: 'blocked' } : {}) };
});
```

`asksPerson` 读取 Claude Code transcript，并通过 mtime 缓存结果：

```typescript
private asksPerson(p: PaneSession & { agent_status?: string | null }): boolean {
    if (isCoreId(p.pane_id) || p.agent !== 'claude' || p.agent_status === 'blocked') return false;
    const s = p.agent_session;
    if (s?.kind !== 'id' || !s.value) return false;

    const now = Date.now();
    let known = this.claudeFiles.get(s.value);
    if (!known || (!known.file && now - known.at > 30_000) || (known.file && !fs.existsSync(known.file))) {
        const cwd = p.foreground_cwd || p.cwd || undefined;
        known = { file: findClaudeTranscript(s.value, cwd) ?? findClaudeTranscript(s.value, cwd, undefined, claudeProcessConfigDirs()), at: now };
        this.claudeFiles.set(s.value, known);
    }

    if (!known.file) return false;

    let mtime: number;
    try {
        mtime = fs.statSync(known.file).mtimeMs;
    } catch {
        return false;
    }

    const seen = this.claudeTurns.get(known.file);
    if (seen?.mtime === mtime) return seen.asks;

    const asks = claudeTurn(tailLines(known.file))?.asks === true;
    this.claudeTurns.set(known.file, { mtime, asks });
    return asks;
}
```

---

### 问题 4: iOS 端依赖终端屏幕解析，导致问题内容乱码

**文件**: `ios-native/Alma/Agents/AgentPaneView.swift`, `ios-native/Alma/Agents/AgentScreen.swift`

**问题**：

`AgentPromptBanner` 只从终端屏幕文本中解析 `PendingPrompt`。当 `AskUserQuestion` 带有预览面板或多个问题时，终端屏幕是多列布局；逐行读取时，预览面板内容会混入选项标签，选项自身的文本也会被截断或串行。因此用户看到的是乱码片段，而不是 Agent 真正提出的问题。

```swift
// 问题代码
private struct AgentPromptBanner: View {
    let agents: AgentsModel
    let pane: HerdrPane
    @State private var prompt: PendingPrompt?
    // ...
    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                AgentStatusDot(status: .blocked)
                Text(prompt?.question ?? "Waiting for you")
                    .font(.subheadline.weight(.semibold))
                    .lineLimit(3)
                    .contentTransition(.interpolate)
                // ...
            }
            // ...
            Text(option.label)
                .multilineTextAlignment(.leading)
                .foregroundStyle(Theme.Text.primary)
        }
    }

    private func screen(to text: String) async {
        // ...
        screen = text
        let now = PendingPrompt.parse(ANSIText.strip(text))
        guard let now, now.isSameQuestion(as: seen) else {
            withAnimation(Motion.snappy) {
                prompt = now
                chosen = nil
            }
            Haptics.notify(.warning)
            return nil
        }
        if now != prompt { withAnimation(Motion.snappy) { prompt = now } }
        return now
    }
}
```

**修复**：

移动端现在从 transcript 中的工具调用里取得结构化的问题内容，并通过 `PendingPrompt.aligned(with:)` 将屏幕解析结果与 transcript 原文对齐。屏幕解析只保留“当前是哪个问题、光标位置、选中状态”等动态信息，最终展示给用户的标题、问题、选项和选项说明均来自 transcript。

```swift
// 修复代码
private struct AgentPromptBanner: View {
    let agents: AgentsModel
    let pane: HerdrPane
    /// The agent's tool calls still waiting, from its transcript: what the
    /// question says, word for word (`PendingPrompt.aligned`).
    var pending: [HerdrToolCall] = []
    /// The question as read off the screen.
    @State private var parsed: PendingPrompt?

    /// The question as shown and answered: the screen's, in the transcript's words.
    private var prompt: PendingPrompt? { parsed?.aligned(with: pending) }

    // ...
    Button { showScreen = true } label: {
        Image(systemName: "rectangle.and.text.magnifyingglass")
    }
    // ...
    VStack(alignment: .leading, spacing: 3) {
        Text(option.label).foregroundStyle(Theme.Text.primary)
        if let detail = option.detail {
            Text(detail)
                .font(.caption)
                .foregroundStyle(Theme.Text.secondary)
                .lineLimit(4)
        }
    }
    // ...
    let read = PendingPrompt.parse(ANSIText.strip(text))
    let now = read?.aligned(with: pending)
    guard let now, now.isSameQuestion(as: seen) else {
        withAnimation(Motion.snappy) {
            parsed = read
            chosen = nil
        }
        Haptics.notify(.warning)
        return nil
    }
    if read != parsed { withAnimation(Motion.snappy) { parsed = read } }
    return now
}
```

在 `AgentScreen.swift` 中，新增了 `Option.detail`、`header` 以及 `aligned` 方法，用于将屏幕读取结果与 transcript 中的 `AskUserQuestion` 工具调用进行匹配：

```swift
func aligned(with calls: [HerdrToolCall]) -> PendingPrompt {
    var out = self
    for call in calls.reversed() where call.name == "AskUserQuestion" {
        guard let questions = call.input["questions"]?.array else { continue }
        // Of a few questions, the one whose choices are on screen.
        var best: (score: Int, question: JSONValue)?
        for q in questions {
            let labels = (q["options"]?.array ?? []).map { $0["label"]?.string ?? "" }
            guard !labels.isEmpty, labels.count <= options.count else { continue }
            let score = zip(labels, options).filter { Self.sameStart($0, $1.label) }.count
            if score >= max(1, (labels.count + 1) / 2), score > (best?.score ?? 0) { best = (score, q) }
        }
        guard let best else { continue }
        let choices = best.question["options"]?.array ?? []
        for (i, choice) in choices.enumerated() {
            if let label = choice["label"]?.string { out.options[i].label = label }
            out.options[i].detail = choice["description"]?.string.flatMap { $0.isEmpty ? nil : $0 }
        }
        // Claude Code's own rows after them ("Type something", "Chat
        // about this"): the column the panel beside them starts at goes.
        for i in choices.count..<options.count { out.options[i].label = Self.ownColumn(options[i].label) }
        if let question = best.question["question"]?.string { out.question = question }
        out.header = best.question["header"]?.string
        // What the screen showed above it was the panel, not a command.
        out.context = nil
        return out
    }
    // A command waiting for permission: the call has it whole.
    if var context, let seen = context.command.map(Self.squeezed), !seen.isEmpty {
        for call in calls.reversed() where call.name == "Bash" {
            guard let command = call.string("command") else { continue }
            let whole = Self.squeezed(command)
            let n = min(24, seen.count, whole.count)
            guard n >= 4, seen.prefix(n) == whole.prefix(n) else { continue }
            context.command = command
            if let description = call.string("description"), !description.isEmpty { context.detail = [description] }
            out.context = context
            break
        }
    }
    return out
}
```

---

## 修复事故的 Commits

| Commit | 日期 | 描述 |
|--------|------|------|
| `6205a781` | 2026-11-03 15:00 | fix(ios): 用 transcript 中的结构化问题内容代替终端屏幕解析，修复问题横幅乱码 |
| `4c9b6c6c` | 2026-11-03 15:16 | fix(herdr): 未答复的 `AskUserQuestion` 现在会被识别为阻塞状态，使手机端展示并推送问题 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **问题不可见** | 严重 | Agent 等待用户回答时，iOS 端不展示问题横幅，用户无法及时响应 |
| **任务停滞** | 严重 | 用户在不知情的情况下，Claude Code 会话一直等待回答 |
| **内容错乱** | 高 | 终端预览面板文本串行到选项标签，显示为乱码片段或错误命令 |
| **误导性选择** | 高 | 用户可能在错误的选项标签或说明下做出决策 |
| **推送缺失** | 高 | 未答复的问题不触发向手机端的状态变更推送 |
| **交互体验下降** | 中 | 多问题场景下无法准确辨认当前问题 |

## 经验教训

### 1. 状态推断必须区分工具名，而不是仅判断工具调用类型

`tool_use` 是所有工具调用的统一类型，但其中 `AskUserQuestion`、权限请求、Bash 权限等都会让 turn 进入等待状态。必须读取 `tool_use.name` 并将不同交互工具映射到正确状态，而不是把所有 `tool_use` 都视为普通的 `working`。

**行动项**：枚举所有可能暂停 turn、等待用户输入的 Claude Code 工具，在 `claudeTurn` 中明确建模其状态，并为每个工具编写单元测试。

### 2. 展示层应优先使用结构化事件源，终端解析仅作兜底

终端屏幕文本是多列布局，解析结果容易错位。transcript 中的工具调用包含问题、选项、说明等结构化信息，忠实且稳定。UI 展示应优先基于结构化事件源，屏幕解析只用于补充动态位置、光标和选中状态。

**行动项**：建立 `HerdrToolCall` 与 iOS 展示层之间的数据契约，减少 `PendingPrompt.parse` 对问题内容本身的依赖；仅在结构化数据缺失时使用屏幕解析。

### 3. 上游状态可能出错，下游需要具备纠正能力

本次事故中，herdr 上报了错误的 `done`/`working` 状态，而原逻辑无条件信任该状态，导致问题被彻底隐藏。正确的做法是：对于可能存在的关键交互状态，下游应定期使用 transcript 等权威数据源进行校验和覆盖，并确保纠正后的状态能够继续向下游推送。

**行动项**：在 hub extras 层保留原始快照与修正层分离，确保所有状态变更（包括纠正）都能经过统一的推送管道；为“上游状态 + 本地 transcript 修正”的组合逻辑添加集成测试。

## 预防措施

### 短期

- [ ] 为 `claudeTurn` 增加 `AskUserQuestion`、`Bash` 权限、`TASK` 等交互式工具的状态识别测试
- [ ] 在 iOS 端添加 `PendingPrompt.aligned(with:)` 的单元测试，覆盖多问题、预览面板、Bash 权限等场景
- [ ] 增加 herdr 集成测试：验证 Claude Code 误报 `done` 但 transcript 存在未答复 `AskUserQuestion` 时，状态被纠正为 `blocked`
- [ ] 为 `asksPerson` 的 transcript 查找和 mtime 缓存逻辑添加日志，便于排查缓存未命中或 session 查找失败
- [ ] 回归测试 `AgentPromptBanner` 在 `pane.agentStatus == .blocked` 和 `asksPerson == true` 两种条件下都能正常显示

### 长期

- [ ] 将 herdr 的 turn 状态推断迁移到集中式状态机，统一处理 Claude Code、Codex 等多 agent 的 pending 行为
- [ ] 将 iOS 移动端 banner 的数据源逐步从终端解析迁移为结构化 transcript 工具调用
- [ ] 建立 herdr pane snapshot 与 iOS 端模型之间的跨平台契约测试
- [ ] 对终端 UI 解析逻辑建立模糊测试，覆盖多列、面板、ANSI 颜色和宽字符等复杂布局

## 相关文档

- `electron/herdr/core-source.ts` - 核心状态推断修正，避免信任错误的已有状态
- `electron/herdr/core-status.ts` - `claudeTurn` 解析，新增 `asks` 字段
- `electron/herdr/core-status.test.ts` - 新增 `AskUserQuestion` 未答复状态单元测试
- `electron/herdr/hub.ts` - `paneExtras` 注入 pane 完整上下文
- `electron/herdr/index.ts` - `asksPerson` 读取 transcript 并补充状态
- `ios-native/Alma/Agents/AgentPaneView.swift` - 问题横幅展示、`pendingCalls`、`asksPerson` 条件
- `ios-native/Alma/Agents/AgentScreen.swift` - `PendingPrompt.aligned(with:)` 结构化对齐逻辑
- `ios-native/AlmaTests/AgentScreenTests.swift` - 新增 `PendingPrompt` 对齐与选项详情测试