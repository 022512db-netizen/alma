# Postmortem: 上下文压缩的产出又乱又脏，还丢硬事实

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-358 |
| **严重级别** | P1 - 严重（压缩后丢任务、丢路径/编号，接着干活要重新问用户） |
| **影响范围** | alma-server 的自动/手动压缩（Node `electron/context-compactor.ts` 与 Go `server-go/internal/compaction`），桌面、iOS、Android 显示的都是同一份摘要 |
| **发现** | 2026-11-29 用户："我看了一下你的压缩文本，感觉好乱呀，好脏啊。你真正学习一下，真正高级、先进的压缩是压缩成什么样子的。" |

## 现象

真实线程 `mw10y977w8iyg5jy4ig` 第 3 次压缩的产出（2,262 词）：

- 按时间写的叙事长段（"首先…然后…"），读完才知道现在在干什么；
- 关键事实和流水账一个权重：commit 列表、早已解决的报错、工具输出片段和"还在跑的 pane"混在一起；
- 同一件事在 "Key Technical Concepts"、"Problem Solving"、"Pending Tasks" 里各说一遍，还有半截句子；
- 结构每次都不一样（标题数、顺序随模型发挥），连续合并几次后越来越长（实测旧 prompt 三轮后 4,948 词）。

更严重的是丢东西：往这段 213 条消息的真实对话里埋 24 条硬事实（路径、分支、pane、build、端口、CI 链接、用户原话规则），旧 prompt 首轮只留下 7–10 条，三轮合并后只剩 6–12 条——用户说过的"语音改动一定要在真机上测"也会在第二、三轮被合并掉。

## 根因

1. **prompt 要的是"总结"，不是"交接"。** 旧 prompt 的 9 个编号小节（Primary Request / Key Technical Concepts / Files and Code / Errors / Problem Solving / All user messages / Pending / Current Work / Next Step）是按"发生了什么"组织的，天然导向时间线叙事；没有"一屏结论"，也没有"只写一次"的约束。
2. **硬事实没有专门的位置和规则。** 标识符散落在叙事里，模型压缩时按"重要性"取舍，一次只提过一回的 worktree、pane、build 号最先被删。
3. **合并是"重新总结总结"。** 第二次压缩时旧摘要只是输入之一，模型可以静默丢掉其中的规则和标识符，代码不检查。
4. **结构全靠模型自觉。** 没有任何代码保证标题齐全、顺序固定，所以三次压缩后的结构各不相同。

## 修复

调研结论（Anthropic context engineering / compaction、Claude Code、OpenHands、Codex、Cline、Aider、Manus、Factory、Chain of Density）落到四件事：

1. **固定骨架、分层**（`electron/context-compactor.ts` 的 `SUMMARY_LAYOUT`）：
   `## Active work`（一屏结论；字段与 active-work 机制共用：Original request / Done / In progress / Not done (priority order) / Promised, not yet delivered / Waiting on / First next action / Hard facts (verbatim)）→ `## Constraints`（用户原话 + 日期）→ `## Decisions`（决定 — 原因；失败的尝试一行 `✗ … — don't retry`）→ `## Context`（按主题 `### <topic>`，不按时间）。
2. **写作规则**（`SUMMARY_RULES`）：每行是可执行/可核对的事实；硬事实逐字放进反引号；每件事只写一次，别处只写 handle；工具输出只留结论和决定性的一行；解决了的问题要么进 Done 一行、要么进 ✗、要么删；"开始了但没看到结束"的一律算未完成；长度跟着内容走（通常 300–1,200 词，上限 2,500），砍的时候先砍完成的历史和 Context。
3. **代码保证结构和硬事实**（`electron/compaction-checkpoint.ts` / Go `checkpoint.go`，共用 `testdata/checkpoint_cases.json`）：`finalizeSummary` 把四个标题固定成一份、按顺序、空的写 None；合并时上一份摘要的 Constraints 行、Hard facts 行，如果其逐字值在新摘要里不见了，且新摘要没有同标签的更新，就放回去。所以一条事实一旦进了摘要，后面压缩多少次都不会丢。两个限制：
   - "同标签算更新"只认两边各只有一行的标签。`- path: …` 这种标签下有十几行的是列表，新摘要多一条 `path:` 不代表旧的那条被取代——Sonnet 4.5 第三轮因此丢了 `…/electron/voice/cosy.ts`。`ensureActiveWork` 用同一条规则（`singleLabels`）。
   - 单行标签也只有在新行给旧行丢掉的每个标识符都带来一个同形的新值时才算更新（`updatesValues`：`0.4.1285` → `0.4.1289` 算）。Sonnet 4.5 第二轮写了一行 `- Worktrees: \`~/dev/wt/alma-voice-fix\`, …`，旧行里没合并的 `~/dev/wt/alma-ticket-export` 就被当成"已更新"而丢了。
   - 放回的 Constraints 行不能是问句，也不能是"帮我…一下"这种一次性请求；不带规则词的规则（"不用开 PR，直接部署到 main"）照样放回。
4. **标识符清单**（`electron/compaction-identifiers.ts` / Go `identifiers.go`，共用 `testdata/identifier_cases.json`）：代码从对话里找出所有像 handle 的 `code span` 和 URL，每个只列一次、带最后一次出现的那一行，附在对话后面的 `<identifiers>` 块里，让模型逐个判断是否属于未完成的工作，而不是靠自己在几十万字里找。
5. **补漏（gap pass，`electron/compaction-gaps.ts` / Go `gaps.go`，共用 `testdata/gap_cases.json`）**：清单放进同一次调用也还是会漏（Sonnet 首轮 7/24，见下），所以摘要写完后由代码列出它没逐字包含的东西——上一份摘要和本段对话里的标识符（工具调用/结果行除外）、用户写的 4–200 字的短句（system-reminder 除外，最多最近 80 条）——再发一次短调用，让模型对每一项只判断 keep / drop，并给 keep 的标识符写一行。保留的标识符进 Hard facts，保留的用户原话加引号进 Constraints，都经 `finalizeSummary` 写入。代码兜底的几条规则：
   - 同一项既有 keep 又有 drop 时以 keep 为准；没回答的项保留；回答不到一半的整份作废，原摘要不动；调用失败也不动；
   - 摘要里只写了缩写形式（只写 run id 不写 URL、只写文件名不写路径、用 `~` 代替 home）的项，不管回答是什么都保留完整值；
   - 摘要里没加反引号的标识符，先由代码补上反引号（`markIdentifiers`）——下一次合并的清单只认 code span 和 URL，裸写的 `wear-v0.9.2` 第三轮就会看不见。
   - GAP_SYSTEM 明确写："没再被提到不算完成的证据，状态不清也不算——这时保留"。之前 Sonnet 以"no later evidence"为由把一个从没合并的 worktree 判成 drop。
   - drop 的理由要站得住（`dropProven`），GAP_SYSTEM 写了的规则模型照样会违反，所以由代码复核：
     - 理由里引用的 handle 必须在摘要或对话里真的存在（模型曾以一个从没出现过的 build "取代了它"为由删掉现役值）；
     - 引用的 handle 不能全都早于该项最后一次出现——Flash 以更早的 commit `b940698df` "已修复"为由删掉了之后才开、还没回结果的 pane `w2:p9Q`。为此补漏对照的 `source` 改成按时间顺序：上一份摘要在前，对话在后；
     - 该项最后一次出现的那一行说它还没完（"还在审核中"、"它还在跑"、still / pending，`OPEN_CLAIM`），理由又拿不出那一行之后的 handle 作证据的，按 keep 处理——Sonnet 4.5 凭空说 `MAS-4471-2201`"已审核通过"；
     - 理由本身把标识符说成"还没完"（Flash："docs CI still blocked"）或承认不知道（"not mentioned, work state unknown"，`UNSURE_CLAIM`）的，与"只有完成、取消、被取代才能删"自相矛盾，按 keep 处理；
     - 说某条用户原话"已在 Constraints"的，Constraints 里得真有一行覆盖它 60% 以上的内容；长期规则（要 / 别 / 一定 / always / never，`STANDING`，不含"帮我…一下"这类一次性请求）不能以"已处理"为由删——Sonnet 4.5 把"截图要带整个窗口和侧边栏"判成"handled, screenshots taken"——只能是已收录或用户撤回（`RETRACTED`）。
   - 调用失败或回答不可用时，按模式找到的硬事实（分支、pane、build、版本、commit，`gapBackstop`）原样补进 Hard facts——补漏这一步失败，也不丢硬事实。上一份摘要 Hard facts 里已有的值不在此列（`finalizeSummary` 会放回，或按同标签的新值淘汰）。
   - 最后一次出现时说"还没完"的项，之后再没被点名，就没有任何东西能证明它结束了：只认"被同一种东西的更新值取代"（理由引用之后出现的新值，且形状相同——数字串折叠后一致，build 对 build、`MAS-…` 对 `MAS-…`，`REPLACED_CLAIM` + `shapeOf`）。Sonnet 4.5 以"chat closed per note (`w2:p6W`)"——另一个 pane 被回收——为由删掉"它还在跑"的 `w3:p2K`；又以"MAS submission superseded by iOS 1.69 APPROVED"删掉还在审核的 Mac App Store 提交 `MAS-4471-2201`——iOS 版本取代不了 Mac 的提交；
   - 引用的 handle 得是关于这一项的：同形的新值，或者在摘要/对话的某一行里和该项一起出现（"把 `voice-latency` 合进 main：commit `c27a63067`"）。0.4.1289 发出后补跑 Sonnet 4.5，它以"Branch merged to main as `88c1aa1b6`"删掉了没合并的 `ticket-export-v2`——`88c1aa1b6` 真实存在、也比分支晚出现，但那是输入栏点击修复的 commit。代价是"回归测试跑完了"这种没点名的结束说明不再能删掉 `w4:p7M`：多留一行，不丢一行；
   - 答案的每一行可以先回显该项再给结论（Sonnet 4.5 写成 `[7] identifier \`ticket-export-v2\` — drop — …`），解析器照样认；原来整段判成 UNPARSED，兜底只补模式匹配到的值，丢了 `wear-v0.9.2`、`plugin-sdk-v2.3.0`；
   - 上一份摘要里还没结束的字段（In progress / Not done / Promised / Waiting on / First next action）点到的标识符（`GapItem.open`），只有在有关于它的证据（引用了同一项的 handle），或者它最后一次出现的那行写着已结束时，才能删。Flash 以"仅一次 CI run 链接，任务已在 note"删掉了 Waiting on 里的 `…/runs/19877123456`——那条链接在 Waiting on 里，不在 Hard facts 下，`finalizeSummary` 不会放回。"还没完 / 已结束"的判断看的是该项最后一次出现的那行（对话里"`w5:p1A` 已完成"能结束上一份摘要的 In progress），留下的行去掉字段名（`**Waiting on:**`）；
   - 理由说"已合并 / 已完成 / done / merged"（`END_CLAIM`）却不引用任何 handle 的，除非该项自己那一行就写着结束了（`ITEM_ENDED`：已发布 / 发布了 / merged，比 `END_CLAIM` 严：上一轮摘要把"npm 发布还在排队"改写成"npm 发布 `plugin-sdk-v2.3.0`"，名词"发布"不等于发了，Flash 第三轮据此以"npm release finished."删掉了它），否则按 keep 处理——Sonnet 4.5 以"branch work completed and merged"删掉了从没合并的 `ticket-export-v2`。GAP_SYSTEM 也改成要求 drop 写出证明它结束的 handle；
   - 该项最后一次出现的那一行是否"还没完"（`OPEN_CLAIM`）也认"还没 / 还未 / 还差 / 待验证 / not merged"：Sonnet 4.5 把"`relay-1.3.4` 已部署到 staging，生产还没切"以"deployed to staging, not tracked"删掉，原来的词表只认"还在 / 尚未"。
   - 用户短句只取陈述句，问句（以 ？/ 吗 / 呢 结尾）不进候选；保留的用户原话要读起来像长期规则（`ruleLike`：一定 / 别 / 不用 / 默认 / 以后 / always / never…，且不是问句、不是"帮我…一下"这种一次性请求）才进 Constraints。Flash 和 GPT-6 第三轮的 Constraints 原来有 38–51 行，大半是功能需求、bug 报告、问句和用户转述的别人的话。
   - 由代码补进去的行逐字去重：几个候选共用同一行原文时，gap 回答会给出同一行，第三轮同一行出现 4 次。
   - `markIdentifiers` 不动 Constraints：用户原话要逐字保留，加反引号也算改写。
   - 补漏对照的是**完整**对话（`SummaryRequest.source` / Go `Request.Source`，经 Go 桥的 `source` 字段传给 Node），不是喂给摘要模型的那份：后者超预算时会从最早处截掉，截掉部分里的硬事实原先连候选都进不了——连续三次压缩的测试里第一轮的事实因此全丢。
6. **active-work 的硬事实补全不再灌噪声**（`electron/active-work.ts` `ensureActiveWork` / Go `EnsureActiveWork`）：它原来把对话里按模式找到的最近 30 个 build/版本/pane 一律补进 Hard facts，第三轮的生产路径产出里因此多了约 60 行早已作废的 build 号和版本；前一份摘要里写成 ``标签: `值` `` 的事实行还会被再包一层反引号，同一个值换个说法就重复一遍。现在：
   - 按模式找到的硬事实先进 gap pass 的候选（`gapCandidates`），由模型判断留不留；被已列出的较长项包含的（URL 里的 run id、路径里的目录）不重复列；
   - `ensureActiveWork` 只在摘要自己完全没写 Hard facts 时才补对话里的；
   - 前一份摘要的事实行按其中的标识符（code span、带数字或斜杠的词，`factAtoms`）判断是否还在，缺了就原样补回，不再改写；
   - 新摘要在同一标签下写了带新值的行（`` - Desktop release: `0.4.1285` ``），旧行视为已更新，不补回——否则旧 build 号会和新的并排留着；只是改写时丢了值的，旧行照样补回。
7. **模型自造的小节收进 Context**：模型常在四个标题后面自己加 `## Herdr`、`## 发版` 之类的话题小节（Flash 一份摘要能加 8 个）。`finalizeSummary` 现在把它们改成 Context 下的 `### <topic>`，四个标题始终是全文仅有的 `##`。
8. **格式示例不能自带外层反引号。** prompt 原来写"每行一个值，格式为 `` `- <label>: `<value>`` ``"，Flash 把外层反引号也照抄了，写出 `` - `- 代理端口: `127.0.0.1:17883`` ``；下一轮合并再包一层，变成 ``` ``127.0.0.1:17883``` ```，同一个值的不同包法还被当成不同的行，三轮后这样的行从 11 条涨到 40 条。现在 prompt 的格式说明写成不带外层反引号的具体例子（`` - Desktop release: `0.4.1277` ``），`finalizeSummary` 入口用 `unwrapBullets` 把整行被包起来的 bullet 拆开、把连续反引号还原成一个（新摘要和上一份都处理，已有的脏行下一次压缩就干净了）。

## 设计依据

- **固定骨架、固定顺序，写当前状态而不是时间线。** Codex CLI 的 compact prompt（"handoff summary for another LLM"：进度与决定、约束与偏好、下一步、关键数据）[openai/codex `codex-rs/prompts/templates/compact/prompt.md`](https://github.com/openai/codex)；OpenHands 的 `USER_CONTEXT / TASK_TRACKING / COMPLETED / PENDING / CURRENT_STATE`（[`prompts/summarizing_system.j2`](https://github.com/OpenHands/software-agent-sdk)）；Anthropic cookbook 的 session-memory compaction（"Optimize for the assistant's ability to continue working, not human readability"）[platform.claude.com/cookbook/misc-session-memory-compaction](https://platform.claude.com/cookbook/misc-session-memory-compaction)。
- **用户的原话逐字保留，规则单独成节。** cookbook（user corrections 逐字、优先级最高）；Codex 逐字保留最近的用户消息；Claude Code 文档指出早期指令会在压缩中丢失 [code.claude.com/docs/en/how-claude-code-works](https://code.claude.com/docs/en/how-claude-code-works)。
- **标识符逐字、可恢复的压缩：留路径/ID，丢正文。** Manus [Context Engineering for AI Agents](https://manus.im/blog/Context-Engineering-for-AI-Agents-Lessons-from-Building-Manus)；Factory [Compressing context](https://factory.ai/news/compressing-context)（breadcrumbs：路径、函数名、ID）；Aider 的 repo map 用结构化索引代替散文 [aider.chat/docs/repomap.html](https://aider.chat/docs/repomap.html)。
- **工具输出只留结论。** Anthropic [Effective context engineering for AI agents](https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents)（清理工具结果是"最安全、最轻的压缩"；先求召回，再删冗余提精度）；Cline `/newtask` 不带"tool call 的噪声" [cline/cline `summarize-conversation.ts`](https://github.com/cline/cline)。
- **再次压缩是编辑上一份，而不是追加；只合并被丢掉的那一段。** Factory 的 rolling summary；Anthropic API compaction（再次压缩 = 旧摘要 + 之后的内容）[platform.claude.com/docs/en/build-with-claude/compaction](https://platform.claude.com/docs/en/build-with-claude/compaction)。
- **长度跟着内容走，短而准胜过十几节的模板。** Cursor [self-summarization](https://cursor.com/blog/self-summarization)：约 1k token 的自摘要比十几节、5k+ 的模板误差少一半；全量历史另存文件，摘要指向它（Alma 的 compaction archive 同理）。
- **没有下一步就写 None，不编任务；区分已核实和推测。** Cline 的 continuation note（"If no next action is established, say so instead of inventing work"）。

## 验证

同一份真实对话（213 条消息），注入 24 条硬事实（路径、分支、pane、build、端口、CI 链接、用户规则），按生产路径（正文 → gap pass → `finalizeSummary` → `ensureActiveWork`）连续压缩三轮。"h2" 是 `##` 标题数，"wrapped" 是整行包在反引号里的 bullet，"dup" 是重复行。

| 模型 / 版本 | 第一轮 8 条 | 一次压完 24 条 | 第二轮 16 条 | 第三轮 24 条 | 结构 |
| --- | --- | --- | --- | --- | --- |
| 旧 prompt，Sonnet 5.5 | 5/8 | 7/24 | 2/16 | 5/24 | h2=1，按时间叙事 |
| 旧 prompt，DeepSeek Flash | 3/8 | 11/24 | 8/16 | 10/24 | h2=1–2，dup 2 |
| 新，DeepSeek Flash | 8/8 | 24/24 | 16/16 | 24/24 | h2=4，wrapped 0，dup 0 |
| 新，GPT-6 Sol | 8/8 | 24/24 | 16/16 | 24/24 | h2=4，wrapped 0，dup 0 |

旧版一次压缩丢 13–17 条，三轮后丢 14–19 条（其中有用户的规则"发版之前先在 mac2 上跑一遍 e2e""截图要带整个窗口和侧边栏"）。新版字数随内容增长（第一轮约 1,800–2,500 词，第三轮约 4,600–6,600 词），每一行是一条事实。

Sonnet 4.5（kiro）在大用例上超出上下文或被限流，只跑完了部分用例；它在这些用例里犯的错（另一个 pane 关闭当证据、iOS 1.69 当作取代 Mac 提交、无证据的"merged"、别的修复的 commit 当作分支合并的证据、"还没切"、标签列表当更新）都已写成 `gap_cases.json` / `checkpoint_cases.json` 的共享向量，TS 和 Go 两端逐字一致。Sonnet 5.5 账户余额不足，没法再跑。第二版（0.4.1290）之后 Sonnet 4.5 第一轮两种模式都是 8/8；第二轮丢的 3 条（回显格式判成 UNPARSED 丢了 2 条，同标签的另一个 worktree 当作更新丢了 1 条）用回放确认都保住了，之后 kiro 的月度请求额度用完，没能再跑完整三轮。Flash 在第二版评测里还丢过一次 Waiting on 里的 CI 链接，由"上一份摘要里没结束的项"那条规则修复；上表 Flash / GPT-6 两行是加上全部规则之后重跑的结果。Flash 第三轮有一次把同一句用户原话（一个功能请求）同时写进 Original request 和 Constraints（dup 1）；`finalizeSummary` 现在每句用户原话只留一份（`dedupeQuotes`）：读起来像规则（`ruleLike`）的留在 Constraints，否则留在 Constraints 以外的第一处；Hard facts 里的行、代码块里的行、带子项的行不动。之后两种模型重跑三轮，dup 都是 0，保留率不变。

## 教训

- **压缩产物是交接文档，不是会议纪要。** 先写读者接手需要的状态，再写背景；按主题不按时间。
- **"必须保留"的东西要由代码保证，而不是只写在 prompt 里。** prompt 规则只能提高概率；结构和已经进入摘要的硬事实由 `finalizeSummary` 兜底。
- **模型会改写标识符。** `/Users/x/…` 写成 `~/…`、完整 URL 只写 run id、路径只写文件名——字面上"提到了"，接手的人却拿不到原值。判断"是否保留"要按逐字值，缩写当作丢失。
- **裸写的标识符下一轮就会消失。** 清单和合并都只认 code span；摘要里不加反引号的值，第二次合并时就没人检查了。
- **合并会丢掉放在 Hard facts 之外的事实。** 叙事里提到的值不受 `finalizeSummary` 保护；要长期保留的值必须进 Hard facts 或 Constraints。
- **"没再提到"不是"已完成"。** 让模型判断取舍时，要明确规定只有看到完成、取消或被取代的证据才能删，否则长任务里最早开的那个 worktree 最先被删。
- **兜底和噪声要一起看。** "宁多勿少"地把模式匹配到的值全部补回，保留率是满的，但摘要又变脏了；兜底应该交给能判断的那一步，代码只在那一步失败时全量兜底。
- **"模型说删"和"代码能证明删"之间要有一道闸。** 每加一种判据（引用存在、时间顺序、"还没完"的词表、标签唯一），都是某个模型在真实对话上犯过的错；新换一个模型（Sonnet 4.5）就会冒出新的一种，所以评测要跨模型跑。
- **"每件事只说一次"也要由代码保证。** prompt 写了，模型（Flash）在第三轮还是把同一句用户原话写了两遍；去重时保留哪一份要按它的性质定（规则进 Constraints，请求留在 Original request），不能简单地"留第一处"。
- **兜底补回的东西也会变成噪声。** 代码补的 Constraints 行不经过模型的判断，所以只补读起来像规则的；补的行要和已有行逐字去重。
- **测试题要和对话本身一致。** 第一版保留率测试里有 7 条注入的 build/tag/流水线，被同一段对话后来的真实 build、发版取代了——模型删掉它们是对的。评估时要先确认"应该保留"本身成立。
