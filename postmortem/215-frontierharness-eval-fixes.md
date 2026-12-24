# Postmortem: FrontierHarness 评估框架修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-215 |
| **严重级别** | P2 - 中等（评估框架功能缺陷，影响评估结果可信度） |
| **影响范围** | 所有使用 FrontierHarness 评估框架对 Alma 在 Runta 环境进行基准测试的评估任务 |
| **发生时间** | 2026-09-06 15:34 ~ 2026-09-07 14:18 |
| **持续时间** | 约 22 小时 44 分钟 |
| **修复 Commits** | 5 个 |

## 事故描述

FrontierHarness 评估框架在 2026-09-05 的首次 Alma 全量运行中暴露出多项缺陷，导致评估结果无法准确反映模型能力：

1. **远程文件截断**：Write 工具与流式追踪的 touch 操作发生竞态，文件在写入后被截断为 0 字节，工具却报告成功。
2. **上下文历史丢失**：AutoContinue、AttemptCompletion 重试和 steer 折叠均基于 AI SDK 7 的 `result.response`（仅最后一步的响应）重建消息，导致长回合在步骤上限后丢失几乎全部历史（5 条消息 vs ~200 条）。
3. **工具调用协议降级**：自定义模型的能力覆盖未在工具包装路径生效，导致模型在无法访问 models.dev 时被错误地降级为文本协议工具调用。
4. **Runta 容器 init 不退出**：Runta 注入的 PID 1 永不退出，导致短生命周期容器挂起，所有 Dockerfile RUN 步骤卡死，DeepSWE 验证环境构建超时。
5. **评估驱动配置缺陷**：未显式指定工具列表、上下文窗口、时间预算和 steer 消息，导致模型只能通过 Bash 完成全部任务、过早压缩上下文、超时前无提醒。
6. **上游工具兼容性问题**：Pier 命令参数错误、DeepSWE 仓库引用不存在，导致评估脚本无法按官方模板运行。

这些问题共同导致了 30 条 Alma 试验轨迹与 30 条 Pi 对照轨迹之间的显著偏差，且评估结果无法直接用于能力比较。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-06 15:34:17 | fix(eval): pier 0.3.1 takes --jobs-dir; pin deep-swe to 435ee89 | `1c8bde6f` |
| 2026-09-06 15:34:18 | fix(eval): work around Runta's non-exiting container init in FrontierHarness trials | `7e930b89` |
| 2026-09-06 15:34:18 | fix(capabilities): honor functionCalling override on the tool-wrap path | `a55b7775` |
| 2026-09-06 15:34:19 | docs(eval): record upstream PR #11 status and its egress probe | `e67542d0` |
| 2026-09-07 14:18:33 | fix(eval): frontierharness harness fixes from the trajectory review | `692101d2` |

## 根因分析

### 问题 1: 远程 touchFile 与 Write 工具竞态导致文件内容被截断

**文件**: `electron/fileWatcher.ts`, `electron/remote/alma-remote-daemon.mjs`

**问题**：流式 Write 追踪器在 Write 工具实际执行期间会调用 `touchFile` 以在 UI 中显示目标路径。在远程主机上，这种 touch 操作先检查文件是否存在，若不存在则写入空字符串。然而，exists 检查与实际 Write 工具的写入操作通过 daemon RPC 并发执行，存在竞态：可能出现 exists 检查 → Write 工具写入内容 → 空字符串写入 的顺序，最终空写入覆盖了已写好的内容，将文件截断为 0 字节，而 Write 工具却报告成功。

```typescript
// 问题代码（electron/fileWatcher.ts）
const check = await daemon.call<{ exists: boolean }>('exists', { path: remotePath });
if (check.exists) return { created: false };
await daemon.call('writeFile', { path: remotePath, b64: '', mkdirp: true });
return { created: true };
```

```javascript
// 问题代码（electron/remote/alma-remote-daemon.mjs）
async writeFile({ path: p, b64, mkdirp }) {
    const resolved = expandHome(p);
    if (mkdirp) await fs.mkdir(path.dirname(resolved), { recursive: true });
    await fs.writeFile(resolved, Buffer.from(b64 || '', 'base64'));
    return {};
},
```

**修复**：将远程 touch 改为使用排他创建（`wx`）语义，与本地路径保持一致。排他创建不会截断已存在的文件，如果文件已存在则返回 `created: false`，从而避免覆盖 Write 工具刚写入的内容。

```typescript
// 修复代码（electron/fileWatcher.ts）
// One exclusive create (`wx` on the daemon side), not exists-then-write:
// the streaming Write tracker calls this while the Write tool itself
// may already be executing, and a separate exists check followed by a
// plain writeFile truncated the freshly written file to zero bytes
// (observed through the docker-exec shim: exists → Write's writeFile →
// this writeFile('') in that order). The local branch below has used
// an exclusive create for the same reason.
const res = await daemon.call<{ created?: boolean }>('writeFile', { path: remotePath, b64: '', mkdirp: true, exclusive: true });
return { created: res.created !== false };
```

```javascript
// 修复代码（electron/remote/alma-remote-daemon.mjs）
async writeFile({ path: p, b64, mkdirp, exclusive }) {
    const resolved = expandHome(p);
    if (mkdirp) await fs.mkdir(path.dirname(resolved), { recursive: true });
    const data = Buffer.from(b64 || '', 'base64');
    if (exclusive) {
        // Create-only (`wx`): never truncates a file that already exists,
        // so a placeholder touch cannot wipe content written a moment
        // earlier by the Write tool. Mirrors the local touchFile path.
        try {
            await fs.writeFile(resolved, data, { flag: 'wx' });
            return { created: true };
        } catch (err) {
            if (err && err.code === 'EEXIST') return { created: false };
            throw err;
        }
    }
    await fs.writeFile(resolved, data);
    return {};
},
```

### 问题 2: AI SDK 7 响应消息历史丢失

**文件**: `electron/server.ts`

**问题**：AI SDK 7 中 `result.response` 仅包含最后一步的响应消息，而非整个回合的累积消息。当回合因步骤上限停止并由服务器继续进行（AutoContinue）、AttemptCompletion 重试或 steer 折叠时，代码从 `result.response.messages` 重建下一轮提示。这导致继续的回合只携带最后一步的工具交换和提示（约 5 条消息），而丢失了之前约 200 条累积历史，模型需要从头重新探索仓库。

```typescript
// 问题代码（electron/server.ts 三处调用点）
// 1. steer 折叠
const responseMessages = await withTimeout(result.response, USAGE_METRICS_TIMEOUT_MS);

// 2. AttemptCompletion 重试
const responseMessages = await withTimeout(result.response, USAGE_METRICS_TIMEOUT_MS);

// 3. AutoContinue
const responseMessages = await withTimeout(result.response, USAGE_METRICS_TIMEOUT_MS);
```

**修复**：引入 `turnResponseMessages` 辅助函数，优先使用 AI SDK 7 的累积访问器 `responseMessages`，并回退到旧形状 `response.messages`。三处调用点全部替换为使用该辅助函数。

```typescript
// 修复代码（electron/server.ts）
const turnResponseMessages = (result: {
    responseMessages?: PromiseLike<ModelMessage[]>;
    response: PromiseLike<{ messages: ModelMessage[] }>;
}): Promise<{ messages: ModelMessage[] }> => {
    const all: PromiseLike<ModelMessage[]> = result.responseMessages ?? Promise.resolve(result.response).then(r => r.messages);
    return Promise.resolve(all).then(messages => ({ messages }));
};

// 三处调用点均替换为：
const responseMessages = await withTimeout(turnResponseMessages(result), USAGE_METRICS_TIMEOUT_MS);
```

### 问题 3: 评估驱动未显式配置工具列表、上下文窗口和时间预算

**文件**: `eval/frontierharness/alma-drive.mjs`, `eval/frontierharness/alma_fh_common.py`

**问题**：FrontierHarness 驱动程序在配置 Alma 线程时存在多处遗漏：
- **工具列表未设置**：`tools` 为 `null`，模型无法获得文件操作工具，所有 30 条试验轨迹中的 925 次工具调用的 922 次都是通过 Bash 完成的，文件读写使用 `cat`/`sed`/heredoc 等低效方式。
- **上下文窗口未配置**：Alma 默认假设 128k 上下文窗口，并在 80% 处开始压缩，而 Fireworks 为 kimi-k3 报告的实际上下文长度为 1048576，导致模型过早丢失上下文。
- **时间预算未提前停止**：`AGENT_TIMEOUT_SEC` 为 5400 秒，与外部 `timeout 5400` 相同，但外部超时还涵盖了检查点恢复和环境构建（开销 84~175 秒），导致 agent 可能被外部超时强制终止，无法正常收尾。
- **缺少中途提醒**：没有在预算结束前向 agent 发送时间检查 steering 消息，agent 可能持续调查而无法在期限内完成任务收尾。

**修复**：
- `alma-drive.mjs run` 新增 `--tools` 选项，默认 `Bash,BashOutput,KillShell,Read,Write,Edit,Glob,Grep`，显式传递工具列表。
- `alma-drive.mjs configure` 新增 `--context-window` 选项，默认 1048576，设置 `capabilityOverrides.contextWindow`。
- `alma_fh_common.py` 中 `AGENT_TIMEOUT_SEC` 从 5400 调整为 5000，确保 agent 在外部超时之前停止。
- `alma-drive.mjs run` 新增 `--steer-lead-sec`（默认 600），在预算剩余 600 秒时发送一条中途时间检查消息。

### 问题 4: 模型能力覆盖未在工具包装路径生效

**文件**: `electron/server.ts`, `electron/tools/agentExecutor.ts`, `eval/frontierharness/alma-drive.mjs`

**问题**：`getAIModel()` 和子代理首选模型路径根据 `supportsFunctionCalling()` 的结果决定是否将模型包装为基于文本的工具中间件，但 `supportsFunctionCalling()` 仅查询自动检测的能力目录。当 models.dev 不可达（离线或出口白名单）时，自定义提供商的模型解析为空能力，即使用户在设置中显式标记模型具备工具调用能力，所有工具调用仍会静默降级到 hermes 文本协议。

```typescript
// 问题代码（electron/server.ts）
const hasFunctionCalling = await supportsFunctionCalling(modelId, provider.type);
```

```typescript
// 问题代码（electron/tools/agentExecutor.ts）
const preferredProvider = await getUnifiedProvider(parsedModel.providerId);
const supportsTools = await supportsFunctionCalling(parsedModel.modelId, preferredProvider?.type);
```

**修复**：两个调用点均改为使用 `resolveModelCapabilities()`，该入口会合并每个模型的能力覆盖设置，正确反映用户显式声明的能力。

```typescript
// 修复代码（electron/server.ts）
const resolvedCapabilities = await resolveModelCapabilities(provider.id, modelId);
const hasFunctionCalling = resolvedCapabilities.functionCalling === true;
```

```typescript
// 修复代码（electron/tools/agentExecutor.ts）
const preferredCapabilities = await resolveModelCapabilities(parsedModel.providerId, parsedModel.modelId);
const supportsTools = preferredCapabilities.functionCalling === true;
```

同时，`alma-drive.mjs configure` 在为自定义提供商注册模型时，显式声明 `functionCalling: true` 的能力覆盖，避免评估环境因无法访问 models.dev 而降级。

### 问题 5: Runta 容器 init 不退出导致 Dockerfile RUN 步骤挂起

**文件**: `eval/frontierharness/run-task.sh`

**问题**：Runta 将容器运行时 `/usr/local/sbin/runc` 包装为指向 `/opt/runta/runta-runc` 的符号链接，该包装器会向每个容器注入 `/run/runta/runta-container-init` 作为 PID 1。该 init 进程在其子进程退出后不会自行退出，导致所有短生命周期容器挂起（`docker run --rm <image> true` 永不返回）。Pier 为 DeepSWE 任务构建独立的验证环境时运行 `tests/Dockerfile` 中的 RUN 步骤，因此首次 DeepSWE 试验在此处挂起，两次触发 1800 秒验证超时，未获得奖励。

**修复**：在 runner 启动前，检查 `/usr/local/sbin/runc` 是否是指向 `/opt/runta/runta-runc` 的符号链接，如果是，则将其改写为指向真实的 `/usr/bin/runc`。

```bash
# 修复代码（run-task.sh 新增片段）
if [ "$(readlink /usr/local/sbin/runc 2>/dev/null)" = /opt/runta/runta-runc ]; then
  ln -sfn /usr/bin/runc /usr/local/sbin/runc
fi
```

### 问题 6: Pier 命令参数错误与 DeepSWE 仓库引用缺失

**文件**: `eval/frontierharness/run-task.sh`, `eval/frontierharness/README.md`

**问题**：官方 DeepSWE 模板向 Pier 传递 `--output-dir`，但 `datacurve-pier==0.3.1`（固定版本）仅支持 `--jobs-dir`，导致命令被拒绝。此外，官方脚本尝试检出 `datacurve-ai/deep-swe` 的 `v1.1`，但该仓库只有 `v1.0.0` 标签，无法按模板完成供应。

```bash
# 问题代码（run-task.sh datacurve 分支）
pier run -p "/work/deep-swe/tasks/$TASK" --agent-import-path alma_pier_agent:AlmaAgent --model "$MODEL" \
  --output-dir "$JOBS"
```

**修复**：将 `--output-dir` 替换为 `--jobs-dir`，并在 README 中记录 deep-swe 引用必须固定为 commit `435ee89`（2026-08-06，最后一个在超时增加至 10800 秒之前的提交，且任务定义与 eval 仓库匹配）。

```bash
# 修复代码（run-task.sh datacurve 分支）
pier run -p "/work/deep-swe/tasks/$TASK" --agent-import-path alma_pier_agent:AlmaAgent --model "$MODEL" \
  --jobs-dir "$JOBS" -y
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `1c8bde6f` | fix(eval): pier 0.3.1 takes --jobs-dir; pin deep-swe to 435ee89 |
| `7e930b89` | fix(eval): work around Runta's non-exiting container init in FrontierHarness trials |
| `a55b7775` | fix(capabilities): honor functionCalling override on the tool-wrap path |
| `e67542d0` | docs(eval): record upstream PR #11 status and its egress probe |
| `692101d2` | fix(eval): frontierharness harness fixes from the trajectory review（核心修复：远程文件截断、响应历史、工具列表、上下文窗口、时间预算） |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **评估结果失真** | 高 | 模型因工具缺失全部使用 Bash，能力被严重低估 |
| **文件数据损坏** | 高 | Write 工具写入的文件可能被截断为 0 字节，工具却报告成功 |
| **上下文丢失** | 高 | 长回合在步骤上限后继续时丢失几乎全部历史，模型重新探索仓库，评估质量严重下降 |
| **试验超时** | 中 | Runta init 挂起导致 DeepSWE 验证环境构建超时，试验无奖励 |
| **工具调用协议降级** | 中 | 无法访问 models.dev 时，自定义模型即使声明能力也被降级为文本协议，降低效率 |
| **评估脚本不可用** | 中 | Pier 参数错误和 deep-swe 引用缺失使官方模板无法运行 |
| **对比可靠性受损** | 高 | 30 条 Alma 轨迹与 30 条 Pi 对照轨迹存在系统性差异，无法进行公平比较 |

## 经验教训

### 1. 并发文件操作必须使用原子语义

远程 `touchFile` 使用 exists-then-write 模式，在并发环境下会产生竞态。应该使用排他创建（`wx`）或原子操作来避免写入冲突。本地路径早已采用排他创建，但远程路径未同步更新，暴露了多环境一致性缺失。

**行动项**: 审查所有远程 daemon 的文件操作，统一使用原子语义；添加并发写入的集成测试。

### 2. SDK 升级后必须验证所有返回值的语义变化

AI SDK 7 改变了 `result.response` 的语义（从累积变为仅最后一步），但代码中多处依赖旧行为。升级 SDK 后没有对相关调用点进行语义验证，导致续写逻辑严重退化。

**行动项**: 建立 SDK 升级检查清单，包含所有使用的 API 返回值语义变化的验证；为关键续写路径添加单元测试覆盖长回合场景。

### 3. 评估框架配置必须显式化

评估驱动默认不设置工具列表和上下文窗口，导致模型无法使用专用工具、上下文过早压缩。隐式默认值不适合评估场景，因为评估结果必须可复现且不受默认环境差异影响。

**行动项**: 评估驱动所有配置项必须有明确默认值并记录在 README；在评估开始前校验关键配置（工具列表、上下文窗口、超时）是否设置。

### 4. 环境特定工作区必须预先探测

Runta 的 runc 包装导致容器 init 不退出，这在首次运行前无法预料。应该在评估前进行环境冒烟测试（如 `docker run --rm <image> true`），主动探测容器运行时的行为。

**行动项**: 在 `run-task.sh` 中加入环境预检步骤，探测 runc 包装、网络出口等关键环境行为；记录所有环境特定适配。

## 预防措施

### 短期

- [ ] 在 `run-task.sh` 中增加环境冒烟测试（容器短生命周期命令、网络出口检查）
- [ ] 为远程 daemon 的 `writeFile` 添加排他创建模式的单元测试
- [ ] 为 `turnResponseMessages` 添加覆盖 105 步以上回合的测试，验证消息数量
- [ ] 在评估驱动中增加配置校验，确保工具列表、上下文窗口、时间预算已设置
- [ ] 审查所有 `result.response` 的使用点，确认是否应使用 `responseMessages`

### 长期

- [ ] 将远程 daemon 文件操作抽象为统一接口，确保本地与远程路径语义一致
- [ ] 建立 AI SDK 升级回归测试套件，覆盖所有续写、steering、重试路径
- [ ] 在评估框架中实现配置模板，避免因默认值不一致导致评估偏差
- [ ] 将环境适配逻辑（如 runc 替换、出口策略）集中管理，并纳入版本控制

## 相关文档

- `electron/fileWatcher.ts` - 远程文件 touch 修复，使用排他创建
- `electron/remote/alma-remote-daemon.mjs` - 远程 daemon `writeFile` 支持 `exclusive` 模式
- `electron/server.ts` - 响应消息累积访问器 `turnResponseMessages`，三处续写调用点修复；函数调用能力覆盖修复
- `electron/tools/agentExecutor.ts` - 子代理首选模型能力覆盖修复
- `eval/frontierharness/alma-drive.mjs` - 评估驱动工具列表、上下文窗口、steer 时间预算修复；能力覆盖声明
- `eval/frontierharness/alma_fh_common.py` - 超时时间从 5400 调整为 5000
- `eval/frontierharness/README.md` - 记录上游状态、偏差说明、配置变更
- `eval/frontierharness/run-task.sh` - Runta runc 替换、Pier 参数修复、deep-swe ref 固定