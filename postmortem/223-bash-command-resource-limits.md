# Postmortem: Bash 命令输出与超时控制

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-223 |
| **严重级别** | P1 - 高 (核心功能异常，影响 Agent 稳定性与效率) |
| **影响范围** | 所有使用 bash 工具执行命令的 Agent 会话；前台与后台命令的输出处理均受影响 |
| **发生时间** | 2026-09-11 08:13 ~ 2026-09-11 08:45 (+08:00) |
| **持续时间** | 约 33 分钟（首个修复提交至最终修复提交） |
| **修复 Commits** | 2 个 |

## 事故描述

Agent 在执行 Bash 命令时存在两个严重缺陷：

1. **模型可读取的命令输出没有上限**。前台 shell 会无限制地累积命令输出的每一个字节并原样交给模型；后台 shell 每个流保留 200,000 字符的环形缓冲区，`BashOutput` 工具也将整段缓冲原样返回。单次命令（如 `cargo test`、`npm ci` 或误 `cat` 二进制文件）即可向上下文注入约 10 万 token，且由于工具结果会在后续每一轮对话中被重放，这些 token 会永久留在上下文中。实测中某基准任务运行至第 27 步时 prompt 已达 842k token，单次补全耗时 25–55 秒，Agent 在 15 分钟预算内只完成了 40 步（实际工作需要约 150 步），最终不是能力不足而是“读自己的 scrollback 读超时”。

2. **显式超时被忽略，自动后台化违背工具契约**。当 Agent 显式传入 `timeout` 且该值大于 60s（如 `sleep 90`、`sleep 120`）时，命令仍会在 60 秒时被自动提升为后台 shell，返回 “still running”，Agent 被迫轮询而非阻塞等待，导致等待操作失效、浪费宝贵的 wall-clock 预算。同时，90 秒无输出 stall guard 原本用于捕捉交互式输入卡死，但 stdin 在 shell 启动瞬间即关闭，这类卡死已通过 EOF 快速失败；现在“90 秒无输出”实际描述的是安静计算（求解器、sleep、静默构建），guard 误杀这些合法任务并报告“可能等待交互式输入”，既不准确也无法操作。

两个问题分别由 `a33cf9f8` 和 `befd1129` 修复。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-11 08:13 | 修复：尊重调用方的显式超时，抑制自动后台化并允许关闭 stall guard | `befd1129` |
| 2026-09-11 08:45 | 修复：限制模型可读取的命令输出量（30k 字符/流，保留头尾） | `a33cf9f8` |

## 根因分析

### 问题 1: 前台命令输出无截断，直接进入模型上下文

**文件**: `electron/tools/bash.ts`

**问题**：`bashTool.execute` 中前台命令执行完成后，将 `result.stdout` 和 `result.stderr` 原封不动返回给模型。没有任何机制限制输出长度，一个嘈杂的构建任务可以瞬间使 prompt 膨胀数万 token。由于这些工具结果在后续每一轮会话中都会被重放，上下文膨胀是永久性的。

```typescript
// 问题代码
return {
    stdout: result.stdout,
    stderr: result.stderr,
    exitCode: result.exitCode,
    durationMs: result.durationMs,
    timedOut: result.timedOut,
    // ... 其他字段
};
```

**修复**：新增 `outputBudget.ts`，将模型单次工具结果可读取的输出上限设为 30,000 字符。对超限输出保留头部（30%）与尾部（其余预算），剪掉中间部分，并在结果中通过 `stdoutComplete` / `stderrComplete` 明确告知模型输出是否完整。

```typescript
// 修复代码
const stdout = clipOutputForModel(result.stdout);
const stderr = clipOutputForModel(result.stderr);

return {
    stdout: stdout.text,
    stderr: stderr.text,
    stdoutComplete: stdout.elided === 0,
    stderrComplete: stderr.elided === 0,
    exitCode: result.exitCode,
    durationMs: result.durationMs,
    timedOut: result.timedOut,
    // ... 其他字段
};
```

### 问题 2: 后台命令输出的截断标志语义不清，缓冲区溢出与预算裁剪混为一谈

**文件**: `electron/tools/bashOutput.ts`

**问题**：原实现中 `stdoutTruncated` / `stderrTruncated` 只反映 shell 环形缓冲区是否因超过 `OUTPUT_LIMIT`（200k 字符）而发生头部丢弃（head loss），并未考虑输出过滤和模型读取预算。即使输出未超过缓冲区，只要经过过滤后依然庞大，模型仍可能读到超出预算的内容；同时“截断”仅指不可恢复的头部丢失，无法区分头部丢失与中间裁剪，导致模型可能将不完整输出误认为完整日志。

```typescript
// 问题代码
return {
    bash_id,
    stdout: applyFilter(snapshot.stdout, filter),
    stderr: applyFilter(snapshot.stderr, filter),
    stdoutTruncated: snapshot.stdoutTruncated,
    stderrTruncated: snapshot.stderrTruncated,
    running: snapshot.running,
    exitCode: typeof snapshot.exitCode === 'number' ? snapshot.exitCode : null,
    // ...
};
```

**修复**：引入 `prepareStream` 函数统一处理过滤、预算裁剪和缓冲区溢出标记。`stdoutTruncated` 现在表示“模型刚刚读取的不是完整流”，无论丢失发生在 shell 缓冲头部还是预算裁剪的中间部分。这避免了把裁剪后自称为完整的日志当作真实完整输出的假收据。

```typescript
// 修复代码
const prepareStream = (raw: string, overflowed: boolean, stream: 'stdout' | 'stderr', filter?: string):
  { text: string; complete: boolean } => {
    const filtered = applyFilter(raw, filter);
    const clipped = clipOutputForModel(filtered);
    const prefix = overflowed ? bufferOverflowNotice(stream, OUTPUT_LIMIT) : '';
    return { text: prefix + clipped.text, complete: !overflowed && clipped.elided === 0 };
};

const stdout = prepareStream(snapshot.stdout, snapshot.stdoutTruncated, 'stdout', filter);
const stderr = prepareStream(snapshot.stderr, snapshot.stderrTruncated, 'stderr', filter);
return {
    bash_id,
    stdout: stdout.text,
    stderr: stderr.text,
    stdoutTruncated: !stdout.complete,
    stderrTruncated: !stderr.complete,
    running: snapshot.running,
    exitCode: typeof snapshot.exitCode === 'number' ? snapshot.exitCode : null,
    // ...
};
```

### 问题 3: 自动后台化逻辑无视调用方显式超时

**文件**: `electron/tools/bash.ts`

**问题**：无论调用方是否显式设置 `timeout`，前台命令都会在 60 秒时被自动提升为后台 shell。这违背了工具描述中“foreground commands default to a 120s timeout (max 600s)”的承诺。当 Agent 显式传入 90s 或 120s 的 `timeout` 时，原本期望命令在前台阻塞直到超时，实际却在 60 秒时被提升，返回“still running”，Agent 只能轮询，等待操作变成了无效循环。此外，`dropTimeoutOnPromote` 的逻辑中，显式超时会跟随提升进入后台，进一步混淆了前后台语义。

```typescript
// 问题代码
const result = await runForegroundCommand(effectiveCommand, foregroundTimeout, onStream, {
    env: envExtra,
    autoPromoteMs: AUTO_PROMOTE_MS,
    originThreadId: resumeThreadId,
    abortSignal,
    dropTimeoutOnPromote: explicitTimeout === undefined,
});
```

**修复**：仅当调用方未设置 `timeout` 时才启用自动后台化；显式超时是调用方声明其愿意阻塞的时长，因此抑制自动提升，命令在前台运行至其自身的截止时间。同时 `dropTimeoutOnPromote` 设为 `true`，因为现在只有未设置显式超时的情况才会提升，且其携带的 120 秒是隐式前台截止时间，不应跟随进入后台。

```typescript
// 修复代码
const result = await runForegroundCommand(effectiveCommand, foregroundTimeout, onStream, {
    env: envExtra,
    autoPromoteMs: explicitTimeout === undefined ? AUTO_PROMOTE_MS : undefined,
    originThreadId: resumeThreadId,
    abortSignal,
    dropTimeoutOnPromote: true,
    disableStallGuard: explicitTimeout !== undefined,
});
```

### 问题 4: 90 秒无输出 stall guard 误伤安静任务

**文件**: `electron/tools/shellManager.ts`

**问题**：`runForegroundCommand` 内置的 stall guard 每 90 秒检查一次是否有输出，无输出则判定为“可能等待交互式输入”并杀掉进程。但 stdin 在 shell 启动瞬间即关闭，交互式提示会立刻收到 EOF 并失败，因此该 guard 实际用于捕捉的场景已不存在。相反，它现在会杀死长时间无输出的合法作业（如求解器、`sleep`、静默构建）。以往由于自动后台化在 60 秒时触发，stall guard 在 90 秒时不可达，所以该问题被掩盖；当显式超时抑制自动后台化后，guard 变为可达，必须能够关闭。

```typescript
// 问题代码
const stallCheck = setInterval(() => {
    if (Date.now() - lastOutputTime > STALL_TIMEOUT_MS) {
        stalled = true;
        killTree(child, 'SIGTERM');
        // ...
    }
}, ...);
```

**修复**：新增 `disableStallGuard` 选项，允许调用方关闭该 guard。`bash.ts` 在显式超时存在时设置 `disableStallGuard: true`，因为显式超时本身就是截止时间，guard 不应削弱它。

```typescript
// 修复代码
const stallCheck = setInterval(() => {
    if (options?.disableStallGuard) return;
    if (Date.now() - lastOutputTime > STALL_TIMEOUT_MS) {
        stalled = true;
        killTree(child, 'SIGTERM');
        // ...
    }
}, ...);
```

同时在 `RunCommandOptions` 接口中添加了该选项，并附有详细注释说明其适用场景。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `befd1129` | fix(bash): honour the timeout the caller asked for — 显式超时不再被自动后台化，stall guard 可被禁用 |
| `a33cf9f8` | fix(bash): bound how much command output reaches the model — 模型输出预算 30k 字符，保留头尾并明确标记不完整 |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **上下文膨胀** | 严重 | 单次命令可注入 10 万+ token，后续每轮会话重放，导致 prompt 规模失控 |
| **性能退化** | 严重 | 补全耗时从数秒激增至 25–55 秒，Agent 在有限预算内完成的步数大幅减少 |
| **任务失败** | 高 | Agent 因读自己的输出超时，而非能力不足，耗尽 15 分钟预算 |
| **工具契约违背** | 高 | 显式 `timeout` 被自动后台化覆盖，阻塞等待变成轮询，等待操作失效 |
| **误杀合法作业** | 中 | 安静任务（求解器、sleep、静默构建）可能被 90 秒无输出 guard 错误终止 |
| **不完整输出被误认为完整** | 中 | 裁剪后的日志未明确标记时，模型可能错误判断命令已完成或失败 |

## 经验教训

### 1. 所有流向模型的输出必须设置显式预算

无限制的输出是上下文膨胀的根源。任何工具结果都应设定预算上限，并采用“保留头尾、删除中间”的策略——头部包含命令回显和首个错误，尾部包含最终结论。同时必须在结果中明确告知模型“输出已裁剪”，避免产生假收据。

**行动项**: 审查所有工具（不仅是 bash）返回给模型的数据流，统一收口到 `outputBudget` 模块，并编写测试确保预算生效。

### 2. 工具描述与实现必须一致，显式参数应被尊重

工具描述承诺前台命令默认 120s 超时、显式超时最高 600s，但实现却在 60 秒时自动后台化，破坏了契约。显式超时是调用方声明其可阻塞的时长，系统不得擅自改变执行模式。

**行动项**: 建立工具描述与实现的自动化一致性检查，确保描述中的行为与代码逻辑严格匹配；所有自动降级/提升机制必须尊重调用方显式参数。

### 3. 保护性机制需要可配置，并应基于真实场景设计

90 秒无输出 guard 基于“交互式卡死”的错误假设，实际反而误伤安静作业。保护机制应允许在调用方声明自身截止时间时被禁用，避免双重约束冲突。

**行动项**: 对每个保护性 guard/policy 添加可配置开关，并在设计时明确其适用边界和禁用条件；同时用测试覆盖不同组合场景（有/无显式超时、有/无 stall guard）。

## 预防措施

### 短期

- [ ] 将所有工具返回给模型的输出统一接入 `clipOutputForModel`，设定 30k 字符预算
- [ ] 审查 `bash.ts` 与 `bashOutput.ts` 中所有结果字段，确保 `*Complete` / `*Truncated` 语义准确传达输出完整性
- [ ] 为显式超时 + 自动后台化 + stall guard 的组合编写集成测试，覆盖 60s、90s、120s 等边界
- [ ] 添加上下文大小监控，当单线程 prompt 超过阈值时告警

### 长期

- [ ] 建立统一输出预算管理框架，支持按工具类型、数据流配置不同预算
- [ ] 实现工具描述一致性测试：自动解析工具描述，验证代码行为与描述一致
- [ ] 引入上下文使用分析与优化机制，避免工具结果被无限重放导致永久膨胀
- [ ] 将 stall guard 等保护机制抽象为可组合的策略模块，支持动态启用/禁用

## 相关文档

- `electron/tools/bash.ts` - Bash 前台工具实现，包含输出裁剪与显式超时逻辑
- `electron/tools/bashOutput.ts` - Bash 后台输出工具，实现 `prepareStream` 与截断标志语义
- `electron/tools/outputBudget.ts` - 新增输出预算模块，定义 30k 预算与裁剪策略
- `electron/tools/outputBudget.test.ts` - 输出预算单元测试，验证裁剪逻辑
- `electron/tools/shellManager.ts` - Shell 管理器，包含输出缓冲区与 stall guard 逻辑
- `electron/tools/shellManagerStallGuard.test.ts` - Stall guard 行为测试，验证默认/禁用/超时三种场景