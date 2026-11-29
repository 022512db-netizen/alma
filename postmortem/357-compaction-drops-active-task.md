# Postmortem: 上下文压缩之后，助手忘了自己正在做的任务

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-357 |
| **严重级别** | P1 - 严重（长任务半途停下，用户要重新交代） |
| **影响范围** | 所有会触发压缩的长对话：开局压缩、生成中途压缩、手动压缩、无 AI 摘要的截断兜底；桌面 / iOS / Android 共用同一服务端逻辑 |
| **发现** | 2026-11-29 21:35 用户反馈：「这个任务你 context 压缩之后，竟然就不做了吗？太过分了」 |

## 现象

压缩过一次以后，助手不再继续压缩前正在做的多步任务：它把摘要当作背景资料，回答完最后一条用户消息就停下，或者从头开始；分支名、worktree、构建号这些事实在摘要里也常被改写或漏掉。

## 根因

1. **任务状态在摘要的最后。** 压缩 prompt 的 9 个小节里，待办（7 Pending Tasks）、当前工作（8 Current Work）和下一步（9 Next Step）排在最末尾，摘要写长了或被截断时最先丢的就是它们；更新压缩（第二、三次）只要求"同样 9 节"，旧的未完成项可以在合并时悄悄消失。
2. **没有任何代码强制这些内容存在。** 摘要原样入库，缺了哪一节都没人发现。
3. **压缩之后没有人提醒模型"接着做"。** 回放时摘要包在 `<context_from_earlier_conversation>` 里，措辞是"背景资料"；压缩后的第一次生成里，没有任何东西把"你上一轮正在干什么"放到模型眼前。
4. **待办从不落盘。** TodoWrite 的列表只在进程内存里，压缩读不到，重启就没了。

## 修复（机制，不是加一句 prompt）

1. **`## Active work` 区块，摘要第一屏，固定 8 个字段**：Original request / Done / In progress / Not done (priority order) / Promised, not yet delivered / Waiting on / First next action / Hard facts (verbatim)。
   - prompt（`electron/context-compactor.ts` 的 `COMPACTION_SYSTEM_PROMPT` / `COMPACTION_UPDATE_SYSTEM_PROMPT`）只动了任务 / 待办部分：新增区块说明，删掉旧的 7/8/9 节，更新规则改为"按状态在字段间移动、绝不丢未完成项和硬事实"，重试后缀加一句"不要删短 Active work"。
   - **代码兜底**：`electron/active-work.ts` 的 `ensureActiveWork` 在每条压缩结果（AI 摘要、重试、截断兜底）上解析区块，缺失的字段从上一份摘要、落盘的 active-work.md、todos.json、原始对话按顺序补齐，硬事实（分支、worktree、pane id、构建号、CI run id、commit、版本号）从完整对话里确定性抽取后逐字追加。它是幂等的，多次压缩不会退化。
2. **压缩后第一次生成的恢复提示**：`compaction-view.ts` 在回放到"压缩后还没有助手回复"的那条摘要时，追加一段 `<system-reminder>`，内容是 Active work 原文加"继续未完成项，不要重新开始"。它只存在于发给模型的上下文里，从不写成消息行，所以任何客户端都不会把它渲染成用户气泡。生成中途的压缩用同一段文字替换原来的 continuation 消息。
3. **落盘**：`~/.config/alma/threads/<threadId>/active-work.md`（每次压缩写入）和 `todos.json`（每次 TodoWrite 写入，进程重启后惰性读回）。下一次压缩先读它们，作为 `<persisted-active-work>` 放在对话前面交给摘要模型，并参与代码兜底。
4. **Go 端同步**：`server-go/internal/compaction/activework.go` 逐字移植，`turns` 的四条压缩路径、`threadshttp` 的回放估算、`todos` 存储都接上；`testdata/active_work_vectors.json` 是 Node 生成、Go 逐字比对的共享向量。

## 验证

- `electron/active-work.test.ts`：塞满无关内容的长对话 → 压缩 → 断言 8 个字段齐全、硬事实逐字保留；连续压缩三次不退化；截断兜底；恢复提示只在压缩后第一次生成出现；todos.json 跨进程读回。
- `electron/active-work.vectors.test.ts` + Go `TestActiveWorkVectors`：两端逐字一致。
- 现有 `context-compactor` / `compaction-view` 用例、Go `turns` / `threadshttp` / `todos` 用例，以及 contract 的 C3–C9、R7a、B49 golden（node 重录，go 对齐）。

## 端到端验证中发现的第二个问题（0.4.1281 → ecc7c501e）

在沙盒里用真实模型跑 E2E（6 步任务，每轮插两段无关内容后压缩，压缩后发「继续」，共三轮）：三轮压缩后助手都接着做了下一步（第 3、4、5 步），四个硬事实逐字保留。但 Hard facts 每轮都在变长（447 → 707 → 1250 字符）：模型改写过的一行（比如一行「消息时间：…」）只要不能整行原样找到，代码就把旧写法补回去，还给它包上反引号，下一轮就成了"必须逐字保留"的事实，于是新旧写法越积越多。

修复：上一份摘要里的事实行，若它的所有标识符（反引号片段、含数字或斜杠的 ASCII 词：路径、编号、时间戳）都还在新摘要里，就算已覆盖，不再补回；补回的行保持原来的写法，不再强行包反引号。没有任何标识符的行仍然保守地补回。修复后同一 E2E：230 → 337 → 549 字符，新增的基本是模型新记下的事实。

## 教训

- 「逐字保留」只该针对标识符，不该针对模型写的整句；否则每次改写都会多出一行。端到端跑多轮才看得出这种慢性增长。
- 摘要里最重要的东西要放在最前面，并且用代码保证它存在；只靠 prompt 要求，模型总有一天会漏。
- "压缩后继续"是一个状态迁移，需要显式的恢复信号，不能指望模型从背景资料里自己推断。
- 待办这类跨轮状态必须落盘，进程内存不算记住了。
- 模型专用的内部提示不要落成消息行，否则客户端迟早会把它渲染成用户气泡。
