# Postmortem: Herdr.app Claude 会话发现与自动化输入修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-303 |
| **严重级别** | P2 - 中等（功能缺陷 / 自动化体验受损） |
| **影响范围** | 使用 Herdr.app 查看或操作 Claude/其他编码 agent 的用户；尤其通过 `npx` / `bunx` / `pnpm` 等启动、使用自定义 `CLAUDE_CONFIG_DIR` 或原生版本路径运行 Claude 的用户；以及通过 `pane.send_keys` / `pane.send_text` 进行自动化输入的用户 |
| **发生时间** | 2026-11-02 00:02:06 ~ 00:09:18 (+0800) |
| **持续时间** | 约 7 分钟（两个修复提交间隔） |
| **修复 Commits** | 2 个 |

## 事故描述

Herdr.app 在定位 Claude Code 会话时，过度依赖“前台进程名直接叫 `claude`”以及固定目录 `~/.claude/sessions/<pid>.json`。一旦 Claude 通过 `npx -y @anthropic-ai/claude-code`、`node claude.js`、shell 包装脚本、或禁用默认配置目录的 `CLAUDE_CONFIG_DIR` 启动，Herdr.app 就无法把 pane 与真实的 Claude 会话关联起来。表现为 pane 中**没有消息卡片**、会话信息空白。

同时，Herdr.app 的自动化输入存在时序和状态问题：

1. **Enter 延迟**：`terminal.keys` 会等待约 3 秒的输入静默期，而手机刚输入的文本被计入该静默期，导致用户在输入消息后按 Enter、或在回答问题后按 Enter 会卡住。
2. **done 状态不清除**：一个已完成的 agent 在 Herdr.app 中被查看后，仍然显示 `done`，而不是旧 herdr 中聚焦 pane 之后的 `idle`。
3. **错误码不兼容**：向 blocked 状态的 agent 发送 prompt 时，返回的是 hc 的 `blocked` 错误码，而不是旧 herdr 的 `agent_blocked`，破坏 API 兼容性。

这些问题导致 Claude 会话展示失败、自动化输入体验差，并对依赖旧 herdr 错误语义的上层调用方造成破坏。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-02 00:02:06 | 修复 Herdr.app pane 输入后立即按 Enter 的延迟；已完成的 agent 一旦被查看后显示为 idle；blocked agent 的 prompt 错误码映射为 `agent_blocked` | `e296d6c9` |
| 2026-11-02 00:09:18 | 修复 Claude 会话发现：识别包装进程和 `npx` 等启动器、发现多个配置目录下的 Claude 会话、按进程祖先关系匹配终端 | `ea09308e` |

## 根因分析

### 问题 1: `coreAgentOf` 只能识别前两个参数中“直接叫 agent 名”的进程

**文件**: `electron/herdr/core-snapshot.ts`

**问题**：`coreAgentOf` 只检查 `argv` 的前两个元素，且只要遇到不是 runtime 的可执行文件就立即停止。对于 `npx -y @anthropic-ai/claude-code` 这类命令，第一个参数通常是 `npx`，因此识别失败；对于包名形式 `@anthropic-ai/claude-code`，由于 basename 被取成包名，不在 `AGENTS` 集合中，也无法识别。此外，Claude Code 原生安装路径类似 `~/.local/share/claude/versions/<version>/claude`，basename 是版本号，同样无法命中。

```typescript
// 问题代码
for (const arg of argv.slice(0, 2)) {
    const base = path.basename(arg).replace(/\.(js|mjs|cjs|exe)$/, '');
    if (AGENTS.has(base)) return base;
    if (!RUNTIMES.has(base)) break;
}
return null;
```

**修复**：扩大扫描范围到前 6 个参数，跳过选项参数；识别 Claude 原生版本路径；识别 `npx`、`bunx`、`pnpm` 等启动器和包名；只有既不是 runtime 也不是 launcher 的陌生参数才中断。

```typescript
// 修复代码
const AGENTS = new Set(['claude', 'codex', 'pi', 'opencode', 'gemini', 'amp', 'droid', 'cursor-agent', 'qwen', 'kimi', 'goose', 'crush']);
const RUNTIMES = new Set(['node', 'bun', 'deno', 'python', 'python3']);
/** What runs a package by name, and their subcommands that do. */
const LAUNCHERS = new Set(['npx', 'bunx', 'pnpx', 'pnpm', 'yarn', 'dlx', 'exec', 'x']);
const PACKAGES: Record<string, string> = {
    '@anthropic-ai/claude-code': 'claude',
    '@openai/codex': 'codex',
    '@mariozechner/pi-coding-agent': 'pi',
    '@google/gemini-cli': 'gemini',
    'opencode-ai': 'opencode',
};

for (const arg of argv.slice(0, 6)) {
    if (arg.startsWith('-')) continue;
    // Claude Code's native install: ~/.local/share/claude/versions/<version>.
    if (/[\\/]claude[\\/]versions[\\/][^\\/]+$/.test(arg)) return 'claude';
    const pkg = arg.replace(/(?<=.)@[^/@]*$/, '');
    if (PACKAGES[pkg]) return PACKAGES[pkg];
    const base = path.basename(arg).replace(/\.(js|mjs|cjs|exe)$/, '');
    if (AGENTS.has(base)) return base;
    if (!RUNTIMES.has(base) && !LAUNCHERS.has(base)) break;
}
return null;
```

### 问题 2: Claude 会话文件查找只固定在 `~/.claude/sessions`

**文件**: `electron/herdr/core-source.ts`

**问题**：旧 `claudeSession(pid)` 只读取 `~/.claude/sessions/<pid>.json`。如果用户通过 `CLAUDE_CONFIG_DIR` 指定了其他配置目录，或通过自定义 `HOME` 启动 Claude，会话文件不在 `~/.claude` 下，就会找不到会话。此外，缓存键只有 pid，不同配置目录之间的文件可能互相覆盖。

```typescript
// 问题代码
private claudeSession(pid: number): string | null {
    if (!pid) return null;
    const file = path.join(this.home, '.claude', 'sessions', `${pid}.json`);
    try {
        const mtime = fs.statSync(file).mtimeMs;
        const cached = this.claudeFiles.get(pid);
        if (cached?.mtime === mtime) return cached.id;
        const j = JSON.parse(fs.readFileSync(file, 'utf8')) as { sessionId?: unknown; pid?: unknown };
        const id = typeof j.sessionId === 'string' && /^[\w-]{8,}$/.test(j.sessionId) ? j.sessionId : null;
        this.claudeFiles.set(pid, { mtime, id });
        return id;
    } catch {
        return null;
    }
}
```

**修复**：引入 `claudeDirs()`，依次检查 `CLAUDE_CONFIG_DIR`、`~/.claude` 以及正在运行的 Claude 进程使用的配置目录；缓存键改为完整文件路径，避免不同目录之间串数据。

```typescript
// 修复代码
private claudeDirs(): string[] {
    const extra = this.options.claudeConfigDirs ? this.options.claudeConfigDirs() : this.processClaudeDirs;
    return [...new Set([process.env.CLAUDE_CONFIG_DIR, path.join(this.home, '.claude'), ...extra].filter((d): d is string => !!d))];
}

private claudeSession(pid: number): { id: string; cwd: string | null } | null {
    if (!pid) return null;
    for (const dir of this.claudeDirs()) {
        const file = path.join(dir, 'sessions', `${pid}.json`);
        try {
            const mtime = fs.statSync(file).mtimeMs;
            const cached = this.claudeFiles.get(file);
            if (cached?.mtime === mtime) {
                if (cached.session) return cached.session;
                continue;
            }
            const j = JSON.parse(fs.readFileSync(file, 'utf8')) as { sessionId?: unknown; cwd?: unknown };
            const id = typeof j.sessionId === 'string' && /^[\w-]{8,}$/.test(j.sessionId) ? j.sessionId : null;
            const session = id ? { id, cwd: typeof j.cwd === 'string' ? j.cwd : null } : null;
            this.claudeFiles.set(file, { mtime, session });
            if (session) return session;
        } catch {
            /* none here, or being rewritten */
        }
    }
    return null;
}
```

### 问题 3: 缺少进程祖先匹配，终端与包装进程后的 Claude 无法关联

**文件**: `electron/herdr/core-source.ts`

**问题**：旧的 `findClaudeByFolder` 只通过“前台 pid 直接对应的会话文件”以及“工作目录相同的唯一活 Claude”来猜测会话。一旦前台进程是 `npx`、shell wrapper、或 Windows 上围绕 `claude.exe` 的 shell，前台 pid 本身没有会话文件，且基于文件夹的猜测并不可靠，就无法正确绑定。

```typescript
// 问题代码
private findClaudeByFolder(terminals: CoreTerminal[]): void {
    this.claudeByFolder.clear();
    const claudes = terminals.filter(...);
    const direct = new Set(claudes.map(t => this.claudeSession(...)).filter(Boolean));
    const missing = claudes.filter(t => !this.claudeSession(...));
    if (missing.length === 0) return;
    const dir = path.join(this.home, '.claude', 'sessions');
    ...
    const fits = new Map(missing.map(t => [t.address, live.filter(s => s.cwd === samePath(t.foreground?.cwd || t.cwd || ''))] as const));
    for (const [address, list] of fits) {
        if (list.length !== 1) continue;
        const id = list[0].id;
        if ([...fits].some(([other, l]) => other !== address && l.some(s => s.id === id))) continue;
        this.claudeByFolder.set(address, id);
    }
}
```

**修复**：新增进程树支持：通过 `ps -A -o pid=,ppid=` 获取父进程关系，在终端的前台 pid/pid 下查找最近的活 Claude 进程。先按进程祖先确定会话；只有在无法确定且文件夹匹配唯一时才使用旧的 cwd 猜测。

```typescript
// 修复代码
private findClaudeSessions(terminals: CoreTerminal[]): void {
    this.claudeFound.clear();
    const claudes = terminals.filter(t => ... && coreAgentOf(t) === 'claude');
    const missing = claudes.filter(t => !this.claudeSession(t.foreground?.pid ?? t.pid ?? 0));
    if (missing.length === 0) return;
    this.refreshProcesses();
    const direct = new Set(claudes.map(t => this.claudeSession(...).id).filter(Boolean));
    const live = [...this.liveClaudes()].filter(([, s]) => !direct.has(s.id));
    const taken = new Set<string>();

    // Under the terminal's processes: certain, where ps can say.
    for (const t of missing) {
        const roots = [t.foreground?.pid, t.pid].filter(...);
        let best = null;
        for (const [pid, s] of live) {
            const depth = this.depthUnder(pid, roots);
            if (depth !== null && (!best || depth < best.depth)) best = { id: s.id, depth };
        }
        if (best && !taken.has(best.id)) {
            this.claudeFound.set(t.address, best.id);
            taken.add(best.id);
        }
    }

    // By folder: a guess, so only where it can't be anyone else's.
    const rest = missing.filter(t => !this.claudeFound.has(t.address));
    const free = live.filter(([, s]) => !taken.has(s.id) && s.cwd).map(([, s]) => ({ id: s.id, cwd: samePath(s.cwd!) }));
    const fits = new Map(rest.map(t => [t.address, free.filter(s => s.cwd === samePath(t.foreground?.cwd || t.cwd || ''))] as const));
    ...
}
```

### 问题 4: `pane.send_keys` 将固定字节按键交给 hc 的 `terminal.keys`，触发约 3 秒静默等待

**文件**: `electron/herdr/core-source.ts`

**问题**：`herdr-core` 的 `terminal.keys` 会在“没人输入约 3 秒”后才发送按键，而手机刚输入的文本也被视为输入，因此输入消息后立刻按 Enter、或回答问题后按 Enter 会卡住约 3 秒。旧代码对所有按键都走 `terminal.keys`。

```typescript
// 问题代码
case 'pane.send_keys':
    return this.client.call('terminal.keys', { terminal: pane, keys: params.keys ?? [] }, timeoutMs);

case 'pane.send_text': {
    const t = await this.terminal(pane);
    await this.client.type(pane, String(params.text ?? ''), { cols: t.cols ?? 80, rows: t.rows ?? 24 });
    return { ok: true };
}
```

**修复**：为在每种键盘模式下字节表示固定的按键（如 Enter、Tab、Backspace、Esc、Space、Ctrl+字母）增加 `rawKeys()`；当 typing 刚刚发生时，直接以字节形式发送到终端，避免 hc 的静默等待。方向键等仍需经过 `terminal.keys`，因为其编码受光标键模式影响。

```typescript
// 修复代码
const RAW_KEYS: Record<string, string> = {
    enter: '\r',
    tab: '\t',
    backspace: '\x7f',
    esc: '\x1b',
    escape: '\x1b',
    space: ' ',
    'shift+tab': '\x1b[Z',
};
const TYPED_RECENTLY_MS = 4_000;

case 'pane.send_keys': {
    const raw = Date.now() - (this.typedAt.get(pane) ?? 0) < TYPED_RECENTLY_MS ? rawKeys(params.keys) : null;
    if (raw === null) return this.client.call('terminal.keys', { terminal: pane, keys: params.keys ?? [] }, timeoutMs);
    const t = await this.terminal(pane);
    await this.client.type(pane, raw, { cols: t.cols ?? 80, rows: t.rows ?? 24 });
    // hc counts these bytes as typing too.
    this.typedAt.set(pane, Date.now());
    return { ok: true };
}

case 'pane.send_text': {
    const t = await this.terminal(pane);
    await this.client.type(pane, String(params.text ?? ''), { cols: t.cols ?? 80, rows: t.rows ?? 24 });
    this.typedAt.set(pane, Date.now());
    return { ok: true };
}
```

### 问题 5: 已完成的 agent 在 Herdr.app 中被查看后没有清除 `done` 状态

**文件**: `electron/herdr/core-snapshot.ts`、`electron/herdr/core-source.ts`

**问题**：旧 `coreStatusOf` 对 `done` / `error` 永远返回 `done`。旧 herdr 中聚焦 pane 会将 agent 状态变为 `idle`，而 Herdr.app 通过 `view.json` 记录“已查看”的 attention 信息，却没有被用于状态计算，导致完成后的 agent 仍然显示为 `done`。

```typescript
// 问题代码
export function coreStatusOf(t: CoreTerminal, agent: string | null): string {
    switch (t.status?.state) {
        case 'blocked':
            return 'blocked';
        case 'working':
            return 'working';
        case 'done':
        case 'error':
            return 'done';
        case 'idle':
            return 'idle';
    }
    ...
}
```

**修复**：为 `CoreTerminal` 增加 `status_ms` 字段；`coreSnapshot` 接收已查看终端集合；当状态为 `done`/`error` 且已被 Herdr.app 查看时返回 `idle`。同时，`snapshot()` 读取 `view.json` 的 `attention` 与 mtime，只有在“查看记录晚于状态变化时间”时才认为已查看。

```typescript
// 修复代码
export interface CoreTerminal {
    ...
    /** When the status last changed. */
    status_ms?: number | null;
}

export function coreStatusOf(t: CoreTerminal, agent: string | null, seen = false): string {
    switch (t.status?.state) {
        case 'blocked':
            return 'blocked';
        case 'working':
            return 'working';
        case 'done':
        case 'error':
            // Looked at in Herdr.app: what focusing it does in the old herdr.
            return seen ? 'idle' : 'done';
        case 'idle':
            return 'idle';
    }
    ...
}
```

### 问题 6: `agent.prompt` 错误码不兼容旧 herdr

**文件**: `electron/herdr/core-source.ts`

**问题**：向 blocked 状态的 agent 发送 prompt 时，旧代码直接透传 `terminal.send` 的结果。若 hc 返回 `blocked` 错误码，上层 Herdr.app 收到的是 `blocked`，而旧 herdr 在此场景下返回 `agent_blocked`，导致 API 语义不一致。

```typescript
// 问题代码
case 'agent.prompt': {
    const target = String(params.target ?? '');
    const address = this.started.get(target) ?? fromCoreId(target);
    return this.client.call('terminal.send', { terminal: address, text: String(params.text ?? '') }, timeoutMs);
}
```

**修复**：捕获 `HerdrRpcError` 且错误码为 `blocked` 的错误，重新抛出为 `agent_blocked`，保持与旧 herdr 的兼容。

```typescript
// 修复代码
case 'agent.prompt': {
    const target = String(params.target ?? '');
    const address = this.started.get(target) ?? fromCoreId(target);
    try {
        return await this.client.call('terminal.send', { terminal: address, text: String(params.text ?? '') }, timeoutMs);
    } catch (err) {
        // The old herdr's code for an agent waiting on its own question.
        if (err instanceof HerdrRpcError && err.code === 'blocked') throw new HerdrRpcError('agent_blocked', err.message);
        throw err;
    }
}
```

## 复现步骤

1. 使用 `npx -y @anthropic-ai/claude-code` 启动 Claude Code，并在 Herdr.app 中打开对应 pane。
2. 观察：pane 中没有消息卡片，会话 ID 未关联。
3. 或设置 `CLAUDE_CONFIG_DIR=/tmp/claude-config` 启动 Claude，同样出现空白会话。
4. 使用手机通过 `pane.send_text` 向 pane 输入一段文本，然后立即调用 `pane.send_keys` 发送 Enter。
5. 观察：Enter 发送延迟约 3 秒。
6. 等待一个 agent 完成，在 Herdr.app 中查看该 pane。
7. 观察：状态仍显示为 `done`，而不是 `idle`。
8. 向处于 blocked 状态的 agent 发送 prompt，上层收到错误码 `blocked`，而旧 herdr 返回 `agent_blocked`。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `e296d6c9` | 修复 Herdr.app pane 在输入后立即按 Enter 的延迟；已完成的 agent 被查看后显示为 idle；blocked agent 的 prompt 错误码映射为 `agent_blocked` |
| `ea09308e` | 修复 Herdr.app Claude 会话发现：识别包装进程与 `npx` 等启动器、支持多配置目录、按进程祖先关系匹配终端 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **会话不显示 / 消息卡片缺失** | 高 | 通过 `npx`、包装脚本或非 `~/.claude` 配置目录启动的 Claude 无法关联会话，pane 中没有消息卡片 |
| **自动化输入延迟** | 中 | 文本输入后立即发送 Enter 会卡住约 3 秒，影响移动端自动化体验 |
| **状态显示不准确** | 低 | 已完成的 agent 被查看后仍显示 `done`，不会变为 `idle` |
| **API 兼容性破坏** | 低 | blocked agent 的 prompt 错误码为 `blocked`，依赖旧 `agent_blocked` 的调用方会失败 |
| **会话错误绑定风险** | 中 | 旧逻辑仅按工作目录猜测会话，在包装进程下可能绑定错误或无法绑定 |

## 经验教训

### 1. 进程识别不能依赖可执行文件名和固定目录

Claude 等 agent 可以通过包装器、包运行器、shell 脚本或版本化二进制路径启动。识别必须解析参数列表、识别启动器与包名，并读取实际的配置目录来源。

**行动项**: 为 `coreAgentOf` 增加常见启动器、包名和原生版本路径的单元测试；定期审查新增 coding agent 的启动方式。

### 2. 底层按键 API 存在时序语义，自动化输入需要区分固定字节按键与模式相关按键

`terminal.keys` 会等待静默期，适合需要终端状态解释的按键；固定字节按键应直接写入，避免无意义延迟。需要记录 pane 最近输入时间。

**行动项**: 维护 `typedAt` 状态并在 `pane.send_text` / `pane.send_keys` 中记录；增加 `rawKeys` 的边界测试。

### 3. 缓存键必须反映数据的完整来源路径

旧 `claudeFiles` 以 pid 作为缓存键，无法区分来自不同配置目录的会话文件。切换为完整文件路径缓存后，才能避免多个目录之间的缓存污染。

**行动项**: 审查所有基于 pid 的缓存，确认是否需要将文件路径纳入键。

### 4. 兼容旧客户端行为及错误码需要显式映射

Herdr.app 依赖旧 herdr 的 `agent_blocked` 错误码和 `seen` 后状态清除行为。新实现直接透传底层错误会破坏上层契约。

**行动项**: 为 HerdrCoreSource 增加旧 herdr 行为契约测试，确保错误码和状态生命周期与旧实现一致。

## 预防措施

### 短期

- [ ] 为 `coreAgentOf` 添加 `npx` / `bunx` / `pnpm` / 包名 / 原生版本路径的测试用例
- [ ] 为 `claudeDirs` 和多配置目录会话查找添加 fixture 测试
- [ ] 为 `rawKeys` 和 `pane.send_keys` 最近输入窗口添加单元测试
- [ ] 为 `agent_blocked` 错误码映射添加契约测试
- [ ] 在 `findClaudeSessions` 中增加进程祖先匹配与文件夹回退的测试

### 长期

- [ ] 将进程树、配置目录扫描和会话发现抽象为独立服务，避免在快照路径中堆积逻辑
- [ ] 建立 Herdr.app 的 E2E 测试，覆盖包装进程、自定义 `CLAUDE_CONFIG_DIR`、移动端自动化输入、agent 完成后状态清除等场景
- [ ] 增加对运行中 Claude 进程配置目录的缓存与刷新机制，避免频繁调用外部命令
- [ ] 建立 terminal 输入路径的统一抽象，区分“字节输入”和“按键语义输入”，并对延迟行为文档化

## 相关文档

- `electron/herdr/core-snapshot.ts` - agent 识别、`status_ms`、`coreStatusOf` 的 seen 状态、快照签名扩展
- `electron/herdr/core-source.ts` - Claude 会话发现、进程树匹配、多配置目录、raw 按键发送、错误码映射
- `electron/herdr/core.test.ts` - 新增测试覆盖 `rawKeys`、`seenTerminals`、`agent_blocked`、Enter 延迟等
- `electron/herdr/transcript.ts` - `claudeProcessConfigDirsAsync`，用于获取运行中 Claude 进程的配置目录