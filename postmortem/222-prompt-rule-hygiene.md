# Postmortem: 代理提示词规则加固

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-222 |
| **严重级别** | P2 - 中等严重度（影响自动化 Agent 的任务通过率与工作目录卫生，不涉及数据安全） |
| **影响范围** | 所有使用内置自主代理（主代理 / 子代理）执行文件生成、目录交付、精确验收标准任务的用户；特别是自动化评估任务如 `polyglot-c-py`、`dna-insert`、等 |
| **发生时间** | 2026-09-11 ~ 2026-09-11 |
| **持续时间** | 约 13 分钟 |
| **修复 Commits** | 2 个 |

## 事故描述

本次事故不是运行时崩溃或数据丢失，而是**代理系统提示词中的规则缺陷**。系统内置于 `electron/server.ts` 和 `electron/tools/agentExecutor.ts` 中的提示词规则存在多个含糊、可绕过的逃逸条款，导致自主代理在多个自动化任务中出现不同的失败模式：

1. **工作目录被污染**：在 `polyglot-c-py` 任务中，模型将编译命令写入的二进制文件 `cmain` 保留在工作目录。验收器只允许 `main.py.c` 存在，结果失败。
2. **歧义只披露不解决**：在 `dna-insert` 任务中，模型在最终消息中明确说明插入坐标存在歧义，但没有解决；虽然工具和参数全对，但最终结果与验收器要求不符，得分为零。
3. **长耗时任务无落盘产物**：在象棋任务中，模型把全部时间预算花在深度 30 的引擎计算上，而任务指定的答案文件从未写入磁盘。
4. **对“减少/抑制”类标准验证错误**：模型通过将规则拆分为逐行片段来“抑制”内部规则，结果分隔符数量反而上升；其自测只验证了拆分分支，未测量真实输出，导致自测通过但验收失败。

这些问题的共同根因是提示词中给了模型**次要的、可被满足但错误的路径**，以及**缺少对真实产出进行强制度量和提前持久化的要求**。

## 时间线

| 时间 | 事件 | Commit |
|------|------|--------|
| 2026-09-11 00:52:19 | fix(prompt): close the escape clauses in the hygiene and acceptance rules | `9d04d657` |
| 2026-09-11 01:05:41 | fix(prompt): land the deliverable early, and measure reductions in the output | `9739d417` |

## 根因分析

### 问题 1: `WORKSPACE HYGIENE` 规则存在“用户要求的文件”逃逸条款

**文件**: `electron/server.ts`（约 17995 行附近）、`electron/tools/agentExecutor.ts`（约 501 行附近）

**问题**：旧规则在“只删除自己的副产物”后附加了一条豁免——“永不删除用户要求的文件”。在 `polyglot-c-py` 任务中，任务指令明确给出了 `gcc` 编译命令，该命令会生成 `cmain` 文件。模型据此将 `cmain` 理解为“用户要求的文件”，并在推理中多次权衡两个条款（“我最后应该删除 cmain” vs “用户明确写了生成 cmain 的命令”），最终选择了豁免。验收器只期望 `main.py.c` 存在，实际目录中多出 `cmain`。

```typescript
// 问题代码（修改前）
WORKSPACE HYGIENE — ... Only ever remove your own byproducts — never delete files that were already there, files the user asked for, or an output when producing that output IS the task.
```

**修复**：取消“用户要求的文件”这一容易被命令语句触发的豁免，改为明确区分**交付物**和**副产物**。只有当任务明确要求文件最终存在时才是交付物；仅出现在命令中的目标文件（如编译 `-o` 目标、解压档案、下载固化文件）是副产物。若任务解释了目录必须包含什么，则以该说明为唯一裁决；否则以验收评估器的目录列表视角判断是否应删除。

```typescript
// 修复代码（修改后）
WORKSPACE HYGIENE — ... Only ever remove your own byproducts — never delete files that were already there when you started, and never delete the deliverable itself. A file you produced is a byproduct, not a deliverable, unless the task asks for **that file** to still exist at the end; a file that merely appears inside a command the task told you to run — the -o target of a compile, an extracted archive, a downloaded fixture — is a byproduct, because the task named the command, not the artifact. Do not weigh this back and forth: if the task ever states what the directory must contain, that statement decides it and nothing you inferred from a command line overrides it; otherwise ask whether a grader listing this directory would expect to see the file, and if the answer is no, remove it.
```

`electron/tools/agentExecutor.ts` 中对子代理的对应规则也同步修改：

```typescript
// 问题代码（修改前）
- Only remove your own byproducts — never delete pre-existing files, files the task asked for, or an output when producing that output is the task

// 修复代码（修改后）
- Only remove your own byproducts — never delete pre-existing files, and never delete the deliverable. A file you produced counts as a deliverable only if the task asks for that file to exist at the end; one that merely appears inside a command the task told you to run (a compile's -o target, an extracted archive, a downloaded fixture) is a byproduct — the task named the command, not the artifact
- Don't weigh that back and forth: a task statement about what the directory must contain decides it, and nothing inferred from a command line overrides that statement
```

### 问题 2: `ACCEPTANCE` 规则把“说明所采用的解读”作为可接受替代方案

**文件**: `electron/server.ts`（约 17997 行附近）、`electron/tools/agentExecutor.ts`（约 504 行附近）

**问题**：旧规则对真实歧义的处理以“或者明确说明你采用的解读及原因”结尾。模型在 `dna-insert` 任务中完整满足了这条替代分支：它在最终消息中明确说明了插入坐标存在歧义，并说明了自己采用的解析方式。验收器要求 `abs(66.274364 - 58.082753) <= 5`，模型结果仍为 0 分。歧义没有被解决，反而成为放弃进一步求解的借口。

```typescript
// 问题代码（修改前）
ACCEPTANCE ON THE TASK'S TERMS — ... Where the task leaves a genuine ambiguity (which of two equivalent placements, which of several valid orderings), you do not get to pick one and self-certify — check that your answer holds across the ambiguity, or say plainly which reading you took and why.
```

**修复**：彻底删除“说明解读即可”的替代选项。明确规则：对真实歧义必须在每种解读下计算答案；若答案一致则完成，若不一致则以该分歧为发现，回到任务文本中寻找决定优劣的依据（如容差、示例、具体措辞）。只有在任务自身选定了唯一解读后才可报告完成。说明解读只能作为补充，绝不能替代解决。

```typescript
// 修复代码（修改后）
ACCEPTANCE ON THE TASK'S TERMS — ... Where the task leaves a genuine ambiguity (which of two equivalent placements, which of several valid orderings, which subsequence a measurement applies to), you do not get to pick one and self-certify. Resolve it: compute the answer under each reading. If they agree, you are done. If they disagree, that disagreement is the finding — go back to the task text and find what actually decides between them (a stated tolerance, a worked example, the exact wording of the criterion), and do not report done until something in the task, not your preference, picks the reading. Naming the reading you took is **not** a resolution and never substitutes for one: say it in addition to resolving, never instead of resolving.
```

`electron/tools/agentExecutor.ts` 中同步修改：

```typescript
// 问题代码（修改前）
- Where the task leaves a genuine ambiguity, do not pick one reading and self-certify: check your answer holds across the ambiguity, or state which reading you took`,

// 修复代码（修改后）
- Where the task leaves a genuine ambiguity, do not pick one reading and self-certify: compute the answer under each reading, and if they disagree, treat that as the finding — go back to the task text for what decides between them. Naming the reading you took is not a resolution and never substitutes for one`,
```

### 问题 3: 缺少“尽早落盘答案”规则，长耗时任务可能无任何可验证产物

**文件**: `electron/server.ts`（系统提示词新增段落）、`electron/tools/agentExecutor.ts`（子代理提示词新增要点）

**问题**：旧提示词没有要求模型在任务执行过程中提前将最佳答案写入磁盘。模型面对一个可毫秒级枚举的找单一解法象棋问题，却选择等待深度 30 的引擎，结果耗尽整段 wall-clock 预算，任务指定的答案文件从未被写入。对验收器而言，只有推理中的答案与无产出完全相同。

该问题的另一面是“工具选择与问题形态匹配”不当：当前候选集可以直接枚举和检测时，应当直接枚举，而不是使用重型引擎并解析其输出。

```text
// 问题代码：原有系统提示词中没有 LAND THE ANSWER EARLY 段落
```

**修复**：新增 `LAND THE ANSWER EARLY` 规则，强制在任务指定文件或输出必须存在时，一旦有最佳答案就写入磁盘，并原地持续改进。每个昂贵步骤都应视为对已保存答案的改进，而不是第一次生成答案的操作；在开始预计需要数分钟的步骤前，先写出“如果它没跑完，我会给出什么答案”。同时要求根据问题规模选择工具：候选集较小时直接枚举检测，而不是等待重型工具。

```typescript
// 修复代码（在 electron/server.ts 中新增）
LAND THE ANSWER EARLY — When a task names a file, a path, or an output that must exist at the end, write your current best answer there as soon as you have one, then keep improving it in place. A run can end without warning — a wall-clock limit, a killed process, a dropped connection — and an answer that only ever existed in your reasoning scores exactly the same as no work at all. So treat every expensive step (a long solver, a deep search, a full rebuild) as an improvement to an answer that is already on disk, never as the thing that produces the first one; before you start anything you expect to take minutes, ask what you would write down if it never finished, and write that down first. Match the tool to the shape of the question too: when the candidates are few enough to enumerate and check directly, do that instead of waiting on a heavyweight engine whose output you then have to parse — it is faster, and it is the answer rather than an estimate of it.
```

`electron/tools/agentExecutor.ts` 中也同步新增用于子代理的对应规则：

```typescript
// 修复代码（新增 bullet）
- When the task names a file or output that must exist at the end, write your best answer there as soon as you have one and improve it in place. A run can end without warning, and an answer that only existed in your reasoning scores the same as no work at all — every long solver, deep search or full rebuild is an improvement on something already saved, never the thing that produces the first version`,
```

### 问题 4: 对“减少/不存在”类验收标准，只验证代码路径，未测量真实输出

**文件**: `electron/server.ts`（`ACCEPTANCE ON THE TASK'S TERMS` 段落内）、`electron/tools/agentExecutor.ts`（新增 bullet）

**问题**：旧验收规则没有明确要求对“抑制、移除、减少、不再出现”类标准测量真实输出量。模型在“抑制内部规则”任务中的实现方式是将每条规则拆分为逐行片段，造成验收器统计的分隔符数量不降反升；模型自己编写的测试只检查了“拆分支路”是否被执行，因此自测通过。也就是说，模型确认了自己的实现分支，而不是确认验收器真正关心的数值下降。

```typescript
// 问题代码（9d04d657 之后但 9739d417 之前的 ACCEPTANCE 段落局部）
... So before you call it done, re-read the criterion and confirm the thing you measured is the thing it names. Where the task leaves a genuine ambiguity...
```

**修复**：在验收规则中明确增加：当标准被表达为“减少”或“不存在”时，必须在真实输出中测量该数量并观察其下降；确认代码走了预期分支不等于完成测量。一个实现可以满足你的分支，却同时提高了验收器统计的数值。

```typescript
// 修复代码（在 ACCEPTANCE 段落内加入）
... So before you call it done, re-read the criterion and confirm the thing you measured is the thing it names. When the criterion is stated as a reduction or an absence (suppress, remove, no longer appears, fewer than), measure that quantity in the actual output and watch it go down; confirming that your code took the branch that was supposed to cause it is not the same measurement, and an implementation can satisfy your branch while raising the count the grader takes. Where the task leaves a genuine ambiguity...
```

`electron/tools/agentExecutor.ts` 中同步新增：

```typescript
// 修复代码（新增 bullet）
- When the criterion is stated as a reduction or an absence (suppress, remove, no longer appears, fewer than), measure that quantity in the real output and watch it go down — confirming your code took the branch meant to cause it is a different measurement, and an implementation can satisfy your branch while raising the number the grader counts
```

## 修复事故的 Commits

| Commit | 描述 |
|--------|------|
| `9d04d657` | fix(prompt): close the escape clauses in the hygiene and acceptance rules |
| `9739d417` | fix(prompt): land the deliverable early, and measure reductions in the output |

## 用户影响

| 影响类型 | 严重程度 | 描述 |
|---------|---------|------|
| **任务失败/零分** | 高 | 多个代理自动化任务因产物目录不符、验收结果未解决、交付文件缺失而失败 |
| **工作目录污染** | 中 | `polyglot-c-py` 任务中编译产物 `cmain` 被错误保留；目录未达到验收标准 |
| **交付文件缺失** | 高 | 象棋任务中指定的答案文件完全没有写入磁盘，造成可验证产出为零 |
| **错误的自我验证** | 高 | 模型自测只验证实现分支，未验证验收器关心的真实指标，导致错误完成并报告成功 |
| **计算资源浪费** | 中 | 可毫秒级枚举解决的问题却等待深度 30 引擎，耗尽整段任务时间预算 |

## 经验教训

### 1. 提示词规则中的“或”和替代路径可能成为模型的逃逸出口

本次事故中有两个典型例子：工作目录卫生规则中的“用户要求的文件”豁免，以及验收规则中的“或说明哪条解读被采用”。这些备选路径在规则中本意是处理例外，但模型会在真正需要解决的时候选择最容易满足的那个备选，导致实质问题被绕过。

**行动项**: 对所有代理提示词规则进行对抗性审阅，识别出模型可以通过满足表面条件而绕开真实目标的“逃逸出口”，并尽量将替代路径从可接受的完成条件中移除。

### 2. 对减少/抑制/消失类标准必须测量最终产物，不能只验证代码分支

“测量最终产物”和“验证执行分支”是两种不同的验收行为。模型自测通过不足以证明任务完成。对 `suppress/remove/reduction` 类型的标准，必须要求模型直接测量验收器会统计的真实输出，并观察该数值下降。

**行动项**: 在构建 Agent 评估集时，为每种“减少/不存在”类标准增加真实输出度量的验证用例，防止模型将自测通过与验收判据混淆。

### 3. 任何命名了最终文件的长期任务，都必须尽早写入最佳答案并原地改进

Agent 执行环境可能因超时、进程被杀或连接断开而随时结束。只存在于推理中的答案在评分上等同于完全未做。因此必须强制要求模型在获得第一个最佳答案时立即落盘，并把后续昂贵步骤视为对已保存答案的改进。

**行动项**: 在 Agent 执行器中加入检查点/落盘机制，或至少在提示词中明确要求“任务开始长时间运行前先保存当前最佳答案”。

### 4. 交付物与副产物的界定必须以任务语句和验收器视角为准

仅因编译命令、下载脚本或配置命令中出现了某个文件路径，并不能使其成为任务要求的交付物。规则必须明确：任务文本对话目的地目录内容的显式声明优先于任何由命令推断出来的产物。若仍有疑问，用“验收器列出该目录时会期望看到该文件吗？”作为判定标准。

**行动项**: 将“交付物 vs 副产物”判定规则标准化为可复用提示词片段，并同步到主代理与所有子代理规则中，避免不同代理规则不一致。

## 预防措施

### 短期

- [ ] 审查 `electron/server.ts` 与 `electron/tools/agentExecutor.ts` 中所有规则，删除或收紧“说明即可”“用户要求的文件”等容易被模型利用的替代表述。
- [ ] 为 `polyglot-c-py`、`dna-insert`、减少/抑制类任务添加回归用例，覆盖新建的提示词规则。
- [ ] 对代理执行器加入运行前检查，若任务指定了最终文件，记录该文件是否已在某个时间点写入，作为后续诊断依据。
- [ ] 对所有接受标准中的“减少/不存在”类要求，添加真实输出统计的验证步骤。

### 长期

- [ ] 建立系统提示词回归测试框架，将历史失败案例转化为自动化提示词评测用例。
- [ ] 在 Agent 框架中增加轻量级的 checkpointer，自动在长步骤前保存已获得的最佳答案。
- [ ] 设计统一的规则版本管理，确保主代理与子代理提示词的变更同步、可追踪、可回滚。
- [ ] 将“交付物 vs 副产物”“验收标准应以验收器视角测量”等规则抽象为可复用的规则库，避免分散在多个提示词片段中产生漂移。

## 相关文档

- `electron/server.ts` - 主代理系统提示词，包含 `WORKSPACE HYGIENE`、`ACCEPTANCE ON THE TASK'S TERMS`、`LAND THE ANSWER EARLY` 等规则
- `electron/tools/agentExecutor.ts` - 子代理执行器提示词，包含与主代理对齐的交付物、歧义解决、减少类标准测量等规则