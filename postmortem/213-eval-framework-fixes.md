# Postmortem: 评估框架修复

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-213 |
| **严重级别** | P2 - 一般（影响评估框架正确性与部分 provider 兼容性） |
| **影响范围** | 所有使用 `eval/runner.mjs` 运行评估、使用 `eval/build-manifest.mjs` 生成 manifest、以及通过 Alma 连接 strict OpenAI-compatible 端点的用户 |
| **发生时间** | 2026-09-01 ~ 2026-09-02 |
| **持续时间** | 约 12 小时 11 分钟 |
| **修复 Commits** | 4 个 |

## 事故描述

本次事故由评估框架 `eval/runner.mjs`、`eval/build-manifest.mjs` 以及 `electron/server.ts` 中多个相互独立的缺陷同时暴露引起。问题不是单一线上功能中断，而是导致评估结果不可信、任务在可解情况下失败、运行中断以及真实配置错误被掩盖。

具体表现包括：

1. 当 provider 配置错误导致生成从未真正启动时，等待逻辑将任务预算耗尽并报告 `TIMED OUT`，而不是抛出明确的启动错误。
2. 路径解析错误导致绝对 `--out` 被错误拼接到工作目录下，形成嵌套目录镜像；manifest 中的相对路径从 `process.cwd()` 解析，在非 manifest 目录运行时触发 `ENOENT`。
3. 并发 worker 下载 in-container node 二进制文件时发生竞态，可能损坏缓存目录。
4. Terminal-Bench 任务因采信再发布副本中的错误网络策略，被以无网络模式运行，导致参考解法需要网络的任务无法完成。
5. strict OpenAI-compatible 端点因收到 Anthropic 专有 `cache_control` 字段而整体拒绝请求，导致生成流为空并最终超时。
6. workspace 创建未处理 409，中断后重跑无法恢复。

这些问题影响了评估套件的准确性、可诊断性和恢复能力。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-01 17:00 | 修复 manifest 相对路径解析和 node fetch 并发竞态 | `53888e10` |
| 2026-09-01 19:02 | 修复 Anthropic `cache_control` 泄漏到 strict OpenAI 端点；workspace 创建幂等化 | `8942d7bb` |
| 2026-09-02 04:34 | 修复网络策略从错误的再发布副本读取 | `dba464dc` |
| 2026-09-02 05:11 | 修复 turn 从未启动时快速失败，并正确处理绝对 `--out` | `7c784350` |

## 根因分析

核心问题不是单一根因，而是评估框架在路径解析、异步状态观测、配置来源信任、协议适配和资源生命周期管理上存在多个错误的默认假设。以下按提交拆解具体问题。

### 问题 1: 异步 turn 等待逻辑无法区分“慢”与“从未开始”

**文件**: `eval/runner.mjs`  
**来源 Commit**: `7c784350`

**问题**：`waitForTurn` 只观察 `isGenerating`。如果生成从未真正开始（例如 provider 配置错误、模型不可用、socket 失效），它与慢 agent 在 `isGenerating` 维度上无法区分。原逻辑会一直轮询直到任务 agent 预算耗尽并返回 `false`，最终表现为 `TIMED OUT`。一个错误的 provider 配置因此会在整个评估套件中产生看似合理的超时，而不是一个清晰的错误。

```javascript
// 问题代码
async function waitForTurn(threadId, timeoutSec) {
    const deadline = Date.now() + timeoutSec * 1000;
    let sawGenerating = false;
    while (Date.now() < deadline) {
        await sleep(5000);
        try {
            const t = await api('GET', `/api/threads/${threadId}`);
            if (t.isGenerating) sawGenerating = true;
            else if (sawGenerating) return true;
        } catch {
            /* transient */
        }
    }
    return false;
}
```

**修复**：为 turn 开始设定一个受限窗口 `startBy`。如果在该窗口内从未观察到 `isGenerating`，则立即抛出错误，并从 thread 消息中提取错误文本。

```javascript
// 修复代码
function describeThreadError(t) {
    const msgs = t?.messages ?? t?.thread?.messages ?? [];
    for (const m of [...msgs].reverse()) {
        for (const p of m?.parts ?? []) {
            const txt = p?.errorText || p?.text || '';
            if (/error|unsupported|unauthorized|forbidden|not found|invalid/i.test(txt)) return txt.slice(0, 300);
        }
    }
    return null;
}

async function waitForTurn(threadId, timeoutSec) {
    const deadline = Date.now() + timeoutSec * 1000;
    const startBy = Date.now() + Math.min(120_000, timeoutSec * 1000);
    let sawGenerating = false;
    while (Date.now() < deadline) {
        await sleep(5000);
        let t;
        try {
            t = await api('GET', `/api/threads/${threadId}`);
        } catch {
            continue; /* transient */
        }
        if (t.isGenerating) sawGenerating = true;
        else if (sawGenerating) return true;
        else if (Date.now() > startBy) {
            const why = describeThreadError(t) || 'no error recorded on the thread — check the Alma log and the provider config';
            throw new Error(`generation never started: ${why}`);
        }
    }
    return false;
}
```

### 问题 2: 绝对 `--out` 被错误拼接到工作目录下

**文件**: `eval/runner.mjs`  
**来源 Commit**: `7c784350`

**问题**：`RESULTS_DIR` 使用 `path.join(WORKDIR, --out)`。当 `--out` 是绝对路径时，`path.join` 不会像 `path.resolve` 那样覆盖前缀，而是将其追加到 `WORKDIR` 下，形成一个嵌套的完整路径镜像。下一次运行的 resume 检查可能读取空的目标目录并重跑已完成任务，或读取嵌套目录并跳过调用者以为已经清理的任务。

```javascript
// 问题代码
const RESULTS_DIR = path.join(WORKDIR, arg('out', 'results'));
```

**修复**：改用 `path.resolve`，使绝对 `--out` 落在调用者指定的位置。

```javascript
// 修复代码
// resolve, not join: an absolute --out must land where the caller said, not
// get appended under the work dir (which silently created a nested mirror).
const RESULTS_DIR = path.resolve(WORKDIR, arg('out', 'results'));
```

### 问题 3: Manifest 相对路径基于 `process.cwd()` 解析

**文件**: `eval/runner.mjs`  
**来源 Commit**: `53888e10`

**问题**：manifest 中的 `instruction` 和 `testsDir` 可能是相对路径。原代码直接将这些相对路径交给后续逻辑，而后续逻辑默认基于 `process.cwd()` 解析。当 runner 从与 manifest 不同的目录启动时，会命中 `ENOENT`。

```javascript
// 问题代码
const tasks = JSON.parse(fs.readFileSync(path.resolve(MANIFEST), 'utf8')).filter(t => {
    if (ONLY) return ONLY.includes(t.id);
    if (FAMILY) return t.family === FAMILY || (FAMILY === 'tb' && t.family === 'terminal-bench') || (FAMILY === 'swe' && t.family === 'deep-swe');
    return true;
});
```

**修复**：引入 `MANIFEST_DIR` 和 `resolveRel`，将相对路径统一解析为相对 manifest 所在目录。

```javascript
// 修复代码
const MANIFEST_DIR = path.dirname(path.resolve(MANIFEST));
// Manifest paths (instruction, testsDir) may be relative — resolve them against
// the manifest's own directory so the runner works from any CWD.
const resolveRel = p => (p && !path.isAbsolute(p) ? path.join(MANIFEST_DIR, p) : p);
const tasks = JSON.parse(fs.readFileSync(path.resolve(MANIFEST), 'utf8'))
    .map(t => ({ ...t, instruction: resolveRel(t.instruction), testsDir: resolveRel(t.testsDir) }))
    .filter(t => {
        if (ONLY) return ONLY.includes(t.id);
        if (FAMILY) return t.family === FAMILY || (FAMILY === 'tb' && t.family === 'terminal-bench') || (FAMILY === 'swe' && t.family === 'deep-swe');
        return true;
    });
```

### 问题 4: 并发 worker 下载 node 二进制时发生竞态

**文件**: `eval/runner.mjs`  
**来源 Commit**: `53888e10`

**问题**：并发 worker 各自将 in-container node 下载到同一个缓存路径。一个 worker 的 `rm -rf` 可能删除另一个 worker 的 `mv` 所需目录，导致并发运行时的竞态崩溃。

```javascript
// 问题代码
async function nodeBinaryFor(arch) {
    if (NODE_BINARY_ARG) return NODE_BINARY_ARG;
    const tag = arch === 'aarch64' || arch === 'arm64' ? 'arm64' : 'x64';
    const cacheDir = path.join(WORKDIR, 'node-cache');
    fs.mkdirSync(cacheDir, { recursive: true });
    const dest = path.join(cacheDir, `node-linux-${tag}`);
    // ...
}
```

**修复**：使用 `Map` 保存每个 arch 的 in-flight Promise，使并发 worker 共享同一次下载。

```javascript
// 修复代码
const nodeFetchInflight = new Map(); // tag → Promise<dest>, so concurrent workers share one download
function nodeBinaryFor(arch) {
    if (NODE_BINARY_ARG) return Promise.resolve(NODE_BINARY_ARG);
    const tag = arch === 'aarch64' || arch === 'arm64' ? 'arm64' : 'x64';
    if (nodeFetchInflight.has(tag)) return nodeFetchInflight.get(tag);
    const p = fetchNode(tag);
    nodeFetchInflight.set(tag, p);
    return p;
}

async function fetchNode(tag) {
    const cacheDir = path.join(WORKDIR, 'node-cache');
    fs.mkdirSync(cacheDir, { recursive: true });
    const dest = path.join(cacheDir, `node-linux-${tag}`);
    // ...
}
```

### 问题 5: 网络策略采信了再发布副本而忽略上游权威来源

**文件**: `eval/build-manifest.mjs`  
**来源 Commit**: `dba464dc`

**问题**：`runta-eval-results` 再发布的所有 21 个 Terminal-Bench `task.toml` 都带有 `allow_internet = false`，而实际上游 `terminal-bench-2.1` 对所有 21 个任务都声明 `allow_internet = true`。参考解法依赖网络：例如 `build-cython-ext` 的 `solve.sh` 会执行 `git clone` 和 `pip install cython`，镜像中根本没有 `pyknotid`，因此离线时任务不可解。但发布方声称 12/12 harness 通过。构建 manifest 时采信再发布副本，导致这些任务被错误地以 `--network none` 运行。

```javascript
// 问题代码
const netOff = bool(toml, 'allow_internet') === false || /network_mode\s*=\s*"no-network"/.test(toml);
const testsDir = family === 'terminal-bench' ? path.join(TB, 'tasks', id, 'tests') : path.join(SWE, 'tasks', id, 'tests');
```

**修复**：当存在上游 `task.toml` 时，优先读取其网络策略；否则回退到再发布副本。DeepSWE 不受影响，因为两份副本都声明 `network_mode = "no-network"`。

```javascript
// 修复代码
const upstreamDir = family === 'terminal-bench' ? path.join(TB, 'tasks', id) : path.join(SWE, 'tasks', id);
const testsDir = path.join(upstreamDir, 'tests');
// Network policy comes from the ORIGINATING suite, not from the re-publication.
const upstreamTomlPath = path.join(upstreamDir, 'task.toml');
const netToml = fs.existsSync(upstreamTomlPath) ? fs.readFileSync(upstreamTomlPath, 'utf8') : toml;
const netOff = bool(netToml, 'allow_internet') === false || /network_mode\s*=\s*"no-network"/.test(netToml);
```

### 问题 6: Anthropic 专有 `cache_control` 被发送到 strict OpenAI-compatible 端点

**文件**: `electron/server.ts`  
**来源 Commit**: `8942d7bb`

**问题**：`cache_control` 是 Anthropic 专有字段，不属于 OpenAI 规范。Alma 对所有 provider 都附加该字段，strict OpenAI-compatible 端点（如 Fireworks）会整体拒绝请求：

```
400 "2 request validation errors: Extra inputs are not permitted,
     field: 'messages[0].cache_control'"
```

这会导致生成流为空，agent 无动作并运行到超时。

```typescript
// 问题代码
const PROMPT_CACHE_PROVIDER_OPTIONS: Record<string, Record<string, any>> = {
    anthropic: {
        cacheControl: { type: 'ephemeral' },
    },
    openrouter: {
        cacheControl: { type: 'ephemeral' },
    },
    bedrock: {
        cachePoint: { type: 'default' },
    },
    openaiCompatible: {
        cache_control: { type: 'ephemeral' },
    },
    copilot: {
        copilot_cache_control: { type: 'ephemeral' },
    },
};
```

**修复**：通过 `ALMA_NO_OPENAI_CACHE_CONTROL=1` 环境变量删除 `openaiCompatible` 的专有字段；其他 provider 和默认行为不变。

```typescript
// 修复代码
const PROMPT_CACHE_PROVIDER_OPTIONS: Record<string, Record<string, any>> = (() => {
    const opts: Record<string, Record<string, any>> = {
        anthropic: { cacheControl: { type: 'ephemeral' } },
        openrouter: { cacheControl: { type: 'ephemeral' } },
        bedrock: { cachePoint: { type: 'default' } },
        openaiCompatible: { cache_control: { type: 'ephemeral' } },
        copilot: { copilot_cache_control: { type: 'ephemeral' } },
    };
    // Strict OpenAI-compatible endpoints reject Anthropic-proprietary cache_control.
    if (process.env.ALMA_NO_OPENAI_CACHE_CONTROL === '1') {
        delete opts.openaiCompatible;
    }
    return opts;
})();
```

### 问题 7: workspace 创建非幂等

**文件**: `eval/runner.mjs`  
**来源 Commit**: `8942d7bb`

**问题**：中断的运行会留下 workspace，下一次运行再次 `POST /api/workspaces` 会收到 409，导致 runner 终止。

```javascript
// 问题代码
const ws = await api('POST', '/api/workspaces', {
    path: task.workdir || '/app',
    name: `${PREFIX}${task.id}`,
    remoteHostId: hostId,
});
```

**修复**：捕获创建错误后，查询现有 workspace 并按 `remoteHostId` 和 `path` 复用；若不存在才抛出原错误。

```javascript
// 修复代码
let ws = await api('POST', '/api/workspaces', {
    path: task.workdir || '/app',
    name: `${PREFIX}${task.id}`,
    remoteHostId: hostId,
}).catch(e => ({ __err: String(e) }));

if (ws.__err) {
    const all = await api('GET', '/api/workspaces').catch(() => []);
    const existing = Array.isArray(all)
        ? all.find(w => w.remoteHostId === hostId && w.path === (task.workdir || '/app'))
        : null;
    if (!existing) throw new Error(ws.__err);
    ws = { workspace: existing };
}
```

## 复现步骤

1. **路径问题**：从非 manifest 目录运行 runner，或传入绝对 `--out`，观察 `ENOENT` 或结果被写入嵌套目录。
2. **并发下载竞态**：设置 `--concurrency > 1` 且在冷缓存下运行，观察 node-cache 目录竞态错误。
3. **网络策略错误**：使用 `runta-eval-results` 构建的 manifest 运行 Terminal-Bench 任务，观察需要网络的任务离线失败。
4. **协议兼容错误**：连接 strict OpenAI-compatible 端点进行生成，观察 400 错误或空流超时。
5. **中断恢复**：运行任务后中断，再次以相同 prefix 运行，观察 workspace 创建 409。

## 修复方案

- **异步状态观测**：为 `waitForTurn` 增加 `startBy` 启动窗口，并新增 `describeThreadError` 提取 thread 内错误文本。
- **路径解析**：将 `RESULTS_DIR` 改为 `path.resolve`；引入 `MANIFEST_DIR` 和 `resolveRel` 解析 manifest 相对路径。
- **并发下载**：使用 `nodeFetchInflight` Map 共享同一 arch 的下载 Promise。
- **配置来源**：网络策略优先读取上游 `task.toml`。
- **协议适配**：通过 `ALMA_NO_OPENAI_CACHE_CONTROL=1` 删除 strict OpenAI 端点不接受的专有字段。
- **资源幂等**：workspace 创建遇到 409 时查询并复用现有 workspace。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `7c784350` | fix(eval): fail fast when a turn never starts, and honour an absolute --out |
| `53888e10` | fix(eval): resolve manifest paths relative to the manifest, and lock the node fetch |
| `dba464dc` | fix(eval): take network policy from the originating suite, not the re-publication |
| `8942d7bb` | fix: don't send Anthropic cache_control to strict OpenAI-compatible endpoints; idempotent workspace setup |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **评估可靠性** | 高 | Terminal-Bench 可解任务因错误网络策略被判定失败 |
| **故障可诊断性** | 高 | 配置错误被包装为 `TIMED OUT`，难以快速定位真实原因 |
| **路径正确性** | 中 | 不同 CWD 或绝对 `--out` 导致 `ENOENT` 或结果写入错误位置 |
| **并发稳定性** | 中 | 并发 worker 下载 node 二进制时可能竞态损坏缓存 |
| **协议兼容性** | 高 | strict OpenAI-compatible 端点拒绝携带 `cache_control` 的请求，生成完全失败 |
| **恢复能力** | 中 | 中断后重跑因 workspace 409 终止，无法自动恢复 |

## 经验教训

### 1. 异步状态检测必须区分“慢”与“从未发生”

单一布尔状态 `isGenerating` 无法描述异步任务的生命周期。需要为关键状态转换设置独立的启动超时，并在失败时携带尽可能多的错误上下文。

**行动项**：为所有关键异步等待逻辑增加明确的启动窗口和错误提取机制。

### 2. 路径解析必须显式选择 `path.join` 或 `path.resolve`，并明确基准目录

`path.join` 和 `path.resolve` 对绝对路径的行为不同；相对路径的基准目录不能依赖 `process.cwd()`。

**行动项**：审计所有 CLI 路径参数和 manifest 路径解析，使用 `path.resolve` 处理绝对路径，并为 manifest 相对路径显式指定基准目录。

### 3. 配置来源必须追溯权威上游，协议字段必须按 provider 裁剪

再发布副本可能覆盖或丢失上游配置；专有协议字段不能全局附加到所有 provider。

**行动项**：为评估配置建立优先级策略，优先读取上游权威来源；建立 provider capability matrix，避免向不兼容端点发送专有字段。

### 4. 共享资源与资源创建必须具备幂等和并发保护

并发下载同一缓存路径需要 in-flight 共享；资源创建 API 需要处理 409 并复用已有资源。

**行动项**：封装共享资源的并发安全下载逻辑；为 workspace、host 等资源创建封装幂等函数。

## 预防措施

### 短期

- [ ] 为 eval runner 增加路径解析测试，覆盖相对路径、绝对 `--out` 和不同 CWD 场景
- [ ] 增加 strict OpenAI-compatible 端点的集成测试，覆盖 `cache_control` 环境变量行为
- [ ] 为 `waitForTurn` 增加“从未开始”场景的测试，验证能抛出明确错误
- [ ] 为 workspace 创建和 node cache 增加并发与中断恢复测试

### 长期

- [ ] 将 manifest 构建固定到上游 commit，避免再发布元数据漂移
- [ ] 将 runner 异步等待重构为状态机，明确启动超时、运行中、完成和失败状态
- [ ] 建立 provider 协议适配层，系统化处理 Anthropic/OpenAI-compatible 字段差异
- [ ] 建立资源生命周期管理工具库，统一处理幂等创建、并发下载和缓存清理

## 相关文档

- `eval/runner.mjs` - 评估运行器核心逻辑：turn 等待、路径解析、node cache、workspace 幂等
- `eval/build-manifest.mjs` - manifest 构建逻辑：网络策略来源选择
- `electron/server.ts` - 服务端 provider 配置：prompt cache 字段裁剪
- `terminal-bench/tasks/*/task.toml` - 上游 Terminal-Bench 任务配置，网络策略权威来源
- `runta-eval-results/tasks/*/task.toml` - 再发布任务配置，存在错误网络策略副本