# Postmortem: ACP 智能体生命周期与技能路径修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-341 |
| **严重级别** | P1 - 高 (资源泄漏 / 功能不可用 / 误导性错误) |
| **影响范围** | 使用 ACP provider（Codex、Claude Code via ACP）的会话；使用 `alma herdr new`、`alma herdr chats` 的用户；在沙箱或网络受限环境中调用 Alma CLI 的 agent |
| **发生时间** | 2026-11-07 01:18 ~ 01:25 |
| **持续时间** | 约 7 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故涉及 ACP（Agent Client Protocol）智能体在生命周期管理、技能注入、交互式 CLI 报错和 herdr 会话展示上的多个缺陷。这些问题并非新引入，而是长期潜藏在架构中，最终在客户场景下集中暴露：

1. **ACP 进程树无法被真正杀死**：`disposeAcpProvider()` 从错误的对象层级读取 `pid`，且调用的清理方法在 `persistSession: true` 下是空操作。结果是 `npm exec codex-acp` 启动的多层进程树（`codex-acp → codex app-server → node_repl × 4 + code-mode-host`）在会话结束、provider 切换甚至应用退出后继续存活，成为孤儿进程，每个线程可泄漏约 215 MB 内存。
2. **CLI 连接错误误导用户**：`fetch()` 的真实错误被隐藏在 `err.cause` 中，CLI 统一输出 "Cannot connect to Alma ... Is Alma running?"。当沙箱以 `EPERM` 阻止网络访问时，agent 会误以为 Alma 没有启动，而实际上 Alma 运行正常。
3. **herdr 新会话在信任屏上被错误输入任务**：Claude Code / Codex 首次打开目录时可能显示 "Do you trust this folder?" 信任屏。旧逻辑直接向该屏幕键入任务，结果粘贴操作触发了 Esc，等同于回答了 "No"，导致 agent 退出。
4. **ACP 技能提示缺少绝对路径**：ACP provider 没有 Skill tool，系统只注入技能名称。Codex 因此会自行搜索磁盘，可能加载 `~/.agents/skills/herdr` 等同名但无关技能。
5. **`herdr chats` 隐藏无 agent 的 pane**：当 herdr 会话刚创建但 agent 尚未启动、或 agent 因信任屏退出时，对应 pane 会被过滤掉，导致 dispatch 失败对用户不可见。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-11-07 01:18 | 修复 ACP 技能路径注入；`herdr new` 识别信任屏并报告 `agent_blocked`；`herdr chats` 列出无 agent 的 pane | `ec3ad37d` |
| 2026-11-07 01:25 | 修复 ACP 进程树清理、空闲会话回收、Stop 传递到 session/cancel；CLI 报告真实连接错误码 | `eda3864b` |

## 根因分析

### 问题 1: ACP agent 进程树从未被真正杀死

**文件**: `electron/acp-dispose.ts`

**问题**：ACP 库中存在两个层级的对象和清理方法，旧实现将它们混为一谈：

- `ACPProvider.cleanup()` 会调用 `model.forceCleanup()`，但实际上代码调用的是 `ACPLanguageModel.cleanup()`。
- `ACPLanguageModel.cleanup()` 在 `persistSession: true` 下直接 `return`，是空操作。
- agent 的进程对象 `pid` 存储在 `provider.model.agentProcess`，而不是 `provider.agentProcess`。

旧逻辑读取 `provider.agentProcess`，永远拿不到 PID；同时调用 `cleanup()`，永远不会执行 `forceCleanup()`。因此既没有实现进程树 kill，也没有直接杀死 agent。`npx -y @…/codex-acp` 启动的直接子进程只是 npm wrapper，即使发送 SIGTERM，真正干活的 node 子进程会被 reparent，变成孤儿进程。

```typescript
// 问题代码模式（根据提交注释还原）
// 旧逻辑错误地：
// 1. 从 provider.agentProcess 读取 pid —— 实际 pid 在 provider.model.agentProcess
// 2. 调用 ACPLanguageModel.cleanup()
//    cleanup() → if (this.config.persistSession) return; // persistSession=true 时是 no-op
//
// 结果：
// - forceCleanup() 从未执行
// - npm wrapper 被 SIGTERM 后，codex-acp / codex app-server / node_repl 全部存活
// - 每个线程约 215 MB 内存泄漏，33 组会话一夜可占 6.8 GB
```

**修复**：新增 `acpAgentPid()` 从 `provider.model.agentProcess` 读取 PID；在发出任何信号**之前**先遍历进程表，找到 agent 的所有后代进程；在 Windows 上使用 `taskkill /T /F`，在 POSIX 上先 SIGTERM 所有后代，宽限期后对所有存活进程 SIGKILL。退出时立即 SIGKILL 整棵树。

```typescript
// 修复后的进程树清理模型（acp-dispose.ts）
+ // The agent process lives on the MODEL (`provider.model.agentProcess`), not on
+ // the provider Alma keeps in its session map. Reading `provider.agentProcess`
+ // found nothing, so no pid was ever known and the tree kill below never ran.
+ //
+ // And the direct child is rarely the agent. `npx -y @…/codex-acp` is
+ // `npm exec` → `codex-acp` → `codex app-server` → node_repl ×4 +
+ // code-mode-host. SIGTERM to the npm wrapper leaves the rest running, then
+ // orphaned (ppid=1) once Alma quits — ~215 MB per thread, forever.
+ //
+ // So the whole tree is taken: `taskkill /T` on Windows; on POSIX every descendant,
+ // found by walking the process table from the agent's pid BEFORE anything is signalled.
```

新增测试验证了整棵树被正确杀死：

```typescript
+ it('SIGTERMs every descendant, read before the wrapper dies, then SIGKILLs the survivors', () => {
+     const provider = realShapedProvider(600);
+     const signal = vi.fn();
+     const listProcesses = vi.fn(() => {
+         expect(provider.model.forceCleanup).not.toHaveBeenCalled();
+         return table;
+     });
+     disposeAcpProvider(provider, { platform: 'darwin', signal, listProcesses, graceMs: 2000 });
+     expect(provider.model.forceCleanup).toHaveBeenCalledOnce();
+     expect(provider.model.cleanup).not.toHaveBeenCalled();
+     const termed = signal.mock.calls.filter(c => c[1] === 'SIGTERM').map(c => c[0]);
+     expect(termed).toEqual([601, 602, 603, 604, 605, 606, 607]);
+     vi.advanceTimersByTime(2000);
+     const killed = signal.mock.calls.filter(c => c[1] === 'SIGKILL').map(c => c[0]);
+     expect(killed).toEqual([600, 601, 602, 603, 604, 605, 606, 607]);
+ });
```

### 问题 2: CLI 连接错误掩盖真实原因

**文件**: `bin/alma`

**问题**：`fetch()` 将真实错误（如 `ECONNREFUSED`、`EPERM`）包裹在 `err.cause` 中。旧 CLI 对所有异常统一输出 "Cannot connect to Alma at ... Is Alma running?"。当 agent 运行在网络访问被关闭的沙箱中时，`fetch(127.0.0.1)` 会以 `EPERM` 失败。CLI 却告诉用户 "Alma is not running"，导致 agent 去排查一个运行正常的服务。

```typescript
// 问题代码
- console.error(`Error: Cannot connect to Alma at ${BASE_URL}`);
- console.error('Is Alma running? Start it with: npm run dev (in the alma directory)');
```

**修复**：新增 `describeConnectError()`，从 `err.cause` 提取真实 `code`，区分 `EPERM/EACCES`、`ECONNREFUSED` 和其他错误。

```typescript
// 修复代码
+ function describeConnectError(err, url = BASE_URL) {
+     const cause = err && typeof err === 'object' && err.cause && typeof err.cause === 'object' ? err.cause : err;
+     const code = (cause && cause.code) || (err && err.code) || '';
+     const detail = (cause && cause.message) || (err && err.message) || String(err);
+     const lines = [];
+     if (code === 'EPERM' || code === 'EACCES') {
+         lines.push(`Error: Connection to Alma at ${url} was blocked (${code}: ${detail}).`);
+         lines.push('This process is not allowed to open network connections — most likely a sandbox with network access off. Alma itself may be running fine.');
+     } else if (code === 'ECONNREFUSED') {
+         lines.push(`Error: Cannot connect to Alma at ${url} (ECONNREFUSED: nothing is listening).`);
+         lines.push('Is Alma running? Start it with: npm run dev (in the alma directory)');
+     } else if (code) {
+         lines.push(`Error: Request to Alma at ${url} failed (${code}: ${detail}).`);
+     } else {
+         lines.push(`Error: Request to Alma at ${url} failed: ${detail}`);
+     }
+     return lines.join('\n');
+ }
```

### 问题 3: `herdr new` 将任务输入到信任屏，导致新 agent 退出

**文件**: `electron/herdr/task.ts`, `electron/herdr/prompt.ts`

**问题**：Claude Code 和 Codex 首次在某个目录启动时，会显示 "Do you trust this folder?" 信任屏，等待用户选择 `1. Yes / 2. No`。旧 `sendTask` 流程没有识别该屏幕，直接调用 `agent.prompt` 或向 pane 粘贴任务。向信任屏粘贴时，bracket paste 的 Esc 前缀会触发 "No, exit"，导致 agent 退出，而 `sendTask` 仍可能报告成功。

```typescript
// 旧流程
// 直接调用 agent.prompt / pane.send_text / pane.send_keys
// 没有检测 pane 当前是否停留在信任屏
// 粘贴任务 → Esc 触发 No → agent 退出
```

**修复**：新增 `screenText()` 与 `failIfTrustPrompt()`。在每次尝试发送任务前读取 pane 可见文本；若识别为信任屏，立即抛出 `agent_blocked`，明确告知用户在哪个 pane、如何手动回答信任问题；绝不向信任屏输入内容。

```typescript
// 修复代码
+ async function failIfTrustPrompt(deps: TaskDeps, pane: string): Promise<void> {
+     const question = trustPrompt(await screenText(deps, pane));
+     if (!question) return;
+     throw new HerdrRpcError(
+         'agent_blocked',
+         `the new chat ${pane} is waiting on the user at "${question}", so the task was not sent. ` +
+             `Ask the user whether to trust that folder; then \`alma herdr answer --pane ${pane} --option 1\` and \`alma herdr send --pane ${pane} "<task>"\``
+     );
+ }
```

同时新增 `trustPrompt()` 识别 Claude Code 和 Codex 的信任屏：

```typescript
+ export function trustPrompt(screen: string): string | null {
+     const rows = screen.split(/\r?\n/).map(l => inner(l.replace(/\s+$/, '')));
+     if (!rows.some(r => /^(?:[❯›>]\s*)?1\.\s+Yes\b/.test(r))) return null;
+     const asks = rows.filter(r => /\btrust\b/i.test(r) && /\b(folder|files|directory|contents|project|workspace)\b/i.test(r));
+     if (!asks.length) return null;
+     return asks.find(r => r.includes('?')) ?? asks[0];
+ }
```

### 问题 4: ACP provider 技能上下文只注入名称，导致 Codex 读取错误技能

**文件**: `electron/server.ts`, `electron/skills/skillsManager.ts`

**问题**：ACP provider（Codex、Claude Code via ACP）没有 Skill tool。旧逻辑对 `provider.type === 'acp'` 的会话仍只注入 `<available_skills>` 名称列表。Codex 只能根据名称自行搜索磁盘，可能找到 `~/.agents/skills/herdr` 等同名但完全无关的技能，并错误执行其指令。

```typescript
// 问题代码
- const skillsContext = skillsManager.buildSkillsContext(effectiveSkillIds);
  if (skillsContext) {
      systemPrompt = `${systemPrompt}\n\n<available_skills>\n${skillsContext}\n</available_skills>`;
```

**修复**：对 ACP provider，改用 `buildSkillsContext(effectiveSkillIds, { withPaths: true })`，在技能描述后列出每个 `SKILL.md` 的绝对路径；并追加系统提示，要求 agent 只读取路径指定的文件，不要按名称搜索磁盘。

```typescript
// 修复代码
+ const skillsByPath = provider?.type === 'acp';
+ const skillsContext = skillsManager.buildSkillsContext(effectiveSkillIds, { withPaths: skillsByPath });
  if (skillsContext) {
      systemPrompt = `${systemPrompt}\n\n<available_skills>\n${skillsContext}\n</available_skills>`;
+     if (skillsByPath) {
+         systemPrompt += `\n\nThere is no Skill tool here. To use a skill from <available_skills>, read the SKILL.md file at the path listed for it and follow its instructions. Use exactly that file: do not search the disk for a skill by name, since other skills with the same name (e.g. under ~/.agents/skills) are different and do not apply.`;
+     }
```

测试覆盖了按需注入路径的行为：

```typescript
+ it('lists each SKILL.md absolute path only when asked', async () => {
+     const skill = skillsManager.getEnabledSkills()[0];
+     expect(skillsManager.buildSkillsContext([skill.id])).toBe(`- "${skill.name}": ${skill.description}`);
+     const withPaths = skillsManager.buildSkillsContext([skill.id], { withPaths: true });
+     expect(withPaths).toBe(`- "${skill.name}": ${skill.description} (read
```

### 问题 5: `herdr chats` 隐藏无 agent 的 pane

**文件**: `bin/alma`

**问题**：旧 `herdr chats` 输出中，所有 `!c.agent` 的 pane 都被 `continue` 跳过。当 `herdr new` 创建一个新 pane，但 agent 因信任屏退出、或尚未启动时，该 pane 会从列表中消失。用户无法看到 dispatch 失败，误以为任务没有下发。

```typescript
// 问题代码
- if (!c.agent) continue;
- console.log(`    ${c.pane_id.padEnd(10)} ${c.agent.padEnd(6)} ${c.status.padEnd(8)} ${c.tab}...`);
```

**修复**：不再跳过无 agent 的 pane；用占位符 `none` 和状态说明 `no agent (a shell, or its agent exited)` 标记出来。

```typescript
// 修复代码
+ console.log(`    ${c.pane_id.padEnd(10)} ${(c.agent || 'none').padEnd(6)} ${(c.agent ? c.status : 'no agent (a shell, or its agent exited)').padEnd(8)} ${c.tab}...`);
```

## 复现步骤

1. **进程树泄漏**：使用 ACP provider 创建会话并发送任务，然后切换 provider 或退出 Alma。观察系统进程表，`codex-acp`、`codex app-server`、`node_repl` 等进程仍然存活，并随时间累积内存。
2. **CLI 连接误导**：在关闭网络访问的沙箱中运行 `alma chat` 或相关 CLI。旧版本会提示 "Cannot connect to Alma ... Is Alma running?"，即使 Alma 正在运行。
3. **herdr 信任屏退出**：
   - 运行 `alma herdr new` 创建一个指向新目录的 Claude Code / Codex chat。
   - agent 显示 "Do you trust this folder?" 后，不要手动回答。
   - 运行 `alma herdr send --pane <pane_id> "<task>"`。
   - 旧版本会向信任屏输入任务，agent 因 Esc 触发 No 而退出；新版本应报告 `agent_blocked`，且不向 pane 输入任何内容。
4. **`herdr chats` 隐藏 pane**：在 agent 因信任屏退出后运行 `alma herdr chats <workspace_id>`，旧版本不会显示该 pane；新版本应列出并标记 `none` / `no agent`。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `eda3864b` | fix(acp): kill the whole agent tree, reap idle agents, carry Stop to session/cancel; CLI reports real connect errors |
| `ec3ad37d` | fix(acp,herdr): ACP agents get skill paths; herdr new reports a trust screen; chats lists agentless panes |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **资源泄漏** | 高 | ACP agent 进程树无法回收，每个会话可能残留约 215 MB 内存；长时间运行会耗尽系统资源 |
| **误导性错误信息** | 高 | CLI 报告 "Alma is not running"，实际是沙箱网络权限阻止连接，导致 agent 排查错误方向 |
| **任务静默失败** | 高 | `herdr new` 创建的新 agent 因任务被键入信任屏而退出，用户误以为任务已开始 |
| **技能加载错误** | 中 | ACP agent 可能按名称搜索并读取 `~/.agents/skills` 下同名但无关的技能，执行错误指令 |
| **观测性缺失** | 中 | `herdr chats` 隐藏无 agent 的 pane，dispatch 失败完全不可见 |
| **会话/取消语义不完整** | 中 | Stop 操作未传递到 `session/cancel`，忽略 `abortSignal` 的 agent 可能继续运行 |

## 经验教训

### 1. 进程清理必须基于真实进程图验证，而不能只调用库方法

外部 provider 的进程通常经过多层 wrapper，直接子进程往往不是真正执行任务的进程。仅调用库自带方法、或仅杀死直接子进程，都会留下孤儿进程。必须：

- 显式确认进程对象存储在哪个对象层级。
- 在发出任何信号前遍历进程表，锁定完整后代进程集合。
- 在 Windows 上使用 `taskkill /T /F`，在 POSIX 上使用 SIGTERM + 宽限期 + SIGKILL。

**行动项**: 为所有外部 provider 增加进程泄漏测试，断言 teardown 后进程表中不存在 agent 及其后代。

### 2. 错误报告必须保留并解释底层 cause，不能用 catch-all 掩盖真实原因

`fetch()` 将 `EPERM`、`ECONNREFUSED` 等真实错误放在 `err.cause`。对所有异常输出同一句提示虽然代码简单，但会将故障定位引入错误方向。错误分类应区分：

- 网络被沙箱阻止（`EPERM/EACCES`）
- 服务未监听（`ECONNREFUSED`）
- 其他协议/网络错误

**行动项**: 统一 CLI 的网络错误处理入口，确保 `describeConnectError` 覆盖所有 `fetch()` / WebSocket 调用点。

### 3. 在向 TUI/agent 终端输入前，必须先识别交互状态

向 Claude Code / Codex 终端输入前，目标 pane 可能停留在信任屏、权限请求或错误提示上。盲目输入不仅不能执行任务，还会误答 "No" 或触发其他副作用。必须先读取可见文本，识别状态，再决定是输入、等待还是上报阻塞。

**行动项**: 扩展 `prompt.ts` 中的屏幕识别能力，覆盖权限屏、多选菜单和错误重试屏；对每种阻塞状态给出明确、可操作的 `agent_blocked` 错误。

### 4. 能力差异必须在 system prompt 生成层显式适配

ACP provider 没有 Skill tool，不能假设所有模型都能通过工具调用技能。只注入名称会让模型自行搜索磁盘，导致加载无关技能。对于没有工具调用能力的 provider，应注入可直接读取的绝对路径，并明确禁止按名称搜索。

**行动项**: 为所有 provider 类型建立能力模型（`hasSkillTool`、`hasFileSearch` 等），在生成 system prompt 时根据能力模型动态生成指令。

## 预防措施

### 短期

- [ ] 增加 ACP agent 进程树清理的跨平台 E2E 测试，覆盖正常会话结束、provider 切换、应用退出和 force kill 宽限期。
- [ ] 审查所有 CLI 网络请求入口，统一使用 `describeConnectError`，确保 `EPERM/EACCES` 与 `ECONNREFUSED` 被正确区分。
- [ ] 为 `herdr send/new` 增加屏幕状态检测测试，包括 Claude Code 与 Codex 的信任屏。
- [ ] 为 `skillsManager.buildSkillsContext` 的 `{ withPaths: true }` 分支增加单元测试，断言 `<available_skills>` 中列出绝对路径。

### 长期

- [ ] 建立 ACP provider 的进程生命周期监控，在会话管理器中记录 agent PID 与启动时间，定期检测孤儿进程并告警。
- [ ] 将错误处理抽象为统一的 CLI 错误分类层，避免每个命令自行 catch 并输出不同格式的错误。
- [ ] 为 herdr 交互式终端提供统一的屏幕状态状态机，支持信任屏、权限屏、错误屏的检测与恢复。
- [ ] 建立 provider 能力模型，在 system prompt、工具发现、技能注入等环节根据能力自动降级或适配。

## 相关文档

- `bin/alma` - CLI 命令入口，修复连接错误报告、`herdr chats` 列表输出和错误分类逻辑
- `electron/acp-dispose.ts` - ACP agent 进程树清理核心实现，修复 PID 读取层级与整树 kill
- `electron/acp-dispose.etest.ts` - ACP 进程清理测试，覆盖 POSIX 后代遍历、SIGTERM/SIGKILL 和 Windows `taskkill`
- `electron/acp-session-manager.ts` - ACP 会话管理器，实现空闲会话回收
- `electron/acp-session-lifecycle.test.ts` - ACP 会话生命周期测试
- `electron/acp-turn-guard.ts` - Stop/abortSignal 语义处理，支持 `session/cancel`
- `electron/acp-turn-guard.test.ts` - Stop/abortSignal 行为测试
- `electron/alma-cli-connect-error.test.ts` - CLI 连接错误分类测试
- `electron/server.ts` - system prompt 生成，注入 ACP 技能绝对路径；ACP 会话与工具相关后端逻辑
- `electron/herdr/prompt.ts` - 终端屏幕状态识别，新增 `trustPrompt()`
- `electron/herdr/prompt.test.ts` - 信任屏识别测试
- `electron/herdr/task.ts` - herdr 任务发送流程，新增信任屏检测与 `agent_blocked` 上报
- `electron/herdr/task.test.ts` - herdr 任务发送测试，覆盖信任屏分支
- `electron/herdrTaskCli.test.ts` - `herdr chats` 无 agent pane 列表测试
- `electron/skills/skillsManager.ts` - 技能上下文构建，支持按需注入绝对路径
- `electron/skills/skillsManager.folders.test.ts` - 技能路径注入行为测试