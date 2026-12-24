# Postmortem: FrontierHarness 评估更新

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-217 |
| **严重级别** | P3 - 一般（评估流程与文档准确性问题） |
| **影响范围** | 所有依赖 `eval/frontierharness` 目录生成 Alma 基准报告、复现 FrontierHarness 评估、与 Pi control 对照的人员 |
| **发生时间** | 2026-09-08 ~ 2026-09-09 |
| **持续时间** | 约 35 小时 |
| **修复 Commits** | 4 个 |

## 事故描述

FrontierHarness 评估目录在 2026-09-07 重跑及上游 eval 仓库合并 PR #11（`e837a70`）后暴露出多类问题，主要集中在评估结果的可计分性、可复现性和可比性上。

具体表现包括：

1. **Alma 效率指标缺失**：由于官方 `usage_details.py` 的 harness 注册表没有 `alma`，且 Alma 的逐调用 usage 日志未写入官方约定的 `agent/` 目录，报告中的 `turns`、`cost_first_cold_usd` 等效率列为空。
2. **文档与补丁腐化**：上游 `e837a70` 合并后吸入了原有 `providers.patch`、`run-trials.patch`、`FH_EXTRA_EGRESS` 等本地修复，但 README 仍指示操作者应用这些已删除的补丁，并沿用旧的偏差记录。
3. **错误的资源上限引入回归**：此前为了贴合 `task.toml` 的 `[environment]` 声明，Alma 驱动加入了每任务 systemd CPU/内存上限，但官方流程并未执行该限制。该上限导致 `anko-typed-variable-bindings` 从 pass 回落为 fail，单轮耗时上升 47%。
4. **评估暴露出的 Alma 产品缺陷**：Fireworks 的 NaN 生成故障被当作终态客户端错误，未重试；headless server 未继承 renderer 的 `chat.autoCompact` 默认值，导致 `gcode-to-text` 因 prompt 超长失败。

以上问题使 `alma-full-20260907-1339` 的官方计分数据不完整，且部分结果存在方法论瑕疵，需要修正文档、代码和度量流程。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-07 | 执行 Alma 全量重跑与 Pi control，暴露 usage log 缺失、资源上限回归、Fireworks NaN、headless auto-compact 关闭等问题 | — |
| 2026-09-08 01:50 | 记录 2026-09-07 重跑结果与 Pi control；记录 Runta 中断与三起重试 | `502e1fa0` |
| 2026-09-09 03:45 | 移除每任务资源上限，记录上游 `e837a70` 合并内容 | `dda9b755` |
| 2026-09-09 04:30 | 将 Alma 逐调用 usage 日志写入官方 `agent/` 目录，并注册到官方提取器 | `e8dcc10e` |
| 2026-09-09 12:16 | 折叠偏差 7/10/11/12，删除陈旧补丁引用，更新可比性声明 | `d5c30d04` |

## 根因分析

### 问题 1：官方计分器注册表缺少 `alma`，且 usage 日志未写入官方约定目录

**文件**: `eval/frontierharness/alma-drive.mjs`、`eval/frontierharness/eval-deviations.patch`

官方 `calculate-cost.py` 通过 `usage_details.extract_usage_details(<trial>/agent, harness)` 读取每个 harness 的逐调用 usage 日志，例如 `pi.txt`、`opencode.txt`、`hermes-calls.jsonl` 等。它使用一个固定 REGISTRY，其中没有 `alma`。

Alma 的 `fw-proxy.mjs` 实际上已经记录了每次上游 `chat/completions` response 的 usage block，但 `alma-drive.mjs` 的 `readProxyUsage` 只会把数据聚合成总量，不会把本次 trial 的切片写入 trial 的 `agent/` 目录。因此每个 Alma trial 在报告中得到：

- `turns: null`
- `first_turn_input_tokens: null`
- `first_turn_cached_tokens: null`
- `cost_first_cold_usd: null`
- `cache_hit_rate_normalized: null`

**问题代码**：

```javascript
async function readProxyUsage(sinceMs) {
    // ...
    const tot = { requests: 0, prompt: 0, cached: 0, completion: 0 };
    if (!fs.existsSync(p)) return tot;
    for (const line of fs.readFileSync(p, 'utf8').split('\n')) {
        // ...
    }
    return tot;
}

// 调用点
result.proxyUsage = await readProxyUsage(t0);
```

**修复**：`readProxyUsage` 增加 `agentDir` 参数，在处理日志时同时收集本 trial 的行，并在存在 `agentDir` 时写入 `fw-usage.jsonl`：

```javascript
async function readProxyUsage(sinceMs, agentDir) {
    // ...
    const mine = [];
    for (const line of fs.readFileSync(p, 'utf8').split('\n')) {
        if (!line.trim()) continue;
        try {
            const r = JSON.parse(line);
            if (r.t < sinceMs) continue;
            mine.push(line.trim());
            tot.requests += 1;
            tot.prompt += r.prompt ?? 0;
            tot.cached += r.cached ?? 0;
            tot.completion += r.completion ?? 0;
        } catch {}
    }
    if (agentDir) {
        try {
            fs.writeFileSync(path.join(agentDir, 'fw-usage.jsonl'), mine.length ? mine.join('\n') + '\n' : '');
        } catch {}
    }
    return tot;
}

// 调用点
result.proxyUsage = await readProxyUsage(t0, path.dirname(out));
```

同时在 `eval-deviations.patch` 中向官方提取器 REGISTRY 增加 `alma` 条目：

```python
"alma": ("fw-usage.jsonl", _alma)
```

`_alma` parser 与已注册的 `exo` parser 形状相同，采用 OpenAI 语义：`prompt` 包含 `cached`；没有返回 usage block 的调用不计为 turn。

### 问题 2：上游合并后本地偏差补丁与文档未同步折叠

**文件**: `eval/frontierharness/README.md`、`eval/frontierharness/eval-deviations.patch`

上游 PR #11 于 2026-09-08 合并为 `e837a70`，吸收了本目录原先需要本地维护的多个偏差：

- 固定 15-host trial allowlist
- `restore-system-runc.sh`
- `retry_transport`
- `systemd-run` trial launching

但 `eval/frontierharness/README.md` 仍保留旧的 `providers.patch`、`run-trials.patch` 和 `FH_EXTRA_EGRESS` 指令；偏差 7/10/11/12 仍描述为本地 deviation，导致操作者按 README 执行时会尝试应用已不存在的补丁文件，并误判 current pipeline 的可比性。

**问题文档**：

```markdown
-7. Trial-time allowlist (`FH_EXTRA_EGRESS`): with the official provider-plus-astral.sh
-   policy, Harbor cannot fetch the `terminal-bench@2.0` registry ...
```

```sh
# operator machine, in a clone of github.com/frontier-harness-eval/eval
patch -p1 < $ALMA/eval/frontierharness/provision-golden-checkpoint.patch
patch -p1 < $ALMA/eval/frontierharness/providers.patch
patch -p1 < $ALMA/eval/frontierharness/run-trials.patch   # deviations 11, 12
export FH_EXTRA_EGRESS=...
```

**修复文档**：

```markdown
+7. Trial-time egress allowlist. This is no longer a deviation, and the change
+   matters when comparing runs across dates. The merged pipeline ships a fixed
+   15-host allowlist ...
```

```sh
+git apply $ALMA/eval/frontierharness/eval-deviations.patch   # deviations 22, 23
```

README 还明确指出：2026-09-09 之前的运行使用了更宽的 allowlist，Pi control trajectory 显示 Pi 在任务中途使用 `pip` 和 `apt`，因此这些数字与 merged pipeline 上的运行**不可直接比较**。

### 问题 3：每任务 systemd 资源上限偏离官方流程并导致性能回退

**文件**: `eval/frontierharness/run-task.sh`、`eval/frontierharness/alma-drive.mjs`

此前 `run-task.sh` 根据 `tasks/<task>/task.toml` 的 `[environment] cpus / memory_mb` 导出 `ALMA_FH_CAP_CPUS` 和 `ALMA_FH_CAP_MEMORY_MB`，并由 `alma-drive.mjs` 在 Alma 进程树上套用 transient systemd scope，设置 `CPUQuota`、`MemoryMax`、`MemorySwapMax=0`。

但官方 pipeline 并没有这个行为：

- `run-trials.sh` 只设置一个统一的 runner timeout。
- `provision-golden-checkpoint.sh` 给每个 runtime 固定分配 4 vCPU / 8 GiB。
- Harbor 0.22.0 根本不读取 `[environment] cpus / memory_mb`。

因此该 cap 是**偏离参考流程**的设置，而不是向参考流程靠拢。更严重的是，在施加 cap 后，`anko-typed-variable-bindings` 从 pass（976 s / 1281 s）退化为 fail（1703 s），单轮耗时上升 47%。

**问题代码**：

```sh
export ALMA_FH_TIMEOUT_SEC="$1"
export ALMA_FH_CAP_CPUS="$2"
export ALMA_FH_CAP_MEMORY_MB="$3"
```

**修复代码**：

```sh
export ALMA_FH_TIMEOUT_SEC="$1"
# The second and third fields are the task's declared [environment]
# cpus / memory_mb, kept in the table for audit only: the official
# pipeline gives every trial the same 4 vCPU / 8 GiB runtime and does
# not read those keys, so neither does this runner.
```

同时修复了日志中重复的 `CPUQuota=` 前缀：

**问题代码**：

```javascript
log(`capped ${name}: CPUQuota=${prefix[prefix.indexOf('-p') + 1]} MemoryMax=${process.env.ALMA_FH_CAP_MEMORY_MB}M`);
```

**修复代码**：

```javascript
log(`capped ${name}: ${prefix[prefix.indexOf('-p') + 1]} MemoryMax=${process.env.ALMA_FH_CAP_MEMORY_MB}M`);
```

尽管 cap 代码仍保留在 `alma-drive.mjs` 中，但由两个环境变量触发，默认 unset 且 inert；`run-task.sh` 中的声明对仅用于审计。

### 问题 4：Fireworks 的 NaN 生成故障被当作客户端终态错误，未重试

**文件**: `eval/frontierharness/README.md`（记录，根因修复位于 `electron/server.ts`）

2026-09-07 的 Alma 全量运行中，`terminal-bench/extract-elf` 在第一次推理请求时收到 Fireworks HTTP 400 `invalid_request_error`：

```text
Floating point NaN (not-a-number) is detected in generation. It's likely a model issue
leading to overflow. Please contact Fireworks if it's a Fireworks-hosted model or check
your model weights if it's a custom model.
```

该错误被 `isRetryableError` 视为客户端错误（`isRetryable: false`），导致 trial 在 16 s 内结束，0 steps，$0 spent。实际上这是服务端 transient fault，应该重试。

修复思路：在 `electron/server.ts` 中按文本匹配该错误消息，并加入正常 backoff 重试；不单纯根据 HTTP 400 重试，避免对真正的 malformed request 无限重试。该修复不在本次 4 个 commits 的源代码 diff 中，但作为评估发现被记录在 `502e1fa0` 的 README 文档中。

### 问题 5：Headless server 未继承 renderer 的 `chat.autoCompact` 默认值

**文件**: `eval/frontierharness/README.md`（记录，根因修复位于 `src/lib/autoCompactDefaults.ts`）

`chat.autoCompact` 在 renderer 的 `defaultSettings` 中默认开启，阈值 80%。但只有 renderer 第一次保存设置时才会把该默认值写入 SQLite。Express server 直接从 SQLite 读取 `settingsData`，没有默认值层，因此 headless harness 驱动下 `chat.autoCompact === undefined`，自动压缩被禁用。

这导致 `gcode-to-text` 任务失败：agent 读取大文件后，prompt 从 13.5K token 增长到 481K，再到 1.35M token，被 Fireworks 拒绝：

```text
prompt is too long: 1348453 tokens exceeds maximum context length of 1048575
```

恢复路径记录：

```text
Auto compact is disabled, cannot recover from token limit error
```

该问题通过新增 `resolveAutoCompactSettings` 统一解析默认值，使 renderer default 和 server 的三个读取点共享同一辅助函数。`gcode-to-text` 因 agent 已经运行过而维持失败计分，未重跑。

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `d5c30d04` | eval(fh): fold deviations 7/10/11/12 into what the upstream merge covers |
| `e8dcc10e` | eval(frontierharness): give Alma a per-call usage log the official extractor reads |
| `dda9b755` | eval(frontierharness): drop the per-task resource cap, record the merged upstream |
| `502e1fa0` | docs(eval): record the 2026-09-07 FrontierHarness rerun and its Pi control |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **评估指标缺失** | 高 | 所有 Alma trial 的 `turns`、`first_turn_cached_tokens`、`cost_first_cold_usd`、`cache_hit_rate_normalized` 为 null，效率排名空白 |
| **评估可比性受损** | 高 | 2026-09-09 之前的运行使用更宽的 egress allowlist，无法与 merged pipeline 的官方结果直接比较 |
| **错误回归导致 pass/fail 变化** | 中 | 资源 cap 使 `anko-typed-variable-bindings` 从 pass 退化为 fail，每轮耗时上升 47% |
| **文档/脚本过时** | 中 | 操作者按 README 应用已删除的 `providers.patch`、`run-trials.patch` 会失败，或使用错误的 `FH_EXTRA_EGRESS` |
| **产品缺陷误判任务结果** | 中 | `extract-elf` 因 Fireworks NaN 未重试 16 s 失败；`gcode-to-text` 因 auto-compact 关闭导致 prompt 超长失败 |
| **证据与复现困难** | 低 | 旧的三个 patch 文件被合并删除，难以重建 2026-09-05 的运行条件 |

## 经验教训

### 1. 接入外部官方计分器时，必须显式注册 harness 并提供约定路径的逐调用日志

Alan 已经通过 `fw-proxy.mjs` 记录了完整的 usage 数据，但因为日志只在全局 `LOG_DIR/fw-usage.jsonl` 中，未落到官方 `agent/` 目录；同时官方 `usage_details.py` 的固定 REGISTRY 没有 `alma`，导致官方计分器静默返回 null。静默 null 比出错更危险，因为它会直接进入报告排名而不触发告警。

**行动项**: 每次完整运行前，用样本 trial 执行官方 `calculate-cost.py`，显式断言 `turns`、`first_turn_cached_tokens`、`cost_first_cold_usd` 非空；新增 harness 时必须同步更新官方 REGISTRY 对应的 patch。

### 2. 默认配置必须由单一解析层提供，尤其是 headless/server 场景

`chat.autoCompact` 的默认值只存在于 renderer 的 `defaultSettings` 中，headless server 直接读 SQLite，拿不到默认值。这是典型的“renderer 初始化依赖”问题：在没有 UI 的环境中，默认值永远不生效。

**行动项**: 所有读取设置的 server 侧路径都必须通过 `resolveAutoCompactSettings` 这类解析 helper；为 headless server 添加默认配置回归测试；避免在 renderer 首次保存时依赖数据库写入默认值。

### 3. 不要引入超出官方参考流程的资源限制，除非经过 A/B 验证

每任务 systemd cap 看似更忠实于 `task.toml` 的 `[environment]` 声明，但官方 pipeline 并不执行该声明。对候选 harness 单独施加 cap，非但没有提升可比性，反而造成 `anko-typed-variable-bindings` 明确回归。**更严格不等于更可比较**。

**行动项**: 对任何 deviation 性质的 runner 限制，先跑 A/B 小样本验证，并与官方 pipeline 行为对齐；若官方未读取某项声明，则 candidate 也不应读取，除非在文档中明确标注为 deviation 并测量影响。

### 4. 上游合并后必须第一时间折叠本地 patch，避免文档腐化

`e837a70` 合并后，`providers.patch`、`run-trials.patch` 已被吸收，但 README 仍指向它们，偏差 7/10/11/12 仍描述旧状态。这会让后续操作者产生误解，甚至执行失败。

**行动项**: 在跟踪的上游 eval 仓库出现合并或大版本更新时，立即重新生成 `eval-deviations.patch`，并扫描 README 中的 patch 引用；建立 stale patch 检测脚本。

## 预防措施

### 短期

- [ ] 对 `alma-drive.mjs` 写入 `fw-usage.jsonl` 的路径添加单元测试，确保样本 trial 中生成官方约定文件。
- [ ] 用 `calculate-cost.py` 对保留的 `anko-typed-variable-bindings` trial 进行 rescore，确认 `turns`、`cost_first_cold_usd` 等不再为 null。
- [ ] 移除 README 与脚本中所有对 `providers.patch`、`run-trials.patch`、`FH_EXTRA_EGRESS` 的引用。
- [ ] 在不带资源 cap 的情况下对 `anko-typed-variable-bindings` 做小样本验证，确认恢复 pass。
- [ ] 为 `resolveAutoCompactSettings` 添加 headless server 默认配置回归测试。

### 长期

- [ ] 建立 CI 任务，从 pinned upstream commit 自动生成 `eval-deviations.patch`，并与已提交 patch 做 diff。
- [ ] 建立“headless serve 默认配置”测试矩阵，覆盖所有 renderer-only 默认项。
- [ ] 跟踪 upstream eval 仓库 release 和 PR 合并，自动标记哪些本地 deviation 已被吸收。
- [ ] 在 `run.json` 中强制记录 `methodology_comparable` 与 egress policy 快照，报告生成时若不满足可比性则要求 matched control run。

## 相关文档

- `eval/frontierharness/README.md` - 主要文档，含偏差列表、运行指令、结果与可比性说明
- `eval/frontierharness/alma-drive.mjs` - Alma REST/WS 驱动，负责写入 trial 级 `fw-usage.jsonl`
- `eval/frontierharness/fw-proxy.mjs` - 记录所有上游 `chat/completions` response usage 的代理
- `eval/frontierharness/eval-deviations.patch` - 当前唯一保留的完整 deviation patch，对应上游 `e837a70`
- `eval/frontierharness/run-task.sh` - trial command template，维护 per-task `timeout_sec` 审计表
- `eval/frontierharness/provision-golden-checkpoint.patch` - 已被 `eval-deviations.patch` 替代的旧 patch
- `eval/frontierharness/providers.patch` - 已被上游吸收的旧 egress patch
- `eval/frontierharness/run-trials.patch` - 已被上游吸收的旧 transport recovery patch
- `eval/frontierharness/results/alma-full-20260907-1339/` - 2026-09-07 Alma 全量运行结果
- `eval/frontierharness/results/pi-control-20260907-1339/` - 2026-09-07 Pi control 运行结果
- `electron/server.ts` - Fireworks NaN 错误重试策略修复根因文件
- `src/lib/autoCompactDefaults.ts` - headless server `chat.autoCompact` 默认值统一解析 helper