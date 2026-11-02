# Postmortem: herdr 聊天功能修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-305 |
| **严重级别** | P2 - 中等（聊天展示与 Claude 会话识别缺陷） |
| **影响范围** | 使用 herdr 聊天视图查看 Claude Code 会话的用户；尤其受影响的场景：使用 `/skills`、`/context`、`/model` 等斜杠命令；配置了自定义 `CLAUDE_CONFIG_DIR`；工作目录存在符号链接；同一目录同时运行多个 Claude 实例；会话经历 `/clear` 切换 |
| **发生时间** | 2026-11-02 18:59:57 ~ 2026-11-02 18:59:59 |
| **持续时间** | 约 2 秒（两个修复提交的时间间隔；用户可见缺陷实际持续时间更早，未单独记录起始点） |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故由两个相互独立但都指向聊天视图“看不到、看不对”的问题组成：

1. **斜杠命令在聊天中无痕**。Claude Code 2.1 将其自身执行的 `/skills`、`/context`、`/model` 等命令及其输出写成 `system` 类型的 `local_command` 记录，而 herdr 的 transcript 解析器只处理带 `"message"` 的记录，导致这些命令和输出在聊天中完全消失（Discord: lazyeo）。`/status`、`/cost`、`/help` 只会显示在终端上，聊天里不仅没有输出，甚至没有任何“该命令只在终端显示”的提示。更糟的是，空聊天视图在 agent 实际已经工作时，仍错误地声称 agent 没有写任何内容。

2. **Claude 会话识别失败**。聊天视图有时会说 Claude 没有写任何内容，但终端明明已经显示很长的回复（Discord: sunset3279）。根因是 herdr 无法判断某个 pane 正在哪个 Claude 会话中：旧实现只读取 `~/.claude`，忽略了 `CLAUDE_CONFIG_DIR` 和其他运行中 Claude 使用的配置目录；路径比较使用字符串而不是真实路径，导致 `/tmp` 与 `/private/tmp` 这类符号链接路径无法匹配；同一目录有多个 Claude 实例时无法区分；`/clear` 之后 session 发生变化，旧会话名不会更新。

这两个问题导致用户无法信任聊天视图，聊天记录缺失或指向错误会话，严重影响 herdr 作为 Claude Code 聊天界面的核心可用性。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-02 18:59:57 | fix(herdr): the chat finds the Claude session in more setups | `c81bc9a7` |
| 2026-11-02 18:59:59 | fix(herdr): slash commands like /skills and /status show in the chat | `ae282f2d` |

两个修复提交在极短时间内连续合入，说明两个问题在定位后同时修复。

## 根因分析

综合根因是 herdr 对外部 Claude Code 行为的两个硬编码假设失效：transcript 格式只考虑 `user`/`assistant` 消息，session 文件仅存在于 `~/.claude` 且工作目录用字符串直接匹配。随着 Claude Code 2.1 的行为变化和用户环境的多样化，这些假设不再成立。

### 问题 1: Transcript 解析器忽略 Claude Code 2.1 的 `local_command` 系统记录

**文件**: `electron/herdr/transcript.ts`

**问题**：Claude Code 2.1 将自身运行的斜杠命令及其输出写为 `system` 记录，子类型为 `local_command`，没有 `message` 字段。旧解析逻辑第一道过滤就要求记录中必须包含 `"message"`，否则直接跳过；后续过滤条件还要求 `type` 必须是 `user` 或 `assistant`，因此 `system` 的 `local_command` 记录被双重排除。

```typescript
// 问题代码
if (!queued && !recap && line.indexOf('"message"') < 0) continue;
...
if (!e || (e.isSidechain && !this.sidechain) || e.isMeta ||
    (e.type !== 'user' && e.type !== 'assistant')) continue;
```

**修复**：在初始过滤中额外放行 `local_command`，并在类型过滤前将其交给 `userItems` 处理。这样 Claude Code 2.1 的新记录格式与旧版本的用户记录格式最终走到同一套命令解析逻辑。

```typescript
// 修复代码
const command = line.indexOf('"local_command"') >= 0;
if (!queued && !recap && !command && line.indexOf('"message"') < 0) continue;
...
if (command && e?.type === 'system' && e.subtype === 'local_command' && !e.isSidechain && !e.isMeta) {
    if (typeof e.content === 'string') out.push(...userItems(e.uuid ?? '', e.timestamp || undefined, e.content, []));
    continue;
}
```

### 问题 2: 斜杠命令和输出的解析逻辑不完整，前端缺少专用 UI

**文件**: `electron/herdr/transcript.ts`, `src/components/herdr/ChatItems.tsx`

**问题**：旧 `singleUserItem` 将命令名和输出都作为普通 notice 处理，没有区分“用户输入的命令”和“命令输出”。更重要的是，ANSI 颜色清理正则只覆盖一小部分控制序列，Claude Code 2.1 输出的 OSC 超链接（`\x1b]8;;...\x1b\\`）等无法被移除，聊天中会出现 `link` 等残留文本。前端也没有“命令气泡 + 输出块”的呈现方式，无法表达“该命令只在终端显示”这类提示。

```typescript
// 问题代码（electron/herdr/transcript.ts）
function singleUserItem(id, time, text, images) {
    let m = RE_COMMAND_NAME.exec(text);
    if (m) {
        let cmd = m[1].trim();
        const args = RE_COMMAND_ARGS.exec(text);
        if (args && args[1].trim()) cmd += ' ' + args[1].trim();
        return { id, kind: 'notice', time, text: cmd };
    }
    m = RE_COMMAND_OUT.exec(text);
    if (m) {
        const out = m[1].replace(RE_ANSI, '').trim();
        return out ? { id, kind: 'notice', time, text: truncate(out, 2000) } : null;
    }
    ...
}

// 旧 ANSI 清理正则只能匹配有限的控制序列
const RE_ANSI = /\x1b\[[0-9;?]*[A-Za-z]/g;
```

**修复**：新增 `commandItems` 函数，对命令名和输出分别生成 `command: 'input'` 和 `command: 'output'` 条目；输出经过更完善的 ANSI 清理、换行归一化、行尾空格去除、空输出过滤。前端新增 `CommandBubble` 和 `CommandOutput` 组件：命令以圆角气泡展示；输出以紧凑等宽块展示，长输出可折叠；对只显示在终端的命令显示 `SquareTerminal` 图标和“显示屏幕”入口。

```typescript
// 修复代码（electron/herdr/transcript.ts）
function commandItems(id, time, text) {
    const name = RE_COMMAND_NAME.exec(text);
    const printed = RE_COMMAND_OUT.exec(text);
    if (!name && !printed) return null;
    const out: HerdrChatItem[] = [];
    if (name) {
        let cmd = name[1].trim();
        if (cmd && !cmd.startsWith('/')) cmd = '/' + cmd;
        const args = RE_COMMAND_ARGS.exec(text);
        if (args && args[1].trim()) cmd += ' ' + args[1].trim();
        if (cmd) out.push({ id, kind: 'notice', time, text: cmd, command: 'input' });
    }
    if (printed) {
        const body = printed[1]
            .replace(RE_ANSI, '')
            .replace(/\r\n?/g, '\n')
            .replace(/[ \t]+$/gm, '')
            .replace(/^\n+|\s+$/g, '');
        if (body.trim()) out.push({ id: out.length ? `${id}:out` : id, kind: 'notice', time, text: truncate(body, 8000), command: 'output' });
    }
    return out;
}

// 新的 ANSI 正则覆盖 OSC 超链接、SGR、模式切换等
const RE_ANSI = /\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[()][0-9A-Za-z]|\x1b[=>78]/g;
```

```typescript
// 修复代码（src/components/herdr/ChatItems.tsx，简化）
function CommandBubble({ text, onTerminal, onShowScreen }) {
    return (
        <div className="flex flex-col items-end gap-1 pl-12">
            <div className="... bg-muted ...">{text.trim()}</div>
            {onTerminal && (
                <span className="...">
                    {t('herdr.chat.commandOnTerminal')}
                    {onShowScreen && (
                        <button ...>
                            <SquareTerminal className="size-3" />
                            {t('herdr.pane.showScreen')}
                        </button>
                    )}
                </span>
            )}
        </div>
    );
}

function CommandOutput({ text }) {
    // 根据行数/长度决定是否可折叠
}
```

### 问题 3: 模型设置解析只识别旧版 `Set model to` 输出

**文件**: `electron/herdr/transcript.ts`

**问题**：Claude Code 2.1 在用户执行 `/model` 且模型未改变时，输出的是 `Kept model as \`Opus 5.5\``，而不是旧版的 `Set model to`。旧 `RE_SET_MODEL` 只匹配 `Set model to`，导致 agent settings 中的模型信息无法更新。同时 `readAgentSettings` 只从 `user` 类型的 `message.content` 读取命令输出，完全忽略了 `system` 类型的 `local_command` 记录。

```typescript
// 问题代码
const RE_SET_MODEL = /<local-command-stdout>Set model to (?:`([^`]+)`|([^\s<]+))/;

} else if (e.type === 'user' && typeof e.message?.content === 'string') {
    const text = e.message.content;
```

**修复**：正则同时匹配 `Set model to` 和 `Kept model as`；`readAgentSettings` 改为从 `user.message.content` 或 `system.content` 中提取文本，兼容新旧两种记录格式。

```typescript
// 修复代码
const RE_SET_MODEL = /<local-command-stdout>(?:Set model to|Kept model as) (?:`([^`]+)`|([^\s<]+))/;

} else {
    const text =
        e.type === 'user' && typeof e.message?.content === 'string'
            ? e.message.content
            : e.type === 'system' && typeof e.content === 'string'
              ? e.content
              : null;
    if (text === null) continue;
```

### 问题 4: Claude 会话发现仅扫描 `~/.claude`，忽略其他配置目录

**文件**: `electron/herdr/claude-session.ts`

**问题**：旧 `liveClaudeSessions(home)` 固定读取 `~/.claude/sessions`。如果用户用 `CLAUDE_CONFIG_DIR` 指定自定义配置目录，或者多个运行中的 Claude 使用不同的配置文件夹，这些 session 文件将完全不被读取。于是 herdr 无法枚举运行中的 Claude session，聊天视图只能显示“无会话”或“agent 未写内容”。

```typescript
// 问题代码
export function liveClaudeSessions(home: string, alive: (pid: number) => boolean = pidAlive): LiveClaude[] {
    const dir = path.join(home, '.claude', 'sessions');
    let names: string[];
    try {
        names = fs.readdirSync(dir).filter(n => /^\d+\.json$/.test(n));
    } catch {
        return [];
    }
    const out: LiveClaude[] = [];
    for (const name of names) {
        if (!alive(Number(name.slice(0, -5)))) continue;
        try {
            const j = JSON.parse(fs.readFileSync(path.join(dir, name), 'utf8'));
            if (typeof j.sessionId !== 'string' || !/^[\w-]{8,}$/.test(j.sessionId) || typeof j.cwd !== 'string') continue;
            out.push({ id: j.sessionId, cwd: samePath(j.cwd) });
        } catch {
            /* being rewritten */
        }
    }
    return out;
}
```

**修复**：新增 `claudeConfigDirs`，聚合 `CLAUDE_CONFIG_DIR`、`~/.claude` 以及从运行中 Claude 进程发现的所有额外配置目录，并去重。`liveClaudeSessions` 接受配置目录列表，逐目录扫描 session 文件，并用 `seen` 集合避免同一 pid 被多次计入。

```typescript
// 修复代码
export function claudeConfigDirs(home = os.homedir(), extra: string[] = [], envDir: string | undefined = process.env.CLAUDE_CONFIG_DIR): string[] {
    return [...new Set([envDir, path.join(home, '.claude'), ...extra].filter((d): d is string => !!d))];
}

export function liveClaudeSessions(configDirs: string[], alive: (pid: number) => boolean = pidAlive): LiveClaude[] {
    const out: LiveClaude[] = [];
    const seen = new Set<number>();
    for (const config of configDirs) {
        const dir = path.join(config, 'sessions');
        let names: string[];
        try {
            names = fs.readdirSync(dir).filter(n => /^\d+\.json$/.test(n));
        } catch {
            continue;
        }
        for (const name of names) {
            const pid = Number(name.slice(0, -5));
            if (seen.has(pid) || !alive(pid)) continue;
            try {
                const j = JSON.parse(fs.readFileSync(path.join(dir, name), 'utf8'));
                if (typeof j.sessionId !== 'string' || !/^[\w-]{8,}$/.test(j.sessionId) || typeof j.cwd !== 'string') continue;
                seen.add(pid);
                out.push({ id: j.sessionId, cwd: samePath(j.cwd), pid });
            } catch {
                /* being rewritten */
            }
        }
    }
    return out;
}
```

### 问题 5: 路径比较忽略符号链接，多实例会话和 `/clear` 切换场景识别失败

**文件**: `electron/herdr/claude-session.ts`

**问题**：

- `samePath` 只做 `path.resolve` 和尾部斜杠归一化，没有 `realpath`。macOS 上 `/tmp` 实际指向 `/private/tmp`，pane 的 cwd 若通过符号链接进入，与 Claude 记录的真实路径无法匹配。
- `claudeSessionsByFolder` 要求“某个文件夹恰好只有一个 live session”，同一目录多个 Claude 实例时，所有 pane 都无法识别。
- 系统信任旧会话名；但 `/clear` 会创建新 session，Claude Code 可能会重写 pid 文件。旧命名不会自动跟随，导致聊天视图仍指向旧 session。
- 没有校验已命名 session 是否真的有 transcript；如果 hook 命名的 session 没有 transcript，而 pane 实际已在另一个有 transcript 的 session 中，系统不会纠正。

```typescript
// 问题代码
function samePath(p: string): string {
    if (!p) return '';
    const resolved = path.resolve(p).replace(/[\\/]+$/, '');
    return process.platform === 'win32' ? resolved.toLowerCase() : resolved;
}

const fits = new Map(missing.map(p => [p.pane_id, free.filter(s => s.cwd === samePath(p.foreground_cwd || p.cwd || ''))] as const));
...
if (list.length !== 1) continue;
```

**修复**：

- `samePath` 使用 `fs.realpathSync.native` 解析真实路径，失败时回退为字符串比较；并通过正则移除末尾分隔符。
- `LiveClaude` 增加 `pid` 字段；新增 `claudeSessionByPids`，从 pane 前台进程 pids 中查找对应 Claude session，从而区分同目录多实例。
- 新增 `ClaudeSessionFinder` 类：缓存 Alma 命名，命名会话不匹配时重新查找；对没有 transcript 的命名会话最多每 15 秒复查一次；检测 `/clear` 后 pid 文件中的 sessionId 变化并跟随。

```typescript
// 修复代码
export function samePath(p: string): string {
    if (!p) return '';
    let resolved = path.resolve(p);
    try {
        resolved = fs.realpathSync.native(resolved);
    } catch {
        // Not on this computer (or gone): compare it as written.
    }
    resolved = resolved.replace(/(?<=.)[\\/]+$/, '');
    return process.platform === 'win32' ? resolved.toLowerCase() : resolved;
}

export function claudeSessionByPids(pids: number[], live: LiveClaude[]): string | null {
    for (const pid of pids) {
        const s = live.find(l => l.pid === pid);
        if (s) return s.id;
    }
    return null;
}

export class ClaudeSessionFinder {
    private named = new Map<string, string>();
    private checkedAt = new Map<string, number>();
    ...
}
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `c81bc9a7` | fix(herdr): the chat finds the Claude session in more setups — 扩展配置目录扫描、真实路径比较、进程级会话区分、`/clear` 跟随与失效命名纠正 |
| `ae282f2d` | fix(herdr): slash commands like /skills and /status show in the chat — 解析 Claude Code 2.1 `local_command` 记录，新增命令气泡/输出块 UI，修复模型设置解析和空聊天提示 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **聊天信息缺失** | 中 | `/skills`、`/context`、`/model` 等命令及其输出在聊天中完全消失，用户误以为命令未执行或 agent 未工作 |
| **会话识别错误** | 高 | 在自定义 `CLAUDE_CONFIG_DIR`、符号链接工作目录、多 Claude 并发、`/clear` 后等场景，聊天视图指向错误会话或显示“agent 未写内容” |
| **状态显示错误** | 中 | 模型设置在新版 `Kept model as` 输出下不更新，agent settings 失准 |
| **用户困惑** | 低 | `/status`、`/cost` 等纯终端命令无任何聊天提示；空聊天页面给出错误解释 |
| **数据安全** | 无 | 本次事故不涉及数据泄漏或权限安全问题 |

## 经验教训

### 1. 外部工具的协议和文件布局不是稳定接口

herdr 依赖 Claude Code 的 transcript 格式和 session 文件位置，但这些行为会随上游版本变化。本次事故表明，解析器和会话发现模块对旧版用户记录格式、`~/.claude` 单一位置存在强假设。一旦 Claude Code 2.1 改变写入方式，聊天视图就会静默失效。

**行动项**：为 transcript 解析和 session 发现建立兼容性测试 fixture，覆盖旧版用户记录和新版 `local_command` 记录；定期在 CI 中运行与 Claude Code 新版本的适配检查。

### 2. 路径比较必须处理符号链接和平台差异

macOS `/tmp` 与 `/private/tmp` 的差异导致会话无法匹配，说明用字符串比较文件路径是错误的。任何涉及持久化路径、工作目录、配置目录的匹配，都必须先 `realpath` 并做平台相关的归一化。

**行动项**：审查 herdr 中所有路径比较，统一通过 `samePath` 或等价工具进行；在 CI 中增加符号链接目录的回归测试。

### 3. 会话识别需要进程信息、配置目录枚举和纠错机制

旧实现仅靠“工作目录 + 恰好一个会话”来识别，无法应对同目录多实例、会话切换和命名失效。健壮的会话识别应从 pane 的前台进程出发，结合配置文件中的 sessionId 与 pid 映射，并对失效命名设置复查周期。

**行动项**：将 `ClaudeSessionFinder` 作为所有 pane 会话解析的统一入口；补充多实例、`/clear`、无 transcript 命名的自动化测试。

## 预防措施

### 短期

- [ ] 在 `transcript.test.ts` 中保留 Claude Code 2.1 `local_command` 记录回归测试，覆盖命令名、输出、空输出和 ANSI 颜色清理
- [ ] 在 `claude-session.test.ts` 中覆盖自定义配置目录、符号链接、同目录多实例、`/clear` 跟随、失效会话纠正
- [ ] 检查 `RE_ANSI` 对 OSC 超链接、SGR、模式切换等控制序列的覆盖，补充更多终端输出 fixture
- [ ] 更新聊天空状态文案，避免在无法确定 session 时断言 agent 没有工作

### 长期

- [ ] 建立 Claude Code 版本兼容层，将 transcript 格式和 session 文件布局的适配逻辑集中到一个模块，便于上游升级时快速修复
- [ ] 增加端到端测试，模拟不同 `CLAUDE_CONFIG_DIR` 和符号链接工作目录环境
- [ ] 在会话解析失败时记录结构化诊断日志，便于用户报告时快速定位

## 相关文档

- `electron/herdr/transcript.ts` - Transcript 解析、`local_command` 命令提取、模型设置读取
- `electron/herdr/transcript.test.ts` - `local_command` 记录回归测试
- `src/components/herdr/ChatItems.tsx` - 命令气泡与输出块组件
- `src/components/herdr/ChatView.tsx` - 聊天视图集成
- `src/lib/herdr/models.ts` - herdr 聊天条目模型，新增 `command?: 'input' | 'output'`
- `src/lib/herdr/models.test.ts` - 模型新增字段测试
- `electron/herdr/claude-session.ts` - Claude 会话发现、路径归一化、`ClaudeSessionFinder`
- `electron/herdr/claude-session.test.ts` - 会话发现多环境回归测试
- `electron/herdr/core-source.ts` - 配置目录与运行中 Claude 进程来源
- `electron/herdr/index.ts` - herdr 入口集成
- `src/locales/en.json`, `src/locales/ja.json`, `src/locales/zh.json` - 聊天界面文案